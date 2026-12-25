package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"btc-gateway/api/internal/address"
	"btc-gateway/api/internal/security"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type SelectedUTXORef struct {
	TxID            string `json:"txid"`
	Vout            int    `json:"vout"`
	AmountSats      int64  `json:"amount_sats"`
	Address         string `json:"address"`
	Purpose         string `json:"purpose"` // "bip84" | "bip86"
	Chain           string `json:"chain"`   // "external" | "internal"
	DerivationIndex int    `json:"derivation_index"`
	ScriptPubKeyHex string `json:"script_pubkey_hex"`
	PubKeyHex       string `json:"pubkey_hex"`
	MasterFP        string `json:"master_fingerprint"`
}

type WithdrawalRecord struct {
	ID                 uuid.UUID         `json:"id"`
	PublicID           string            `json:"public_id"`
	MerchantID         uuid.UUID         `json:"merchant_id"`
	WalletID           uuid.UUID         `json:"wallet_id"`
	Network            string            `json:"network"`
	DestinationAddress string            `json:"destination_address"`
	AmountSats         int64             `json:"amount_sats"`
	FeeSats            int64             `json:"fee_sats"`
	FeeRateSatVB       int               `json:"fee_rate_sat_vb"`
	PlatformFeeSats    int64             `json:"platform_fee_sats"`
	PlatformFeeAddress string            `json:"platform_fee_address"`
	PlatformFeeIndex   *int              `json:"platform_fee_index"`
	PlatformFeeBPS     int               `json:"platform_fee_bps"`
	ChangeAddress      string            `json:"change_address"`
	ChangeIndex        *int              `json:"change_index"`
	ChangeSats         int64             `json:"change_sats"`
	UnsignedPSBTBase64 string            `json:"unsigned_psbt_base64"`
	SelectedUTXOs      []SelectedUTXORef `json:"selected_utxos"`
	TxID               string            `json:"txid"`
	Status             string            `json:"status"`
	Confirmations      int               `json:"confirmations"`
	CreatedAt          time.Time         `json:"created_at"`
	BroadcastAt        *time.Time        `json:"broadcast_at"`
	ConfirmedAt        *time.Time        `json:"confirmed_at"`
}

func (r *Repository) ListSpendableUTXOs(ctx context.Context, walletID uuid.UUID, network string) ([]SelectedUTXORef, error) {
	return r.listSpendableUTXOs(ctx, walletID, network, false)
}

// ListSpendableUTXOsForMaxSpend excludes only API-key reservations so abandoned
// interactive dashboard drafts never make "Use Max" report insufficient confirmed funds.
func (r *Repository) ListSpendableUTXOsForMaxSpend(ctx context.Context, walletID uuid.UUID, network string) ([]SelectedUTXORef, error) {
	return r.listSpendableUTXOs(ctx, walletID, network, true)
}

