package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"btc-gateway/api/internal/auth"
	"btc-gateway/api/internal/repository"
	"btc-gateway/api/internal/security"
	"btc-gateway/api/internal/solana"

	"github.com/google/uuid"
)

func (s *Server) handleRegisterSolanaWallet(w http.ResponseWriter, r *http.Request) {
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
	if err := solana.ValidateAddress(addr); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_solana_address", "Invalid Base58 Solana public address")
		return
	}
	netCode := s.cfg.SolNetwork
	if strings.TrimSpace(req.Network) != "" {
		norm := solana.NormalizeNetwork(req.Network)
		if norm == "" {
			writeError(w, http.StatusBadRequest, "invalid_network", "Solana network must be mainnet-beta or devnet")
			return
		}
		if norm != s.cfg.SolNetwork {
			writeError(w, http.StatusBadRequest, "network_mismatch", "Requested Solana network does not match server cluster")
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
		deriv = "m/44'/501'/0'/0'"
	}
	rec, err := s.repo.RegisterSolanaWallet(r.Context(), u.UserID, u.MerchantID, linkedWalletID, fp, netCode, strings.TrimSpace(req.Label), addr, deriv)
	if err != nil {
		writeError(w, http.StatusConflict, "solana_wallet_register_failed", err.Error())
		return
	}
	if activeBTC, bErr := s.repo.GetWalletByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network); bErr == nil && (isActiveLink || (linkedWalletID != nil && *linkedWalletID == activeBTC.ID)) {
		_ = s.repo.SyncActiveSolanaWalletForMaster(r.Context(), u.UserID, activeBTC.ID, activeBTC.MasterFingerprint)
		rec.IsActive = true
	}
	_ = s.repo.InsertAudit(r.Context(), repository.AuditLogInput{
		UserID:       &u.UserID,
		MerchantID:   &u.MerchantID,
		Network:      s.cfg.Network,
		ActorType:    "user",
		ActorID:      u.UserID.String(),
		Action:       "solana_wallet.registered",
		ResourceType: "solana_wallet",
		ResourceID:   rec.ID.String(),
		IPAddress:    s.clientIPString(r),
		UserAgent:    r.UserAgent(),
		Metadata:     map[string]any{"sol_network": netCode, "derivation_path": deriv, "master_fingerprint": fp},
	})
	writeJSON(w, http.StatusCreated, map[string]any{"wallet": rec})
}

