package main

import (
	"net/http"
	"strconv"

	"btc-gateway/api/internal/solana"

	"github.com/go-chi/chi/v5"
)

func (s *Server) handleGetCheckout(w http.ResponseWriter, r *http.Request) {
	pubID := chi.URLParam(r, "publicId")
	view, err := s.repo.GetPublicCheckoutView(r.Context(), pubID, s.cfg.PublicBaseURL)
	if err == nil {
		// Strictly strip any internal wallet or merchant metadata — expose only public checkout display fields
		invPayload := map[string]any{
			"id":                     view.Invoice.PublicID,
			"external_id":            view.Invoice.ExternalID,
			"description":            view.Invoice.Description,
			"chain":                  "bitcoin",
			"asset":                  "BTC",
			"network":                view.Invoice.Network,
			"required_sats":          view.Invoice.RequiredSats,
			"btc_amount":             view.Invoice.BTCAmount,
			"received_sats":          view.Invoice.ReceivedSats,
			"received_btc":           view.Invoice.ReceivedBTC,
			"confirmed_sats":         view.Invoice.ConfirmedSats,
			"confirmed_btc":          view.Invoice.ConfirmedBTC,
			"remaining_sats":         view.Invoice.RemainingSats,
			"remaining_btc":          view.Invoice.RemainingBTC,
			"overpaid_sats":          view.Invoice.OverpaidSats,
			"overpaid_btc":           view.Invoice.OverpaidBTC,
			"required_confirmations": view.Invoice.RequiredConfirmations,
			"deposit_address":        view.Invoice.DepositAddress,
			"script_type":            view.Invoice.ScriptType,
			"qr":                     view.Invoice.QR,
			"invoice_url":            view.Invoice.InvoiceURL,
			"status":                 view.Invoice.Status,
			"success_url":            view.Invoice.SuccessURL,
			"cancel_url":             view.Invoice.CancelURL,
			"expires_at":             view.Invoice.ExpiresAt,
			"paid_at":                view.Invoice.PaidAt,
			"confirmed_at":           view.Invoice.ConfirmedAt,
			"payments":               view.Invoice.Payments,
		}
		s.attachUSDQuote(invPayload, "BTC", float64(view.Invoice.RequiredSats)/1e8)
		writeJSON(w, http.StatusOK, map[string]any{
			"invoice": invPayload,
			"branding": map[string]any{
				"display_name":  view.Branding.DisplayName,
				"logo_url":      view.Branding.LogoURL,
				"primary_color": view.Branding.PrimaryColor,
				"accent_color":  view.Branding.AccentColor,
				"support_email": view.Branding.SupportEmail,
			},
		})
		return
	}

	mcView, mcErr := s.repo.GetMultiChainPublicCheckoutView(r.Context(), pubID, s.cfg.PublicBaseURL)
	if mcErr != nil {
		writeError(w, http.StatusNotFound, "invoice_not_found", "Checkout invoice not found")
		return
	}
	inv := mcView.Invoice
	remUnits := inv.ExpectedAmountUnits - inv.ReceivedAmountUnits
	if remUnits < 0 {
		remUnits = 0
	}
	overUnits := inv.ReceivedAmountUnits - inv.ExpectedAmountUnits
	if overUnits < 0 {
		overUnits = 0
	}
	mcInvPayload := map[string]any{
		"id":                inv.PublicID,
		"external_id":       inv.ExternalID,
		"description":       inv.Description,
		"chain":             inv.Chain,
		"network":           inv.Network,
		"asset":             inv.Asset,
		"token_mint":        inv.TokenMint,
		"decimals":          inv.Decimals,
		"amount_display":    inv.ExpectedAmountDisplay,
		"expected_units":    inv.ExpectedAmountUnits,
		"received_units":    inv.ReceivedAmountUnits,
		"received_display":  solana.FormatBaseUnits(inv.ReceivedAmountUnits, inv.Decimals),
		"remaining_units":   remUnits,
		"remaining_display": solana.FormatBaseUnits(remUnits, inv.Decimals),
		"overpaid_units":    overUnits,
		"overpaid_display":  solana.FormatBaseUnits(overUnits, inv.Decimals),
		"deposit_address":   inv.ReceivingAddress,
		"tx_id":             inv.TxID,
		"settlement_policy": inv.SettlementPolicy,
		"qr":                mcView.QR,
		"invoice_url":       mcView.InvoiceURL,
		"status":            inv.Status,
		"success_url":       inv.SuccessURL,
		"cancel_url":        inv.CancelURL,
		"expires_at":        inv.ExpiresAt,
		"confirmed_at":      inv.ConfirmedAt,
		"settled_at":        inv.SettledAt,
	}
	if amtFloat, pErr := strconv.ParseFloat(inv.ExpectedAmountDisplay, 64); pErr == nil && amtFloat > 0 {
		s.attachUSDQuote(mcInvPayload, inv.Asset, amtFloat)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"invoice": mcInvPayload,
		"branding": map[string]any{
			"display_name":  mcView.Branding.DisplayName,
			"logo_url":      mcView.Branding.LogoURL,
			"primary_color": mcView.Branding.PrimaryColor,
			"accent_color":  mcView.Branding.AccentColor,
			"support_email": mcView.Branding.SupportEmail,
		},
	})
}

func (s *Server) handleCheckoutSSE(w http.ResponseWriter, r *http.Request) {
	pubID := chi.URLParam(r, "publicId")
	view, err := s.repo.GetPublicCheckoutView(r.Context(), pubID, s.cfg.PublicBaseURL)
	if err == nil {
		s.hub.ServeCheckoutSSE(w, r, view.Invoice.PublicID, view.Invoice.Network)
		return
	}
	mcView, mcErr := s.repo.GetMultiChainPublicCheckoutView(r.Context(), pubID, s.cfg.PublicBaseURL)
	if mcErr != nil {
		writeError(w, http.StatusNotFound, "invoice_not_found", "Checkout invoice not found")
		return
	}
	s.hub.ServeCheckoutSSE(w, r, mcView.Invoice.PublicID, mcView.Invoice.Network)
}
