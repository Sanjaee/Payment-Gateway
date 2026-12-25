package main

import (
	"errors"
	"net/http"
	"strings"

	"btc-gateway/api/internal/address"
	"btc-gateway/api/internal/auth"
	"btc-gateway/api/internal/repository"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func validateWalletAccountsInput(accounts []repository.WalletAccountInput, masterFingerprint, network string) (string, string, error) {
	fp := strings.ToLower(strings.TrimSpace(masterFingerprint))
	if !masterFingerprintRegex.MatchString(fp) {
		return "", "invalid_fingerprint", errors.New("Master fingerprint must be 8 hexadecimal characters")
	}
	if len(accounts) == 0 {
		return "", "missing_accounts", errors.New("At least one BIP84 or BIP86 public account is required")
	}

	seenPurpose := make(map[string]bool)
	for i := range accounts {
		acct := &accounts[i]
		acct.Purpose = strings.ToLower(strings.TrimSpace(acct.Purpose))
		acct.AccountXpub = strings.TrimSpace(acct.AccountXpub)
		acct.ExternalDescriptor = strings.TrimSpace(acct.ExternalDescriptor)
		acct.InternalDescriptor = strings.TrimSpace(acct.InternalDescriptor)

		if acct.Purpose != "bip84" && acct.Purpose != "bip86" {
			return "", "invalid_purpose", errors.New("Account purpose must be bip84 or bip86")
		}
		if seenPurpose[acct.Purpose] {
			return "", "duplicate_purpose", errors.New("Duplicate account purpose: " + acct.Purpose)
		}
		seenPurpose[acct.Purpose] = true

		if err := address.ValidateAccountDescriptor(acct.Purpose, acct.ExternalDescriptor, acct.AccountXpub, network, "external"); err != nil {
			return "", "custody_or_descriptor_error", err
		}
		if err := address.ValidateAccountDescriptor(acct.Purpose, acct.InternalDescriptor, acct.AccountXpub, network, "internal"); err != nil {
			return "", "custody_or_descriptor_error", err
		}
		fpPrefix := "[" + fp + "/"
		if !strings.Contains(strings.ToLower(acct.ExternalDescriptor), fpPrefix) || !strings.Contains(strings.ToLower(acct.InternalDescriptor), fpPrefix) {
			return "", "fingerprint_mismatch", errors.New("Descriptor fingerprint does not match master_fingerprint")
		}
	}
	if !seenPurpose["bip84"] {
		return "", "missing_bip84_account", errors.New("A watch-only BIP84 account is required")
	}
	return fp, "", nil
}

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
	fp, code, vErr := validateWalletAccountsInput(req.Accounts, req.MasterFingerprint, s.cfg.Network)
	if vErr != nil {
		writeError(w, http.StatusBadRequest, code, vErr.Error())
		return
	}

	summary, err := s.repo.RegisterWallet(r.Context(), repository.RegisterWalletInput{
		UserID:             u.UserID,
		MerchantID:         u.MerchantID,
		Network:            s.cfg.Network,
		Label:              req.Label,
		MasterFingerprint:  fp,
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

func (s *Server) handleListWallets(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())

	var wallets []repository.WalletSummary
	if u.CanManageMultiWallet() {
		list, err := s.repo.ListWalletsByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network)
		if err != nil {
			s.writeInternalError(w, r, "list_wallets_error", err)
			return
		}
		wallets = list
	} else if active, err := s.repo.GetWalletByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network); err == nil {
		wallets = []repository.WalletSummary{active}
	}
	if wallets == nil {
		wallets = []repository.WalletSummary{}
	}

	var activeWalletID any = nil
	for _, wItem := range wallets {
		if wItem.IsActive {
			activeWalletID = wItem.ID
			break
		}
	}
	authMethod := u.AuthMethod
	if authMethod == "" {
		authMethod = "google"
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"wallets":                 wallets,
		"active_wallet_id":        activeWalletID,
		"auth_method":             authMethod,
		"can_manage_multi_wallet": u.CanManageMultiWallet(),
	})
}

