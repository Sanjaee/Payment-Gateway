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

	_, _ = r.repo.ExpireStaleMultiChainInvoices(ctx, "solana", r.cfg.Network)

	invoices, err := r.repo.ListActiveMultiChainInvoices(ctx, "solana", r.cfg.Network, r.cfg.MaxInvoices)
	if err != nil {
		return err
	}
	wallets, wErr := r.repo.ListAllActiveSolanaWallets(ctx, r.cfg.Network, r.cfg.MaxInvoices)
	if wErr != nil {
		r.logger.Warn("solana_list_active_wallets_error", slog.String("error", wErr.Error()))
	}
	addrs := make([]string, 0, len(invoices)*2+len(wallets))
	seenAddr := make(map[string]struct{}, len(invoices)*2+len(wallets))
	for _, inv := range invoices {
		if _, ok := seenAddr[inv.ReceivingAddress]; !ok {
			seenAddr[inv.ReceivingAddress] = struct{}{}
			addrs = append(addrs, inv.ReceivingAddress)
		}
		if inv.ReferencePubkey != "" {
			if _, ok := seenAddr[inv.ReferencePubkey]; !ok {
				seenAddr[inv.ReferencePubkey] = struct{}{}
				addrs = append(addrs, inv.ReferencePubkey)
			}
		}
	}
	for _, w := range wallets {
		if w.PublicAddress != "" {
			if _, ok := seenAddr[w.PublicAddress]; !ok {
				seenAddr[w.PublicAddress] = struct{}{}
				addrs = append(addrs, w.PublicAddress)
			}
		}
	}
	if r.wsMonitor != nil && len(addrs) > 0 {
		r.wsMonitor.SetAddresses(addrs)
	}

	snap := r.manager.Snapshot()
	var maxSlot uint64 = snap.VerifiedSlot
	var lastSig string
	hadGap := false

	// Monitor direct wallet SOL (and trusted SPL stablecoins: USDC, USDT) balance deltas for realtime UI updates & toasts.
	trustedTokens := solana.TrustedSPLTokens(r.cfg.Network)
	for _, w := range wallets {
		if ctx.Err() != nil {
			break
		}
		bCtx, bCancel := context.WithTimeout(ctx, 8*time.Second)
		lamports, bErr := r.manager.GetBalance(bCtx, w.PublicAddress, solana.CommitmentConfirmed)
		bCancel()
		if bErr != nil {
			r.logger.Warn("solana_wallet_balance_poll_error", slog.String("address", w.PublicAddress), slog.String("error", bErr.Error()))
			hadGap = true
		} else {
			r.recordAndNotifyWalletBalance(ctx, w, "SOL", "", 9, lamports)
		}

		for _, tok := range trustedTokens {
			if ctx.Err() != nil {
				break
			}
			tCtx, tCancel := context.WithTimeout(ctx, 8*time.Second)
			accounts, tErr := r.manager.GetTokenAccountsByOwner(tCtx, w.PublicAddress, tok.Mint, solana.CommitmentConfirmed)
			tCancel()
			if tErr == nil {
				var totalUnits int64
				for _, acc := range accounts {
					totalUnits += acc.AmountUnits
				}
				r.recordAndNotifyWalletBalance(ctx, w, tok.Asset, tok.Mint, tok.Decimals, totalUnits)
			}
		}

		// Sync recent confirmed/finalized wallet transactions (deposits & withdrawals) using cursor.
		if ctx.Err() == nil {
			sCtx, sCancel := context.WithTimeout(ctx, 10*time.Second)
			sigs, provName, sErr := r.manager.GetSignaturesForAddress(sCtx, w.PublicAddress, 15, "", w.LastSignature)
			sCancel()
			if sErr != nil {
				hadGap = true
				continue
			}
			var newestSig string
			var maxWalletSlot uint64
			parseFailed := false
			for _, si := range sigs {
				if si.Err != nil {
					continue
				}
				commitment := string(si.ConfirmationStatus)
				if commitment == "" {
					commitment = string(solana.CommitmentConfirmed)
				}
				if commitment != "confirmed" && commitment != "finalized" {
					continue
				}
				if newestSig == "" {
					newestSig = si.Signature
				}
				if si.Slot > maxWalletSlot {
					maxWalletSlot = si.Slot
				}
				if si.Slot > maxSlot {
					maxSlot = si.Slot
				}
				if lastSig == "" {
					lastSig = si.Signature
				}
				tCtx, tCancel := context.WithTimeout(ctx, 10*time.Second)
				parsed, pProv, tErr := r.manager.GetParsedTransaction(tCtx, si.Signature, si.ConfirmationStatus)
				tCancel()
				if tErr != nil || parsed == nil {
					hadGap = true
					parseFailed = true
					continue
				}
				if pProv != "" {
					provName = pProv
				}
				transfers := solana.ExtractWalletTransfersForTokens(parsed, w.PublicAddress, trustedTokens)
				for _, tr := range transfers {
					bt := time.Now().UTC()
					if tr.BlockTime > 0 {
						bt = time.Unix(tr.BlockTime, 0).UTC()
					} else if si.BlockTime != nil && *si.BlockTime > 0 {
						bt = time.Unix(*si.BlockTime, 0).UTC()
					}
					_ = r.repo.UpsertSolanaWalletTransaction(ctx, repository.SolanaWalletTxInput{
						MerchantID:          w.MerchantID,
						WalletID:            w.ID,
						Network:             r.cfg.Network,
						TxID:                tr.Signature,
						Asset:               tr.Asset,
						TokenMint:           tr.TokenMint,
						Decimals:            tr.Decimals,
						Direction:           tr.Direction,
						AmountUnits:         tr.AmountUnits,
						AmountDisplay:       solana.FormatBaseUnits(tr.AmountUnits, tr.Decimals),
						Address:             tr.Address,
						CounterpartyAddress: tr.Counterparty,
						Status:              commitment,
						Slot:                tr.Slot,
						FeeLamports:         tr.FeeLamports,
						ProviderName:        provName,
						BlockTime:           bt,
					})
				}
			}
			if newestSig != "" && newestSig != w.LastSignature && !parseFailed {
				_ = r.repo.UpdateSolanaWalletCursor(ctx, w.ID, maxWalletSlot, newestSig)
			}
		}
	}

	// Check each active Solana invoice against verified on-chain signatures & strict attribution rules.
	for _, inv := range invoices {
		if ctx.Err() != nil {
			break
		}
		type sigCandidate struct {
			info     solana.SignatureInfo
			provName string
		}
		seenSigs := make(map[string]struct{})
		candidates := make([]sigCandidate, 0, 16)

		// 1. Prioritize Solana Pay reference key lookup (exact 1:1 cryptographic binding, O(1)).
		if inv.ReferencePubkey != "" {
			rCtx, rCancel := context.WithTimeout(ctx, 10*time.Second)
			refSigs, refProv, rErr := r.manager.GetSignaturesForAddress(rCtx, inv.ReferencePubkey, 10, "", "")
			rCancel()
			if rErr != nil {
				hadGap = true
			} else {
				for _, si := range refSigs {
					if _, dup := seenSigs[si.Signature]; dup {
						continue
					}
					seenSigs[si.Signature] = struct{}{}
					candidates = append(candidates, sigCandidate{info: si, provName: refProv})
				}
			}
		}

		// 2. Fallback to receiving address bounded by baseline_signature watermark.
		sCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		sigs, provName, sErr := r.manager.GetSignaturesForAddress(sCtx, inv.ReceivingAddress, 15, "", inv.BaselineSignature)
		cancel()
		if sErr != nil {
			hadGap = true
		} else {
			for _, si := range sigs {
				if _, dup := seenSigs[si.Signature]; dup {
					continue
				}
				seenSigs[si.Signature] = struct{}{}
				candidates = append(candidates, sigCandidate{info: si, provName: provName})
			}
		}

		for _, cand := range candidates {
			si := cand.info
			candProv := cand.provName
			if si.Err != nil {
				continue
			}
			// Cheap pre-filters before calling GetParsedTransaction:
			if inv.BaselineSlot > 0 && si.Slot <= inv.BaselineSlot {
				continue
			}
			if inv.BaselineSignature != "" && si.Signature == inv.BaselineSignature {
				continue
			}
			if claimedOther, cErr := r.repo.IsChainTxClaimedByOtherInvoice(ctx, "solana", r.cfg.Network, si.Signature, inv.ID); cErr == nil && claimedOther {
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
			var transferAmounts []int64
			if inv.Asset == "SOL" {
				verified, vErr := solana.VerifyIncomingSOLTransfer(parsed, inv.ReceivingAddress)
				if vErr != nil {
					continue
				}
				credited = verified.Lamports
				transferAmounts = verified.TransferAmounts
			} else {
				trustedMint, trustedDec, ok := solana.TrustedSPLMint(r.cfg.Network, inv.Asset)
				if !ok || inv.TokenMint != trustedMint || inv.Decimals != trustedDec {
					continue
				}
				verified, vErr := solana.VerifyIncomingSPLTransfer(parsed, inv.ReceivingAddress, trustedMint, trustedDec)
				if vErr != nil {
					continue
				}
				credited = verified.AmountUnits
			}

			matched, effectiveUnits := matchSolanaTxToInvoice(inv, invoices, si, parsed, credited, transferAmounts)
			if !matched {
				continue
			}

			changed, newStatus, recErr := r.repo.RecordChainPaymentAtomic(ctx, inv, si.Signature, si.Slot, effectiveUnits, commitment, candProv)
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
						"amount_units": effectiveUnits,
						"status":       newStatus,
					},
				})
			}
		}
	}

	// Reconcile pending Solana platform fee withdrawal records against on-chain signature statuses.
	if feeSigs, fErr := r.repo.ListPendingSolanaPlatformFeeSigs(ctx, r.cfg.Network, 50); fErr == nil && len(feeSigs) > 0 {
		stCtx, stCancel := context.WithTimeout(ctx, 10*time.Second)
		statuses, sErr := r.manager.GetSignatureStatuses(stCtx, feeSigs)
		stCancel()
		if sErr == nil {
			for i, st := range statuses {
				if i >= len(feeSigs) || st == nil {
					continue
				}
				if st.Err != nil {
					_ = r.repo.UpdateSolanaPlatformFeeStatus(ctx, r.cfg.Network, feeSigs[i], "failed", st.Slot)
					continue
				}
				c := string(st.ConfirmationStatus)
				if c == "confirmed" || c == "finalized" {
					_ = r.repo.UpdateSolanaPlatformFeeStatus(ctx, r.cfg.Network, feeSigs[i], c, st.Slot)
					if st.Slot > maxSlot {
						maxSlot = st.Slot
					}
				}
			}
		}
	}

	_ = r.repo.UpdateChainCheckpoint(ctx, "solana", r.cfg.Network, int64(maxSlot), lastSig, r.manager.ActiveProviderName(), hadGap)
	return nil
}

