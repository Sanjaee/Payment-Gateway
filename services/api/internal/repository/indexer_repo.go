package repository

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"btc-gateway/api/internal/address"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type SyncCheckpoint struct {
	Network       string
	LastHeight    int
	LastBlockHash string
}

type AddressMatch struct {
	AddressID       uuid.UUID
	WalletID        uuid.UUID
	MerchantID      uuid.UUID
	WalletAccountID uuid.UUID
	Purpose         string
	Chain           string
	DerivationIndex int
	AccountXpub     string
	GapLimit        int
	Address         string
	ScriptPubKey    []byte
	InvoiceID       *uuid.UUID
	InvoicePublicID *string
}

type IndexedInput struct {
	Vin       int
	PrevTxID  string
	PrevVout  int
	Address   string
	ValueSats int64
}

type IndexedOutput struct {
	Vout         int
	ValueSats    int64
	ScriptPubKey []byte
	Address      string
}

type IndexedTx struct {
	TxID    string
	RawHex  string
	FeeSats int64
	VSize   int
	Inputs  []IndexedInput
	Outputs []IndexedOutput
}

type IndexedBlock struct {
	Network   string
	Hash      string
	Height    int
	PrevHash  string
	BlockTime time.Time
	Txs       []IndexedTx
}

type WalletImpact struct {
	WalletID        uuid.UUID
	MerchantID      uuid.UUID
	TxID            string
	Status          string
	Direction       string
	AmountSats      int64
	InvoicePublicID string
	InvoiceStatus   string
	RequiredSats    int64
	ReceivedSats    int64
	ConfirmedSats   int64
	RemainingSats   int64
	OverpaidSats    int64
}

type TransactionListItem struct {
	ID            uuid.UUID  `json:"id"`
	TxID          string     `json:"txid"`
	BlockHash     *string    `json:"block_hash"`
	BlockHeight   *int       `json:"block_height"`
	Confirmations int        `json:"confirmations"`
	FeeSats       int64      `json:"fee_sats"`
	VSize         int        `json:"vsize"`
	Status        string     `json:"status"`
	Direction     string     `json:"direction"`
	AmountSats    int64      `json:"amount_sats"`
	Address       string     `json:"address"`
	SenderAddress string     `json:"sender_address"`
	InvoiceID     string     `json:"invoice_id,omitempty"`
	Timestamp     time.Time  `json:"timestamp"`
}

func (r *Repository) GetCheckpoint(ctx context.Context, network string) (SyncCheckpoint, error) {
	var cp SyncCheckpoint
	err := r.pool.QueryRow(ctx, `
		SELECT network, last_height, last_block_hash
		FROM sync_checkpoints WHERE network = $1
	`, network).Scan(&cp.Network, &cp.LastHeight, &cp.LastBlockHash)
	return cp, err
}

func (r *Repository) GetCanonicalBlockHashAtHeight(ctx context.Context, network string, height int) (string, bool, error) {
	var hash string
	err := r.pool.QueryRow(ctx, `
		SELECT block_hash FROM blocks
		WHERE network = $1 AND height = $2 AND is_canonical = TRUE
	`, network, height).Scan(&hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return hash, true, nil
}

func matchScriptsTx(ctx context.Context, tx pgx.Tx, network string, scripts [][]byte) (map[string]AddressMatch, error) {
	out := make(map[string]AddressMatch)
	if len(scripts) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `
		SELECT wa.id, wa.wallet_id, w.merchant_id, wa.wallet_account_id, wa.purpose, wa.chain,
		       wa.derivation_index, acct.account_xpub, acct.gap_limit, wa.address, wa.script_pubkey,
		       inv.id, inv.public_id
		FROM wallet_addresses wa
		JOIN wallet_accounts acct ON acct.id = wa.wallet_account_id
		JOIN wallets w ON w.id = wa.wallet_id
		LEFT JOIN invoices inv ON inv.wallet_address_id = wa.id
		WHERE wa.network = $1 AND wa.script_pubkey = ANY($2)
	`, network, scripts)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var m AddressMatch
		if err := rows.Scan(
			&m.AddressID, &m.WalletID, &m.MerchantID, &m.WalletAccountID, &m.Purpose, &m.Chain,
			&m.DerivationIndex, &m.AccountXpub, &m.GapLimit, &m.Address, &m.ScriptPubKey,
			&m.InvoiceID, &m.InvoicePublicID,
		); err != nil {
			return nil, err
		}
		out[hex.EncodeToString(m.ScriptPubKey)] = m
	}
	return out, rows.Err()
}

func (r *Repository) RecordMempoolTxAtomic(ctx context.Context, network string, itx IndexedTx) ([]WalletImpact, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	impacts, err := applyTxUpdatesTx(ctx, tx, network, nil, nil, 0, time.Now().UTC(), itx)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return impacts, nil
}