func (s *Server) handleListSolanaWallets(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	wallets, err := s.repo.ListSolanaWallets(r.Context(), u.UserID, s.cfg.SolNetwork)
	if err != nil {
		s.writeInternalError(w, r, "solana_wallets_error", err)
		return
	}

	activeBTC, btcErr := s.repo.GetWalletByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network)
	hasBTC := btcErr == nil

	// Enrich with cached/live SOL, USDC & USDT balances when SolanaManager has healthy providers.
	type enrichedWallet struct {
		repository.SolanaWalletRecord
		SOLBalanceUnits  int64  `json:"sol_balance_lamports"`
		SOLBalance       string `json:"sol_balance"`
		USDCBalanceUnits int64  `json:"usdc_balance_units"`
		USDCBalance      string `json:"usdc_balance"`
		USDCMint         string `json:"usdc_mint,omitempty"`
		USDCATA          string `json:"usdc_ata,omitempty"`
		USDTBalanceUnits int64  `json:"usdt_balance_units"`
		USDTBalance      string `json:"usdt_balance"`
		USDTMint         string `json:"usdt_mint,omitempty"`
		USDTATA          string `json:"usdt_ata,omitempty"`
	}
	out := make([]enrichedWallet, 0, len(wallets))
	var paired *enrichedWallet
	var legacyFallback *enrichedWallet
	usdcMint, usdcDec, hasUSDC := solana.TrustedUSDCMint(s.cfg.SolNetwork)
	usdtMint, usdtDec, hasUSDT := solana.TrustedUSDTMint(s.cfg.SolNetwork)

	for _, wRec := range wallets {
		ew := enrichedWallet{
			SolanaWalletRecord: wRec,
			SOLBalance:         "0.000000000",
			USDCBalance:        "0.000000",
			USDTBalance:        "0.000000",
		}
		if hasUSDC {
			ew.USDCMint = usdcMint
			if ata, aErr := solana.DeriveAssociatedTokenAddress(wRec.PublicAddress, usdcMint); aErr == nil {
				ew.USDCATA = ata
			}
		}
		if hasUSDT {
			ew.USDTMint = usdtMint
			if ata, aErr := solana.DeriveAssociatedTokenAddress(wRec.PublicAddress, usdtMint); aErr == nil {
				ew.USDTATA = ata
			}
		}
		if s.solMgr != nil && s.solMgr.Snapshot().HealthyCount > 0 {
			if lamports, bErr := s.solMgr.GetBalance(r.Context(), wRec.PublicAddress, solana.CommitmentConfirmed); bErr == nil {
				ew.SOLBalanceUnits = lamports
				ew.SOLBalance = solana.FormatBaseUnits(lamports, 9)
				_ = s.repo.UpsertTokenBalance(r.Context(), u.MerchantID, wRec.ID, "solana", s.cfg.SolNetwork, "SOL", "", 9, lamports, lamports)
			}
			if hasUSDC {
				if accts, tErr := s.solMgr.GetTokenAccountsByOwner(r.Context(), wRec.PublicAddress, usdcMint, solana.CommitmentConfirmed); tErr == nil {
					var totalUSDC int64
					for _, a := range accts {
						totalUSDC += a.AmountUnits
					}
					ew.USDCBalanceUnits = totalUSDC
					ew.USDCBalance = solana.FormatBaseUnits(totalUSDC, usdcDec)
					_ = s.repo.UpsertTokenBalance(r.Context(), u.MerchantID, wRec.ID, "solana", s.cfg.SolNetwork, "USDC", usdcMint, usdcDec, totalUSDC, totalUSDC)
				}
			}
			if hasUSDT {
				if accts, tErr := s.solMgr.GetTokenAccountsByOwner(r.Context(), wRec.PublicAddress, usdtMint, solana.CommitmentConfirmed); tErr == nil {
					var totalUSDT int64
					for _, a := range accts {
						totalUSDT += a.AmountUnits
					}
					ew.USDTBalanceUnits = totalUSDT
					ew.USDTBalance = solana.FormatBaseUnits(totalUSDT, usdtDec)
					_ = s.repo.UpsertTokenBalance(r.Context(), u.MerchantID, wRec.ID, "solana", s.cfg.SolNetwork, "USDT", usdtMint, usdtDec, totalUSDT, totalUSDT)
				}
			}
		}
		out = append(out, ew)
	}

	if hasBTC {
		for i := range out {
			wRec := &out[i]
			if wRec.WalletID != nil && *wRec.WalletID == activeBTC.ID {
				paired = wRec
				break
			}
			if paired == nil && wRec.MasterFingerprint != "" && strings.EqualFold(wRec.MasterFingerprint, activeBTC.MasterFingerprint) {
				paired = wRec
			}
			if legacyFallback == nil && wRec.WalletID == nil && wRec.MasterFingerprint == "" {
				legacyFallback = wRec
			}
		}
		if paired == nil && legacyFallback != nil {
			paired = legacyFallback
		}
	} else if len(out) > 0 {
		paired = &out[0]
	}

	// Put the paired wallet first in the list cleanly.
	if paired != nil {
		ordered := make([]enrichedWallet, 0, len(out))
		ordered = append(ordered, *paired)
		for _, item := range out {
			if item.ID != paired.ID {
				ordered = append(ordered, item)
			}
		}
		out = ordered
	}

	var pairedWalletID string
	var pairedFP string
	if hasBTC {
		pairedWalletID = activeBTC.ID.String()
		pairedFP = activeBTC.MasterFingerprint
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"network":            s.cfg.SolNetwork,
		"wallets":            out,
		"active_wallet":      paired,
		"paired_wallet_id":   pairedWalletID,
		"paired_fingerprint": pairedFP,
	})
}

func (s *Server) handleListMultiChainBalances(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	tokenBalances, err := s.repo.ListMerchantTokenBalances(r.Context(), u.MerchantID)
	if err != nil {
		s.writeInternalError(w, r, "balances_error", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"bitcoin_network": s.cfg.Network,
		"solana_network":  s.cfg.SolNetwork,
		"token_balances":  tokenBalances,
	})
}

