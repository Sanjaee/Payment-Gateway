package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"btc-gateway/api/internal/auth"
	"btc-gateway/api/internal/security"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type UserRecord struct {
	ID            uuid.UUID `json:"id"`
	Email         string    `json:"email"`
	EmailVerified bool      `json:"email_verified"`
	FullName      string    `json:"full_name"`
	AvatarURL     string    `json:"avatar_url"`
	CreatedAt     time.Time `json:"created_at"`
}

type SessionRecord struct {
	ID         uuid.UUID  `json:"id"`
	DeviceLabel string    `json:"device_label"`
	IPAddress  string     `json:"ip_address"`
	UserAgent  string     `json:"user_agent"`
	LastSeenAt time.Time  `json:"last_seen_at"`
	ExpiresAt  time.Time  `json:"expires_at"`
	CreatedAt  time.Time  `json:"created_at"`
	IsCurrent  bool       `json:"is_current"`
}

func (r *Repository) UpsertGoogleUserAndSession(
	ctx context.Context,
	network string,
	ident auth.GoogleIdentity,
	ipAddress string,
	userAgent string,
) (auth.SessionUser, string, time.Time, error) {
	rawToken, err := security.GenerateRandomToken("sess_", 32)
	if err != nil {
		return auth.SessionUser{}, "", time.Time{}, err
	}
	csrfToken, err := security.GenerateRandomToken("csrf_", 24)
	if err != nil {
		return auth.SessionUser{}, "", time.Time{}, err
	}
	tokenHash := security.HashToken(rawToken)
	expiresAt := time.Now().UTC().Add(auth.SessionTTL)

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return auth.SessionUser{}, "", time.Time{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	email := strings.ToLower(strings.TrimSpace(ident.Email))
	fullName := strings.TrimSpace(ident.Name)
	if fullName == "" {
		fullName = strings.Split(email, "@")[0]
	}

	var userID uuid.UUID
	err = tx.QueryRow(ctx, `
		SELECT user_id FROM oauth_accounts
		WHERE provider = 'google' AND provider_subject = $1
	`, ident.Subject).Scan(&userID)

	if errors.Is(err, pgx.ErrNoRows) {
		var existingSub string
		lookupErr := tx.QueryRow(ctx, `
			SELECT u.id, COALESCE(oa.provider_subject, '')
			FROM users u
			LEFT JOIN oauth_accounts oa ON oa.user_id = u.id AND oa.provider = 'google'
			WHERE u.email = $1
			FOR UPDATE
		`, email).Scan(&userID, &existingSub)
		if lookupErr != nil && !errors.Is(lookupErr, pgx.ErrNoRows) {
			return auth.SessionUser{}, "", time.Time{}, fmt.Errorf("lookup user by email: %w", lookupErr)
		}
		if lookupErr == nil {
			if existingSub != "" && existingSub != ident.Subject {
				return auth.SessionUser{}, "", time.Time{}, fmt.Errorf("oauth subject mismatch for existing email")
			}
			_, _ = tx.Exec(ctx, `
				UPDATE users SET
					email_verified = $2,
					full_name = CASE WHEN $3 <> '' THEN $3 ELSE full_name END,
					avatar_url = CASE WHEN $4 <> '' THEN $4 ELSE avatar_url END,
					updated_at = NOW()
				WHERE id = $1
			`, userID, ident.EmailVerified, fullName, ident.Picture)
		} else {
			err = tx.QueryRow(ctx, `
				INSERT INTO users (email, email_verified, full_name, avatar_url)
				VALUES ($1, $2, $3, $4)
				RETURNING id
			`, email, ident.EmailVerified, fullName, ident.Picture).Scan(&userID)
			if err != nil {
				return auth.SessionUser{}, "", time.Time{}, fmt.Errorf("insert user: %w", err)
			}
		}

		if existingSub == "" {
			if _, err := tx.Exec(ctx, `
				INSERT INTO oauth_accounts (user_id, provider, provider_subject, email)
				VALUES ($1, 'google', $2, $3)
			`, userID, ident.Subject, email); err != nil {
				return auth.SessionUser{}, "", time.Time{}, fmt.Errorf("insert oauth account: %w", err)
			}
		}
	} else if err != nil {
		return auth.SessionUser{}, "", time.Time{}, err
	} else {
		_, _ = tx.Exec(ctx, `
			UPDATE users SET email_verified = $2, full_name = $3, avatar_url = $4, updated_at = NOW()
			WHERE id = $1
		`, userID, ident.EmailVerified, fullName, ident.Picture)
	}

	var merchantID uuid.UUID
	merchantName := fullName + " Store"
	err = tx.QueryRow(ctx, `
		INSERT INTO merchants (user_id, network, name, default_currency)
		VALUES ($1, $2, $3, 'BTC')
		ON CONFLICT (user_id, network) DO UPDATE SET updated_at = NOW()
		RETURNING id
	`, userID, network, merchantName).Scan(&merchantID)
	if err != nil {
		return auth.SessionUser{}, "", time.Time{}, fmt.Errorf("upsert merchant: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO merchant_branding (merchant_id, display_name, support_email)
		VALUES ($1, $2, $3)
		ON CONFLICT (merchant_id) DO NOTHING
	`, merchantID, merchantName, email); err != nil {
		return auth.SessionUser{}, "", time.Time{}, err
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO notification_preferences (user_id)
		VALUES ($1)
		ON CONFLICT (user_id) DO NOTHING
	`, userID); err != nil {
		return auth.SessionUser{}, "", time.Time{}, err
	}

	var sessionID uuid.UUID
	deviceLabel := auth.ParseDeviceLabel(userAgent)
	err = tx.QueryRow(ctx, `
		INSERT INTO sessions (user_id, token_hash, csrf_token, user_agent, ip_address, device_label, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id
	`, userID, tokenHash, csrfToken, userAgent, ipAddress, deviceLabel, expiresAt).Scan(&sessionID)
	if err != nil {
		return auth.SessionUser{}, "", time.Time{}, fmt.Errorf("create session: %w", err)
	}

	_ = InsertAuditTx(ctx, tx, AuditLogInput{
		UserID:       &userID,
		MerchantID:   &merchantID,
		Network:      network,
		ActorType:    "user",
		ActorID:      userID.String(),
		Action:       "auth.google.login",
		ResourceType: "session",
		ResourceID:   sessionID.String(),
		IPAddress:    ipAddress,
		UserAgent:    userAgent,
		Metadata:     map[string]any{"email": email},
	})

	if err := tx.Commit(ctx); err != nil {
		return auth.SessionUser{}, "", time.Time{}, err
	}

	return auth.SessionUser{
		SessionID:  sessionID,
		UserID:     userID,
		MerchantID: merchantID,
		Email:      email,
		FullName:   fullName,
		AvatarURL:  ident.Picture,
		CSRFToken:  csrfToken,
	}, rawToken, expiresAt, nil
}

func (r *Repository) GetSessionByToken(ctx context.Context, network, rawToken string) (auth.SessionUser, error) {
	tokenHash := security.HashToken(rawToken)
	var u auth.SessionUser
	err := r.pool.QueryRow(ctx, `
		SELECT s.id, s.user_id, m.id, usr.email, usr.full_name, usr.avatar_url, s.csrf_token
		FROM sessions s
		JOIN users usr ON usr.id = s.user_id
		JOIN merchants m ON m.user_id = usr.id AND m.network = $2
		WHERE s.token_hash = $1
		  AND s.revoked_at IS NULL
		  AND s.expires_at > NOW()
		  AND usr.status = 'active'
	`, tokenHash, network).Scan(
		&u.SessionID, &u.UserID, &u.MerchantID, &u.Email, &u.FullName, &u.AvatarURL, &u.CSRFToken,
	)
	if err != nil {
		return auth.SessionUser{}, err
	}
	_, _ = r.pool.Exec(ctx, `UPDATE sessions SET last_seen_at = NOW() WHERE id = $1`, u.SessionID)
	return u, nil
}

func (r *Repository) ListUserSessions(ctx context.Context, userID, currentSessionID uuid.UUID) ([]SessionRecord, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, device_label, ip_address, user_agent, last_seen_at, expires_at, created_at
		FROM sessions
		WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > NOW()
		ORDER BY last_seen_at DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []SessionRecord
	for rows.Next() {
		var s SessionRecord
		if err := rows.Scan(&s.ID, &s.DeviceLabel, &s.IPAddress, &s.UserAgent, &s.LastSeenAt, &s.ExpiresAt, &s.CreatedAt); err != nil {
			return nil, err
		}
		s.IsCurrent = s.ID == currentSessionID
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *Repository) RevokeSession(ctx context.Context, userID, sessionID uuid.UUID) error {
	res, err := r.pool.Exec(ctx, `
		UPDATE sessions SET revoked_at = NOW()
		WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL
	`, sessionID, userID)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}
