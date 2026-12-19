package blockchain

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"btc-gateway/api/internal/provider"
	"btc-gateway/api/internal/repository"
	"btc-gateway/api/internal/solana"
)

type SolanaReconcilerConfig struct {
	Network        string
	WorkerCount    int
	PollInterval   time.Duration
	MaxInvoices    int
	Logger         *slog.Logger
}

// SolanaReconciler independently monitors and verifies incoming SOL & USDC SPL
// payments over SolanaManager + SolanaWSMonitor. WebSocket events act strictly as
// wake-up hints; payments are only credited after on-chain verification.
type SolanaReconciler struct {
	cfg       SolanaReconcilerConfig
	manager   *provider.SolanaManager
	wsMonitor *provider.SolanaWSMonitor
	repo      *repository.Repository
	logger    *slog.Logger
	triggerCh chan string
	mu        sync.Mutex
}

func NewSolanaReconciler(cfg SolanaReconcilerConfig, manager *provider.SolanaManager, wsMonitor *provider.SolanaWSMonitor, repo *repository.Repository) *SolanaReconciler {
	if cfg.WorkerCount <= 0 {
		cfg.WorkerCount = 2
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 20 * time.Second
	}
	if cfg.MaxInvoices <= 0 {
		cfg.MaxInvoices = 200
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &SolanaReconciler{
		cfg:       cfg,
		manager:   manager,
		wsMonitor: wsMonitor,
		repo:      repo,
		logger:    logger,
		triggerCh: make(chan string, 8),
	}
}

func (r *SolanaReconciler) Trigger(reason string) {
	if reason == "" {
		reason = "manual"
	}
	select {
	case r.triggerCh <- reason:
	default:
	}
}

func (r *SolanaReconciler) Run(ctx context.Context) {
	if r.manager == nil || r.repo == nil {
		return
	}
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
			for {
				select {
				case <-ctx.Done():
					return
				case evt, ok := <-r.wsMonitor.Events():
					if !ok {
						return
					}
					if evt.Type == "reconnect" || evt.Type == "address_tx" {
						r.Trigger(evt.Type)
					}
				}
			}
		}()
	}

	r.runOnce(ctx, "startup")

	ticker := time.NewTicker(r.cfg.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			return
		case reason := <-r.triggerCh:
			select {
			case <-ctx.Done():
				wg.Wait()
				return
			case <-time.After(400 * time.Millisecond):
			}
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
			r.runOnce(ctx, reason)
		case <-ticker.C:
			r.runOnce(ctx, "scheduled")
		}
	}
}

func (r *SolanaReconciler) runOnce(ctx context.Context, reason string) {
	if ctx.Err() != nil {
		return
	}
	if err := r.Reconcile(ctx, reason); err != nil {
		r.logger.Warn("solana_reconcile_error", slog.String("reason", reason), slog.String("error", err.Error()))
	}
}

func (r *SolanaReconciler) Reconcile(ctx context.Context, reason string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	invoices, err := r.repo.ListActiveMultiChainInvoices(ctx, "solana", r.cfg.Network, r.cfg.MaxInvoices)
	if err != nil {
		return err
	}
	addrs := make([]string, 0, len(invoices))
	seenAddr := make(map[string]struct{}, len(invoices))
	for _, inv := range invoices {
		if _, ok := seenAddr[inv.ReceivingAddress]; !ok {
			seenAddr[inv.ReceivingAddress] = struct{}{}
			addrs = append(addrs, inv.ReceivingAddress)
		}
	}
	if r.wsMonitor != nil && len(addrs) > 0 {
		r.wsMonitor.SetAddresses(addrs)
	}

	snap := r.manager.Snapshot()
	var maxSlot uint64 = snap.VerifiedSlot
	var lastSig string
	hadGap := false

	// Check each active Solana invoice against verified on-chain signatures & parsed tx data.
	for _, inv := range invoices {
		if ctx.Err() != nil {
			break
		}
		sCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		sigs, provName, sErr := r.manager.GetSignaturesForAddress(sCtx, inv.ReceivingAddress, 15, "", "")
		cancel()
		if sErr != nil {
			hadGap = true
			continue
		}
		for _, si := range sigs {
			if si.Err != nil {
				continue
			}
			if si.Slot > maxSlot {
				maxSlot = si.Slot
			}
			if lastSig == "" {
				lastSig = si.Signature
			}
			commitment := string(si.ConfirmationStatus)
			if commitment == "" {
				commitment = string(solana.CommitmentConfirmed)
			}
			if commitment != "confirmed" && commitment != "finalized" {
				continue
			}

			tCtx, tCancel := context.WithTimeout(ctx, 10*time.Second)
			parsed, _, tErr := r.manager.GetParsedTransaction(tCtx, si.Signature, si.ConfirmationStatus)
			tCancel()
			if tErr != nil || parsed == nil {
				hadGap = true
				continue
			}

			var credited int64
			if inv.Asset == "SOL" {
				verified, vErr := solana.VerifyIncomingSOLTransfer(parsed, inv.ReceivingAddress)
				if vErr != nil {
					continue
				}
				credited = verified.Lamports
			} else {
				trustedMint, trustedDec, ok := solana.TrustedUSDCMint(r.cfg.Network)
				if !ok || inv.Asset != "USDC" || inv.TokenMint != trustedMint || inv.Decimals != trustedDec {
					continue
				}
				verified, vErr := solana.VerifyIncomingSPLTransfer(parsed, inv.ReceivingAddress, trustedMint, trustedDec)
				if vErr != nil {
					continue
				}
				credited = verified.AmountUnits
			}

			changed, newStatus, recErr := r.repo.RecordChainPaymentAtomic(ctx, inv, si.Signature, si.Slot, credited, commitment, provName)
			if recErr == nil && changed {
				_ = r.repo.NotifyEvent(ctx, map[string]any{
					"event":       "invoice." + newStatus,
					"chain":       "solana",
					"network":     r.cfg.Network,
					"merchant_id": inv.MerchantID.String(),
					"invoice_id":  inv.PublicID,
					"timestamp":   time.Now().UTC().Format(time.RFC3339),
					"data": map[string]any{
						"invoice_id":   inv.PublicID,
						"chain":        "solana",
						"asset":        inv.Asset,
						"tx_id":        si.Signature,
						"amount_units": credited,
						"status":       newStatus,
					},
				})
			}
		}
	}

	_ = r.repo.UpdateChainCheckpoint(ctx, "solana", r.cfg.Network, int64(maxSlot), lastSig, r.manager.ActiveProviderName(), hadGap)
	return nil
}
