package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func (s *Server) handleGetCheckout(w http.ResponseWriter, r *http.Request) {
	pubID := chi.URLParam(r, "publicId")
	view, err := s.repo.GetPublicCheckoutView(r.Context(), pubID, s.cfg.PublicBaseURL)
	if err != nil {
		writeError(w, http.StatusNotFound, "invoice_not_found", "Checkout invoice not found")
		return
	}
	// Strictly strip any internal wallet or merchant metadata — expose only public checkout display fields
	writeJSON(w, http.StatusOK, map[string]any{
		"invoice": map[string]any{
			"id":                     view.Invoice.PublicID,
			"external_id":            view.Invoice.ExternalID,
			"description":            view.Invoice.Description,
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
		},
		"branding": map[string]any{
			"display_name":  view.Branding.DisplayName,
			"logo_url":      view.Branding.LogoURL,
			"primary_color": view.Branding.PrimaryColor,
			"accent_color":  view.Branding.AccentColor,
			"support_email": view.Branding.SupportEmail,
		},
	})
}

func (s *Server) handleCheckoutSSE(w http.ResponseWriter, r *http.Request) {
	pubID := chi.URLParam(r, "publicId")
	view, err := s.repo.GetPublicCheckoutView(r.Context(), pubID, s.cfg.PublicBaseURL)
	if err != nil {
		writeError(w, http.StatusNotFound, "invoice_not_found", "Checkout invoice not found")
		return
	}
	s.hub.ServeCheckoutSSE(w, r, view.Invoice.PublicID, view.Invoice.Network)
}
