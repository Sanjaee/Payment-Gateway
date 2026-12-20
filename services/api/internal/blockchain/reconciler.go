package blockchain

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"btc-gateway/api/internal/provider"
	"btc-gateway/api/internal/repository"
)

type ReconcilerConfig struct {
	Network        string
	WorkerCount    int
	QueueSize      int
	PollInterval   time.Duration
	RequestPacing  time.Duration
	MaxAddrsPerRun int
	MaxPendingTxs  int
	Logger         *slog.Logger
}

// Reconciler consumes real-time events from a shared provider WSMonitor and runs
// bounded-concurrency reconciliation sweeps against the intelligent Provider Manager.
// WebSocket notifications are treated as wake-up hints only; PostgreSQL state changes
// are always verified via provider queries and persisted idempotently.
type Reconciler struct {
	cfg           ReconcilerConfig
	manager       *provider.Manager
	wsMonitor     *provider.WSMonitor
	repo          *repository.Repository
	logger        *slog.Logger
	triggerCh     chan string
	jobMu         sync.Mutex
	lastRunErr    string
	lastFullSweep time.Time
}

func NewReconciler(cfg ReconcilerConfig, manager *provider.Manager, wsMonitor *provider.WSMonitor, repo *repository.Repository) *Reconciler {
	if cfg.WorkerCount <= 0 {
		cfg.WorkerCount = 4
	}
	if cfg.QueueSize <= 0 {
		cfg.QueueSize = 512
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 15 * time.Second
	}
	if cfg.RequestPacing <= 0 {
		cfg.RequestPacing = 350 * time.Millisecond
	}
	if cfg.MaxAddrsPerRun <= 0 {
		cfg.MaxAddrsPerRun = 200
	}
	if cfg.MaxPendingTxs <= 0 {
		cfg.MaxPendingTxs = 100
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Reconciler{
		cfg:       cfg,
		manager:   manager,
		wsMonitor: wsMonitor,
		repo:      repo,
		logger:    logger,
		triggerCh: make(chan string, 8),
	}
}

// Trigger requests an asynchronous reconciliation sweep (non-blocking & coalesced).
func (r *Reconciler) Trigger(reason string) {
	if reason == "" {
		reason = "manual"
	}
	select {
	case r.triggerCh <- reason:
	default:
		// A sweep is already queued; coalesce safely to avoid unbounded backpressure.
	}
}

func (r *Reconciler) Run(ctx context.Context) {
	if r.repo == nil || r.manager == nil {
		return
	}

	// Start WS monitor alongside reconciler workers when configured.
	var wg sync.WaitGroup
	if r.wsMonitor != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.wsMonitor.Run(ctx)
		}()

		wg.Add(1)
		go func() {
			defer wg.Done()
			r.consumeWSEvents(ctx)
		}()
	}

	// Immediate startup reconciliation to recover anything missed during downtime.
	r.runSafeReconcile(ctx, "startup")

	ticker := time.NewTicker(r.cfg.PollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			return
		case reason := <-r.triggerCh:
			// Brief debounce for bursts of block/reconnect triggers.
			select {
			case <-ctx.Done():
				wg.Wait()
				return
			case <-time.After(300 * time.Millisecond):
			}
			// Drain duplicate queued triggers while keeping the latest reason.
		drain:
			for {
				select {
				case next := <-r.triggerCh:
					if next == "failover" || next == "reconnect" {
						reason = next
					}
				default:
					break drain
				}
			}
			r.runSafeReconcile(ctx, reason)
		case <-ticker.C:
			r.runSafeReconcile(ctx, "scheduled")
		}
	}
}

func (r *Reconciler) consumeWSEvents(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case evt, ok := <-r.wsMonitor.Events():
			if !ok {
				return
			}
			switch evt.Type {
			case "block":
				r.Trigger("block")
			case "reconnect":
				r.Trigger("reconnect")
			case "address_tx":
				r.Trigger("ws_address_tx")
			}
		}
	}
}

func (r *Reconciler) runSafeReconcile(ctx context.Context, reason string) {
	if ctx.Err() != nil {
		return
	}
	if err := r.Reconcile(ctx, reason); err != nil {
		r.jobMu.Lock()
		r.lastRunErr = err.Error()
		r.jobMu.Unlock()
		r.logger.Warn("provider_reconcile_error", slog.String("reason", reason), slog.String("error", err.Error()))
	} else {
		r.jobMu.Lock()
		r.lastRunErr = ""
		r.jobMu.Unlock()
	}
}

