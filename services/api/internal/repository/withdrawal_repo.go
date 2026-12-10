package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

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
		ORDER BY u.amount_sats DESC
	`, walletID, network)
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

	err = r.pool.QueryRow(ctx, `
		INSERT INTO withdrawals (
			public_id, merchant_id, wallet_id, network, destination_address,
			amount_sats, fee_sats, fee_rate_sat_vb, change_address, change_index, change_sats,
			unsigned_psbt_base64, selected_utxos, status, requested_via_api_key_id
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
		RETURNING id, created_at
	`, rec.PublicID, rec.MerchantID, rec.WalletID, rec.Network, strings.TrimSpace(rec.DestinationAddress),
		rec.AmountSats, rec.FeeSats, rec.FeeRateSatVB, rec.ChangeAddress, rec.ChangeIndex, rec.ChangeSats,
		rec.UnsignedPSBTBase64, utxosJSON, rec.Status, apiKeyID).Scan(&rec.ID, &rec.CreatedAt)
	return rec, err
}

func (r *Repository) GetWithdrawalByPublicID(ctx context.Context, merchantID uuid.UUID, publicID string) (WithdrawalRecord, error) {
	var rec WithdrawalRecord
	var utxosRaw []byte
	err := r.pool.QueryRow(ctx, `
		SELECT id, public_id, merchant_id, wallet_id, network, destination_address,
		       amount_sats, fee_sats, fee_rate_sat_vb, change_address, change_index, change_sats,
		       unsigned_psbt_base64, selected_utxos, txid, status, confirmations, created_at, broadcast_at, confirmed_at
		FROM withdrawals
		WHERE public_id = $1 AND merchant_id = $2
	`, publicID, merchantID).Scan(
		&rec.ID, &rec.PublicID, &rec.MerchantID, &rec.WalletID, &rec.Network, &rec.DestinationAddress,
		&rec.AmountSats, &rec.FeeSats, &rec.FeeRateSatVB, &rec.ChangeAddress, &rec.ChangeIndex, &rec.ChangeSats,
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
		       amount_sats, fee_sats, fee_rate_sat_vb, change_address, change_index, change_sats,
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
			&rec.AmountSats, &rec.FeeSats, &rec.FeeRateSatVB, &rec.ChangeAddress, &rec.ChangeIndex, &rec.ChangeSats,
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
	var amt, fee int64
	err = tx.QueryRow(ctx, `
		UPDATE withdrawals
		SET status = 'broadcast', txid = $3, signed_tx_hex = $4, broadcast_at = NOW(), updated_at = NOW()
		WHERE public_id = $1 AND merchant_id = $2 AND status = 'pending_signature'
		RETURNING id, destination_address, amount_sats, fee_sats
	`, publicID, merchantID, txid, signedHex).Scan(&wid, &dest, &amt, &fee)
	if err != nil {
		return WithdrawalRecord{}, fmt.Errorf("update withdrawal broadcast: %w", err)
	}

	if err := EnqueueWebhookEventTx(ctx, tx, merchantID, network, "withdrawal.broadcast", publicID, map[string]any{
		"withdrawal_id":       publicID,
		"txid":                txid,
		"destination_address": dest,
		"amount_sats":         amt,
		"fee_sats":            fee,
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
		Metadata:     map[string]any{"txid": txid, "amount_sats": amt, "fee_sats": fee},
	})

	if err := tx.Commit(ctx); err != nil {
		return WithdrawalRecord{}, err
	}
	return r.GetWithdrawalByPublicID(ctx, merchantID, publicID)
}

func (r *Repository) CancelWithdrawal(ctx context.Context, merchantID uuid.UUID, publicID string) error {
	res, err := r.pool.Exec(ctx, `
		UPDATE withdrawals SET status = 'cancelled', updated_at = NOW()
		WHERE public_id = $1 AND merchant_id = $2 AND status = 'pending_signature'
	`, publicID, merchantID)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}
