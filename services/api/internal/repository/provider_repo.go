package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
)

type ProviderHealthInput struct {
	Network        string
	Name           string
	Kind           string
	EndpointLabel  string
	Priority       int
	SupportsWS     bool
	SupportsScan   bool
	Status         string
	Score          int
	BlockHeight    int64
	TipHash        string
	LagBlocks      int64
	LatencyMS      int
	WSConnected    bool
	HashConsistent bool
	CircuitState   string
	RequestsTotal  int64
	RequestsFailed int64
	RateLimitHits  int64
	ErrorMessage   string
}

type ProviderFailoverRecord struct {
	ID             uuid.UUID `json:"id"`
	Network        string    `json:"network"`
	FromProvider   string    `json:"from_provider"`
	ToProvider     string    `json:"to_provider"`
	Reason         string    `json:"reason"`
	FromScore      int       `json:"from_score"`
	ToScore        int       `json:"to_score"`
	VerifiedHeight int64     `json:"verified_height"`
	CreatedAt      time.Time `json:"created_at"`
}

type ReconciliationJobRecord struct {
	ID                   uuid.UUID  `json:"id"`
	Network              string     `json:"network"`
	TriggerReason        string     `json:"trigger_reason"`
	ProviderName         string     `json:"provider_name"`
	Status               string     `json:"status"`
	AddressesChecked     int        `json:"addresses_checked"`
	TxsDiscovered        int        `json:"txs_discovered"`
	ConfirmationsUpdated int        `json:"confirmations_updated"`
	ErrorMessage         string     `json:"error_message,omitempty"`
	StartedAt            time.Time  `json:"started_at"`
	FinishedAt           *time.Time `json:"finished_at,omitempty"`
}

func (r *Repository) PersistProviderHealth(ctx context.Context, in ProviderHealthInput) error {
	var providerID uuid.UUID
	err := r.pool.QueryRow(ctx, `
		INSERT INTO bitcoin_providers (network, name, kind, endpoint_label, priority, supports_ws, supports_block_scan, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
		ON CONFLICT (network, name) DO UPDATE SET
			kind = EXCLUDED.kind,
			endpoint_label = EXCLUDED.endpoint_label,
			priority = EXCLUDED.priority,
			supports_ws = EXCLUDED.supports_ws,
			supports_block_scan = EXCLUDED.supports_block_scan,
			updated_at = NOW()
		RETURNING id
	`, in.Network, in.Name, in.Kind, in.EndpointLabel, in.Priority, in.SupportsWS, in.SupportsScan).Scan(&providerID)
	if err != nil {
		return err
	}

	if _, err := r.pool.Exec(ctx, `
		INSERT INTO provider_health (
			provider_id, network, provider_name, status, score, block_height, tip_hash,
			lag_blocks, latency_ms, ws_connected, hash_consistent, circuit_state, error_message
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
	`, providerID, in.Network, in.Name, in.Status, in.Score, in.BlockHeight, in.TipHash,
		in.LagBlocks, in.LatencyMS, in.WSConnected, in.HashConsistent, in.CircuitState, in.ErrorMessage); err != nil {
		return err
	}

	_, _ = r.pool.Exec(ctx, `
		INSERT INTO provider_metrics (provider_id, network, provider_name, requests_total, requests_failed, rate_limit_hits, avg_latency_ms)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
	`, providerID, in.Network, in.Name, in.RequestsTotal, in.RequestsFailed, in.RateLimitHits, in.LatencyMS)

	return nil
}