// Reconcile synchronizes monitored addresses, checks active addresses and pending transactions
// across healthy providers using a bounded worker pool, persists idempotent tx events,
// updates PostgreSQL ledger/invoices/withdrawals, and advances blockchain_checkpoints.
func (r *Reconciler) Reconcile(ctx context.Context, reason string) error {
	r.jobMu.Lock()
	defer r.jobMu.Unlock()

	snap := r.manager.Snapshot()
	activeName := snap.ActiveProvider
	jobID, jobErr := r.repo.StartReconciliationJob(ctx, r.cfg.Network, reason, activeName)

	// Refresh monitored address set from wallet_addresses + invoices.
	if err := r.repo.SyncMonitoredAddresses(ctx, r.cfg.Network); err != nil {
		if jobErr == nil {
			r.repo.FinishReconciliationJob(ctx, jobID, "failed", 0, 0, 0, err.Error())
		}
		return fmt.Errorf("sync monitored addresses: %w", err)
	}

	addrs, err := r.repo.ListMonitoredAddresses(ctx, r.cfg.Network, r.cfg.MaxAddrsPerRun)
	if err != nil {
		if jobErr == nil {
			r.repo.FinishReconciliationJob(ctx, jobID, "failed", 0, 0, 0, err.Error())
		}
		return fmt.Errorf("list monitored addresses: %w", err)
	}
	if r.wsMonitor != nil && len(addrs) > 0 {
		r.wsMonitor.SetAddresses(addrs)
	}

	tipHeight := snap.VerifiedHeight
	tipHash := snap.VerifiedBlockHash
	if tipHeight <= 0 {
		if info, infoErr := r.manager.GetBlockchainInfo(ctx); infoErr == nil && info != nil {
			tipHeight = info.Blocks
			tipHash = info.BestBlockHash
		}
	}

	var (
		mu             sync.Mutex
		hitRateLimit   atomic.Bool
		txsDiscovered  int
		confsUpdated   int
		addrsChecked   int
		seenTxIDs      = make(map[string]struct{})
		allImpacts     []repository.WalletImpact
		firstWorkerErr error
	)

	// When a provider WebSocket is connected, avoid re-polling all addresses every scheduled tick;
	// only do a full sweep on startup/reconnect/failover/block/ws_address_tx or every 3 minutes.
	skipFullAddrSweep := reason == "scheduled" &&
		snap.WSConnected &&
		!r.lastFullSweep.IsZero() &&
		time.Since(r.lastFullSweep) < 3*time.Minute

	if !skipFullAddrSweep && len(addrs) > 0 {
		// Bounded worker pool over monitored addresses.
		addrCh := make(chan string, len(addrs))
		for _, a := range addrs {
			addrCh <- a
		}
		close(addrCh)

		workers := min(r.cfg.WorkerCount, max(1, len(addrs)))
		var wg sync.WaitGroup
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for addr := range addrCh {
					if ctx.Err() != nil || hitRateLimit.Load() {
						return
					}
					aCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
					txs, provName, txErr := r.manager.GetAddressTxs(aCtx, addr)
					cancel()
					if txErr != nil {
						mu.Lock()
						if firstWorkerErr == nil {
							firstWorkerErr = txErr
						}
						mu.Unlock()
						if errors.Is(txErr, provider.ErrRateLimited) {
							hitRateLimit.Store(true)
							return
						}
						continue
					}

					var lastSeen string
					for _, tx := range txs {
						if tx.TxID == "" {
							continue
						}
						if lastSeen == "" {
							lastSeen = tx.TxID
						}
						mu.Lock()
						_, already := seenTxIDs[tx.TxID]
						seenTxIDs[tx.TxID] = struct{}{}
						mu.Unlock()
						if already {
							continue
						}
						disc, confUpd, impacts, pErr := r.processProviderTx(ctx, tx, provName, tipHeight)
						if pErr != nil {
							r.logger.Warn("reconcile_tx_error", slog.String("txid", tx.TxID), slog.String("error", pErr.Error()))
							continue
						}
						mu.Lock()
						if disc {
							txsDiscovered++
						}
						if confUpd {
							confsUpdated++
						}
						if disc || confUpd {
							allImpacts = append(allImpacts, impacts...)
						}
						mu.Unlock()
					}
					r.repo.MarkMonitoredAddressChecked(ctx, r.cfg.Network, addr, lastSeen)
					mu.Lock()
					addrsChecked++
					mu.Unlock()

					if r.cfg.RequestPacing > 0 {
						select {
						case <-ctx.Done():
							return
						case <-time.After(r.cfg.RequestPacing):
						}
					}
				}
			}()
		}
		wg.Wait()
		if !hitRateLimit.Load() {
			r.lastFullSweep = time.Now()
		}
	}

	// Also reconcile known pending/broadcast transactions by txid (catches withdrawals & stuck mempool txs).
	pendingTxIDs, err := r.repo.ListPendingTxIDsForReconcile(ctx, r.cfg.Network, r.cfg.MaxPendingTxs)
	if err == nil {
		for _, txid := range pendingTxIDs {
			if ctx.Err() != nil {
				break
			}
			mu.Lock()
			_, already := seenTxIDs[txid]
			seenTxIDs[txid] = struct{}{}
			mu.Unlock()
			if already {
				continue
			}
			tCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			tx, provName, tErr := r.manager.GetTransaction(tCtx, txid)
			cancel()
			if tErr != nil || tx == nil {
				continue
			}
			disc, confUpd, impacts, pErr := r.processProviderTx(ctx, *tx, provName, tipHeight)
			if pErr == nil {
				if disc {
					txsDiscovered++
				}
				if confUpd {
					confsUpdated++
				}
				if disc || confUpd {
					allImpacts = append(allImpacts, impacts...)
				}
			}
		}
	}

	// Emit realtime WebSocket/SSE notifications via PG LISTEN/NOTIFY for impacted wallets/invoices.
	nowRFC := time.Now().UTC().Format(time.RFC3339)
	for _, imp := range allImpacts {
		walletEvt := map[string]any{
			"event":       canonicalWalletTxEvent(imp.Status),
			"chain":       "bitcoin",
			"network":     r.cfg.Network,
			"merchant_id": imp.MerchantID.String(),
			"wallet_id":   imp.WalletID.String(),
			"timestamp":   nowRFC,
			"data": map[string]any{
				"txid":        imp.TxID,
				"status":      imp.Status,
				"direction":   imp.Direction,
				"amount_sats": imp.AmountSats,
			},
		}
		_ = r.repo.NotifyEvent(ctx, walletEvt)

		if imp.InvoicePublicID != "" {
			invEvt := map[string]any{
				"event":       "invoice." + imp.InvoiceStatus,
				"chain":       "bitcoin",
				"network":     r.cfg.Network,
				"merchant_id": imp.MerchantID.String(),
				"wallet_id":   imp.WalletID.String(),
				"invoice_id":  imp.InvoicePublicID,
				"timestamp":   nowRFC,
				"data": map[string]any{
					"invoice_id":    imp.InvoicePublicID,
					"status":        imp.InvoiceStatus,
					"txid":          imp.TxID,
					"received_sats": imp.AmountSats,
					"required_sats": imp.RequiredSats,
				},
			}
			_ = r.repo.NotifyEvent(ctx, invEvt)
		}
	}

	if tipHeight > 0 {
		_ = r.repo.UpdateBlockchainCheckpoint(ctx, r.cfg.Network, tipHeight, tipHash, r.manager.ActiveProviderName())
	}

	status := "completed"
	errMsg := ""
	if firstWorkerErr != nil && addrsChecked == 0 && len(addrs) > 0 {
		status = "failed"
		errMsg = firstWorkerErr.Error()
	}
	if jobErr == nil {
		r.repo.FinishReconciliationJob(ctx, jobID, status, addrsChecked, txsDiscovered, confsUpdated, errMsg)
	}
	if firstWorkerErr != nil && addrsChecked == 0 && len(addrs) > 0 {
		return firstWorkerErr
	}
	return nil
}

