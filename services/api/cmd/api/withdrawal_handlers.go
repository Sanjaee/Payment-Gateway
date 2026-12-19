package main

import (
	"errors"
	"net/http"
	"strconv"

	"btc-gateway/api/internal/auth"
	"btc-gateway/api/internal/repository"
	"btc-gateway/api/internal/withdrawal"

	"github.com/go-chi/chi/v5"
)

func (s *Server) handleListWithdrawals(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	list, err := s.repo.ListWithdrawals(r.Context(), u.MerchantID, s.cfg.Network, 100)
	if err != nil {
		s.writeInternalError(w, r, "withdrawals_error", err)
		return
	}
	if list == nil {
		list = []repository.WithdrawalRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"withdrawals": list})
}

func (s *Server) handleFeeEstimate(w http.ResponseWriter, r *http.Request) {
	est := s.withdrawSvc.EstimateFees(r.Context())
	writeJSON(w, http.StatusOK, est)
}

func (s *Server) handleMaxSpend(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	var req struct {
		DestinationAddress string `json:"destination_address"`
		FeeRateSatVB       int    `json:"fee_rate_sat_vb"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	wallet, err := s.repo.GetWalletByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network)
	if err != nil {
		writeError(w, http.StatusNotFound, "wallet_not_found", "Wallet not found")
		return
	}
	maxSend, fee, platformFee, err := s.withdrawSvc.MaxSpendableSats(r.Context(), wallet.ID, req.DestinationAddress, req.FeeRateSatVB)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, withdrawal.ErrInsufficientFunds) {
			status = http.StatusUnprocessableEntity
		}
		writeError(w, status, "max_spend_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"max_send_sats":     maxSend,
		"fee_sats":          fee,
		"platform_fee_sats": platformFee,
		"platform_fee_bps":  s.cfg.PlatformFeeBPS,
	})
}

func (s *Server) handlePrepareWithdrawal(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	var req struct {
		DestinationAddress string `json:"destination_address"`
		AmountSats         int64  `json:"amount_sats"`
		FeeRateSatVB       int    `json:"fee_rate_sat_vb"`
		SendMax            bool   `json:"send_max"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	wallet, err := s.repo.GetWalletByUserAndNetwork(r.Context(), u.UserID, s.cfg.Network)
	if err != nil {
		writeError(w, http.StatusNotFound, "wallet_not_found", "Wallet not found")
		return
	}

	wd, err := s.withdrawSvc.PreparePSBT(r.Context(), withdrawal.PrepareRequest{
		MerchantID:         u.MerchantID,
		WalletID:           wallet.ID,
		DestinationAddress: req.DestinationAddress,
		AmountSats:         req.AmountSats,
		FeeRateSatVB:       req.FeeRateSatVB,
		SendMax:            req.SendMax,
	})
	if err != nil {
		status := http.StatusBadRequest
		code := "prepare_withdrawal_failed"
		if errors.Is(err, withdrawal.ErrInsufficientFunds) {
			status = http.StatusUnprocessableEntity
		} else if errors.Is(err, withdrawal.ErrTooManyPendingWithdrawals) {
			status = http.StatusTooManyRequests
			code = "too_many_pending_withdrawals"
		}
		writeError(w, status, code, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"withdrawal": wd})
}

func (s *Server) handleBroadcastWithdrawal(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	pubID := chi.URLParam(r, "id")
	var req struct {
		SignedTxHex string `json:"signed_tx_hex"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	wd, err := s.withdrawSvc.BroadcastSignedWithdrawal(r.Context(), u.UserID, u.MerchantID, pubID, req.SignedTxHex, s.clientIPString(r), r.UserAgent())
	if err != nil {
		status := http.StatusBadRequest
		code := "broadcast_failed"
		if errors.Is(err, withdrawal.ErrMempoolRejected) {
			status = http.StatusUnprocessableEntity
		} else if errors.Is(err, withdrawal.ErrWithdrawalExpired) {
			status = http.StatusGone
			code = "withdrawal_expired"
		} else if errors.Is(err, withdrawal.ErrBroadcastProviderUnavailable) {
			status = http.StatusServiceUnavailable
			code = "broadcast_provider_unavailable"
		}
		writeError(w, status, code, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"withdrawal": wd})
}

func (s *Server) handleCancelWithdrawal(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.SessionUserFromContext(r.Context())
	pubID := chi.URLParam(r, "id")
	if err := s.repo.CancelWithdrawal(r.Context(), u.MerchantID, pubID); err != nil {
		writeError(w, http.StatusNotFound, "cancel_failed", "Pending withdrawal not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cancelled": true})
}

var _ = strconv.Itoa
