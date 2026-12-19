package provider

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"btc-gateway/api/internal/solana"
)

type Chain string

const (
	ChainBitcoin Chain = "bitcoin"
	ChainSolana  Chain = "solana"
)

type Network string

const (
	NetworkMainnet     Network = "mainnet"
	NetworkMainnetBeta Network = "mainnet-beta"
	NetworkSignet      Network = "signet"
	NetworkRegtest     Network = "regtest"
	NetworkDevnet      Network = "devnet"
)

// SolanaProvider defines the unified provider-independent abstraction for Solana RPC/WS backends
// (Helius, QuickNode, Triton, generic authenticated HTTPS RPC).
type SolanaProvider interface {
	Name() string
	Kind() string
	EndpointLabel() string
	WSURL() string
	Priority() int

	GetSlot(ctx context.Context, commitment solana.Commitment) (uint64, error)
	GetLatestBlockhash(ctx context.Context, commitment solana.Commitment) (*solana.LatestBlockhash, error)
	GetBalance(ctx context.Context, address string, commitment solana.Commitment) (int64, error)
	GetTokenAccountsByOwner(ctx context.Context, ownerAddress, mint string, commitment solana.Commitment) ([]solana.TokenAccountBalance, error)
	GetSignaturesForAddress(ctx context.Context, address string, limit int, before, until string) ([]solana.SignatureInfo, error)
	GetSignatureStatuses(ctx context.Context, sigs []string) ([]*solana.SignatureStatus, error)
	GetParsedTransaction(ctx context.Context, sig string, commitment solana.Commitment) (*solana.ParsedTransaction, error)
	SendTransaction(ctx context.Context, txBase64 string) (string, error)
	HealthCheck(ctx context.Context) (*SolanaProviderHealth, error)
}

type SolanaProviderHealth struct {
	Name           string         `json:"name"`
	Kind           string         `json:"kind"`
	EndpointLabel  string         `json:"endpoint_label"`
	Status         ProviderStatus `json:"status"`
	Score          int            `json:"score"`
	Priority       int            `json:"priority"`
	IsActive       bool           `json:"is_active"`
	ConfirmedSlot  uint64         `json:"confirmed_slot"`
	FinalizedSlot  uint64         `json:"finalized_slot"`
	LagSlots       uint64         `json:"lag_slots"`
	LatencyMS      int64          `json:"latency_ms"`
	WSConnected    bool           `json:"ws_connected"`
	SlotConsistent bool           `json:"slot_consistent"`
	CircuitState   CircuitState   `json:"circuit_state"`
	SuccessRate    float64        `json:"success_rate"`
	RequestsTotal  int64          `json:"requests_total"`
	RequestsFailed int64          `json:"requests_failed"`
	RateLimitHits  int64          `json:"rate_limit_hits"`
	LastError      string         `json:"last_error,omitempty"`
	LastCheckedAt  time.Time      `json:"last_checked_at"`
}

type SolanaManagerSnapshot struct {
	Chain          Chain                  `json:"chain"`
	Network        string                 `json:"network"`
	Mode           string                 `json:"mode"`
	ActiveProvider string                 `json:"active_provider"`
	VerifiedSlot   uint64                 `json:"verified_slot"`
	FinalizedSlot  uint64                 `json:"finalized_slot"`
	HealthyCount   int                    `json:"healthy_count"`
	TotalCount     int                    `json:"total_count"`
	FailoverCount  int64                  `json:"failover_count"`
	WSConnected    bool                   `json:"ws_connected"`
	Providers      []SolanaProviderHealth `json:"providers"`
	UpdatedAt      time.Time              `json:"updated_at"`
}

type SolanaManagerConfig struct {
	Network          string
	Mode             string // "multi" | "disabled"
	MaxSlotLag       uint64
	HealthInterval   time.Duration
	SwitchCooldown   time.Duration
	HysteresisMargin int
	FailureThreshold int
	CircuitCooldown  time.Duration
	Logger           *slog.Logger
	OnHealthUpdate   func(ctx context.Context, snap SolanaManagerSnapshot)
	OnFailover       func(ctx context.Context, evt FailoverEvent)
}

