package repository

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
)

type PlatformFeeSummary struct {
	ConfirmedSats       int64 `json:"confirmed_sats"`
	BroadcastSats       int64 `json:"broadcast_sats"`
	PendingSats         int64 `json:"pending_sats"`
	TotalCollectedSats  int64 `json:"total_collected_sats"`
	ConfirmedCount      int   `json:"confirmed_count"`
	BroadcastCount      int   `json:"broadcast_count"`
	PendingCount        int   `json:"pending_count"`
	TotalRecords        int   `json:"total_records"`
	NextDerivationIndex int   `json:"next_derivation_index"`
}

type PlatformFeeRecord struct {
	ID                   uuid.UUID  `json:"id"`
	Network              string     `json:"network"`
	WithdrawalID         uuid.UUID  `json:"withdrawal_id"`
	WithdrawalPublicID   string     `json:"withdrawal_public_id"`
	MerchantID           uuid.UUID  `json:"merchant_id"`
	MerchantName         string     `json:"merchant_name"`
	MerchantEmail        string     `json:"merchant_email"`
	FeeBPS               int        `json:"fee_bps"`
	WithdrawalAmountSats int64      `json:"withdrawal_amount_sats"`
	FeeSats              int64      `json:"fee_sats"`
	TreasuryAddress      string     `json:"treasury_address"`
	DerivationIndex      int        `json:"derivation_index"`
	TxID                 string     `json:"txid"`
	Status               string     `json:"status"`
	Confirmations        int        `json:"confirmations"`
	CreatedAt            time.Time  `json:"created_at"`
	BroadcastAt          *time.Time `json:"broadcast_at"`
	ConfirmedAt          *time.Time `json:"confirmed_at"`
}

