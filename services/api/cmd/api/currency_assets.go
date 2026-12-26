package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
)

// defaultCurrencyIconBaseURL serves the exact PNGs uploaded to Cloudflare R2
// (bucket: lostmedia, keys: media/chain-<coin>.png & currencies/<coin>.png)
// through an ISP-safe proxy (Indonesian ISPs block *.r2.dev).
const defaultCurrencyIconBaseURL = "https://lostmedia.pro/uploads/chain-"

var currencyIconByCode = map[string]string{
	"BTC":      "btc.png",
	"SOL":      "sol.png",
	"USDC_SOL": "usdc.png",
	"USDC":     "usdc.png",
	"USDT_SOL": "usdt.png",
	"USDT":     "usdt.png",
	"HYPE":     "hype.png",
}

var allowedCurrencyIconFiles = map[string]string{
	"btc.png":  "currencies/btc.png",
	"sol.png":  "currencies/sol.png",
	"usdc.png": "currencies/usdc.png",
	"usdt.png": "currencies/usdt.png",
	"hype.png": "currencies/hype.png",
}

var (
	currencyAssetCacheMu sync.RWMutex
	currencyAssetCache   = make(map[string][]byte)
)

func (s *Server) hasR2Config() bool {
	return strings.TrimSpace(s.cfg.R2Endpoint) != "" &&
		strings.TrimSpace(s.cfg.R2Bucket) != "" &&
		strings.TrimSpace(s.cfg.R2AccessKeyID) != "" &&
		strings.TrimSpace(s.cfg.R2SecretAccessKey) != ""
}

func (s *Server) currencyIconURL(code string) string {
	file, ok := currencyIconByCode[strings.ToUpper(strings.TrimSpace(code))]
	if !ok {
		return ""
	}
	if base := strings.TrimRight(strings.TrimSpace(s.cfg.CurrencyIconBaseURL), "/"); base != "" {
		return base + "/" + file
	}
	if s.hasR2Config() && strings.TrimSpace(s.cfg.PublicBaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(s.cfg.PublicBaseURL), "/") + "/v1/assets/currencies/" + file
	}
	return defaultCurrencyIconBaseURL + file
}

func (s *Server) handleCurrencyIconAsset(w http.ResponseWriter, r *http.Request) {
	filename := strings.ToLower(strings.TrimSpace(chi.URLParam(r, "filename")))
	objectKey, ok := allowedCurrencyIconFiles[filename]
	if !ok {
		writeError(w, http.StatusNotFound, "not_found", "Currency icon not found")
		return
	}

	currencyAssetCacheMu.RLock()
	cached, found := currencyAssetCache[filename]
	currencyAssetCacheMu.RUnlock()
	if found && len(cached) > 0 {
		writeCurrencyPNG(w, cached)
		return
	}

	if !s.hasR2Config() {
		http.Redirect(w, r, defaultCurrencyIconBaseURL+filename, http.StatusFound)
		return
	}

	data, err := s.fetchR2Object(r.Context(), objectKey)
	if err != nil {
		writeError(w, http.StatusBadGateway, "asset_unavailable", "Failed to load currency icon")
		return
	}

	currencyAssetCacheMu.Lock()
	currencyAssetCache[filename] = data
	currencyAssetCacheMu.Unlock()

	writeCurrencyPNG(w, data)
}

func writeCurrencyPNG(w http.ResponseWriter, data []byte) {
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (s *Server) fetchR2Object(ctx context.Context, objectKey string) ([]byte, error) {
	parsed, err := url.Parse(strings.TrimRight(s.cfg.R2Endpoint, "/"))
	if err != nil || parsed.Host == "" {
		return nil, fmt.Errorf("invalid R2 endpoint")
	}
	scheme := parsed.Scheme
	if scheme == "" {
		scheme = "https"
	}
	host := parsed.Host
	region := "auto"
	service := "s3"

	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")

	canonicalURI := "/" + s.cfg.R2Bucket + "/" + strings.TrimLeft(objectKey, "/")
	payloadHash := sha256Hex(nil)

	canonicalHeaders := fmt.Sprintf(
		"host:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n",
		host, payloadHash, amzDate,
	)
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalRequest := strings.Join([]string{
		http.MethodGet,
		canonicalURI,
		"",
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")

	algorithm := "AWS4-HMAC-SHA256"
	credentialScope := fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, region, service)
	stringToSign := strings.Join([]string{
		algorithm,
		amzDate,
		credentialScope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+s.cfg.R2SecretAccessKey), dateStamp)
	kRegion := hmacSHA256(kDate, region)
	kService := hmacSHA256(kRegion, service)
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	authHeader := fmt.Sprintf(
		"%s Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		algorithm, s.cfg.R2AccessKeyID, credentialScope, signedHeaders, signature,
	)

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	targetURL := fmt.Sprintf("%s://%s%s", scheme, host, canonicalURI)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("x-amz-date", amzDate)
	req.Header.Set("x-amz-content-sha256", payloadHash)
	req.Header.Set("Authorization", authHeader)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("r2 returned status %d", resp.StatusCode)
	}
	const maxIconBytes = 2 << 20 // 2 MB hard cap
	return io.ReadAll(io.LimitReader(resp.Body, maxIconBytes))
}