type managedSolanaProvider struct {
	provider SolanaProvider
	cb       *CircuitBreaker
	health   SolanaProviderHealth
}

// SolanaManager operates completely independently from the Bitcoin Manager:
// a Solana outage never affects Bitcoin and vice versa.
type SolanaManager struct {
	cfg           SolanaManagerConfig
	logger        *slog.Logger
	mu            sync.RWMutex
	entries       []*managedSolanaProvider
	activeName    string
	verifiedSlot  uint64
	finalizedSlot uint64
	lastSwitchAt  time.Time
	failoverCount atomic.Int64
	wsConnected   atomic.Bool
	nowFn         func() time.Time
}

func NewSolanaManager(cfg SolanaManagerConfig, providers []SolanaProvider) *SolanaManager {
	if cfg.MaxSlotLag == 0 {
		cfg.MaxSlotLag = 150
	}
	if cfg.HealthInterval <= 0 {
		cfg.HealthInterval = 20 * time.Second
	}
	if cfg.SwitchCooldown <= 0 {
		cfg.SwitchCooldown = 30 * time.Second
	}
	if cfg.HysteresisMargin <= 0 {
		cfg.HysteresisMargin = 10
	}
	if cfg.FailureThreshold <= 0 {
		cfg.FailureThreshold = 3
	}
	if cfg.CircuitCooldown <= 0 {
		cfg.CircuitCooldown = 30 * time.Second
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	entries := make([]*managedSolanaProvider, 0, len(providers))
	for _, p := range providers {
		if p == nil {
			continue
		}
		entries = append(entries, &managedSolanaProvider{
			provider: p,
			cb:       NewCircuitBreaker(cfg.FailureThreshold, cfg.CircuitCooldown),
			health: SolanaProviderHealth{
				Name:           p.Name(),
				Kind:           p.Kind(),
				EndpointLabel:  p.EndpointLabel(),
				Priority:       p.Priority(),
				Status:         StatusUnhealthy,
				SlotConsistent: true,
				CircuitState:   CircuitClosed,
			},
		})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].provider.Priority() > entries[j].provider.Priority()
	})
	active := ""
	if len(entries) > 0 {
		active = entries[0].provider.Name()
	}
	return &SolanaManager{
		cfg:        cfg,
		logger:     logger,
		entries:    entries,
		activeName: active,
		nowFn:      time.Now,
	}
}

func (m *SolanaManager) Network() string      { return m.cfg.Network }
func (m *SolanaManager) Mode() string         { return m.cfg.Mode }
func (m *SolanaManager) SetWSConnected(v bool) { m.wsConnected.Store(v) }
func (m *SolanaManager) IsWSConnected() bool  { return m.wsConnected.Load() }

func (m *SolanaManager) Providers() []SolanaProvider {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]SolanaProvider, 0, len(m.entries))
	for _, e := range m.entries {
		out = append(out, e.provider)
	}
	return out
}

func (m *SolanaManager) ActiveProviderName() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.activeName
}

func (m *SolanaManager) RunHealthLoop(ctx context.Context) {
	if len(m.entries) == 0 {
		return
	}
	m.EvaluateAll(ctx)
	ticker := time.NewTicker(m.cfg.HealthInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.EvaluateAll(ctx)
		}
	}
}