func (s *Server) handleAddWallet(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	if !u.CanManageMultiWallet() {
		writeError(w, http.StatusForbidden, "google_auth_required", "Multi-wallet management requires signing in with Google.")
		return
	}

	var req struct {
		Label              string                          `json:"label"`
		MasterFingerprint  string                          `json:"master_fingerprint"`
		MnemonicWordCount  int                             `json:"mnemonic_word_count"`
		HasBip39Passphrase bool                            `json:"has_bip39_passphrase"`
		Activate           bool                            `json:"activate"`
		Accounts           []repository.WalletAccountInput `json:"accounts"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	fp, code, vErr := validateWalletAccountsInput(req.Accounts, req.MasterFingerprint, s.cfg.Network)
	if vErr != nil {
		writeError(w, http.StatusBadRequest, code, vErr.Error())
		return
	}

	added, err := s.repo.AddWalletForUser(r.Context(), repository.RegisterWalletInput{
		UserID:             u.UserID,
		MerchantID:         u.MerchantID,
		Network:            s.cfg.Network,
		Label:              req.Label,
		MasterFingerprint:  fp,
		MnemonicWordCount:  req.MnemonicWordCount,
		HasBip39Passphrase: req.HasBip39Passphrase,
		Activate:           req.Activate,
		Accounts:           req.Accounts,
		IPAddress:          s.clientIPString(r),
		UserAgent:          r.UserAgent(),
	})
	if err != nil {
		switch {
		case errors.Is(err, repository.ErrWalletAlreadyExists):
			writeError(w, http.StatusConflict, "wallet_already_exists", err.Error())
		case errors.Is(err, repository.ErrWalletOwnershipConflict):
			writeError(w, http.StatusConflict, "wallet_conflict", err.Error())
		case errors.Is(err, repository.ErrMaxWalletsReached):
			writeError(w, http.StatusBadRequest, "max_wallets_reached", err.Error())
		default:
			writeError(w, http.StatusBadRequest, "wallet_add_failed", err.Error())
		}
		return
	}

	wallets, _ := s.repo.ListWalletsByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network)
	if wallets == nil {
		wallets = []repository.WalletSummary{added}
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"wallet":  added,
		"wallets": wallets,
	})
}

func (s *Server) handleActivateWallet(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	if !u.CanManageMultiWallet() {
		writeError(w, http.StatusForbidden, "google_auth_required", "Multi-wallet switching requires signing in with Google.")
		return
	}

	walletID, err := uuid.Parse(strings.TrimSpace(chi.URLParam(r, "id")))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_wallet_id", "Invalid wallet ID")
		return
	}

	active, err := s.repo.ActivateWalletForUser(r.Context(), u.UserID, u.MerchantID, walletID, s.cfg.Network, s.clientIPString(r), r.UserAgent())
	if err != nil {
		if errors.Is(err, repository.ErrWalletNotFound) {
			writeError(w, http.StatusNotFound, "wallet_not_found", "Wallet not found")
			return
		}
		s.writeInternalError(w, r, "wallet_activate_failed", err)
		return
	}

	_ = s.repo.SyncActiveSolanaWalletForMaster(r.Context(), u.UserID, active.ID, active.MasterFingerprint)
	_ = s.repo.SyncActiveEVMWalletForMaster(r.Context(), u.UserID, active.ID, active.MasterFingerprint)

	wallets, _ := s.repo.ListWalletsByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network)
	if wallets == nil {
		wallets = []repository.WalletSummary{active}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"wallet":  active,
		"wallets": wallets,
	})
}

func (s *Server) handleDeleteWallet(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	if !u.CanManageMultiWallet() {
		writeError(w, http.StatusForbidden, "google_auth_required", "Multi-wallet deletion requires signing in with Google.")
		return
	}

	walletID, err := uuid.Parse(strings.TrimSpace(chi.URLParam(r, "id")))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_wallet_id", "Invalid wallet ID")
		return
	}

	active, err := s.repo.DeleteWalletForUser(r.Context(), u.UserID, u.MerchantID, walletID, s.cfg.Network, s.clientIPString(r), r.UserAgent())
	if err != nil {
		switch {
		case errors.Is(err, repository.ErrWalletNotFound):
			writeError(w, http.StatusNotFound, "wallet_not_found", "Wallet not found")
		case errors.Is(err, repository.ErrCannotDeleteLastWallet):
			writeError(w, http.StatusConflict, "cannot_delete_last_wallet", "Cannot delete the last remaining wallet in your account.")
		default:
			s.writeInternalError(w, r, "wallet_delete_failed", err)
		}
		return
	}

	_ = s.repo.SyncActiveSolanaWalletForMaster(r.Context(), u.UserID, active.ID, active.MasterFingerprint)
	_ = s.repo.SyncActiveEVMWalletForMaster(r.Context(), u.UserID, active.ID, active.MasterFingerprint)

	wallets, _ := s.repo.ListWalletsByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network)
	if wallets == nil {
		wallets = []repository.WalletSummary{active}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"active_wallet": active,
		"wallets":       wallets,
	})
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
