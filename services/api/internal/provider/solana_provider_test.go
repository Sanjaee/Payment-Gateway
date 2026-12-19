package provider

import (
	"context"
	"errors"
	"testing"
	"time"

	"btc-gateway/api/internal/solana"
)

type fakeSolanaProvider struct {
	name     string
	priority int
	slot     uint64
	err      error
}

func (f *fakeSolanaProvider) Name() string          { return f.name }
func (f *fakeSolanaProvider) Kind() string          { return "helius" }
func (f *fakeSolanaProvider) EndpointLabel() string { return "https://" + f.name + ".example.com" }
func (f *fakeSolanaProvider) WSURL() string         { return "" }
func (f *fakeSolanaProvider) Priority() int         { return f.priority }
func (f *fakeSolanaProvider) GetSlot(context.Context, solana.Commitment) (uint64, error) {
	return f.slot, f.err
}
func (f *fakeSolanaProvider) GetLatestBlockhash(context.Context, solana.Commitment) (*solana.LatestBlockhash, error) {
	return &solana.LatestBlockhash{Blockhash: "bh"}, f.err
}
func (f *fakeSolanaProvider) GetBalance(context.Context, string, solana.Commitment) (int64, error) {
	return 1000, f.err
}
func (f *fakeSolanaProvider) GetTokenAccountsByOwner(context.Context, string, string, solana.Commitment) ([]solana.TokenAccountBalance, error) {
	return nil, f.err
}
func (f *fakeSolanaProvider) GetSignaturesForAddress(context.Context, string, int, string, string) ([]solana.SignatureInfo, error) {
	return nil, f.err
}
func (f *fakeSolanaProvider) GetSignatureStatuses(context.Context, []string) ([]*solana.SignatureStatus, error) {
	return nil, f.err
}
func (f *fakeSolanaProvider) GetParsedTransaction(context.Context, string, solana.Commitment) (*solana.ParsedTransaction, error) {
	return nil, f.err
}
func (f *fakeSolanaProvider) SendTransaction(context.Context, string) (string, error) {
	return "sig", f.err
}
func (f *fakeSolanaProvider) HealthCheck(context.Context) (*SolanaProviderHealth, error) {
	if f.err != nil {
		return &SolanaProviderHealth{Name: f.name, Kind: "helius", Priority: f.priority}, f.err
	}
	return &SolanaProviderHealth{
		Name:           f.name,
		Kind:           "helius",
		EndpointLabel:  f.EndpointLabel(),
		Priority:       f.priority,
		ConfirmedSlot:  f.slot,
		FinalizedSlot:  f.slot - 32,
		SlotConsistent: true,
	}, nil
}

func TestSolanaManagerFailoverAndIsolation(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	helius := &fakeSolanaProvider{name: "helius", priority: 100, slot: 310_000_100}
	qn := &fakeSolanaProvider{name: "quicknode", priority: 80, slot: 310_000_100}

	mgr := NewSolanaManager(SolanaManagerConfig{
		Network:          "mainnet-beta",
		Mode:             "multi",
		MaxSlotLag:       150,
		FailureThreshold: 1,
		CircuitCooldown:  5 * time.Second,
	}, []SolanaProvider{helius, qn})
	mgr.nowFn = func() time.Time { return now }

	snap := mgr.EvaluateAll(context.Background())
	if snap.ActiveProvider != "helius" || snap.HealthyCount != 2 {
		t.Fatalf("expected helius active & 2 healthy, got %+v", snap)
	}

	// Helius outage -> automatic failover to QuickNode.
	helius.err = errors.New("503 unavailable")
	now = now.Add(10 * time.Second)
	snap = mgr.EvaluateAll(context.Background())
	if snap.ActiveProvider != "quicknode" || snap.FailoverCount != 1 {
		t.Fatalf("expected failover to quicknode, got %+v", snap)
	}
}