func (s *Server) handleListMultiChainInvoices(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	chain := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("chain")))
	if chain != "" && chain != "bitcoin" && chain != "solana" && chain != "hyperevm" {
		writeError(w, http.StatusBadRequest, "invalid_chain", "chain must be bitcoin, solana, or hyperevm")
		return
	}
	list, err := s.repo.ListMerchantMultiChainInvoices(r.Context(), u.MerchantID, chain, 100)
	if err != nil {
		s.writeInternalError(w, r, "multichain_invoices_error", err)
		return
	}
	baseURL := strings.TrimRight(s.cfg.PublicBaseURL, "/")
	for i := range list {
		list[i].InvoiceURL = baseURL + "/checkout/" + list[i].PublicID
		list[i].QR = repository.BuildPaymentURI(list[i].Chain, list[i].Network, list[i].ReceivingAddress, list[i].Asset, list[i].ExpectedAmountDisplay, list[i].TokenMint, list[i].ReferencePubkey)
	}
	writeJSON(w, http.StatusOK, map[string]any{"invoices": list})
}

// handleCreateSolanaInvoiceCore validates chain/network/asset/mint/decimals strictly
// and assigns the merchant's watch-only Solana address (non-custodial).
func (s *Server) handleCreateSolanaInvoiceCore(
	r *http.Request,
	mRec repository.CreateMultiChainInvoiceInput,
) (repository.PaymentInvoiceRecord, int, string, string) {
	normNet := solana.NormalizeNetwork(mRec.Network)
	if normNet == "" {
		normNet = s.cfg.SolNetwork
	}
	if normNet != s.cfg.SolNetwork {
		return repository.PaymentInvoiceRecord{}, http.StatusBadRequest, "network_mismatch", "Solana network does not match server cluster"
	}
	asset := strings.ToUpper(strings.TrimSpace(mRec.Asset))
	var decimals int
	var mint string
	switch asset {
	case "SOL":
		decimals = 9
	case "USDC", "USDT":
		var ok bool
		mint, decimals, ok = solana.TrustedSPLMint(normNet, asset)
		if !ok {
			return repository.PaymentInvoiceRecord{}, http.StatusBadRequest, "unsupported_asset", asset + " is not configured for this Solana network"
		}
	default:
		return repository.PaymentInvoiceRecord{}, http.StatusBadRequest, "unsupported_asset", "Only SOL, USDC, and USDT assets are supported on Solana"
	}

	units, err := solana.AmountToBaseUnits(mRec.ExpectedDisplay, decimals)
	if err != nil {
		return repository.PaymentInvoiceRecord{}, http.StatusBadRequest, "invalid_amount", err.Error()
	}
	if err := security.ValidatePublicURL(mRec.SuccessURL, s.cfg.Network, true); err != nil {
		return repository.PaymentInvoiceRecord{}, http.StatusBadRequest, "invalid_url", "Invalid success_url"
	}
	if err := security.ValidatePublicURL(mRec.CancelURL, s.cfg.Network, true); err != nil {
		return repository.PaymentInvoiceRecord{}, http.StatusBadRequest, "invalid_url", "Invalid cancel_url"
	}

	solWallet, err := s.repo.GetActiveSolanaWalletForMerchant(r.Context(), mRec.MerchantID, normNet)
	if err != nil {
		return repository.PaymentInvoiceRecord{}, http.StatusBadRequest, "missing_solana_wallet", "Register a non-custodial Solana wallet before creating SOL/USDC/USDT invoices"
	}

	refPubkey, err := solana.GenerateReferencePubkey()
	if err != nil {
		return repository.PaymentInvoiceRecord{}, http.StatusInternalServerError, "reference_gen_failed", "Failed to generate Solana Pay reference key"
	}

	var baselineSlot uint64
	var baselineSig string
	if s.solMgr != nil {
		slotCtx, slotCancel := context.WithTimeout(r.Context(), 5*time.Second)
		if liveSlot, sErr := s.solMgr.GetSlot(slotCtx, solana.CommitmentConfirmed); sErr == nil {
			baselineSlot = liveSlot
		} else {
			baselineSlot = s.solMgr.Snapshot().VerifiedSlot
		}
		slotCancel()

		sigCtx, sigCancel := context.WithTimeout(r.Context(), 5*time.Second)
		if sigs, _, sErr := s.solMgr.GetSignaturesForAddress(sigCtx, solWallet.PublicAddress, 1, "", ""); sErr == nil && len(sigs) > 0 {
			baselineSig = sigs[0].Signature
			if sigs[0].Slot > baselineSlot {
				baselineSlot = sigs[0].Slot
			}
		}
		sigCancel()
	}
	if baselineSlot == 0 {
		baselineSlot = solWallet.LastCheckedSlot
	}
	if baselineSig == "" {
		baselineSig = solWallet.LastSignature
	}

	mRec.Chain = "solana"
	mRec.Network = normNet
	mRec.Asset = asset
	mRec.TokenMint = mint
	mRec.Decimals = decimals
	mRec.ExpectedUnits = units
	mRec.ExpectedDisplay = solana.FormatBaseUnits(units, decimals)
	mRec.ReceivingAddress = solWallet.PublicAddress
	mRec.ReferencePubkey = refPubkey
	mRec.BaselineSlot = baselineSlot
	mRec.BaselineSignature = baselineSig
	mRec.SettlementPolicy = "confirmed"
	mRec.ExpiresAt = time.Now().UTC().Add(30 * time.Minute)

	rec, err := s.repo.CreateMultiChainInvoice(r.Context(), mRec)
	if err != nil {
		return repository.PaymentInvoiceRecord{}, http.StatusInternalServerError, "invoice_create_failed", "Failed to create Solana invoice"
	}
	_ = s.repo.NotifyEvent(r.Context(), map[string]any{
		"event":       "invoice.created",
		"chain":       "solana",
		"network":     normNet,
		"merchant_id": mRec.MerchantID.String(),
		"invoice_id":  rec.PublicID,
		"timestamp":   time.Now().UTC().Format(time.RFC3339),
		"data": map[string]any{
			"invoice_id": rec.PublicID,
			"chain":      "solana",
			"asset":      rec.Asset,
			"status":     rec.Status,
		},
	})
	return rec, http.StatusCreated, "", ""
}