func (r *Repository) RecordProviderFailover(ctx context.Context, network, fromProv, toProv, reason string, fromScore, toScore int, verifiedHeight int64) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO provider_failover_events (network, from_provider, to_provider, reason, from_score, to_score, verified_height)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
	`, network, fromProv, toProv, reason, fromScore, toScore, verifiedHeight)
	return err
}

func (r *Repository) ListRecentFailoverEvents(ctx context.Context, network string, limit int) ([]ProviderFailoverRecord, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, network, from_provider, to_provider, reason, from_score, to_score, verified_height, created_at
		FROM provider_failover_events
		WHERE network = $1
		ORDER BY created_at DESC
		LIMIT $2
	`, network, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProviderFailoverRecord
	for rows.Next() {
		var rec ProviderFailoverRecord
		if err := rows.Scan(&rec.ID, &rec.Network, &rec.FromProvider, &rec.ToProvider, &rec.Reason, &rec.FromScore, &rec.ToScore, &rec.VerifiedHeight, &rec.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *Repository) UpdateBlockchainCheckpoint(ctx context.Context, network string, height int64, blockHash, activeProvider string) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO blockchain_checkpoints (network, verified_height, verified_block_hash, active_provider, last_reconciled_at, updated_at)
		VALUES ($1, $2, $3, $4, NOW(), NOW())
		ON CONFLICT (network) DO UPDATE SET
			verified_height = GREATEST(blockchain_checkpoints.verified_height, EXCLUDED.verified_height),
			verified_block_hash = CASE WHEN EXCLUDED.verified_height >= blockchain_checkpoints.verified_height AND EXCLUDED.verified_block_hash <> '' THEN EXCLUDED.verified_block_hash ELSE blockchain_checkpoints.verified_block_hash END,
			active_provider = EXCLUDED.active_provider,
			last_reconciled_at = NOW(),
			updated_at = NOW()
	`, network, height, blockHash, activeProvider)
	return err
}

func (r *Repository) SyncMonitoredAddresses(ctx context.Context, network string) error {
	// Monitor only relevant addresses instead of every pre-derived gap-limit address:
	// - used addresses (to track confirmations/spends/re-deposits)
	// - derivation_index = 0 (primary deposit & change addresses)
	// - addresses linked to active/pending invoices
	// - change or platform fee addresses referenced by pending/broadcast/confirming withdrawals
	_, err := r.pool.Exec(ctx, `
		WITH active_addrs AS (
			SELECT wa.address, wa.wallet_id, inv.id AS invoice_id, wa.address_role
			FROM wallet_addresses wa
			LEFT JOIN invoices inv ON inv.wallet_address_id = wa.id
			WHERE wa.network = $1
			  AND (
			      wa.is_used = TRUE
			      OR wa.derivation_index = 0
			      OR (inv.id IS NOT NULL AND inv.status IN ('pending', 'detected', 'confirming', 'underpaid'))
			      OR wa.address IN (
			          SELECT change_address FROM withdrawals
			          WHERE network = $1 AND change_address <> '' AND status IN ('pending_signature', 'broadcast', 'confirming')
			          UNION
			          SELECT platform_fee_address FROM withdrawals
			          WHERE network = $1 AND platform_fee_address <> '' AND status IN ('pending_signature', 'broadcast', 'confirming')
			      )
			  )
		)
		INSERT INTO monitored_addresses (network, address, wallet_id, invoice_id, address_role, is_active, updated_at)
		SELECT $1, address, wallet_id, invoice_id, address_role, TRUE, NOW()
		FROM active_addrs
		ON CONFLICT (network, address) DO UPDATE SET
			invoice_id = COALESCE(EXCLUDED.invoice_id, monitored_addresses.invoice_id),
			is_active = TRUE,
			updated_at = NOW()
	`, network)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `
		UPDATE monitored_addresses ma
		SET is_active = FALSE, updated_at = NOW()
		WHERE ma.network = $1
		  AND ma.is_active = TRUE
		  AND NOT EXISTS (
		      SELECT 1
		      FROM wallet_addresses wa
		      LEFT JOIN invoices inv ON inv.wallet_address_id = wa.id
		      WHERE wa.network = $1
		        AND wa.address = ma.address
		        AND (
		            wa.is_used = TRUE
		            OR wa.derivation_index = 0
		            OR (inv.id IS NOT NULL AND inv.status IN ('pending', 'detected', 'confirming', 'underpaid'))
		            OR wa.address IN (
		                SELECT change_address FROM withdrawals
		                WHERE network = $1 AND change_address <> '' AND status IN ('pending_signature', 'broadcast', 'confirming')
		                UNION
		                SELECT platform_fee_address FROM withdrawals
		                WHERE network = $1 AND platform_fee_address <> '' AND status IN ('pending_signature', 'broadcast', 'confirming')
		            )
		        )
		  )
	`, network)
	return err
}

func (r *Repository) ListMonitoredAddresses(ctx context.Context, network string, limit int) ([]string, error) {
	if limit <= 0 || limit > 5000 {
		limit = 200
	}
	// Prioritize active/pending invoice addresses, then least-recently-checked addresses.
	rows, err := r.pool.Query(ctx, `
		SELECT ma.address
		FROM monitored_addresses ma
		LEFT JOIN invoices inv ON inv.id = ma.invoice_id
		WHERE ma.network = $1 AND ma.is_active = TRUE
		ORDER BY
			CASE WHEN inv.status IN ('pending', 'detected', 'confirming', 'underpaid') THEN 0
			     WHEN ma.address_role = 'general' THEN 1
			     ELSE 2 END,
			ma.last_checked_at ASC NULLS FIRST
		LIMIT $2
	`, network, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var addr string
		if err := rows.Scan(&addr); err == nil {
			out = append(out, addr)
		}
	}
	return out, rows.Err()
}

func (r *Repository) MarkMonitoredAddressChecked(ctx context.Context, network, addr, lastTxid string) {
	_, _ = r.pool.Exec(ctx, `
		UPDATE monitored_addresses
		SET last_checked_at = NOW(),
		    last_seen_txid = CASE WHEN $3 <> '' THEN $3 ELSE last_seen_txid END,
		    updated_at = NOW()
		WHERE network = $1 AND address = $2
	`, network, addr, lastTxid)
}

func (r *Repository) CountMonitoredAddresses(ctx context.Context, network string) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM monitored_addresses WHERE network = $1 AND is_active = TRUE`, network).Scan(&n)
	return n, err
}