func (m *SolanaManager) EvaluateAll(ctx context.Context) SolanaManagerSnapshot {
	now := m.nowFn().UTC()
	m.mu.RLock()
	entries := append([]*managedSolanaProvider(nil), m.entries...)
	prevActive := m.activeName
	m.mu.RUnlock()

	type probeRes struct {
		entry  *managedSolanaProvider
		health SolanaProviderHealth
		err    error
	}
	results := make([]probeRes, len(entries))
	var wg sync.WaitGroup
	for i, e := range entries {
		wg.Add(1)
		go func(idx int, mp *managedSolanaProvider) {
			defer wg.Done()
			pCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			start := m.nowFn()
			h, err := mp.provider.HealthCheck(pCtx)
			lat := m.nowFn().Sub(start)
			if h == nil {
				h = &SolanaProviderHealth{
					Name:          mp.provider.Name(),
					Kind:          mp.provider.Kind(),
					EndpointLabel: mp.provider.EndpointLabel(),
					Priority:      mp.provider.Priority(),
				}
			}
			h.LatencyMS = lat.Milliseconds()
			h.LastCheckedAt = now
			if err != nil {
				var rle *solana.RateLimitError
				isRL := errors.As(err, &rle) || errors.Is(err, solana.ErrRateLimited)
				retryAfter := time.Duration(0)
				if isRL && rle != nil {
					retryAfter = rle.RetryAfter
				}
				mp.cb.RecordFailure(now, isRL, retryAfter)
				if isRL {
					h.Status = StatusRateLimited
				} else {
					h.Status = StatusUnhealthy
				}
				h.LastError = SanitizeProviderError(err)
			} else {
				mp.cb.RecordSuccess(lat)
				h.Status = StatusHealthy
				h.LastError = ""
			}
			results[idx] = probeRes{entry: mp, health: *h, err: err}
		}(i, e)
	}
	wg.Wait()

	var maxSlot, maxFinalized uint64
	for _, r := range results {
		if r.err == nil {
			if r.health.ConfirmedSlot > maxSlot {
				maxSlot = r.health.ConfirmedSlot
			}
			if r.health.FinalizedSlot > maxFinalized {
				maxFinalized = r.health.FinalizedSlot
			}
		}
	}

	var failoverEvt *FailoverEvent
	m.mu.Lock()
	var prevEntry, bestEntry *managedSolanaProvider
	for i := range results {
		r := &results[i]
		mp := r.entry
		cbState, succRate, total, failed, rlHits, _ := mp.cb.Stats(now)
		r.health.CircuitState = cbState
		r.health.SuccessRate = succRate
		r.health.RequestsTotal = total
		r.health.RequestsFailed = failed
		r.health.RateLimitHits = rlHits
		if maxSlot > 0 && r.health.ConfirmedSlot > 0 && maxSlot > r.health.ConfirmedSlot {
			r.health.LagSlots = maxSlot - r.health.ConfirmedSlot
		}
		r.health.SlotConsistent = (r.health.LagSlots <= m.cfg.MaxSlotLag)
		r.health.Score = computeSolanaScore(r.health, m.cfg.MaxSlotLag)
		if r.health.Status == StatusHealthy && r.health.LagSlots > m.cfg.MaxSlotLag {
			r.health.Status = StatusDegraded
			r.health.LastError = fmt.Sprintf("stale: %d slots behind tip", r.health.LagSlots)
		}
		mp.health = r.health
		if mp.provider.Name() == prevActive {
			prevEntry = mp
		}
		if mp.health.Status == StatusHealthy || (mp.health.Status == StatusDegraded && mp.health.Score >= 20) {
			if bestEntry == nil || mp.health.Score > bestEntry.health.Score ||
				(mp.health.Score == bestEntry.health.Score && mp.provider.Priority() > bestEntry.provider.Priority()) {
				bestEntry = mp
			}
		}
	}

	if maxSlot >= m.verifiedSlot && maxSlot > 0 {
		m.verifiedSlot = maxSlot
	}
	if maxFinalized >= m.finalizedSlot && maxFinalized > 0 {
		m.finalizedSlot = maxFinalized
	}

	if bestEntry != nil && bestEntry.provider.Name() != prevActive {
		shouldSwitch := false
		reason := ""
		if prevEntry == nil {
			shouldSwitch = true
			reason = "initial_selection"
		} else if prevEntry.health.Status == StatusUnhealthy ||
			prevEntry.health.Status == StatusRateLimited ||
			prevEntry.health.CircuitState == CircuitOpen {
			shouldSwitch = true
			reason = fmt.Sprintf("failover_%s", prevEntry.health.Status)
		} else if bestEntry.health.Score >= prevEntry.health.Score+m.cfg.HysteresisMargin &&
			(m.lastSwitchAt.IsZero() || now.Sub(m.lastSwitchAt) >= m.cfg.SwitchCooldown) {
			shouldSwitch = true
			reason = "higher_score_recovery"
		}
		if shouldSwitch {
			fromScore := 0
			if prevEntry != nil {
				fromScore = prevEntry.health.Score
			}
			m.activeName = bestEntry.provider.Name()
			m.lastSwitchAt = now
			if prevActive != "" && reason != "initial_selection" {
				m.failoverCount.Add(1)
			}
			evt := FailoverEvent{
				Network:        m.cfg.Network,
				FromProvider:   prevActive,
				ToProvider:     m.activeName,
				Reason:         reason,
				FromScore:      fromScore,
				ToScore:        bestEntry.health.Score,
				VerifiedHeight: int64(m.verifiedSlot),
				CreatedAt:      now,
			}
			failoverEvt = &evt
			m.logger.Warn("solana_provider_switched",
				slog.String("chain", "solana"),
				slog.String("network", m.cfg.Network),
				slog.String("from_provider", prevActive),
				slog.String("to_provider", m.activeName),
				slog.String("reason", reason),
				slog.Int("from_score", fromScore),
				slog.Int("to_score", bestEntry.health.Score),
				slog.Uint64("verified_slot", m.verifiedSlot),
			)
		}
	}

	for _, e := range m.entries {
		e.health.IsActive = (e.provider.Name() == m.activeName)
	}
	snap := m.snapshotLocked(now)
	m.mu.Unlock()

	if failoverEvt != nil && m.cfg.OnFailover != nil {
		m.cfg.OnFailover(ctx, *failoverEvt)
	}
	if m.cfg.OnHealthUpdate != nil {
		m.cfg.OnHealthUpdate(ctx, snap)
	}
	return snap
}