func (r *SolanaReconciler) recordAndNotifyWalletBalance(
	ctx context.Context,
	w repository.SolanaWalletRecord,
	asset string,
	mint string,
	decimals int,
	units int64,
) {
	existed, prevUnits, err := r.repo.UpsertSolanaTokenBalance(ctx, w.MerchantID, w.ID, r.cfg.Network, asset, mint, decimals, units)
	if err != nil || !existed || units == prevUnits {
		return
	}
	delta := units - prevUnits
	direction := "incoming"
	absDelta := delta
	if delta < 0 {
		direction = "outgoing"
		absDelta = -delta
	}
	payload := map[string]any{
		"event":       "wallet.solana.balance_changed",
		"chain":       "solana",
		"network":     r.cfg.Network,
		"merchant_id": w.MerchantID.String(),
		"timestamp":   time.Now().UTC().Format(time.RFC3339),
		"data": map[string]any{
			"asset":           asset,
			"direction":       direction,
			"delta_units":     absDelta,
			"amount_display":  solana.FormatBaseUnits(absDelta, decimals),
			"new_units":       units,
			"balance_display": solana.FormatBaseUnits(units, decimals),
			"address":         w.PublicAddress,
		},
	}
	if w.WalletID != nil {
		payload["wallet_id"] = w.WalletID.String()
	}
	_ = r.repo.NotifyEvent(ctx, payload)
}