func (r *Repository) CountPendingBlockchainTxs(ctx context.Context, network string) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM blockchain_transactions WHERE network = $1 AND status IN ('mempool', 'confirming')`, network).Scan(&n)
	return n, err
}

func (r *Repository) ListPendingTxIDsForReconcile(ctx context.Context, network string, limit int) ([]string, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.pool.Query(ctx, `
		SELECT txid FROM (
			SELECT txid, updated_at FROM blockchain_transactions WHERE network = $1 AND status IN ('mempool', 'confirming')
			UNION
			SELECT txid, updated_at FROM withdrawals WHERE network = $1 AND txid <> '' AND status IN ('broadcast', 'confirming')
		) q
		ORDER BY updated_at ASC
		LIMIT $2
	`, network, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var txid string
		if rows.Scan(&txid) == nil && txid != "" {
			out = append(out, txid)
		}
	}
	return out, rows.Err()
}

func (r *Repository) RecordTransactionEventIdempotent(
	ctx context.Context,
	network, txid, eventType, providerName string,
	blockHeight *int64,
	blockHash string,
	payload map[string]any,
	idempotencyKey string,
) (bool, error) {
	if payload == nil {
		payload = map[string]any{}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return false, err
	}
	tag, err := r.pool.Exec(ctx, `
		INSERT INTO transaction_events (network, txid, event_type, provider_name, block_height, block_hash, payload, idempotency_key, processed_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NOW())
		ON CONFLICT (idempotency_key) DO NOTHING
	`, network, txid, eventType, providerName, blockHeight, blockHash, raw, idempotencyKey)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

func (r *Repository) RecordBitcoinTxObservation(
	ctx context.Context,
	network, txid, providerName string,
	blockHeight *int64,
	blockHash string,
	confirmations int,
	status string,
	feeSats int64,
	vsize int,
) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO bitcoin_transactions (network, txid, provider_name, block_height, block_hash, confirmations, status, fee_sats, vsize, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NOW())
		ON CONFLICT (network, txid) DO UPDATE SET
			provider_name = EXCLUDED.provider_name,
			block_height = COALESCE(EXCLUDED.block_height, bitcoin_transactions.block_height),
			block_hash = CASE WHEN EXCLUDED.block_hash <> '' THEN EXCLUDED.block_hash ELSE bitcoin_transactions.block_hash END,
			confirmations = GREATEST(bitcoin_transactions.confirmations, EXCLUDED.confirmations),
			status = EXCLUDED.status,
			updated_at = NOW()
	`, network, txid, providerName, blockHeight, blockHash, confirmations, status, feeSats, vsize)
	if err != nil {
		return err
	}
	if blockHeight != nil && blockHash != "" && confirmations > 0 {
		_, _ = r.pool.Exec(ctx, `
			INSERT INTO transaction_confirmations (network, txid, block_height, block_hash, confirmations, verified_by_provider)
			VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (network, txid, block_hash, confirmations) DO NOTHING
		`, network, txid, *blockHeight, blockHash, confirmations, providerName)
	}
	return nil
}