func (r *Repository) listSpendableUTXOs(ctx context.Context, walletID uuid.UUID, network string, onlyAPIReservations bool) ([]SelectedUTXORef, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT u.txid, u.vout, u.amount_sats, u.address, u.purpose, u.chain,
		       u.derivation_index, encode(u.script_pubkey, 'hex'), wa.pubkey_hex, w.master_fingerprint
		FROM utxos u
		JOIN wallet_addresses wa ON wa.id = u.wallet_address_id
		JOIN wallets w ON w.id = u.wallet_id
		WHERE u.wallet_id = $1
		  AND u.network = $2
		  AND u.is_spent = FALSE
		  AND u.confirmations >= 1
		  AND NOT EXISTS (
		    SELECT 1
		    FROM withdrawals wd, jsonb_array_elements(wd.selected_utxos) AS elem
		    WHERE wd.wallet_id = u.wallet_id
		      AND wd.network = u.network
		      AND wd.status = 'pending_signature'
		      AND wd.created_at > NOW() - INTERVAL '15 minutes'
		      AND (NOT $3 OR wd.requested_via_api_key_id IS NOT NULL)
		      AND elem->>'txid' = u.txid
		      AND (elem->>'vout')::int = u.vout
		  )
		ORDER BY u.amount_sats DESC
	`, walletID, network, onlyAPIReservations)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []SelectedUTXORef
	for rows.Next() {
		var ref SelectedUTXORef
		if err := rows.Scan(
			&ref.TxID, &ref.Vout, &ref.AmountSats, &ref.Address, &ref.Purpose, &ref.Chain,
			&ref.DerivationIndex, &ref.ScriptPubKeyHex, &ref.PubKeyHex, &ref.MasterFP,
		); err != nil {
			return nil, err
		}
		out = append(out, ref)
	}
	return out, rows.Err()
}

// AllocateChangeAddress locks the BIP84 internal chain and returns the next unused internal change address.
func (r *Repository) AllocateChangeAddress(ctx context.Context, walletID uuid.UUID, network, purpose string) (string, int, error) {
	if purpose == "" {
		purpose = "bip84"
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var accountID uuid.UUID
	var accountXpub string
	var nextIntIdx, gapLimit int
	err = tx.QueryRow(ctx, `
		SELECT id, account_xpub, next_internal_index, gap_limit
		FROM wallet_accounts
		WHERE wallet_id = $1 AND network = $2 AND purpose = $3 AND account_index = 0
		FOR UPDATE
	`, walletID, network, purpose).Scan(&accountID, &accountXpub, &nextIntIdx, &gapLimit)
	if err != nil {
		return "", 0, err
	}

	if err := ensureAccountAddressRangeTx(ctx, tx, walletID, accountID, network, purpose, accountXpub, "internal", nextIntIdx, nextIntIdx+gapLimit); err != nil {
		return "", 0, err
	}

	var addr string
	err = tx.QueryRow(ctx, `
		SELECT address FROM wallet_addresses
		WHERE wallet_account_id = $1 AND chain = 'internal' AND derivation_index = $2
	`, accountID, nextIntIdx).Scan(&addr)
	if err != nil {
		return "", 0, err
	}

	if _, err := tx.Exec(ctx, `UPDATE wallet_accounts SET next_internal_index = $2 WHERE id = $1`, accountID, nextIntIdx+1); err != nil {
		return "", 0, err
	}

	if err := tx.Commit(ctx); err != nil {
		return "", 0, err
	}
	return addr, nextIntIdx, nil
}

// ExpireStalePendingWithdrawals cancels stale unsigned withdrawals older than maxAge so reserved UTXOs and treasury indices are released.
func (r *Repository) ExpireStalePendingWithdrawals(ctx context.Context, walletID uuid.UUID, network string, maxAge time.Duration) error {
	if maxAge <= 0 {
		maxAge = 15 * time.Minute
	}
	cutoff := time.Now().UTC().Add(-maxAge)
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var expiredIDs []uuid.UUID
	rows, err := tx.Query(ctx, `
		UPDATE withdrawals
		SET status = 'cancelled', updated_at = NOW()
		WHERE wallet_id = $1
		  AND network = $2
		  AND status = 'pending_signature'
		  AND created_at <= $3
		RETURNING id
	`, walletID, network, cutoff)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil {
			expiredIDs = append(expiredIDs, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	if len(expiredIDs) > 0 {
		if _, err := tx.Exec(ctx, `
			UPDATE platform_fee_records
			SET status = 'cancelled', updated_at = NOW()
			WHERE withdrawal_id = ANY($1) AND status = 'pending_signature'
		`, expiredIDs); err != nil {
			return err
		}
	}

	return tx.Commit(ctx)
}

// CancelPendingDashboardWithdrawals cancels previous unsigned interactive dashboard drafts
// for a wallet so abandoned modals do not lock UTXOs or exhaust pending limits.
func (r *Repository) CancelPendingDashboardWithdrawals(ctx context.Context, walletID uuid.UUID, network string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var cancelledIDs []uuid.UUID
	rows, err := tx.Query(ctx, `
		UPDATE withdrawals
		SET status = 'cancelled', updated_at = NOW()
		WHERE wallet_id = $1
		  AND network = $2
		  AND status = 'pending_signature'
		  AND requested_via_api_key_id IS NULL
		RETURNING id
	`, walletID, network)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil {
			cancelledIDs = append(cancelledIDs, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	if len(cancelledIDs) > 0 {
		if _, err := tx.Exec(ctx, `
			UPDATE platform_fee_records
			SET status = 'cancelled', updated_at = NOW()
			WHERE withdrawal_id = ANY($1) AND status = 'pending_signature'
		`, cancelledIDs); err != nil {
			return err
		}
	}

	return tx.Commit(ctx)
}

// CountActivePendingWithdrawals returns the count of active pending_signature withdrawals within the 15-minute TTL window.
func (r *Repository) CountActivePendingWithdrawals(ctx context.Context, walletID uuid.UUID, network string) (int, error) {
	var count int
	err := r.pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM withdrawals
		WHERE wallet_id = $1
		  AND network = $2
		  AND status = 'pending_signature'
		  AND created_at > NOW() - INTERVAL '15 minutes'
	`, walletID, network).Scan(&count)
	return count, err
}

