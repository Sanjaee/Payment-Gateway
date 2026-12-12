package main

import (
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"

	"btc-gateway/api/internal/auth"
	"btc-gateway/api/internal/repository"
	"btc-gateway/api/internal/security"
)

func maskXpubPreview(xpub string) string {
	trimmed := strings.TrimSpace(xpub)
	if trimmed == "" {
		return ""
	}
	if len(trimmed) <= 18 {
		return trimmed
	}
	return trimmed[:12] + "..." + trimmed[len(trimmed)-6:]
}

func (s *Server) handleAdminPlatformFees(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	if !s.cfg.IsAdminEmail(u.Email) {
		writeError(w, http.StatusForbidden, "forbidden", "Admin privileges required to view platform fee monitoring")
		return
	}

	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	switch statusFilter {
	case "", "pending_signature", "broadcast", "confirming", "confirmed", "cancelled", "failed":
	default:
		writeError(w, http.StatusBadRequest, "invalid_status", "Invalid status filter")
		return
	}

	summary, records, err := s.repo.GetPlatformFeeReport(r.Context(), s.cfg.Network, statusFilter, 250)
	if err != nil {
		s.writeInternalError(w, r, "platform_fees_error", err)
		return
	}
	if records == nil {
		records = []repository.PlatformFeeRecord{}
	}

	if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
		if s.repo != nil {
			_ = s.repo.InsertAudit(r.Context(), repository.AuditLogInput{
				UserID:       &u.UserID,
				MerchantID:   &u.MerchantID,
				Network:      s.cfg.Network,
				ActorType:    "user",
				ActorID:      u.UserID.String(),
				Action:       "admin.platform_fees.exported",
				ResourceType: "platform_fee_report",
				ResourceID:   s.cfg.Network,
				IPAddress:    s.clientIPString(r),
				UserAgent:    r.UserAgent(),
				Metadata:     map[string]any{"status_filter": statusFilter, "row_count": len(records)},
			})
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="platform-fees.csv"`)
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{
			"withdrawal_id", "merchant_email", "merchant_name", "status", "fee_bps",
			"withdrawal_amount_sats", "fee_sats", "treasury_address", "derivation_index",
			"txid", "confirmations", "created_at", "confirmed_at",
		})
		for _, rec := range records {
			confAt := ""
			if rec.ConfirmedAt != nil {
				confAt = rec.ConfirmedAt.UTC().Format("2006-01-02T15:04:05Z")
			}
			_ = cw.Write([]string{
				security.SanitizeCSVCell(rec.WithdrawalPublicID),
				security.SanitizeCSVCell(rec.MerchantEmail),
				security.SanitizeCSVCell(rec.MerchantName),
				security.SanitizeCSVCell(rec.Status),
				strconv.Itoa(rec.FeeBPS),
				strconv.FormatInt(rec.WithdrawalAmountSats, 10),
				strconv.FormatInt(rec.FeeSats, 10),
				security.SanitizeCSVCell(rec.TreasuryAddress),
				strconv.Itoa(rec.DerivationIndex),
				security.SanitizeCSVCell(rec.TxID),
				strconv.Itoa(rec.Confirmations),
				rec.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
				confAt,
			})
		}
		cw.Flush()
		return
	}

	derivationTemplate := "m/84'/1'/0'/0/*"
	if s.cfg.Network == "mainnet" {
		derivationTemplate = "m/84'/0'/0'/0/*"
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"config": map[string]any{
			"network":                  s.cfg.Network,
			"fee_bps":                  s.cfg.PlatformFeeBPS,
			"min_sats":                 s.cfg.PlatformFeeMinSats,
			"enabled":                  s.cfg.PlatformFeeBPS > 0 && s.cfg.PlatformTreasuryXpub != "",
			"treasury_xpub_configured": s.cfg.PlatformTreasuryXpub != "",
			"treasury_xpub_preview":    maskXpubPreview(s.cfg.PlatformTreasuryXpub),
			"derivation_path_template": derivationTemplate,
		},
		"summary": summary,
		"records": records,
	})
}
