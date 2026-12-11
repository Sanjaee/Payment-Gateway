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