func (r *Repository) StartReconciliationJob(ctx context.Context, network, triggerReason, providerName string) (uuid.UUID, error) {
	var id uuid.UUID
	err := r.pool.QueryRow(ctx, `
		INSERT INTO reconciliation_jobs (network, trigger_reason, provider_name, status)
		VALUES ($1,$2,$3,'running')
		RETURNING id
	`, network, triggerReason, providerName).Scan(&id)
	return id, err
}

func (r *Repository) FinishReconciliationJob(ctx context.Context, id uuid.UUID, status string, addrsChecked, txsFound, confsUpdated int, errMsg string) {
	if len(errMsg) > 300 {
		errMsg = errMsg[:300]
	}
	_, _ = r.pool.Exec(ctx, `
		UPDATE reconciliation_jobs
		SET status = $2, addresses_checked = $3, txs_discovered = $4, confirmations_updated = $5,
		    error_message = $6, finished_at = NOW()
		WHERE id = $1
	`, id, status, addrsChecked, txsFound, confsUpdated, errMsg)
}

func (r *Repository) ListRecentReconciliationJobs(ctx context.Context, network string, limit int) ([]ReconciliationJobRecord, error) {
	if limit <= 0 || limit > 30 {
		limit = 10
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, network, trigger_reason, provider_name, status, addresses_checked, txs_discovered, confirmations_updated, error_message, started_at, finished_at
		FROM reconciliation_jobs
		WHERE network = $1
		ORDER BY started_at DESC
		LIMIT $2
	`, network, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ReconciliationJobRecord
	for rows.Next() {
		var rec ReconciliationJobRecord
		if err := rows.Scan(&rec.ID, &rec.Network, &rec.TriggerReason, &rec.ProviderName, &rec.Status, &rec.AddressesChecked, &rec.TxsDiscovered, &rec.ConfirmationsUpdated, &rec.ErrorMessage, &rec.StartedAt, &rec.FinishedAt); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// ReconcileConfirmedTxAtomic updates a confirmed/confirming tx observed from a hosted provider
// and reconciles its UTXOs, invoices, ledger entries, withdrawals, and webhooks idempotently.
func (r *Repository) ReconcileConfirmedTxAtomic(ctx context.Context, network string, blockHash *string, blockHeight *int, confirmations int, blockTime time.Time, itx IndexedTx) ([]WalletImpact, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if blockHash != nil && blockHeight != nil && *blockHash != "" && *blockHeight >= 0 {
		if _, err := tx.Exec(ctx, `
			INSERT INTO blocks (network, block_hash, height, prev_block_hash, block_time, is_canonical)
			VALUES ($1, $2, $3, '', $4, TRUE)
			ON CONFLICT (network, block_hash) DO UPDATE SET
				height = EXCLUDED.height,
				is_canonical = TRUE,
				indexed_at = NOW()
		`, network, *blockHash, *blockHeight, blockTime); err != nil {
			return nil, err
		}
	}

	impacts, err := applyTxUpdatesTx(ctx, tx, network, blockHash, blockHeight, confirmations, blockTime, itx)
	if err != nil {
		return nil, err
	}

	// Ensure any matching invoice_payments receive exact updated confirmation counts.
	if blockHeight != nil && confirmations > 0 {
		var invIDs []uuid.UUID
		rows, err := tx.Query(ctx, `
			UPDATE invoice_payments ip
			SET confirmations = GREATEST(ip.confirmations, $3),
			    block_height = COALESCE(ip.block_height, $4),
			    status = CASE WHEN GREATEST(ip.confirmations, $3) >= inv.required_confirmations THEN 'confirmed' ELSE 'confirming' END,
			    confirmed_at = CASE WHEN GREATEST(ip.confirmations, $3) >= inv.required_confirmations THEN COALESCE(ip.confirmed_at, NOW()) ELSE ip.confirmed_at END,
			    updated_at = NOW()
			FROM invoices inv
			WHERE ip.invoice_id = inv.id AND ip.network = $1 AND ip.txid = $2
			RETURNING ip.invoice_id
		`, network, itx.TxID, confirmations, *blockHeight)
		if err == nil {
			seen := make(map[uuid.UUID]bool)
			for rows.Next() {
				var id uuid.UUID
				if rows.Scan(&id) == nil && !seen[id] {
					seen[id] = true
					invIDs = append(invIDs, id)
				}
			}
			rows.Close()
		}
		for _, invID := range invIDs {
			if imp, changed, recErr := reconcileInvoiceStatusTx(ctx, tx, network, invID); recErr == nil && changed {
				impacts = append(impacts, imp)
			}
		}

		// Reconcile matching withdrawals as well.
		var wID uuid.UUID
		var wPubID, wStatus string
		var wMerchantID, wWalletID uuid.UUID
		var wAmt, wFee, wPFee int64
		wErr := tx.QueryRow(ctx, `
			UPDATE withdrawals
			SET confirmations = GREATEST(confirmations, $3),
			    status = CASE WHEN GREATEST(confirmations, $3) >= 1 THEN 'confirmed' ELSE 'confirming' END,
			    confirmed_at = CASE WHEN GREATEST(confirmations, $3) >= 1 THEN COALESCE(confirmed_at, NOW()) ELSE confirmed_at END,
			    updated_at = NOW()
			WHERE network = $1 AND txid = $2 AND status IN ('broadcast', 'confirming')
			RETURNING id, public_id, merchant_id, wallet_id, amount_sats, fee_sats, platform_fee_sats, status
		`, network, itx.TxID, confirmations).Scan(&wID, &wPubID, &wMerchantID, &wWalletID, &wAmt, &wFee, &wPFee, &wStatus)
		if wErr == nil && wStatus == "confirmed" {
			_, _ = tx.Exec(ctx, `
				UPDATE platform_fee_records
				SET confirmations = GREATEST(confirmations, $2), status = 'confirmed',
				    confirmed_at = COALESCE(confirmed_at, NOW()), updated_at = NOW()
				WHERE withdrawal_id = $1
			`, wID, confirmations)
			_, _ = tx.Exec(ctx, `
				INSERT INTO ledger_entries (network, merchant_id, wallet_id, entry_type, reference_type, reference_id, txid, amount_sats, idempotency_key)
				VALUES ($1,$2,$3,'withdrawal_confirmed','withdrawal',$4,$5,$6,$7)
				ON CONFLICT (idempotency_key) DO NOTHING
			`, network, wMerchantID, wWalletID, wPubID, itx.TxID, -wAmt, fmt.Sprintf("wd_conf:%s:%s", network, itx.TxID))
			if wFee > 0 {
				_, _ = tx.Exec(ctx, `
					INSERT INTO ledger_entries (network, merchant_id, wallet_id, entry_type, reference_type, reference_id, txid, amount_sats, idempotency_key)
					VALUES ($1,$2,$3,'fee_expense','withdrawal',$4,$5,$6,$7)
					ON CONFLICT (idempotency_key) DO NOTHING
				`, network, wMerchantID, wWalletID, wPubID, itx.TxID, -wFee, fmt.Sprintf("wd_fee:%s:%s", network, itx.TxID))
			}
			if wPFee > 0 {
				_, _ = tx.Exec(ctx, `
					INSERT INTO ledger_entries (network, merchant_id, wallet_id, entry_type, reference_type, reference_id, txid, amount_sats, idempotency_key)
					VALUES ($1,$2,$3,'fee_expense','withdrawal',$4,$5,$6,$7)
					ON CONFLICT (idempotency_key) DO NOTHING
				`, network, wMerchantID, wWalletID, wPubID, itx.TxID, -wPFee, fmt.Sprintf("wd_pfee:%s:%s", network, itx.TxID))
			}
			_ = EnqueueWebhookEventTx(ctx, tx, wMerchantID, network, "withdrawal.confirmed", wPubID, map[string]any{
				"withdrawal_id":     wPubID,
				"txid":              itx.TxID,
				"amount_sats":       wAmt,
				"fee_sats":          wFee,
				"platform_fee_sats": wPFee,
				"confirmations":     confirmations,
				"status":            "confirmed",
			})
			impacts = append(impacts, WalletImpact{WalletID: wWalletID, MerchantID: wMerchantID, TxID: itx.TxID, Status: "confirmed"})
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return impacts, nil
}