// AllocatePlatformTreasuryAddress atomically assigns and derives the next unused BIP84 external address from the platform's watch-only treasury xpub/tpub.
func (r *Repository) AllocatePlatformTreasuryAddress(ctx context.Context, network, treasuryXpub string) (string, int, error) {
	cleanedXpub := strings.TrimSpace(treasuryXpub)
	if cleanedXpub == "" {
		return "", 0, fmt.Errorf("platform treasury xpub is not configured")
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		INSERT INTO platform_treasury_state (network, treasury_xpub, next_index)
		VALUES ($1, $2, 0)
		ON CONFLICT (network) DO NOTHING
	`, network, cleanedXpub); err != nil {
		return "", 0, err
	}

	var storedXpub string
	var nextIdx int
	err = tx.QueryRow(ctx, `
		SELECT treasury_xpub, next_index
		FROM platform_treasury_state
		WHERE network = $1
		FOR UPDATE
	`, network).Scan(&storedXpub, &nextIdx)
	if err != nil {
		return "", 0, err
	}

	if storedXpub != "" && storedXpub != cleanedXpub {
		nextIdx = 0
	} else {
		var recycledIdx int
		var recycledAddr string
		recycleErr := tx.QueryRow(ctx, `
			SELECT p.derivation_index, p.treasury_address
			FROM platform_fee_records p
			WHERE p.network = $1
			  AND p.status IN ('cancelled', 'failed')
			  AND NOT EXISTS (
			    SELECT 1 FROM platform_fee_records p2
			    WHERE p2.network = p.network
			      AND p2.derivation_index = p.derivation_index
			      AND p2.status IN ('pending_signature', 'broadcast', 'confirming', 'confirmed')
			  )
			ORDER BY p.derivation_index ASC
			LIMIT 1
		`, network).Scan(&recycledIdx, &recycledAddr)
		if recycleErr == nil {
			if idx32, idxErr := address.SafeBIP32Index(recycledIdx); idxErr == nil {
				if derived, dErr := address.DeriveBIP84Address(cleanedXpub, network, "external", idx32); dErr == nil && derived.Address == recycledAddr {
					if err := tx.Commit(ctx); err != nil {
						return "", 0, err
					}
					return derived.Address, recycledIdx, nil
				}
			}
		}
	}

	safeIdx, err := address.SafeBIP32Index(nextIdx)
	if err != nil {
		return "", 0, fmt.Errorf("platform treasury index invalid: %w", err)
	}
	derived, err := address.DeriveBIP84Address(cleanedXpub, network, "external", safeIdx)
	if err != nil {
		return "", 0, fmt.Errorf("derive platform treasury address: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE platform_treasury_state
		SET treasury_xpub = $2, next_index = $3, updated_at = NOW()
		WHERE network = $1
	`, network, cleanedXpub, nextIdx+1); err != nil {
		return "", 0, err
	}

	if err := tx.Commit(ctx); err != nil {
		return "", 0, err
	}
	return derived.Address, nextIdx, nil
}

