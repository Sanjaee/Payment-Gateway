package provider

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"btc-gateway/api/internal/bitcoin"
	"btc-gateway/api/internal/security"
)

// EsploraAdapter supports Mempool.space and any compatible Esplora REST + WebSocket backend.
type EsploraAdapter struct {
	name          string
	kind          string
	network       string
	baseURL       string
	wsURL         string
	apiKey        string
	endpointLabel string
	priority      int
	httpClient    *http.Client

	subsMu      sync.RWMutex
	subscribed  map[string]struct{}
	maxSubs     int
	wsConnected bool

	feeMu      sync.RWMutex
	feeCache   map[string]float64
	feeCacheAt time.Time
}

func NewEsploraAdapter(cfg ProviderEntryConfig) (*EsploraAdapter, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.EndpointURL), "/")
	if base == "" {
		return nil, errors.New("esplora provider endpoint URL is required")
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("invalid esplora endpoint URL: %q", RedactEndpointURL(base))
	}
	if !cfg.AllowPrivate && strings.ToLower(u.Scheme) != "https" {
		return nil, errors.New("external esplora provider must use https://")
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
	kind := cfg.Kind
	if kind == "" {
		kind = "mempool"
	}
	name := cfg.Name
	if name == "" {
		name = kind
	}
	priority := cfg.Priority
	if priority <= 0 {
		priority = 60
	}
	return &EsploraAdapter{
		name:          name,
		kind:          kind,
		network:       cfg.Network,
		baseURL:       base,
		wsURL:         strings.TrimSpace(cfg.WSURL),
		apiKey:        strings.TrimSpace(cfg.APIKey),
		endpointLabel: RedactEndpointURL(base),
		priority:      priority,
		httpClient: &http.Client{
			Timeout:   timeout,
			Transport: transport,
		},
		subscribed: make(map[string]struct{}),
		maxSubs:    5000,
	}, nil
}

func (a *EsploraAdapter) Name() string          { return a.name }
func (a *EsploraAdapter) Kind() string          { return a.kind }
func (a *EsploraAdapter) EndpointLabel() string { return a.endpointLabel }
func (a *EsploraAdapter) Priority() int         { return a.priority }
func (a *EsploraAdapter) WSURL() string         { return a.wsURL }

func (a *EsploraAdapter) Capabilities() ProviderCapabilities {
	return ProviderCapabilities{
		SupportsWebSocket:     a.wsURL != "",
		SupportsAddressIndex:  true,
		SupportsMempoolAccept: false,
		SupportsBlockScan:     false,
		SupportsZMQ:           false,
		SupportsFeeEstimate:   true,
	}
}

func (a *EsploraAdapter) SetWSConnected(connected bool) {
	a.subsMu.Lock()
	a.wsConnected = connected
	a.subsMu.Unlock()
}

func (a *EsploraAdapter) IsWSConnected() bool {
	a.subsMu.RLock()
	defer a.subsMu.RUnlock()
	return a.wsConnected
}

func (a *EsploraAdapter) SubscribedAddresses() []string {
	a.subsMu.RLock()
	defer a.subsMu.RUnlock()
	out := make([]string, 0, len(a.subscribed))
	for addr := range a.subscribed {
		out = append(out, addr)
	}
	return out
}

func (a *EsploraAdapter) doRequest(ctx context.Context, method, path string, body []byte, contentType string) ([]byte, error) {
	var r io.Reader
	if len(body) > 0 {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.baseURL+path, r)
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json, text/plain")
	if a.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+a.apiKey)
	}
	resp, err := a.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"))
		return nil, &rateLimitError{retryAfter: retryAfter, msg: "http 429 rate limited"}
	}
	if resp.StatusCode >= 400 {
		msg := strings.TrimSpace(string(data))
		if len(msg) > 200 {
			msg = msg[:200]
		}
		return nil, fmt.Errorf("esplora http %d: %s", resp.StatusCode, msg)
	}
	return data, nil
}

type rateLimitError struct {
	retryAfter time.Duration
	msg        string
}

func (e *rateLimitError) Error() string { return e.msg }
func (e *rateLimitError) Unwrap() error { return ErrRateLimited }

func parseRetryAfter(val string) time.Duration {
	v := strings.TrimSpace(val)
	if v == "" {
		return 60 * time.Second
	}
	if secs, err := strconv.Atoi(v); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	return 60 * time.Second
}

