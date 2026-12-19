package provider

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"btc-gateway/api/internal/bitcoin"
)

type fakeProvider struct {
	mu       sync.Mutex
	name     string
	kind     string
	label    string
	priority int
	caps     ProviderCapabilities

	height     int64
	hashes     map[int64]string
	tipHash    string
	err        error
	txs        map[string][]Transaction
	broadcasts []string
	feeRate    int
	calls      int
}

func newFakeProvider(name string, priority int, height int64, hash string) *fakeProvider {
	return &fakeProvider{
		name:     name,
		kind:     "mempool",
		label:    "https://" + name + ".example.com",
		priority: priority,
		caps: ProviderCapabilities{
			SupportsWebSocket:     true,
			SupportsAddressIndex:  true,
			SupportsMempoolAccept: true,
			SupportsFeeEstimate:   true,
		},
		height:  height,
		tipHash: hash,
		hashes:  map[int64]string{height: hash},
		txs:     map[string][]Transaction{},
		feeRate: 5,
	}
}

func (f *fakeProvider) Name() string          { return f.name }
func (f *fakeProvider) Kind() string          { return f.kind }
func (f *fakeProvider) EndpointLabel() string { return f.label }
func (f *fakeProvider) Priority() int         { return f.priority }
func (f *fakeProvider) Capabilities() ProviderCapabilities {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.caps
}

func (f *fakeProvider) setState(height int64, hash string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.height = height
	f.tipHash = hash
	if hash != "" {
		f.hashes[height] = hash
	}
	f.err = err
}

func (f *fakeProvider) setHash(height int64, hash string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hashes[height] = hash
}

func (f *fakeProvider) GetBlockchainInfo(ctx context.Context) (*BlockchainInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return &BlockchainInfo{Chain: "main", Blocks: f.height, Headers: f.height, BestBlockHash: f.tipHash, ProviderName: f.name}, nil
}

func (f *fakeProvider) GetBlockHeight(ctx context.Context) (int64, error) {
	info, err := f.GetBlockchainInfo(ctx)
	if err != nil {
		return 0, err
	}
	return info.Blocks, nil
}

func (f *fakeProvider) GetBlockHash(ctx context.Context, height int64) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return "", f.err
	}
	if h, ok := f.hashes[height]; ok {
		return h, nil
	}
	return f.tipHash, nil
}

func (f *fakeProvider) GetBalance(ctx context.Context, address string) (*Balance, error) {
	return &Balance{Address: address, ConfirmedSats: 1000, TotalSats: 1000}, nil
}

func (f *fakeProvider) GetUTXOs(ctx context.Context, address string) ([]UTXO, error) {
	return nil, nil
}

func (f *fakeProvider) GetTransaction(ctx context.Context, txid string) (*Transaction, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	return &Transaction{TxID: txid, Confirmed: true, Confirmations: 2, BlockHeight: f.height, BlockHash: f.tipHash}, nil
}

func (f *fakeProvider) BroadcastTransaction(ctx context.Context, txHex string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return "", f.err
	}
	f.broadcasts = append(f.broadcasts, txHex)
	return "deadbeef", nil
}

func (f *fakeProvider) SubscribeAddress(ctx context.Context, address string) error { return nil }

func (f *fakeProvider) HealthCheck(ctx context.Context) (*ProviderHealth, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return &ProviderHealth{
			Name:          f.name,
			Kind:          f.kind,
			EndpointLabel: f.label,
			Priority:      f.priority,
			Capabilities:  f.caps,
		}, f.err
	}
	return &ProviderHealth{
		Name:          f.name,
		Kind:          f.kind,
		EndpointLabel: f.label,
		Priority:      f.priority,
		BlockHeight:   f.height,
		TipHash:       f.tipHash,
		Capabilities:  f.caps,
	}, nil
}

func (f *fakeProvider) GetAddressTxs(ctx context.Context, address string) ([]Transaction, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	return f.txs[address], nil
}

func (f *fakeProvider) GetBlockVerbose(ctx context.Context, blockHash string) (*bitcoin.BlockVerbose, error) {
	return nil, ErrNotSupported
}

func (f *fakeProvider) TestMempoolAccept(ctx context.Context, txHex string) (bool, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return false, "", f.err
	}
	return true, "", nil
}

func (f *fakeProvider) EstimateSmartFeeSatPerVB(ctx context.Context, confTarget int) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return 0, f.err
	}
	return f.feeRate, nil
}

