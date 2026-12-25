package provider

import (
	"context"
	"errors"
	"log/slog"
	"math/big"
	"sync"
	"time"

	"btc-gateway/api/internal/config"
	"btc-gateway/api/internal/evm"
)

var ErrNoHealthyEVMProvider = errors.New("no healthy hyperevm provider available")

type HyperEVMProviderHealth struct {
	Name          string         `json:"name"`
	EndpointLabel string         `json:"endpoint_label"`
	Priority      int            `json:"priority"`
	Status        ProviderStatus `json:"status"`
	Score         int            `json:"score"`
	ChainID       int64          `json:"chain_id"`
	BlockNumber   uint64         `json:"block_number"`
	LatencyMS     int64          `json:"latency_ms"`
	CircuitState  CircuitState   `json:"circuit_state"`
	RequestsTotal int64          `json:"requests_total"`
	RequestsFail  int64          `json:"requests_failed"`
	LastError     string         `json:"last_error,omitempty"`
	IsActive      bool           `json:"is_active"`
	LastCheckedAt time.Time      `json:"last_checked_at"`
}

type HyperEVMManagerSnapshot struct {
	Mode            string                   `json:"mode"`
	Network         string                   `json:"network"`
	ChainID         int64                    `json:"chain_id"`
	ActiveProvider  string                   `json:"active_provider"`
	VerifiedBlock   uint64                   `json:"verified_block"`
	HealthyCount    int                      `json:"healthy_count"`
	TotalCount      int                      `json:"total_count"`
	FailoverCount   int64                    `json:"failover_count"`
	Providers       []HyperEVMProviderHealth `json:"providers"`
	UpdatedAt       time.Time                `json:"updated_at"`
}

type evmProviderEntry struct {
	client   *evm.Client
	priority int
	breaker  *CircuitBreaker
	health   HyperEVMProviderHealth
}

type HyperEVMManagerConfig struct {
	Mode           string
	Network        string
	ChainID        int64
	MaxBlockLag    uint64
	HealthInterval time.Duration
	Logger         *slog.Logger
	OnHealthUpdate func(ctx context.Context, snap HyperEVMManagerSnapshot)
	OnFailover     func(ctx context.Context, evt FailoverEvent)
}

type HyperEVMManager struct {
	cfg     HyperEVMManagerConfig
	logger  *slog.Logger
	mu      sync.RWMutex
	entries []*evmProviderEntry
	active  string
	vBlock  uint64
	fails   int64
	updated time.Time
}

func NewHyperEVMManager(cfg HyperEVMManagerConfig) *HyperEVMManager {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.HealthInterval <= 0 {
		cfg.HealthInterval = 20 * time.Second
	}
	if cfg.MaxBlockLag == 0 {
		cfg.MaxBlockLag = 50
	}
	if cfg.ChainID == 0 {
		if id, ok := evm.ChainIDForNetwork(cfg.Network); ok {
			cfg.ChainID = id
		}
	}
	return &HyperEVMManager{
		cfg:     cfg,
		logger:  cfg.Logger,
		updated: time.Now().UTC(),
	}
}

func (m *HyperEVMManager) AddProvider(client *evm.Client, priority int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries = append(m.entries, &evmProviderEntry{
		client:   client,
		priority: priority,
		breaker:  NewCircuitBreaker(3, 30*time.Second),
		health: HyperEVMProviderHealth{
			Name:          client.Name(),
			EndpointLabel: client.EndpointLabel(),
			Priority:      priority,
			Status:        StatusUnhealthy,
			CircuitState:  CircuitClosed,
		},
	})
	if m.active == "" {
		m.active = client.Name()
	}
}

func (m *HyperEVMManager) Mode() string    { return m.cfg.Mode }
func (m *HyperEVMManager) Network() string { return m.cfg.Network }
func (m *HyperEVMManager) ChainID() int64  { return m.cfg.ChainID }

func (m *HyperEVMManager) Snapshot() HyperEVMManagerSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	provs := make([]HyperEVMProviderHealth, 0, len(m.entries))
	healthy := 0
	now := time.Now().UTC()
	for _, e := range m.entries {
		h := e.health
		h.IsActive = e.client.Name() == m.active
		st, _, _, _, _, _ := e.breaker.Stats(now)
		h.CircuitState = st
		if h.Status == StatusHealthy {
			healthy++
		}
		provs = append(provs, h)
	}
	return HyperEVMManagerSnapshot{
		Mode:           m.cfg.Mode,
		Network:        m.cfg.Network,
		ChainID:        m.cfg.ChainID,
		ActiveProvider: m.active,
		VerifiedBlock:  m.vBlock,
		HealthyCount:   healthy,
		TotalCount:     len(provs),
		FailoverCount:  m.fails,
		Providers:      provs,
		UpdatedAt:      m.updated,
	}
}