func (a *EsploraAdapter) GetBlockHeight(ctx context.Context) (int64, error) {
	data, err := a.doRequest(ctx, http.MethodGet, "/blocks/tip/height", nil, "")
	if err != nil {
		return 0, err
	}
	h, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid tip height: %w", err)
	}
	return h, nil
}

func (a *EsploraAdapter) GetBlockHash(ctx context.Context, height int64) (string, error) {
	data, err := a.doRequest(ctx, http.MethodGet, fmt.Sprintf("/block-height/%d", height), nil, "")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

func (a *EsploraAdapter) GetBlockchainInfo(ctx context.Context) (*BlockchainInfo, error) {
	height, err := a.GetBlockHeight(ctx)
	if err != nil {
		return nil, err
	}
	tipHashData, err := a.doRequest(ctx, http.MethodGet, "/blocks/tip/hash", nil, "")
	if err != nil {
		return nil, err
	}
	tipHash := strings.TrimSpace(string(tipHashData))
	chain := "main"
	if a.network == "signet" {
		chain = "signet"
	} else if a.network == "regtest" {
		chain = "regtest"
	}

	var mp struct {
		Count int   `json:"count"`
		VSize int64 `json:"vsize"`
	}
	if mpData, mpErr := a.doRequest(ctx, http.MethodGet, "/mempool", nil, ""); mpErr == nil {
		_ = json.Unmarshal(mpData, &mp)
	}

	return &BlockchainInfo{
		Chain:                chain,
		Blocks:               height,
		Headers:              height,
		BestBlockHash:        tipHash,
		VerificationProgress: 1.0,
		InitialBlockDownload: false,
		MempoolTxs:           mp.Count,
		MempoolBytes:         mp.VSize,
		ProviderName:         a.name,
	}, nil
}

func (a *EsploraAdapter) GetBalance(ctx context.Context, address string) (*Balance, error) {
	data, err := a.doRequest(ctx, http.MethodGet, "/address/"+url.PathEscape(address), nil, "")
	if err != nil {
		return nil, err
	}
	var resp struct {
		ChainStats struct {
			Funded int64 `json:"funded_txo_sum"`
			Spent  int64 `json:"spent_txo_sum"`
		} `json:"chain_stats"`
		MempoolStats struct {
			Funded int64 `json:"funded_txo_sum"`
			Spent  int64 `json:"spent_txo_sum"`
		} `json:"mempool_stats"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}
	confirmed := resp.ChainStats.Funded - resp.ChainStats.Spent
	unconfirmed := resp.MempoolStats.Funded - resp.MempoolStats.Spent
	return &Balance{
		Address:         address,
		ConfirmedSats:   confirmed,
		UnconfirmedSats: unconfirmed,
		TotalSats:       confirmed + unconfirmed,
	}, nil
}

func (a *EsploraAdapter) GetUTXOs(ctx context.Context, address string) ([]UTXO, error) {
	data, err := a.doRequest(ctx, http.MethodGet, "/address/"+url.PathEscape(address)+"/utxo", nil, "")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		TxID   string `json:"txid"`
		Vout   uint32 `json:"vout"`
		Value  int64  `json:"value"`
		Status struct {
			Confirmed   bool   `json:"confirmed"`
			BlockHeight int64  `json:"block_height"`
			BlockHash   string `json:"block_hash"`
		} `json:"status"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	out := make([]UTXO, 0, len(raw))
	for _, r := range raw {
		out = append(out, UTXO{
			TxID:        r.TxID,
			Vout:        r.Vout,
			AmountSats:  r.Value,
			Confirmed:   r.Status.Confirmed,
			BlockHeight: r.Status.BlockHeight,
			BlockHash:   r.Status.BlockHash,
		})
	}
	return out, nil
}

type esploraTx struct {
	TxID   string `json:"txid"`
	Weight int    `json:"weight"`
	Fee    int64  `json:"fee"`
	Vin    []struct {
		TxID       string `json:"txid"`
		Vout       uint32 `json:"vout"`
		IsCoinbase bool   `json:"is_coinbase"`
		Prevout    *struct {
			ScriptPubKeyAddress string `json:"scriptpubkey_address"`
			Value               int64  `json:"value"`
		} `json:"prevout"`
	} `json:"vin"`
	Vout []struct {
		ScriptPubKey        string `json:"scriptpubkey"`
		ScriptPubKeyAddress string `json:"scriptpubkey_address"`
		Value               int64  `json:"value"`
	} `json:"vout"`
	Status struct {
		Confirmed   bool   `json:"confirmed"`
		BlockHeight int64  `json:"block_height"`
		BlockHash   string `json:"block_hash"`
		BlockTime   int64  `json:"block_time"`
	} `json:"status"`
}

func (et esploraTx) toTransaction(tipHeight int64) Transaction {
	vsize := (et.Weight + 3) / 4
	var confs int64
	if et.Status.Confirmed && et.Status.BlockHeight > 0 && tipHeight >= et.Status.BlockHeight {
		confs = (tipHeight - et.Status.BlockHeight) + 1
	} else if et.Status.Confirmed {
		confs = 1
	}
	tx := Transaction{
		TxID:          et.TxID,
		VSize:         vsize,
		FeeSats:       et.Fee,
		Confirmed:     et.Status.Confirmed,
		Confirmations: confs,
		BlockHeight:   et.Status.BlockHeight,
		BlockHash:     et.Status.BlockHash,
		BlockTime:     et.Status.BlockTime,
		Inputs:        make([]TxInput, 0, len(et.Vin)),
		Outputs:       make([]TxOutput, 0, len(et.Vout)),
	}
	for idx, vin := range et.Vin {
		if vin.IsCoinbase || vin.TxID == "" {
			continue
		}
		var val int64
		var addr string
		if vin.Prevout != nil {
			val = vin.Prevout.Value
			addr = vin.Prevout.ScriptPubKeyAddress
		}
		tx.Inputs = append(tx.Inputs, TxInput{
			Vin:       idx,
			PrevTxID:  vin.TxID,
			PrevVout:  vin.Vout,
			Address:   addr,
			ValueSats: val,
		})
	}
	for idx, vout := range et.Vout {
		tx.Outputs = append(tx.Outputs, TxOutput{
			Vout:            uint32(idx),
			ValueSats:       vout.Value,
			ScriptPubKeyHex: vout.ScriptPubKey,
			Address:         vout.ScriptPubKeyAddress,
		})
	}
	return tx
}

func (a *EsploraAdapter) GetAddressTxs(ctx context.Context, address string) ([]Transaction, error) {
	tip, _ := a.GetBlockHeight(ctx)
	data, err := a.doRequest(ctx, http.MethodGet, "/address/"+url.PathEscape(address)+"/txs", nil, "")
	if err != nil {
		return nil, err
	}
	var raw []esploraTx
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	out := make([]Transaction, 0, len(raw))
	for _, r := range raw {
		out = append(out, r.toTransaction(tip))
	}
	return out, nil
}

func (a *EsploraAdapter) GetTransaction(ctx context.Context, txid string) (*Transaction, error) {
	data, err := a.doRequest(ctx, http.MethodGet, "/tx/"+url.PathEscape(txid), nil, "")
	if err != nil {
		return nil, err
	}
	var raw esploraTx
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	tip, _ := a.GetBlockHeight(ctx)
	tx := raw.toTransaction(tip)
	if hexData, err := a.doRequest(ctx, http.MethodGet, "/tx/"+url.PathEscape(txid)+"/hex", nil, ""); err == nil {
		tx.RawHex = strings.TrimSpace(string(hexData))
	}
	return &tx, nil
}

func (a *EsploraAdapter) GetBlockVerbose(_ context.Context, _ string) (*bitcoin.BlockVerbose, error) {
	return nil, ErrNotSupported
}

func (a *EsploraAdapter) TestMempoolAccept(_ context.Context, _ string) (bool, string, error) {
	return true, "", ErrNotSupported
}

func (a *EsploraAdapter) BroadcastTransaction(ctx context.Context, txHex string) (string, error) {
	data, err := a.doRequest(ctx, http.MethodPost, "/tx", []byte(strings.TrimSpace(txHex)), "text/plain")
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "sendrawtransaction") || strings.Contains(err.Error(), "esplora http 400") {
			return "", fmt.Errorf("%w: %s", ErrMempoolRejected, err.Error())
		}
		return "", err
	}
	txid := strings.TrimSpace(string(data))
	if len(txid) != 64 {
		return "", fmt.Errorf("unexpected broadcast response: %s", txid)
	}
	return txid, nil
}

