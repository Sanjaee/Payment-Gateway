package main

import (
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"btc-gateway/api/internal/address"
	"btc-gateway/api/internal/auth"
	"btc-gateway/api/internal/rates"
	"btc-gateway/api/internal/repository"
	"btc-gateway/api/internal/security"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

var masterFingerprintRegex = regexp.MustCompile(`^[0-9a-fA-F]{8}$`)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	dbStatus := "up"
	if err := s.repo.Ping(r.Context()); err != nil {
		dbStatus = "down"
	}
	redisStatus := "up"
	if err := s.redis.Ping(r.Context()); err != nil {
		redisStatus = "down"
	}
	rpcStatus := "up"
	info, err := s.rpc.GetBlockchainInfo(r.Context())
	if err != nil {
		rpcStatus = "down"
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":      "ok",
		"network":     s.cfg.Network,
		"db":          dbStatus,
		"redis":       redisStatus,
		"bitcoin_rpc": rpcStatus,
		"blocks":      info.Blocks,
		"timestamp":   time.Now().UTC().Format(time.RFC3339),
	})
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

	info, rpcErr := s.rpc.GetBlockchainInfo(r.Context())
	rpcConnected := rpcErr == nil
	netInfo, _ := s.rpc.GetNetworkInfo(r.Context())
	mempoolInfo, _ := s.rpc.GetMempoolInfo(r.Context())
	cp, cpErr := s.repo.GetCheckpoint(r.Context(), s.cfg.Network)
	indexedHeight := -1
	if cpErr == nil {
		indexedHeight = cp.LastHeight
	}
	payload := map[string]any{
		"network":                s.cfg.Network,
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
		"peers_total":            netInfo.Connections,
		"peers_in":               netInfo.ConnectionsIn,
		"peers_out":              netInfo.ConnectionsOut,
		"subversion":             netInfo.Subversion,
		"mempool_txs":            mempoolInfo.Size,
		"mempool_bytes":          mempoolInfo.Bytes,
		"mempool_usage_bytes":    mempoolInfo.Usage,
		"mempool_max_bytes":      mempoolInfo.MaxMempool,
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

func (s *Server) handleGetRates(w http.ResponseWriter, r *http.Request) {
	q, err := s.ratesSvc.GetQuote(r.Context(), "BTC", 15)
	result := make(map[string]any, 1)
	if err == nil {
		result["BTC"] = q
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"base":  "BTC",
		"rates": result,
	})
}

func (s *Server) handleAuthConfig(w http.ResponseWriter, r *http.Request) {
	googleConfigured := s.cfg.GoogleClientID != "" && s.cfg.GoogleClientSecret != ""
	writeJSON(w, http.StatusOK, map[string]any{
		"network":            s.cfg.Network,
		"google_oauth_ready": googleConfigured,
		"regtest_oauth_stub": s.cfg.Network == "regtest" && s.cfg.OAuthRegtestStub,
	})
}

func sanitizeLoginHint(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 254 || strings.ContainsAny(trimmed, "\r\n") {
		return ""
	}
	addr, err := mail.ParseAddress(trimmed)
	if err != nil || addr.Address != trimmed || !strings.Contains(addr.Address, "@") {
		return ""
	}
	return strings.ToLower(addr.Address)
}

func (s *Server) handleGoogleStart(w http.ResponseWriter, r *http.Request) {
	if s.cfg.GoogleClientID == "" || s.cfg.GoogleClientSecret == "" {
		writeError(w, http.StatusServiceUnavailable, "google_oauth_unconfigured", "Google OAuth credentials are not configured; use Regtest Google OAuth Simulator in Regtest mode")
		return
	}
	st, challenge, err := auth.GeneratePKCEState()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "oauth_state_error", "Failed to generate OAuth state")
		return
	}
	rawState, _ := json.Marshal(st)
	encodedPayload := base64.RawURLEncoding.EncodeToString(rawState)
	sig := security.SignHMACSHA256(s.cfg.SessionSecret, encodedPayload)
	auth.SetCookieWithTransportSecurity(w, auth.OAuthStateCookieName, encodedPayload+"."+sig, "/", time.Time{}, 300, s.isHTTPS(r))
	opts := auth.GoogleAuthOptions{
		LoginHint:     sanitizeLoginHint(r.URL.Query().Get("login_hint")),
		SelectAccount: strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("prompt")), "select_account"),
	}
	authURL := auth.BuildGoogleAuthURLWithOptions(s.cfg.GoogleClientID, s.cfg.GoogleRedirectURL, st.State, challenge, opts)
	http.Redirect(w, r, authURL, http.StatusFound)
}

