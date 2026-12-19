package repository

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

type SolanaWalletRecord struct {
	ID                uuid.UUID  `json:"id"`
	UserID            uuid.UUID  `json:"user_id"`
	MerchantID        uuid.UUID  `json:"merchant_id"`
	WalletID          *uuid.UUID `json:"wallet_id,omitempty"`
	MasterFingerprint string     `json:"master_fingerprint,omitempty"`
	Network           string     `json:"network"`
	Label             string     `json:"label"`
	PublicAddress     string     `json:"public_address"`
	DerivationPath    string     `json:"derivation_path"`
	IsActive          bool       `json:"is_active"`
	LastCheckedSlot   uint64     `json:"last_checked_slot"`
	LastSignature     string     `json:"last_signature"`
	CreatedAt         time.Time  `json:"created_at"`
}

type PaymentInvoiceRecord struct {
	ID                    uuid.UUID      `json:"id"`
	PublicID              string         `json:"id_public"`
	MerchantID            uuid.UUID      `json:"merchant_id"`
	ExternalID            string         `json:"external_id"`
	Chain                 string         `json:"chain"`
	Network               string         `json:"network"`
	Asset                 string         `json:"asset"`
	TokenMint             string         `json:"token_mint,omitempty"`
	Decimals              int            `json:"decimals"`
	ExpectedAmountUnits   int64          `json:"expected_amount_units"`
	ReceivedAmountUnits   int64          `json:"received_amount_units"`
	ExpectedAmountDisplay string         `json:"expected_amount"`
	ReceivingAddress      string         `json:"receiving_address"`
	TxID                  string         `json:"tx_id,omitempty"`
	Status                string         `json:"status"`
	SettlementPolicy      string         `json:"settlement_policy"`
	Description           string         `json:"description,omitempty"`
	SuccessURL            string         `json:"success_url,omitempty"`
	CancelURL             string         `json:"cancel_url,omitempty"`
	Metadata              map[string]any `json:"metadata,omitempty"`
	ExpiresAt             time.Time      `json:"expires_at"`
	ConfirmedAt           *time.Time     `json:"confirmed_at,omitempty"`
	SettledAt             *time.Time     `json:"settled_at,omitempty"`
	CreatedAt             time.Time      `json:"created_at"`
}

type TrustedTokenRecord struct {
	Chain       string `json:"chain"`
	Network     string `json:"network"`
	Symbol      string `json:"symbol"`
	Name        string `json:"name"`
	MintAddress string `json:"mint_address"`
	ProgramID   string `json:"program_id"`
	Decimals    int    `json:"decimals"`
}

