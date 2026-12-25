package main

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"btc-gateway/api/internal/provider"
	"btc-gateway/api/internal/repository"
)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	dbStatus := "up"
	if err := s.repo.Ping(r.Context()); err != nil {
		dbStatus = "down"
	}
	redisStatus := "up"
	if err := s.redis.Ping(r.Context()); err != nil {
		redisStatus = "down"
	}
	btcStatus := "down"
	var blocks int64
	activeProv := ""
	if s.providerMgr != nil {
		snap := s.providerMgr.Snapshot()
		activeProv = snap.ActiveProvider
		blocks = snap.VerifiedHeight
		if snap.HealthyCount > 0 {
			btcStatus = "up"
		}
	}

	solStatus := "disabled"
	if s.solMgr != nil && s.solMgr.Mode() != "disabled" {
		solSnap := s.solMgr.Snapshot()
		if solSnap.HealthyCount > 0 {
			solStatus = "up"
		} else {
			solStatus = "degraded"
		}
	}

	hypeStatus := "disabled"
	if s.hypeMgr != nil && s.hypeMgr.Mode() != "disabled" {
		hypeSnap := s.hypeMgr.Snapshot()
		if hypeSnap.HealthyCount > 0 {
			hypeStatus = "up"
		} else {
			hypeStatus = "degraded"
		}
	}

	overall := "ok"
	code := http.StatusOK
	if dbStatus == "down" {
		overall = "degraded"
		code = http.StatusServiceUnavailable
	}

	writeJSON(w, code, map[string]any{
		"status":          overall,
		"network":         s.cfg.Network,
		"provider_mode":   s.cfg.ProviderMode,
		"db":              dbStatus,
		"redis":           redisStatus,
		"bitcoin_rpc":     btcStatus,
		"solana":          solStatus,
		"hyperevm":        hypeStatus,
		"active_provider": activeProv,
		"blocks":          blocks,
		"timestamp":       time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) handleHealthBitcoin(w http.ResponseWriter, r *http.Request) {
	if s.providerMgr == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"status":  "unavailable",
			"network": s.cfg.Network,
		})
		return
	}
	snap := s.providerMgr.Snapshot()
	status := "healthy"
	code := http.StatusOK
	if snap.HealthyCount == 0 {
		status = "degraded"
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, map[string]any{
		"status":              status,
		"network":             s.cfg.Network,
		"provider_mode":       snap.Mode,
		"active_provider":     snap.ActiveProvider,
		"verified_height":     snap.VerifiedHeight,
		"verified_block_hash": snap.VerifiedBlockHash,
		"healthy_providers":   snap.HealthyCount,
		"total_providers":     snap.TotalCount,
		"failover_count":      snap.FailoverCount,
		"ws_connected":        snap.WSConnected,
		"updated_at":          snap.UpdatedAt.Format(time.RFC3339),
	})
}

func (s *Server) handleHealthSolana(w http.ResponseWriter, r *http.Request) {
	if s.solMgr == nil || s.solMgr.Mode() == "disabled" {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":           "disabled",
			"chain":            "solana",
			"network":          s.cfg.SolNetwork,
			"provider_mode":    "disabled",
			"healthy_count":    0,
			"total_count":      0,
			"providers":        []any{},
			"message":          "Configure SOL_HELIUS_RPC_URL or SOL_QUICKNODE_RPC_URL to enable Solana monitoring",
		})
		return
	}
	snap := s.solMgr.Snapshot()
	status := "healthy"
	code := http.StatusOK
	if snap.HealthyCount == 0 {
		status = "degraded"
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, map[string]any{
		"status":          status,
		"chain":           "solana",
		"network":         snap.Network,
		"provider_mode":   snap.Mode,
		"active_provider": snap.ActiveProvider,
		"verified_slot":   snap.VerifiedSlot,
		"finalized_slot":  snap.FinalizedSlot,
		"healthy_count":   snap.HealthyCount,
		"total_count":     snap.TotalCount,
		"failover_count":  snap.FailoverCount,
		"ws_connected":    snap.WSConnected,
		"providers":       sanitizeSolanaProviders(snap.Providers),
		"updated_at":      snap.UpdatedAt.Format(time.RFC3339),
	})
}