func (s *Server) handleGoogleCallback(w http.ResponseWriter, r *http.Request) {
	auth.SetCookieWithTransportSecurity(w, auth.OAuthStateCookieName, "", "/", time.Time{}, -1, s.isHTTPS(r))

	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	if code == "" || state == "" {
		http.Redirect(w, r, "/login?error=missing_oauth_params", http.StatusFound)
		return
	}

	cookie, err := r.Cookie(auth.OAuthStateCookieName)
	if err != nil {
		http.Redirect(w, r, "/login?error=oauth_state_expired", http.StatusFound)
		return
	}
	parts := strings.SplitN(cookie.Value, ".", 2)
	if len(parts) != 2 {
		http.Redirect(w, r, "/login?error=oauth_state_invalid", http.StatusFound)
		return
	}
	expectedSig := security.SignHMACSHA256(s.cfg.SessionSecret, parts[0])
	if !hmac.Equal([]byte(parts[1]), []byte(expectedSig)) {
		http.Redirect(w, r, "/login?error=oauth_state_invalid", http.StatusFound)
		return
	}
	rawStateBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		http.Redirect(w, r, "/login?error=oauth_state_invalid", http.StatusFound)
		return
	}
	var st auth.OAuthState
	if err := json.Unmarshal(rawStateBytes, &st); err != nil || st.State != state {
		http.Redirect(w, r, "/login?error=oauth_state_mismatch", http.StatusFound)
		return
	}

	ident, err := auth.ExchangeGoogleCode(r.Context(), s.cfg.GoogleClientID, s.cfg.GoogleClientSecret, s.cfg.GoogleRedirectURL, code, st.CodeVerifier)
	if err != nil {
		if s.logger != nil {
			s.logger.Error("google_oauth_exchange_failed", slog.String("error", err.Error()))
		}
		http.Redirect(w, r, "/login?error=google_exchange_failed", http.StatusFound)
		return
	}

	sessUser, rawToken, expiresAt, err := s.repo.UpsertGoogleUserAndSession(r.Context(), s.cfg.Network, ident, s.clientIPString(r), r.UserAgent())
	if err != nil {
		if errors.Is(err, repository.ErrUserSuspended) {
			http.Redirect(w, r, "/login?error=account_suspended", http.StatusFound)
			return
		}
		if s.logger != nil {
			s.logger.Error("google_oauth_session_create_failed", slog.String("error", err.Error()))
		}
		http.Redirect(w, r, "/login?error=session_create_failed", http.StatusFound)
		return
	}
	auth.SetSessionCookie(w, rawToken, s.isHTTPS(r), expiresAt)

	_, walletErr := s.repo.GetWalletByUserAndNetwork(r.Context(), sessUser.UserID, s.cfg.Network)
	if walletErr != nil {
		http.Redirect(w, r, "/onboarding", http.StatusFound)
		return
	}
	http.Redirect(w, r, "/dashboard", http.StatusFound)
}

func (s *Server) handleGoogleRegtestLogin(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Network != "regtest" || !s.cfg.OAuthRegtestStub {
		writeError(w, http.StatusForbidden, "forbidden", "Regtest OAuth simulator is disabled")
		return
	}
	var req struct {
		Email    string `json:"email"`
		FullName string `json:"full_name"`
	}
	_ = decodeJSON(r, &req)
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" {
		email = "merchant@regtest.local"
	}
	fullName := strings.TrimSpace(req.FullName)
	if fullName == "" {
		fullName = "Regtest Merchant"
	}

	ident := auth.GoogleIdentity{
		Subject:       "google-regtest-" + email,
		Email:         email,
		EmailVerified: true,
		Name:          fullName,
		Picture:       "",
	}
	sessUser, rawToken, expiresAt, err := s.repo.UpsertGoogleUserAndSession(r.Context(), s.cfg.Network, ident, s.clientIPString(r), r.UserAgent())
	if err != nil {
		if errors.Is(err, repository.ErrUserSuspended) {
			writeError(w, http.StatusForbidden, "account_suspended", "This account has been suspended by an administrator")
			return
		}
		s.writeInternalError(w, r, "login_failed", err)
		return
	}
	auth.SetSessionCookie(w, rawToken, s.isHTTPS(r), expiresAt)

	_, walletErr := s.repo.GetWalletByUserAndNetwork(r.Context(), sessUser.UserID, s.cfg.Network)
	writeJSON(w, http.StatusOK, map[string]any{
		"user": map[string]any{
			"id":         sessUser.UserID,
			"email":      sessUser.Email,
			"full_name":  sessUser.FullName,
			"avatar_url": sessUser.AvatarURL,
		},
		"csrf_token": sessUser.CSRFToken,
		"has_wallet": walletErr == nil,
		"network":    s.cfg.Network,
	})
}

