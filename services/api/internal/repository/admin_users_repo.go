package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var (
	ErrUserNotFound      = errors.New("user not found")
	ErrCannotModifyAdmin = errors.New("cannot suspend admin account")
	ErrCannotModifySelf  = errors.New("cannot modify own account status")
)

type AdminUsersSummary struct {
	TotalUsers           int   `json:"total_users"`
	ActiveUsers          int   `json:"active_users"`
	SuspendedUsers       int   `json:"suspended_users"`
	WalletsConnected     int   `json:"wallets_connected"`
	TotalConfirmedSats   int64 `json:"total_confirmed_sats"`
	TotalUnconfirmedSats int64 `json:"total_unconfirmed_sats"`
	TotalInvoices        int   `json:"total_invoices"`
	TotalWithdrawals     int   `json:"total_withdrawals"`
	TotalPlatformFeeSats int64 `json:"total_platform_fee_sats"`
}

type AdminUserRow struct {
	ID                  uuid.UUID  `json:"id"`
	Email               string     `json:"email"`
	EmailVerified       bool       `json:"email_verified"`
	FullName            string     `json:"full_name"`
	Status              string     `json:"status"`
	IsAdmin             bool       `json:"is_admin"`
	CreatedAt           time.Time  `json:"created_at"`
	MerchantID          *uuid.UUID `json:"merchant_id"`
	MerchantName        string     `json:"merchant_name"`
	HasWallet           bool       `json:"has_wallet"`
	WalletLabel         string     `json:"wallet_label"`
	MasterFingerprint   string     `json:"master_fingerprint"`
	WalletCreatedAt     *time.Time `json:"wallet_created_at"`
	ConfirmedSats       int64      `json:"confirmed_sats"`
	UnconfirmedSats     int64      `json:"unconfirmed_sats"`
	TotalBalanceSats    int64      `json:"total_balance_sats"`
	InvoiceCount        int        `json:"invoice_count"`
	PaidInvoiceCount    int        `json:"paid_invoice_count"`
	WithdrawalCount     int        `json:"withdrawal_count"`
	PlatformFeePaidSats int64      `json:"platform_fee_paid_sats"`
	ActiveAPIKeys       int        `json:"active_api_keys"`
	ActiveSessions      int        `json:"active_sessions"`
	LastSeenAt          *time.Time `json:"last_seen_at"`
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// EscapeLikePattern escapes LIKE/ILIKE wildcards and escape chars so user search input
// is treated strictly as literal substring text.
func EscapeLikePattern(s string) string {
	return likeEscaper.Replace(s)
}

func (r *Repository) GetAdminUsersReport(
	ctx context.Context,
	network, statusFilter, walletFilter, search string,
	limit, offset int,
) (AdminUsersSummary, []AdminUserRow, int, error) {
	if limit <= 0 || limit > 500 {
		limit = 250
	}
	if offset < 0 || offset > 100000 {
		offset = 0
	}

	trimmedSearch := strings.TrimSpace(search)
	searchRunes := []rune(trimmedSearch)
	if len(searchRunes) > 100 {
		trimmedSearch = string(searchRunes[:100])
	}
	likePattern := ""
	if trimmedSearch != "" {
		likePattern = "%" + EscapeLikePattern(trimmedSearch) + "%"
	}

	var summary AdminUsersSummary
	err := r.pool.QueryRow(ctx, `
		SELECT
			(SELECT COUNT(*)::int FROM users),
			(SELECT COUNT(*)::int FROM users WHERE status = 'active'),
			(SELECT COUNT(*)::int FROM users WHERE status = 'suspended'),
			(SELECT COUNT(DISTINCT user_id)::int FROM wallets WHERE network = $1 AND archived_at IS NULL),
			(SELECT COALESCE(SUM(CASE WHEN confirmations >= 1 THEN amount_sats ELSE 0 END), 0)::bigint FROM utxos WHERE network = $1 AND is_spent = FALSE),
			(SELECT COALESCE(SUM(CASE WHEN confirmations = 0 THEN amount_sats ELSE 0 END), 0)::bigint FROM utxos WHERE network = $1 AND is_spent = FALSE),
			(SELECT COUNT(*)::int FROM invoices WHERE network = $1),
			(SELECT COUNT(*)::int FROM withdrawals WHERE network = $1),
			(SELECT COALESCE(SUM(fee_sats), 0)::bigint FROM platform_fee_records WHERE network = $1 AND status IN ('broadcast', 'confirming', 'confirmed'))
	`, network).Scan(
		&summary.TotalUsers,
		&summary.ActiveUsers,
		&summary.SuspendedUsers,
		&summary.WalletsConnected,
		&summary.TotalConfirmedSats,
		&summary.TotalUnconfirmedSats,
		&summary.TotalInvoices,
		&summary.TotalWithdrawals,
		&summary.TotalPlatformFeeSats,
	)
	if err != nil {
		return AdminUsersSummary{}, nil, 0, err
	}

	var totalFiltered int
	err = r.pool.QueryRow(ctx, `
		SELECT COUNT(*)::int
		FROM users u
		LEFT JOIN merchants m ON m.user_id = u.id AND m.network = $1
		LEFT JOIN wallets w ON w.user_id = u.id AND w.network = $1 AND w.is_active = TRUE AND w.archived_at IS NULL
		WHERE ($2 = '' OR u.status = $2)
		  AND ($3 = '' OR ($3 = 'connected' AND w.id IS NOT NULL) OR ($3 = 'none' AND w.id IS NULL))
		  AND ($4 = '' OR u.email ILIKE $4 ESCAPE '\' OR u.full_name ILIKE $4 ESCAPE '\' OR COALESCE(m.name, '') ILIKE $4 ESCAPE '\' OR COALESCE(w.master_fingerprint, '') ILIKE $4 ESCAPE '\')
	`, network, strings.TrimSpace(statusFilter), strings.TrimSpace(walletFilter), likePattern).Scan(&totalFiltered)
	if err != nil {
		return AdminUsersSummary{}, nil, 0, err
	}

	rows, err := r.pool.Query(ctx, `
		WITH utxo_agg AS (
			SELECT w_u.user_id,
			       COALESCE(SUM(CASE WHEN u_row.confirmations >= 1 THEN u_row.amount_sats ELSE 0 END), 0)::bigint AS confirmed_sats,
			       COALESCE(SUM(CASE WHEN u_row.confirmations = 0 THEN u_row.amount_sats ELSE 0 END), 0)::bigint AS unconfirmed_sats
			FROM utxos u_row
			JOIN wallets w_u ON w_u.id = u_row.wallet_id
			WHERE u_row.network = $1 AND u_row.is_spent = FALSE AND w_u.archived_at IS NULL
			GROUP BY w_u.user_id
		),
		inv_agg AS (
			SELECT merchant_id,
			       COUNT(*)::int AS invoice_count,
			       COUNT(*) FILTER (WHERE status IN ('confirmed', 'overpaid'))::int AS paid_invoice_count
			FROM invoices
			WHERE network = $1
			GROUP BY merchant_id
		),
		wd_agg AS (
			SELECT merchant_id,
			       COUNT(*)::int AS withdrawal_count
			FROM withdrawals
			WHERE network = $1
			GROUP BY merchant_id
		),
		fee_agg AS (
			SELECT merchant_id,
			       COALESCE(SUM(fee_sats), 0)::bigint AS platform_fee_paid_sats
			FROM platform_fee_records
			WHERE network = $1 AND status IN ('broadcast', 'confirming', 'confirmed')
			GROUP BY merchant_id
		),
		key_agg AS (
			SELECT merchant_id,
			       COUNT(*) FILTER (WHERE status = 'active')::int AS active_api_keys
			FROM api_keys
			GROUP BY merchant_id
		),
		sess_agg AS (
			SELECT user_id,
			       COUNT(*) FILTER (WHERE revoked_at IS NULL AND expires_at > NOW())::int AS active_sessions,
			       MAX(last_seen_at) AS last_seen_at
			FROM sessions
			GROUP BY user_id
		)
		SELECT
			u.id,
			u.email,
			u.email_verified,
			u.full_name,
			u.status,
			u.created_at,
			m.id,
			COALESCE(m.name, ''),
			(w.id IS NOT NULL) AS has_wallet,
			COALESCE(w.label, ''),
			COALESCE(w.master_fingerprint, ''),
			w.created_at,
			COALESCE(ua.confirmed_sats, 0)::bigint,
			COALESCE(ua.unconfirmed_sats, 0)::bigint,
			COALESCE(ia.invoice_count, 0),
			COALESCE(ia.paid_invoice_count, 0),
			COALESCE(wa.withdrawal_count, 0),
			COALESCE(fa.platform_fee_paid_sats, 0)::bigint,
			COALESCE(ka.active_api_keys, 0),
			COALESCE(sa.active_sessions, 0),
			sa.last_seen_at
		FROM users u
		LEFT JOIN merchants m ON m.user_id = u.id AND m.network = $1
		LEFT JOIN wallets w ON w.user_id = u.id AND w.network = $1 AND w.is_active = TRUE AND w.archived_at IS NULL
		LEFT JOIN utxo_agg ua ON ua.user_id = u.id
		LEFT JOIN inv_agg ia ON ia.merchant_id = m.id
		LEFT JOIN wd_agg wa ON wa.merchant_id = m.id
		LEFT JOIN fee_agg fa ON fa.merchant_id = m.id
		LEFT JOIN key_agg ka ON ka.merchant_id = m.id
		LEFT JOIN sess_agg sa ON sa.user_id = u.id
		WHERE ($2 = '' OR u.status = $2)
		  AND ($3 = '' OR ($3 = 'connected' AND w.id IS NOT NULL) OR ($3 = 'none' AND w.id IS NULL))
		  AND ($4 = '' OR u.email ILIKE $4 ESCAPE '\' OR u.full_name ILIKE $4 ESCAPE '\' OR COALESCE(m.name, '') ILIKE $4 ESCAPE '\' OR COALESCE(w.master_fingerprint, '') ILIKE $4 ESCAPE '\')
		ORDER BY u.created_at DESC
		LIMIT $5 OFFSET $6
	`, network, strings.TrimSpace(statusFilter), strings.TrimSpace(walletFilter), likePattern, limit, offset)
	if err != nil {
		return AdminUsersSummary{}, nil, 0, err
	}
	defer rows.Close()

	out := make([]AdminUserRow, 0)
	for rows.Next() {
		var row AdminUserRow
		if err := rows.Scan(
			&row.ID,
			&row.Email,
			&row.EmailVerified,
			&row.FullName,
			&row.Status,
			&row.CreatedAt,
			&row.MerchantID,
			&row.MerchantName,
			&row.HasWallet,
			&row.WalletLabel,
			&row.MasterFingerprint,
			&row.WalletCreatedAt,
			&row.ConfirmedSats,
			&row.UnconfirmedSats,
			&row.InvoiceCount,
			&row.PaidInvoiceCount,
			&row.WithdrawalCount,
			&row.PlatformFeePaidSats,
			&row.ActiveAPIKeys,
			&row.ActiveSessions,
			&row.LastSeenAt,
		); err != nil {
			return AdminUsersSummary{}, nil, 0, err
		}
		row.TotalBalanceSats = row.ConfirmedSats + row.UnconfirmedSats
		out = append(out, row)
	}
	return summary, out, totalFiltered, rows.Err()
}

func (r *Repository) AdminUpdateUserStatus(
	ctx context.Context,
	adminUserID, targetUserID uuid.UUID,
	network, newStatus, reason, ipAddress, userAgent string,
	isAdminEmail func(string) bool,
) (AdminUserRow, int64, error) {
	if adminUserID == targetUserID {
		return AdminUserRow{}, 0, ErrCannotModifySelf
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return AdminUserRow{}, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var targetEmail, fullName, oldStatus string
	err = tx.QueryRow(ctx, `
		SELECT email, full_name, status
		FROM users
		WHERE id = $1
		FOR UPDATE
	`, targetUserID).Scan(&targetEmail, &fullName, &oldStatus)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return AdminUserRow{}, 0, ErrUserNotFound
		}
		return AdminUserRow{}, 0, err
	}

	if isAdminEmail != nil && isAdminEmail(targetEmail) {
		return AdminUserRow{}, 0, ErrCannotModifyAdmin
	}

	if _, err := tx.Exec(ctx, `
		UPDATE users SET status = $2, updated_at = NOW()
		WHERE id = $1
	`, targetUserID, newStatus); err != nil {
		return AdminUserRow{}, 0, err
	}

	var revokedSessions int64
	if newStatus == "suspended" {
		tag, err := tx.Exec(ctx, `
			UPDATE sessions SET revoked_at = NOW()
			WHERE user_id = $1 AND revoked_at IS NULL
		`, targetUserID)
		if err != nil {
			return AdminUserRow{}, 0, err
		}
		revokedSessions = tag.RowsAffected()
	}

	if err := InsertAuditTx(ctx, tx, AuditLogInput{
		UserID:       &adminUserID,
		Network:      network,
		ActorType:    "user",
		ActorID:      adminUserID.String(),
		Action:       "admin.user.status_updated",
		ResourceType: "user",
		ResourceID:   targetUserID.String(),
		IPAddress:    ipAddress,
		UserAgent:    userAgent,
		Metadata: map[string]any{
			"target_email":     targetEmail,
			"old_status":       oldStatus,
			"new_status":       newStatus,
			"revoked_sessions": revokedSessions,
			"reason":           reason,
		},
	}); err != nil {
		return AdminUserRow{}, 0, err
	}

	if err := tx.Commit(ctx); err != nil {
		return AdminUserRow{}, 0, err
	}

	return AdminUserRow{
		ID:       targetUserID,
		Email:    targetEmail,
		FullName: fullName,
		Status:   newStatus,
	}, revokedSessions, nil
}
