package repository

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"btc-gateway/api/internal/address"
	"btc-gateway/api/internal/rates"
	"btc-gateway/api/internal/security"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type CreateInvoiceInput struct {
	MerchantID            uuid.UUID
	UserID                uuid.UUID
	Network               string
	ExternalID            string
	Description           string
	RequestedCurrency     string
	RequestedAmountStr    string
	RequiredSats          int64
	RateNumeric           string
	RateSource            string
	RateFetchedAt         time.Time
	ExpiresAt             time.Time
	RequiredConfirmations int
	ScriptType            string // "bip84" | "bip86"
	SuccessURL            string
	CancelURL             string
	Metadata              map[string]any
	PublicBaseURL         string
	ActorType             string
	ActorID               string
	IPAddress             string
	UserAgent             string
}

type InvoicePaymentRecord struct {
	ID            uuid.UUID  `json:"id"`
	TxID          string     `json:"txid"`
	Vout          int        `json:"vout"`
	AmountSats    int64      `json:"amount_sats"`
	Confirmations int        `json:"confirmations"`
	BlockHeight   *int       `json:"block_height"`
	Status        string     `json:"status"`
	DetectedAt    time.Time  `json:"detected_at"`
	ConfirmedAt   *time.Time `json:"confirmed_at"`
}

type InvoiceRecord struct {
	ID                    uuid.UUID              `json:"id"`
	PublicID              string                 `json:"public_id"`
	MerchantID            uuid.UUID              `json:"merchant_id"`
	Network               string                 `json:"network"`
	ExternalID            string                 `json:"external_id"`
	Description           string                 `json:"description"`
	RequestedCurrency     string                 `json:"-"`
	RequestedAmount       string                 `json:"-"`
	RequiredSats          int64                  `json:"required_sats"`
	BTCAmount             string                 `json:"btc_amount"`
	ReceivedSats          int64                  `json:"received_sats"`
	ReceivedBTC           string                 `json:"received_btc"`
	ConfirmedSats         int64                  `json:"confirmed_sats"`
	ConfirmedBTC          string                 `json:"confirmed_btc"`
	RemainingSats         int64                  `json:"remaining_sats"`
	RemainingBTC          string                 `json:"remaining_btc"`
	OverpaidSats          int64                  `json:"overpaid_sats"`
	OverpaidBTC           string                 `json:"overpaid_btc"`
	RequiredConfirmations int                    `json:"required_confirmations"`
	DepositAddress        string                 `json:"deposit_address"`
	ScriptType            string                 `json:"script_type"`
	DerivationIndex       int                    `json:"derivation_index"`
	ExchangeRate          string                 `json:"-"`
	ExchangeRateSource    string                 `json:"-"`
	Status                string                 `json:"status"`
	QR                    string                 `json:"qr,omitempty"`
	InvoiceURL            string                 `json:"invoice_url,omitempty"`
	CheckoutURL           string                 `json:"checkout_url,omitempty"`
	SuccessURL            string                 `json:"success_url"`
	CancelURL             string                 `json:"cancel_url"`
	ExpiresAt             time.Time              `json:"expires_at"`
	PaidAt                *time.Time             `json:"paid_at"`
	ConfirmedAt           *time.Time             `json:"confirmed_at"`
	CreatedAt             time.Time              `json:"created_at"`
	Payments              []InvoicePaymentRecord `json:"payments,omitempty"`
}

type PublicCheckoutView struct {
	Invoice               InvoiceRecord          `json:"invoice"`
	Branding              MerchantBrandingRecord `json:"branding"`
}

// PopulateDerivedAmounts computes BTC display strings, remaining shortfall, and overpayment excess from integer satoshi totals.
func (rec *InvoiceRecord) PopulateDerivedAmounts() {
	rec.BTCAmount = rates.SatoshisToBTCString(rec.RequiredSats)
	rec.ReceivedBTC = rates.SatoshisToBTCString(rec.ReceivedSats)
	rec.ConfirmedBTC = rates.SatoshisToBTCString(rec.ConfirmedSats)
	if rec.RequiredSats > rec.ReceivedSats {
		rec.RemainingSats = rec.RequiredSats - rec.ReceivedSats
	} else {
		rec.RemainingSats = 0
	}
	rec.RemainingBTC = rates.SatoshisToBTCString(rec.RemainingSats)
	if rec.ReceivedSats > rec.RequiredSats {
		rec.OverpaidSats = rec.ReceivedSats - rec.RequiredSats
	} else {
		rec.OverpaidSats = 0
	}
	rec.OverpaidBTC = rates.SatoshisToBTCString(rec.OverpaidSats)
	if rec.DepositAddress != "" {
		qrAmount := rec.BTCAmount
		if rec.ReceivedSats > 0 && rec.RemainingSats > 0 {
			qrAmount = rec.RemainingBTC
		}
		rec.QR = fmt.Sprintf("bitcoin:%s?amount=%s", rec.DepositAddress, qrAmount)
	}
}

