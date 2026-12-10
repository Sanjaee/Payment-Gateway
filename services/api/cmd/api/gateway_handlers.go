package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"btc-gateway/api/internal/invoice"
	"btc-gateway/api/internal/rates"
	"btc-gateway/api/internal/repository"
	"btc-gateway/api/internal/withdrawal"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func (s *Server) handleGatewayCreateInvoice(w http.ResponseWriter, r *http.Request) {
	apiKey, _ := apiKeyFromContext(r.Context())
	_, reqHash, err := readAndHashBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "read_body_error", err.Error())
		return
	}

	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if idemKey != "" {
		storedHash, storedStatus, storedBody, found, err := s.repo.LookupIdempotencyKey(r.Context(), apiKey.MerchantID, idemKey, r.Method, r.URL.Path)
		if err == nil && found {
			if storedHash != reqHash {
				writeError(w, http.StatusConflict, "idempotency_conflict", "Idempotency-Key reused with a different request payload")
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Idempotency-Replayed", "true")
			w.WriteHeader(storedStatus)
			_, _ = w.Write(storedBody)
			return
		}
	}

	var req struct {
		ExternalID  string          `json:"external_id"`
		Amount      json.RawMessage `json:"amount"`
		Currency    string          `json:"currency"`
		Description string          `json:"description"`
		ScriptType  string          `json:"script_type"`
		SuccessURL  string          `json:"success_url"`
		CancelURL   string          `json:"cancel_url"`
		Metadata    map[string]any  `json:"metadata"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	amtStr := strings.Trim(strings.TrimSpace(string(req.Amount)), `"`)
	if amtStr == "" || amtStr == "null" {
		writeError(w, http.StatusBadRequest, "missing_amount", "amount is required")
		return
	}

	rec, err := s.invoiceSvc.Create(r.Context(), invoice.CreateRequest{
		MerchantID:  apiKey.MerchantID,
		UserID:      apiKey.UserID,
		ExternalID:  req.ExternalID,
		Amount:      amtStr,
		Currency:    req.Currency,
		Description: req.Description,
		ScriptType:  req.ScriptType,
		SuccessURL:  req.SuccessURL,
		CancelURL:   req.CancelURL,
		Metadata:    req.Metadata,
		ActorType:   "api_key",
		ActorID:     apiKey.KeyID,
		IPAddress:   s.clientIPString(r),
		UserAgent:   r.UserAgent(),
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, "invoice_create_failed", err.Error())
		return
	}

	resp := map[string]any{
		"id":             rec.PublicID,
		"external_id":    rec.ExternalID,
		"status":         rec.Status,
		"btc_amount":     rec.BTCAmount,
		"required_sats":  rec.RequiredSats,
		"received_sats":  0,
		"received_btc":   "0.00000000",
		"confirmed_sats": 0,
		"remaining_sats": rec.RemainingSats,
		"remaining_btc":  rec.RemainingBTC,
		"overpaid_sats":  0,
		"overpaid_btc":   "0.00000000",
		"btc_address":    rec.DepositAddress,
		"script_type":    rec.ScriptType,
		"checkout_url":   rec.CheckoutURL,
		"expires_at":     rec.ExpiresAt.UTC().Format(time.RFC3339),
		"created_at":     rec.CreatedAt.UTC().Format(time.RFC3339),
	}
	if idemKey != "" {
		if bodyBytes, mErr := json.Marshal(resp); mErr == nil {
			_ = s.repo.StoreIdempotencyKey(r.Context(), apiKey.MerchantID, idemKey, r.Method, r.URL.Path, reqHash, http.StatusCreated, bodyBytes)
		}
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleGatewayListInvoices(w http.ResponseWriter, r *http.Request) {
	apiKey, _ := apiKeyFromContext(r.Context())
	status := r.URL.Query().Get("status")
	list, err := s.repo.ListInvoices(r.Context(), apiKey.MerchantID, s.cfg.Network, status, 50)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "list_invoices_failed", err.Error())
		return
	}
	if list == nil {
		list = []repository.InvoiceRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"invoices": list})
}

func (s *Server) handleGatewayGetInvoice(w http.ResponseWriter, r *http.Request) {
	apiKey, _ := apiKeyFromContext(r.Context())
	pubID := chi.URLParam(r, "id")
	rec, err := s.repo.GetInvoiceByPublicID(r.Context(), &apiKey.MerchantID, pubID, s.cfg.PublicBaseURL)
	if err != nil {
		writeError(w, http.StatusNotFound, "invoice_not_found", "Invoice not found")
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleGatewayListTransactions(w http.ResponseWriter, r *http.Request) {
	apiKey, _ := apiKeyFromContext(r.Context())
	wallet, err := s.repo.GetWalletByUserAndNetwork(r.Context(), apiKey.UserID, s.cfg.Network)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"transactions": []any{}})
		return
	}
	txs, err := s.repo.ListWalletTransactions(r.Context(), wallet.ID, s.cfg.Network, 50)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "transactions_error", err.Error())
		return
	}
	if txs == nil {
		txs = []repository.TransactionListItem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"transactions": txs})
}

