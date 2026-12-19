package provider

import (
	"context"
	"strings"
	"sync"
	"time"

	"btc-gateway/api/internal/solana"
)

// HeliusAdapter implements SolanaProvider for Helius HTTPS RPC + WebSocket.
type HeliusAdapter struct {
	name     string
	wsURL    string
	apiKey   string
	priority int
	client   *solana.Client

	mu          sync.RWMutex
	wsConnected bool
}

func NewHeliusAdapter(name, rpcURL, wsURL, apiKey string, priority int, allowPrivate bool) (*HeliusAdapter, error) {
	if name == "" {
		name = "helius"
	}
	if priority <= 0 {
		priority = 100
	}
	cli, err := solana.NewClient(solana.ClientConfig{
		EndpointURL:  rpcURL,
		APIKey:       apiKey,
		APIKeyQuery:  "api-key",
		AllowPrivate: allowPrivate,
		Timeout:      12 * time.Second,
	})
	if err != nil {
		return nil, err
	}
	return &HeliusAdapter{
		name:     name,
		wsURL:    strings.TrimSpace(wsURL),
		apiKey:   strings.TrimSpace(apiKey),
		priority: priority,
		client:   cli,
	}, nil
}

func (a *HeliusAdapter) Name() string          { return a.name }
func (a *HeliusAdapter) Kind() string          { return "helius" }
func (a *HeliusAdapter) EndpointLabel() string { return a.client.EndpointLabel() }
func (a *HeliusAdapter) WSURL() string         { return a.wsURL }
func (a *HeliusAdapter) Priority() int         { return a.priority }
func (a *HeliusAdapter) SetWSConnected(v bool) { a.mu.Lock(); a.wsConnected = v; a.mu.Unlock() }
func (a *HeliusAdapter) IsWSConnected() bool   { a.mu.RLock(); defer a.mu.RUnlock(); return a.wsConnected }

func (a *HeliusAdapter) GetSlot(ctx context.Context, c solana.Commitment) (uint64, error) {
	return a.client.GetSlot(ctx, c)
}
func (a *HeliusAdapter) GetLatestBlockhash(ctx context.Context, c solana.Commitment) (*solana.LatestBlockhash, error) {
	return a.client.GetLatestBlockhash(ctx, c)
}
func (a *HeliusAdapter) GetBalance(ctx context.Context, addr string, c solana.Commitment) (int64, error) {
	return a.client.GetBalance(ctx, addr, c)
}
func (a *HeliusAdapter) GetTokenAccountsByOwner(ctx context.Context, owner, mint string, c solana.Commitment) ([]solana.TokenAccountBalance, error) {
	return a.client.GetTokenAccountsByOwner(ctx, owner, mint, c)
}
func (a *HeliusAdapter) GetSignaturesForAddress(ctx context.Context, addr string, limit int, before, until string) ([]solana.SignatureInfo, error) {
	return a.client.GetSignaturesForAddress(ctx, addr, limit, before, until)
}
func (a *HeliusAdapter) GetSignatureStatuses(ctx context.Context, sigs []string) ([]*solana.SignatureStatus, error) {
	return a.client.GetSignatureStatuses(ctx, sigs)
}
func (a *HeliusAdapter) GetParsedTransaction(ctx context.Context, sig string, c solana.Commitment) (*solana.ParsedTransaction, error) {
	return a.client.GetParsedTransaction(ctx, sig, c)
}
func (a *HeliusAdapter) SendTransaction(ctx context.Context, txBase64 string) (string, error) {
	return a.client.SendTransaction(ctx, txBase64)
}

func (a *HeliusAdapter) HealthCheck(ctx context.Context) (*SolanaProviderHealth, error) {
	start := time.Now()
	confirmed, err := a.client.GetSlot(ctx, solana.CommitmentConfirmed)
	finalized := uint64(0)
	if err == nil {
		finalized, _ = a.client.GetSlot(ctx, solana.CommitmentFinalized)
	}
	h := &SolanaProviderHealth{
		Name:           a.name,
		Kind:           a.Kind(),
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
		h.LastError = SanitizeProviderError(err, a.apiKey)
		return h, err
	}
	h.Status = StatusHealthy
	return h, nil
}
