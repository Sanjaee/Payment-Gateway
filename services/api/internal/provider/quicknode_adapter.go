package provider

import (
	"context"
	"strings"
	"sync"
	"time"

	"btc-gateway/api/internal/solana"
)

// QuickNodeSolanaAdapter implements SolanaProvider for QuickNode, Triton, and generic HTTPS Solana RPC endpoints.
type QuickNodeSolanaAdapter struct {
	name     string
	kind     string
	wsURL    string
	priority int
	client   *solana.Client

	mu          sync.RWMutex
	wsConnected bool
}

func NewQuickNodeSolanaAdapter(name, kind, rpcURL, wsURL, apiKey, apiKeyHeader string, priority int, allowPrivate bool) (*QuickNodeSolanaAdapter, error) {
	if kind == "" {
		kind = "quicknode"
	}
	if name == "" {
		name = kind
	}
	if priority <= 0 {
		priority = 80
	}
	cli, err := solana.NewClient(solana.ClientConfig{
		EndpointURL:  rpcURL,
		APIKey:       apiKey,
		APIKeyHeader: apiKeyHeader,
		AllowPrivate: allowPrivate,
		Timeout:      12 * time.Second,
	})
	if err != nil {
		return nil, err
	}
	return &QuickNodeSolanaAdapter{
		name:     name,
		kind:     kind,
		wsURL:    strings.TrimSpace(wsURL),
		priority: priority,
		client:   cli,
	}, nil
}

func (a *QuickNodeSolanaAdapter) Name() string          { return a.name }
func (a *QuickNodeSolanaAdapter) Kind() string          { return a.kind }
func (a *QuickNodeSolanaAdapter) EndpointLabel() string { return a.client.EndpointLabel() }
func (a *QuickNodeSolanaAdapter) WSURL() string         { return a.wsURL }
func (a *QuickNodeSolanaAdapter) Priority() int         { return a.priority }
func (a *QuickNodeSolanaAdapter) SetWSConnected(v bool) { a.mu.Lock(); a.wsConnected = v; a.mu.Unlock() }
func (a *QuickNodeSolanaAdapter) IsWSConnected() bool   { a.mu.RLock(); defer a.mu.RUnlock(); return a.wsConnected }

func (a *QuickNodeSolanaAdapter) GetSlot(ctx context.Context, c solana.Commitment) (uint64, error) {
	return a.client.GetSlot(ctx, c)
}
func (a *QuickNodeSolanaAdapter) GetLatestBlockhash(ctx context.Context, c solana.Commitment) (*solana.LatestBlockhash, error) {
	return a.client.GetLatestBlockhash(ctx, c)
}
func (a *QuickNodeSolanaAdapter) GetBalance(ctx context.Context, addr string, c solana.Commitment) (int64, error) {
	return a.client.GetBalance(ctx, addr, c)
}
func (a *QuickNodeSolanaAdapter) GetTokenAccountsByOwner(ctx context.Context, owner, mint string, c solana.Commitment) ([]solana.TokenAccountBalance, error) {
	return a.client.GetTokenAccountsByOwner(ctx, owner, mint, c)
}
func (a *QuickNodeSolanaAdapter) GetSignaturesForAddress(ctx context.Context, addr string, limit int, before, until string) ([]solana.SignatureInfo, error) {
	return a.client.GetSignaturesForAddress(ctx, addr, limit, before, until)
}
func (a *QuickNodeSolanaAdapter) GetSignatureStatuses(ctx context.Context, sigs []string) ([]*solana.SignatureStatus, error) {
	return a.client.GetSignatureStatuses(ctx, sigs)
}
func (a *QuickNodeSolanaAdapter) GetParsedTransaction(ctx context.Context, sig string, c solana.Commitment) (*solana.ParsedTransaction, error) {
	return a.client.GetParsedTransaction(ctx, sig, c)
}
func (a *QuickNodeSolanaAdapter) SendTransaction(ctx context.Context, txBase64 string) (string, error) {
	return a.client.SendTransaction(ctx, txBase64)
}

func (a *QuickNodeSolanaAdapter) HealthCheck(ctx context.Context) (*SolanaProviderHealth, error) {
	start := time.Now()
	confirmed, err := a.client.GetSlot(ctx, solana.CommitmentConfirmed)
	finalized := uint64(0)
	if err == nil {
		finalized, _ = a.client.GetSlot(ctx, solana.CommitmentFinalized)
	}
	h := &SolanaProviderHealth{
		Name:           a.name,
		Kind:           a.kind,
		EndpointLabel:  a.client.EndpointLabel(),
		Priority:       a.priority,
		ConfirmedSlot:  confirmed,
		FinalizedSlot:  finalized,
		LatencyMS:      time.Since(start).Milliseconds(),
		WSConnected:    a.IsWSConnected(),
		SlotConsistent: true,
		LastCheckedAt:  time.Now().UTC(),
	}
	if err != nil {
		h.Status = StatusUnhealthy
		h.LastError = SanitizeProviderError(err)
		return h, err
	}
	h.Status = StatusHealthy
	return h, nil
}