func (s *Server) handleWalletAuthChallenge(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store, private")
	w.Header().Set("Pragma", "no-cache")

	token, message, expiresAt, err := auth.GenerateWalletChallenge(s.cfg.SessionSecret, s.cfg.Network)
	if err != nil {
		s.writeInternalError(w, r, "wallet_challenge_error", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"challenge_token": token,
		"message":         message,
		"expires_at":      expiresAt.Format(time.RFC3339),
		"network":         s.cfg.Network,
	})
}

func (s *Server) handleWalletAuthLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store, private")
	w.Header().Set("Pragma", "no-cache")

	var req struct {
		ChallengeToken     string                          `json:"challenge_token"`
		SignatureHex       string                          `json:"signature_hex"`
		Label              string                          `json:"label"`
		MasterFingerprint  string                          `json:"master_fingerprint"`
		MnemonicWordCount  int                             `json:"mnemonic_word_count"`
		HasBip39Passphrase bool                            `json:"has_bip39_passphrase"`
		Accounts           []repository.WalletAccountInput `json:"accounts"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid request body")
		return
	}

	nonce, message, err := auth.VerifyWalletChallengeToken(s.cfg.SessionSecret, s.cfg.Network, req.ChallengeToken)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid_challenge", err.Error())
		return
	}

	fp := strings.ToLower(strings.TrimSpace(req.MasterFingerprint))
	if !masterFingerprintRegex.MatchString(fp) {
		writeError(w, http.StatusBadRequest, "invalid_fingerprint", "Master fingerprint must be 8 hexadecimal characters")
		return
	}
	if len(req.Accounts) == 0 {
		writeError(w, http.StatusBadRequest, "missing_accounts", "At least one watch-only BIP84 account is required")
		return
	}

	seenPurpose := make(map[string]bool)
	var bip84Acct *repository.WalletAccountInput
	for i := range req.Accounts {
		acct := &req.Accounts[i]
		acct.Purpose = strings.ToLower(strings.TrimSpace(acct.Purpose))
		acct.AccountXpub = strings.TrimSpace(acct.AccountXpub)
		acct.ExternalDescriptor = strings.TrimSpace(acct.ExternalDescriptor)
		acct.InternalDescriptor = strings.TrimSpace(acct.InternalDescriptor)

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
		fpPrefix := "[" + fp + "/"
		if !strings.Contains(strings.ToLower(acct.ExternalDescriptor), fpPrefix) || !strings.Contains(strings.ToLower(acct.InternalDescriptor), fpPrefix) {
			writeError(w, http.StatusBadRequest, "fingerprint_mismatch", "Descriptor fingerprint does not match master_fingerprint")
			return
		}
		if acct.Purpose == "bip84" {
			bip84Acct = acct
		}
	}

	if bip84Acct == nil {
		writeError(w, http.StatusBadRequest, "missing_bip84_account", "A watch-only BIP84 account is required to verify wallet ownership")
		return
	}

	derived, err := address.DeriveBIP84Address(bip84Acct.AccountXpub, s.cfg.Network, "external", 0)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_bip84_xpub", err.Error())
		return
	}
	if err := auth.VerifyCompactECDSASignature(derived.CompressedPubKey, message, req.SignatureHex); err != nil {
		writeError(w, http.StatusUnauthorized, "invalid_signature", "Wallet challenge signature verification failed")
		return
	}

	// Consume single-use challenge nonce only after cryptographic signature validation succeeds
	// so unauthenticated callers cannot invalidate an in-flight challenge without possessing the key.
	consumed, _ := s.redis.ConsumeOnce(r.Context(), "wallet_auth_nonce:"+nonce, auth.WalletChallengeTTL)
	if !consumed {
		writeError(w, http.StatusUnauthorized, "challenge_reused", "Wallet authentication challenge has already been used")
		return
	}

	sessUser, rawToken, expiresAt, err := s.repo.UpsertWalletUserAndSession(r.Context(), repository.WalletAuthInput{
		Network:            s.cfg.Network,
		Label:              req.Label,
		MasterFingerprint:  fp,
		MnemonicWordCount:  req.MnemonicWordCount,
		HasBip39Passphrase: req.HasBip39Passphrase,
		Accounts:           req.Accounts,
		BIP84AccountXpub:   bip84Acct.AccountXpub,
		IPAddress:          s.clientIPString(r),
		UserAgent:          r.UserAgent(),
	})
	if err != nil {
		if errors.Is(err, repository.ErrUserSuspended) {
			writeError(w, http.StatusForbidden, "account_suspended", "This account has been suspended by an administrator")
			return
		}
		if errors.Is(err, repository.ErrWalletArchived) {
			writeError(w, http.StatusForbidden, "wallet_archived", err.Error())
			return
		}
		if errors.Is(err, repository.ErrWalletOwnershipConflict) {
			writeError(w, http.StatusConflict, "wallet_conflict", err.Error())
			return
		}
		s.writeInternalError(w, r, "wallet_login_failed", err)
		return
	}

	auth.SetSessionCookie(w, rawToken, s.isHTTPS(r), expiresAt)
	writeJSON(w, http.StatusOK, map[string]any{
		"user": map[string]any{
			"id":          sessUser.UserID,
			"merchant_id": sessUser.MerchantID,
			"email":       sessUser.Email,
			"full_name":   sessUser.FullName,
			"avatar_url":  sessUser.AvatarURL,
		},
		"csrf_token": sessUser.CSRFToken,
		"has_wallet": true,
		"network":    s.cfg.Network,
	})
}

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	wallet, walletErr := s.repo.GetWalletByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network)
	var walletPtr *repository.WalletSummary
	if walletErr == nil {
		walletPtr = &wallet
	}

	wallets := make([]repository.WalletSummary, 0)
	if u.CanManageMultiWallet() {
		if list, err := s.repo.ListWalletsByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network); err == nil && len(list) > 0 {
			wallets = list
		}
	} else if walletPtr != nil {
		wallets = []repository.WalletSummary{*walletPtr}
	}

	authMethod := u.AuthMethod
	if authMethod == "" {
		authMethod = "google"
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"user": map[string]any{
			"id":          u.UserID,
			"merchant_id": u.MerchantID,
			"email":       u.Email,
			"full_name":   u.FullName,
			"avatar_url":  u.AvatarURL,
		},
		"csrf_token":              u.CSRFToken,
		"has_wallet":              walletErr == nil,
		"wallet":                  walletPtr,
		"wallets":                 wallets,
		"auth_method":             authMethod,
		"can_manage_multi_wallet": u.CanManageMultiWallet(),
		"network":                 s.cfg.Network,
		"is_admin":                s.cfg.IsAdminEmail(u.Email),
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	_ = s.repo.RevokeSession(r.Context(), u.UserID, u.SessionID)
	auth.ClearSessionCookie(w, s.isHTTPS(r))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	sessions, err := s.repo.ListUserSessions(r.Context(), u.UserID, u.SessionID)
	if err != nil {
		s.writeInternalError(w, r, "sessions_error", err)
		return
	}
	if sessions == nil {
		sessions = []repository.SessionRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func (s *Server) handleRevokeSession(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	sid, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid session ID")
		return
	}
	if err := s.repo.RevokeSession(r.Context(), u.UserID, sid); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Session not found")
		return
	}
	if sid == u.SessionID {
		auth.ClearSessionCookie(w, s.isHTTPS(r))
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true})
}

func (s *Server) handleMerchantWS(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	walletID := ""
	if wSummary, err := s.repo.GetWalletByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network); err == nil {
		walletID = wSummary.ID.String()
	}
	s.hub.ServeMerchantWS(w, r, u.MerchantID.String(), walletID, s.cfg.Network)
}

var _ = rates.SatsPerBTC
