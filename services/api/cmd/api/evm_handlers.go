package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"time"

	"btc-gateway/api/internal/auth"
	"btc-gateway/api/internal/evm"
	"btc-gateway/api/internal/repository"
	"btc-gateway/api/internal/security"

	"github.com/google/uuid"
)

func (s *Server) handleRegisterHyperEVMWallet(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	var req struct {
		Label             string `json:"label"`
		PublicAddress     string `json:"public_address"`
		DerivationPath    string `json:"derivation_path"`
		Network           string `json:"network"`
		WalletID          string `json:"wallet_id"`
		MasterFingerprint string `json:"master_fingerprint"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid request body")
		return
	}
	addr := strings.TrimSpace(req.PublicAddress)
	if err := evm.ValidateAddress(addr); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_evm_address", "Invalid 0x EVM public address")
		return
	}
	netCode := s.cfg.HypeNetwork
	if strings.TrimSpace(req.Network) != "" {
		norm := evm.NormalizeNetwork(req.Network)
		if norm == "" {
			writeError(w, http.StatusBadRequest, "invalid_network", "HyperEVM network must be mainnet or testnet")
			return
		}
		if norm != s.cfg.HypeNetwork {
			writeError(w, http.StatusBadRequest, "network_mismatch", "Requested HyperEVM network does not match server cluster")
			return
		}
		netCode = norm
	}

	fp := strings.ToLower(strings.TrimSpace(req.MasterFingerprint))
	if fp != "" && !masterFingerprintRegex.MatchString(fp) {
		writeError(w, http.StatusBadRequest, "invalid_fingerprint", "Master fingerprint must be 8 hexadecimal characters")
		return
	}

	var linkedWalletID *uuid.UUID
	isActiveLink := false
	rawWID := strings.TrimSpace(req.WalletID)
	if rawWID != "" {
		parsedWID, pErr := uuid.Parse(rawWID)
		if pErr != nil {
			writeError(w, http.StatusBadRequest, "invalid_wallet_id", "Invalid wallet_id UUID")
			return
		}
		userWallets, lErr := s.repo.ListWalletsByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network)
		if lErr != nil {
			s.writeInternalError(w, r, "wallet_lookup_failed", lErr)
			return
		}
		found := false
		for _, uw := range userWallets {
			if uw.ID == parsedWID {
				found = true
				linkedWalletID = &parsedWID
				if fp == "" {
					fp = strings.ToLower(strings.TrimSpace(uw.MasterFingerprint))
				}
				isActiveLink = uw.IsActive
				break
			}
		}
		if !found {
			writeError(w, http.StatusNotFound, "wallet_not_found", "Target wallet not found for this user")
			return
		}
	} else if activeBTC, bErr := s.repo.GetWalletByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network); bErr == nil {
		if fp == "" || strings.EqualFold(activeBTC.MasterFingerprint, fp) {
			idCopy := activeBTC.ID
			linkedWalletID = &idCopy
			if fp == "" {
				fp = strings.ToLower(strings.TrimSpace(activeBTC.MasterFingerprint))
			}
			isActiveLink = true
		} else if userWallets, lErr := s.repo.ListWalletsByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network); lErr == nil {
			for _, uw := range userWallets {
				if strings.EqualFold(uw.MasterFingerprint, fp) {
					idCopy := uw.ID
					linkedWalletID = &idCopy
					isActiveLink = uw.IsActive
					break
				}
			}
		}
	}

	deriv := strings.TrimSpace(req.DerivationPath)
	if deriv == "" {
		deriv = "m/44'/60'/0'/0/0"
	}
	rec, err := s.repo.RegisterEVMWallet(r.Context(), u.UserID, u.MerchantID, linkedWalletID, fp, "hyperevm", netCode, strings.TrimSpace(req.Label), addr, deriv)
	if err != nil {
		writeError(w, http.StatusConflict, "evm_wallet_register_failed", err.Error())
		return
	}
	if activeBTC, bErr := s.repo.GetWalletByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network); bErr == nil && (isActiveLink || (linkedWalletID != nil && *linkedWalletID == activeBTC.ID)) {
		_ = s.repo.SyncActiveEVMWalletForMaster(r.Context(), u.UserID, activeBTC.ID, activeBTC.MasterFingerprint)
		rec.IsActive = true
	}
	_ = s.repo.InsertAudit(r.Context(), repository.AuditLogInput{
		UserID:       &u.UserID,
		MerchantID:   &u.MerchantID,
		Network:      s.cfg.Network,
		ActorType:    "user",
		ActorID:      u.UserID.String(),
		Action:       "hyperevm_wallet.registered",
		ResourceType: "evm_wallet",
		ResourceID:   rec.ID.String(),
		IPAddress:    s.clientIPString(r),
		UserAgent:    r.UserAgent(),
		Metadata:     map[string]any{"hype_network": netCode, "derivation_path": deriv, "master_fingerprint": fp},
	})
	writeJSON(w, http.StatusCreated, map[string]any{"wallet": rec})
}

func (s *Server) handleListHyperEVMWallets(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	wallets, err := s.repo.ListEVMWallets(r.Context(), u.UserID, "hyperevm", s.cfg.HypeNetwork)
	if err != nil {
		s.writeInternalError(w, r, "hyperevm_wallets_error", err)
		return
	}
	activeBTC, btcErr := s.repo.GetWalletByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network)
	hasBTC := btcErr == nil

	type enrichedEVMWallet struct {
		repository.EVMWalletRecord
		HYPEBalance string `json:"hype_balance"`
		ChainID     int64  `json:"chain_id"`
	}
	chainID, _ := evm.ChainIDForNetwork(s.cfg.HypeNetwork)
	out := make([]enrichedEVMWallet, 0, len(wallets))
	var paired *enrichedEVMWallet

	for _, rec := range wallets {
		balWei, ok := new(big.Int).SetString(rec.BalanceWei, 10)
		if !ok || balWei == nil {
			balWei = big.NewInt(0)
		}
		if s.hypeMgr != nil && s.hypeMgr.Mode() != "disabled" {
			bCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			if liveBal, bErr := s.hypeMgr.GetBalance(bCtx, rec.PublicAddress); bErr == nil && liveBal != nil {
				balWei = liveBal
				rec.BalanceWei = liveBal.String()
				_ = s.repo.UpdateEVMWalletBalance(r.Context(), rec.ID, liveBal, s.hypeMgr.Snapshot().VerifiedBlock)
			}
			cancel()
		}
		ew := enrichedEVMWallet{
			EVMWalletRecord: rec,
			HYPEBalance:     evm.FormatWei(balWei, 9),
			ChainID:         chainID,
		}
		out = append(out, ew)
	}

	if hasBTC {
		for i := range out {
			if out[i].WalletID != nil && *out[i].WalletID == activeBTC.ID {
				paired = &out[i]
				break
			}
			if paired == nil && out[i].MasterFingerprint != "" && strings.EqualFold(out[i].MasterFingerprint, activeBTC.MasterFingerprint) {
				paired = &out[i]
			}
		}
	}
	if paired == nil && len(out) > 0 {
		paired = &out[0]
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"network":       s.cfg.HypeNetwork,
		"chain_id":      chainID,
		"wallets":       out,
		"active_wallet": paired,
	})
}

func (s *Server) handleHyperEVMFeeParams(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	if s.hypeMgr == nil || s.hypeMgr.Mode() == "disabled" {
		writeError(w, http.StatusServiceUnavailable, "hyperevm_unavailable", "HyperEVM provider is not configured")
		return
	}
	chainID, _ := evm.ChainIDForNetwork(s.cfg.HypeNetwork)
	var nonce uint64
	if wallet, err := s.repo.GetActiveEVMWalletForMerchant(r.Context(), u.MerchantID, "hyperevm", s.cfg.HypeNetwork); err == nil {
		if n, nErr := s.hypeMgr.GetTransactionCount(r.Context(), wallet.PublicAddress, "pending"); nErr == nil {
			nonce = n
		}
	}
	gasPrice, err := s.hypeMgr.GasPrice(r.Context())
	if err != nil || gasPrice == nil || gasPrice.Sign() <= 0 {
		gasPrice = big.NewInt(1_000_000_000) // safe 1 gwei fallback
	}
	tip, err := s.hypeMgr.MaxPriorityFeePerGas(r.Context())
	if err != nil || tip == nil || tip.Sign() <= 0 {
		tip = big.NewInt(100_000_000) // 0.1 gwei fallback
	}
	// Provide headroom so EIP-1559 txs confirm reliably across minor baseFee movement.
	maxFee := new(big.Int).Mul(gasPrice, big.NewInt(2))
	if maxFee.Cmp(tip) < 0 {
		maxFee = new(big.Int).Add(gasPrice, tip)
	}
	gasLimit := uint64(21_000)
	estFee := new(big.Int).Mul(maxFee, big.NewInt(int64(gasLimit)))
	feeEnabled := s.cfg.HypePlatformFeeEnabled()
	minFeeWei, ok := new(big.Int).SetString(s.cfg.HypePlatformFeeMinWei, 10)
	if !ok || minFeeWei.Sign() <= 0 {
		minFeeWei = new(big.Int).Set(evm.DefaultMinPlatformFeeWei)
	}
	minWithdrawWei := evm.MinWithdrawalWei(s.cfg.HypePlatformFeeBPS, minFeeWei, feeEnabled)
	resp := map[string]any{
		"network":                      s.cfg.HypeNetwork,
		"chain_id":                     chainID,
		"nonce":                        nonce,
		"gas_limit":                    gasLimit,
		"max_fee_per_gas_wei":          maxFee.String(),
		"max_priority_fee_per_gas_wei": tip.String(),
		"estimated_fee_wei":            estFee.String(),
		"estimated_fee_hype":           evm.FormatWei(estFee, 9),
		"platform_fee_enabled":         feeEnabled,
		"platform_fee_bps":             s.cfg.HypePlatformFeeBPS,
		"platform_fee_min_wei":         minFeeWei.String(),
		"min_withdrawal_wei":           minWithdrawWei.String(),
	}
	if feeEnabled {
		resp["platform_treasury_address"] = s.cfg.HypePlatformTreasuryAddress
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleHyperEVMBroadcast(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	if s.hypeMgr == nil || s.hypeMgr.Mode() == "disabled" {
		writeError(w, http.StatusServiceUnavailable, "hyperevm_unavailable", "HyperEVM provider is not configured")
		return
	}
	var req struct {
		RawTxHex       string `json:"raw_tx_hex"`
		FeeRawTxHex    string `json:"fee_raw_tx_hex"`
		To             string `json:"to_address"`
		AmountWei      string `json:"amount_wei"`
		PlatformFeeWei string `json:"platform_fee_wei"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid request body")
		return
	}
	dest := strings.TrimSpace(req.To)
	if err := evm.ValidateAddress(dest); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_destination", "Invalid 0x destination address")
		return
	}
	valWei, ok := new(big.Int).SetString(strings.TrimSpace(req.AmountWei), 10)
	if !ok || valWei.Sign() <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_amount", "amount_wei must be a positive integer")
		return
	}
	feeEnabled := s.cfg.HypePlatformFeeEnabled() && !strings.EqualFold(dest, s.cfg.HypePlatformTreasuryAddress)
	minFeeWei, ok := new(big.Int).SetString(s.cfg.HypePlatformFeeMinWei, 10)
	if !ok || minFeeWei.Sign() <= 0 {
		minFeeWei = new(big.Int).Set(evm.DefaultMinPlatformFeeWei)
	}
	minWithdrawWei := evm.MinWithdrawalWei(s.cfg.HypePlatformFeeBPS, minFeeWei, feeEnabled)
	if valWei.Cmp(minWithdrawWei) < 0 {
		writeError(w, http.StatusBadRequest, "min_withdrawal_not_met", fmt.Sprintf("Minimum HYPE withdrawal is %s HYPE", evm.FormatWei(minWithdrawWei, 9)))
		return
	}
	expectedFeeWei := evm.ComputePlatformFeeWei(valWei, s.cfg.HypePlatformFeeBPS, minFeeWei, feeEnabled)

	chainID, _ := evm.ChainIDForNetwork(s.cfg.HypeNetwork)
	fromAddr, txHash, nonce1, gasCost1, vErr := evm.VerifySignedEVMWithdrawalTxDetailed(req.RawTxHex, chainID, dest, valWei)
	if vErr != nil {
		writeError(w, http.StatusBadRequest, "evm_tx_verification_failed", vErr.Error())
		return
	}

	wallet, wErr := s.repo.GetActiveEVMWalletForMerchant(r.Context(), u.MerchantID, "hyperevm", s.cfg.HypeNetwork)
	if wErr != nil {
		writeError(w, http.StatusBadRequest, "missing_evm_wallet", "Activate your HyperEVM wallet first")
		return
	}
	if !strings.EqualFold(fromAddr, wallet.PublicAddress) {
		writeError(w, http.StatusForbidden, "signer_mismatch", "Signed transaction sender does not match your registered HyperEVM wallet")
		return
	}

	var feeTxHash string
	if expectedFeeWei.Sign() > 0 {
		if strings.TrimSpace(req.FeeRawTxHex) == "" {
			writeError(w, http.StatusBadRequest, "platform_fee_tx_required", "Signed platform fee transaction is required")
			return
		}
		from2, h2, nonce2, gasCost2, fErr := evm.VerifySignedEVMWithdrawalTxDetailed(req.FeeRawTxHex, chainID, s.cfg.HypePlatformTreasuryAddress, expectedFeeWei)
		if fErr != nil {
			writeError(w, http.StatusBadRequest, "platform_fee_mismatch", fErr.Error())
			return
		}
		if !strings.EqualFold(from2, fromAddr) {
			writeError(w, http.StatusForbidden, "signer_mismatch", "Platform fee transaction sender does not match withdrawal signer")
			return
		}
		if nonce2 != nonce1+1 {
			writeError(w, http.StatusBadRequest, "invalid_fee_nonce", fmt.Sprintf("Platform fee tx nonce must be %d (got %d)", nonce1+1, nonce2))
			return
		}
		if liveBal, bErr := s.hypeMgr.GetBalance(r.Context(), wallet.PublicAddress); bErr == nil && liveBal != nil {
			totalNeeded := new(big.Int).Add(valWei, expectedFeeWei)
			totalNeeded.Add(totalNeeded, gasCost1)
			totalNeeded.Add(totalNeeded, gasCost2)
			if liveBal.Cmp(totalNeeded) < 0 {
				writeError(w, http.StatusBadRequest, "insufficient_balance", "Insufficient HYPE balance to cover withdrawal, platform fee, and gas for both transactions")
				return
			}
		}
		feeTxHash = h2
	}

	broadcastHash, bErr := s.hypeMgr.SendRawTransaction(r.Context(), req.RawTxHex)
	if bErr != nil {
		writeError(w, http.StatusBadGateway, "broadcast_failed", bErr.Error())
		return
	}
	if broadcastHash == "" {
		broadcastHash = txHash
	}

	var pubID string
	if expectedFeeWei.Sign() > 0 {
		var rnd [10]byte
		_, _ = rand.Read(rnd[:])
		pubID = "hwd_" + hex.EncodeToString(rnd[:])
		if bFeeHash, bfErr := s.hypeMgr.SendRawTransaction(r.Context(), req.FeeRawTxHex); bfErr == nil && bFeeHash != "" {
			feeTxHash = bFeeHash
		}
		_ = s.repo.InsertEVMPlatformFeeRecord(r.Context(), repository.EVMPlatformFeeInput{
			Chain:               "hyperevm",
			Network:             s.cfg.HypeNetwork,
			WithdrawalPublicID:  pubID,
			MerchantID:          u.MerchantID,
			Asset:               "HYPE",
			FeeBPS:              s.cfg.HypePlatformFeeBPS,
			WithdrawalAmountWei: valWei.String(),
			FeeWei:              expectedFeeWei.String(),
			TreasuryAddress:     s.cfg.HypePlatformTreasuryAddress,
			TxHash:              broadcastHash,
			FeeTxHash:           feeTxHash,
		})
	}

	amtDisplay := evm.FormatWei(valWei, 9)
	feeDisplay := evm.FormatWei(expectedFeeWei, 9)
	_ = s.repo.InsertAudit(r.Context(), repository.AuditLogInput{
		UserID:       &u.UserID,
		MerchantID:   &u.MerchantID,
		Network:      s.cfg.Network,
		ActorType:    "user",
		ActorID:      u.UserID.String(),
		Action:       "hyperevm_withdrawal.broadcast",
		ResourceType: "evm_tx",
		ResourceID:   broadcastHash,
		IPAddress:    s.clientIPString(r),
		UserAgent:    r.UserAgent(),
		Metadata:     map[string]any{"hype_network": s.cfg.HypeNetwork, "chain_id": chainID, "amount_wei": valWei.String(), "platform_fee_wei": expectedFeeWei.String(), "fee_tx_hash": feeTxHash, "to_address": evm.ToChecksumAddress(dest)},
	})
	_ = s.repo.UpsertEVMWalletTransaction(r.Context(), repository.EVMWalletTxInput{
		MerchantID:          u.MerchantID,
		WalletID:            wallet.ID,
		Chain:               "hyperevm",
		Network:             s.cfg.HypeNetwork,
		TxID:                broadcastHash,
		Asset:               "HYPE",
		Decimals:            18,
		Direction:           "outgoing",
		AmountWei:           valWei.String(),
		AmountDisplay:       amtDisplay,
		Address:             evm.ToChecksumAddress(dest),
		CounterpartyAddress: wallet.PublicAddress,
		Status:              "broadcast",
		BlockTime:           time.Now().UTC(),
	})
	_ = s.repo.NotifyEvent(r.Context(), map[string]any{
		"event":       "hyperevm.withdrawal.broadcast",
		"chain":       "hyperevm",
		"network":     s.cfg.HypeNetwork,
		"merchant_id": u.MerchantID.String(),
		"timestamp":   time.Now().UTC().Format(time.RFC3339),
		"data": map[string]any{
			"tx_hash":          broadcastHash,
			"fee_tx_hash":      feeTxHash,
			"asset":            "HYPE",
			"direction":        "outgoing",
			"amount_wei":       valWei.String(),
			"platform_fee_wei": expectedFeeWei.String(),
			"amount_display":   amtDisplay,
			"to_address":       evm.ToChecksumAddress(dest),
		},
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"tx_hash":              broadcastHash,
		"fee_tx_hash":          feeTxHash,
		"platform_fee_wei":     expectedFeeWei.String(),
		"platform_fee_hype":    feeDisplay,
		"withdrawal_public_id": pubID,
		"network":              s.cfg.HypeNetwork,
		"chain_id":             chainID,
		"explorer_url":         evm.ExplorerTxURL(broadcastHash, s.cfg.HypeNetwork),
	})
}

