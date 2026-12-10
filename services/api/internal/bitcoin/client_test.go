package bitcoin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRPCClientMockCalls(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "btcwallet" || pass != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req rpcRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		var result any
		switch req.Method {
		case "getblockchaininfo":
			result = BlockchainInfo{Chain: "regtest", Blocks: 105, Headers: 105, BestBlockHash: "0001", VerificationProgress: 1.0}
		case "estimatesmartfee":
			result = SmartFeeResult{FeeRate: 0.00002000} // 2 sat/vB
		case "testmempoolaccept":
			result = []MempoolAcceptResult{{TxID: "abcd", Allowed: true}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": result, "id": req.ID})
	}))
	defer srv.Close()

	client := NewRPCClient(srv.URL, "btcwallet", "secret")
	ctx := context.Background()

	info, err := client.GetBlockchainInfo(ctx)
	if err != nil || info.Blocks != 105 || info.Chain != "regtest" {
		t.Fatalf("unexpected info: %+v err=%v", info, err)
	}

	satVB, err := client.EstimateSmartFeeSatPerVB(ctx, 6)
	if err != nil || satVB != 2 {
		t.Fatalf("got sat/vB=%d err=%v, want 2", satVB, err)
	}

	acc, err := client.TestMempoolAccept(ctx, "02000000")
	if err != nil || !acc.Allowed {
		t.Fatalf("unexpected mempool accept: %+v err=%v", acc, err)
	}
}
