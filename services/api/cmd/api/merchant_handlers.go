package main

import (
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

var validPermissions = map[string]bool{
	"invoices:create":     true,
	"invoices:read":       true,
	"transactions:read":   true,
	"balance:read":        true,
	"webhooks:manage":     true,
	"withdrawals:request": true,
}

func (s *Server) handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	keys, err := s.repo.ListAPIKeys(r.Context(), u.MerchantID)
	if err != nil {
		s.writeInternalError(w, r, "api_keys_error", err)
		return
	}
	if keys == nil {
		keys = []repository.APIKeyRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"api_keys": keys})
}

func (s *Server) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	var req struct {
		Name          string   `json:"name"`
		Environment   string   `json:"environment"`
		Permissions   []string `json:"permissions"`
		ExpiresInDays int      `json:"expires_in_days"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "missing_name", "API key name is required")
		return
	}
	if req.Environment != "test" && req.Environment != "live" {
		writeError(w, http.StatusBadRequest, "invalid_environment", "environment must be test or live")
		return
	}
	if len(req.Permissions) == 0 {
		writeError(w, http.StatusBadRequest, "missing_permissions", "At least one permission is required")
		return
	}
	for _, p := range req.Permissions {
		if !validPermissions[p] {
			writeError(w, http.StatusBadRequest, "invalid_permission", "Unsupported permission: "+p)
			return
		}
	}

	var expPtr *time.Time
	if req.ExpiresInDays > 0 {
		exp := time.Now().UTC().AddDate(0, 0, req.ExpiresInDays)
		expPtr = &exp
	}

	rec, secret, err := s.repo.CreateAPIKey(r.Context(), u.UserID, u.MerchantID, s.cfg.Network, req.Name, req.Environment, req.Permissions, expPtr, s.clientIPString(r), r.UserAgent())
	if err != nil {
		writeError(w, http.StatusBadRequest, "create_api_key_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"api_key":    rec,
		"secret_key": secret,
	})
}

func (s *Server) handleRotateAPIKey(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid API key ID")
		return
	}
	rec, secret, err := s.repo.RotateAPIKey(r.Context(), u.UserID, u.MerchantID, id, s.cfg.Network, s.clientIPString(r), r.UserAgent())
	if err != nil {
		writeError(w, http.StatusNotFound, "rotate_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"api_key":    rec,
		"secret_key": secret,
	})
}

func (s *Server) handleRevokeAPIKey(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid API key ID")
		return
	}
	if err := s.repo.RevokeAPIKey(r.Context(), u.UserID, u.MerchantID, id, s.cfg.Network, s.clientIPString(r), r.UserAgent()); err != nil {
		writeError(w, http.StatusNotFound, "revoke_failed", "Active API key not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true})
}

func (s *Server) handleListIPAllowlists(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	entries, err := s.repo.ListIPAllowlists(r.Context(), u.MerchantID)
	if err != nil {
		s.writeInternalError(w, r, "allowlist_error", err)
		return
	}
	if entries == nil {
		entries = []repository.IPAllowlistEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

func (s *Server) handleCreateIPAllowlist(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	var req struct {
		Environment string `json:"environment"`
		CIDR        string `json:"cidr"`
		Label       string `json:"label"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if req.Environment != "test" && req.Environment != "live" {
		writeError(w, http.StatusBadRequest, "invalid_environment", "environment must be test or live")
		return
	}
	entry, err := s.repo.CreateIPAllowlist(r.Context(), u.UserID, u.MerchantID, s.cfg.Network, req.Environment, req.CIDR, req.Label, s.clientIPString(r), r.UserAgent())
	if err != nil {
		writeError(w, http.StatusBadRequest, "allowlist_create_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"entry": entry})
}

func (s *Server) handleUpdateIPAllowlist(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid entry ID")
		return
	}
	var req struct {
		CIDR      string `json:"cidr"`
		Label     string `json:"label"`
		IsEnabled bool   `json:"is_enabled"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	entry, err := s.repo.UpdateIPAllowlist(r.Context(), u.MerchantID, id, req.CIDR, req.Label, req.IsEnabled)
	if err != nil {
		writeError(w, http.StatusBadRequest, "allowlist_update_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entry": entry})
}

func (s *Server) handleDeleteIPAllowlist(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid entry ID")
		return
	}
	if err := s.repo.DeleteIPAllowlist(r.Context(), u.MerchantID, id); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Entry not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleListWebhookEndpoints(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	eps, err := s.repo.ListWebhookEndpoints(r.Context(), u.MerchantID)
	if err != nil {
		s.writeInternalError(w, r, "webhooks_error", err)
		return
	}
	if eps == nil {
		eps = []repository.WebhookEndpointRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"endpoints": eps})
}

func (s *Server) handleCreateWebhookEndpoint(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	var req struct {
		URL         string   `json:"url"`
		Description string   `json:"description"`
		Events      []string `json:"events"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if err := security.ValidateWebhookURL(req.URL, s.cfg.Network); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_url", err.Error())
		return
	}
	ep, secret, err := s.repo.CreateWebhookEndpoint(r.Context(), u.UserID, u.MerchantID, s.cfg.Network, req.URL, req.Description, req.Events, s.cfg.WebhookEncKey)
	if err != nil {
		writeError(w, http.StatusBadRequest, "create_webhook_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"endpoint": ep,
		"secret":   secret,
	})
}

func (s *Server) handleRotateWebhookSecret(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid endpoint ID")
		return
	}
	secret, err := s.repo.RotateWebhookSecret(r.Context(), u.UserID, u.MerchantID, id, s.cfg.Network, s.cfg.WebhookEncKey)
	if err != nil {
		writeError(w, http.StatusNotFound, "rotate_failed", "Webhook endpoint not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"secret": secret})
}

func (s *Server) handleToggleWebhookEndpoint(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid endpoint ID")
		return
	}
	var req struct {
		IsEnabled bool `json:"is_enabled"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if err := s.repo.ToggleWebhookEndpoint(r.Context(), u.MerchantID, id, req.IsEnabled); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Endpoint not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"is_enabled": req.IsEnabled})
}

func (s *Server) handleDeleteWebhookEndpoint(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid endpoint ID")
		return
	}
	if err := s.repo.DeleteWebhookEndpoint(r.Context(), u.MerchantID, id); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Endpoint not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleTestWebhookEndpoint(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid endpoint ID")
		return
	}
	evtID, err := s.repo.EnqueueTestWebhookEvent(r.Context(), u.MerchantID, id, s.cfg.Network)
	if err != nil {
		writeError(w, http.StatusBadRequest, "test_webhook_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"event_id": evtID})
}

func (s *Server) handleListWebhookDeliveries(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	list, err := s.repo.ListWebhookDeliveries(r.Context(), u.MerchantID, 100)
	if err != nil {
		s.writeInternalError(w, r, "deliveries_error", err)
		return
	}
	if list == nil {
		list = []repository.WebhookDeliveryRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"deliveries": list})
}

func (s *Server) handleRetryWebhookDelivery(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid delivery ID")
		return
	}
	if err := s.repo.RetryWebhookDelivery(r.Context(), u.MerchantID, id); err != nil {
		writeError(w, http.StatusNotFound, "retry_failed", "Delivery record not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"queued": true})
}

func (s *Server) handleGetBranding(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	b, err := s.repo.GetMerchantBranding(r.Context(), u.MerchantID)
	if err != nil {
		writeError(w, http.StatusNotFound, "branding_not_found", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"branding": b})
}

func (s *Server) handleUpdateBranding(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	var req repository.MerchantBrandingRecord
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if strings.TrimSpace(req.DefaultCurrency) == "" {
		req.DefaultCurrency = "BTC"
	}
	if !rates.IsSupportedCurrency(req.DefaultCurrency) {
		writeError(w, http.StatusBadRequest, "invalid_currency", "Only BTC is supported")
		return
	}
	if req.RequiredConfirmations < 1 || req.RequiredConfirmations > 12 {
		writeError(w, http.StatusBadRequest, "invalid_confirmations", "required_confirmations must be 1..12")
		return
	}
	if req.QuoteValidityMinutes < 5 || req.QuoteValidityMinutes > 120 {
		writeError(w, http.StatusBadRequest, "invalid_quote_validity", "quote_validity_minutes must be 5..120")
		return
	}
	if err := security.ValidatePublicURL(req.LogoURL, s.cfg.Network, true); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_logo_url", err.Error())
		return
	}
	if strings.TrimSpace(req.PrimaryColor) != "" {
		if err := security.ValidateHexColor(req.PrimaryColor); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_color", err.Error())
			return
		}
	}
	if strings.TrimSpace(req.AccentColor) != "" {
		if err := security.ValidateHexColor(req.AccentColor); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_color", err.Error())
			return
		}
	}
	updated, err := s.repo.UpdateMerchantBranding(r.Context(), u.MerchantID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "update_branding_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"branding": updated})
}

func (s *Server) handleGetNotificationPrefs(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	p, err := s.repo.GetNotificationPreferences(r.Context(), u.UserID)
	if err != nil {
		writeError(w, http.StatusNotFound, "prefs_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"preferences": p})
}

func (s *Server) handleUpdateNotificationPrefs(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	var req repository.NotificationPreferences
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	updated, err := s.repo.UpdateNotificationPreferences(r.Context(), u.UserID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "update_prefs_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"preferences": updated})
}

func (s *Server) handleListAuditLogs(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	actionPrefix := r.URL.Query().Get("action")
	logs, err := s.repo.ListAuditLogs(r.Context(), u.MerchantID, actionPrefix, 100)
	if err != nil {
		s.writeInternalError(w, r, "audit_logs_error", err)
		return
	}
	if logs == nil {
		logs = []repository.AuditLogRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"audit_logs": logs})
}