func (r *Repository) GetPlatformFeeReport(ctx context.Context, network, statusFilter string, limit int) (PlatformFeeSummary, []PlatformFeeRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}

	var summary PlatformFeeSummary
	err := r.pool.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN status = 'confirmed' THEN fee_sats ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN status IN ('broadcast', 'confirming') THEN fee_sats ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN status = 'pending_signature' THEN fee_sats ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN status IN ('broadcast', 'confirming', 'confirmed') THEN fee_sats ELSE 0 END), 0)::bigint,
			COALESCE(COUNT(*) FILTER (WHERE status = 'confirmed'), 0),
			COALESCE(COUNT(*) FILTER (WHERE status IN ('broadcast', 'confirming')), 0),
			COALESCE(COUNT(*) FILTER (WHERE status = 'pending_signature'), 0),
			COALESCE(COUNT(*), 0)
		FROM platform_fee_records
		WHERE network = $1
	`, network).Scan(
		&summary.ConfirmedSats,
		&summary.BroadcastSats,
		&summary.PendingSats,
		&summary.TotalCollectedSats,
		&summary.ConfirmedCount,
		&summary.BroadcastCount,
		&summary.PendingCount,
		&summary.TotalRecords,
	)
	if err != nil {
		return PlatformFeeSummary{}, nil, err
	}

	_ = r.pool.QueryRow(ctx, `
		SELECT COALESCE(next_index, 0)
		FROM platform_treasury_state
		WHERE network = $1
	`, network).Scan(&summary.NextDerivationIndex)

	rows, err := r.pool.Query(ctx, `
		SELECT p.id, p.network, p.withdrawal_id, p.withdrawal_public_id, p.merchant_id,
		       COALESCE(m.name, ''), COALESCE(u.email, ''),
		       p.fee_bps, p.withdrawal_amount_sats, p.fee_sats, p.treasury_address, p.derivation_index,
		       p.txid, p.status, p.confirmations, p.created_at, p.broadcast_at, p.confirmed_at
		FROM platform_fee_records p
		LEFT JOIN merchants m ON m.id = p.merchant_id
		LEFT JOIN users u ON u.id = m.user_id
		WHERE p.network = $1
		  AND ($2 = '' OR p.status = $2)
		ORDER BY p.created_at DESC
		LIMIT $3
	`, network, strings.TrimSpace(statusFilter), limit)
	if err != nil {
		return PlatformFeeSummary{}, nil, err
	}
	defer rows.Close()

	records := make([]PlatformFeeRecord, 0)
	for rows.Next() {
		var rec PlatformFeeRecord
		if err := rows.Scan(
			&rec.ID, &rec.Network, &rec.WithdrawalID, &rec.WithdrawalPublicID, &rec.MerchantID,
			&rec.MerchantName, &rec.MerchantEmail,
			&rec.FeeBPS, &rec.WithdrawalAmountSats, &rec.FeeSats, &rec.TreasuryAddress, &rec.DerivationIndex,
			&rec.TxID, &rec.Status, &rec.Confirmations, &rec.CreatedAt, &rec.BroadcastAt, &rec.ConfirmedAt,
		); err != nil {
			return PlatformFeeSummary{}, nil, err
		}
		records = append(records, rec)
	}
	return summary, records, rows.Err()
}

type SolanaPlatformFeeSummary struct {
	ConfirmedLamports      int64 `json:"confirmed_lamports"`
	BroadcastLamports      int64 `json:"broadcast_lamports"`
	TotalCollectedLamports int64 `json:"total_collected_lamports"`
	ConfirmedCount         int   `json:"confirmed_count"`
	BroadcastCount         int   `json:"broadcast_count"`
	FailedCount            int   `json:"failed_count"`
	TotalRecords           int   `json:"total_records"`
}

type SolanaPlatformFeeRecord struct {
	ID                       uuid.UUID  `json:"id"`
	Network                  string     `json:"network"`
	WithdrawalPublicID       string     `json:"withdrawal_public_id"`
	MerchantID               uuid.UUID  `json:"merchant_id"`
	MerchantName             string     `json:"merchant_name"`
	MerchantEmail            string     `json:"merchant_email"`
	FeeBPS                   int        `json:"fee_bps"`
	WithdrawalAmountLamports int64      `json:"withdrawal_amount_lamports"`
	FeeLamports              int64      `json:"fee_lamports"`
	TreasuryAddress          string     `json:"treasury_address"`
	TxID                     string     `json:"tx_id"`
	Status                   string     `json:"status"`
	Slot                     int64      `json:"slot"`
	CreatedAt                time.Time  `json:"created_at"`
	BroadcastAt              *time.Time `json:"broadcast_at"`
	ConfirmedAt              *time.Time `json:"confirmed_at"`
}

type SolanaPlatformFeeInput struct {
	Network                  string
	WithdrawalPublicID       string
	MerchantID               uuid.UUID
	Asset                    string
	TokenMint                string
	FeeBPS                   int
	WithdrawalAmountLamports int64
	FeeLamports              int64
	TreasuryAddress          string
	TxID                     string
}

func (r *Repository) InsertSolanaPlatformFeeRecord(ctx context.Context, in SolanaPlatformFeeInput) error {
	asset := strings.ToUpper(strings.TrimSpace(in.Asset))
	if asset == "" {
		asset = "SOL"
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO solana_platform_fee_records (
			network_code, withdrawal_public_id, merchant_id, asset, token_mint, fee_bps,
			withdrawal_amount_lamports, fee_lamports, treasury_address, tx_id,
			status, broadcast_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'broadcast',NOW(),NOW())
		ON CONFLICT (withdrawal_public_id) DO NOTHING
	`, in.Network, in.WithdrawalPublicID, in.MerchantID, asset, strings.TrimSpace(in.TokenMint), in.FeeBPS,
		in.WithdrawalAmountLamports, in.FeeLamports, in.TreasuryAddress, in.TxID)
	return err
}

type EVMPlatformFeeInput struct {
	Chain               string
	Network             string
	WithdrawalPublicID  string
	MerchantID          uuid.UUID
	Asset               string
	FeeBPS              int
	WithdrawalAmountWei string
	FeeWei              string
	TreasuryAddress     string
	TxHash              string
	FeeTxHash           string
}

