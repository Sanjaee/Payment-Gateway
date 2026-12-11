package main

import (
	"errors"
	"net/http"
	"strings"

	"btc-gateway/api/internal/address"
	"btc-gateway/api/internal/auth"
	"btc-gateway/api/internal/repository"
)

func (s *Server) handleRegisterWallet(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())

	var req struct {
		Label              string                          `json:"label"`
		MasterFingerprint  string                          `json:"master_fingerprint"`
		MnemonicWordCount  int                             `json:"mnemonic_word_count"`
		HasBip39Passphrase bool                            `json:"has_bip39_passphrase"`
		Accounts           []repository.WalletAccountInput `json:"accounts"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if len(req.Accounts) == 0 {
		writeError(w, http.StatusBadRequest, "missing_accounts", "At least one BIP84 or BIP86 public account is required")
		return
	}

	seenPurpose := make(map[string]bool)
	for _, acct := range req.Accounts {
		if acct.Purpose != "bip84" && acct.Purpose != "bip86" {
			writeError(w, http.StatusBadRequest, "invalid_purpose", "Account purpose must be bip84 or bip86")
			return
		}
		if seenPurpose[acct.Purpose] {
			writeError(w, http.StatusBadRequest, "duplicate_purpose", "Duplicate account purpose: "+acct.Purpose)
			return
		}
		seenPurpose[acct.Purpose] = true

		if err := address.ValidateAccountDescriptor(acct.Purpose, acct.ExternalDescriptor, acct.AccountXpub, s.cfg.Network, "external"); err != nil {
			writeError(w, http.StatusBadRequest, "custody_or_descriptor_error", err.Error())
			return
		}
		if err := address.ValidateAccountDescriptor(acct.Purpose, acct.InternalDescriptor, acct.AccountXpub, s.cfg.Network, "internal"); err != nil {
			writeError(w, http.StatusBadRequest, "custody_or_descriptor_error", err.Error())
			return
		}
	}

	summary, err := s.repo.RegisterWallet(r.Context(), repository.RegisterWalletInput{
		UserID:             u.UserID,
		MerchantID:         u.MerchantID,
		Network:            s.cfg.Network,
		Label:              req.Label,
		MasterFingerprint:  req.MasterFingerprint,
		MnemonicWordCount:  req.MnemonicWordCount,
		HasBip39Passphrase: req.HasBip39Passphrase,
		Accounts:           req.Accounts,
		IPAddress:          s.clientIPString(r),
		UserAgent:          r.UserAgent(),
	})
	if err != nil {
		if errors.Is(err, repository.ErrWalletImmutable) {
			writeError(w, http.StatusConflict, "wallet_immutable", err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, "wallet_register_failed", err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{"wallet": summary})
}

func (s *Server) handleGetMyWallet(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	wallet, err := s.repo.GetWalletByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network)
	if err != nil {
		writeError(w, http.StatusNotFound, "wallet_not_found", "No wallet configured on "+s.cfg.Network)
		return
	}
	balances, err := s.repo.GetWalletBalances(r.Context(), wallet.ID, s.cfg.Network)
	if err != nil {
		s.writeInternalError(w, r, "balance_error", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"wallet":   wallet,
		"balances": balances,
	})
}

func (s *Server) handleNextReceiveAddress(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	var req struct {
		Purpose string `json:"purpose"`
	}
	_ = decodeJSON(r, &req)
	purpose := strings.ToLower(strings.TrimSpace(req.Purpose))
	if purpose == "" {
		purpose = "bip84"
	}
	if purpose != "bip84" && purpose != "bip86" {
		writeError(w, http.StatusBadRequest, "invalid_purpose", "purpose must be bip84 or bip86")
		return
	}
	rec, err := s.repo.DeriveNextReceiveAddress(r.Context(), u.UserID, s.cfg.Network, purpose)
	if err != nil {
		writeError(w, http.StatusBadRequest, "derive_address_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"address": rec})
}

func (s *Server) handleListWalletAddresses(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	wallet, err := s.repo.GetWalletByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network)
	if err != nil {
		writeError(w, http.StatusNotFound, "wallet_not_found", "Wallet not found")
		return
	}
	addrs, err := s.repo.ListWalletAddresses(r.Context(), wallet.ID, s.cfg.Network, 100)
	if err != nil {
		s.writeInternalError(w, r, "addresses_error", err)
		return
	}
	if addrs == nil {
		addrs = []repository.WalletAddressRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"addresses": addrs})
}

func (s *Server) handleListUTXOs(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	wallet, err := s.repo.GetWalletByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network)
	if err != nil {
		writeError(w, http.StatusNotFound, "wallet_not_found", "Wallet not found")
		return
	}
	utxos, err := s.repo.ListUTXOs(r.Context(), wallet.ID, s.cfg.Network)
	if err != nil {
		s.writeInternalError(w, r, "utxo_error", err)
		return
	}
	if utxos == nil {
		utxos = []repository.UTXORecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"utxos": utxos})
}
