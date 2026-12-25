package solana

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"btc-gateway/api/internal/security"
)

const (
	LamportsPerSOL int64 = 1_000_000_000
	USDCDecimals   int   = 6
	USDTDecimals   int   = 6

	SystemProgramID  = "11111111111111111111111111111111"
	TokenProgramID   = "TokenkegQfeZyiNwAJbNbGKPFXCWuBvf9Ss623VQ5DA"
	Token2022ProgID  = "TokenzQdBNbLqP5VEhdkAS6EPFLC1PHnBqCXEpPxuEb"
	AssocTokenProgID = "ATokenGPvbdGVxr1b2hvZbsiqW5xWH25efTNsLJA8knL"

	// Official Circle USDC SPL token mints per Solana cluster.
	USDCMainnetMint = "EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v"
	USDCDevnetMint  = "4zMMC9srt5Ri5X14GAgXhaHii3GnPAEERYPJgZJDncDU"

	// Official Tether USDT SPL token mint on Solana Mainnet and on-chain verified Devnet USDT mint.
	USDTMainnetMint = "Es9vMFrzaCERmJfrF4H2FYD4KCoNkY11McCe8BenwNYB"
	USDTDevnetMint  = "EJwZgeZrdC8TXTQbQBoL6bfuAnFUUy1PVCMB4DYPzVaS"

	CommitmentProcessed Commitment = "processed"
	CommitmentConfirmed Commitment = "confirmed"
	CommitmentFinalized Commitment = "finalized"
)

type Commitment string

var (
	ErrInvalidAddress   = errors.New("invalid solana address")
	ErrInvalidSignature = errors.New("invalid solana transaction signature")
	ErrRateLimited      = errors.New("solana provider rate limited")
	ErrUntrustedMint    = errors.New("untrusted SPL token mint for network")
	ErrTxFailed         = errors.New("solana transaction failed on-chain")
)

// NormalizeNetwork maps cluster aliases to canonical network identifiers.
func NormalizeNetwork(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "mainnet", "mainnet-beta", "main":
		return "mainnet-beta"
	case "devnet", "dev":
		return "devnet"
	default:
		return ""
	}
}

// TrustedTokenSpec describes a trusted SPL token for a specific Solana cluster.
type TrustedTokenSpec struct {
	Asset    string
	Mint     string
	Decimals int
}

// TrustedUSDCMint returns the authoritative USDC SPL mint address for a Solana network.
// Never accept user-supplied mint addresses or symbols for payment verification.
func TrustedUSDCMint(network string) (string, int, bool) {
	switch NormalizeNetwork(network) {
	case "mainnet-beta":
		return USDCMainnetMint, USDCDecimals, true
	case "devnet":
		return USDCDevnetMint, USDCDecimals, true
	default:
		return "", 0, false
	}
}

// TrustedUSDTMint returns the authoritative USDT SPL mint address for a Solana network.
func TrustedUSDTMint(network string) (string, int, bool) {
	switch NormalizeNetwork(network) {
	case "mainnet-beta":
		return USDTMainnetMint, USDTDecimals, true
	case "devnet":
		return USDTDevnetMint, USDTDecimals, true
	default:
		return "", 0, false
	}
}

// TrustedSPLMint returns the authoritative SPL mint address and decimals for a supported asset.
func TrustedSPLMint(network, asset string) (string, int, bool) {
	switch strings.ToUpper(strings.TrimSpace(asset)) {
	case "USDC":
		return TrustedUSDCMint(network)
	case "USDT":
		return TrustedUSDTMint(network)
	default:
		return "", 0, false
	}
}

// TrustedSPLTokens returns all authoritative SPL tokens configured for a Solana network.
func TrustedSPLTokens(network string) []TrustedTokenSpec {
	var out []TrustedTokenSpec
	if mint, dec, ok := TrustedUSDCMint(network); ok {
		out = append(out, TrustedTokenSpec{Asset: "USDC", Mint: mint, Decimals: dec})
	}
	if mint, dec, ok := TrustedUSDTMint(network); ok {
		out = append(out, TrustedTokenSpec{Asset: "USDT", Mint: mint, Decimals: dec})
	}
	return out
}

const base58Alphabet = "123456789ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz"

var base58DecodeMap = func() [256]int8 {
	var m [256]int8
	for i := range m {
		m[i] = -1
	}
	for i := 0; i < len(base58Alphabet); i++ {
		m[base58Alphabet[i]] = int8(i)
	}
	return m
}()