// handleSolanaProviderWebhook accepts authenticated Helius/QuickNode webhooks as wake-up hints.
// Payments are NEVER credited solely from webhook payloads; verification happens on-chain via SolanaReconciler.
func (s *Server) handleSolanaProviderWebhook(w http.ResponseWriter, r *http.Request) {
	if s.cfg.SolWebhookSecret == "" {
		writeError(w, http.StatusServiceUnavailable, "webhook_unconfigured", "Solana provider webhook secret not configured")
		return
	}
	provided := strings.TrimSpace(r.Header.Get("Authorization"))
	if !hmac.Equal([]byte(provided), []byte(s.cfg.SolWebhookSecret)) &&
		!hmac.Equal([]byte(strings.TrimPrefix(provided, "Bearer ")), []byte(s.cfg.SolWebhookSecret)) {
		writeError(w, http.StatusUnauthorized, "invalid_signature", "Invalid Solana webhook authorization")
		return
	}
	var payload any
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid JSON payload")
		return
	}
	_ = s.repo.NotifyEvent(r.Context(), map[string]any{
		"event":     "solana.webhook_received",
		"chain":     "solana",
		"network":   s.cfg.SolNetwork,
		"timestamp": time.Now().UTC().Format(time.RFC3339),
	})
	writeJSON(w, http.StatusOK, map[string]any{"accepted": true})
}

