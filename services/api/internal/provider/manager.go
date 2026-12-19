package provider

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"btc-gateway/api/internal/bitcoin"
)

type ManagerConfig struct {
	Network          string
	Mode             string // "bitcoind" | "multi"
	MaxLagBlocks     int64
	HealthInterval   time.Duration
	SwitchCooldown   time.Duration
	HysteresisMargin int
	MaxRetries       int
	FailureThreshold int
	CircuitCooldown  time.Duration
	Logger           *slog.Logger
	OnHealthUpdate   func(ctx context.Context, snap ManagerSnapshot)
	OnFailover       func(ctx context.Context, evt FailoverEvent)
}

type managedProvider struct {
	provider BitcoinProvider
	cb       *CircuitBreaker
	health   ProviderHealth
}

// Manager evaluates configured Bitcoin providers continuously, verifies block hash
// consistency across independent nodes, scores health, selects the optimal provider
// with hysteresis/cooldown, and executes transparent failover + recovery.
type Manager struct {
	cfg           ManagerConfig
	logger        *slog.Logger
	mu            sync.RWMutex
	entries       []*managedProvider
	activeName    string
	verifiedTip   int64
	verifiedHash  string
	lastSwitchAt  time.Time
	failoverCount atomic.Int64
	wsConnected   atomic.Bool
	nowFn         func() time.Time
}

func NewManager(cfg ManagerConfig, providers []BitcoinProvider) *Manager {
	if cfg.MaxLagBlocks < 0 {
		cfg.MaxLagBlocks = 2
	}
	if cfg.HealthInterval <= 0 {
		cfg.HealthInterval = 15 * time.Second
	}
	if cfg.SwitchCooldown <= 0 {
		cfg.SwitchCooldown = 30 * time.Second
	}
	if cfg.HysteresisMargin <= 0 {
		cfg.HysteresisMargin = 10
	}
	if cfg.MaxRetries < 0 {
		cfg.MaxRetries = 2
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
	entries := make([]*managedProvider, 0, len(providers))
	for _, p := range providers {
		if p == nil {
			continue
		}
		entries = append(entries, &managedProvider{
			provider: p,
			cb:       NewCircuitBreaker(cfg.FailureThreshold, cfg.CircuitCooldown),
			health: ProviderHealth{
				Name:           p.Name(),
				Kind:           p.Kind(),
				EndpointLabel:  p.EndpointLabel(),
				Priority:       p.Priority(),
				Status:         StatusUnhealthy,
				HashConsistent: true,
				CircuitState:   CircuitClosed,
				Capabilities:   p.Capabilities(),
			},
		})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].provider.Priority() > entries[j].provider.Priority()
	})
	var initialActive string
	if len(entries) > 0 {
		initialActive = entries[0].provider.Name()
	}
	return &Manager{
		cfg:        cfg,
		logger:     logger,
		entries:    entries,
		activeName: initialActive,
		nowFn:      time.Now,
	}
}

func (m *Manager) Mode() string { return m.cfg.Mode }
func (m *Manager) Network() string { return m.cfg.Network }
func (m *Manager) SetWSConnected(v bool) { m.wsConnected.Store(v) }
func (m *Manager) IsWSConnected() bool { return m.wsConnected.Load() }

func (m *Manager) Providers() []BitcoinProvider {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]BitcoinProvider, 0, len(m.entries))
	for _, e := range m.entries {
		out = append(out, e.provider)
	}
	return out
}

func (m *Manager) ActiveProviderName() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.activeName
}