func (r *Repository) CreateWithdrawalRecord(ctx context.Context, rec WithdrawalRecord, apiKeyID *uuid.UUID) (WithdrawalRecord, error) {
	pubID, err := security.GenerateRandomToken("wd_", 10)
	if err != nil {
		return WithdrawalRecord{}, err
	}
	utxosJSON, err := json.Marshal(rec.SelectedUTXOs)
	if err != nil {
		return WithdrawalRecord{}, err
	}
	rec.PublicID = pubID
	if rec.Status == "" {
		rec.Status = "pending_signature"
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return WithdrawalRecord{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	err = tx.QueryRow(ctx, `
		INSERT INTO withdrawals (
			public_id, merchant_id, wallet_id, network, destination_address,
			amount_sats, fee_sats, fee_rate_sat_vb,
			platform_fee_sats, platform_fee_address, platform_fee_index, platform_fee_bps,
			change_address, change_index, change_sats,
			unsigned_psbt_base64, selected_utxos, status, requested_via_api_key_id
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)
		RETURNING id, created_at
	`, rec.PublicID, rec.MerchantID, rec.WalletID, rec.Network, strings.TrimSpace(rec.DestinationAddress),
		rec.AmountSats, rec.FeeSats, rec.FeeRateSatVB,
		rec.PlatformFeeSats, rec.PlatformFeeAddress, rec.PlatformFeeIndex, rec.PlatformFeeBPS,
		rec.ChangeAddress, rec.ChangeIndex, rec.ChangeSats,
		rec.UnsignedPSBTBase64, utxosJSON, rec.Status, apiKeyID).Scan(&rec.ID, &rec.CreatedAt)
	if err != nil {
		return WithdrawalRecord{}, err
	}

	if rec.PlatformFeeSats > 0 && rec.PlatformFeeAddress != "" {
		derivIdx := 0
		if rec.PlatformFeeIndex != nil {
			derivIdx = *rec.PlatformFeeIndex
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO platform_fee_records (
				network, withdrawal_id, withdrawal_public_id, merchant_id,
				fee_bps, withdrawal_amount_sats, fee_sats, treasury_address, derivation_index, status
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'pending_signature')
		`, rec.Network, rec.ID, rec.PublicID, rec.MerchantID,
			rec.PlatformFeeBPS, rec.AmountSats, rec.PlatformFeeSats, rec.PlatformFeeAddress, derivIdx); err != nil {
			return WithdrawalRecord{}, fmt.Errorf("insert platform fee record: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return WithdrawalRecord{}, err
	}
	return rec, nil
}

func (r *Repository) GetWithdrawalByPublicID(ctx context.Context, merchantID uuid.UUID, publicID string) (WithdrawalRecord, error) {
	var rec WithdrawalRecord
	var utxosRaw []byte
	err := r.pool.QueryRow(ctx, `
		SELECT id, public_id, merchant_id, wallet_id, network, destination_address,
		       amount_sats, fee_sats, fee_rate_sat_vb,
		       platform_fee_sats, platform_fee_address, platform_fee_index, platform_fee_bps,
		       change_address, change_index, change_sats,
		       unsigned_psbt_base64, selected_utxos, txid, status, confirmations, created_at, broadcast_at, confirmed_at
		FROM withdrawals
		WHERE public_id = $1 AND merchant_id = $2
	`, publicID, merchantID).Scan(
		&rec.ID, &rec.PublicID, &rec.MerchantID, &rec.WalletID, &rec.Network, &rec.DestinationAddress,
		&rec.AmountSats, &rec.FeeSats, &rec.FeeRateSatVB,
		&rec.PlatformFeeSats, &rec.PlatformFeeAddress, &rec.PlatformFeeIndex, &rec.PlatformFeeBPS,
		&rec.ChangeAddress, &rec.ChangeIndex, &rec.ChangeSats,
		&rec.UnsignedPSBTBase64, &utxosRaw, &rec.TxID, &rec.Status, &rec.Confirmations, &rec.CreatedAt, &rec.BroadcastAt, &rec.ConfirmedAt,
	)
	if err != nil {
		return WithdrawalRecord{}, err
	}
	_ = json.Unmarshal(utxosRaw, &rec.SelectedUTXOs)
	return rec, nil
}

func (r *Repository) ListWithdrawals(ctx context.Context, merchantID uuid.UUID, network string, limit int) ([]WithdrawalRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, public_id, merchant_id, wallet_id, network, destination_address,
		       amount_sats, fee_sats, fee_rate_sat_vb,
		       platform_fee_sats, platform_fee_address, platform_fee_index, platform_fee_bps,
		       change_address, change_index, change_sats,
		       unsigned_psbt_base64, selected_utxos, txid, status, confirmations, created_at, broadcast_at, confirmed_at
		FROM withdrawals
		WHERE merchant_id = $1 AND network = $2
		ORDER BY created_at DESC
		LIMIT $3
	`, merchantID, network, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []WithdrawalRecord
	for rows.Next() {
		var rec WithdrawalRecord
		var utxosRaw []byte
		if err := rows.Scan(
			&rec.ID, &rec.PublicID, &rec.MerchantID, &rec.WalletID, &rec.Network, &rec.DestinationAddress,
			&rec.AmountSats, &rec.FeeSats, &rec.FeeRateSatVB,
			&rec.PlatformFeeSats, &rec.PlatformFeeAddress, &rec.PlatformFeeIndex, &rec.PlatformFeeBPS,
			&rec.ChangeAddress, &rec.ChangeIndex, &rec.ChangeSats,
			&rec.UnsignedPSBTBase64, &utxosRaw, &rec.TxID, &rec.Status, &rec.Confirmations, &rec.CreatedAt, &rec.BroadcastAt, &rec.ConfirmedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(utxosRaw, &rec.SelectedUTXOs)
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *Repository) MarkWithdrawalBroadcast(
	ctx context.Context,
	userID, merchantID uuid.UUID,
	publicID, network, txid, signedHex string,
	ipAddress, userAgent string,
) (WithdrawalRecord, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return WithdrawalRecord{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var wid uuid.UUID
	var dest string
	var amt, fee, pFee int64
	err = tx.QueryRow(ctx, `
		UPDATE withdrawals
		SET status = 'broadcast', txid = $3, signed_tx_hex = $4, broadcast_at = NOW(), updated_at = NOW()
		WHERE public_id = $1 AND merchant_id = $2 AND status = 'pending_signature'
		RETURNING id, destination_address, amount_sats, fee_sats, platform_fee_sats
	`, publicID, merchantID, txid, signedHex).Scan(&wid, &dest, &amt, &fee, &pFee)
	if err != nil {
		return WithdrawalRecord{}, fmt.Errorf("update withdrawal broadcast: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE platform_fee_records
		SET status = 'broadcast', txid = $2, broadcast_at = NOW(), updated_at = NOW()
		WHERE withdrawal_id = $1
	`, wid, txid); err != nil {
		return WithdrawalRecord{}, fmt.Errorf("update platform fee broadcast: %w", err)
	}

	if err := EnqueueWebhookEventTx(ctx, tx, merchantID, network, "withdrawal.broadcast", publicID, map[string]any{
		"withdrawal_id":       publicID,
		"txid":                txid,
		"destination_address": dest,
		"amount_sats":         amt,
		"fee_sats":            fee,
		"platform_fee_sats":   pFee,
		"status":              "broadcast",
	}); err != nil {
		return WithdrawalRecord{}, err
	}

	_ = InsertAuditTx(ctx, tx, AuditLogInput{
		UserID:       &userID,
		MerchantID:   &merchantID,
		Network:      network,
		ActorType:    "user",
		ActorID:      userID.String(),
		Action:       "withdrawal.broadcast",
		ResourceType: "withdrawal",
		ResourceID:   publicID,
		IPAddress:    ipAddress,
		UserAgent:    userAgent,
		Metadata:     map[string]any{"txid": txid, "amount_sats": amt, "fee_sats": fee, "platform_fee_sats": pFee},
	})

	if err := tx.Commit(ctx); err != nil {
		return WithdrawalRecord{}, err
	}
	return r.GetWithdrawalByPublicID(ctx, merchantID, publicID)
}

func (r *Repository) CancelWithdrawal(ctx context.Context, merchantID uuid.UUID, publicID string) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var wid uuid.UUID
	err = tx.QueryRow(ctx, `
		UPDATE withdrawals SET status = 'cancelled', updated_at = NOW()
		WHERE public_id = $1 AND merchant_id = $2 AND status = 'pending_signature'
		RETURNING id
	`, publicID, merchantID).Scan(&wid)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return pgx.ErrNoRows
		}
		return err
	}

	_, _ = tx.Exec(ctx, `
		UPDATE platform_fee_records
		SET status = 'cancelled', updated_at = NOW()
		WHERE withdrawal_id = $1 AND status = 'pending_signature'
	`, wid)

	return tx.Commit(ctx)
}
