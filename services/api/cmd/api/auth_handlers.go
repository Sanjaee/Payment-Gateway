package main

import (
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"btc-gateway/api/internal/auth"
	"btc-gateway/api/internal/rates"
	"btc-gateway/api/internal/repository"
	"btc-gateway/api/internal/security"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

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
	info, rpcErr := s.rpc.GetBlockchainInfo(r.Context())
	cp, cpErr := s.repo.GetCheckpoint(r.Context(), s.cfg.Network)
	rpcConnected := rpcErr == nil
	indexedHeight := -1
	if cpErr == nil {
		indexedHeight = cp.LastHeight
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"network":               s.cfg.Network,
		"bitcoin_rpc_connected": rpcConnected,
		"node_chain":            info.Chain,
		"node_blocks":           info.Blocks,
		"node_headers":          info.Headers,
		"initial_block_download": info.InitialBlockDownload,
		"indexed_height":        indexedHeight,
		"is_mainnet_enabled":    s.cfg.MainnetEnabled,
	})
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
	authURL := auth.BuildGoogleAuthURL(s.cfg.GoogleClientID, s.cfg.GoogleRedirectURL, st.State, challenge)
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
		http.Redirect(w, r, "/login?error=google_exchange_failed", http.StatusFound)
		return
	}

	sessUser, rawToken, expiresAt, err := s.repo.UpsertGoogleUserAndSession(r.Context(), s.cfg.Network, ident, s.clientIPString(r), r.UserAgent())
	if err != nil {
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

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	wallet, walletErr := s.repo.GetWalletByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network)
	var walletPtr *repository.WalletSummary
	if walletErr == nil {
		walletPtr = &wallet
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user": map[string]any{
			"id":          u.UserID,
			"merchant_id": u.MerchantID,
			"email":       u.Email,
			"full_name":   u.FullName,
			"avatar_url":  u.AvatarURL,
		},
		"csrf_token": u.CSRFToken,
		"has_wallet": walletErr == nil,
		"wallet":     walletPtr,
		"network":    s.cfg.Network,
		"is_admin":   s.cfg.IsAdminEmail(u.Email),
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
