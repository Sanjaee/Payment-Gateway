package repository

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"btc-gateway/api/internal/evm"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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
	ReferencePubkey       string         `json:"reference_pubkey,omitempty"`
	BaselineSlot          uint64         `json:"baseline_slot,omitempty"`
	BaselineSignature     string         `json:"baseline_signature,omitempty"`
	TxID                  string         `json:"tx_id,omitempty"`
	Status                string         `json:"status"`
	SettlementPolicy      string         `json:"settlement_policy"`
	Description           string         `json:"description,omitempty"`
	SuccessURL            string         `json:"success_url,omitempty"`
	CancelURL             string         `json:"cancel_url,omitempty"`
	QR                    string         `json:"qr,omitempty"`
	InvoiceURL            string         `json:"invoice_url,omitempty"`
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
	if _, err := tx.Exec(ctx, `
		INSERT INTO token_balances (merchant_id, wallet_id, chain_code, network_code, asset, mint_address, decimals, confirmed_units, finalized_units)
		VALUES ($1, $2, 'solana', $3, 'SOL', '', 9, 0, 0)
		ON CONFLICT (wallet_id, chain_code, network_code, asset) DO NOTHING
	`, merchantID, rec.ID, network); err != nil {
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

func (r *Repository) ListAllActiveSolanaWallets(ctx context.Context, network string, limit int) ([]SolanaWalletRecord, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, user_id, merchant_id, wallet_id, master_fingerprint, network_code, label, public_address, derivation_path, is_active, last_checked_slot, last_signature, created_at
		FROM solana_wallets
		WHERE network_code = $1 AND is_active = TRUE
		ORDER BY updated_at DESC
		LIMIT $2
	`, network, limit)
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

func (r *Repository) UpsertSolanaTokenBalance(ctx context.Context, merchantID, solWalletID uuid.UUID, network, asset, mint string, decimals int, confirmedUnits int64) (existed bool, prevUnits int64, err error) {
	if confirmedUnits < 0 {
		confirmedUnits = 0
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return false, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	err = tx.QueryRow(ctx, `
		SELECT confirmed_units
		FROM token_balances
		WHERE wallet_id = $1 AND chain_code = 'solana' AND network_code = $2 AND asset = $3
		FOR UPDATE
	`, solWalletID, network, asset).Scan(&prevUnits)
	if errors.Is(err, pgx.ErrNoRows) {
		if _, insErr := tx.Exec(ctx, `
			INSERT INTO token_balances (merchant_id, wallet_id, chain_code, network_code, asset, mint_address, decimals, confirmed_units, finalized_units, updated_at)
			VALUES ($1, $2, 'solana', $3, $4, $5, $6, $7, 0, NOW())
			ON CONFLICT (wallet_id, chain_code, network_code, asset) DO NOTHING
		`, merchantID, solWalletID, network, asset, mint, decimals, confirmedUnits); insErr != nil {
			return false, 0, insErr
		}
		if cErr := tx.Commit(ctx); cErr != nil {
			return false, 0, cErr
		}
		return false, 0, nil
	}
	if err != nil {
		return false, 0, err
	}
	if prevUnits != confirmedUnits {
		if _, updErr := tx.Exec(ctx, `
			UPDATE token_balances
			SET confirmed_units = $4, mint_address = $5, decimals = $6, updated_at = NOW()
			WHERE wallet_id = $1 AND chain_code = 'solana' AND network_code = $2 AND asset = $3
		`, solWalletID, network, asset, confirmedUnits, mint, decimals); updErr != nil {
			return false, 0, updErr
		}
	}
	if cErr := tx.Commit(ctx); cErr != nil {
		return false, 0, cErr
	}
	return true, prevUnits, nil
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

type ChainCheckpoint struct {
	Chain             string
	Network           string
	LastSlotOrHeight  int64
	LastCursor        string
	ActiveProvider    string
	ReconciliationGap bool
}

func (r *Repository) GetChainCheckpoint(ctx context.Context, chain, network string) (ChainCheckpoint, error) {
	var cp ChainCheckpoint
	cp.Chain = chain
	cp.Network = network
	err := r.pool.QueryRow(ctx, `
		SELECT last_slot_or_height, last_cursor, active_provider, reconciliation_gap
		FROM chain_checkpoints
		WHERE chain_code = $1 AND network_code = $2
	`, chain, network).Scan(&cp.LastSlotOrHeight, &cp.LastCursor, &cp.ActiveProvider, &cp.ReconciliationGap)
	return cp, err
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
		       expected_amount_units, received_amount_units, expected_amount_display, receiving_address,
		       reference_pubkey, baseline_slot, baseline_signature, tx_id,
		       status, settlement_policy, description, expires_at, confirmed_at, settled_at, created_at
		FROM payment_invoices
		WHERE chain_code = $1 AND network_code = $2
		  AND status IN ('waiting_for_payment', 'payment_detected', 'pending_confirmation', 'underpaid')
		  AND (status NOT IN ('created', 'waiting_for_payment') OR expires_at >= NOW())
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
			&rec.ExpectedAmountDisplay, &rec.ReceivingAddress,
			&rec.ReferencePubkey, &rec.BaselineSlot, &rec.BaselineSignature, &rec.TxID, &rec.Status, &rec.SettlementPolicy,
			&rec.Description, &rec.ExpiresAt, &rec.ConfirmedAt, &rec.SettledAt, &rec.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *Repository) ExpireStaleMultiChainInvoices(ctx context.Context, chain, network string) (int64, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE payment_invoices
		SET status = 'expired', updated_at = NOW()
		WHERE chain_code = $1 AND network_code = $2
		  AND status IN ('created', 'waiting_for_payment')
		  AND expires_at < NOW()
	`, chain, network)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func (r *Repository) IsChainTxClaimedByOtherInvoice(ctx context.Context, chain, network, txID string, invoiceID uuid.UUID) (bool, error) {
	var claimedBy uuid.UUID
	err := r.pool.QueryRow(ctx, `
		SELECT invoice_id
		FROM payment_invoice_tx_claims
		WHERE chain_code = $1 AND network_code = $2 AND tx_id = $3
	`, chain, network, txID).Scan(&claimedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return claimedBy != invoiceID, nil
}

func (r *Repository) ListMerchantMultiChainInvoices(ctx context.Context, merchantID uuid.UUID, chain string, limit int) ([]PaymentInvoiceRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := `
		SELECT id, public_id, merchant_id, external_id, chain_code, network_code, asset, token_mint, decimals,
		       expected_amount_units, received_amount_units, expected_amount_display, receiving_address,
		       reference_pubkey, baseline_slot, baseline_signature, tx_id,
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
			&rec.ExpectedAmountDisplay, &rec.ReceivingAddress,
			&rec.ReferencePubkey, &rec.BaselineSlot, &rec.BaselineSignature, &rec.TxID, &rec.Status, &rec.SettlementPolicy,
			&rec.Description, &rec.ExpiresAt, &rec.ConfirmedAt, &rec.SettledAt, &rec.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

type CreateMultiChainInvoiceInput struct {
	MerchantID        uuid.UUID
	UserID            uuid.UUID
	ExternalID        string
	Chain             string
	Network           string
	Asset             string
	TokenMint         string
	Decimals          int
	ExpectedUnits     int64
	ExpectedDisplay   string
	ReceivingAddress  string
	ReferencePubkey   string
	BaselineSlot      uint64
	BaselineSignature string
	SettlementPolicy  string
	Description       string
	SuccessURL        string
	CancelURL         string
	Metadata          map[string]any
	ExpiresAt         time.Time
}

func formatDecimalUnits(units int64, decimals int) string {
	if decimals <= 0 {
		return fmt.Sprintf("%d", units)
	}
	neg := units < 0
	if neg {
		units = -units
	}
	scale := int64(1)
	for i := 0; i < decimals; i++ {
		scale *= 10
	}
	whole := units / scale
	frac := units % scale
	if neg {
		return fmt.Sprintf("-%d.%0*d", whole, decimals, frac)
	}
	return fmt.Sprintf("%d.%0*d", whole, decimals, frac)
}

func (r *Repository) CreateMultiChainInvoice(ctx context.Context, in CreateMultiChainInvoiceInput) (PaymentInvoiceRecord, error) {
	randBytes := make([]byte, 10)
	if _, err := rand.Read(randBytes); err != nil {
		return PaymentInvoiceRecord{}, err
	}
	prefix := "inv_sol_"
	if in.Chain == "bitcoin" {
		prefix = "inv_btc_"
	} else if in.Chain == "hyperevm" {
		prefix = "inv_hype_"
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

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return PaymentInvoiceRecord{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Serialize concurrent invoice creation on the same (receiving_address, asset)
	// so manual copy-paste fallback amounts remain unique across active invoices.
	lockKey := in.Chain + ":" + in.Network + ":" + in.ReceivingAddress + ":" + in.Asset
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, lockKey); err != nil {
		return PaymentInvoiceRecord{}, err
	}

	rows, err := tx.Query(ctx, `
		SELECT expected_amount_units
		FROM payment_invoices
		WHERE chain_code = $1 AND network_code = $2
		  AND receiving_address = $3 AND asset = $4
		  AND status IN ('created', 'waiting_for_payment', 'payment_detected', 'pending_confirmation', 'underpaid')
		  AND expires_at > NOW()
	`, in.Chain, in.Network, in.ReceivingAddress, in.Asset)
	if err != nil {
		return PaymentInvoiceRecord{}, err
	}
	taken := make(map[int64]struct{})
	for rows.Next() {
		var u int64
		if sErr := rows.Scan(&u); sErr == nil {
			taken[u] = struct{}{}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return PaymentInvoiceRecord{}, err
	}
	if _, exists := taken[in.ExpectedUnits]; exists {
		for bump := int64(1); bump <= 1000; bump++ {
			cand := in.ExpectedUnits + bump
			if _, ok := taken[cand]; !ok {
				in.ExpectedUnits = cand
				in.ExpectedDisplay = formatDecimalUnits(cand, in.Decimals)
				break
			}
		}
	}

	var rec PaymentInvoiceRecord
	err = tx.QueryRow(ctx, `
		INSERT INTO payment_invoices (
			public_id, merchant_id, user_id, external_id, chain_code, network_code, asset, token_mint, decimals,
			expected_amount_units, expected_amount_display, receiving_address,
			reference_pubkey, baseline_slot, baseline_signature, status, settlement_policy,
			description, success_url, cancel_url, metadata, expires_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,'waiting_for_payment',$16,$17,$18,$19,$20,$21)
		RETURNING id, public_id, merchant_id, external_id, chain_code, network_code, asset, token_mint, decimals,
		          expected_amount_units, received_amount_units, expected_amount_display, receiving_address,
		          reference_pubkey, baseline_slot, baseline_signature, tx_id,
		          status, settlement_policy, description, expires_at, confirmed_at, settled_at, created_at
	`, pubID, in.MerchantID, in.UserID, in.ExternalID, in.Chain, in.Network, in.Asset, in.TokenMint, in.Decimals,
		in.ExpectedUnits, in.ExpectedDisplay, in.ReceivingAddress,
		in.ReferencePubkey, int64(in.BaselineSlot), in.BaselineSignature, in.SettlementPolicy,
		in.Description, in.SuccessURL, in.CancelURL, metaJSON, in.ExpiresAt,
	).Scan(
		&rec.ID, &rec.PublicID, &rec.MerchantID, &rec.ExternalID, &rec.Chain, &rec.Network, &rec.Asset,
		&rec.TokenMint, &rec.Decimals, &rec.ExpectedAmountUnits, &rec.ReceivedAmountUnits,
		&rec.ExpectedAmountDisplay, &rec.ReceivingAddress,
		&rec.ReferencePubkey, &rec.BaselineSlot, &rec.BaselineSignature, &rec.TxID, &rec.Status, &rec.SettlementPolicy,
		&rec.Description, &rec.ExpiresAt, &rec.ConfirmedAt, &rec.SettledAt, &rec.CreatedAt,
	)
	if err != nil {
		return PaymentInvoiceRecord{}, err
	}
	if err := tx.Commit(ctx); err != nil {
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

	// Lock the target invoice row and verify it is not already terminally settled with a different tx.
	var currentStatus, currentTxID string
	if err := tx.QueryRow(ctx, `
		SELECT status, tx_id FROM payment_invoices WHERE id = $1 FOR UPDATE
	`, inv.ID).Scan(&currentStatus, &currentTxID); err != nil {
		return false, "", err
	}
	switch currentStatus {
	case "settled", "overpaid", "expired", "cancelled", "failed":
		if currentTxID != txID {
			return false, currentStatus, nil
		}
	}

	// Hard DB-level exclusive claim: one on-chain tx signature can NEVER credit more than one invoice.
	if _, err := tx.Exec(ctx, `
		INSERT INTO payment_invoice_tx_claims (chain_code, network_code, tx_id, invoice_id)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (chain_code, network_code, tx_id) DO NOTHING
	`, inv.Chain, inv.Network, txID, inv.ID); err != nil {
		return false, "", err
	}
	var claimedInvoiceID uuid.UUID
	if err := tx.QueryRow(ctx, `
		SELECT invoice_id FROM payment_invoice_tx_claims
		WHERE chain_code = $1 AND network_code = $2 AND tx_id = $3
	`, inv.Chain, inv.Network, txID).Scan(&claimedInvoiceID); err != nil {
		return false, "", err
	}
	if claimedInvoiceID != inv.ID {
		return false, currentStatus, nil
	}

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

// BuildPaymentURI builds a chain-appropriate payment URI (Solana Pay or EIP-681 HyperEVM).
func BuildPaymentURI(chain, network, address, asset, amountDisplay, tokenMint string, reference ...string) string {
	if strings.EqualFold(strings.TrimSpace(chain), "hyperevm") {
		return evm.BuildHyperEVMPayURI(address, network, amountDisplay)
	}
	return BuildSolanaPayURI(address, asset, amountDisplay, tokenMint, reference...)
}

// BuildSolanaPayURI constructs a standard Solana Pay URI for native SOL or SPL tokens (e.g. USDC),
// optionally including a unique reference public key for deterministic invoice attribution.
func BuildSolanaPayURI(address, asset, amountDisplay, tokenMint string, reference ...string) string {
	addr := strings.TrimSpace(address)
	if addr == "" {
		return ""
	}
	q := url.Values{}
	if strings.TrimSpace(amountDisplay) != "" {
		q.Set("amount", strings.TrimSpace(amountDisplay))
	}
	if !strings.EqualFold(strings.TrimSpace(asset), "SOL") && strings.TrimSpace(tokenMint) != "" {
		q.Set("spl-token", strings.TrimSpace(tokenMint))
	}
	if len(reference) > 0 && strings.TrimSpace(reference[0]) != "" {
		q.Set("reference", strings.TrimSpace(reference[0]))
	}
	if encoded := q.Encode(); encoded != "" {
		return "solana:" + addr + "?" + encoded
	}
	return "solana:" + addr
}

type MultiChainCheckoutView struct {
	Invoice    PaymentInvoiceRecord
	Branding   MerchantBrandingRecord
	QR         string
	InvoiceURL string
}

func (r *Repository) GetMultiChainInvoiceByPublicID(ctx context.Context, merchantID *uuid.UUID, publicID string) (PaymentInvoiceRecord, error) {
	query := `
		SELECT id, public_id, merchant_id, external_id, chain_code, network_code, asset, token_mint, decimals,
		       expected_amount_units, received_amount_units, expected_amount_display, receiving_address,
		       reference_pubkey, baseline_slot, baseline_signature, tx_id,
		       CASE
		           WHEN status IN ('created','waiting_for_payment') AND expires_at < NOW() THEN 'expired'
		           ELSE status
		       END AS status,
		       settlement_policy, description, success_url, cancel_url, expires_at, confirmed_at, settled_at, created_at
		FROM payment_invoices
		WHERE public_id = $1`
	args := []any{strings.TrimSpace(publicID)}
	if merchantID != nil {
		query += ` AND merchant_id = $2`
		args = append(args, *merchantID)
	}
	var rec PaymentInvoiceRecord
	err := r.pool.QueryRow(ctx, query, args...).Scan(
		&rec.ID, &rec.PublicID, &rec.MerchantID, &rec.ExternalID, &rec.Chain, &rec.Network, &rec.Asset,
		&rec.TokenMint, &rec.Decimals, &rec.ExpectedAmountUnits, &rec.ReceivedAmountUnits,
		&rec.ExpectedAmountDisplay, &rec.ReceivingAddress,
		&rec.ReferencePubkey, &rec.BaselineSlot, &rec.BaselineSignature, &rec.TxID, &rec.Status, &rec.SettlementPolicy,
		&rec.Description, &rec.SuccessURL, &rec.CancelURL, &rec.ExpiresAt, &rec.ConfirmedAt, &rec.SettledAt, &rec.CreatedAt,
	)
	if err != nil {
		return PaymentInvoiceRecord{}, err
	}
	return rec, nil
}

func (r *Repository) GetMultiChainPublicCheckoutView(ctx context.Context, publicID, publicBaseURL string) (MultiChainCheckoutView, error) {
	inv, err := r.GetMultiChainInvoiceByPublicID(ctx, nil, publicID)
	if err != nil {
		return MultiChainCheckoutView{}, err
	}
	branding, err := r.GetMerchantBranding(ctx, inv.MerchantID)
	if err != nil {
		return MultiChainCheckoutView{}, err
	}
	if strings.TrimSpace(branding.PrimaryColor) == "" {
		branding.PrimaryColor = "#0F172A"
	}
	if strings.TrimSpace(branding.AccentColor) == "" {
		branding.AccentColor = "#F7931A"
	}
	qr := BuildPaymentURI(inv.Chain, inv.Network, inv.ReceivingAddress, inv.Asset, inv.ExpectedAmountDisplay, inv.TokenMint, inv.ReferencePubkey)
	invURL := strings.TrimRight(strings.TrimSpace(publicBaseURL), "/") + "/checkout/" + inv.PublicID
	inv.QR = qr
	inv.InvoiceURL = invURL
	return MultiChainCheckoutView{
		Invoice:    inv,
		Branding:   branding,
		QR:         qr,
		InvoiceURL: invURL,
	}, nil
}

type ChainTransactionItem struct {
	ID            string    `json:"id"`
	Chain         string    `json:"chain"`
	Network       string    `json:"network"`
	Asset         string    `json:"asset"`
	TokenMint     string    `json:"token_mint,omitempty"`
	Decimals      int       `json:"decimals"`
	Direction     string    `json:"direction"`
	TxID          string    `json:"txid"`
	AmountUnits   int64     `json:"amount_units"`
	AmountDisplay string    `json:"amount_display"`
	Address       string    `json:"address"`
	SenderAddress string    `json:"sender_address,omitempty"`
	InvoiceID     string    `json:"invoice_id"`
	Status        string    `json:"status"`
	SlotOrHeight  int64     `json:"slot_or_height"`
	Confirmations int       `json:"confirmations"`
	ProviderName  string    `json:"provider_name,omitempty"`
	Timestamp     time.Time `json:"timestamp"`
}

type SolanaWalletTxInput struct {
	MerchantID          uuid.UUID
	WalletID            uuid.UUID
	Network             string
	TxID                string
	Asset               string
	TokenMint           string
	Decimals            int
	Direction           string
	AmountUnits         int64
	AmountDisplay       string
	Address             string
	CounterpartyAddress string
	InvoicePublicID     string
	Status              string
	Slot                uint64
	FeeLamports         uint64
	ProviderName        string
	BlockTime           time.Time
}

func (r *Repository) UpsertSolanaWalletTransaction(ctx context.Context, in SolanaWalletTxInput) error {
	if in.BlockTime.IsZero() {
		in.BlockTime = time.Now().UTC()
	}
	if in.Status == "" {
		in.Status = "confirmed"
	}
	if in.Decimals <= 0 {
		in.Decimals = 9
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO solana_wallet_transactions (
			merchant_id, wallet_id, network_code, tx_id, asset, token_mint, decimals,
			direction, amount_units, amount_display, address, counterparty_address,
			invoice_public_id, status, slot, fee_lamports, provider_name, block_time, updated_at
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,NOW()
		)
		ON CONFLICT (network_code, wallet_id, tx_id, asset) DO UPDATE SET
			amount_units = EXCLUDED.amount_units,
			amount_display = EXCLUDED.amount_display,
			address = CASE WHEN EXCLUDED.address <> '' THEN EXCLUDED.address ELSE solana_wallet_transactions.address END,
			counterparty_address = CASE WHEN EXCLUDED.counterparty_address <> '' THEN EXCLUDED.counterparty_address ELSE solana_wallet_transactions.counterparty_address END,
			invoice_public_id = CASE WHEN solana_wallet_transactions.invoice_public_id <> '' THEN solana_wallet_transactions.invoice_public_id ELSE EXCLUDED.invoice_public_id END,
			status = CASE
				WHEN solana_wallet_transactions.status = 'finalized' THEN 'finalized'
				WHEN EXCLUDED.status = 'finalized' THEN 'finalized'
				WHEN EXCLUDED.status = 'confirmed' THEN 'confirmed'
				ELSE solana_wallet_transactions.status
			END,
			slot = GREATEST(solana_wallet_transactions.slot, EXCLUDED.slot),
			fee_lamports = GREATEST(solana_wallet_transactions.fee_lamports, EXCLUDED.fee_lamports),
			provider_name = CASE WHEN EXCLUDED.provider_name <> '' THEN EXCLUDED.provider_name ELSE solana_wallet_transactions.provider_name END,
			block_time = CASE WHEN EXCLUDED.slot > 0 THEN EXCLUDED.block_time ELSE solana_wallet_transactions.block_time END,
			updated_at = NOW()
	`, in.MerchantID, in.WalletID, in.Network, in.TxID, in.Asset, in.TokenMint, in.Decimals,
		in.Direction, in.AmountUnits, in.AmountDisplay, in.Address, in.CounterpartyAddress,
		in.InvoicePublicID, in.Status, int64(in.Slot), int64(in.FeeLamports), in.ProviderName, in.BlockTime)
	return err
}

func (r *Repository) UpdateSolanaWalletCursor(ctx context.Context, solWalletID uuid.UUID, slot uint64, lastSig string) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE solana_wallets
		SET last_checked_slot = GREATEST(last_checked_slot, $2),
		    last_signature = CASE WHEN $3 <> '' THEN $3 ELSE last_signature END,
		    updated_at = NOW()
		WHERE id = $1
	`, solWalletID, int64(slot), lastSig)
	return err
}

func (r *Repository) ListMerchantChainTransactions(ctx context.Context, merchantID uuid.UUID, chain string, limit int) ([]ChainTransactionItem, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	normChain := strings.ToLower(strings.TrimSpace(chain))
	query := `
		SELECT id, chain, network, asset, token_mint, decimals, direction, txid,
		       amount_units, amount_display, address, sender_address, invoice_id,
		       status, slot_or_height, confirmations, provider_name, ts
		FROM (
			SELECT swt.id::text AS id,
			       'solana'::text AS chain,
			       swt.network_code AS network,
			       swt.asset,
			       swt.token_mint,
			       swt.decimals,
			       swt.direction,
			       swt.tx_id AS txid,
			       swt.amount_units,
			       swt.amount_display,
			       swt.address,
			       swt.counterparty_address AS sender_address,
			       swt.invoice_public_id AS invoice_id,
			       swt.status,
			       swt.slot AS slot_or_height,
			       CASE WHEN swt.status IN ('confirmed', 'finalized') THEN 1 ELSE 0 END AS confirmations,
			       swt.provider_name,
			       swt.block_time AS ts
			FROM solana_wallet_transactions swt
			WHERE swt.merchant_id = $1

			UNION ALL

			SELECT pi.id::text AS id,
			       pi.chain_code AS chain,
			       pi.network_code AS network,
			       pi.asset,
			       pi.token_mint,
			       pi.decimals,
			       'incoming'::text AS direction,
			       pi.tx_id AS txid,
			       pi.received_amount_units AS amount_units,
			       pi.expected_amount_display AS amount_display,
			       pi.receiving_address AS address,
			       ''::text AS sender_address,
			       pi.public_id AS invoice_id,
			       COALESCE(ct.commitment_or_status, pi.status) AS status,
			       COALESCE(ct.slot_or_height, 0) AS slot_or_height,
			       COALESCE(ct.confirmations, 0) AS confirmations,
			       COALESCE(ct.provider_name, '') AS provider_name,
			       COALESCE(pi.settled_at, pi.confirmed_at, pi.updated_at) AS ts
			FROM payment_invoices pi
			LEFT JOIN chain_transactions ct
			  ON ct.chain_code = pi.chain_code
			 AND ct.network_code = pi.network_code
			 AND ct.tx_id = pi.tx_id
			WHERE pi.merchant_id = $1
			  AND pi.tx_id <> ''
			  AND NOT (
			      pi.chain_code = 'solana' AND EXISTS (
			          SELECT 1 FROM solana_wallet_transactions swt2
			          WHERE swt2.merchant_id = pi.merchant_id
			            AND swt2.network_code = pi.network_code
			            AND swt2.tx_id = pi.tx_id
			            AND swt2.asset = pi.asset
			      )
			  )
		) combined`
	args := []any{merchantID}
	if normChain != "" {
		query += ` WHERE combined.chain = $2 ORDER BY combined.ts DESC LIMIT $3`
		args = append(args, normChain, limit)
	} else {
		query += ` ORDER BY combined.ts DESC LIMIT $2`
		args = append(args, limit)
	}
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ChainTransactionItem, 0)
	for rows.Next() {
		var item ChainTransactionItem
		if err := rows.Scan(
			&item.ID, &item.Chain, &item.Network, &item.Asset, &item.TokenMint, &item.Decimals,
			&item.Direction, &item.TxID, &item.AmountUnits, &item.AmountDisplay, &item.Address,
			&item.SenderAddress, &item.InvoiceID, &item.Status, &item.SlotOrHeight, &item.Confirmations,
			&item.ProviderName, &item.Timestamp,
		); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}