type TokenBalanceRecord struct {
	Chain          string    `json:"chain"`
	Network        string    `json:"network"`
	Asset          string    `json:"asset"`
	MintAddress    string    `json:"mint_address,omitempty"`
	Decimals       int       `json:"decimals"`
	ConfirmedUnits int64     `json:"confirmed_units"`
	FinalizedUnits int64     `json:"finalized_units"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (r *Repository) RegisterSolanaWallet(ctx context.Context, userID, merchantID uuid.UUID, walletID *uuid.UUID, masterFingerprint, network, label, pubAddr, derivPath string) (SolanaWalletRecord, error) {
	if label == "" {
		label = "Solana Wallet"
	}
	if derivPath == "" {
		derivPath = "m/44'/501'/0'/0'"
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return SolanaWalletRecord{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Ensure a wallet public address cannot be claimed by another merchant.
	var existingMerchant uuid.UUID
	err = tx.QueryRow(ctx, `SELECT merchant_id FROM solana_wallets WHERE network_code = $1 AND public_address = $2`, network, pubAddr).Scan(&existingMerchant)
	if err == nil && existingMerchant != merchantID {
		return SolanaWalletRecord{}, errors.New("solana address is already registered to another merchant")
	}

	var rec SolanaWalletRecord
	err = tx.QueryRow(ctx, `
		INSERT INTO solana_wallets (user_id, merchant_id, wallet_id, master_fingerprint, network_code, label, public_address, derivation_path, is_active, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,TRUE,NOW())
		ON CONFLICT (network_code, public_address) DO UPDATE SET
			wallet_id = COALESCE(EXCLUDED.wallet_id, solana_wallets.wallet_id),
			master_fingerprint = CASE WHEN EXCLUDED.master_fingerprint <> '' THEN EXCLUDED.master_fingerprint ELSE solana_wallets.master_fingerprint END,
			label = EXCLUDED.label,
			derivation_path = EXCLUDED.derivation_path,
			is_active = TRUE,
			updated_at = NOW()
		RETURNING id, user_id, merchant_id, wallet_id, master_fingerprint, network_code, label, public_address, derivation_path, is_active, last_checked_slot, last_signature, created_at
	`, userID, merchantID, walletID, masterFingerprint, network, label, pubAddr, derivPath).Scan(
		&rec.ID, &rec.UserID, &rec.MerchantID, &rec.WalletID, &rec.MasterFingerprint, &rec.Network, &rec.Label, &rec.PublicAddress,
		&rec.DerivationPath, &rec.IsActive, &rec.LastCheckedSlot, &rec.LastSignature, &rec.CreatedAt,
	)
	if err != nil {
		return SolanaWalletRecord{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return SolanaWalletRecord{}, err
	}
	return rec, nil
}

func (r *Repository) SyncActiveSolanaWalletForMaster(ctx context.Context, userID uuid.UUID, activeWalletID uuid.UUID, activeFingerprint string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var matchCount int
	err = tx.QueryRow(ctx, `
		SELECT COUNT(*) FROM solana_wallets
		WHERE user_id = $1 AND (
			wallet_id = $2 OR
			(wallet_id IS NULL AND master_fingerprint <> '' AND LOWER(master_fingerprint) = LOWER($3))
		)
	`, userID, activeWalletID, activeFingerprint).Scan(&matchCount)
	if err != nil {
		return err
	}
	if matchCount == 0 {
		// Preserve legacy unlinked Solana wallets untouched if no paired row exists yet.
		return tx.Commit(ctx)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE solana_wallets
		SET is_active = (
			wallet_id = $2 OR
			(wallet_id IS NULL AND master_fingerprint <> '' AND LOWER(master_fingerprint) = LOWER($3))
		),
		updated_at = NOW()
		WHERE user_id = $1
	`, userID, activeWalletID, activeFingerprint); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *Repository) ListSolanaWallets(ctx context.Context, userID uuid.UUID, network string) ([]SolanaWalletRecord, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, user_id, merchant_id, wallet_id, master_fingerprint, network_code, label, public_address, derivation_path, is_active, last_checked_slot, last_signature, created_at
		FROM solana_wallets
		WHERE user_id = $1 AND network_code = $2
		ORDER BY is_active DESC, created_at ASC
	`, userID, network)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SolanaWalletRecord, 0)
	for rows.Next() {
		var w SolanaWalletRecord
		if err := rows.Scan(&w.ID, &w.UserID, &w.MerchantID, &w.WalletID, &w.MasterFingerprint, &w.Network, &w.Label, &w.PublicAddress, &w.DerivationPath, &w.IsActive, &w.LastCheckedSlot, &w.LastSignature, &w.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (r *Repository) GetActiveSolanaWalletForMerchant(ctx context.Context, merchantID uuid.UUID, network string) (SolanaWalletRecord, error) {
	var w SolanaWalletRecord
	err := r.pool.QueryRow(ctx, `
		SELECT id, user_id, merchant_id, wallet_id, master_fingerprint, network_code, label, public_address, derivation_path, is_active, last_checked_slot, last_signature, created_at
		FROM solana_wallets
		WHERE merchant_id = $1 AND network_code = $2 AND is_active = TRUE
		ORDER BY updated_at DESC
		LIMIT 1
	`, merchantID, network).Scan(&w.ID, &w.UserID, &w.MerchantID, &w.WalletID, &w.MasterFingerprint, &w.Network, &w.Label, &w.PublicAddress, &w.DerivationPath, &w.IsActive, &w.LastCheckedSlot, &w.LastSignature, &w.CreatedAt)
	return w, err
}

func (r *Repository) GetTrustedToken(ctx context.Context, chain, network, symbol string) (TrustedTokenRecord, error) {
	var t TrustedTokenRecord
	err := r.pool.QueryRow(ctx, `
		SELECT chain_code, network_code, symbol, name, mint_address, program_id, decimals
		FROM token_registry
		WHERE chain_code = $1 AND network_code = $2 AND symbol = $3 AND is_trusted = TRUE AND is_enabled = TRUE
	`, chain, network, symbol).Scan(&t.Chain, &t.Network, &t.Symbol, &t.Name, &t.MintAddress, &t.ProgramID, &t.Decimals)
	return t, err
}

func (r *Repository) PersistChainProviderHealth(ctx context.Context, chain, network, name, kind, endpointLabel string, priority int, supportsWS bool, status string, score int, height int64, latencyMS int) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO chain_providers (chain_code, network_code, name, kind, endpoint_label, priority, supports_ws, last_status, last_score, last_height, last_latency_ms, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,NOW())
		ON CONFLICT (chain_code, network_code, name) DO UPDATE SET
			endpoint_label = EXCLUDED.endpoint_label,
			priority = EXCLUDED.priority,
			supports_ws = EXCLUDED.supports_ws,
			last_status = EXCLUDED.last_status,
			last_score = EXCLUDED.last_score,
			last_height = EXCLUDED.last_height,
			last_latency_ms = EXCLUDED.last_latency_ms,
			updated_at = NOW()
	`, chain, network, name, kind, endpointLabel, priority, supportsWS, status, score, height, latencyMS)
	return err
}