func (s *Server) handleHealthHyperEVM(w http.ResponseWriter, r *http.Request) {
	if s.hypeMgr == nil || s.hypeMgr.Mode() == "disabled" {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":        "disabled",
			"chain":         "hyperevm",
			"network":       s.cfg.HypeNetwork,
			"provider_mode": "disabled",
			"healthy_count": 0,
			"total_count":   0,
			"providers":     []any{},
		})
		return
	}
	snap := s.hypeMgr.Snapshot()
	status := "healthy"
	code := http.StatusOK
	if snap.HealthyCount == 0 {
		status = "degraded"
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, map[string]any{
		"status":          status,
		"chain":           "hyperevm",
		"network":         snap.Network,
		"chain_id":        snap.ChainID,
		"provider_mode":   snap.Mode,
		"active_provider": snap.ActiveProvider,
		"verified_block":  snap.VerifiedBlock,
		"healthy_count":   snap.HealthyCount,
		"total_count":     snap.TotalCount,
		"failover_count":  snap.FailoverCount,
		"providers":       snap.Providers,
		"updated_at":      snap.UpdatedAt.Format(time.RFC3339),
	})
}

func (s *Server) handleHealthProviders(w http.ResponseWriter, r *http.Request) {
	if s.providerMgr == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{
			"status":    "unavailable",
			"network":   s.cfg.Network,
			"providers": []any{},
		})
		return
	}
	snap := s.providerMgr.Snapshot()
	// Return sanitized health snapshots (never expose API tokens or secret paths).
	writeJSON(w, http.StatusOK, map[string]any{
		"network":             snap.Network,
		"mode":                snap.Mode,
		"active_provider":     snap.ActiveProvider,
		"verified_height":     snap.VerifiedHeight,
		"verified_block_hash": snap.VerifiedBlockHash,
		"healthy_count":       snap.HealthyCount,
		"total_count":         snap.TotalCount,
		"failover_count":      snap.FailoverCount,
		"ws_connected":        snap.WSConnected,
		"providers":           sanitizePublicProviders(snap.Providers),
		"updated_at":          snap.UpdatedAt.Format(time.RFC3339),
	})
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	var b strings.Builder
	b.WriteString("# HELP btc_gateway_provider_score Health score (0-100) per Bitcoin provider.\n")
	b.WriteString("# TYPE btc_gateway_provider_score gauge\n")
	b.WriteString("# HELP btc_gateway_provider_latency_ms Last probe latency in ms per Bitcoin provider.\n")
	b.WriteString("# TYPE btc_gateway_provider_latency_ms gauge\n")
	b.WriteString("# HELP btc_gateway_provider_lag_blocks Block lag behind verified chain tip.\n")
	b.WriteString("# TYPE btc_gateway_provider_lag_blocks gauge\n")
	b.WriteString("# HELP btc_gateway_provider_active Whether this provider is currently active (1/0).\n")
	b.WriteString("# TYPE btc_gateway_provider_active gauge\n")
	b.WriteString("# HELP btc_gateway_verified_block_height Latest verified chain tip height.\n")
	b.WriteString("# TYPE btc_gateway_verified_block_height gauge\n")
	b.WriteString("# HELP btc_gateway_provider_failovers_total Total automatic provider failover switches.\n")
	b.WriteString("# TYPE btc_gateway_provider_failovers_total counter\n")
	b.WriteString("# HELP btc_gateway_ws_connected Whether at least one shared provider WS is connected (1/0).\n")
	b.WriteString("# TYPE btc_gateway_ws_connected gauge\n")
	b.WriteString("# HELP btc_gateway_monitored_addresses Active monitored addresses count.\n")
	b.WriteString("# TYPE btc_gateway_monitored_addresses gauge\n")
	b.WriteString("# HELP btc_gateway_pending_txs Pending mempool/confirming transactions count.\n")
	b.WriteString("# TYPE btc_gateway_pending_txs gauge\n")

	if s.providerMgr != nil {
		snap := s.providerMgr.Snapshot()
		fmt.Fprintf(&b, "btc_gateway_verified_block_height{network=%q} %d\n", snap.Network, snap.VerifiedHeight)
		fmt.Fprintf(&b, "btc_gateway_provider_failovers_total{network=%q} %d\n", snap.Network, snap.FailoverCount)
		wsVal := 0
		if snap.WSConnected {
			wsVal = 1
		}
		fmt.Fprintf(&b, "btc_gateway_ws_connected{network=%q} %d\n", snap.Network, wsVal)
		for _, p := range snap.Providers {
			activeVal := 0
			if p.IsActive {
				activeVal = 1
			}
			fmt.Fprintf(&b, "btc_gateway_provider_score{network=%q,provider=%q,kind=%q,status=%q} %d\n", snap.Network, p.Name, p.Kind, p.Status, p.Score)
			fmt.Fprintf(&b, "btc_gateway_provider_latency_ms{network=%q,provider=%q} %d\n", snap.Network, p.Name, p.LatencyMS)
			fmt.Fprintf(&b, "btc_gateway_provider_lag_blocks{network=%q,provider=%q} %d\n", snap.Network, p.Name, p.LagBlocks)
			fmt.Fprintf(&b, "btc_gateway_provider_active{network=%q,provider=%q} %d\n", snap.Network, p.Name, activeVal)
		}
	}

	if monCount, err := s.repo.CountMonitoredAddresses(r.Context(), s.cfg.Network); err == nil {
		fmt.Fprintf(&b, "btc_gateway_monitored_addresses{network=%q} %d\n", s.cfg.Network, monCount)
	}
	if pendCount, err := s.repo.CountPendingBlockchainTxs(r.Context(), s.cfg.Network); err == nil {
		fmt.Fprintf(&b, "btc_gateway_pending_txs{network=%q} %d\n", s.cfg.Network, pendCount)
	}

	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(b.String()))
}

