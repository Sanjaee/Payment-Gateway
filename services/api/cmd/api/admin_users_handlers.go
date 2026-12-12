package main

import (
	"encoding/csv"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"btc-gateway/api/internal/auth"
	"btc-gateway/api/internal/repository"
	"btc-gateway/api/internal/security"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func (s *Server) handleAdminListUsers(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.SessionUserFromContext(r.Context())
	if !ok || u.UserID == uuid.Nil || !s.cfg.IsAdminEmail(u.Email) {
		writeError(w, http.StatusForbidden, "forbidden", "Admin privileges required to view user directory")
		return
	}

	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	switch statusFilter {
	case "", "active", "suspended":
	default:
		writeError(w, http.StatusBadRequest, "invalid_status", "Status filter must be active or suspended")
		return
	}

	walletFilter := strings.TrimSpace(r.URL.Query().Get("wallet"))
	switch walletFilter {
	case "", "connected", "none":
	default:
		writeError(w, http.StatusBadRequest, "invalid_wallet_filter", "Wallet filter must be connected or none")
		return
	}

	search := strings.TrimSpace(r.URL.Query().Get("search"))
	if len([]rune(search)) > 100 {
		writeError(w, http.StatusBadRequest, "invalid_search", "Search query must be 100 characters or fewer")
		return
	}

	limit := 250
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 1 || parsed > 500 {
			writeError(w, http.StatusBadRequest, "invalid_limit", "Limit must be an integer between 1 and 500")
			return
		}
		limit = parsed
	}

	offset := 0
	if rawOffset := strings.TrimSpace(r.URL.Query().Get("offset")); rawOffset != "" {
		parsed, err := strconv.Atoi(rawOffset)
		if err != nil || parsed < 0 || parsed > 100000 {
			writeError(w, http.StatusBadRequest, "invalid_offset", "Offset must be an integer between 0 and 100000")
			return
		}
		offset = parsed
	}

	summary, users, totalFiltered, err := s.repo.GetAdminUsersReport(
		r.Context(),
		s.cfg.Network,
		statusFilter,
		walletFilter,
		search,
		limit,
		offset,
	)
	if err != nil {
		s.writeInternalError(w, r, "admin_users_error", err)
		return
	}
	if users == nil {
		users = []repository.AdminUserRow{}
	}
	for i := range users {
		users[i].IsAdmin = s.cfg.IsAdminEmail(users[i].Email)
	}

	if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
		if s.repo != nil {
			_ = s.repo.InsertAudit(r.Context(), repository.AuditLogInput{
				UserID:       &u.UserID,
				MerchantID:   &u.MerchantID,
				Network:      s.cfg.Network,
				ActorType:    "user",
				ActorID:      u.UserID.String(),
				Action:       "admin.users.exported",
				ResourceType: "admin_users_directory",
				ResourceID:   s.cfg.Network,
				IPAddress:    s.clientIPString(r),
				UserAgent:    r.UserAgent(),
				Metadata: map[string]any{
					"status_filter": statusFilter,
					"wallet_filter": walletFilter,
					"row_count":     len(users),
				},
			})
		}

		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="users-`+s.cfg.Network+`.csv"`)
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{
			"user_id", "email", "full_name", "status", "is_admin", "merchant_name",
			"has_wallet", "master_fingerprint", "confirmed_sats", "unconfirmed_sats",
			"total_balance_sats", "invoice_count", "paid_invoice_count", "withdrawal_count",
			"platform_fee_paid_sats", "active_api_keys", "active_sessions", "last_seen_at", "created_at",
		})
		for _, rec := range users {
			lastSeen := ""
			if rec.LastSeenAt != nil {
				lastSeen = rec.LastSeenAt.UTC().Format("2006-01-02T15:04:05Z")
			}
			_ = cw.Write([]string{
				security.SanitizeCSVCell(rec.ID.String()),
				security.SanitizeCSVCell(rec.Email),
				security.SanitizeCSVCell(rec.FullName),
				security.SanitizeCSVCell(rec.Status),
				strconv.FormatBool(rec.IsAdmin),
				security.SanitizeCSVCell(rec.MerchantName),
				strconv.FormatBool(rec.HasWallet),
				security.SanitizeCSVCell(rec.MasterFingerprint),
				strconv.FormatInt(rec.ConfirmedSats, 10),
				strconv.FormatInt(rec.UnconfirmedSats, 10),
				strconv.FormatInt(rec.TotalBalanceSats, 10),
				strconv.Itoa(rec.InvoiceCount),
				strconv.Itoa(rec.PaidInvoiceCount),
				strconv.Itoa(rec.WithdrawalCount),
				strconv.FormatInt(rec.PlatformFeePaidSats, 10),
				strconv.Itoa(rec.ActiveAPIKeys),
				strconv.Itoa(rec.ActiveSessions),
				lastSeen,
				rec.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
			})
		}
		cw.Flush()
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"network":        s.cfg.Network,
		"summary":        summary,
		"users":          users,
		"total_filtered": totalFiltered,
		"limit":          limit,
		"offset":         offset,
	})
}

func (s *Server) handleAdminUpdateUserStatus(w http.ResponseWriter, r *http.Request) {
	u, ok := auth.SessionUserFromContext(r.Context())
	if !ok || u.UserID == uuid.Nil || !s.cfg.IsAdminEmail(u.Email) {
		writeError(w, http.StatusForbidden, "forbidden", "Admin privileges required")
		return
	}

	targetID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_user_id", "Invalid user ID")
		return
	}

	var req struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid JSON request payload")
		return
	}

	newStatus := strings.TrimSpace(req.Status)
	if newStatus != "active" && newStatus != "suspended" {
		writeError(w, http.StatusBadRequest, "invalid_status", "Status must be active or suspended")
		return
	}

	reason := strings.TrimSpace(req.Reason)
	if len([]rune(reason)) > 200 {
		writeError(w, http.StatusBadRequest, "invalid_reason", "Reason must be 200 characters or fewer")
		return
	}

	if targetID == u.UserID {
		writeError(w, http.StatusBadRequest, "cannot_modify_self", "Administrators cannot change their own account status")
		return
	}

	updated, revokedSessions, err := s.repo.AdminUpdateUserStatus(
		r.Context(),
		u.UserID,
		targetID,
		s.cfg.Network,
		newStatus,
		reason,
		s.clientIPString(r),
		r.UserAgent(),
		s.cfg.IsAdminEmail,
	)
	if err != nil {
		switch {
		case errors.Is(err, repository.ErrUserNotFound):
			writeError(w, http.StatusNotFound, "not_found", "User not found")
		case errors.Is(err, repository.ErrCannotModifySelf):
			writeError(w, http.StatusBadRequest, "cannot_modify_self", "Administrators cannot change their own account status")
		case errors.Is(err, repository.ErrCannotModifyAdmin):
			writeError(w, http.StatusForbidden, "cannot_modify_admin", "Cannot modify another administrator account")
		default:
			s.writeInternalError(w, r, "update_user_status_error", err)
		}
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"user":             updated,
		"revoked_sessions": revokedSessions,
	})
}
