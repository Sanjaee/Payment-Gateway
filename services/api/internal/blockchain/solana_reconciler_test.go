package blockchain

import "testing"

func TestSolanaReconcilerTriggerBounded(t *testing.T) {
	r := NewSolanaReconciler(SolanaReconcilerConfig{Network: "devnet", WorkerCount: 2}, nil, nil, nil)
	for i := 0; i < 50; i++ {
		r.Trigger("slot")
	}
	if len(r.triggerCh) == 0 || len(r.triggerCh) > 8 {
		t.Fatalf("expected bounded solana trigger queue (1..8), got %d", len(r.triggerCh))
	}
}
