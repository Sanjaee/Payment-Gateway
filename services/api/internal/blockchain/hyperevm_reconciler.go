package blockchain

import (
	"context"
	"log/slog"
	"math/big"
	"strings"
	"sync"
	"time"

	"btc-gateway/api/internal/evm"
	"btc-gateway/api/internal/provider"
	"btc-gateway/api/internal/repository"
)

type HyperEVMReconcilerConfig struct {
	Network      string
	PollInterval time.Duration
	Logger       *slog.Logger
}

type HyperEVMReconciler struct {
	cfg     HyperEVMReconcilerConfig
	manager *provider.HyperEVMManager
	repo    *repository.Repository
	logger  *slog.Logger

	mu             sync.Mutex
	lastBalanceWei map[string]string
}

func NewHyperEVMReconciler(cfg HyperEVMReconcilerConfig, manager *provider.HyperEVMManager, repo *repository.Repository) *HyperEVMReconciler {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 10 * time.Second
	}
	return &HyperEVMReconciler{
		cfg:            cfg,
		manager:        manager,
		repo:           repo,
		logger:         cfg.Logger,
		lastBalanceWei: make(map[string]string),
	}
}

func (r *HyperEVMReconciler) Run(ctx context.Context) {
	if r.manager == nil || r.manager.Mode() == "disabled" {
		return
	}
	r.logger.Info("hyperevm_reconciler_started", slog.String("hype_network", r.cfg.Network))
	r.reconcileOnce(ctx)
	ticker := time.NewTicker(r.cfg.PollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.reconcileOnce(ctx)
		}
	}
}

func (r *HyperEVMReconciler) reconcileOnce(ctx context.Context) {
	if r.repo == nil || r.manager == nil {
		return
	}
	_, _ = r.repo.ExpireStaleMultiChainInvoices(ctx, "hyperevm", r.cfg.Network)

	wallets, err := r.repo.ListAllActiveEVMWallets(ctx, "hyperevm", r.cfg.Network)
	if err != nil {
		r.logger.Warn("hyperevm_list_wallets_error", slog.String("error", err.Error()))
		return
	}
	invoices, err := r.repo.ListActiveMultiChainInvoices(ctx, "hyperevm", r.cfg.Network, 200)
	if err != nil {
		r.logger.Warn("hyperevm_list_invoices_error", slog.String("error", err.Error()))
		return
	}
	if len(wallets) == 0 && len(invoices) == 0 {
		return
	}

	head, err := r.manager.BlockNumber(ctx)
	if err != nil || head == 0 {
		return
	}

	// Build lookup map of watched lowercase addresses.
	walletByAddr := make(map[string]repository.EVMWalletRecord, len(wallets))
	for _, w := range wallets {
		norm := evm.NormalizeAddress(w.PublicAddress)
		if norm == "" {
			continue
		}
		walletByAddr[norm] = w
		bCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		bal, bErr := r.manager.GetBalance(bCtx, w.PublicAddress)
		cancel()
		if bErr == nil && bal != nil {
			_ = r.repo.UpdateEVMWalletBalance(ctx, w.ID, bal, head)
			r.maybeNotifyBalanceChange(ctx, w, bal, head)
		}
	}

	// Index active invoices by lowercase receiving address.
	invByAddr := make(map[string][]repository.PaymentInvoiceRecord)
	for _, inv := range invoices {
		norm := evm.NormalizeAddress(inv.ReceivingAddress)
		if norm != "" {
			invByAddr[norm] = append(invByAddr[norm], inv)
		}
	}

	// Scan new blocks sequentially bounded to at most 20 blocks per tick for safety.
	cp, cpErr := r.repo.GetChainCheckpoint(ctx, "hyperevm", r.cfg.Network)
	var fromBlock uint64
	if cpErr == nil && cp.LastSlotOrHeight > 0 {
		fromBlock = uint64(cp.LastSlotOrHeight) + 1
	} else {
		fromBlock = head
	}
	if head > fromBlock+20 {
		fromBlock = head - 20
	}
	hadGap := false
	lastScanned := fromBlock - 1

	for bn := fromBlock; bn <= head; bn++ {
		if ctx.Err() != nil {
			break
		}
		bCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		blk, provName, gErr := r.manager.GetBlockByNumber(bCtx, bn)
		cancel()
		if gErr != nil || blk == nil {
			hadGap = true
			break
		}
		blkTime := time.Now().UTC()
		if ts, tErr := evm.ParseHexUint64(blk.Timestamp); tErr == nil && ts > 0 {
			blkTime = time.Unix(int64(ts), 0).UTC()
		}
		for _, tx := range blk.Transactions {
			fromNorm := evm.NormalizeAddress(tx.From)
			toNorm := evm.NormalizeAddress(tx.To)
			valWei, vErr := evm.ParseHexBigInt(tx.Value)
			if vErr != nil || valWei.Sign() <= 0 {
				continue
			}
			_, fromWatched := walletByAddr[fromNorm]
			_, toWatched := walletByAddr[toNorm]
			invs := invByAddr[toNorm]
			if !fromWatched && !toWatched && len(invs) == 0 {
				continue
			}
			rcpt, rErr := r.manager.GetTransactionReceipt(ctx, tx.Hash)
			if rErr != nil || rcpt == nil || !strings.EqualFold(rcpt.Status, "0x1") {
				continue
			}
			feeWei := "0"
			if gu, e1 := evm.ParseHexBigInt(rcpt.GasUsed); e1 == nil {
				if gp, e2 := evm.ParseHexBigInt(rcpt.EffectiveGasPrice); e2 == nil {
					feeWei = new(big.Int).Mul(gu, gp).String()
				}
			}
			amtDisplay := evm.FormatWei(valWei, 9)
			if w, ok := walletByAddr[toNorm]; ok && fromNorm != toNorm {
				_ = r.repo.UpsertEVMWalletTransaction(ctx, repository.EVMWalletTxInput{
					MerchantID:          w.MerchantID,
					WalletID:            w.ID,
					Chain:               "hyperevm",
					Network:             r.cfg.Network,
					TxID:                tx.Hash,
					Asset:               "HYPE",
					Decimals:            18,
					Direction:           "incoming",
					AmountWei:           valWei.String(),
					AmountDisplay:       amtDisplay,
					Address:             w.PublicAddress,
					CounterpartyAddress: tx.From,
					Status:              "confirmed",
					BlockNumber:         bn,
					FeeWei:              feeWei,
					ProviderName:        provName,
					BlockTime:           blkTime,
				})
			}
			if w, ok := walletByAddr[fromNorm]; ok {
				_ = r.repo.UpsertEVMWalletTransaction(ctx, repository.EVMWalletTxInput{
					MerchantID:          w.MerchantID,
					WalletID:            w.ID,
					Chain:               "hyperevm",
					Network:             r.cfg.Network,
					TxID:                tx.Hash,
					Asset:               "HYPE",
					Decimals:            18,
					Direction:           "outgoing",
					AmountWei:           valWei.String(),
					AmountDisplay:       amtDisplay,
					Address:             tx.To,
					CounterpartyAddress: w.PublicAddress,
					Status:              "confirmed",
					BlockNumber:         bn,
					FeeWei:              feeWei,
					ProviderName:        provName,
					BlockTime:           blkTime,
				})
			}

			// Match incoming native HYPE transfer against active invoices on this address.
			if fromNorm != toNorm && len(invs) > 0 {
				for _, inv := range invs {
					if inv.BaselineSlot > 0 && bn <= inv.BaselineSlot {
						continue
					}
					if claimed, cErr := r.repo.IsChainTxClaimedByOtherInvoice(ctx, "hyperevm", r.cfg.Network, tx.Hash, inv.ID); cErr == nil && claimed {
						continue
					}
					expectedWei := evm.GweiToWei(inv.ExpectedAmountUnits)
					if !matchHyperEVMAmount(valWei, expectedWei) {
						continue
					}
					receivedGwei := new(big.Int).Quo(valWei, evm.WeiPerGwei).Int64()
					changed, newStatus, recErr := r.repo.RecordChainPaymentAtomic(ctx, inv, tx.Hash, bn, receivedGwei, "confirmed", provName)
					if recErr == nil && changed {
						_ = r.repo.NotifyEvent(ctx, map[string]any{
							"event":       "invoice." + newStatus,
							"chain":       "hyperevm",
							"network":     r.cfg.Network,
							"merchant_id": inv.MerchantID.String(),
							"invoice_id":  inv.PublicID,
							"timestamp":   time.Now().UTC().Format(time.RFC3339),
							"data": map[string]any{
								"invoice_id":   inv.PublicID,
								"chain":        "hyperevm",
								"asset":        "HYPE",
								"tx_id":        tx.Hash,
								"status":       newStatus,
								"block_number": bn,
							},
						})
						break
					}
				}
			}
		}
		lastScanned = bn
	}

	if lastScanned >= fromBlock || cp.LastSlotOrHeight == 0 {
		_ = r.repo.UpdateChainCheckpoint(ctx, "hyperevm", r.cfg.Network, int64(lastScanned), "", r.manager.Snapshot().ActiveProvider, hadGap)
	}
}

