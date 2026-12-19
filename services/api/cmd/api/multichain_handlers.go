package main

import (
	"crypto/hmac"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"btc-gateway/api/internal/auth"
	"btc-gateway/api/internal/repository"
	"btc-gateway/api/internal/security"
	"btc-gateway/api/internal/solana"
)

func (s *Server) handleRegisterSolanaWallet(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	var req struct {
		Label          string `json:"label"`
		PublicAddress  string `json:"public_address"`
		DerivationPath string `json:"derivation_path"`
		Network        string `json:"network"`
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
	deriv := strings.TrimSpace(req.DerivationPath)
	if deriv == "" {
		deriv = "m/44'/501'/0'/0'"
	}
	rec, err := s.repo.RegisterSolanaWallet(r.Context(), u.UserID, u.MerchantID, netCode, strings.TrimSpace(req.Label), addr, deriv)
	if err != nil {
		writeError(w, http.StatusConflict, "solana_wallet_register_failed", err.Error())
		return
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
		Metadata:     map[string]any{"sol_network": netCode, "derivation_path": deriv},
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
	// Enrich with cached/live SOL & USDC balances when SolanaManager has healthy providers.
	type enrichedWallet struct {
		repository.SolanaWalletRecord
		SOLBalanceUnits  int64  `json:"sol_balance_lamports"`
		SOLBalance       string `json:"sol_balance"`
		USDCBalanceUnits int64  `json:"usdc_balance_units"`
		USDCBalance      string `json:"usdc_balance"`
	}
	out := make([]enrichedWallet, 0, len(wallets))
	usdcMint, usdcDec, hasUSDC := solana.TrustedUSDCMint(s.cfg.SolNetwork)
	for _, wRec := range wallets {
		ew := enrichedWallet{SolanaWalletRecord: wRec, SOLBalance: "0.000000000", USDCBalance: "0.000000"}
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
		}
		out = append(out, ew)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"network": s.cfg.SolNetwork,
		"wallets": out,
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
	if chain != "" && chain != "bitcoin" && chain != "solana" {
		writeError(w, http.StatusBadRequest, "invalid_chain", "chain must be bitcoin or solana")
		return
	}
	list, err := s.repo.ListMerchantMultiChainInvoices(r.Context(), u.MerchantID, chain, 100)
	if err != nil {
		s.writeInternalError(w, r, "multichain_invoices_error", err)
		return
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
	case "USDC":
		var ok bool
		mint, decimals, ok = solana.TrustedUSDCMint(normNet)
		if !ok {
			return repository.PaymentInvoiceRecord{}, http.StatusBadRequest, "unsupported_asset", "USDC is not configured for this Solana network"
		}
	default:
		return repository.PaymentInvoiceRecord{}, http.StatusBadRequest, "unsupported_asset", "Only SOL and USDC assets are supported on Solana"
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
		return repository.PaymentInvoiceRecord{}, http.StatusBadRequest, "missing_solana_wallet", "Register a non-custodial Solana wallet before creating SOL/USDC invoices"
	}

	mRec.Chain = "solana"
	mRec.Network = normNet
	mRec.Asset = asset
	mRec.TokenMint = mint
	mRec.Decimals = decimals
	mRec.ExpectedUnits = units
	mRec.ExpectedDisplay = solana.FormatBaseUnits(units, decimals)
	mRec.ReceivingAddress = solWallet.PublicAddress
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