func computeSolanaScore(h SolanaProviderHealth, maxLag uint64) int {
	if h.Status == StatusUnhealthy || h.Status == StatusRateLimited || h.CircuitState == CircuitOpen {
		return 0
	}
	succPts := h.SuccessRate * 35.0
	latPts := 25.0
	if h.LatencyMS > 200 {
		excess := float64(h.LatencyMS - 200)
		latPts = max(0.0, 25.0-(excess/100.0))
	}
	freshPts := 25.0
	if h.LagSlots > maxLag {
		freshPts = 0
	} else if h.LagSlots > 0 {
		freshPts = max(0.0, 25.0-(float64(h.LagSlots)/float64(max(1, maxLag)))*20.0)
	}
	wsPts := 0.0
	if h.WSConnected {
		wsPts = 5.0
	}
	prioPts := float64(min(100, max(0, h.Priority))) / 10.0
	return min(100, max(0, int(succPts+latPts+freshPts+wsPts+prioPts+0.5)))
}

func (m *SolanaManager) Snapshot() SolanaManagerSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.snapshotLocked(m.nowFn().UTC())
}

func (m *SolanaManager) snapshotLocked(now time.Time) SolanaManagerSnapshot {
	provs := make([]SolanaProviderHealth, 0, len(m.entries))
	healthy := 0
	for _, e := range m.entries {
		h := e.health
		h.IsActive = (e.provider.Name() == m.activeName)
		if h.Status == StatusHealthy {
			healthy++
		}
		provs = append(provs, h)
	}
	return SolanaManagerSnapshot{
		Chain:          ChainSolana,
		Network:        m.cfg.Network,
		Mode:           m.cfg.Mode,
		ActiveProvider: m.activeName,
		VerifiedSlot:   m.verifiedSlot,
		FinalizedSlot:  m.finalizedSlot,
		HealthyCount:   healthy,
		TotalCount:     len(provs),
		FailoverCount:  m.failoverCount.Load(),
		WSConnected:    m.wsConnected.Load(),
		Providers:      provs,
		UpdatedAt:      now,
	}
}

func (m *SolanaManager) orderedCandidates() []*managedSolanaProvider {
	now := m.nowFn().UTC()
	m.mu.RLock()
	defer m.mu.RUnlock()
	var cands []*managedSolanaProvider
	for _, e := range m.entries {
		if e.cb.Allow(now) {
			cands = append(cands, e)
		}
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].provider.Name() == m.activeName {
			return true
		}
		if cands[j].provider.Name() == m.activeName {
			return false
		}
		if cands[i].health.Score != cands[j].health.Score {
			return cands[i].health.Score > cands[j].health.Score
		}
		return cands[i].provider.Priority() > cands[j].provider.Priority()
	})
	if len(cands) == 0 {
		cands = append(cands, m.entries...)
	}
	return cands
}