// DecodeBase58 decodes a Base58 string (Bitcoin/Solana alphabet) safely without external deps.
func DecodeBase58(s string) ([]byte, error) {
	if s == "" {
		return nil, errors.New("empty base58 string")
	}
	result := big.NewInt(0)
	base := big.NewInt(58)
	digit := new(big.Int)
	for i := 0; i < len(s); i++ {
		c := s[i]
		v := base58DecodeMap[c]
		if v < 0 {
			return nil, fmt.Errorf("invalid base58 character %q", c)
		}
		result.Mul(result, base)
		digit.SetInt64(int64(v))
		result.Add(result, digit)
	}
	decoded := result.Bytes()
	leadingZeros := 0
	for leadingZeros < len(s) && s[leadingZeros] == '1' {
		leadingZeros++
	}
	out := make([]byte, leadingZeros+len(decoded))
	copy(out[leadingZeros:], decoded)
	return out, nil
}

// GenerateReferencePubkey generates a random 32-byte Base58 Solana Pay reference
// public key used to cryptographically bind a payment transaction to a specific invoice.
// The ephemeral private key is immediately discarded.
func GenerateReferencePubkey() (string, error) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	return EncodeBase58(pub), nil
}

// EncodeBase58 encodes bytes using the Bitcoin/Solana Base58 alphabet.
func EncodeBase58(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	num := new(big.Int).SetBytes(b)
	base := big.NewInt(58)
	mod := new(big.Int)
	var chars []byte
	for num.Sign() > 0 {
		num.DivMod(num, base, mod)
		chars = append(chars, base58Alphabet[mod.Int64()])
	}
	for _, v := range b {
		if v != 0 {
			break
		}
		chars = append(chars, '1')
	}
	for i, j := 0, len(chars)-1; i < j; i, j = i+1, j-1 {
		chars[i], chars[j] = chars[j], chars[i]
	}
	return string(chars)
}

// ValidateAddress verifies a Solana Base58-encoded 32-byte Ed25519 public key.
func ValidateAddress(addr string) error {
	trimmed := strings.TrimSpace(addr)
	if len(trimmed) < 32 || len(trimmed) > 44 {
		return ErrInvalidAddress
	}
	raw, err := DecodeBase58(trimmed)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return ErrInvalidAddress
	}
	return nil
}

// ValidateSignature verifies a Solana Base58-encoded 64-byte Ed25519 transaction signature.
func ValidateSignature(sig string) error {
	trimmed := strings.TrimSpace(sig)
	if len(trimmed) < 64 || len(trimmed) > 90 {
		return ErrInvalidSignature
	}
	raw, err := DecodeBase58(trimmed)
	if err != nil || len(raw) != ed25519.SignatureSize {
		return ErrInvalidSignature
	}
	return nil
}

// AmountToBaseUnits parses a decimal amount string into exact integer base units
// (lamports for SOL, 10^6 units for USDC) using math/big.Rat — never floating-point.
func AmountToBaseUnits(amountStr string, decimals int) (int64, error) {
	if decimals < 0 || decimals > 18 {
		return 0, fmt.Errorf("invalid decimals: %d", decimals)
	}
	trimmed := strings.TrimSpace(amountStr)
	if trimmed == "" {
		return 0, errors.New("amount is required")
	}
	rat, ok := new(big.Rat).SetString(trimmed)
	if !ok || rat.Sign() <= 0 {
		return 0, errors.New("amount must be a positive decimal number")
	}
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)
	scaled := new(big.Rat).Mul(rat, new(big.Rat).SetInt(scale))
	if !scaled.IsInt() {
		return 0, fmt.Errorf("amount exceeds maximum precision of %d decimals", decimals)
	}
	num := scaled.Num()
	if !num.IsInt64() || num.Int64() <= 0 {
		return 0, errors.New("amount out of valid int64 range")
	}
	return num.Int64(), nil
}

// FormatBaseUnits formats integer base units into a fixed-decimal string (no floats).
func FormatBaseUnits(units int64, decimals int) string {
	if decimals <= 0 {
		return strconv.FormatInt(units, 10)
	}
	neg := units < 0
	abs := units
	if neg {
		abs = -abs
	}
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)
	q, r := new(big.Int).QuoRem(big.NewInt(abs), scale, new(big.Int))
	frac := r.String()
	if len(frac) < decimals {
		frac = strings.Repeat("0", decimals-len(frac)) + frac
	}
	if neg {
		return "-" + q.String() + "." + frac
	}
	return q.String() + "." + frac
}