// ComputeInvoiceStatus evaluates the canonical payment state machine purely from integer satoshi totals and timestamps.
func ComputeInvoiceStatus(
	requiredSats int64,
	receivedSats int64,
	confirmedSats int64,
	hasConfirmedOrConfirming bool,
	earliestDetectedAt *time.Time,
	expiresAt time.Time,
	now time.Time,
) string {
	if receivedSats <= 0 {
		if now.After(expiresAt) {
			return "expired"
		}
		return "pending"
	}

	if earliestDetectedAt != nil && earliestDetectedAt.After(expiresAt) {
		return "late_payment"
	}

	if confirmedSats >= requiredSats {
		if confirmedSats > requiredSats {
			return "overpaid"
		}
		return "confirmed"
	}

	if receivedSats < requiredSats {
		if confirmedSats == receivedSats && confirmedSats > 0 {
			return "underpaid"
		}
		if now.After(expiresAt) {
			return "underpaid"
		}
		if hasConfirmedOrConfirming {
			return "confirming"
		}
		return "detected"
	}

	// receivedSats >= requiredSats, waiting for required confirmations
	if hasConfirmedOrConfirming {
		return "confirming"
	}
	return "detected"
}

func (r *Repository) CreateInvoiceAtomic(ctx context.Context, in CreateInvoiceInput) (InvoiceRecord, error) {
	if in.ScriptType == "" {
		in.ScriptType = "bip84"
	}
	if in.RequiredConfirmations <= 0 {
		in.RequiredConfirmations = 1
	}
	if in.Metadata == nil {
		in.Metadata = map[string]any{}
	}
	metaJSON, _ := json.Marshal(in.Metadata)

	pubID, err := security.GenerateRandomToken("inv_", 10)
	if err != nil {
		return InvoiceRecord{}, err
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return InvoiceRecord{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Lock the active gateway wallet_account row to guarantee strictly unique derivation index per invoice (zero address reuse).
	var walletID, accountID uuid.UUID
	var accountXpub string
	var nextExtIdx, gapLimit int
	err = tx.QueryRow(ctx, `
		SELECT wa.wallet_id, wa.id, wa.account_xpub, wa.next_external_index, wa.gap_limit
		FROM wallet_accounts wa
		JOIN wallets w ON w.id = wa.wallet_id
		WHERE w.merchant_id = $1
		  AND w.is_active = TRUE
		  AND w.archived_at IS NULL
		  AND wa.network = $2
		  AND wa.purpose = $3
		  AND wa.account_index = 0
		FOR UPDATE OF wa
	`, in.MerchantID, in.Network, in.ScriptType).Scan(&walletID, &accountID, &accountXpub, &nextExtIdx, &gapLimit)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return InvoiceRecord{}, fmt.Errorf("wallet not configured for %s (%s); complete wallet setup first", in.Network, in.ScriptType)
		}
		return InvoiceRecord{}, err
	}

	// Skip any derivation index that was already assigned to a previous invoice or general address marked used.
	var addrID uuid.UUID
	var depositAddress string
	var assignedIdx int
	for {
		safeIdx, idxErr := address.SafeBIP32Index(nextExtIdx)
		if idxErr != nil {
			return InvoiceRecord{}, idxErr
		}
		derived, derr := address.DeriveAddress(in.ScriptType, accountXpub, in.Network, "external", safeIdx)
		if derr != nil {
			return InvoiceRecord{}, derr
		}
		pubHex := hex.EncodeToString(derived.CompressedPubKey)

		// Upsert into wallet_addresses as invoice role if unused and not linked to another invoice
		var existingRole string
		var existingInvoiceCount int
		err = tx.QueryRow(ctx, `
			SELECT wa.id, wa.address_role, (SELECT COUNT(*) FROM invoices inv WHERE inv.wallet_address_id = wa.id)
			FROM wallet_addresses wa
			WHERE wa.wallet_account_id = $1 AND wa.chain = 'external' AND wa.derivation_index = $2
		`, accountID, nextExtIdx).Scan(&addrID, &existingRole, &existingInvoiceCount)

		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `
				INSERT INTO wallet_addresses (
					wallet_id, wallet_account_id, network, purpose, chain,
					derivation_index, derivation_path, address, script_pubkey, pubkey_hex, address_role, is_used
				) VALUES ($1,$2,$3,$4,'external',$5,$6,$7,$8,$9,'invoice',TRUE)
				RETURNING id
			`, walletID, accountID, in.Network, in.ScriptType, nextExtIdx, derived.Path, derived.Address, derived.ScriptPubKey, pubHex).Scan(&addrID)
			if err != nil {
				return InvoiceRecord{}, err
			}
			depositAddress = derived.Address
			assignedIdx = nextExtIdx
			nextExtIdx++
			break
		} else if err != nil {
			return InvoiceRecord{}, err
		}

		if existingInvoiceCount == 0 && !strings.EqualFold(existingRole, "invoice") {
			// Check if address already received funds before; if zero txs touched it, claim it safely for this invoice.
			var txOutCount int
			_ = tx.QueryRow(ctx, `SELECT COUNT(*) FROM transaction_outputs WHERE wallet_address_id = $1`, addrID).Scan(&txOutCount)
			if txOutCount == 0 {
				if _, err := tx.Exec(ctx, `UPDATE wallet_addresses SET address_role = 'invoice', is_used = TRUE WHERE id = $1`, addrID); err != nil {
					return InvoiceRecord{}, err
				}
				depositAddress = derived.Address
				assignedIdx = nextExtIdx
				nextExtIdx++
				break
			}
		}
		nextExtIdx++
	}

	// Keep lookahead gap addresses pre-populated for scanner matching
	if err := ensureAccountAddressRangeTx(ctx, tx, walletID, accountID, in.Network, in.ScriptType, accountXpub, "external", nextExtIdx, nextExtIdx+gapLimit); err != nil {
		return InvoiceRecord{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE wallet_accounts SET next_external_index = $2 WHERE id = $1`, accountID, nextExtIdx); err != nil {
		return InvoiceRecord{}, err
	}

	var snapshotID uuid.UUID
	err = tx.QueryRow(ctx, `
		INSERT INTO exchange_rate_snapshots (base_currency, quote_currency, rate_numeric, source, fetched_at, expires_at)
		VALUES ('BTC', $1, $2::numeric, $3, $4, $5)
		RETURNING id
	`, strings.ToUpper(in.RequestedCurrency), in.RateNumeric, in.RateSource, in.RateFetchedAt, in.ExpiresAt).Scan(&snapshotID)
	if err != nil {
		return InvoiceRecord{}, fmt.Errorf("insert exchange rate snapshot: %w", err)
	}

	var rec InvoiceRecord
	err = tx.QueryRow(ctx, `
		INSERT INTO invoices (
			public_id, merchant_id, wallet_id, wallet_account_id, wallet_address_id,
			exchange_rate_snapshot_id, network, external_id, description,
			requested_currency, requested_amount_numeric, required_sats, required_confirmations,
			deposit_address, script_type, status, success_url, cancel_url, metadata, expires_at
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::numeric,$12,$13,$14,$15,'pending',$16,$17,$18,$19
		)
		RETURNING id, created_at
	`, pubID, in.MerchantID, walletID, accountID, addrID, snapshotID,
		in.Network, strings.TrimSpace(in.ExternalID), strings.TrimSpace(in.Description),
		strings.ToUpper(in.RequestedCurrency), in.RequestedAmountStr, in.RequiredSats, in.RequiredConfirmations,
		depositAddress, in.ScriptType, strings.TrimSpace(in.SuccessURL), strings.TrimSpace(in.CancelURL), metaJSON, in.ExpiresAt,
	).Scan(&rec.ID, &rec.CreatedAt)
	if err != nil {
		return InvoiceRecord{}, fmt.Errorf("insert invoice: %w", err)
	}

	invoiceURL := strings.TrimRight(in.PublicBaseURL, "/") + "/checkout/" + pubID
	rec.PublicID = pubID
	rec.MerchantID = in.MerchantID
	rec.Network = in.Network
	rec.ExternalID = strings.TrimSpace(in.ExternalID)
	rec.Description = strings.TrimSpace(in.Description)
	rec.RequestedCurrency = strings.ToUpper(in.RequestedCurrency)
	rec.RequestedAmount = in.RequestedAmountStr
	rec.RequiredSats = in.RequiredSats
	rec.RequiredConfirmations = in.RequiredConfirmations
	rec.DepositAddress = depositAddress
	rec.PopulateDerivedAmounts()
	rec.ScriptType = in.ScriptType
	rec.DerivationIndex = assignedIdx
	rec.ExchangeRate = in.RateNumeric
	rec.ExchangeRateSource = in.RateSource
	rec.Status = "pending"
	rec.InvoiceURL = invoiceURL
	rec.CheckoutURL = invoiceURL
	rec.SuccessURL = strings.TrimSpace(in.SuccessURL)
	rec.CancelURL = strings.TrimSpace(in.CancelURL)
	rec.ExpiresAt = in.ExpiresAt

	if err := EnqueueWebhookEventTx(ctx, tx, in.MerchantID, in.Network, "invoice.created", pubID, map[string]any{
		"invoice_id":     pubID,
		"external_id":    rec.ExternalID,
		"status":         rec.Status,
		"btc_amount":     rec.BTCAmount,
		"required_sats":  rec.RequiredSats,
		"remaining_sats": rec.RemainingSats,
		"btc_address":    rec.DepositAddress,
		"qr":             rec.QR,
		"invoice_url":    rec.InvoiceURL,
		"checkout_url":   rec.CheckoutURL,
		"expires_at":     rec.ExpiresAt.UTC().Format(time.RFC3339),
	}); err != nil {
		return InvoiceRecord{}, err
	}

	_ = InsertAuditTx(ctx, tx, AuditLogInput{
		UserID:       &in.UserID,
		MerchantID:   &in.MerchantID,
		Network:      in.Network,
		ActorType:    in.ActorType,
		ActorID:      in.ActorID,
		Action:       "invoice.created",
		ResourceType: "invoice",
		ResourceID:   pubID,
		IPAddress:    in.IPAddress,
		UserAgent:    in.UserAgent,
		Metadata:     map[string]any{"required_sats": rec.RequiredSats, "address": rec.DepositAddress},
	})

	if err := tx.Commit(ctx); err != nil {
		return InvoiceRecord{}, err
	}
	return rec, nil
}

func (r *Repository) GetInvoiceByPublicID(ctx context.Context, merchantID *uuid.UUID, publicID, publicBaseURL string) (InvoiceRecord, error) {
	var rec InvoiceRecord
	var reqAmtStr string
	query := `
		SELECT i.id, i.public_id, i.merchant_id, i.network, i.external_id, i.description,
		       i.requested_currency, i.requested_amount_numeric::text, i.required_sats,
		       i.received_sats, i.confirmed_sats, i.required_confirmations,
		       i.deposit_address, i.script_type, wa.derivation_index,
		       COALESCE(er.rate_numeric::text, '1.00000000'), COALESCE(er.source, 'native'),
		       i.status, i.success_url, i.cancel_url, i.expires_at, i.paid_at, i.confirmed_at, i.created_at
		FROM invoices i
		JOIN wallet_addresses wa ON wa.id = i.wallet_address_id
		LEFT JOIN exchange_rate_snapshots er ON er.id = i.exchange_rate_snapshot_id
		WHERE i.public_id = $1
	`
	args := []any{publicID}
	if merchantID != nil {
		query += ` AND i.merchant_id = $2`
		args = append(args, *merchantID)
	}

	err := r.pool.QueryRow(ctx, query, args...).Scan(
		&rec.ID, &rec.PublicID, &rec.MerchantID, &rec.Network, &rec.ExternalID, &rec.Description,
		&rec.RequestedCurrency, &reqAmtStr, &rec.RequiredSats,
		&rec.ReceivedSats, &rec.ConfirmedSats, &rec.RequiredConfirmations,
		&rec.DepositAddress, &rec.ScriptType, &rec.DerivationIndex,
		&rec.ExchangeRate, &rec.ExchangeRateSource,
		&rec.Status, &rec.SuccessURL, &rec.CancelURL, &rec.ExpiresAt, &rec.PaidAt, &rec.ConfirmedAt, &rec.CreatedAt,
	)
	if err != nil {
		return InvoiceRecord{}, err
	}
	rec.RequestedAmount = strings.TrimRight(strings.TrimRight(reqAmtStr, "0"), ".")
	if rec.RequestedAmount == "" {
		rec.RequestedAmount = "0"
	}
	rec.PopulateDerivedAmounts()
	invoiceURL := strings.TrimRight(publicBaseURL, "/") + "/checkout/" + rec.PublicID
	rec.InvoiceURL = invoiceURL
	rec.CheckoutURL = invoiceURL

	rec.Payments = []InvoicePaymentRecord{}
	pRows, err := r.pool.Query(ctx, `
		SELECT id, txid, vout, amount_sats, confirmations, block_height, status, detected_at, confirmed_at
		FROM invoice_payments
		WHERE invoice_id = $1
		ORDER BY detected_at ASC
	`, rec.ID)
	if err == nil {
		defer pRows.Close()
		for pRows.Next() {
			var p InvoicePaymentRecord
			if pRows.Scan(&p.ID, &p.TxID, &p.Vout, &p.AmountSats, &p.Confirmations, &p.BlockHeight, &p.Status, &p.DetectedAt, &p.ConfirmedAt) == nil {
				rec.Payments = append(rec.Payments, p)
			}
		}
	}
	return rec, nil
}

func (r *Repository) GetPublicCheckoutView(ctx context.Context, publicID, publicBaseURL string) (PublicCheckoutView, error) {
	inv, err := r.GetInvoiceByPublicID(ctx, nil, publicID, publicBaseURL)
	if err != nil {
		return PublicCheckoutView{}, err
	}
	branding, err := r.GetMerchantBranding(ctx, inv.MerchantID)
	if err != nil {
		return PublicCheckoutView{}, err
	}
	return PublicCheckoutView{Invoice: inv, Branding: branding}, nil
}

func (r *Repository) listInvoicesQuery(ctx context.Context, merchantID uuid.UUID, walletID *uuid.UUID, network, statusFilter string, limit int) ([]InvoiceRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.pool.Query(ctx, `
		SELECT i.id, i.public_id, i.merchant_id, i.network, i.external_id, i.description,
		       i.requested_currency, i.requested_amount_numeric::text, i.required_sats,
		       i.received_sats, i.confirmed_sats, i.required_confirmations,
		       i.deposit_address, i.script_type, wa.derivation_index,
		       COALESCE(er.rate_numeric::text, '1.00000000'), COALESCE(er.source, 'native'),
		       i.status, i.success_url, i.cancel_url, i.expires_at, i.paid_at, i.confirmed_at, i.created_at
		FROM invoices i
		JOIN wallet_addresses wa ON wa.id = i.wallet_address_id
		LEFT JOIN exchange_rate_snapshots er ON er.id = i.exchange_rate_snapshot_id
		WHERE i.merchant_id = $1 AND i.network = $2
		  AND ($3::uuid IS NULL OR i.wallet_id = $3)
		  AND ($4 = '' OR i.status = $4)
		ORDER BY i.created_at DESC
		LIMIT $5
	`, merchantID, network, walletID, strings.TrimSpace(statusFilter), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []InvoiceRecord
	for rows.Next() {
		var rec InvoiceRecord
		var reqAmtStr string
		if err := rows.Scan(
			&rec.ID, &rec.PublicID, &rec.MerchantID, &rec.Network, &rec.ExternalID, &rec.Description,
			&rec.RequestedCurrency, &reqAmtStr, &rec.RequiredSats,
			&rec.ReceivedSats, &rec.ConfirmedSats, &rec.RequiredConfirmations,
			&rec.DepositAddress, &rec.ScriptType, &rec.DerivationIndex,
			&rec.ExchangeRate, &rec.ExchangeRateSource,
			&rec.Status, &rec.SuccessURL, &rec.CancelURL, &rec.ExpiresAt, &rec.PaidAt, &rec.ConfirmedAt, &rec.CreatedAt,
		); err != nil {
			return nil, err
		}
		rec.RequestedAmount = strings.TrimRight(strings.TrimRight(reqAmtStr, "0"), ".")
		rec.PopulateDerivedAmounts()
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *Repository) ListInvoices(ctx context.Context, merchantID uuid.UUID, network, statusFilter string, limit int) ([]InvoiceRecord, error) {
	return r.listInvoicesQuery(ctx, merchantID, nil, network, statusFilter, limit)
}

func (r *Repository) ListWalletInvoices(ctx context.Context, merchantID, walletID uuid.UUID, network, statusFilter string, limit int) ([]InvoiceRecord, error) {
	return r.listInvoicesQuery(ctx, merchantID, &walletID, network, statusFilter, limit)
}

type InvoiceStatusCounts struct {
	ActiveInvoices    int `json:"active_invoices"`
	CompletedInvoices int `json:"completed_invoices"`
	ExpiredFailed     int `json:"expired_failed_invoices"`
}

func (r *Repository) GetInvoiceCounts(ctx context.Context, merchantID uuid.UUID, network string) (InvoiceStatusCounts, error) {
	var c InvoiceStatusCounts
	err := r.pool.QueryRow(ctx, `
		SELECT
			COALESCE(COUNT(*) FILTER (WHERE status IN ('pending', 'detected', 'confirming')), 0),
			COALESCE(COUNT(*) FILTER (WHERE status IN ('confirmed', 'overpaid')), 0),
			COALESCE(COUNT(*) FILTER (WHERE status IN ('expired', 'failed', 'underpaid', 'late_payment')), 0)
		FROM invoices
		WHERE merchant_id = $1 AND network = $2
	`, merchantID, network).Scan(&c.ActiveInvoices, &c.CompletedInvoices, &c.ExpiredFailed)
	return c, err
}

func (r *Repository) GetWalletInvoiceCounts(ctx context.Context, merchantID, walletID uuid.UUID, network string) (InvoiceStatusCounts, error) {
	var c InvoiceStatusCounts
	err := r.pool.QueryRow(ctx, `
		SELECT
			COALESCE(COUNT(*) FILTER (WHERE status IN ('pending', 'detected', 'confirming')), 0),
			COALESCE(COUNT(*) FILTER (WHERE status IN ('confirmed', 'overpaid')), 0),
			COALESCE(COUNT(*) FILTER (WHERE status IN ('expired', 'failed', 'underpaid', 'late_payment')), 0)
		FROM invoices
		WHERE merchant_id = $1 AND wallet_id = $2 AND network = $3
	`, merchantID, walletID, network).Scan(&c.ActiveInvoices, &c.CompletedInvoices, &c.ExpiredFailed)
	return c, err
}

func (r *Repository) ExpireOverdueInvoices(ctx context.Context, network string) ([]string, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		SELECT id, public_id, merchant_id, received_sats
		FROM invoices
		WHERE network = $1
		  AND status IN ('pending', 'detected')
		  AND expires_at <= NOW()
		FOR UPDATE SKIP LOCKED
	`, network)
	if err != nil {
		return nil, err
	}
	type expiredTarget struct {
		id         uuid.UUID
		publicID   string
		merchantID uuid.UUID
		received   int64
	}
	var targets []expiredTarget
	for rows.Next() {
		var t expiredTarget
		if rows.Scan(&t.id, &t.publicID, &t.merchantID, &t.received) == nil {
			targets = append(targets, t)
		}
	}
	rows.Close()

	var expiredIDs []string
	for _, t := range targets {
		newStatus := "expired"
		eventType := "invoice.expired"
		if t.received > 0 {
			newStatus = "underpaid"
			eventType = "payment.underpaid"
		}
		if _, err := tx.Exec(ctx, `UPDATE invoices SET status = $2, updated_at = NOW() WHERE id = $1`, t.id, newStatus); err != nil {
			return nil, err
		}
		if err := EnqueueWebhookEventTx(ctx, tx, t.merchantID, network, eventType, t.publicID, map[string]any{
			"invoice_id":    t.publicID,
			"status":        newStatus,
			"received_sats": t.received,
		}); err != nil {
			return nil, err
		}
		expiredIDs = append(expiredIDs, t.publicID)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	for _, pid := range expiredIDs {
		_ = r.NotifyEvent(ctx, map[string]any{
			"event":      "invoice.updated",
			"network":    network,
			"invoice_id": pid,
			"timestamp":  time.Now().UTC().Format(time.RFC3339),
			"data":       map[string]any{"invoice_id": pid},
		})
	}
	return expiredIDs, nil
}