func execSolanaWithFailover[T any](m *SolanaManager, ctx context.Context, op func(context.Context, SolanaProvider) (T, error)) (T, string, error) {
	var zero T
	cands := m.orderedCandidates()
	if len(cands) == 0 {
		return zero, "", ErrNoHealthyProvider
	}
	var lastErr error
	for _, mp := range cands {
		start := m.nowFn()
		res, err := op(ctx, mp.provider)
		lat := m.nowFn().Sub(start)
		if err == nil {
			mp.cb.RecordSuccess(lat)
			return res, mp.provider.Name(), nil
		}
		var rle *solana.RateLimitError
		isRL := errors.As(err, &rle) || errors.Is(err, solana.ErrRateLimited)
		retry := time.Duration(0)
		if isRL && rle != nil {
			retry = rle.RetryAfter
		}
		mp.cb.RecordFailure(m.nowFn().UTC(), isRL, retry)
		lastErr = err
	}
	return zero, "", lastErr
}

func (m *SolanaManager) GetSlot(ctx context.Context, c solana.Commitment) (uint64, error) {
	v, _, err := execSolanaWithFailover(m, ctx, func(cc context.Context, p SolanaProvider) (uint64, error) {
		return p.GetSlot(cc, c)
	})
	return v, err
}

func (m *SolanaManager) GetLatestBlockhash(ctx context.Context, c solana.Commitment) (*solana.LatestBlockhash, error) {
	v, _, err := execSolanaWithFailover(m, ctx, func(cc context.Context, p SolanaProvider) (*solana.LatestBlockhash, error) {
		return p.GetLatestBlockhash(cc, c)
	})
	return v, err
}

func (m *SolanaManager) GetBalance(ctx context.Context, addr string, c solana.Commitment) (int64, error) {
	v, _, err := execSolanaWithFailover(m, ctx, func(cc context.Context, p SolanaProvider) (int64, error) {
		return p.GetBalance(cc, addr, c)
	})
	return v, err
}

func (m *SolanaManager) GetTokenAccountsByOwner(ctx context.Context, owner, mint string, c solana.Commitment) ([]solana.TokenAccountBalance, error) {
	v, _, err := execSolanaWithFailover(m, ctx, func(cc context.Context, p SolanaProvider) ([]solana.TokenAccountBalance, error) {
		return p.GetTokenAccountsByOwner(cc, owner, mint, c)
	})
	return v, err
}

func (m *SolanaManager) GetSignaturesForAddress(ctx context.Context, addr string, limit int, before, until string) ([]solana.SignatureInfo, string, error) {
	return execSolanaWithFailover(m, ctx, func(cc context.Context, p SolanaProvider) ([]solana.SignatureInfo, error) {
		return p.GetSignaturesForAddress(cc, addr, limit, before, until)
	})
}

func (m *SolanaManager) GetSignatureStatuses(ctx context.Context, sigs []string) ([]*solana.SignatureStatus, error) {
	v, _, err := execSolanaWithFailover(m, ctx, func(cc context.Context, p SolanaProvider) ([]*solana.SignatureStatus, error) {
		return p.GetSignatureStatuses(cc, sigs)
	})
	return v, err
}

func (m *SolanaManager) GetParsedTransaction(ctx context.Context, sig string, c solana.Commitment) (*solana.ParsedTransaction, string, error) {
	return execSolanaWithFailover(m, ctx, func(cc context.Context, p SolanaProvider) (*solana.ParsedTransaction, error) {
		return p.GetParsedTransaction(cc, sig, c)
	})
}

func (m *SolanaManager) SendTransaction(ctx context.Context, txBase64 string) (string, error) {
	v, _, err := execSolanaWithFailover(m, ctx, func(cc context.Context, p SolanaProvider) (string, error) {
		return p.SendTransaction(cc, txBase64)
	})
	return v, err
}