func (m *HyperEVMManager) CheckAll(ctx context.Context) HyperEVMManagerSnapshot {
	m.mu.RLock()
	entries := append([]*evmProviderEntry(nil), m.entries...)
	m.mu.RUnlock()

	type probeResult struct {
		entry   *evmProviderEntry
		chainID int64
		block   uint64
		latency int64
		err     error
	}
	results := make([]probeResult, len(entries))
	var wg sync.WaitGroup
	for i, e := range entries {
		wg.Add(1)
		go func(idx int, ent *evmProviderEntry) {
			defer wg.Done()
			start := time.Now()
			pCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			cid, err := ent.client.ChainID(pCtx)
			var blk uint64
			if err == nil {
				if m.cfg.ChainID > 0 && cid != m.cfg.ChainID {
					err = errors.New("chain id mismatch")
				} else {
					blk, err = ent.client.BlockNumber(pCtx)
				}
			}
			results[idx] = probeResult{
				entry:   ent,
				chainID: cid,
				block:   blk,
				latency: time.Since(start).Milliseconds(),
				err:     err,
			}
		}(i, e)
	}
	wg.Wait()

	var maxBlock uint64
	for _, r := range results {
		if r.err == nil && r.block > maxBlock {
			maxBlock = r.block
		}
	}

	m.mu.Lock()
	now := time.Now().UTC()
	bestName := ""
	bestScore := -1
	prevActive := m.active
	var prevScore int

	for _, r := range results {
		e := r.entry
		e.health.LastCheckedAt = now
		e.health.LatencyMS = r.latency
		e.health.RequestsTotal++
		if r.err != nil {
			e.breaker.RecordFailure(now, false, 0)
			e.health.RequestsFail++
			e.health.LastError = r.err.Error()
			e.health.Status = StatusUnhealthy
			e.health.Score = 0
		} else {
			e.breaker.RecordSuccess(time.Duration(r.latency) * time.Millisecond)
			e.health.ChainID = r.chainID
			e.health.BlockNumber = r.block
			e.health.LastError = ""
			lag := uint64(0)
			if maxBlock > r.block {
				lag = maxBlock - r.block
			}
			if lag > m.cfg.MaxBlockLag {
				e.health.Status = StatusDegraded
				e.health.Score = 40
			} else {
				score := 70 + (e.priority / 5)
				if r.latency < 300 {
					score += 10
				} else if r.latency < 800 {
					score += 5
				}
				if score > 100 {
					score = 100
				}
				e.health.Status = StatusHealthy
				e.health.Score = score
			}
		}
		st, _, _, _, _, _ := e.breaker.Stats(now)
		e.health.CircuitState = st
		if e.client.Name() == prevActive {
			prevScore = e.health.Score
		}
		if e.health.Status == StatusHealthy && e.health.Score > bestScore {
			bestScore = e.health.Score
			bestName = e.client.Name()
		}
	}

	if maxBlock > 0 {
		m.vBlock = maxBlock
	}
	var failoverEvt *FailoverEvent
	if bestName != "" && bestName != prevActive {
		m.active = bestName
		m.fails++
		failoverEvt = &FailoverEvent{
			Network:        m.cfg.Network,
			FromProvider:   prevActive,
			ToProvider:     bestName,
			Reason:         "health_score_switch",
			FromScore:      prevScore,
			ToScore:        bestScore,
			VerifiedHeight: int64(m.vBlock),
		}
	}
	m.updated = now
	m.mu.Unlock()

	snap := m.Snapshot()
	if failoverEvt != nil && m.cfg.OnFailover != nil {
		m.cfg.OnFailover(ctx, *failoverEvt)
	}
	if m.cfg.OnHealthUpdate != nil {
		m.cfg.OnHealthUpdate(ctx, snap)
	}
	return snap
}

func (m *HyperEVMManager) RunHealthLoop(ctx context.Context) {
	if m.cfg.Mode == "disabled" {
		return
	}
	m.CheckAll(ctx)
	ticker := time.NewTicker(m.cfg.HealthInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.CheckAll(ctx)
		}
	}
}

func (m *HyperEVMManager) orderedClients() []*evmProviderEntry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	now := time.Now().UTC()
	out := make([]*evmProviderEntry, 0, len(m.entries))
	for _, e := range m.entries {
		if e.client.Name() == m.active && e.breaker.Allow(now) {
			out = append(out, e)
		}
	}
	for _, e := range m.entries {
		if e.client.Name() != m.active && e.breaker.Allow(now) {
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		out = append(out, m.entries...)
	}
	return out
}