// matchHyperEVMAmount accepts exact amount or up to +1% tolerance to avoid misattributing unrelated deposits.
func matchHyperEVMAmount(paidWei, expectedWei *big.Int) bool {
	if paidWei == nil || expectedWei == nil || expectedWei.Sign() <= 0 || paidWei.Sign() <= 0 {
		return false
	}
	if paidWei.Cmp(expectedWei) < 0 {
		return false
	}
	maxWei := new(big.Int).Mul(expectedWei, big.NewInt(101))
	maxWei.Quo(maxWei, big.NewInt(100))
	return paidWei.Cmp(maxWei) <= 0
}

func (r *HyperEVMReconciler) maybeNotifyBalanceChange(ctx context.Context, w repository.EVMWalletRecord, balWei *big.Int, blockNum uint64) {
	key := w.ID.String()
	newStr := balWei.String()
	r.mu.Lock()
	prevStr, seen := r.lastBalanceWei[key]
	r.lastBalanceWei[key] = newStr
	r.mu.Unlock()
	if !seen || prevStr == newStr {
		return
	}
	prevBal, _ := new(big.Int).SetString(prevStr, 10)
	if prevBal == nil {
		prevBal = big.NewInt(0)
	}
	delta := new(big.Int).Sub(balWei, prevBal)
	dir := "incoming"
	if delta.Sign() < 0 {
		dir = "outgoing"
		delta.Abs(delta)
	}
	_ = r.repo.NotifyEvent(ctx, map[string]any{
		"event":       "hyperevm.wallet.updated",
		"chain":       "hyperevm",
		"network":     r.cfg.Network,
		"merchant_id": w.MerchantID.String(),
		"timestamp":   time.Now().UTC().Format(time.RFC3339),
		"data": map[string]any{
			"wallet_id":      w.ID.String(),
			"asset":          "HYPE",
			"direction":      dir,
			"delta_display":  evm.FormatWei(delta, 9),
			"balance_wei":    newStr,
			"balance_hype":   evm.FormatWei(balWei, 9),
			"block_number":   blockNum,
		},
	})
}