func (r *Repository) InsertEVMPlatformFeeRecord(ctx context.Context, in EVMPlatformFeeInput) error {
	chain := strings.ToLower(strings.TrimSpace(in.Chain))
	if chain == "" {
		chain = "hyperevm"
	}
	asset := strings.ToUpper(strings.TrimSpace(in.Asset))
	if asset == "" {
		asset = "HYPE"
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO evm_platform_fee_records (
			chain_code, network_code, withdrawal_public_id, merchant_id, asset, fee_bps,
			withdrawal_amount_wei, fee_wei, treasury_address, tx_hash, fee_tx_hash,
			status, broadcast_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7::numeric,$8::numeric,$9,$10,$11,'broadcast',NOW(),NOW())
		ON CONFLICT (withdrawal_public_id) DO NOTHING
	`, chain, in.Network, in.WithdrawalPublicID, in.MerchantID, asset, in.FeeBPS,
		in.WithdrawalAmountWei, in.FeeWei, in.TreasuryAddress, in.TxHash, in.FeeTxHash)
	return err
}

func (r *Repository) ListPendingSolanaPlatformFeeSigs(ctx context.Context, network string, limit int) ([]string, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := r.pool.Query(ctx, `
		SELECT tx_id FROM solana_platform_fee_records
		WHERE network_code = $1 AND status = 'broadcast' AND tx_id <> ''
		ORDER BY created_at ASC
		LIMIT $2
	`, network, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]string, 0)
	for rows.Next() {
		var sig string
		if rows.Scan(&sig) == nil && sig != "" {
			out = append(out, sig)
		}
	}
	return out, rows.Err()
}

func (r *Repository) UpdateSolanaPlatformFeeStatus(ctx context.Context, network, txID, status string, slot uint64) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE solana_platform_fee_records
		SET status = CASE
				WHEN status = 'finalized' THEN 'finalized'
				WHEN $3 = 'finalized' THEN 'finalized'
				WHEN $3 = 'confirmed' THEN 'confirmed'
				WHEN $3 = 'failed' AND status = 'broadcast' THEN 'failed'
				ELSE status
			END,
			slot = GREATEST(slot, $4),
			confirmed_at = CASE WHEN $3 IN ('confirmed', 'finalized') THEN COALESCE(confirmed_at, NOW()) ELSE confirmed_at END,
			updated_at = NOW()
		WHERE network_code = $1 AND tx_id = $2
	`, network, txID, status, int64(slot))
	return err
}

func (r *Repository) GetSolanaPlatformFeeReport(ctx context.Context, network, statusFilter string, limit int) (SolanaPlatformFeeSummary, []SolanaPlatformFeeRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}

	var summary SolanaPlatformFeeSummary
	err := r.pool.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN status IN ('confirmed', 'finalized') THEN fee_lamports ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN status = 'broadcast' THEN fee_lamports ELSE 0 END), 0)::bigint,
			COALESCE(SUM(CASE WHEN status IN ('broadcast', 'confirmed', 'finalized') THEN fee_lamports ELSE 0 END), 0)::bigint,
			COALESCE(COUNT(*) FILTER (WHERE status IN ('confirmed', 'finalized')), 0),
			COALESCE(COUNT(*) FILTER (WHERE status = 'broadcast'), 0),
			COALESCE(COUNT(*) FILTER (WHERE status = 'failed'), 0),
			COALESCE(COUNT(*), 0)
		FROM solana_platform_fee_records
		WHERE network_code = $1
	`, network).Scan(
		&summary.ConfirmedLamports,
		&summary.BroadcastLamports,
		&summary.TotalCollectedLamports,
		&summary.ConfirmedCount,
		&summary.BroadcastCount,
		&summary.FailedCount,
		&summary.TotalRecords,
	)
	if err != nil {
		return SolanaPlatformFeeSummary{}, nil, err
	}

	rows, err := r.pool.Query(ctx, `
		SELECT p.id, p.network_code, p.withdrawal_public_id, p.merchant_id,
		       COALESCE(m.name, ''), COALESCE(u.email, ''),
		       p.fee_bps, p.withdrawal_amount_lamports, p.fee_lamports, p.treasury_address,
		       p.tx_id, p.status, p.slot, p.created_at, p.broadcast_at, p.confirmed_at
		FROM solana_platform_fee_records p
		LEFT JOIN merchants m ON m.id = p.merchant_id
		LEFT JOIN users u ON u.id = m.user_id
		WHERE p.network_code = $1
		  AND ($2 = '' OR p.status = $2)
		ORDER BY p.created_at DESC
		LIMIT $3
	`, network, strings.TrimSpace(statusFilter), limit)
	if err != nil {
		return SolanaPlatformFeeSummary{}, nil, err
	}
	defer rows.Close()

	records := make([]SolanaPlatformFeeRecord, 0)
	for rows.Next() {
		var rec SolanaPlatformFeeRecord
		if err := rows.Scan(
			&rec.ID, &rec.Network, &rec.WithdrawalPublicID, &rec.MerchantID,
			&rec.MerchantName, &rec.MerchantEmail,
			&rec.FeeBPS, &rec.WithdrawalAmountLamports, &rec.FeeLamports, &rec.TreasuryAddress,
			&rec.TxID, &rec.Status, &rec.Slot, &rec.CreatedAt, &rec.BroadcastAt, &rec.ConfirmedAt,
		); err != nil {
			return SolanaPlatformFeeSummary{}, nil, err
		}
		records = append(records, rec)
	}
	return summary, records, rows.Err()
}