func (s *Server) handleCreateHyperEVMInvoiceCore(
	r *http.Request,
	mRec repository.CreateMultiChainInvoiceInput,
) (repository.PaymentInvoiceRecord, int, string, string) {
	normNet := evm.NormalizeNetwork(mRec.Network)
	if normNet == "" {
		normNet = s.cfg.HypeNetwork
	}
	if normNet != s.cfg.HypeNetwork {
		return repository.PaymentInvoiceRecord{}, http.StatusBadRequest, "network_mismatch", "HyperEVM network does not match server cluster"
	}
	gwei, err := evm.AmountToGwei(mRec.ExpectedDisplay)
	if err != nil {
		return repository.PaymentInvoiceRecord{}, http.StatusBadRequest, "invalid_amount", err.Error()
	}
	if gwei < evm.MinHYPEGwei {
		return repository.PaymentInvoiceRecord{}, http.StatusBadRequest, "amount_below_minimum", fmt.Sprintf("Minimum HYPE invoice amount is %s HYPE", evm.FormatGwei(evm.MinHYPEGwei))
	}
	if err := security.ValidatePublicURL(mRec.SuccessURL, s.cfg.Network, true); err != nil {
		return repository.PaymentInvoiceRecord{}, http.StatusBadRequest, "invalid_url", "Invalid success_url"
	}
	if err := security.ValidatePublicURL(mRec.CancelURL, s.cfg.Network, true); err != nil {
		return repository.PaymentInvoiceRecord{}, http.StatusBadRequest, "invalid_url", "Invalid cancel_url"
	}

	evmWallet, err := s.repo.GetActiveEVMWalletForMerchant(r.Context(), mRec.MerchantID, "hyperevm", normNet)
	if err != nil {
		return repository.PaymentInvoiceRecord{}, http.StatusBadRequest, "missing_evm_wallet", "Register a non-custodial HyperEVM wallet before creating HYPE invoices"
	}

	var baselineBlock uint64
	if s.hypeMgr != nil && s.hypeMgr.Mode() != "disabled" {
		bCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		if liveBlk, bErr := s.hypeMgr.BlockNumber(bCtx); bErr == nil {
			baselineBlock = liveBlk
		} else {
			baselineBlock = s.hypeMgr.Snapshot().VerifiedBlock
		}
		cancel()
	}
	if baselineBlock == 0 {
		baselineBlock = evmWallet.LastCheckedBlock
	}

	mRec.Chain = "hyperevm"
	mRec.Network = normNet
	mRec.Asset = "HYPE"
	mRec.TokenMint = ""
	mRec.Decimals = evm.HYPEDecimalsGwei
	mRec.ExpectedUnits = gwei
	mRec.ExpectedDisplay = evm.FormatGwei(gwei)
	mRec.ReceivingAddress = evmWallet.PublicAddress
	mRec.BaselineSlot = baselineBlock
	mRec.SettlementPolicy = "confirmed"
	mRec.ExpiresAt = time.Now().UTC().Add(30 * time.Minute)

	rec, err := s.repo.CreateMultiChainInvoice(r.Context(), mRec)
	if err != nil {
		return repository.PaymentInvoiceRecord{}, http.StatusInternalServerError, "invoice_create_failed", "Failed to create HyperEVM invoice"
	}
	_ = s.repo.NotifyEvent(r.Context(), map[string]any{
		"event":       "invoice.created",
		"chain":       "hyperevm",
		"network":     normNet,
		"merchant_id": mRec.MerchantID.String(),
		"invoice_id":  rec.PublicID,
		"timestamp":   time.Now().UTC().Format(time.RFC3339),
		"data": map[string]any{
			"invoice_id": rec.PublicID,
			"chain":      "hyperevm",
			"asset":      "HYPE",
			"status":     rec.Status,
		},
	})
	return rec, http.StatusCreated, "", ""
}