func (s *Server) handleNetworkStatus(w http.ResponseWriter, r *http.Request) {
	s.netStatusMu.Lock()
	if s.netStatusCached != nil && time.Since(s.netStatusCachedAt) < 3*time.Second {
		cached := s.netStatusCached
		s.netStatusMu.Unlock()
		writeJSON(w, http.StatusOK, cached)
		return
	}
	s.netStatusMu.Unlock()

	var (
		info         *provider.BlockchainInfo
		rpcConnected bool
		snap         provider.ManagerSnapshot
	)
	if s.providerMgr != nil {
		snap = s.providerMgr.Snapshot()
		if bi, err := s.providerMgr.GetBlockchainInfo(r.Context()); err == nil && bi != nil {
			info = bi
			rpcConnected = true
		} else if snap.HealthyCount > 0 {
			rpcConnected = true
		}
	}
	if info == nil {
		info = &provider.BlockchainInfo{
			Chain:         s.cfg.Network,
			Blocks:        snap.VerifiedHeight,
			Headers:       snap.VerifiedHeight,
			BestBlockHash: snap.VerifiedBlockHash,
			VerificationProgress: func() float64 {
				if snap.HealthyCount > 0 && snap.Mode == "multi" {
					return 1.0
				}
				return 0
			}(),
		}
	}

	cp, cpErr := s.repo.GetCheckpoint(r.Context(), s.cfg.Network)
	indexedHeight := -1
	if cpErr == nil {
		indexedHeight = cp.LastHeight
	}
	monitoredAddrs, _ := s.repo.CountMonitoredAddresses(r.Context(), s.cfg.Network)
	pendingTxs, _ := s.repo.CountPendingBlockchainTxs(r.Context(), s.cfg.Network)
	recentFailovers, _ := s.repo.ListRecentFailoverEvents(r.Context(), s.cfg.Network, 15)
	if recentFailovers == nil {
		recentFailovers = []repository.ProviderFailoverRecord{}
	}
	recentReconciles, _ := s.repo.ListRecentReconciliationJobs(r.Context(), s.cfg.Network, 10)
	if recentReconciles == nil {
		recentReconciles = []repository.ReconciliationJobRecord{}
	}

	var solPayload map[string]any
	if s.solMgr != nil {
		ss := s.solMgr.Snapshot()
		solPayload = map[string]any{
			"chain":           "solana",
			"network":         ss.Network,
			"mode":            ss.Mode,
			"active_provider": ss.ActiveProvider,
			"verified_slot":   ss.VerifiedSlot,
			"finalized_slot":  ss.FinalizedSlot,
			"healthy_count":   ss.HealthyCount,
			"total_count":     ss.TotalCount,
			"failover_count":  ss.FailoverCount,
			"ws_connected":    ss.WSConnected,
			"providers":       sanitizeSolanaProviders(ss.Providers),
		}
	}

	payload := map[string]any{
		"network":                s.cfg.Network,
		"solana":                 solPayload,
		"provider_mode":          s.cfg.ProviderMode,
		"active_provider":        snap.ActiveProvider,
		"verified_height":        snap.VerifiedHeight,
		"verified_block_hash":    snap.VerifiedBlockHash,
		"healthy_providers":      snap.HealthyCount,
		"total_providers":        snap.TotalCount,
		"failover_count":         snap.FailoverCount,
		"ws_connected":           snap.WSConnected,
		"monitored_addresses":    monitoredAddrs,
		"pending_txs":            pendingTxs,
		"providers":              sanitizePublicProviders(snap.Providers),
		"recent_failovers":       recentFailovers,
		"recent_reconciliations": recentReconciles,
		"bitcoin_rpc_connected":  rpcConnected,
		"node_chain":             info.Chain,
		"node_blocks":            info.Blocks,
		"node_headers":           info.Headers,
		"best_block_hash":        info.BestBlockHash,
		"verification_progress":  info.VerificationProgress,
		"initial_block_download": info.InitialBlockDownload,
		"pruned":                 info.Pruned,
		"prune_height":           info.PruneHeight,
		"size_on_disk_bytes":     info.SizeOnDisk,
		"median_time":            info.MedianTime,
		"peers_total":            info.PeersTotal,
		"peers_in":               info.PeersIn,
		"peers_out":              info.PeersOut,
		"subversion":             info.Subversion,
		"mempool_txs":            info.MempoolTxs,
		"mempool_bytes":          info.MempoolBytes,
		"mempool_usage_bytes":    info.MempoolUsageBytes,
		"mempool_max_bytes":      info.MempoolMaxBytes,
		"indexed_height":         indexedHeight,
		"is_mainnet_enabled":     s.cfg.MainnetEnabled,
		"updated_at":             time.Now().UTC().Format(time.RFC3339),
	}

	s.netStatusMu.Lock()
	s.netStatusCached = payload
	s.netStatusCachedAt = time.Now()
	s.netStatusMu.Unlock()

	writeJSON(w, http.StatusOK, payload)
}