func (r *Reconciler) processProviderTx(
	ctx context.Context,
	tx provider.Transaction,
	provName string,
	tipHeight int64,
) (discovered bool, confUpdated bool, impacts []repository.WalletImpact, err error) {
	itx := ConvertProviderTx(tx)

	confs := int(tx.Confirmations)
	if tx.Confirmed && confs <= 0 && tx.BlockHeight > 0 && tipHeight >= tx.BlockHeight {
		confs = int(tipHeight - tx.BlockHeight + 1)
	}
	if tx.Confirmed && confs <= 0 {
		confs = 1
	}

	status := "mempool"
	eventType := "detected"
	if tx.Confirmed {
		// Cross-check block hash across independent providers when newly confirming at tip.
		if tx.BlockHeight > 0 && tx.BlockHash != "" && confs <= 6 {
			if ok, vErr := r.manager.VerifyBlockHash(ctx, tx.BlockHeight, tx.BlockHash); vErr != nil && !ok {
				r.logger.Warn("block_hash_verification_mismatch",
					slog.String("txid", tx.TxID),
					slog.Int64("block_height", tx.BlockHeight),
					slog.String("provider", provName),
					slog.String("error", vErr.Error()),
				)
				return false, false, nil, vErr
			}
		}
		if confs >= 1 {
			status = "confirmed"
			eventType = "confirmed"
		} else {
			status = "confirming"
			eventType = "confirming"
		}
	}

	var bhPtr *int64
	if tx.BlockHeight > 0 {
		h := tx.BlockHeight
		bhPtr = &h
	}

	idemKey := fmt.Sprintf("%s:%s:%s:%d:%s", r.cfg.Network, tx.TxID, eventType, confs, tx.BlockHash)
	inserted, _ := r.repo.RecordTransactionEventIdempotent(ctx, r.cfg.Network, tx.TxID, eventType, provName, bhPtr, tx.BlockHash, map[string]any{
		"confirmations": confs,
		"confirmed":     tx.Confirmed,
		"fee_sats":      tx.FeeSats,
		"vsize":         tx.VSize,
	}, idemKey)

	_ = r.repo.RecordBitcoinTxObservation(ctx, r.cfg.Network, tx.TxID, provName, bhPtr, tx.BlockHash, confs, status, tx.FeeSats, tx.VSize)

	if !tx.Confirmed {
		impacts, err = r.repo.RecordMempoolTxAtomic(ctx, r.cfg.Network, itx)
		return inserted, false, impacts, err
	}

	bTime := time.Now().UTC()
	if tx.BlockTime > 0 {
		bTime = time.Unix(tx.BlockTime, 0).UTC()
	}
	var bHashPtr *string
	if tx.BlockHash != "" {
		bh := tx.BlockHash
		bHashPtr = &bh
	}
	var bHeightIntPtr *int
	if tx.BlockHeight > 0 {
		bh := int(tx.BlockHeight)
		bHeightIntPtr = &bh
	}

	impacts, err = r.repo.ReconcileConfirmedTxAtomic(ctx, r.cfg.Network, bHashPtr, bHeightIntPtr, confs, bTime, itx)
	return inserted, inserted && confs > 0, impacts, err
}