func TestManagerFailoverAndRecovery(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	p1 := newFakeProvider("quicknode", 100, 880000, "hash-a")
	p2 := newFakeProvider("nownodes", 80, 880000, "hash-a")
	p3 := newFakeProvider("mempool", 60, 880000, "hash-a")

	var failovers []FailoverEvent
	mgr := NewManager(ManagerConfig{
		Network:          "mainnet",
		Mode:             "multi",
		MaxLagBlocks:     2,
		SwitchCooldown:   10 * time.Second,
		HysteresisMargin: 2,
		FailureThreshold: 1,
		CircuitCooldown:  5 * time.Second,
		OnFailover: func(_ context.Context, evt FailoverEvent) {
			failovers = append(failovers, evt)
		},
	}, []BitcoinProvider{p1, p2, p3})
	mgr.nowFn = func() time.Time { return now }

	snap := mgr.EvaluateAll(context.Background())
	if snap.ActiveProvider != "quicknode" {
		t.Fatalf("expected quicknode active initially, got %s", snap.ActiveProvider)
	}

	// Simulate primary outage -> immediate failover to nownodes.
	now = now.Add(5 * time.Second)
	p1.setState(880000, "hash-a", errors.New("connection refused"))
	snap = mgr.EvaluateAll(context.Background())
	if snap.ActiveProvider != "nownodes" {
		t.Fatalf("expected failover to nownodes, got %s", snap.ActiveProvider)
	}
	if snap.FailoverCount != 1 || len(failovers) != 1 {
		t.Fatalf("expected 1 failover event, got count=%d len=%d", snap.FailoverCount, len(failovers))
	}

	// Simulate rate limit (429) on nownodes -> immediate failover to mempool.
	now = now.Add(5 * time.Second)
	p2.setState(880000, "hash-a", &rateLimitError{retryAfter: 30 * time.Second})
	snap = mgr.EvaluateAll(context.Background())
	if snap.ActiveProvider != "mempool" {
		t.Fatalf("expected failover to mempool on 429, got %s", snap.ActiveProvider)
	}

	// Recover primary with sustained healthy probes (flushing rolling window) -> promotes back to quicknode.
	p1.setState(880001, "hash-b", nil)
	p3.setState(880001, "hash-b", nil)
	for i := 0; i < 22; i++ {
		now = now.Add(15 * time.Second)
		snap = mgr.EvaluateAll(context.Background())
	}
	if snap.ActiveProvider != "quicknode" {
		t.Fatalf("expected recovery promotion to quicknode, got %s (providers=%+v)", snap.ActiveProvider, snap.Providers)
	}
}

func TestManagerDetectsStaleAndInconsistentProviders(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	p1 := newFakeProvider("quicknode", 100, 880000, "hash-bad")
	p2 := newFakeProvider("nownodes", 80, 880000, "hash-good")
	p3 := newFakeProvider("mempool", 60, 880000, "hash-good")

	mgr := NewManager(ManagerConfig{
		Network:          "mainnet",
		Mode:             "multi",
		MaxLagBlocks:     2,
		SwitchCooldown:   10 * time.Second,
		HysteresisMargin: 10,
	}, []BitcoinProvider{p1, p2, p3})
	mgr.nowFn = func() time.Time { return now }

	snap := mgr.EvaluateAll(context.Background())
	if snap.ActiveProvider != "nownodes" {
		t.Fatalf("expected inconsistent quicknode to be skipped in favor of nownodes, got %s", snap.ActiveProvider)
	}
	for _, p := range snap.Providers {
		if p.Name == "quicknode" {
			if p.Status != StatusInconsistent || p.HashConsistent || p.Score != 0 {
				t.Fatalf("expected quicknode inconsistent with score 0, got %+v", p)
			}
		}
	}

	// Make p2 stale (10 blocks behind p3) -> should degrade p2 and switch to p3.
	p1.setState(880010, "hash-tip", nil)
	p1.setHash(880000, "hash-good")
	p2.setState(880000, "hash-good", nil)
	p3.setState(880010, "hash-tip", nil)
	p3.setHash(880000, "hash-good")
	now = now.Add(20 * time.Second)
	snap = mgr.EvaluateAll(context.Background())
	for _, p := range snap.Providers {
		if p.Name == "nownodes" && (p.LagBlocks != 10 || p.Status != StatusDegraded) {
			t.Fatalf("expected nownodes stale/degraded with lag=10, got %+v", p)
		}
	}
}