func (r *Repository) UpdateChainCheckpoint(ctx context.Context, chain, network string, slotOrHeight int64, cursor, activeProvider string, gap bool) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO chain_checkpoints (chain_code, network_code, last_slot_or_height, last_cursor, active_provider, reconciliation_gap, last_reconciled_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,NOW(),NOW())
		ON CONFLICT (chain_code, network_code) DO UPDATE SET
			last_slot_or_height = GREATEST(chain_checkpoints.last_slot_or_height, EXCLUDED.last_slot_or_height),
			last_cursor = CASE WHEN EXCLUDED.last_cursor <> '' THEN EXCLUDED.last_cursor ELSE chain_checkpoints.last_cursor END,
			active_provider = EXCLUDED.active_provider,
			reconciliation_gap = EXCLUDED.reconciliation_gap,
			last_reconciled_at = NOW(),
			updated_at = NOW()
	`, chain, network, slotOrHeight, cursor, activeProvider, gap)
	return err
}

func (r *Repository) ListActiveMultiChainInvoices(ctx context.Context, chain, network string, limit int) ([]PaymentInvoiceRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, public_id, merchant_id, external_id, chain_code, network_code, asset, token_mint, decimals,
		       expected_amount_units, received_amount_units, expected_amount_display, receiving_address, tx_id,
		       status, settlement_policy, description, expires_at, confirmed_at, settled_at, created_at
		FROM payment_invoices
		WHERE chain_code = $1 AND network_code = $2
		  AND status IN ('waiting_for_payment', 'payment_detected', 'pending_confirmation', 'underpaid')
		ORDER BY created_at ASC
		LIMIT $3
	`, chain, network, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PaymentInvoiceRecord
	for rows.Next() {
		var rec PaymentInvoiceRecord
		if err := rows.Scan(
			&rec.ID, &rec.PublicID, &rec.MerchantID, &rec.ExternalID, &rec.Chain, &rec.Network, &rec.Asset,
			&rec.TokenMint, &rec.Decimals, &rec.ExpectedAmountUnits, &rec.ReceivedAmountUnits,
			&rec.ExpectedAmountDisplay, &rec.ReceivingAddress, &rec.TxID, &rec.Status, &rec.SettlementPolicy,
			&rec.Description, &rec.ExpiresAt, &rec.ConfirmedAt, &rec.SettledAt, &rec.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *Repository) ListMerchantMultiChainInvoices(ctx context.Context, merchantID uuid.UUID, chain string, limit int) ([]PaymentInvoiceRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := `
		SELECT id, public_id, merchant_id, external_id, chain_code, network_code, asset, token_mint, decimals,
		       expected_amount_units, received_amount_units, expected_amount_display, receiving_address, tx_id,
		       status, settlement_policy, description, expires_at, confirmed_at, settled_at, created_at
		FROM payment_invoices
		WHERE merchant_id = $1`
	args := []any{merchantID}
	if chain != "" {
		query += ` AND chain_code = $2 ORDER BY created_at DESC LIMIT $3`
		args = append(args, chain, limit)
	} else {
		query += ` ORDER BY created_at DESC LIMIT $2`
		args = append(args, limit)
	}
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]PaymentInvoiceRecord, 0)
	for rows.Next() {
		var rec PaymentInvoiceRecord
		if err := rows.Scan(
			&rec.ID, &rec.PublicID, &rec.MerchantID, &rec.ExternalID, &rec.Chain, &rec.Network, &rec.Asset,
			&rec.TokenMint, &rec.Decimals, &rec.ExpectedAmountUnits, &rec.ReceivedAmountUnits,
			&rec.ExpectedAmountDisplay, &rec.ReceivingAddress, &rec.TxID, &rec.Status, &rec.SettlementPolicy,
			&rec.Description, &rec.ExpiresAt, &rec.ConfirmedAt, &rec.SettledAt, &rec.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

type CreateMultiChainInvoiceInput struct {
	MerchantID       uuid.UUID
	UserID           uuid.UUID
	ExternalID       string
	Chain            string
	Network          string
	Asset            string
	TokenMint        string
	Decimals         int
	ExpectedUnits    int64
	ExpectedDisplay  string
	ReceivingAddress string
	SettlementPolicy string
	Description      string
	SuccessURL       string
	CancelURL        string
	Metadata         map[string]any
	ExpiresAt        time.Time
}

func (r *Repository) CreateMultiChainInvoice(ctx context.Context, in CreateMultiChainInvoiceInput) (PaymentInvoiceRecord, error) {
	randBytes := make([]byte, 10)
	if _, err := rand.Read(randBytes); err != nil {
		return PaymentInvoiceRecord{}, err
	}
	prefix := "inv_sol_"
	if in.Chain == "bitcoin" {
		prefix = "inv_btc_"
	}
	pubID := prefix + hex.EncodeToString(randBytes)
	metaJSON := []byte("{}")
	if in.Metadata != nil {
		if b, err := json.Marshal(in.Metadata); err == nil {
			metaJSON = b
		}
	}
	if in.SettlementPolicy == "" {
		in.SettlementPolicy = "confirmed"
	}
	var rec PaymentInvoiceRecord
	err := r.pool.QueryRow(ctx, `
		INSERT INTO payment_invoices (
			public_id, merchant_id, user_id, external_id, chain_code, network_code, asset, token_mint, decimals,
			expected_amount_units, expected_amount_display, receiving_address, status, settlement_policy,
			description, success_url, cancel_url, metadata, expires_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,'waiting_for_payment',$13,$14,$15,$16,$17,$18)
		RETURNING id, public_id, merchant_id, external_id, chain_code, network_code, asset, token_mint, decimals,
		          expected_amount_units, received_amount_units, expected_amount_display, receiving_address, tx_id,
		          status, settlement_policy, description, expires_at, confirmed_at, settled_at, created_at
	`, pubID, in.MerchantID, in.UserID, in.ExternalID, in.Chain, in.Network, in.Asset, in.TokenMint, in.Decimals,
		in.ExpectedUnits, in.ExpectedDisplay, in.ReceivingAddress, in.SettlementPolicy,
		in.Description, in.SuccessURL, in.CancelURL, metaJSON, in.ExpiresAt,
	).Scan(
		&rec.ID, &rec.PublicID, &rec.MerchantID, &rec.ExternalID, &rec.Chain, &rec.Network, &rec.Asset,
		&rec.TokenMint, &rec.Decimals, &rec.ExpectedAmountUnits, &rec.ReceivedAmountUnits,
		&rec.ExpectedAmountDisplay, &rec.ReceivingAddress, &rec.TxID, &rec.Status, &rec.SettlementPolicy,
		&rec.Description, &rec.ExpiresAt, &rec.ConfirmedAt, &rec.SettledAt, &rec.CreatedAt,
	)
	if err != nil {
		return PaymentInvoiceRecord{}, err
	}
	return rec, nil
}

// RecordChainPaymentAtomic atomically & idempotently credits a verified on-chain payment
// (never trusting raw WebSocket hints), updates invoice status, and enqueues merchant webhooks.
func (r *Repository) RecordChainPaymentAtomic(
	ctx context.Context,
	inv PaymentInvoiceRecord,
	txID string,
	slotOrHeight uint64,
	amountUnits int64,
	commitment string,
	providerName string,
) (bool, string, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	idemKey := fmt.Sprintf("%s:%s:%s:%s:%s", inv.Chain, inv.Network, inv.PublicID, txID, commitment)
	tag, err := tx.Exec(ctx, `
		INSERT INTO chain_transaction_events (chain_code, network_code, tx_id, event_type, provider_name, slot_or_height, payload, idempotency_key, processed_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NOW())
		ON CONFLICT (idempotency_key) DO NOTHING
	`, inv.Chain, inv.Network, txID, commitment, providerName, int64(slotOrHeight), []byte(fmt.Sprintf(`{"amount_units":%d,"asset":%q}`, amountUnits, inv.Asset)), idemKey)
	if err != nil {
		return false, "", err
	}
	if tag.RowsAffected() == 0 {
		return false, inv.Status, nil
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO chain_transactions (chain_code, network_code, tx_id, asset, slot_or_height, commitment_or_status, confirmations, provider_name, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NOW())
		ON CONFLICT (chain_code, network_code, tx_id) DO UPDATE SET
			slot_or_height = GREATEST(chain_transactions.slot_or_height, EXCLUDED.slot_or_height),
			commitment_or_status = EXCLUDED.commitment_or_status,
			updated_at = NOW()
	`, inv.Chain, inv.Network, txID, inv.Asset, int64(slotOrHeight), commitment, 1, providerName)
	if err != nil {
		return false, "", err
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO payment_confirmations (invoice_id, chain_code, network_code, tx_id, slot_or_height, amount_units, commitment_status, verified_by_provider)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (invoice_id, tx_id, commitment_status) DO NOTHING
	`, inv.ID, inv.Chain, inv.Network, txID, int64(slotOrHeight), amountUnits, commitment, providerName)
	if err != nil {
		return false, "", err
	}

	newStatus := "pending_confirmation"
	isSettled := (commitment == "finalized") || (inv.SettlementPolicy == "confirmed" && commitment == "confirmed")
	if isSettled {
		if amountUnits < inv.ExpectedAmountUnits {
			newStatus = "underpaid"
		} else if amountUnits > inv.ExpectedAmountUnits {
			newStatus = "overpaid"
		} else {
			newStatus = "settled"
		}
	}

	_, err = tx.Exec(ctx, `
		UPDATE payment_invoices
		SET received_amount_units = GREATEST(received_amount_units, $2),
		    tx_id = $3,
		    status = $4,
		    confirmed_at = CASE WHEN $5 IN ('confirmed','finalized') THEN COALESCE(confirmed_at, NOW()) ELSE confirmed_at END,
		    settled_at = CASE WHEN $4 IN ('settled','overpaid') THEN COALESCE(settled_at, NOW()) ELSE settled_at END,
		    updated_at = NOW()
		WHERE id = $1
	`, inv.ID, amountUnits, txID, newStatus, commitment)
	if err != nil {
		return false, "", err
	}

	_ = EnqueueWebhookEventTx(ctx, tx, inv.MerchantID, inv.Network, "invoice."+newStatus, inv.PublicID, map[string]any{
		"invoice_id":    inv.PublicID,
		"external_id":   inv.ExternalID,
		"chain":         inv.Chain,
		"network":       inv.Network,
		"asset":         inv.Asset,
		"tx_id":         txID,
		"amount_units":  amountUnits,
		"expected_units": inv.ExpectedAmountUnits,
		"commitment":    commitment,
		"status":        newStatus,
	})

	if err := tx.Commit(ctx); err != nil {
		return false, "", err
	}
	return true, newStatus, nil
}

func (r *Repository) UpsertTokenBalance(ctx context.Context, merchantID, walletID uuid.UUID, chain, network, asset, mint string, decimals int, confirmedUnits, finalizedUnits int64) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO token_balances (merchant_id, wallet_id, chain_code, network_code, asset, mint_address, decimals, confirmed_units, finalized_units, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NOW())
		ON CONFLICT (wallet_id, chain_code, network_code, asset) DO UPDATE SET
			confirmed_units = EXCLUDED.confirmed_units,
			finalized_units = EXCLUDED.finalized_units,
			updated_at = NOW()
	`, merchantID, walletID, chain, network, asset, mint, decimals, confirmedUnits, finalizedUnits)
	return err
}

func (r *Repository) ListMerchantTokenBalances(ctx context.Context, merchantID uuid.UUID) ([]TokenBalanceRecord, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT chain_code, network_code, asset, mint_address, decimals, confirmed_units, finalized_units, updated_at
		FROM token_balances
		WHERE merchant_id = $1
		ORDER BY chain_code ASC, asset ASC
	`, merchantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TokenBalanceRecord, 0)
	for rows.Next() {
		var b TokenBalanceRecord
		if err := rows.Scan(&b.Chain, &b.Network, &b.Asset, &b.MintAddress, &b.Decimals, &b.ConfirmedUnits, &b.FinalizedUnits, &b.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
