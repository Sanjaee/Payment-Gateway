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
	"sync/atomic"
	"time"

	"btc-gateway/api/internal/bitcoin"
	"btc-gateway/api/internal/security"
)

// ExternalJSONRPCAdapter supports QuickNode, NOWNodes (RPC + optional Blockbook REST),
// and any generic authenticated Bitcoin JSON-RPC endpoint over HTTPS.
type ExternalJSONRPCAdapter struct {
	name          string
	kind          string
	network       string
	endpointURL   string
	blockbookURL  string
	apiKey        string
	rpcUser       string
	rpcPass       string
	endpointLabel string
	priority      int
	httpClient    *http.Client
	reqID         atomic.Int64
}

func NewExternalJSONRPCAdapter(cfg ProviderEntryConfig) (*ExternalJSONRPCAdapter, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(cfg.EndpointURL), "/")
	if endpoint == "" {
		return nil, errors.New("jsonrpc provider endpoint URL is required")
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("invalid jsonrpc endpoint URL: %q", RedactEndpointURL(endpoint))
	}
	if !cfg.AllowPrivate && strings.ToLower(u.Scheme) != "https" {
		return nil, errors.New("external jsonrpc provider must use https://")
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
		kind = "jsonrpc"
	}
	name := cfg.Name
	if name == "" {
		name = kind
	}
	priority := cfg.Priority
	if priority <= 0 {
		priority = 80
	}
	return &ExternalJSONRPCAdapter{
		name:          name,
		kind:          kind,
		network:       cfg.Network,
		endpointURL:   endpoint,
		blockbookURL:  strings.TrimRight(strings.TrimSpace(cfg.BlockbookURL), "/"),
		apiKey:        strings.TrimSpace(cfg.APIKey),
		rpcUser:       strings.TrimSpace(cfg.RPCUser),
		rpcPass:       strings.TrimSpace(cfg.RPCPass),
		endpointLabel: RedactEndpointURL(endpoint),
		priority:      priority,
		httpClient: &http.Client{
			Timeout:   timeout,
			Transport: transport,
		},
	}, nil
}

func (a *ExternalJSONRPCAdapter) Name() string          { return a.name }
func (a *ExternalJSONRPCAdapter) Kind() string          { return a.kind }
func (a *ExternalJSONRPCAdapter) EndpointLabel() string { return a.endpointLabel }
func (a *ExternalJSONRPCAdapter) Priority() int         { return a.priority }

func (a *ExternalJSONRPCAdapter) Capabilities() ProviderCapabilities {
	return ProviderCapabilities{
		SupportsWebSocket:     false,
		SupportsAddressIndex:  a.blockbookURL != "",
		SupportsMempoolAccept: true,
		SupportsBlockScan:     true,
		SupportsZMQ:           false,
		SupportsFeeEstimate:   true,
	}
}

