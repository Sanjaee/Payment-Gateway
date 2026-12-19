package main

import (
	"encoding/json"
	"net/http"
	"strings"

	"btc-gateway/api/internal/auth"
	"btc-gateway/api/internal/invoice"
	"btc-gateway/api/internal/repository"

	"github.com/go-chi/chi/v5"
)

func (s *Server) handleDashboardOverview(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	wallet, err := s.repo.GetWalletByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"has_wallet": false,
			"network":    s.cfg.Network,
		})
		return
	}

	balances, err := s.repo.GetWalletBalances(r.Context(), wallet.ID, s.cfg.Network)
	if err != nil {
		s.writeInternalError(w, r, "balance_error", err)
		return
	}
	invCounts, err := s.repo.GetWalletInvoiceCounts(r.Context(), u.MerchantID, wallet.ID, s.cfg.Network)
	if err != nil {
		s.writeInternalError(w, r, "invoice_counts_error", err)
		return
	}
	recentTxs, _ := s.repo.ListWalletTransactions(r.Context(), wallet.ID, s.cfg.Network, 10)
	if recentTxs == nil {
		recentTxs = []repository.TransactionListItem{}
	}
	recentInvoices, _ := s.repo.ListWalletInvoices(r.Context(), u.MerchantID, wallet.ID, s.cfg.Network, "", 8)
	if recentInvoices == nil {
		recentInvoices = []repository.InvoiceRecord{}
	}

	wallets := []repository.WalletSummary{wallet}
	if u.CanManageMultiWallet() {
		if list, err := s.repo.ListWalletsByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network); err == nil && len(list) > 0 {
			wallets = list
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"has_wallet":              true,
		"network":                 s.cfg.Network,
		"wallet":                  wallet,
		"wallets":                 wallets,
		"can_manage_multi_wallet": u.CanManageMultiWallet(),
		"balances":                balances,
		"invoice_counts":          invCounts,
		"recent_txs":              recentTxs,
		"recent_invoices":         recentInvoices,
	})
}

func (s *Server) handleListTransactions(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	wallet, err := s.repo.GetWalletByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"transactions": []any{}})
		return
	}
	txs, err := s.repo.ListWalletTransactions(r.Context(), wallet.ID, s.cfg.Network, 100)
	if err != nil {
		s.writeInternalError(w, r, "transactions_error", err)
		return
	}
	if txs == nil {
		txs = []repository.TransactionListItem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"transactions": txs})
}

func (s *Server) handleDashboardListInvoices(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	status := r.URL.Query().Get("status")
	wallet, wErr := s.repo.GetWalletByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network)
	if wErr != nil {
		writeJSON(w, http.StatusOK, map[string]any{"invoices": []repository.InvoiceRecord{}})
		return
	}
	list, err := s.repo.ListWalletInvoices(r.Context(), u.MerchantID, wallet.ID, s.cfg.Network, status, 100)
	if err != nil {
		s.writeInternalError(w, r, "list_invoices_error", err)
		return
	}
	if list == nil {
		list = []repository.InvoiceRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"invoices": list})
}

func (s *Server) handleDashboardCreateInvoice(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	var req struct {
		ExternalID  string          `json:"external_id"`
		OrderID     string          `json:"order_id"`
		Chain       string          `json:"chain"`
		Network     string          `json:"network"`
		Asset       string          `json:"asset"`
		Amount      json.RawMessage `json:"amount"`
		Currency    string          `json:"currency"`
		Description string          `json:"description"`
		ScriptType  string          `json:"script_type"`
		SuccessURL  string          `json:"success_url"`
		CancelURL   string          `json:"cancel_url"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if strings.TrimSpace(req.ExternalID) == "" && strings.TrimSpace(req.OrderID) != "" {
		req.ExternalID = strings.TrimSpace(req.OrderID)
	}
	amtStr := strings.Trim(strings.TrimSpace(string(req.Amount)), `"`)
	if amtStr == "" || amtStr == "null" {
		writeError(w, http.StatusBadRequest, "missing_amount", "amount is required")
		return
	}
	if strings.EqualFold(strings.TrimSpace(req.Chain), "solana") {
		asset := req.Asset
		if asset == "" {
			asset = req.Currency
		}
		solRec, status, errCode, errMsg := s.handleCreateSolanaInvoiceCore(r, repository.CreateMultiChainInvoiceInput{
			MerchantID:      u.MerchantID,
			UserID:          u.UserID,
			ExternalID:      req.ExternalID,
			Network:         req.Network,
			Asset:           asset,
			ExpectedDisplay: amtStr,
			Description:     req.Description,
			SuccessURL:      req.SuccessURL,
			CancelURL:       req.CancelURL,
		})
		if errCode != "" {
			writeError(w, status, errCode, errMsg)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"invoice": solRec})
		return
	}

	rec, err := s.invoiceSvc.Create(r.Context(), invoice.CreateRequest{
		MerchantID:  u.MerchantID,
		UserID:      u.UserID,
		ExternalID:  req.ExternalID,
		Amount:      amtStr,
		Currency:    req.Currency,
		Description: req.Description,
		ScriptType:  req.ScriptType,
		SuccessURL:  req.SuccessURL,
		CancelURL:   req.CancelURL,
		ActorType:   "user",
		ActorID:     u.UserID.String(),
		IPAddress:   s.clientIPString(r),
		UserAgent:   r.UserAgent(),
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, "invoice_create_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"invoice": rec})
}

func (s *Server) handleDashboardGetInvoice(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	pubID := chi.URLParam(r, "id")
	rec, err := s.repo.GetInvoiceByPublicID(r.Context(), &u.MerchantID, pubID, s.cfg.PublicBaseURL)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Invoice not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"invoice": rec})
}