func (a *EsploraAdapter) EstimateSmartFeeSatPerVB(ctx context.Context, confTarget int) (int, error) {
	pickRate := func(est map[string]float64) int {
		for _, key := range []string{strconv.Itoa(confTarget), "6", "12", "144"} {
			if v, ok := est[key]; ok && v > 0 {
				r := int(v + 0.5)
				if r < 1 {
					r = 1
				}
				return r
			}
		}
		return 1
	}

	a.feeMu.RLock()
	if len(a.feeCache) > 0 && time.Since(a.feeCacheAt) < 60*time.Second {
		r := pickRate(a.feeCache)
		a.feeMu.RUnlock()
		return r, nil
	}
	a.feeMu.RUnlock()

	// For mempool.space-compatible backends, fetch /v1/fees/recommended once and cache all targets for 60s.
	if a.kind == "mempool" {
		if data, err := a.doRequest(ctx, http.MethodGet, "/v1/fees/recommended", nil, ""); err == nil {
			var rec struct {
				FastestFee  int `json:"fastestFee"`
				HalfHourFee int `json:"halfHourFee"`
				HourFee     int `json:"hourFee"`
				EconomyFee  int `json:"economyFee"`
				MinimumFee  int `json:"minimumFee"`
			}
			if json.Unmarshal(data, &rec) == nil {
				est := map[string]float64{}
				if rec.FastestFee > 0 {
					est["2"] = float64(rec.FastestFee)
				}
				if rec.HalfHourFee > 0 {
					est["6"] = float64(rec.HalfHourFee)
				}
				if rec.HourFee > 0 {
					est["12"] = float64(rec.HourFee)
				}
				if rec.EconomyFee > 0 {
					est["144"] = float64(rec.EconomyFee)
				} else if rec.MinimumFee > 0 {
					est["144"] = float64(rec.MinimumFee)
				}
				if len(est) > 0 {
					a.feeMu.Lock()
					a.feeCache = est
					a.feeCacheAt = time.Now()
					a.feeMu.Unlock()
					return pickRate(est), nil
				}
			}
		}
	}

	// Single lightweight Esplora /fee-estimates call (cached for 60s across all targets).
	data, err := a.doRequest(ctx, http.MethodGet, "/fee-estimates", nil, "")
	if err != nil {
		return 0, err
	}
	var est map[string]float64
	if err := json.Unmarshal(data, &est); err != nil {
		return 0, err
	}
	a.feeMu.Lock()
	a.feeCache = est
	a.feeCacheAt = time.Now()
	a.feeMu.Unlock()
	return pickRate(est), nil
}