func (a *ExternalJSONRPCAdapter) call(ctx context.Context, method string, params ...any) (json.RawMessage, error) {
	if params == nil {
		params = []any{}
	}
	payload := map[string]any{
		"jsonrpc": "2.0",
		"id":      a.reqID.Add(1),
		"method":  method,
		"params":  params,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.endpointURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if a.apiKey != "" {
		req.Header.Set("api-key", a.apiKey)
	}
	if a.rpcUser != "" || a.rpcPass != "" {
		req.SetBasicAuth(a.rpcUser, a.rpcPass)
	}

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("provider rpc request failed: %s", SanitizeProviderError(err, a.apiKey, a.rpcPass, a.endpointURL))
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, &rateLimitError{retryAfter: parseRetryAfter(resp.Header.Get("Retry-After")), msg: "http 429 rate limited"}
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("provider rpc http %d", resp.StatusCode)
	}

	var parsed struct {
		Result json.RawMessage   `json:"result"`
		Error  *bitcoin.RPCError `json:"error"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("decode rpc response: %w", err)
	}
	if parsed.Error != nil {
		return nil, parsed.Error
	}
	return parsed.Result, nil
}

func (a *ExternalJSONRPCAdapter) getBlockbookJSON(ctx context.Context, path string) ([]byte, error) {
	if a.blockbookURL == "" {
		return nil, ErrNotSupported
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.blockbookURL+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if a.apiKey != "" {
		req.Header.Set("api-key", a.apiKey)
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
		return nil, &rateLimitError{retryAfter: parseRetryAfter(resp.Header.Get("Retry-After")), msg: "http 429 rate limited"}
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("blockbook http %d", resp.StatusCode)
	}
	return data, nil
}

func (a *ExternalJSONRPCAdapter) GetBlockchainInfo(ctx context.Context) (*BlockchainInfo, error) {
	raw, err := a.call(ctx, "getblockchaininfo")
	if err != nil {
		return nil, err
	}
	var info bitcoin.BlockchainInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		return nil, err
	}
	out := &BlockchainInfo{
		Chain:                info.Chain,
		Blocks:               int64(info.Blocks),
		Headers:              int64(info.Headers),
		BestBlockHash:        info.BestBlockHash,
		VerificationProgress: info.VerificationProgress,
		InitialBlockDownload: info.InitialBlockDownload,
		Pruned:               info.Pruned,
		PruneHeight:          int64(info.PruneHeight),
		SizeOnDisk:           info.SizeOnDisk,
		MedianTime:           info.MedianTime,
		ProviderName:         a.name,
	}
	if mpRaw, err := a.call(ctx, "getmempoolinfo"); err == nil {
		var mp bitcoin.MempoolInfo
		if json.Unmarshal(mpRaw, &mp) == nil {
			out.MempoolTxs = mp.Size
			out.MempoolBytes = mp.Bytes
			out.MempoolUsageBytes = mp.Usage
			out.MempoolMaxBytes = mp.MaxMempool
		}
	}
	return out, nil
}

func (a *ExternalJSONRPCAdapter) GetBlockHeight(ctx context.Context) (int64, error) {
	raw, err := a.call(ctx, "getblockcount")
	if err != nil {
		return 0, err
	}
	var h int64
	return h, json.Unmarshal(raw, &h)
}

func (a *ExternalJSONRPCAdapter) GetBlockHash(ctx context.Context, height int64) (string, error) {
	raw, err := a.call(ctx, "getblockhash", height)
	if err != nil {
		return "", err
	}
	var hash string
	return hash, json.Unmarshal(raw, &hash)
}

func (a *ExternalJSONRPCAdapter) GetBalance(ctx context.Context, address string) (*Balance, error) {
	data, err := a.getBlockbookJSON(ctx, "/api/v2/address/"+url.PathEscape(address)+"?details=basic")
	if err != nil {
		return nil, err
	}
	var resp struct {
		Balance            string `json:"balance"`
		UnconfirmedBalance string `json:"unconfirmedBalance"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}
	conf, _ := strconv.ParseInt(resp.Balance, 10, 64)
	unconf, _ := strconv.ParseInt(resp.UnconfirmedBalance, 10, 64)
	return &Balance{
		Address:         address,
		ConfirmedSats:   conf,
		UnconfirmedSats: unconf,
		TotalSats:       conf + unconf,
	}, nil
}

