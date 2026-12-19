package provider

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEsploraAdapterMempoolContract(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/blocks/tip/height":
			_, _ = w.Write([]byte("880123"))
		case r.URL.Path == "/blocks/tip/hash":
			_, _ = w.Write([]byte("0000000000000000000abc"))
		case strings.HasPrefix(r.URL.Path, "/block-height/"):
			_, _ = w.Write([]byte("0000000000000000000abc"))
		case r.URL.Path == "/v1/fees/recommended":
			_ = json.NewEncoder(w).Encode(map[string]int{"fastestFee": 18, "halfHourFee": 12, "hourFee": 6, "economyFee": 4, "minimumFee": 2})
		case r.URL.Path == "/tx" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"))
		case r.URL.Path == "/address/bc1qratelimit":
			w.Header().Set("Retry-After", "45")
			w.WriteHeader(http.StatusTooManyRequests)
		case r.URL.Path == "/address/bc1qtest/txs":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"txid":   "tx-1",
					"size":   200,
					"weight": 560,
					"fee":    500,
					"status": map[string]any{"confirmed": true, "block_height": 880120, "block_hash": "bh-1", "block_time": 1700000000},
					"vin":    []map[string]any{{"txid": "prev-1", "vout": 0, "prevout": map[string]any{"value": 2000, "scriptpubkey_address": "bc1qsender"}}},
					"vout":   []map[string]any{{"value": 1500, "scriptpubkey": "0014abcd", "scriptpubkey_address": "bc1qtest"}},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	adapter, err := NewEsploraAdapter(ProviderEntryConfig{
		Name:         "mempool-test",
		Kind:         "mempool",
		Network:      "mainnet",
		EndpointURL:  srv.URL,
		AllowPrivate: true,
		Priority:     60,
	})
	if err != nil {
		t.Fatalf("NewEsploraAdapter error: %v", err)
	}

	info, err := adapter.GetBlockchainInfo(context.Background())
	if err != nil || info.Blocks != 880123 || info.BestBlockHash != "0000000000000000000abc" {
		t.Fatalf("unexpected blockchain info: %+v err=%v", info, err)
	}
	fee, err := adapter.EstimateSmartFeeSatPerVB(context.Background(), 2)
	if err != nil || fee != 18 {
		t.Fatalf("expected fastestFee=18, got %d err=%v", fee, err)
	}
	txid, err := adapter.BroadcastTransaction(context.Background(), "01000000")
	if err != nil || txid != "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" {
		t.Fatalf("unexpected broadcast: %q err=%v", txid, err)
	}
	txs, err := adapter.GetAddressTxs(context.Background(), "bc1qtest")
	if err != nil || len(txs) != 1 || txs[0].BlockHeight != 880120 || !txs[0].Confirmed {
		t.Fatalf("unexpected address txs: %+v err=%v", txs, err)
	}
	if _, err := adapter.GetBalance(context.Background(), "bc1qratelimit"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected ErrRateLimited on 429, got %v", err)
	}
}

func TestExternalJSONRPCAdapterAndRegistry(t *testing.T) {
	rpcSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string `json:"method"`
			ID     any    `json:"id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch req.Method {
		case "getblockchaininfo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": req.ID,
				"result": map[string]any{
					"chain": "main", "blocks": 880200, "headers": 880200,
					"bestblockhash": "00000000rpc", "verificationprogress": 1.0,
				},
			})
		case "getblockhash":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": req.ID, "result": "00000000rpc"})
		case "sendrawtransaction":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": req.ID, "result": "txid-rpc-1"})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"id": req.ID, "error": map[string]any{"code": -32601, "message": "not found"}})
		}
	}))
	defer rpcSrv.Close()

	reg := NewDefaultRegistry()
	p, err := reg.Build(ProviderEntryConfig{
		Name:         "quicknode-test",
		Kind:         "quicknode",
		Network:      "mainnet",
		EndpointURL:  rpcSrv.URL,
		APIKey:       "secret-key",
		AllowPrivate: true,
		Priority:     100,
	})
	if err != nil {
		t.Fatalf("Registry build failed: %v", err)
	}

	info, err := p.GetBlockchainInfo(context.Background())
	if err != nil || info.Blocks != 880200 || info.BestBlockHash != "00000000rpc" {
		t.Fatalf("unexpected rpc info: %+v err=%v", info, err)
	}
	txid, err := p.BroadcastTransaction(context.Background(), "01000000")
	if err != nil || txid != "txid-rpc-1" {
		t.Fatalf("unexpected rpc broadcast: %q err=%v", txid, err)
	}

	// Verify HTTPS requirement when AllowPrivate is false.
	if _, err := reg.Build(ProviderEntryConfig{
		Name:        "insecure-prod",
		Kind:        "mempool",
		Network:     "mainnet",
		EndpointURL: "http://insecure.example.com",
	}); err == nil {
		t.Fatal("expected error when non-HTTPS external provider is configured")
	}
}