// matchSolanaTxToInvoice enforces creation watermarks, Solana Pay reference binding,
// per-instruction exact matching (handling shared treasury fee outputs), and tight amount
// attribution so historical or unrelated deposits can never falsely settle an invoice.
func matchSolanaTxToInvoice(
	inv repository.PaymentInvoiceRecord,
	allActive []repository.PaymentInvoiceRecord,
	si solana.SignatureInfo,
	parsed *solana.ParsedTransaction,
	creditedUnits int64,
	transferAmounts []int64,
) (bool, int64) {
	if creditedUnits <= 0 {
		return false, 0
	}

	// Rule A: Creation slot watermark.
	if inv.BaselineSlot > 0 && si.Slot <= inv.BaselineSlot {
		return false, 0
	}

	// Rule B: Baseline signature watermark.
	if inv.BaselineSignature != "" && si.Signature == inv.BaselineSignature {
		return false, 0
	}

	// Rule C: Block timestamp watermark (immune to local clock skew when BaselineSlot > 0).
	var txTime int64
	if parsed != nil && parsed.BlockTime != nil && *parsed.BlockTime > 0 {
		txTime = *parsed.BlockTime
	} else if si.BlockTime != nil && *si.BlockTime > 0 {
		txTime = *si.BlockTime
	}
	if inv.BaselineSlot == 0 {
		if txTime <= 0 {
			return false, 0
		}
		if !inv.CreatedAt.IsZero() && txTime < inv.CreatedAt.Unix()-5 {
			return false, 0
		}
		if !inv.ExpiresAt.IsZero() && txTime > inv.ExpiresAt.Unix()+300 {
			return false, 0
		}
	} else if txTime > 0 && !inv.ExpiresAt.IsZero() && txTime > inv.ExpiresAt.Unix()+900 {
		return false, 0
	}

	// Rule D: Solana Pay reference key binding (supports exact, underpaid, and overpaid).
	if inv.ReferencePubkey != "" && solana.TransactionHasAccountKey(parsed, inv.ReferencePubkey) {
		return true, creditedUnits
	}
	for _, other := range allActive {
		if other.ID == inv.ID || other.ReferencePubkey == "" {
			continue
		}
		if solana.TransactionHasAccountKey(parsed, other.ReferencePubkey) {
			return false, 0
		}
	}

	// Rule E: Manual copy-paste fallback without reference key.
	// First check exact per-instruction match (handles multi-instruction txs where a 2%
	// platform fee goes to the same treasury/merchant address as the invoice).
	for _, amt := range transferAmounts {
		if amt == inv.ExpectedAmountUnits && amt <= creditedUnits {
			return true, inv.ExpectedAmountUnits
		}
	}
	if creditedUnits == inv.ExpectedAmountUnits {
		return true, creditedUnits
	}
	if creditedUnits < inv.ExpectedAmountUnits {
		return false, 0
	}
	maxTol := inv.ExpectedAmountUnits / 100
	if maxTol < 1000 {
		maxTol = 1000
	}
	if creditedUnits > inv.ExpectedAmountUnits+maxTol {
		return false, 0
	}
	for _, other := range allActive {
		if other.ID == inv.ID {
			continue
		}
		if other.ReceivingAddress == inv.ReceivingAddress && other.Asset == inv.Asset && other.ExpectedAmountUnits == creditedUnits {
			return false, 0
		}
	}
	return true, creditedUnits
}