func (a *ExternalJSONRPCAdapter) GetUTXOs(ctx context.Context, address string) ([]UTXO, error) {
	data, err := a.getBlockbookJSON(ctx, "/api/v2/utxo/"+url.PathEscape(address)+"?confirmed=false")
	if err != nil {
		return nil, err
	}
	var raw []struct {
		TxID          string `json:"txid"`
		Vout          uint32 `json:"vout"`
		Value         string `json:"value"`
		Height        int64  `json:"height"`
		Confirmations int64  `json:"confirmations"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	out := make([]UTXO, 0, len(raw))
	for _, r := range raw {
		val, _ := strconv.ParseInt(r.Value, 10, 64)
		out = append(out, UTXO{
			TxID:        r.TxID,
			Vout:        r.Vout,
			AmountSats:  val,
			Confirmed:   r.Confirmations > 0,
			BlockHeight: r.Height,
		})
	}
	return out, nil
}

func (a *ExternalJSONRPCAdapter) GetAddressTxs(ctx context.Context, address string) ([]Transaction, error) {
	data, err := a.getBlockbookJSON(ctx, "/api/v2/address/"+url.PathEscape(address)+"?details=txs&pageSize=25")
	if err != nil {
		return nil, err
	}
	var resp struct {
		Transactions []struct {
			TxID          string `json:"txid"`
			Hex           string `json:"hex"`
			VSize         int    `json:"vsize"`
			Fees          string `json:"fees"`
			BlockHeight   int64  `json:"blockHeight"`
			BlockHash     string `json:"blockHash"`
			BlockTime     int64  `json:"blockTime"`
			Confirmations int64  `json:"confirmations"`
			Vin           []struct {
				TxID      string   `json:"txid"`
				Vout      uint32   `json:"vout"`
				Addresses []string `json:"addresses"`
				Value     string   `json:"value"`
			} `json:"vin"`
			Vout []struct {
				N         uint32   `json:"n"`
				Value     string   `json:"value"`
				Hex       string   `json:"hex"`
				Addresses []string `json:"addresses"`
			} `json:"vout"`
		} `json:"transactions"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, err
	}
	out := make([]Transaction, 0, len(resp.Transactions))
	for _, r := range resp.Transactions {
		fee, _ := strconv.ParseInt(r.Fees, 10, 64)
		tx := Transaction{
			TxID:          r.TxID,
			RawHex:        r.Hex,
			VSize:         r.VSize,
			FeeSats:       fee,
			Confirmed:     r.Confirmations > 0,
			Confirmations: r.Confirmations,
			BlockHeight:   r.BlockHeight,
			BlockHash:     r.BlockHash,
			BlockTime:     r.BlockTime,
			Inputs:        make([]TxInput, 0, len(r.Vin)),
			Outputs:       make([]TxOutput, 0, len(r.Vout)),
		}
		for idx, vin := range r.Vin {
			if vin.TxID == "" {
				continue
			}
			val, _ := strconv.ParseInt(vin.Value, 10, 64)
			var addr string
			if len(vin.Addresses) > 0 {
				addr = vin.Addresses[0]
			}
			tx.Inputs = append(tx.Inputs, TxInput{
				Vin:       idx,
				PrevTxID:  vin.TxID,
				PrevVout:  vin.Vout,
				Address:   addr,
				ValueSats: val,
			})
		}
		for _, vout := range r.Vout {
			val, _ := strconv.ParseInt(vout.Value, 10, 64)
			var addr string
			if len(vout.Addresses) > 0 {
				addr = vout.Addresses[0]
			}
			tx.Outputs = append(tx.Outputs, TxOutput{
				Vout:            vout.N,
				ValueSats:       val,
				ScriptPubKeyHex: vout.Hex,
				Address:         addr,
			})
		}
		out = append(out, tx)
	}
	return out, nil
}