func (r *Repository) ConnectBlockAtomic(ctx context.Context, blk IndexedBlock) ([]WalletImpact, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		INSERT INTO blocks (network, block_hash, height, prev_block_hash, block_time, is_canonical)
		VALUES ($1, $2, $3, $4, $5, TRUE)
		ON CONFLICT (network, block_hash) DO UPDATE SET
			height = EXCLUDED.height,
			prev_block_hash = EXCLUDED.prev_block_hash,
			block_time = EXCLUDED.block_time,
			is_canonical = TRUE,
			indexed_at = NOW()
	`, blk.Network, blk.Hash, blk.Height, blk.PrevHash, blk.BlockTime); err != nil {
		return nil, fmt.Errorf("upsert block %d: %w", blk.Height, err)
	}

	var impacts []WalletImpact
	for _, itx := range blk.Txs {
		txImpacts, err := applyTxUpdatesTx(ctx, tx, blk.Network, &blk.Hash, &blk.Height, 1, blk.BlockTime, itx)
		if err != nil {
			return nil, err
		}
		impacts = append(impacts, txImpacts...)
	}

	// Increment confirmations on all already-confirmed/confirming transactions and UTXOs
	if _, err := tx.Exec(ctx, `
		UPDATE blockchain_transactions
		SET confirmations = GREATEST(1, ($2 - block_height) + 1),
		    status = CASE WHEN ($2 - block_height) + 1 >= 6 THEN 'confirmed' ELSE 'confirming' END,
		    confirmed_at = COALESCE(confirmed_at, NOW()),
		    updated_at = NOW()
		WHERE network = $1 AND block_height IS NOT NULL AND status IN ('confirming', 'confirmed')
	`, blk.Network, blk.Height); err != nil {
		return nil, err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE utxos
		SET confirmations = GREATEST(1, ($2 - block_height) + 1), updated_at = NOW()
		WHERE network = $1 AND block_height IS NOT NULL
	`, blk.Network, blk.Height); err != nil {
		return nil, err
	}

	// Reconcile all active/confirming invoice_payments confirmation counts in this network
	var invRows []uuid.UUID
	rRows, err := tx.Query(ctx, `
		UPDATE invoice_payments ip
		SET confirmations = GREATEST(1, ($2 - ip.block_height) + 1),
		    status = CASE WHEN ($2 - ip.block_height) + 1 >= inv.required_confirmations THEN 'confirmed' ELSE 'confirming' END,
		    confirmed_at = CASE WHEN ($2 - ip.block_height) + 1 >= inv.required_confirmations THEN COALESCE(ip.confirmed_at, NOW()) ELSE ip.confirmed_at END,
		    updated_at = NOW()
		FROM invoices inv
		WHERE ip.invoice_id = inv.id
		  AND ip.network = $1
		  AND ip.block_height IS NOT NULL
		  AND ip.status IN ('detected', 'confirming', 'confirmed')
		RETURNING ip.invoice_id
	`, blk.Network, blk.Height)
	if err != nil {
		return nil, err
	}
	seenInv := make(map[uuid.UUID]bool)
	for rRows.Next() {
		var id uuid.UUID
		if rRows.Scan(&id) == nil && !seenInv[id] {
			seenInv[id] = true
			invRows = append(invRows, id)
		}
	}
	rRows.Close()

	for _, invID := range invRows {
		imp, changed, err := reconcileInvoiceStatusTx(ctx, tx, blk.Network, invID)
		if err != nil {
			return nil, fmt.Errorf("reconcile invoice %s on block: %w", invID, err)
		}
		if changed {
			impacts = append(impacts, imp)
		}
	}

	// Update withdrawal confirmations & emit withdrawal.confirmed once threshold (1 conf) reached
	wRows, err := tx.Query(ctx, `
		SELECT w.id, w.public_id, w.merchant_id, w.wallet_id, w.txid, w.amount_sats, w.fee_sats, w.platform_fee_sats, bt.confirmations, w.status
		FROM withdrawals w
		JOIN blockchain_transactions bt ON bt.network = w.network AND bt.txid = w.txid
		WHERE w.network = $1 AND w.txid <> '' AND w.status IN ('broadcast', 'confirming') AND bt.block_height IS NOT NULL
		FOR UPDATE OF w
	`, blk.Network)
	if err != nil {
		return nil, err
	}
	type wdUpdate struct {
		id          uuid.UUID
		publicID    string
		merchantID  uuid.UUID
		walletID    uuid.UUID
		txid        string
		amt         int64
		fee         int64
		platformFee int64
		confs       int
		prevStatus  string
	}
	var wUpdates []wdUpdate
	for wRows.Next() {
		var u wdUpdate
		if wRows.Scan(&u.id, &u.publicID, &u.merchantID, &u.walletID, &u.txid, &u.amt, &u.fee, &u.platformFee, &u.confs, &u.prevStatus) == nil {
			wUpdates = append(wUpdates, u)
		}
	}
	wRows.Close()

	for _, u := range wUpdates {
		newStatus := "confirming"
		if u.confs >= 1 {
			newStatus = "confirmed"
		}
		_, err := tx.Exec(ctx, `
			UPDATE withdrawals
			SET confirmations = $2, status = $3::text,
			    confirmed_at = CASE WHEN $3::text = 'confirmed' THEN COALESCE(confirmed_at, NOW()) ELSE confirmed_at END,
			    updated_at = NOW()
			WHERE id = $1
		`, u.id, u.confs, newStatus)
		if err != nil {
			return nil, err
		}
		_, _ = tx.Exec(ctx, `
			UPDATE platform_fee_records
			SET confirmations = $2, status = $3::text,
			    confirmed_at = CASE WHEN $3::text = 'confirmed' THEN COALESCE(confirmed_at, NOW()) ELSE confirmed_at END,
			    updated_at = NOW()
			WHERE withdrawal_id = $1
		`, u.id, u.confs, newStatus)
		if newStatus == "confirmed" && u.prevStatus != "confirmed" {
			_, _ = tx.Exec(ctx, `
				INSERT INTO ledger_entries (network, merchant_id, wallet_id, entry_type, reference_type, reference_id, txid, amount_sats, idempotency_key)
				VALUES ($1,$2,$3,'withdrawal_confirmed','withdrawal',$4,$5,$6,$7)
				ON CONFLICT (idempotency_key) DO NOTHING
			`, blk.Network, u.merchantID, u.walletID, u.publicID, u.txid, -u.amt, fmt.Sprintf("wd_conf:%s:%s", blk.Network, u.txid))

			if u.fee > 0 {
				_, _ = tx.Exec(ctx, `
					INSERT INTO ledger_entries (network, merchant_id, wallet_id, entry_type, reference_type, reference_id, txid, amount_sats, idempotency_key)
					VALUES ($1,$2,$3,'fee_expense','withdrawal',$4,$5,$6,$7)
					ON CONFLICT (idempotency_key) DO NOTHING
				`, blk.Network, u.merchantID, u.walletID, u.publicID, u.txid, -u.fee, fmt.Sprintf("wd_fee:%s:%s", blk.Network, u.txid))
			}

			if u.platformFee > 0 {
				_, _ = tx.Exec(ctx, `
					INSERT INTO ledger_entries (network, merchant_id, wallet_id, entry_type, reference_type, reference_id, txid, amount_sats, idempotency_key)
					VALUES ($1,$2,$3,'fee_expense','withdrawal',$4,$5,$6,$7)
					ON CONFLICT (idempotency_key) DO NOTHING
				`, blk.Network, u.merchantID, u.walletID, u.publicID, u.txid, -u.platformFee, fmt.Sprintf("wd_pfee:%s:%s", blk.Network, u.txid))
			}

			_ = EnqueueWebhookEventTx(ctx, tx, u.merchantID, blk.Network, "withdrawal.confirmed", u.publicID, map[string]any{
				"withdrawal_id":     u.publicID,
				"txid":              u.txid,
				"amount_sats":       u.amt,
				"fee_sats":          u.fee,
				"platform_fee_sats": u.platformFee,
				"confirmations":     u.confs,
				"status":        "confirmed",
			})
			impacts = append(impacts, WalletImpact{WalletID: u.walletID, MerchantID: u.merchantID, TxID: u.txid, Status: "confirmed"})
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE sync_checkpoints SET last_height = $2, last_block_hash = $3, updated_at = NOW()
		WHERE network = $1
	`, blk.Network, blk.Height, blk.Hash); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return impacts, nil
}

func applyTxUpdatesTx(
	ctx context.Context,
	tx pgx.Tx,
	network string,
	blockHash *string,
	blockHeight *int,
	confirmations int,
	seenTime time.Time,
	itx IndexedTx,
) ([]WalletImpact, error) {
	scripts := make([][]byte, 0, len(itx.Outputs))
	for _, o := range itx.Outputs {
		scripts = append(scripts, o.ScriptPubKey)
	}
	matchedOutputs, err := matchScriptsTx(ctx, tx, network, scripts)
	if err != nil {
		return nil, err
	}

	// Check if any input spends one of our tracked UTXOs
	type spentInputMatch struct {
		utxoID     uuid.UUID
		walletID   uuid.UUID
		merchantID uuid.UUID
	}
	var spentMatches []spentInputMatch
	for _, in := range itx.Inputs {
		if in.PrevTxID == "" {
			continue
		}
		var sm spentInputMatch
		err := tx.QueryRow(ctx, `
			SELECT u.id, u.wallet_id, w.merchant_id
			FROM utxos u
			JOIN wallets w ON w.id = u.wallet_id
			WHERE u.network = $1 AND u.txid = $2 AND u.vout = $3
		`, network, in.PrevTxID, in.PrevVout).Scan(&sm.utxoID, &sm.walletID, &sm.merchantID)
		if err == nil {
			spentMatches = append(spentMatches, sm)
		}
	}

	if len(matchedOutputs) == 0 && len(spentMatches) == 0 {
		return nil, nil
	}

	txStatus := "mempool"
	if blockHeight != nil {
		if confirmations >= 6 {
			txStatus = "confirmed"
		} else {
			txStatus = "confirming"
		}
	}

	var confirmedAt *time.Time
	if blockHeight != nil {
		confirmedAt = &seenTime
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO blockchain_transactions (network, txid, block_hash, block_height, confirmations, vsize, fee_sats, status, raw_hex, first_seen_at, confirmed_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT (network, txid) DO UPDATE SET
			block_hash = COALESCE(EXCLUDED.block_hash, blockchain_transactions.block_hash),
			block_height = COALESCE(EXCLUDED.block_height, blockchain_transactions.block_height),
			confirmations = GREATEST(blockchain_transactions.confirmations, EXCLUDED.confirmations),
			status = CASE
				WHEN EXCLUDED.block_height IS NOT NULL AND blockchain_transactions.status = 'mempool' THEN EXCLUDED.status
				WHEN EXCLUDED.block_height IS NOT NULL THEN EXCLUDED.status
				ELSE blockchain_transactions.status
			END,
			raw_hex = CASE WHEN EXCLUDED.raw_hex <> '' THEN EXCLUDED.raw_hex ELSE blockchain_transactions.raw_hex END,
			confirmed_at = COALESCE(blockchain_transactions.confirmed_at, EXCLUDED.confirmed_at),
			updated_at = NOW()
	`, network, itx.TxID, blockHash, blockHeight, confirmations, itx.VSize, itx.FeeSats, txStatus, itx.RawHex, seenTime, confirmedAt); err != nil {
		return nil, fmt.Errorf("upsert blockchain_tx %s: %w", itx.TxID, err)
	}

	for _, in := range itx.Inputs {
		if in.PrevTxID == "" {
			continue
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO transaction_inputs (network, txid, vin, prev_txid, prev_vout, address, value_sats)
			VALUES ($1,$2,$3,$4,$5,$6,$7)
			ON CONFLICT (network, txid, vin) DO NOTHING
		`, network, itx.TxID, in.Vin, in.PrevTxID, in.PrevVout, in.Address, in.ValueSats); err != nil {
			return nil, err
		}
	}

	var impacts []WalletImpact
	impactedSet := make(map[uuid.UUID]bool)
	outgoingSet := make(map[uuid.UUID]bool)
	incomingSatsByWallet := make(map[uuid.UUID]int64)
	incomingMerchantByWallet := make(map[uuid.UUID]uuid.UUID)

	for _, sm := range spentMatches {
		if _, err := tx.Exec(ctx, `
			UPDATE utxos
			SET is_spent = TRUE, spent_by_txid = $2, spent_at_height = COALESCE($3, spent_at_height), updated_at = NOW()
			WHERE id = $1
		`, sm.utxoID, itx.TxID, blockHeight); err != nil {
			return nil, err
		}
		outgoingSet[sm.walletID] = true
		if !impactedSet[sm.walletID] {
			impactedSet[sm.walletID] = true
			impacts = append(impacts, WalletImpact{
				WalletID:   sm.walletID,
				MerchantID: sm.merchantID,
				TxID:       itx.TxID,
				Status:     txStatus,
				Direction:  "outgoing",
			})
		}
	}

	for _, o := range itx.Outputs {
		keyHex := hex.EncodeToString(o.ScriptPubKey)
		m, isMine := matchedOutputs[keyHex]
		var wID *uuid.UUID
		var addrID *uuid.UUID
		var invID *uuid.UUID
		if isMine {
			wID = &m.WalletID
			addrID = &m.AddressID
			invID = m.InvoiceID
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO transaction_outputs (network, txid, vout, value_sats, script_pubkey, address, wallet_id, wallet_address_id, invoice_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
			ON CONFLICT (network, txid, vout) DO UPDATE SET
				wallet_id = COALESCE(transaction_outputs.wallet_id, EXCLUDED.wallet_id),
				wallet_address_id = COALESCE(transaction_outputs.wallet_address_id, EXCLUDED.wallet_address_id),
				invoice_id = COALESCE(transaction_outputs.invoice_id, EXCLUDED.invoice_id)
		`, network, itx.TxID, o.Vout, o.ValueSats, o.ScriptPubKey, o.Address, wID, addrID, invID); err != nil {
			return nil, err
		}

		if !isMine || o.ValueSats <= 0 {
			continue
		}

		if _, err := tx.Exec(ctx, `
			UPDATE wallet_addresses SET is_used = TRUE WHERE id = $1
		`, m.AddressID); err != nil {
			return nil, err
		}

		// Maintain gap limit automatically whenever an address is used
		if err := ensureAccountAddressRangeTx(ctx, tx, m.WalletID, m.WalletAccountID, network, m.Purpose, m.AccountXpub, m.Chain, m.DerivationIndex+1, m.DerivationIndex+m.GapLimit); err != nil {
			return nil, err
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO utxos (
				network, wallet_id, wallet_account_id, wallet_address_id,
				txid, vout, amount_sats, script_pubkey, address, purpose, chain, derivation_index,
				confirmations, block_height
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
			ON CONFLICT (network, txid, vout) DO UPDATE SET
				confirmations = GREATEST(utxos.confirmations, EXCLUDED.confirmations),
				block_height = COALESCE(EXCLUDED.block_height, utxos.block_height),
				updated_at = NOW()
		`, network, m.WalletID, m.WalletAccountID, m.AddressID,
			itx.TxID, o.Vout, o.ValueSats, o.ScriptPubKey, m.Address, m.Purpose, m.Chain, m.DerivationIndex,
			confirmations, blockHeight); err != nil {
			return nil, err
		}

		if m.InvoiceID != nil {
			payStatus := "detected"
			if blockHeight != nil {
				payStatus = "confirming"
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO invoice_payments (network, invoice_id, txid, vout, amount_sats, confirmations, block_height, status, detected_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
				ON CONFLICT (network, invoice_id, txid, vout) DO UPDATE SET
					confirmations = GREATEST(invoice_payments.confirmations, EXCLUDED.confirmations),
					block_height = COALESCE(EXCLUDED.block_height, invoice_payments.block_height),
					status = CASE
						WHEN EXCLUDED.block_height IS NOT NULL THEN EXCLUDED.status
						ELSE invoice_payments.status
					END,
					updated_at = NOW()
			`, network, *m.InvoiceID, itx.TxID, o.Vout, o.ValueSats, confirmations, blockHeight, payStatus, seenTime); err != nil {
				return nil, err
			}

			imp, changed, err := reconcileInvoiceStatusTx(ctx, tx, network, *m.InvoiceID)
			if err != nil {
				return nil, fmt.Errorf("reconcile invoice %s on tx: %w", *m.InvoiceID, err)
			}
			if changed {
				impacts = append(impacts, imp)
			}
		} else if blockHeight != nil && m.Chain == "external" {
			// Direct wallet deposit (not tied to an invoice)
			_, _ = tx.Exec(ctx, `
				INSERT INTO ledger_entries (network, merchant_id, wallet_id, entry_type, reference_type, reference_id, txid, amount_sats, idempotency_key)
				VALUES ($1,$2,$3,'direct_deposit_confirmed','blockchain_tx',$4,$4,$5,$6)
				ON CONFLICT (idempotency_key) DO NOTHING
			`, network, m.MerchantID, m.WalletID, itx.TxID, o.ValueSats, fmt.Sprintf("dep:%s:%s:%d", network, itx.TxID, o.Vout))
		}

		if !outgoingSet[m.WalletID] && m.Chain == "external" {
			incomingSatsByWallet[m.WalletID] += o.ValueSats
			incomingMerchantByWallet[m.WalletID] = m.MerchantID
		} else if !impactedSet[m.WalletID] {
			impactedSet[m.WalletID] = true
			dir := "incoming"
			if outgoingSet[m.WalletID] {
				dir = "outgoing"
			}
			impacts = append(impacts, WalletImpact{
				WalletID:   m.WalletID,
				MerchantID: m.MerchantID,
				TxID:       itx.TxID,
				Status:     txStatus,
				Direction:  dir,
			})
		}
	}

	for wid, merchantID := range incomingMerchantByWallet {
		if impactedSet[wid] {
			continue
		}
		impactedSet[wid] = true
		impacts = append(impacts, WalletImpact{
			WalletID:   wid,
			MerchantID: merchantID,
			TxID:       itx.TxID,
			Status:     txStatus,
			Direction:  "incoming",
			AmountSats: incomingSatsByWallet[wid],
		})
	}

	return impacts, nil
}

