package invoice

import (
	"context"
	"fmt"
	"log/slog"
	"math/big"
	"strings"
	"time"

	"btc-gateway/api/internal/rates"
	"btc-gateway/api/internal/repository"
	"btc-gateway/api/internal/security"

	"github.com/google/uuid"
)

type Service struct {
	repo          *repository.Repository
	ratesSvc      *rates.Service
	network       string
	publicBaseURL string
}

func NewService(repo *repository.Repository, ratesSvc *rates.Service, network, publicBaseURL string) *Service {
	return &Service{
		repo:          repo,
		ratesSvc:      ratesSvc,
		network:       network,
		publicBaseURL: strings.TrimRight(publicBaseURL, "/"),
	}
}

type CreateRequest struct {
	MerchantID  uuid.UUID
	UserID      uuid.UUID
	ExternalID  string
	Amount      string
	Currency    string
	Description string
	ScriptType  string // "bip84" | "bip86"
	SuccessURL  string
	CancelURL   string
	Metadata    map[string]any
	ActorType   string
	ActorID     string
	IPAddress   string
	UserAgent   string
}

func (s *Service) Create(ctx context.Context, req CreateRequest) (repository.InvoiceRecord, error) {
	cur := strings.ToUpper(strings.TrimSpace(req.Currency))
	if cur == "" {
		cur = "BTC"
	}
	if cur != "BTC" {
		return repository.InvoiceRecord{}, fmt.Errorf("only BTC is supported; omit currency or pass BTC")
	}

	amtRat, ok := new(big.Rat).SetString(strings.TrimSpace(req.Amount))
	if !ok || amtRat.Sign() <= 0 {
		return repository.InvoiceRecord{}, fmt.Errorf("amount must be a positive decimal number")
	}

	scriptType := strings.ToLower(strings.TrimSpace(req.ScriptType))
	if scriptType == "" {
		scriptType = "bip84"
	}
	if scriptType != "bip84" && scriptType != "bip86" {
		return repository.InvoiceRecord{}, fmt.Errorf("script_type must be bip84 or bip86")
	}

	if err := security.ValidatePublicURL(req.SuccessURL, s.network, true); err != nil {
		return repository.InvoiceRecord{}, fmt.Errorf("invalid success_url: %w", err)
	}
	if err := security.ValidatePublicURL(req.CancelURL, s.network, true); err != nil {
		return repository.InvoiceRecord{}, fmt.Errorf("invalid cancel_url: %w", err)
	}

	branding, err := s.repo.GetMerchantBranding(ctx, req.MerchantID)
	if err != nil {
		return repository.InvoiceRecord{}, fmt.Errorf("load merchant settings: %w", err)
	}

	quote, err := s.ratesSvc.GetQuote(ctx, cur, branding.QuoteValidityMinutes)
	if err != nil {
		return repository.InvoiceRecord{}, err
	}

	requiredSats, err := rates.AmountToSatoshis(cur, strings.TrimSpace(req.Amount), quote.RateNumeric)
	if err != nil {
		return repository.InvoiceRecord{}, err
	}

	rec, err := s.repo.CreateInvoiceAtomic(ctx, repository.CreateInvoiceInput{
		MerchantID:            req.MerchantID,
		UserID:                req.UserID,
		Network:               s.network,
		ExternalID:            req.ExternalID,
		Description:           req.Description,
		RequestedCurrency:     cur,
		RequestedAmountStr:    strings.TrimSpace(req.Amount),
		RequiredSats:          requiredSats,
		RateNumeric:           quote.RateNumeric,
		RateSource:            quote.Source,
		RateFetchedAt:         quote.FetchedAt,
		ExpiresAt:             quote.ExpiresAt,
		RequiredConfirmations: branding.RequiredConfirmations,
		ScriptType:            scriptType,
		SuccessURL:            req.SuccessURL,
		CancelURL:             req.CancelURL,
		Metadata:              req.Metadata,
		PublicBaseURL:         s.publicBaseURL,
		ActorType:             req.ActorType,
		ActorID:               req.ActorID,
		IPAddress:             req.IPAddress,
		UserAgent:             req.UserAgent,
	})
	if err != nil {
		return repository.InvoiceRecord{}, err
	}

	_ = s.repo.NotifyEvent(ctx, map[string]any{
		"event":       "invoice.created",
		"network":     s.network,
		"merchant_id": req.MerchantID.String(),
		"invoice_id":  rec.PublicID,
		"timestamp":   time.Now().UTC().Format(time.RFC3339),
		"data": map[string]any{
			"invoice_id": rec.PublicID,
			"status":     rec.Status,
		},
	})
	return rec, nil
}

// RunExpirationWorker sweeps overdue pending/detected invoices every 5 seconds.
func RunExpirationWorker(ctx context.Context, repo *repository.Repository, network string, logger *slog.Logger) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			expired, err := repo.ExpireOverdueInvoices(ctx, network)
			if err != nil {
				logger.Error("invoice_expiration_sweep_failed", slog.String("error", err.Error()))
				continue
			}
			if len(expired) > 0 {
				logger.Info("invoices_expired", slog.Int("count", len(expired)))
			}
		}
	}
}