func (a *ExternalJSONRPCAdapter) GetTransaction(ctx context.Context, txid string) (*Transaction, error) {
	raw, err := a.call(ctx, "getrawtransaction", txid, true)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		bitcoin.VerboseTxEntry
		Confirmations int64  `json:"confirmations"`
		BlockHash     string `json:"blockhash"`
		BlockTime     int64  `json:"blocktime"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	out := &Transaction{
		TxID:          parsed.TxID,
		RawHex:        parsed.Hex,
		VSize:         parsed.VSize,
		FeeSats:       bitcoin.BtcFloatToSats(parsed.Fee),
		Confirmed:     parsed.Confirmations > 0,
		Confirmations: parsed.Confirmations,
		BlockHash:     parsed.BlockHash,
		BlockTime:     parsed.BlockTime,
		Inputs:        make([]TxInput, 0, len(parsed.Vin)),
		Outputs:       make([]TxOutput, 0, len(parsed.Vout)),
	}
	for idx, vin := range parsed.Vin {
		if vin.Coinbase != "" || vin.TxID == "" {
			continue
		}
		var val int64
		var addr string
		if vin.PrevOut != nil {
			val = bitcoin.BtcFloatToSats(vin.PrevOut.Value)
			addr = vin.PrevOut.ScriptPubKey.Address
		}
		out.Inputs = append(out.Inputs, TxInput{
			Vin:       idx,
			PrevTxID:  vin.TxID,
			PrevVout:  vin.Vout,
			Address:   addr,
			ValueSats: val,
		})
	}
	for _, vout := range parsed.Vout {
		out.Outputs = append(out.Outputs, TxOutput{
			Vout:            vout.N,
			ValueSats:       bitcoin.BtcFloatToSats(vout.Value),
			ScriptPubKeyHex: vout.ScriptPubKey.Hex,
			Address:         vout.ScriptPubKey.Address,
		})
	}
	return out, nil
}

func (a *ExternalJSONRPCAdapter) GetBlockVerbose(ctx context.Context, blockHash string) (*bitcoin.BlockVerbose, error) {
	raw, err := a.call(ctx, "getblock", blockHash, 2)
	if err != nil {
		return nil, err
	}
	var blk bitcoin.BlockVerbose
	if err := json.Unmarshal(raw, &blk); err != nil {
		return nil, err
	}
	return &blk, nil
}

func (a *ExternalJSONRPCAdapter) TestMempoolAccept(ctx context.Context, txHex string) (bool, string, error) {
	raw, err := a.call(ctx, "testmempoolaccept", []string{strings.TrimSpace(txHex)})
	if err != nil {
		return false, "", err
	}
	var list []bitcoin.MempoolAcceptResult
	if err := json.Unmarshal(raw, &list); err != nil {
		return false, "", err
	}
	if len(list) == 0 {
		return false, "empty testmempoolaccept response", nil
	}
	return list[0].Allowed, list[0].RejectReason, nil
}

func (a *ExternalJSONRPCAdapter) BroadcastTransaction(ctx context.Context, txHex string) (string, error) {
	raw, err := a.call(ctx, "sendrawtransaction", strings.TrimSpace(txHex))
	if err != nil {
		var rpcErr *bitcoin.RPCError
		if errors.As(err, &rpcErr) {
			return "", fmt.Errorf("%w: %s", ErrMempoolRejected, rpcErr.Message)
		}
		return "", err
	}
	var txid string
	return txid, json.Unmarshal(raw, &txid)
}

func (a *ExternalJSONRPCAdapter) EstimateSmartFeeSatPerVB(ctx context.Context, confTarget int) (int, error) {
	raw, err := a.call(ctx, "estimatesmartfee", confTarget)
	if err != nil {
		return 0, err
	}
	var resp struct {
		FeeRate float64 `json:"feerate"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return 0, err
	}
	if resp.FeeRate <= 0 {
		return 1, nil
	}
	satVB := int(resp.FeeRate*100000 + 0.5)
	if satVB < 1 {
		return 1, nil
	}
	return satVB, nil
}

func (a *ExternalJSONRPCAdapter) SubscribeAddress(_ context.Context, _ string) error {
	return ErrNotSupported
}

func (a *ExternalJSONRPCAdapter) HealthCheck(ctx context.Context) (*ProviderHealth, error) {
	start := time.Now()
	info, err := a.GetBlockchainInfo(ctx)
	latency := time.Since(start).Milliseconds()
	h := &ProviderHealth{
		Name:          a.name,
		Kind:          a.kind,
		EndpointLabel: a.endpointLabel,
		Priority:      a.priority,
		LatencyMS:     latency,
		Capabilities:  a.Capabilities(),
		LastCheckedAt: time.Now().UTC(),
	}
	if err != nil {
		if errors.Is(err, ErrRateLimited) {
			h.Status = StatusRateLimited
		} else {
			h.Status = StatusUnhealthy
		}
		h.LastError = SanitizeProviderError(err, a.apiKey, a.rpcPass, a.endpointURL)
		return h, err
	}
	h.Status = StatusHealthy
	h.BlockHeight = info.Blocks
	h.TipHash = info.BestBlockHash
	h.HashConsistent = true
	return h, nil
}