func (m *HyperEVMManager) execWithFailover(ctx context.Context, fn func(c *evm.Client) error) (string, error) {
	if m.cfg.Mode == "disabled" {
		return "", ErrNoHealthyEVMProvider
	}
	clients := m.orderedClients()
	if len(clients) == 0 {
		return "", ErrNoHealthyEVMProvider
	}
	var lastErr error
	for _, e := range clients {
		start := time.Now()
		err := fn(e.client)
		if err == nil {
			e.breaker.RecordSuccess(time.Since(start))
			return e.client.Name(), nil
		}
		lastErr = err
		e.breaker.RecordFailure(time.Now().UTC(), false, 0)
	}
	if lastErr == nil {
		lastErr = ErrNoHealthyEVMProvider
	}
	return "", lastErr
}

func (m *HyperEVMManager) BlockNumber(ctx context.Context) (uint64, error) {
	var blk uint64
	_, err := m.execWithFailover(ctx, func(c *evm.Client) error {
		v, e := c.BlockNumber(ctx)
		if e == nil {
			blk = v
		}
		return e
	})
	return blk, err
}

func (m *HyperEVMManager) GetBalance(ctx context.Context, addr string) (*big.Int, error) {
	var bal *big.Int
	_, err := m.execWithFailover(ctx, func(c *evm.Client) error {
		v, e := c.GetBalance(ctx, addr)
		if e == nil {
			bal = v
		}
		return e
	})
	return bal, err
}

func (m *HyperEVMManager) GetTransactionCount(ctx context.Context, addr string, tag string) (uint64, error) {
	var nonce uint64
	_, err := m.execWithFailover(ctx, func(c *evm.Client) error {
		v, e := c.GetTransactionCount(ctx, addr, tag)
		if e == nil {
			nonce = v
		}
		return e
	})
	return nonce, err
}

func (m *HyperEVMManager) GasPrice(ctx context.Context) (*big.Int, error) {
	var gp *big.Int
	_, err := m.execWithFailover(ctx, func(c *evm.Client) error {
		v, e := c.GasPrice(ctx)
		if e == nil {
			gp = v
		}
		return e
	})
	return gp, err
}

func (m *HyperEVMManager) MaxPriorityFeePerGas(ctx context.Context) (*big.Int, error) {
	var tip *big.Int
	_, err := m.execWithFailover(ctx, func(c *evm.Client) error {
		v, e := c.MaxPriorityFeePerGas(ctx)
		if e == nil {
			tip = v
		}
		return e
	})
	return tip, err
}

func (m *HyperEVMManager) GetBlockByNumber(ctx context.Context, blockNum uint64) (*evm.Block, string, error) {
	var blk *evm.Block
	prov, err := m.execWithFailover(ctx, func(c *evm.Client) error {
		v, e := c.GetBlockByNumber(ctx, blockNum)
		if e == nil {
			blk = v
		}
		return e
	})
	return blk, prov, err
}

func (m *HyperEVMManager) GetTransactionReceipt(ctx context.Context, txHash string) (*evm.TxReceipt, error) {
	var rcpt *evm.TxReceipt
	_, err := m.execWithFailover(ctx, func(c *evm.Client) error {
		v, e := c.GetTransactionReceipt(ctx, txHash)
		if e == nil {
			rcpt = v
		}
		return e
	})
	return rcpt, err
}

func (m *HyperEVMManager) SendRawTransaction(ctx context.Context, rawHex string) (string, error) {
	var hash string
	_, err := m.execWithFailover(ctx, func(c *evm.Client) error {
		v, e := c.SendRawTransaction(ctx, rawHex)
		if e == nil {
			hash = v
		}
		return e
	})
	return hash, err
}

func BuildHyperEVMManagerFromConfig(cfg config.Config, logger *slog.Logger, opts ...func(*HyperEVMManagerConfig)) (*HyperEVMManager, error) {
	mode := cfg.HypeProviderMode
	if mode == "" {
		mode = "disabled"
	}
	net := evm.NormalizeNetwork(cfg.HypeNetwork)
	if net == "" {
		net = "testnet"
	}
	chainID, _ := evm.ChainIDForNetwork(net)
	mc := HyperEVMManagerConfig{
		Mode:        mode,
		Network:     net,
		ChainID:     chainID,
		MaxBlockLag: cfg.HypeMaxBlockLag,
		Logger:      logger,
	}
	for _, fn := range opts {
		fn(&mc)
	}
	mgr := NewHyperEVMManager(mc)
	if mode == "disabled" {
		return mgr, nil
	}
	if cfg.HypePrimaryRPCURL != "" {
		c, err := evm.NewClient("hyperliquid-rpc", cfg.HypePrimaryRPCURL, 12*time.Second)
		if err != nil {
			return nil, err
		}
		mgr.AddProvider(c, 100)
	}
	if cfg.HypeBackupRPCURL != "" && cfg.HypeBackupRPCURL != cfg.HypePrimaryRPCURL {
		c, err := evm.NewClient("hyperliquid-backup", cfg.HypeBackupRPCURL, 12*time.Second)
		if err != nil {
			return nil, err
		}
		mgr.AddProvider(c, 70)
	}
	return mgr, nil
}