// canonicalWalletTxEvent maps repository tx statuses to the canonical WebSocket event names
// shared between the legacy bitcoind scanner and the multi-provider reconciler.
func canonicalWalletTxEvent(status string) string {
	switch status {
	case "mempool":
		return "wallet.transaction.detected"
	case "confirming":
		return "wallet.transaction.confirming"
	case "confirmed":
		return "wallet.transaction.confirmed"
	default:
		return "wallet.transaction." + status
	}
}

// ConvertProviderTx maps a provider-agnostic Transaction into the repository IndexedTx model.
func ConvertProviderTx(tx provider.Transaction) repository.IndexedTx {
	itx := repository.IndexedTx{
		TxID:    tx.TxID,
		RawHex:  tx.RawHex,
		FeeSats: tx.FeeSats,
		VSize:   tx.VSize,
		Inputs:  make([]repository.IndexedInput, 0, len(tx.Inputs)),
		Outputs: make([]repository.IndexedOutput, 0, len(tx.Outputs)),
	}
	for _, in := range tx.Inputs {
		itx.Inputs = append(itx.Inputs, repository.IndexedInput{
			Vin:       in.Vin,
			PrevTxID:  in.PrevTxID,
			PrevVout:  int(in.PrevVout),
			Address:   in.Address,
			ValueSats: in.ValueSats,
		})
	}
	for _, out := range tx.Outputs {
		spk, _ := hex.DecodeString(out.ScriptPubKeyHex)
		itx.Outputs = append(itx.Outputs, repository.IndexedOutput{
			Vout:         int(out.Vout),
			ValueSats:    out.ValueSats,
			ScriptPubKey: spk,
			Address:      out.Address,
		})
	}
	return itx
}