func (a *EsploraAdapter) SubscribeAddress(_ context.Context, address string) error {
	addr := strings.TrimSpace(address)
	if addr == "" {
		return nil
	}
	a.subsMu.Lock()
	defer a.subsMu.Unlock()
	if _, exists := a.subscribed[addr]; exists {
		return nil
	}
	if len(a.subscribed) >= a.maxSubs {
		return fmt.Errorf("subscription limit reached (%d)", a.maxSubs)
	}
	a.subscribed[addr] = struct{}{}
	return nil
}

func (a *EsploraAdapter) HealthCheck(ctx context.Context) (*ProviderHealth, error) {
	start := time.Now()
	height, err := a.GetBlockHeight(ctx)
	var tipHash string
	if err == nil {
		if tipData, hErr := a.doRequest(ctx, http.MethodGet, "/blocks/tip/hash", nil, ""); hErr == nil {
			tipHash = strings.TrimSpace(string(tipData))
		} else {
			err = hErr
		}
	}
	latency := time.Since(start).Milliseconds()
	h := &ProviderHealth{
		Name:          a.name,
		Kind:          a.kind,
		EndpointLabel: a.endpointLabel,
		Priority:      a.priority,
		LatencyMS:     latency,
		WSConnected:   a.IsWSConnected(),
		Capabilities:  a.Capabilities(),
		LastCheckedAt: time.Now().UTC(),
	}
	if err != nil {
		if errors.Is(err, ErrRateLimited) {
			h.Status = StatusRateLimited
		} else {
			h.Status = StatusUnhealthy
		}
		h.LastError = SanitizeProviderError(err, a.apiKey)
		return h, err
	}
	h.Status = StatusHealthy
	h.BlockHeight = height
	h.TipHash = tipHash
	h.HashConsistent = true
	return h, nil
}