func reconcileInvoiceStatusTx(ctx context.Context, tx pgx.Tx, network string, invoiceID uuid.UUID) (WalletImpact, bool, error) {
	var pubID string
	var merchantID, walletID uuid.UUID
	var requiredSats, prevReceivedSats, prevConfirmedSats int64
	var requiredConfs int
	var prevStatus string
	var expiresAt time.Time

	err := tx.QueryRow(ctx, `
		SELECT public_id, merchant_id, wallet_id, required_sats, required_confirmations, status, received_sats, confirmed_sats, expires_at
		FROM invoices WHERE id = $1 FOR UPDATE
	`, invoiceID).Scan(&pubID, &merchantID, &walletID, &requiredSats, &requiredConfs, &prevStatus, &prevReceivedSats, &prevConfirmedSats, &expiresAt)
	if err != nil {
		return WalletImpact{}, false, err
	}

	var receivedSats, confirmedSats int64
	var earliestDetected *time.Time
	var hasConfirming bool
	err = tx.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(amount_sats), 0)::bigint,
			COALESCE(SUM(CASE WHEN confirmations >= $2 THEN amount_sats ELSE 0 END), 0)::bigint,
			MIN(detected_at),
			COALESCE(BOOL_OR(confirmations >= 1), FALSE)
		FROM invoice_payments
		WHERE invoice_id = $1 AND status IN ('detected', 'confirming', 'confirmed')
	`, invoiceID, requiredConfs).Scan(&receivedSats, &confirmedSats, &earliestDetected, &hasConfirming)
	if err != nil {
		return WalletImpact{}, false, err
	}

	// Also mark individual invoice_payments as 'confirmed' when they meet requiredConfs
	if _, err := tx.Exec(ctx, `
		UPDATE invoice_payments
		SET status = 'confirmed', confirmed_at = COALESCE(confirmed_at, NOW()), updated_at = NOW()
		WHERE invoice_id = $1 AND confirmations >= $2 AND status IN ('detected', 'confirming')
	`, invoiceID, requiredConfs); err != nil {
		return WalletImpact{}, false, err
	}

	newStatus := ComputeInvoiceStatus(requiredSats, receivedSats, confirmedSats, hasConfirming, earliestDetected, expiresAt, time.Now().UTC())

	_, err = tx.Exec(ctx, `
		UPDATE invoices
		SET received_sats = $2::bigint,
		    confirmed_sats = $3::bigint,
		    status = $4::text,
		    paid_at = CASE WHEN $2::bigint > 0 THEN COALESCE(paid_at, NOW()) ELSE paid_at END,
		    confirmed_at = CASE WHEN $4::text IN ('confirmed', 'overpaid') THEN COALESCE(confirmed_at, NOW()) ELSE confirmed_at END,
		    updated_at = NOW()
		WHERE id = $1
	`, invoiceID, receivedSats, confirmedSats, newStatus)
	if err != nil {
		return WalletImpact{}, false, err
	}

	// Idempotent ledger credit on confirmed payments (keyed per canonical block_hash so re-orgs + re-mines stay balanced)
	if confirmedSats > 0 && (newStatus == "confirmed" || newStatus == "overpaid") {
		pRows, err := tx.Query(ctx, `
			SELECT ip.txid, ip.vout, ip.amount_sats, COALESCE(bt.block_hash, '')
			FROM invoice_payments ip
			LEFT JOIN blockchain_transactions bt ON bt.network = ip.network AND bt.txid = ip.txid
			WHERE ip.invoice_id = $1 AND ip.confirmations >= $2 AND ip.status = 'confirmed'
		`, invoiceID, requiredConfs)
		if err == nil {
			type confPay struct {
				txid      string
				vout      int
				amt       int64
				blockHash string
			}
			var cps []confPay
			for pRows.Next() {
				var cp confPay
				if pRows.Scan(&cp.txid, &cp.vout, &cp.amt, &cp.blockHash) == nil {
					cps = append(cps, cp)
				}
			}
			pRows.Close()
			for _, cp := range cps {
				_, _ = tx.Exec(ctx, `
					INSERT INTO ledger_entries (network, merchant_id, wallet_id, entry_type, reference_type, reference_id, txid, amount_sats, idempotency_key)
					VALUES ($1,$2,$3,'invoice_payment_confirmed','invoice',$4,$5,$6,$7)
					ON CONFLICT (idempotency_key) DO NOTHING
				`, network, merchantID, walletID, pubID, cp.txid, cp.amt, fmt.Sprintf("inv_conf:%s:%s:%s:%d:%s", network, pubID, cp.txid, cp.vout, cp.blockHash))
			}
		}
	}

	remainingSats := int64(0)
	if requiredSats > receivedSats {
		remainingSats = requiredSats - receivedSats
	}
	overpaidSats := int64(0)
	if receivedSats > requiredSats {
		overpaidSats = receivedSats - requiredSats
	}
	changed := newStatus != prevStatus || receivedSats != prevReceivedSats || confirmedSats != prevConfirmedSats

	if newStatus != prevStatus {
		eventType := ""
		switch newStatus {
		case "detected":
			eventType = "payment.detected"
		case "confirming":
			eventType = "payment.confirming"
		case "confirmed":
			eventType = "payment.confirmed"
		case "underpaid":
			eventType = "payment.underpaid"
		case "overpaid":
			eventType = "payment.overpaid"
		case "expired":
			eventType = "invoice.expired"
		case "late_payment":
			eventType = "payment.late"
		}
		if eventType != "" {
			_ = EnqueueWebhookEventTx(ctx, tx, merchantID, network, eventType, pubID, map[string]any{
				"invoice_id":     pubID,
				"status":         newStatus,
				"required_sats":  requiredSats,
				"received_sats":  receivedSats,
				"confirmed_sats": confirmedSats,
				"remaining_sats": remainingSats,
				"overpaid_sats":  overpaidSats,
			})
		}
	}

	return WalletImpact{
		WalletID:        walletID,
		MerchantID:      merchantID,
		Status:          newStatus,
		InvoicePublicID: pubID,
		InvoiceStatus:   newStatus,
		RequiredSats:    requiredSats,
		ReceivedSats:    receivedSats,
		ConfirmedSats:   confirmedSats,
		RemainingSats:   remainingSats,
		OverpaidSats:    overpaidSats,
	}, changed, nil
}

// RollbackToAncestorAtomic reverses canonical blocks, UTXOs, invoice payments, and ledger entries above ancestorHeight during a chain reorg.
func (r *Repository) RollbackToAncestorAtomic(ctx context.Context, network string, ancestorHeight int, ancestorHash string) ([]uuid.UUID, []string, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		UPDATE blocks SET is_canonical = FALSE
		WHERE network = $1 AND height > $2 AND is_canonical = TRUE
	`, network, ancestorHeight); err != nil {
		return nil, nil, err
	}

	var impactedWallets []uuid.UUID
	wRows, err := tx.Query(ctx, `
		SELECT DISTINCT wallet_id FROM utxos WHERE network = $1 AND block_height > $2
	`, network, ancestorHeight)
	if err == nil {
		for wRows.Next() {
			var wid uuid.UUID
			if wRows.Scan(&wid) == nil {
				impactedWallets = append(impactedWallets, wid)
			}
		}
		wRows.Close()
	}

	var rolledBackTxids []string
	tRows, err := tx.Query(ctx, `
		UPDATE blockchain_transactions
		SET block_hash = NULL, block_height = NULL, confirmations = 0, status = 'reorged', updated_at = NOW()
		WHERE network = $1 AND block_height > $2
		RETURNING txid
	`, network, ancestorHeight)
	if err != nil {
		return nil, nil, err
	}
	for tRows.Next() {
		var txid string
		if tRows.Scan(&txid) == nil {
			rolledBackTxids = append(rolledBackTxids, txid)
		}
	}
	tRows.Close()

	// Unspend UTXOs spent in orphaned blocks
	if _, err := tx.Exec(ctx, `
		UPDATE utxos
		SET is_spent = FALSE, spent_by_txid = NULL, spent_at_height = NULL, updated_at = NOW()
		WHERE network = $1 AND spent_at_height > $2
	`, network, ancestorHeight); err != nil {
		return nil, nil, err
	}

	// Remove UTXOs created strictly in orphaned blocks
	if _, err := tx.Exec(ctx, `
		DELETE FROM utxos WHERE network = $1 AND block_height > $2
	`, network, ancestorHeight); err != nil {
		return nil, nil, err
	}

	// Update remaining canonical UTXOs confirmations
	if _, err := tx.Exec(ctx, `
		UPDATE utxos SET confirmations = GREATEST(1, ($2 - block_height) + 1), updated_at = NOW()
		WHERE network = $1 AND block_height IS NOT NULL AND block_height <= $2
	`, network, ancestorHeight); err != nil {
		return nil, nil, err
	}

	// Roll back invoice_payments from orphaned blocks and reconcile affected invoices
	var invIDs []uuid.UUID
	ipRows, err := tx.Query(ctx, `
		UPDATE invoice_payments
		SET block_height = NULL, confirmations = 0, status = 'reorged', confirmed_at = NULL, updated_at = NOW()
		WHERE network = $1 AND block_height > $2
		RETURNING invoice_id
	`, network, ancestorHeight)
	if err == nil {
		seen := make(map[uuid.UUID]bool)
		for ipRows.Next() {
			var id uuid.UUID
			if ipRows.Scan(&id) == nil && !seen[id] {
				seen[id] = true
				invIDs = append(invIDs, id)
			}
		}
		ipRows.Close()
	}

	for _, invID := range invIDs {
		if _, _, err := reconcileInvoiceStatusTx(ctx, tx, network, invID); err != nil {
			return nil, nil, fmt.Errorf("reconcile invoice %s on rollback: %w", invID, err)
		}
	}

	// Roll back withdrawals confirmed in orphaned blocks
	_, _ = tx.Exec(ctx, `
		UPDATE withdrawals w
		SET status = 'broadcast', confirmations = 0, confirmed_at = NULL, updated_at = NOW()
		FROM blockchain_transactions bt
		WHERE w.network = $1 AND w.txid = bt.txid AND bt.network = $1 AND bt.status = 'reorged'
	`, network)

	_, _ = tx.Exec(ctx, `
		UPDATE platform_fee_records p
		SET status = 'broadcast', confirmations = 0, confirmed_at = NULL, updated_at = NOW()
		FROM blockchain_transactions bt
		WHERE p.network = $1 AND p.txid = bt.txid AND bt.network = $1 AND bt.status = 'reorged'
	`, network)

	// Append immutable reorg_reversal entries for any ledger entries tied to rolled-back transactions
	if len(rolledBackTxids) > 0 {
		_, _ = tx.Exec(ctx, `
			INSERT INTO ledger_entries (network, merchant_id, wallet_id, entry_type, reference_type, reference_id, txid, amount_sats, idempotency_key)
			SELECT network, merchant_id, wallet_id, 'reorg_reversal', reference_type, reference_id, txid, -amount_sats,
			       'reorg_rev:' || id::text
			FROM ledger_entries
			WHERE network = $1 AND txid = ANY($2) AND entry_type <> 'reorg_reversal'
			ON CONFLICT (idempotency_key) DO NOTHING
		`, network, rolledBackTxids)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE sync_checkpoints SET last_height = $2, last_block_hash = $3, updated_at = NOW()
		WHERE network = $1
	`, network, ancestorHeight, ancestorHash); err != nil {
		return nil, nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	return impactedWallets, rolledBackTxids, nil
}

func (r *Repository) HandleTxConflictsAtomic(ctx context.Context, network string, itx IndexedTx) ([]uuid.UUID, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var impacted []uuid.UUID
	for _, in := range itx.Inputs {
		if in.PrevTxID == "" {
			continue
		}
		rows, err := tx.Query(ctx, `
			SELECT DISTINCT ti.txid
			FROM transaction_inputs ti
			JOIN blockchain_transactions bt ON bt.network = ti.network AND bt.txid = ti.txid
			WHERE ti.network = $1 AND ti.prev_txid = $2 AND ti.prev_vout = $3
			  AND ti.txid <> $4 AND bt.status = 'mempool'
		`, network, in.PrevTxID, in.PrevVout, itx.TxID)
		if err != nil {
			continue
		}
		var conflictTxids []string
		for rows.Next() {
			var ctxid string
			if rows.Scan(&ctxid) == nil {
				conflictTxids = append(conflictTxids, ctxid)
			}
		}
		rows.Close()

		for _, ctxid := range conflictTxids {
			_, _ = tx.Exec(ctx, `UPDATE blockchain_transactions SET status = 'conflicted', updated_at = NOW() WHERE network = $1 AND txid = $2`, network, ctxid)
			_, _ = tx.Exec(ctx, `DELETE FROM utxos WHERE network = $1 AND txid = $2 AND block_height IS NULL`, network, ctxid)

			ipRows, err := tx.Query(ctx, `
				UPDATE invoice_payments SET status = 'conflicted', updated_at = NOW()
				WHERE network = $1 AND txid = $2 AND block_height IS NULL
				RETURNING invoice_id
			`, network, ctxid)
			if err == nil {
				var invIDs []uuid.UUID
				for ipRows.Next() {
					var id uuid.UUID
					if ipRows.Scan(&id) == nil {
						invIDs = append(invIDs, id)
					}
				}
				ipRows.Close()
				for _, id := range invIDs {
					_, _, _ = reconcileInvoiceStatusTx(ctx, tx, network, id)
				}
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return impacted, nil
}

func (r *Repository) ListWalletTransactions(ctx context.Context, walletID uuid.UUID, network string, limit int) ([]TransactionListItem, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.pool.Query(ctx, `
		SELECT bt.id, bt.txid, bt.block_hash, bt.block_height, bt.confirmations, bt.fee_sats, bt.vsize, bt.status,
		       COALESCE(MAX(to_out.address), ''),
		       COALESCE((SELECT ti.address FROM transaction_inputs ti WHERE ti.network = bt.network AND ti.txid = bt.txid AND ti.address <> '' LIMIT 1), ''),
		       COALESCE(MAX(inv.public_id), ''),
		       COALESCE(SUM(CASE WHEN to_out.wallet_id = $1 THEN to_out.value_sats ELSE 0 END), 0),
		       bt.first_seen_at
		FROM blockchain_transactions bt
		JOIN transaction_outputs to_out ON to_out.network = bt.network AND to_out.txid = bt.txid
		LEFT JOIN invoices inv ON inv.id = to_out.invoice_id
		WHERE bt.network = $2
		  AND (to_out.wallet_id = $1 OR EXISTS (
		      SELECT 1 FROM withdrawals w WHERE w.network = bt.network AND w.txid = bt.txid AND w.wallet_id = $1
		  ))
		GROUP BY bt.id, bt.txid, bt.block_hash, bt.block_height, bt.confirmations, bt.fee_sats, bt.vsize, bt.status, bt.first_seen_at
		ORDER BY bt.first_seen_at DESC
		LIMIT $3
	`, walletID, network, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []TransactionListItem
	for rows.Next() {
		var item TransactionListItem
		var receivedSum int64
		if err := rows.Scan(
			&item.ID, &item.TxID, &item.BlockHash, &item.BlockHeight, &item.Confirmations, &item.FeeSats, &item.VSize, &item.Status,
			&item.Address, &item.SenderAddress, &item.InvoiceID, &receivedSum, &item.Timestamp,
		); err != nil {
			return nil, err
		}
		// Check if this tx is a withdrawal from our wallet
		var wdAmt int64
		var wdDest string
		if err := r.pool.QueryRow(ctx, `
			SELECT amount_sats, destination_address FROM withdrawals WHERE network = $1 AND txid = $2 AND wallet_id = $3 LIMIT 1
		`, network, item.TxID, walletID).Scan(&wdAmt, &wdDest); err == nil {
			item.Direction = "outgoing"
			item.AmountSats = wdAmt
			item.Address = wdDest
		} else {
			item.Direction = "incoming"
			item.AmountSats = receivedSum
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// Keep reference to address package unused import check safe
var _ = address.ValidateAddressForNetwork