func (m *Manager) RunHealthLoop(ctx context.Context) {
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

// EvaluateAll probes all configured providers concurrently (bounded to provider count),
// checks cross-provider block hash consistency, recalculates health scores, and performs
// automatic failover or recovery promotion with hysteresis.
func (m *Manager) EvaluateAll(ctx context.Context) ManagerSnapshot {
	now := m.nowFn().UTC()
	m.mu.RLock()
	entries := append([]*managedProvider(nil), m.entries...)
	prevActive := m.activeName
	m.mu.RUnlock()

	type probeResult struct {
		entry  *managedProvider
		health ProviderHealth
		err    error
	}
	results := make([]probeResult, len(entries))
	var wg sync.WaitGroup
	for i, e := range entries {
		wg.Add(1)
		go func(idx int, mp *managedProvider) {
			defer wg.Done()
			pCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			start := m.nowFn()
			h, err := mp.provider.HealthCheck(pCtx)
			lat := m.nowFn().Sub(start)
			if h == nil {
				h = &ProviderHealth{
					Name:          mp.provider.Name(),
					Kind:          mp.provider.Kind(),
					EndpointLabel: mp.provider.EndpointLabel(),
					Priority:      mp.provider.Priority(),
					Capabilities:  mp.provider.Capabilities(),
					LastCheckedAt: now,
				}
			}
			h.LatencyMS = lat.Milliseconds()
			h.LastCheckedAt = now
			if err != nil {
				var rle *rateLimitError
				isRL := errors.As(err, &rle) || errors.Is(err, ErrRateLimited)
				retryAfter := time.Duration(0)
				if isRL && rle != nil {
					retryAfter = rle.retryAfter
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
			results[idx] = probeResult{entry: mp, health: *h, err: err}
		}(i, e)
	}
	wg.Wait()

	// Determine consensus tip height & block hash consistency.
	type tipVote struct {
		height int64
		hash   string
		weight int
	}
	var healthyProbes []probeResult
	var highestHeight int64
	for _, res := range results {
		if res.err == nil && res.health.BlockHeight >= 0 {
			healthyProbes = append(healthyProbes, res)
			if res.health.BlockHeight > highestHeight {
				highestHeight = res.health.BlockHeight
			}
		}
	}

	// Verify block hash agreement across independent providers when >= 2 are healthy.
	inconsistent := make(map[string]bool)
	verifiedHeight := highestHeight
	verifiedHash := ""

	if len(healthyProbes) >= 2 {
		// Group near-tip providers (within MaxLagBlocks of highestHeight).
		commonHeight := highestHeight
		for _, p := range healthyProbes {
			if highestHeight-p.health.BlockHeight <= m.cfg.MaxLagBlocks && p.health.BlockHeight < commonHeight {
				commonHeight = p.health.BlockHeight
			}
		}
		hashVotes := make(map[string][]string)
		for _, p := range healthyProbes {
			if highestHeight-p.health.BlockHeight > m.cfg.MaxLagBlocks {
				continue
			}
			hashAtCommon := p.health.TipHash
			if p.health.BlockHeight != commonHeight {
				vCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
				hVal, hErr := p.entry.provider.GetBlockHash(vCtx, commonHeight)
				cancel()
				if hErr == nil && hVal != "" {
					hashAtCommon = strings.ToLower(strings.TrimSpace(hVal))
				} else {
					continue
				}
			} else {
				hashAtCommon = strings.ToLower(strings.TrimSpace(hashAtCommon))
			}
			if hashAtCommon != "" {
				hashVotes[hashAtCommon] = append(hashVotes[hashAtCommon], p.health.Name)
			}
		}

		// Pick majority hash at commonHeight; mark dissenting providers inconsistent.
		var winningHash string
		var winningCount int
		for h, voters := range hashVotes {
			if len(voters) > winningCount {
				winningCount = len(voters)
				winningHash = h
			}
		}
		if len(hashVotes) > 1 {
			if winningCount >= 2 || (len(hashVotes) == 2) {
				// If tie with 2 providers, prefer higher-priority provider as tie-breaker and flag dissenter.
				if winningCount == 1 && len(hashVotes) == 2 {
					for _, p := range healthyProbes {
						if highestHeight-p.health.BlockHeight <= m.cfg.MaxLagBlocks {
							for h, voters := range hashVotes {
								for _, v := range voters {
									if v == p.health.Name {
										winningHash = h
										break
									}
								}
							}
							break
						}
					}
				}
				for h, voters := range hashVotes {
					if h != winningHash {
						for _, v := range voters {
							inconsistent[v] = true
						}
					}
				}
			}
		}
		// Set verified height/hash from consistent providers.
		var bestH int64
		var bestHash string
		for _, p := range healthyProbes {
			if inconsistent[p.health.Name] {
				continue
			}
			if p.health.BlockHeight > bestH || (p.health.BlockHeight == bestH && bestHash == "") {
				bestH = p.health.BlockHeight
				bestHash = p.health.TipHash
			}
		}
		if bestH > 0 {
			verifiedHeight = bestH
			verifiedHash = bestHash
		}
	} else if len(healthyProbes) == 1 {
		verifiedHeight = healthyProbes[0].health.BlockHeight
		verifiedHash = healthyProbes[0].health.TipHash
	}

	// Score each provider (0..100).
	var failoverEvt *FailoverEvent
	m.mu.Lock()
	var prevEntry *managedProvider
	var bestEntry *managedProvider
	for i := range results {
		res := &results[i]
		mp := res.entry
		cbState, succRate, total, failed, rlHits, avgLat := mp.cb.Stats(now)
		res.health.CircuitState = cbState
		res.health.SuccessRate = succRate
		res.health.RequestsTotal = total
		res.health.RequestsFailed = failed
		res.health.RateLimitHits = rlHits
		if res.health.LatencyMS <= 0 && avgLat > 0 {
			res.health.LatencyMS = avgLat
		}

		lag := int64(0)
		if verifiedHeight > 0 && res.health.BlockHeight >= 0 && verifiedHeight > res.health.BlockHeight {
			lag = verifiedHeight - res.health.BlockHeight
		}
		res.health.LagBlocks = lag

		if inconsistent[res.health.Name] {
			res.health.HashConsistent = false
			res.health.Status = StatusInconsistent
			res.health.Score = 0
			res.health.LastError = ErrInconsistentChain.Error()
		} else {
			res.health.HashConsistent = true
			res.health.Score = computeScore(res.health, m.cfg.MaxLagBlocks)
			if res.health.Status == StatusHealthy && lag > m.cfg.MaxLagBlocks {
				res.health.Status = StatusDegraded
				res.health.LastError = fmt.Sprintf("stale: %d blocks behind verified tip", lag)
			}
		}

		mp.health = res.health
		if mp.provider.Name() == prevActive {
			prevEntry = mp
		}
		if mp.health.Status == StatusHealthy || (mp.health.Status == StatusDegraded && mp.health.Score >= 20) {
			if bestEntry == nil ||
				mp.health.Score > bestEntry.health.Score ||
				(mp.health.Score == bestEntry.health.Score && mp.provider.Priority() > bestEntry.provider.Priority()) {
				bestEntry = mp
			}
		}
	}

	if verifiedHeight >= m.verifiedTip && verifiedHeight > 0 {
		m.verifiedTip = verifiedHeight
		if verifiedHash != "" {
			m.verifiedHash = verifiedHash
		}
	}

	// Select active provider with hysteresis & cooldown (bypassed when active is unhealthy/inconsistent/rate-limited).
	if bestEntry != nil && bestEntry.provider.Name() != prevActive {
		shouldSwitch := false
		reason := ""
		if prevEntry == nil {
			shouldSwitch = true
			reason = "initial_selection"
		} else if prevEntry.health.Status == StatusUnhealthy ||
			prevEntry.health.Status == StatusInconsistent ||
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
				VerifiedHeight: m.verifiedTip,
				CreatedAt:      now,
			}
			failoverEvt = &evt
			m.logger.Warn("bitcoin_provider_switched",
				slog.String("from_provider", prevActive),
				slog.String("to_provider", m.activeName),
				slog.String("reason", reason),
				slog.Int("from_score", fromScore),
				slog.Int("to_score", bestEntry.health.Score),
				slog.Int64("verified_height", m.verifiedTip),
			)
		}
	}

	// Mark IsActive flags cleanly.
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

func computeScore(h ProviderHealth, maxLag int64) int {
	if h.Status == StatusUnhealthy || h.Status == StatusRateLimited || h.Status == StatusInconsistent || h.CircuitState == CircuitOpen {
		return 0
	}
	// Base score components (total 100):
	// Availability / success rate: 35
	// Latency: 25
	// Freshness / lag: 25
	// WebSocket readiness: 5
	// Priority tie-break factor: 10
	succPts := h.SuccessRate * 35.0

	latPts := 25.0
	if h.LatencyMS > 150 {
		excess := float64(h.LatencyMS - 150)
		latPts = 25.0 - (excess / 75.0)
		if latPts < 0 {
			latPts = 0
		}
	}

	freshPts := 25.0
	if h.LagBlocks > 0 {
		penalty := float64(h.LagBlocks) * 10.0
		if h.LagBlocks > maxLag {
			penalty = 25.0
		}
		freshPts -= penalty
		if freshPts < 0 {
			freshPts = 0
		}
	}

	wsPts := 0.0
	if h.WSConnected {
		wsPts = 5.0
	} else if h.Capabilities.SupportsWebSocket {
		wsPts = 2.0
	}

	prioPts := float64(min(100, max(0, h.Priority))) / 10.0

	score := int(succPts + latPts + freshPts + wsPts + prioPts + 0.5)
	if score > 100 {
		score = 100
	}
	if score < 0 {
		score = 0
	}
	return score
}

func (m *Manager) Snapshot() ManagerSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.snapshotLocked(m.nowFn().UTC())
}

func (m *Manager) snapshotLocked(now time.Time) ManagerSnapshot {
	provs := make([]ProviderHealth, 0, len(m.entries))
	healthy := 0
	for _, e := range m.entries {
		h := e.health
		h.IsActive = (e.provider.Name() == m.activeName)
		if h.Status == StatusHealthy {
			healthy++
		}
		provs = append(provs, h)
	}
	return ManagerSnapshot{
		Network:           m.cfg.Network,
		Mode:              m.cfg.Mode,
		ActiveProvider:    m.activeName,
		VerifiedHeight:    m.verifiedTip,
		VerifiedBlockHash: m.verifiedHash,
		HealthyCount:      healthy,
		TotalCount:        len(provs),
		FailoverCount:     m.failoverCount.Load(),
		WSConnected:       m.wsConnected.Load(),
		Providers:         provs,
		UpdatedAt:         now,
	}
}

func (m *Manager) orderedCandidates(require func(ProviderCapabilities) bool) []*managedProvider {
	now := m.nowFn().UTC()
	m.mu.RLock()
	defer m.mu.RUnlock()
	cands := make([]*managedProvider, 0, len(m.entries))
	for _, e := range m.entries {
		if require != nil && !require(e.provider.Capabilities()) {
			continue
		}
		if e.health.Status == StatusInconsistent {
			continue
		}
		if !e.cb.Allow(now) {
			continue
		}
		cands = append(cands, e)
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
	// Fallback: if all circuits are open, still try entries in priority order once.
	if len(cands) == 0 {
		for _, e := range m.entries {
			if require != nil && !require(e.provider.Capabilities()) {
				continue
			}
			if e.health.Status == StatusInconsistent {
				continue
			}
			cands = append(cands, e)
		}
	}
	return cands
}

func executeWithFailover[T any](
	m *Manager,
	ctx context.Context,
	require func(ProviderCapabilities) bool,
	op func(context.Context, BitcoinProvider) (T, error),
) (T, string, error) {
	var zero T
	cands := m.orderedCandidates(require)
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
		if errors.Is(err, ErrNotSupported) {
			lastErr = err
			continue
		}
		if errors.Is(err, ErrMempoolRejected) {
			mp.cb.RecordSuccess(lat)
			return zero, mp.provider.Name(), err
		}
		var rle *rateLimitError
		isRL := errors.As(err, &rle) || errors.Is(err, ErrRateLimited)
		retryAfter := time.Duration(0)
		if isRL && rle != nil {
			retryAfter = rle.retryAfter
		}
		mp.cb.RecordFailure(m.nowFn().UTC(), isRL, retryAfter)
		lastErr = err
	}
	if lastErr == nil {
		lastErr = ErrNoHealthyProvider
	}
	return zero, "", lastErr
}

func (m *Manager) GetBlockchainInfo(ctx context.Context) (*BlockchainInfo, error) {
	info, _, err := executeWithFailover(m, ctx, nil, func(c context.Context, p BitcoinProvider) (*BlockchainInfo, error) {
		return p.GetBlockchainInfo(c)
	})
	return info, err
}

func (m *Manager) GetBlockHeight(ctx context.Context) (int64, error) {
	h, _, err := executeWithFailover(m, ctx, nil, func(c context.Context, p BitcoinProvider) (int64, error) {
		return p.GetBlockHeight(c)
	})
	return h, err
}

func (m *Manager) GetBlockHash(ctx context.Context, height int64) (string, error) {
	h, _, err := executeWithFailover(m, ctx, nil, func(c context.Context, p BitcoinProvider) (string, error) {
		return p.GetBlockHash(c, height)
	})
	return h, err
}

// VerifyBlockHash cross-checks a block hash against independent healthy providers when available.
func (m *Manager) VerifyBlockHash(ctx context.Context, height int64, expectedHash string) (bool, error) {
	cands := m.orderedCandidates(nil)
	if len(cands) == 0 {
		return false, ErrNoHealthyProvider
	}
	target := strings.ToLower(strings.TrimSpace(expectedHash))
	checked := 0
	for _, mp := range cands {
		h, err := mp.provider.GetBlockHash(ctx, height)
		if err != nil {
			continue
		}
		checked++
		if strings.ToLower(strings.TrimSpace(h)) != target {
			return false, fmt.Errorf("%w: provider %s reported %s at height %d (expected %s)", ErrInconsistentChain, mp.provider.Name(), h, height, target)
		}
		if checked >= 2 {
			return true, nil
		}
	}
	return checked > 0, nil
}

func (m *Manager) GetBlockVerbose(ctx context.Context, blockHash string) (*bitcoin.BlockVerbose, error) {
	blk, _, err := executeWithFailover(m, ctx, func(c ProviderCapabilities) bool { return c.SupportsBlockScan }, func(c context.Context, p BitcoinProvider) (*bitcoin.BlockVerbose, error) {
		return p.GetBlockVerbose(c, blockHash)
	})
	return blk, err
}

func (m *Manager) GetBalance(ctx context.Context, addr string) (*Balance, error) {
	bal, _, err := executeWithFailover(m, ctx, func(c ProviderCapabilities) bool { return c.SupportsAddressIndex }, func(c context.Context, p BitcoinProvider) (*Balance, error) {
		return p.GetBalance(c, addr)
	})
	return bal, err
}

func (m *Manager) GetUTXOs(ctx context.Context, addr string) ([]UTXO, error) {
	utxos, _, err := executeWithFailover(m, ctx, func(c ProviderCapabilities) bool { return c.SupportsAddressIndex }, func(c context.Context, p BitcoinProvider) ([]UTXO, error) {
		return p.GetUTXOs(c, addr)
	})
	return utxos, err
}

func (m *Manager) GetAddressTxs(ctx context.Context, addr string) ([]Transaction, string, error) {
	return executeWithFailover(m, ctx, func(c ProviderCapabilities) bool { return c.SupportsAddressIndex }, func(c context.Context, p BitcoinProvider) ([]Transaction, error) {
		return p.GetAddressTxs(c, addr)
	})
}

func (m *Manager) GetTransaction(ctx context.Context, txid string) (*Transaction, string, error) {
	return executeWithFailover(m, ctx, nil, func(c context.Context, p BitcoinProvider) (*Transaction, error) {
		return p.GetTransaction(c, txid)
	})
}

func (m *Manager) TestMempoolAccept(ctx context.Context, txHex string) (bool, string, error) {
	cands := m.orderedCandidates(func(c ProviderCapabilities) bool { return c.SupportsMempoolAccept })
	if len(cands) == 0 {
		// No provider supports preflight testmempoolaccept; allow broadcast step to validate authoritatively.
		return true, "", nil
	}
	res, _, err := executeWithFailover(m, ctx, func(c ProviderCapabilities) bool { return c.SupportsMempoolAccept }, func(c context.Context, p BitcoinProvider) (struct {
		ok     bool
		reason string
	}, error) {
		ok, reason, e := p.TestMempoolAccept(c, txHex)
		return struct {
			ok     bool
			reason string
		}{ok: ok, reason: reason}, e
	})
	if errors.Is(err, ErrNotSupported) {
		return true, "", nil
	}
	return res.ok, res.reason, err
}

func (m *Manager) BroadcastTransaction(ctx context.Context, txHex string) (string, error) {
	txid, _, err := executeWithFailover(m, ctx, nil, func(c context.Context, p BitcoinProvider) (string, error) {
		return p.BroadcastTransaction(c, txHex)
	})
	return txid, err
}

func (m *Manager) EstimateSmartFeeSatPerVB(ctx context.Context, confTarget int) (int, error) {
	rate, _, err := executeWithFailover(m, ctx, func(c ProviderCapabilities) bool { return c.SupportsFeeEstimate }, func(c context.Context, p BitcoinProvider) (int, error) {
		return p.EstimateSmartFeeSatPerVB(c, confTarget)
	})
	return rate, err
}

func (m *Manager) SubscribeAddress(ctx context.Context, addr string) error {
	var anyErr error
	for _, p := range m.Providers() {
		if p.Capabilities().SupportsWebSocket {
			if err := p.SubscribeAddress(ctx, addr); err != nil {
				anyErr = err
			}
		}
	}
	return anyErr
}
