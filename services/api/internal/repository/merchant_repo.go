package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"btc-gateway/api/internal/security"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type APIKeyRecord struct {
	ID           uuid.UUID  `json:"id"`
	KeyID        string     `json:"key_id"`
	Name         string     `json:"name"`
	Environment  string     `json:"environment"`
	PublicKey    string     `json:"public_key"`
	SecretPrefix string     `json:"secret_prefix"`
	Status       string     `json:"status"`
	Permissions  []string   `json:"permissions"`
	LastUsedAt   *time.Time `json:"last_used_at"`
	ExpiresAt    *time.Time `json:"expires_at"`
	RevokedAt    *time.Time `json:"revoked_at"`
	CreatedAt    time.Time  `json:"created_at"`
}

type AuthenticatedAPIKey struct {
	ID          uuid.UUID
	KeyID       string
	MerchantID  uuid.UUID
	UserID      uuid.UUID
	Environment string
	Permissions map[string]bool
}

type IPAllowlistEntry struct {
	ID          uuid.UUID `json:"id"`
	Environment string    `json:"environment"`
	CIDR        string    `json:"cidr"`
	Label       string    `json:"label"`
	IsEnabled   bool      `json:"is_enabled"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type MerchantBrandingRecord struct {
	MerchantID            uuid.UUID `json:"merchant_id"`
	Name                  string    `json:"name"`
	DefaultCurrency       string    `json:"default_currency"`
	RequiredConfirmations int       `json:"required_confirmations"`
	QuoteValidityMinutes  int       `json:"quote_validity_minutes"`
	DisplayName           string    `json:"display_name"`
	LogoURL               string    `json:"logo_url"`
	PrimaryColor          string    `json:"primary_color"`
	AccentColor           string    `json:"accent_color"`
	SupportEmail          string    `json:"support_email"`
}

type NotificationPreferences struct {
	EmailPaymentConfirmed bool `json:"email_payment_confirmed"`
	EmailUnderpaidAlert   bool `json:"email_underpaid_alert"`
	EmailWithdrawalAlert  bool `json:"email_withdrawal_alert"`
	RealtimeSound         bool `json:"realtime_sound"`
}

type AuditLogRecord struct {
	ID           uuid.UUID      `json:"id"`
	ActorType    string         `json:"actor_type"`
	ActorID      string         `json:"actor_id"`
	Action       string         `json:"action"`
	ResourceType string         `json:"resource_type"`
	ResourceID   string         `json:"resource_id"`
	IPAddress    string         `json:"ip_address"`
	Metadata     map[string]any `json:"metadata"`
	CreatedAt    time.Time      `json:"created_at"`
}

func (r *Repository) CreateAPIKey(
	ctx context.Context,
	userID, merchantID uuid.UUID,
	network, name, environment string,
	permissions []string,
	expiresAt *time.Time,
	ipAddress, userAgent string,
) (APIKeyRecord, string, error) {
	creds, err := security.GenerateAPICredentials(environment)
	if err != nil {
		return APIKeyRecord{}, "", err
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return APIKeyRecord{}, "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var rec APIKeyRecord
	err = tx.QueryRow(ctx, `
		INSERT INTO api_keys (merchant_id, key_id, name, environment, public_key, secret_hash, secret_prefix, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING id, key_id, name, environment, public_key, secret_prefix, status, last_used_at, expires_at, revoked_at, created_at
	`, merchantID, creds.KeyID, strings.TrimSpace(name), environment, creds.PublicKey, creds.SecretHash, creds.SecretPrefix, expiresAt).Scan(
		&rec.ID, &rec.KeyID, &rec.Name, &rec.Environment, &rec.PublicKey, &rec.SecretPrefix,
		&rec.Status, &rec.LastUsedAt, &rec.ExpiresAt, &rec.RevokedAt, &rec.CreatedAt,
	)
	if err != nil {
		return APIKeyRecord{}, "", err
	}

	for _, perm := range permissions {
		if _, err := tx.Exec(ctx, `
			INSERT INTO api_permissions (api_key_id, permission) VALUES ($1, $2)
			ON CONFLICT DO NOTHING
		`, rec.ID, perm); err != nil {
			return APIKeyRecord{}, "", fmt.Errorf("assign permission %s: %w", perm, err)
		}
	}
	rec.Permissions = permissions

	_ = InsertAuditTx(ctx, tx, AuditLogInput{
		UserID:       &userID,
		MerchantID:   &merchantID,
		Network:      network,
		ActorType:    "user",
		ActorID:      userID.String(),
		Action:       "api_key.created",
		ResourceType: "api_key",
		ResourceID:   rec.KeyID,
		IPAddress:    ipAddress,
		UserAgent:    userAgent,
		Metadata:     map[string]any{"environment": environment, "permissions": permissions},
	})

	if err := tx.Commit(ctx); err != nil {
		return APIKeyRecord{}, "", err
	}
	return rec, creds.SecretKey, nil
}

func (r *Repository) ListAPIKeys(ctx context.Context, merchantID uuid.UUID) ([]APIKeyRecord, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, key_id, name, environment, public_key, secret_prefix, status, last_used_at, expires_at, revoked_at, created_at
		FROM api_keys
		WHERE merchant_id = $1
		ORDER BY created_at DESC
	`, merchantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []APIKeyRecord
	for rows.Next() {
		var rec APIKeyRecord
		if err := rows.Scan(
			&rec.ID, &rec.KeyID, &rec.Name, &rec.Environment, &rec.PublicKey, &rec.SecretPrefix,
			&rec.Status, &rec.LastUsedAt, &rec.ExpiresAt, &rec.RevokedAt, &rec.CreatedAt,
		); err != nil {
			return nil, err
		}
		list = append(list, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range list {
		pRows, err := r.pool.Query(ctx, `SELECT permission FROM api_permissions WHERE api_key_id = $1 ORDER BY permission`, list[i].ID)
		if err != nil {
			return nil, err
		}
		for pRows.Next() {
			var p string
			if err := pRows.Scan(&p); err == nil {
				list[i].Permissions = append(list[i].Permissions, p)
			}
		}
		pRows.Close()
	}
	return list, nil
}

func (r *Repository) RotateAPIKey(ctx context.Context, userID, merchantID, id uuid.UUID, network, ipAddress, userAgent string) (APIKeyRecord, string, error) {
	var oldName, oldEnv string
	var oldExp *time.Time
	err := r.pool.QueryRow(ctx, `
		SELECT name, environment, expires_at FROM api_keys WHERE id = $1 AND merchant_id = $2
	`, id, merchantID).Scan(&oldName, &oldEnv, &oldExp)
	if err != nil {
		return APIKeyRecord{}, "", err
	}

	pRows, err := r.pool.Query(ctx, `SELECT permission FROM api_permissions WHERE api_key_id = $1`, id)
	if err != nil {
		return APIKeyRecord{}, "", err
	}
	var perms []string
	for pRows.Next() {
		var p string
		if pRows.Scan(&p) == nil {
			perms = append(perms, p)
		}
	}
	pRows.Close()

	_ = r.RevokeAPIKey(ctx, userID, merchantID, id, network, ipAddress, userAgent)
	return r.CreateAPIKey(ctx, userID, merchantID, network, oldName+" (rotated)", oldEnv, perms, oldExp, ipAddress, userAgent)
}

func (r *Repository) RevokeAPIKey(ctx context.Context, userID, merchantID, id uuid.UUID, network, ipAddress, userAgent string) error {
	var keyID string
	err := r.pool.QueryRow(ctx, `
		UPDATE api_keys SET status = 'revoked', revoked_at = NOW()
		WHERE id = $1 AND merchant_id = $2 AND status = 'active'
		RETURNING key_id
	`, id, merchantID).Scan(&keyID)
	if err != nil {
		return err
	}
	return r.InsertAudit(ctx, AuditLogInput{
		UserID:       &userID,
		MerchantID:   &merchantID,
		Network:      network,
		ActorType:    "user",
		ActorID:      userID.String(),
		Action:       "api_key.revoked",
		ResourceType: "api_key",
		ResourceID:   keyID,
		IPAddress:    ipAddress,
		UserAgent:    userAgent,
	})
}

func (r *Repository) AuthenticateAPIKey(ctx context.Context, network, publicKey, secretKey string) (AuthenticatedAPIKey, error) {
	var authKey AuthenticatedAPIKey
	var secretHash, status, userStatus string
	var expiresAt *time.Time

	err := r.pool.QueryRow(ctx, `
		SELECT ak.id, ak.key_id, ak.merchant_id, m.user_id, ak.environment, ak.secret_hash, ak.status, ak.expires_at, usr.status
		FROM api_keys ak
		JOIN merchants m ON m.id = ak.merchant_id
		JOIN users usr ON usr.id = m.user_id
		WHERE ak.public_key = $1 AND m.network = $2
	`, strings.TrimSpace(publicKey), network).Scan(
		&authKey.ID, &authKey.KeyID, &authKey.MerchantID, &authKey.UserID,
		&authKey.Environment, &secretHash, &status, &expiresAt, &userStatus,
	)
	if err != nil {
		return AuthenticatedAPIKey{}, err
	}
	if userStatus != "active" {
		return AuthenticatedAPIKey{}, fmt.Errorf("account suspended")
	}
	if status != "active" {
		return AuthenticatedAPIKey{}, fmt.Errorf("api key is %s", status)
	}
	if expiresAt != nil && expiresAt.Before(time.Now().UTC()) {
		return AuthenticatedAPIKey{}, fmt.Errorf("api key expired")
	}
	if !security.ConstantTimeHashEqual(secretHash, strings.TrimSpace(secretKey)) {
		return AuthenticatedAPIKey{}, fmt.Errorf("invalid api secret")
	}

	authKey.Permissions = make(map[string]bool)
	rows, err := r.pool.Query(ctx, `SELECT permission FROM api_permissions WHERE api_key_id = $1`, authKey.ID)
	if err != nil {
		return AuthenticatedAPIKey{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		if rows.Scan(&p) == nil {
			authKey.Permissions[p] = true
		}
	}

	_, _ = r.pool.Exec(ctx, `UPDATE api_keys SET last_used_at = NOW() WHERE id = $1`, authKey.ID)
	return authKey, nil
}

func (r *Repository) ListIPAllowlists(ctx context.Context, merchantID uuid.UUID) ([]IPAllowlistEntry, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, environment, cidr::text, label, is_enabled, created_at, updated_at
		FROM api_ip_allowlists
		WHERE merchant_id = $1
		ORDER BY environment ASC, created_at DESC
	`, merchantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IPAllowlistEntry
	for rows.Next() {
		var e IPAllowlistEntry
		if err := rows.Scan(&e.ID, &e.Environment, &e.CIDR, &e.Label, &e.IsEnabled, &e.CreatedAt, &e.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (r *Repository) ListEnabledCIDRs(ctx context.Context, merchantID uuid.UUID, environment string) ([]string, bool, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT cidr::text, is_enabled
		FROM api_ip_allowlists
		WHERE merchant_id = $1 AND environment = $2
	`, merchantID, environment)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()

	var enabled []string
	var hasAnyEntries bool
	for rows.Next() {
		hasAnyEntries = true
		var cidr string
		var isEnabled bool
		if err := rows.Scan(&cidr, &isEnabled); err == nil && isEnabled {
			enabled = append(enabled, cidr)
		}
	}
	return enabled, hasAnyEntries, rows.Err()
}

func (r *Repository) CreateIPAllowlist(ctx context.Context, userID, merchantID uuid.UUID, network, environment, cidr, label, ipAddress, userAgent string) (IPAllowlistEntry, error) {
	normCIDR, err := security.NormalizeCIDR(cidr)
	if err != nil {
		return IPAllowlistEntry{}, err
	}
	var e IPAllowlistEntry
	err = r.pool.QueryRow(ctx, `
		INSERT INTO api_ip_allowlists (merchant_id, environment, cidr, label)
		VALUES ($1, $2, $3::cidr, $4)
		RETURNING id, environment, cidr::text, label, is_enabled, created_at, updated_at
	`, merchantID, environment, normCIDR, strings.TrimSpace(label)).Scan(
		&e.ID, &e.Environment, &e.CIDR, &e.Label, &e.IsEnabled, &e.CreatedAt, &e.UpdatedAt,
	)
	if err != nil {
		return IPAllowlistEntry{}, err
	}
	_ = r.InsertAudit(ctx, AuditLogInput{
		UserID:       &userID,
		MerchantID:   &merchantID,
		Network:      network,
		ActorType:    "user",
		ActorID:      userID.String(),
		Action:       "ip_allowlist.created",
		ResourceType: "ip_allowlist",
		ResourceID:   e.ID.String(),
		IPAddress:    ipAddress,
		UserAgent:    userAgent,
		Metadata:     map[string]any{"cidr": e.CIDR, "environment": e.Environment},
	})
	return e, nil
}

func (r *Repository) UpdateIPAllowlist(ctx context.Context, merchantID, id uuid.UUID, cidr, label string, isEnabled bool) (IPAllowlistEntry, error) {
	normCIDR, err := security.NormalizeCIDR(cidr)
	if err != nil {
		return IPAllowlistEntry{}, err
	}
	var e IPAllowlistEntry
	err = r.pool.QueryRow(ctx, `
		UPDATE api_ip_allowlists
		SET cidr = $3::cidr, label = $4, is_enabled = $5, updated_at = NOW()
		WHERE id = $1 AND merchant_id = $2
		RETURNING id, environment, cidr::text, label, is_enabled, created_at, updated_at
	`, id, merchantID, normCIDR, strings.TrimSpace(label), isEnabled).Scan(
		&e.ID, &e.Environment, &e.CIDR, &e.Label, &e.IsEnabled, &e.CreatedAt, &e.UpdatedAt,
	)
	return e, err
}

func (r *Repository) DeleteIPAllowlist(ctx context.Context, merchantID, id uuid.UUID) error {
	res, err := r.pool.Exec(ctx, `DELETE FROM api_ip_allowlists WHERE id = $1 AND merchant_id = $2`, id, merchantID)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

func (r *Repository) GetMerchantBranding(ctx context.Context, merchantID uuid.UUID) (MerchantBrandingRecord, error) {
	var b MerchantBrandingRecord
	err := r.pool.QueryRow(ctx, `
		SELECT m.id, m.name, m.default_currency, m.required_confirmations, m.quote_validity_minutes,
		       mb.display_name, mb.logo_url, mb.primary_color, mb.accent_color, mb.support_email
		FROM merchants m
		JOIN merchant_branding mb ON mb.merchant_id = m.id
		WHERE m.id = $1
	`, merchantID).Scan(
		&b.MerchantID, &b.Name, &b.DefaultCurrency, &b.RequiredConfirmations, &b.QuoteValidityMinutes,
		&b.DisplayName, &b.LogoURL, &b.PrimaryColor, &b.AccentColor, &b.SupportEmail,
	)
	return b, err
}

func (r *Repository) UpdateMerchantBranding(ctx context.Context, merchantID uuid.UUID, in MerchantBrandingRecord) (MerchantBrandingRecord, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return MerchantBrandingRecord{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		UPDATE merchants
		SET name = $2, default_currency = $3, required_confirmations = $4, quote_validity_minutes = $5, updated_at = NOW()
		WHERE id = $1
	`, merchantID, strings.TrimSpace(in.Name), in.DefaultCurrency, in.RequiredConfirmations, in.QuoteValidityMinutes); err != nil {
		return MerchantBrandingRecord{}, err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE merchant_branding
		SET display_name = $2, logo_url = $3, primary_color = $4, accent_color = $5, support_email = $6, updated_at = NOW()
		WHERE merchant_id = $1
	`, merchantID, strings.TrimSpace(in.DisplayName), strings.TrimSpace(in.LogoURL), strings.TrimSpace(in.PrimaryColor), strings.TrimSpace(in.AccentColor), strings.TrimSpace(in.SupportEmail)); err != nil {
		return MerchantBrandingRecord{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return MerchantBrandingRecord{}, err
	}
	return r.GetMerchantBranding(ctx, merchantID)
}

func (r *Repository) GetNotificationPreferences(ctx context.Context, userID uuid.UUID) (NotificationPreferences, error) {
	var p NotificationPreferences
	err := r.pool.QueryRow(ctx, `
		SELECT email_payment_confirmed, email_underpaid_alert, email_withdrawal_alert, realtime_sound
		FROM notification_preferences WHERE user_id = $1
	`, userID).Scan(&p.EmailPaymentConfirmed, &p.EmailUnderpaidAlert, &p.EmailWithdrawalAlert, &p.RealtimeSound)
	return p, err
}

func (r *Repository) UpdateNotificationPreferences(ctx context.Context, userID uuid.UUID, p NotificationPreferences) (NotificationPreferences, error) {
	_, err := r.pool.Exec(ctx, `
		UPDATE notification_preferences
		SET email_payment_confirmed = $2, email_underpaid_alert = $3, email_withdrawal_alert = $4, realtime_sound = $5, updated_at = NOW()
		WHERE user_id = $1
	`, userID, p.EmailPaymentConfirmed, p.EmailUnderpaidAlert, p.EmailWithdrawalAlert, p.RealtimeSound)
	return p, err
}

func (r *Repository) ListAuditLogs(ctx context.Context, merchantID uuid.UUID, actionFilter string, limit int) ([]AuditLogRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, actor_type, actor_id, action, resource_type, resource_id, ip_address, metadata, created_at
		FROM audit_logs
		WHERE merchant_id = $1 AND ($2 = '' OR action LIKE $2 || '%')
		ORDER BY created_at DESC
		LIMIT $3
	`, merchantID, strings.TrimSpace(actionFilter), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []AuditLogRecord
	for rows.Next() {
		var rec AuditLogRecord
		var metaRaw []byte
		if err := rows.Scan(&rec.ID, &rec.ActorType, &rec.ActorID, &rec.Action, &rec.ResourceType, &rec.ResourceID, &rec.IPAddress, &metaRaw, &rec.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(metaRaw, &rec.Metadata)
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *Repository) LookupIdempotencyKey(ctx context.Context, merchantID uuid.UUID, key, method, path string) (string, int, []byte, bool, error) {
	var reqHash string
	var status int
	var body []byte
	err := r.pool.QueryRow(ctx, `
		SELECT request_hash, response_status, response_body
		FROM idempotency_keys
		WHERE merchant_id = $1 AND idempotency_key = $2 AND method = $3 AND path = $4 AND expires_at > NOW()
	`, merchantID, key, method, path).Scan(&reqHash, &status, &body)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", 0, nil, false, nil
	}
	if err != nil {
		return "", 0, nil, false, err
	}
	return reqHash, status, body, true, nil
}

func (r *Repository) StoreIdempotencyKey(ctx context.Context, merchantID uuid.UUID, key, method, path, reqHash string, status int, body []byte) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO idempotency_keys (merchant_id, idempotency_key, method, path, request_hash, response_status, response_body, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7, NOW() + INTERVAL '24 hours')
		ON CONFLICT (merchant_id, idempotency_key, method, path) DO NOTHING
	`, merchantID, key, method, path, reqHash, status, body)
	return err
}