// RedactEndpointURL returns only scheme://host (never leaking API keys/tokens in paths or queries).
func RedactEndpointURL(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return "configured-solana-endpoint"
	}
	return fmt.Sprintf("%s://%s", strings.ToLower(u.Scheme), u.Host)
}

type RateLimitError struct {
	RetryAfter time.Duration
	Msg        string
}

func (e *RateLimitError) Error() string { return e.Msg }
func (e *RateLimitError) Unwrap() error { return ErrRateLimited }

type ClientConfig struct {
	EndpointURL  string
	APIKey       string
	APIKeyHeader string // e.g. "x-api-key" or "Authorization"
	APIKeyQuery  string // e.g. "api-key" for Helius
	AllowPrivate bool
	Timeout      time.Duration
}

// Client is a TLS 1.2+, SSRF-safe JSON-RPC client for Solana HTTP endpoints.
type Client struct {
	endpointURL   string
	endpointLabel string
	apiKey        string
	apiKeyHeader  string
	apiKeyQuery   string
	httpClient    *http.Client
	reqID         atomic.Int64
}

func NewClient(cfg ClientConfig) (*Client, error) {
	ep := strings.TrimRight(strings.TrimSpace(cfg.EndpointURL), "/")
	if ep == "" {
		return nil, errors.New("solana RPC endpoint URL is required")
	}
	u, err := url.Parse(ep)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("invalid solana RPC endpoint URL: %q", RedactEndpointURL(ep))
	}
	if !cfg.AllowPrivate && strings.ToLower(u.Scheme) != "https" {
		return nil, errors.New("external solana RPC endpoint must use https://")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 12 * time.Second
	}
	transport := &http.Transport{
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		DialContext:         security.SafeDialContext(cfg.AllowPrivate),
		MaxIdleConns:        32,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     60 * time.Second,
	}
	return &Client{
		endpointURL:   ep,
		endpointLabel: RedactEndpointURL(ep),
		apiKey:        strings.TrimSpace(cfg.APIKey),
		apiKeyHeader:  strings.TrimSpace(cfg.APIKeyHeader),
		apiKeyQuery:   strings.TrimSpace(cfg.APIKeyQuery),
		httpClient:    &http.Client{Timeout: timeout, Transport: transport},
	}, nil
}

func (c *Client) EndpointLabel() string { return c.endpointLabel }

func (c *Client) requestURL() string {
	if c.apiKey == "" || c.apiKeyQuery == "" {
		return c.endpointURL
	}
	sep := "?"
	if strings.Contains(c.endpointURL, "?") {
		sep = "&"
	}
	return c.endpointURL + sep + url.QueryEscape(c.apiKeyQuery) + "=" + url.QueryEscape(c.apiKey)
}

func (c *Client) Call(ctx context.Context, method string, params ...any) (json.RawMessage, error) {
	if params == nil {
		params = []any{}
	}
	id := c.reqID.Add(1)
	body, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.requestURL(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" && c.apiKeyHeader != "" {
		req.Header.Set(c.apiKeyHeader, c.apiKey)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		msg := err.Error()
		if c.apiKey != "" && len(c.apiKey) >= 6 {
			msg = strings.ReplaceAll(msg, c.apiKey, "[REDACTED]")
		}
		if len(c.endpointURL) >= 12 {
			msg = strings.ReplaceAll(msg, c.endpointURL, c.endpointLabel)
		}
		return nil, fmt.Errorf("solana rpc %s failed: %s", method, msg)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		retry := 60 * time.Second
		if s, err := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After"))); err == nil && s > 0 {
			retry = time.Duration(s) * time.Second
		}
		return nil, &RateLimitError{RetryAfter: retry, Msg: fmt.Sprintf("solana provider %s rate limited (429)", c.endpointLabel)}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("solana rpc %s HTTP %d from %s", method, resp.StatusCode, c.endpointLabel)
	}
	var rpcResp struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &rpcResp); err != nil {
		return nil, fmt.Errorf("solana rpc %s invalid json: %w", method, err)
	}
	if rpcResp.Error != nil {
		return nil, fmt.Errorf("solana rpc %s error %d: %s", method, rpcResp.Error.Code, rpcResp.Error.Message)
	}
	return rpcResp.Result, nil
}

func (c *Client) GetSlot(ctx context.Context, commitment Commitment) (uint64, error) {
	if commitment == "" {
		commitment = CommitmentConfirmed
	}
	res, err := c.Call(ctx, "getSlot", map[string]any{"commitment": string(commitment)})
	if err != nil {
		return 0, err
	}
	var slot uint64
	if err := json.Unmarshal(res, &slot); err != nil {
		return 0, err
	}
	return slot, nil
}

