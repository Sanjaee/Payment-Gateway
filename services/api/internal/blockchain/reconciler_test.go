package blockchain

import (
	"testing"

	"btc-gateway/api/internal/provider"
)

func TestReconcilerTriggerCoalescingAndTxConversion(t *testing.T) {
	r := NewReconciler(ReconcilerConfig{
		Network:     "mainnet",
		WorkerCount: 2,
		QueueSize:   16,
	}, nil, nil, nil)

	// Flood triggers; must never block even beyond channel capacity.
	for i := 0; i < 100; i++ {
		r.Trigger("block")
	}
	if len(r.triggerCh) == 0 || len(r.triggerCh) > 8 {
		t.Fatalf("expected bounded trigger queue (1..8), got %d", len(r.triggerCh))
	}

	itx := ConvertProviderTx(provider.Transaction{
		TxID:    "abc123",
		RawHex:  "01000000",
		FeeSats: 420,
		VSize:   140,
		Inputs:  []provider.TxInput{{Vin: 0, PrevTxID: "prevtx", PrevVout: 1, Address: "bc1qfrom", ValueSats: 5000}},
		Outputs: []provider.TxOutput{{Vout: 0, ValueSats: 4580, ScriptPubKeyHex: "0014aabb", Address: "bc1qto"}},
	})
	if itx.TxID != "abc123" || itx.FeeSats != 420 || len(itx.Inputs) != 1 || len(itx.Outputs) != 1 {
		t.Fatalf("unexpected converted IndexedTx: %+v", itx)
	}
	if len(itx.Outputs[0].ScriptPubKey) != 4 {
		t.Fatalf("expected decoded scriptPubKey length 4, got %d", len(itx.Outputs[0].ScriptPubKey))
	}
}

func TestCanonicalWalletTxEvent(t *testing.T) {
	cases := map[string]string{
		"mempool":    "wallet.transaction.detected",
		"confirming": "wallet.transaction.confirming",
		"confirmed":  "wallet.transaction.confirmed",
		"replaced":   "wallet.transaction.replaced",
	}
	for status, want := range cases {
		if got := canonicalWalletTxEvent(status); got != want {
			t.Fatalf("canonicalWalletTxEvent(%q) = %q, want %q", status, got, want)
		}
	}
}