func (s *Server) handleGatewayGetBalance(w http.ResponseWriter, r *http.Request) {
	apiKey, _ := apiKeyFromContext(r.Context())
	wallet, err := s.repo.GetWalletByUserAndNetwork(r.Context(), apiKey.UserID, s.cfg.Network)
	if err != nil {
		writeError(w, http.StatusNotFound, "wallet_not_found", "Wallet not configured")
		return
	}
	b, err := s.repo.GetWalletBalances(r.Context(), wallet.ID, s.cfg.Network)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "balance_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"network":             s.cfg.Network,
		"confirmed_sats":      b.ConfirmedSats,
		"unconfirmed_sats":    b.UnconfirmedSats,
		"total_sats":          b.TotalSats,
		"confirmed_btc":       rates.SatoshisToBTCString(b.ConfirmedSats),
		"unconfirmed_btc":     rates.SatoshisToBTCString(b.UnconfirmedSats),
		"total_btc":           rates.SatoshisToBTCString(b.TotalSats),
		"total_received_sats": b.TotalReceivedSats,
		"total_withdrawn_sats": b.TotalWithdrawnSats,
	})
}

func (s *Server) handleGatewayListWebhooks(w http.ResponseWriter, r *http.Request) {
	apiKey, _ := apiKeyFromContext(r.Context())
	eps, err := s.repo.ListWebhookEndpoints(r.Context(), apiKey.MerchantID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "webhooks_error", err.Error())
		return
	}
	if eps == nil {
		eps = []repository.WebhookEndpointRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"endpoints": eps})
}

func (s *Server) handleGatewayCreateWebhook(w http.ResponseWriter, r *http.Request) {
	apiKey, _ := apiKeyFromContext(r.Context())
	var req struct {
		URL         string   `json:"url"`
		Description string   `json:"description"`
		Events      []string `json:"events"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if !strings.HasPrefix(req.URL, "http://") && !strings.HasPrefix(req.URL, "https://") {
		writeError(w, http.StatusBadRequest, "invalid_url", "Webhook URL must start with http:// or https://")
		return
	}
	ep, secret, err := s.repo.CreateWebhookEndpoint(r.Context(), apiKey.UserID, apiKey.MerchantID, s.cfg.Network, req.URL, req.Description, req.Events, s.cfg.WebhookEncKey)
	if err != nil {
		writeError(w, http.StatusBadRequest, "webhook_create_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"endpoint": ep,
		"secret":   secret,
	})
}

func (s *Server) handleGatewayDeleteWebhook(w http.ResponseWriter, r *http.Request) {
	apiKey, _ := apiKeyFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid webhook ID")
		return
	}
	if err := s.repo.DeleteWebhookEndpoint(r.Context(), apiKey.MerchantID, id); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Webhook endpoint not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

// handleGatewayRequestWithdrawal creates a non-custodial pending_signature PSBT request.
// The backend NEVER holds keys and NEVER auto-signs or auto-broadcasts withdrawals.
func (s *Server) handleGatewayRequestWithdrawal(w http.ResponseWriter, r *http.Request) {
	apiKey, _ := apiKeyFromContext(r.Context())
	var req struct {
		DestinationAddress string `json:"destination_address"`
		AmountSats         int64  `json:"amount_sats"`
		FeeRateSatVB       int    `json:"fee_rate_sat_vb"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	wallet, err := s.repo.GetWalletByUserAndNetwork(r.Context(), apiKey.UserID, s.cfg.Network)
	if err != nil {
		writeError(w, http.StatusNotFound, "wallet_not_found", "Wallet not configured")
		return
	}
	feeRate := req.FeeRateSatVB
	if feeRate < 1 {
		feeRate = s.withdrawSvc.EstimateFees(r.Context()).NormalSatVB
	}

	wd, err := s.withdrawSvc.PreparePSBT(r.Context(), withdrawal.PrepareRequest{
		MerchantID:         apiKey.MerchantID,
		WalletID:           wallet.ID,
		DestinationAddress: req.DestinationAddress,
		AmountSats:         req.AmountSats,
		FeeRateSatVB:       feeRate,
		RequestedByAPIKey:  &apiKey.ID,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, "withdrawal_request_failed", fmt.Sprintf("Could not prepare non-custodial PSBT: %v", err))
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"withdrawal": wd,
		"non_custodial_notice": "Withdrawal is pending_signature. User must authorize and sign the PSBT locally in the dashboard before broadcast.",
	})
}