func TestManagerHysteresisPreventsFlapping(t *testing.T) {
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	p1 := newFakeProvider("primary", 100, 880000, "hash-ok")
	p2 := newFakeProvider("backup", 90, 880000, "hash-ok")

	mgr := NewManager(ManagerConfig{
		Network:          "mainnet",
		Mode:             "multi",
		SwitchCooldown:   60 * time.Second,
		HysteresisMargin: 15,
	}, []BitcoinProvider{p1, p2})
	mgr.nowFn = func() time.Time { return now }

	// Fail primary once -> switches to backup.
	p1.setState(880000, "hash-ok", errors.New("timeout"))
	snap := mgr.EvaluateAll(context.Background())
	if snap.ActiveProvider != "backup" {
		t.Fatalf("expected backup, got %s", snap.ActiveProvider)
	}

	// Primary recovers immediately, but score delta < hysteresis & inside cooldown -> stay on backup.
	p1.setState(880000, "hash-ok", nil)
	now = now.Add(10 * time.Second)
	snap = mgr.EvaluateAll(context.Background())
	if snap.ActiveProvider != "backup" {
		t.Fatalf("expected hysteresis to keep backup active, got %s", snap.ActiveProvider)
	}
}

func TestVerifyBlockHashAndTransparentRetry(t *testing.T) {
	p1 := newFakeProvider("p1", 100, 880000, "hash-1")
	p2 := newFakeProvider("p2", 80, 880000, "hash-1")

	mgr := NewManager(ManagerConfig{Network: "mainnet", Mode: "multi"}, []BitcoinProvider{p1, p2})
	ok, err := mgr.VerifyBlockHash(context.Background(), 880000, "hash-1")
	if !ok || err != nil {
		t.Fatalf("expected verified block hash, got ok=%v err=%v", ok, err)
	}

	p2.setHash(880000, "hash-conflict")
	ok, err = mgr.VerifyBlockHash(context.Background(), 880000, "hash-1")
	if ok || !errors.Is(err, ErrInconsistentChain) {
		t.Fatalf("expected ErrInconsistentChain, got ok=%v err=%v", ok, err)
	}

	// Transparent failover on broadcast/tx lookup when primary fails.
	p1.setState(880000, "hash-1", errors.New("503 unavailable"))
	txid, err := mgr.BroadcastTransaction(context.Background(), "01000000")
	if err != nil || txid != "deadbeef" {
		t.Fatalf("expected failover broadcast success, got txid=%q err=%v", txid, err)
	}
}

func TestSecretRedactionAndCircuitBreaker(t *testing.T) {
	redacted := RedactEndpointURL("https://user:pass@my-node.btc.quiknode.pro/supersecrettoken12345/?key=abc")
	if strings.Contains(redacted, "supersecrettoken") || strings.Contains(redacted, "user:pass") || strings.Contains(redacted, "abc") {
		t.Fatalf("endpoint redaction leaked secret: %q", redacted)
	}
	if redacted != "https://my-node.btc.quiknode.pro" {
		t.Fatalf("unexpected redacted endpoint: %q", redacted)
	}

	sanitized := SanitizeProviderError(errors.New("failed calling secret-api-key-999"), "secret-api-key-999")
	if strings.Contains(sanitized, "secret-api-key-999") {
		t.Fatalf("error sanitizer leaked secret: %q", sanitized)
	}

	now := time.Now()
	cb := NewCircuitBreaker(2, 10*time.Second)
	cb.RecordFailure(now, false, 0)
	if !cb.Allow(now) {
		t.Fatal("circuit should stay closed after 1 failure")
	}
	cb.RecordFailure(now, false, 0)
	if cb.Allow(now.Add(2 * time.Second)) {
		t.Fatal("circuit should be open after reaching threshold")
	}
	if !cb.Allow(now.Add(11 * time.Second)) {
		t.Fatal("circuit should transition to half-open after cooldown")
	}
	cb.RecordSuccess(50 * time.Millisecond)
	state, _, _, _, _, _ := cb.Stats(now.Add(12 * time.Second))
	if state != CircuitClosed {
		t.Fatalf("expected closed after success, got %s", state)
	}

	if d := ExponentialBackoff(5, time.Second, 10*time.Second); d != 10*time.Second {
		t.Fatalf("expected capped backoff 10s, got %v", d)
	}
}