func (s *Server) handleSolanaLatestBlockhash(w http.ResponseWriter, r *http.Request) {
	if s.solMgr == nil || s.solMgr.Mode() == "disabled" {
		writeError(w, http.StatusServiceUnavailable, "solana_unavailable", "Solana provider is not configured")
		return
	}
	bh, err := s.solMgr.GetLatestBlockhash(r.Context(), solana.CommitmentFinalized)
	if err != nil {
		writeError(w, http.StatusBadGateway, "solana_rpc_error", "Failed to fetch latest Solana blockhash")
		return
	}
	enabled := s.cfg.SolPlatformFeeEnabled()
	splEnabled := s.cfg.SolSPLPlatformFeeEnabled()
	minWithdraw := solana.MinWithdrawalLamports(s.cfg.SolPlatformFeeBPS, s.cfg.SolPlatformFeeMinLamports, enabled)
	minSPLWithdraw := solana.MinSPLWithdrawalUnits(s.cfg.SolSPLPlatformFeeBPS, s.cfg.SolSPLPlatformFeeMinUnits, splEnabled)
	resp := map[string]any{
		"network":                    s.cfg.SolNetwork,
		"blockhash":                  bh.Blockhash,
		"last_valid_block_height":    bh.LastValidBlockHeight,
		"estimated_fee_lamports":     5000,
		"platform_fee_enabled":       enabled,
		"platform_fee_bps":           s.cfg.SolPlatformFeeBPS,
		"platform_fee_min_lamports":  s.cfg.SolPlatformFeeMinLamports,
		"min_withdrawal_lamports":    minWithdraw,
		"spl_platform_fee_enabled":   splEnabled,
		"spl_platform_fee_bps":       s.cfg.SolSPLPlatformFeeBPS,
		"spl_platform_fee_min_units": s.cfg.SolSPLPlatformFeeMinUnits,
		"spl_min_withdrawal_units":   minSPLWithdraw,
	}
	if enabled || splEnabled {
		resp["platform_treasury_address"] = s.cfg.SolPlatformTreasuryAddress
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleSolanaBroadcast(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	if s.solMgr == nil || s.solMgr.Mode() == "disabled" {
		writeError(w, http.StatusServiceUnavailable, "solana_unavailable", "Solana provider is not configured")
		return
	}
	var req struct {
		Asset               string `json:"asset"`
		TxBase64            string `json:"tx_base64"`
		To                  string `json:"to_address"`
		Lamports            int64  `json:"lamports"`
		AmountUnits         int64  `json:"amount_units"`
		PlatformFeeLamports int64  `json:"platform_fee_lamports"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid request body")
		return
	}
	asset := strings.ToUpper(strings.TrimSpace(req.Asset))
	if asset == "" {
		asset = "SOL"
	}
	rawB64 := strings.TrimSpace(req.TxBase64)
	if rawB64 == "" || len(rawB64) > 4096 {
		writeError(w, http.StatusBadRequest, "invalid_tx", "Invalid base64 transaction payload")
		return
	}
	rawBytes, err := base64.StdEncoding.DecodeString(rawB64)
	if err != nil || len(rawBytes) < 100 || len(rawBytes) > 1232 {
		writeError(w, http.StatusBadRequest, "invalid_tx", "Transaction payload failed base64 or size verification")
		return
	}
	dest := strings.TrimSpace(req.To)
	if err := solana.ValidateAddress(dest); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_destination", "Invalid destination Solana address")
		return
	}

	if asset == "USDC" || asset == "USDT" {
		mint, decimals, ok := solana.TrustedSPLMint(s.cfg.SolNetwork, asset)
		if !ok {
			writeError(w, http.StatusBadRequest, "unsupported_asset", asset+" is not configured for this Solana network")
			return
		}
		splFeeEnabled := s.cfg.SolSPLPlatformFeeEnabled() && !strings.EqualFold(dest, s.cfg.SolPlatformTreasuryAddress)
		minSPL := solana.MinSPLWithdrawalUnits(s.cfg.SolSPLPlatformFeeBPS, s.cfg.SolSPLPlatformFeeMinUnits, splFeeEnabled)
		if req.AmountUnits < minSPL {
			writeError(w, http.StatusBadRequest, "min_withdrawal_not_met", fmt.Sprintf("Minimum %s withdrawal is %s %s", asset, solana.FormatBaseUnits(minSPL, decimals), asset))
			return
		}
		expectedSPLFee := solana.ComputeSPLPlatformFeeUnits(req.AmountUnits, s.cfg.SolSPLPlatformFeeBPS, s.cfg.SolSPLPlatformFeeMinUnits, splFeeEnabled)
		if _, vErr := solana.VerifySignedSPLWithdrawalTxWithFee(rawBytes, dest, mint, uint8(decimals), req.AmountUnits, s.cfg.SolPlatformTreasuryAddress, expectedSPLFee); vErr != nil {
			writeError(w, http.StatusBadRequest, "spl_tx_verification_failed", vErr.Error())
			return
		}
		sig, bErr := s.solMgr.SendTransaction(r.Context(), rawB64)
		if bErr != nil {
			writeError(w, http.StatusBadGateway, "broadcast_failed", bErr.Error())
			return
		}
		var pubID string
		if expectedSPLFee > 0 {
			var rnd [10]byte
			_, _ = rand.Read(rnd[:])
			pubID = "swd_" + hex.EncodeToString(rnd[:])
			_ = s.repo.InsertSolanaPlatformFeeRecord(r.Context(), repository.SolanaPlatformFeeInput{
				Network:                  s.cfg.SolNetwork,
				WithdrawalPublicID:       pubID,
				MerchantID:               u.MerchantID,
				Asset:                    asset,
				TokenMint:                mint,
				FeeBPS:                   s.cfg.SolSPLPlatformFeeBPS,
				WithdrawalAmountLamports: req.AmountUnits,
				FeeLamports:              expectedSPLFee,
				TreasuryAddress:          s.cfg.SolPlatformTreasuryAddress,
				TxID:                     sig,
			})
		}
		amtDisplay := solana.FormatBaseUnits(req.AmountUnits, decimals)
		_ = s.repo.InsertAudit(r.Context(), repository.AuditLogInput{
			UserID:       &u.UserID,
			MerchantID:   &u.MerchantID,
			Network:      s.cfg.Network,
			ActorType:    "user",
			ActorID:      u.UserID.String(),
			Action:       "solana_spl_withdrawal.broadcast",
			ResourceType: "solana_tx",
			ResourceID:   sig,
			IPAddress:    s.clientIPString(r),
			UserAgent:    r.UserAgent(),
			Metadata:     map[string]any{"sol_network": s.cfg.SolNetwork, "asset": asset, "token_mint": mint, "amount_units": req.AmountUnits, "platform_fee_units": expectedSPLFee, "to_address": dest},
		})
		if solWallet, wErr := s.repo.GetActiveSolanaWalletForMerchant(r.Context(), u.MerchantID, s.cfg.SolNetwork); wErr == nil {
			_ = s.repo.UpsertSolanaWalletTransaction(r.Context(), repository.SolanaWalletTxInput{
				MerchantID:          u.MerchantID,
				WalletID:            solWallet.ID,
				Network:             s.cfg.SolNetwork,
				TxID:                sig,
				Asset:               asset,
				TokenMint:           mint,
				Decimals:            decimals,
				Direction:           "outgoing",
				AmountUnits:         req.AmountUnits,
				AmountDisplay:       amtDisplay,
				Address:             dest,
				CounterpartyAddress: solWallet.PublicAddress,
				Status:              "broadcast",
				BlockTime:           time.Now().UTC(),
			})
		}
		_ = s.repo.NotifyEvent(r.Context(), map[string]any{
			"event":       "solana.withdrawal.broadcast",
			"chain":       "solana",
			"network":     s.cfg.SolNetwork,
			"merchant_id": u.MerchantID.String(),
			"timestamp":   time.Now().UTC().Format(time.RFC3339),
			"data": map[string]any{
				"signature":          sig,
				"asset":              asset,
				"token_mint":         mint,
				"direction":          "outgoing",
				"amount_units":       req.AmountUnits,
				"platform_fee_units": expectedSPLFee,
				"amount_display":     amtDisplay,
				"to_address":         dest,
			},
		})
		writeJSON(w, http.StatusOK, map[string]any{
			"signature":            sig,
			"network":              s.cfg.SolNetwork,
			"asset":                asset,
			"token_mint":           mint,
			"platform_fee_units":   expectedSPLFee,
			"withdrawal_public_id": pubID,
		})
		return
	}
	if asset != "SOL" {
		writeError(w, http.StatusBadRequest, "unsupported_asset", "Only SOL, USDC, and USDT withdrawals are supported on Solana")
		return
	}
	if req.Lamports <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_amount", "Withdrawal amount must be positive")
		return
	}
	feeEnabled := s.cfg.SolPlatformFeeEnabled() && !strings.EqualFold(dest, s.cfg.SolPlatformTreasuryAddress)
	minWithdraw := solana.MinWithdrawalLamports(s.cfg.SolPlatformFeeBPS, s.cfg.SolPlatformFeeMinLamports, feeEnabled)
	if req.Lamports < minWithdraw {
		writeError(w, http.StatusBadRequest, "min_withdrawal_not_met", fmt.Sprintf("Minimum SOL withdrawal is %s SOL (%d lamports)", solana.FormatBaseUnits(minWithdraw, 9), minWithdraw))
		return
	}
	expectedFee := solana.ComputePlatformFeeLamports(req.Lamports, s.cfg.SolPlatformFeeBPS, s.cfg.SolPlatformFeeMinLamports, feeEnabled)
	if err := solana.VerifySignedSOLWithdrawalTx(rawBytes, dest, req.Lamports, s.cfg.SolPlatformTreasuryAddress, expectedFee); err != nil {
		writeError(w, http.StatusBadRequest, "platform_fee_mismatch", err.Error())
		return
	}

	sig, err := s.solMgr.SendTransaction(r.Context(), rawB64)
	if err != nil {
		writeError(w, http.StatusBadGateway, "broadcast_failed", err.Error())
		return
	}
	var pubID string
	if expectedFee > 0 {
		var rnd [10]byte
		_, _ = rand.Read(rnd[:])
		pubID = "swd_" + hex.EncodeToString(rnd[:])
		_ = s.repo.InsertSolanaPlatformFeeRecord(r.Context(), repository.SolanaPlatformFeeInput{
			Network:                  s.cfg.SolNetwork,
			WithdrawalPublicID:       pubID,
			MerchantID:               u.MerchantID,
			FeeBPS:                   s.cfg.SolPlatformFeeBPS,
			WithdrawalAmountLamports: req.Lamports,
			FeeLamports:              expectedFee,
			TreasuryAddress:          s.cfg.SolPlatformTreasuryAddress,
			TxID:                     sig,
		})
	}
	_ = s.repo.InsertAudit(r.Context(), repository.AuditLogInput{
		UserID:       &u.UserID,
		MerchantID:   &u.MerchantID,
		Network:      s.cfg.Network,
		ActorType:    "user",
		ActorID:      u.UserID.String(),
		Action:       "solana_withdrawal.broadcast",
		ResourceType: "solana_tx",
		ResourceID:   sig,
		IPAddress:    s.clientIPString(r),
		UserAgent:    r.UserAgent(),
		Metadata:     map[string]any{"sol_network": s.cfg.SolNetwork, "lamports": req.Lamports, "platform_fee_lamports": expectedFee, "to_address": dest},
	})
	if solWallet, wErr := s.repo.GetActiveSolanaWalletForMerchant(r.Context(), u.MerchantID, s.cfg.SolNetwork); wErr == nil {
		_ = s.repo.UpsertSolanaWalletTransaction(r.Context(), repository.SolanaWalletTxInput{
			MerchantID:          u.MerchantID,
			WalletID:            solWallet.ID,
			Network:             s.cfg.SolNetwork,
			TxID:                sig,
			Asset:               "SOL",
			Decimals:            9,
			Direction:           "outgoing",
			AmountUnits:         req.Lamports,
			AmountDisplay:       solana.FormatBaseUnits(req.Lamports, 9),
			Address:             dest,
			CounterpartyAddress: solWallet.PublicAddress,
			Status:              "broadcast",
			BlockTime:           time.Now().UTC(),
		})
	}
	_ = s.repo.NotifyEvent(r.Context(), map[string]any{
		"event":       "solana.withdrawal.broadcast",
		"chain":       "solana",
		"network":     s.cfg.SolNetwork,
		"merchant_id": u.MerchantID.String(),
		"timestamp":   time.Now().UTC().Format(time.RFC3339),
		"data": map[string]any{
			"signature":             sig,
			"asset":                 "SOL",
			"direction":             "outgoing",
			"lamports":              req.Lamports,
			"platform_fee_lamports": expectedFee,
			"amount_display":        solana.FormatBaseUnits(req.Lamports, 9),
			"to_address":            dest,
		},
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"signature":             sig,
		"network":               s.cfg.SolNetwork,
		"platform_fee_lamports": expectedFee,
		"withdrawal_public_id":  pubID,
	})
}
