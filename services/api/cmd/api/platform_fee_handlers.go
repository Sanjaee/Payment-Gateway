package main

import (
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"

	"btc-gateway/api/internal/auth"
	"btc-gateway/api/internal/repository"
	"btc-gateway/api/internal/security"
	"btc-gateway/api/internal/solana"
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
	chain := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("chain")))
	if chain == "solana" || chain == "sol" {
		switch statusFilter {
		case "", "broadcast", "confirmed", "finalized", "failed":
		default:
			writeError(w, http.StatusBadRequest, "invalid_status", "Invalid Solana status filter")
			return
		}
		solSummary, solRecords, err := s.repo.GetSolanaPlatformFeeReport(r.Context(), s.cfg.SolNetwork, statusFilter, 250)
		if err != nil {
			s.writeInternalError(w, r, "solana_platform_fees_error", err)
			return
		}
		if solRecords == nil {
			solRecords = []repository.SolanaPlatformFeeRecord{}
		}
		if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
			if s.repo != nil {
				_ = s.repo.InsertAudit(r.Context(), repository.AuditLogInput{
					UserID:       &u.UserID,
					MerchantID:   &u.MerchantID,
					Network:      s.cfg.Network,
					ActorType:    "user",
					ActorID:      u.UserID.String(),
					Action:       "admin.solana_platform_fees.exported",
					ResourceType: "solana_platform_fee_report",
					ResourceID:   s.cfg.SolNetwork,
					IPAddress:    s.clientIPString(r),
					UserAgent:    r.UserAgent(),
					Metadata:     map[string]any{"status_filter": statusFilter, "row_count": len(solRecords)},
				})
			}
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="platform-fees-sol.csv"`)
			cw := csv.NewWriter(w)
			_ = cw.Write([]string{
				"withdrawal_id", "merchant_email", "merchant_name", "status", "fee_bps",
				"withdrawal_amount_lamports", "fee_lamports", "treasury_address",
				"tx_id", "slot", "created_at", "confirmed_at",
			})
			for _, rec := range solRecords {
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
					strconv.FormatInt(rec.WithdrawalAmountLamports, 10),
					strconv.FormatInt(rec.FeeLamports, 10),
					security.SanitizeCSVCell(rec.TreasuryAddress),
					security.SanitizeCSVCell(rec.TxID),
					strconv.FormatInt(rec.Slot, 10),
					rec.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
					confAt,
				})
			}
			cw.Flush()
			return
		}
		solEnabled := s.cfg.SolPlatformFeeEnabled()
		splEnabled := s.cfg.SolSPLPlatformFeeEnabled()
		writeJSON(w, http.StatusOK, map[string]any{
			"chain": "solana",
			"config": map[string]any{
				"network":                     s.cfg.SolNetwork,
				"fee_bps":                     s.cfg.SolPlatformFeeBPS,
				"min_lamports":                s.cfg.SolPlatformFeeMinLamports,
				"min_withdrawal_lamports":     solana.MinWithdrawalLamports(s.cfg.SolPlatformFeeBPS, s.cfg.SolPlatformFeeMinLamports, solEnabled),
				"spl_fee_bps":                 s.cfg.SolSPLPlatformFeeBPS,
				"spl_min_units":               s.cfg.SolSPLPlatformFeeMinUnits,
				"spl_enabled":                 splEnabled,
				"enabled":                     solEnabled,
				"treasury_address_configured": s.cfg.SolPlatformTreasuryAddress != "",
				"treasury_address":            s.cfg.SolPlatformTreasuryAddress,
				"treasury_address_preview":    maskXpubPreview(s.cfg.SolPlatformTreasuryAddress),
			},
			"summary": solSummary,
			"records": solRecords,
		})
		return
	}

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
		"chain": "bitcoin",
		"config": map[string]any{
			"network":                     s.cfg.Network,
			"fee_bps":                     s.cfg.PlatformFeeBPS,
			"min_sats":                    s.cfg.PlatformFeeMinSats,
			"enabled":                     s.cfg.BTCPlatformFeeEnabled(),
			"treasury_address_configured": s.cfg.PlatformTreasuryAddress != "",
			"treasury_address":            s.cfg.PlatformTreasuryAddress,
			"treasury_address_preview":    maskXpubPreview(s.cfg.PlatformTreasuryAddress),
			"treasury_xpub_configured":    s.cfg.PlatformTreasuryXpub != "",
			"treasury_xpub_preview":       maskXpubPreview(s.cfg.PlatformTreasuryXpub),
			"derivation_path_template":    derivationTemplate,
		},
		"summary": summary,
		"records": records,
	})
}