func sanitizePublicProviders(in []provider.ProviderHealth) []map[string]any {
	out := make([]map[string]any, 0, len(in))
	for _, p := range in {
		out = append(out, map[string]any{
			"name":            p.Name,
			"kind":            p.Kind,
			"endpoint_label":  provider.RedactEndpointURL(p.EndpointLabel),
			"status":          p.Status,
			"score":           p.Score,
			"priority":        p.Priority,
			"is_active":       p.IsActive,
			"block_height":    p.BlockHeight,
			"tip_hash":        p.TipHash,
			"lag_blocks":      p.LagBlocks,
			"latency_ms":      p.LatencyMS,
			"ws_connected":    p.WSConnected,
			"hash_consistent": p.HashConsistent,
			"circuit_state":   p.CircuitState,
			"success_rate":    p.SuccessRate,
			"requests_total":  p.RequestsTotal,
			"requests_failed": p.RequestsFailed,
			"rate_limit_hits": p.RateLimitHits,
			"capabilities":    p.Capabilities,
			"last_checked_at": p.LastCheckedAt.Format(time.RFC3339),
		})
	}
	return out
}

func sanitizeSolanaProviders(in []provider.SolanaProviderHealth) []map[string]any {
	out := make([]map[string]any, 0, len(in))
	for _, p := range in {
		out = append(out, map[string]any{
			"name":            p.Name,
			"kind":            p.Kind,
			"endpoint_label":  provider.RedactEndpointURL(p.EndpointLabel),
			"status":          p.Status,
			"score":           p.Score,
			"priority":        p.Priority,
			"is_active":       p.IsActive,
			"confirmed_slot":  p.ConfirmedSlot,
			"finalized_slot":  p.FinalizedSlot,
			"lag_slots":       p.LagSlots,
			"latency_ms":      p.LatencyMS,
			"ws_connected":    p.WSConnected,
			"slot_consistent": p.SlotConsistent,
			"circuit_state":   p.CircuitState,
			"success_rate":    p.SuccessRate,
			"requests_total":  p.RequestsTotal,
			"requests_failed": p.RequestsFailed,
			"rate_limit_hits": p.RateLimitHits,
			"last_checked_at": p.LastCheckedAt.Format(time.RFC3339),
		})
	}
	return out
}