func (c *Client) GetHealth(ctx context.Context) error {
	res, err := c.Call(ctx, "getHealth")
	if err != nil {
		return err
	}
	var status string
	if json.Unmarshal(res, &status) == nil && status != "" && !strings.EqualFold(status, "ok") {
		return fmt.Errorf("solana node unhealthy: %s", status)
	}
	return nil
}

type LatestBlockhash struct {
	Blockhash            string `json:"blockhash"`
	LastValidBlockHeight uint64 `json:"lastValidBlockHeight"`
}

func (c *Client) GetLatestBlockhash(ctx context.Context, commitment Commitment) (*LatestBlockhash, error) {
	if commitment == "" {
		commitment = CommitmentFinalized
	}
	res, err := c.Call(ctx, "getLatestBlockhash", map[string]any{"commitment": string(commitment)})
	if err != nil {
		return nil, err
	}
	var wrap struct {
		Value LatestBlockhash `json:"value"`
	}
	if err := json.Unmarshal(res, &wrap); err != nil {
		return nil, err
	}
	return &wrap.Value, nil
}

func (c *Client) GetBalance(ctx context.Context, address string, commitment Commitment) (int64, error) {
	if err := ValidateAddress(address); err != nil {
		return 0, err
	}
	if commitment == "" {
		commitment = CommitmentConfirmed
	}
	res, err := c.Call(ctx, "getBalance", address, map[string]any{"commitment": string(commitment)})
	if err != nil {
		return 0, err
	}
	var wrap struct {
		Value uint64 `json:"value"`
	}
	if err := json.Unmarshal(res, &wrap); err != nil {
		return 0, err
	}
	if wrap.Value > uint64(^uint64(0)>>1) {
		return 0, errors.New("balance overflows int64")
	}
	return int64(wrap.Value), nil
}

type SignatureInfo struct {
	Signature          string     `json:"signature"`
	Slot               uint64     `json:"slot"`
	Err                any        `json:"err"`
	BlockTime          *int64     `json:"blockTime"`
	ConfirmationStatus Commitment `json:"confirmationStatus"`
}

func (c *Client) GetSignaturesForAddress(ctx context.Context, address string, limit int, before, until string) ([]SignatureInfo, error) {
	if err := ValidateAddress(address); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	opts := map[string]any{"limit": limit, "commitment": string(CommitmentConfirmed)}
	if before != "" {
		opts["before"] = before
	}
	if until != "" {
		opts["until"] = until
	}
	res, err := c.Call(ctx, "getSignaturesForAddress", address, opts)
	if err != nil {
		return nil, err
	}
	var out []SignatureInfo
	if err := json.Unmarshal(res, &out); err != nil {
		return nil, err
	}
	return out, nil
}

type SignatureStatus struct {
	Slot               uint64     `json:"slot"`
	Confirmations      *uint64    `json:"confirmations"`
	Err                any        `json:"err"`
	ConfirmationStatus Commitment `json:"confirmationStatus"`
}

func (c *Client) GetSignatureStatuses(ctx context.Context, sigs []string) ([]*SignatureStatus, error) {
	if len(sigs) == 0 {
		return nil, nil
	}
	for _, s := range sigs {
		if err := ValidateSignature(s); err != nil {
			return nil, err
		}
	}
	res, err := c.Call(ctx, "getSignatureStatuses", sigs, map[string]any{"searchTransactionHistory": true})
	if err != nil {
		return nil, err
	}
	var wrap struct {
		Value []*SignatureStatus `json:"value"`
	}
	if err := json.Unmarshal(res, &wrap); err != nil {
		return nil, err
	}
	return wrap.Value, nil
}

func (c *Client) SendTransaction(ctx context.Context, txBase64 string) (string, error) {
	trimmed := strings.TrimSpace(txBase64)
	if trimmed == "" {
		return "", errors.New("signed transaction payload is required")
	}
	res, err := c.Call(ctx, "sendTransaction", trimmed, map[string]any{
		"encoding":            "base64",
		"preflightCommitment": string(CommitmentConfirmed),
	})
	if err != nil {
		return "", err
	}
	var sig string
	if err := json.Unmarshal(res, &sig); err != nil {
		return "", err
	}
	if err := ValidateSignature(sig); err != nil {
		return "", err
	}
	return sig, nil
}
