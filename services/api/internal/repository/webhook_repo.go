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

type WebhookEndpointRecord struct {
	ID          uuid.UUID `json:"id"`
	URL         string    `json:"url"`
	Description string    `json:"description"`
	Events      []string  `json:"events"`
	IsEnabled   bool      `json:"is_enabled"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type WebhookDeliveryRecord struct {
	ID                uuid.UUID  `json:"id"`
	EventPublicID     string     `json:"event_public_id"`
	EventType         string     `json:"event_type"`
	ResourceID        string     `json:"resource_id"`
	EndpointID        uuid.UUID  `json:"endpoint_id"`
	EndpointURL       string     `json:"endpoint_url"`
	Status            string     `json:"status"`
	AttemptCount      int        `json:"attempt_count"`
	MaxAttempts       int        `json:"max_attempts"`
	NextAttemptAt     time.Time  `json:"next_attempt_at"`
	LastAttemptAt     *time.Time `json:"last_attempt_at"`
	ResponseStatus    *int       `json:"response_status"`
	ResponseBody      string     `json:"response_body"`
	ErrorMessage      string     `json:"error_message"`
	Payload           any        `json:"payload"`
	CreatedAt         time.Time  `json:"created_at"`
}

type PendingWebhookDelivery struct {
	DeliveryID    uuid.UUID
	EventPublicID string
	EventType     string
	PayloadJSON   []byte
	EndpointURL   string
	SecretEnc     string
	AttemptCount  int
	MaxAttempts   int
}

func (r *Repository) CreateWebhookEndpoint(
	ctx context.Context,
	userID, merchantID uuid.UUID,
	network, rawURL, description string,
	events []string,
	encKey string,
) (WebhookEndpointRecord, string, error) {
	rawSecret, err := security.GenerateRandomToken("whsec_", 24)
	if err != nil {
		return WebhookEndpointRecord{}, "", err
	}
	secretEnc, err := security.EncryptAESGCM(encKey, rawSecret)
	if err != nil {
		return WebhookEndpointRecord{}, "", err
	}
	if len(events) == 0 {
		events = []string{
			"invoice.created", "payment.detected", "payment.confirming", "payment.confirmed",
			"payment.underpaid", "payment.overpaid", "invoice.expired", "payment.late",
			"withdrawal.broadcast", "withdrawal.confirmed",
		}
	}

	var rec WebhookEndpointRecord
	err = r.pool.QueryRow(ctx, `
		INSERT INTO webhook_endpoints (merchant_id, url, description, secret_enc, events)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, url, description, events, is_enabled, created_at, updated_at
	`, merchantID, strings.TrimSpace(rawURL), strings.TrimSpace(description), secretEnc, events).Scan(
		&rec.ID, &rec.URL, &rec.Description, &rec.Events, &rec.IsEnabled, &rec.CreatedAt, &rec.UpdatedAt,
	)
	if err != nil {
		return WebhookEndpointRecord{}, "", err
	}

	_ = r.InsertAudit(ctx, AuditLogInput{
		UserID:       &userID,
		MerchantID:   &merchantID,
		Network:      network,
		ActorType:    "user",
		ActorID:      userID.String(),
		Action:       "webhook.endpoint_created",
		ResourceType: "webhook_endpoint",
		ResourceID:   rec.ID.String(),
		Metadata:     map[string]any{"url": rec.URL, "events": rec.Events},
	})
	return rec, rawSecret, nil
}

func (r *Repository) ListWebhookEndpoints(ctx context.Context, merchantID uuid.UUID) ([]WebhookEndpointRecord, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, url, description, events, is_enabled, created_at, updated_at
		FROM webhook_endpoints
		WHERE merchant_id = $1
		ORDER BY created_at DESC
	`, merchantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []WebhookEndpointRecord
	for rows.Next() {
		var rec WebhookEndpointRecord
		if err := rows.Scan(&rec.ID, &rec.URL, &rec.Description, &rec.Events, &rec.IsEnabled, &rec.CreatedAt, &rec.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *Repository) RotateWebhookSecret(ctx context.Context, userID, merchantID, endpointID uuid.UUID, network, encKey string) (string, error) {
	rawSecret, err := security.GenerateRandomToken("whsec_", 24)
	if err != nil {
		return "", err
	}
	secretEnc, err := security.EncryptAESGCM(encKey, rawSecret)
	if err != nil {
		return "", err
	}
	res, err := r.pool.Exec(ctx, `
		UPDATE webhook_endpoints SET secret_enc = $3, updated_at = NOW()
		WHERE id = $1 AND merchant_id = $2
	`, endpointID, merchantID, secretEnc)
	if err != nil {
		return "", err
	}
	if res.RowsAffected() == 0 {
		return "", pgx.ErrNoRows
	}
	_ = r.InsertAudit(ctx, AuditLogInput{
		UserID:       &userID,
		MerchantID:   &merchantID,
		Network:      network,
		ActorType:    "user",
		ActorID:      userID.String(),
		Action:       "webhook.secret_rotated",
		ResourceType: "webhook_endpoint",
		ResourceID:   endpointID.String(),
	})
	return rawSecret, nil
}

func (r *Repository) ToggleWebhookEndpoint(ctx context.Context, merchantID, endpointID uuid.UUID, isEnabled bool) error {
	res, err := r.pool.Exec(ctx, `
		UPDATE webhook_endpoints SET is_enabled = $3, updated_at = NOW()
		WHERE id = $1 AND merchant_id = $2
	`, endpointID, merchantID, isEnabled)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

func (r *Repository) DeleteWebhookEndpoint(ctx context.Context, merchantID, endpointID uuid.UUID) error {
	res, err := r.pool.Exec(ctx, `DELETE FROM webhook_endpoints WHERE id = $1 AND merchant_id = $2`, endpointID, merchantID)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

// EnqueueWebhookEventTx inserts a webhook_event and queues deliveries for every enabled subscribed endpoint.
func EnqueueWebhookEventTx(
	ctx context.Context,
	tx pgx.Tx,
	merchantID uuid.UUID,
	network, eventType, resourceID string,
	data map[string]any,
) error {
	pubToken, err := security.GenerateRandomToken("evt_", 10)
	if err != nil {
		return err
	}
	envelope := map[string]any{
		"id":         pubToken,
		"type":       eventType,
		"network":    network,
		"created_at": time.Now().UTC().Format(time.RFC3339),
		"data":       data,
	}
	payloadBytes, err := json.Marshal(envelope)
	if err != nil {
		return err
	}

	var eventID uuid.UUID
	if err := tx.QueryRow(ctx, `
		INSERT INTO webhook_events (public_id, merchant_id, network, event_type, resource_id, payload)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id
	`, pubToken, merchantID, network, eventType, resourceID, payloadBytes).Scan(&eventID); err != nil {
		return fmt.Errorf("insert webhook_event: %w", err)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO webhook_deliveries (webhook_event_id, webhook_endpoint_id, status, next_attempt_at)
		SELECT $1, id, 'pending', NOW()
		FROM webhook_endpoints
		WHERE merchant_id = $2 AND is_enabled = TRUE AND ($3 = ANY(events) OR '*' = ANY(events))
	`, eventID, merchantID, eventType)
	return err
}

func (r *Repository) EnqueueTestWebhookEvent(ctx context.Context, merchantID, endpointID uuid.UUID, network string) (string, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	pubToken, err := security.GenerateRandomToken("evt_", 10)
	if err != nil {
		return "", err
	}
	envelope := map[string]any{
		"id":         pubToken,
		"type":       "webhook.test",
		"network":    network,
		"created_at": time.Now().UTC().Format(time.RFC3339),
		"data": map[string]any{
			"message": "BTC Gateway webhook verification ping",
			"network": network,
		},
	}
	payloadBytes, _ := json.Marshal(envelope)

	var eventID uuid.UUID
	if err := tx.QueryRow(ctx, `
		INSERT INTO webhook_events (public_id, merchant_id, network, event_type, resource_id, payload)
		VALUES ($1, $2, $3, 'webhook.test', $4, $5)
		RETURNING id
	`, pubToken, merchantID, network, endpointID.String(), payloadBytes).Scan(&eventID); err != nil {
		return "", err
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO webhook_deliveries (webhook_event_id, webhook_endpoint_id, status, next_attempt_at)
		SELECT $1, id, 'pending', NOW()
		FROM webhook_endpoints
		WHERE id = $2 AND merchant_id = $3
	`, eventID, endpointID, merchantID); err != nil {
		return "", err
	}

	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return pubToken, nil
}

func (r *Repository) ListWebhookDeliveries(ctx context.Context, merchantID uuid.UUID, limit int) ([]WebhookDeliveryRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.pool.Query(ctx, `
		SELECT wd.id, we.public_id, we.event_type, we.resource_id, wd.webhook_endpoint_id, ep.url,
		       wd.status, wd.attempt_count, wd.max_attempts, wd.next_attempt_at, wd.last_attempt_at,
		       wd.response_status, wd.response_body, wd.error_message, we.payload, wd.created_at
		FROM webhook_deliveries wd
		JOIN webhook_events we ON we.id = wd.webhook_event_id
		JOIN webhook_endpoints ep ON ep.id = wd.webhook_endpoint_id
		WHERE we.merchant_id = $1
		ORDER BY wd.created_at DESC
		LIMIT $2
	`, merchantID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []WebhookDeliveryRecord
	for rows.Next() {
		var rec WebhookDeliveryRecord
		var payloadRaw []byte
		if err := rows.Scan(
			&rec.ID, &rec.EventPublicID, &rec.EventType, &rec.ResourceID, &rec.EndpointID, &rec.EndpointURL,
			&rec.Status, &rec.AttemptCount, &rec.MaxAttempts, &rec.NextAttemptAt, &rec.LastAttemptAt,
			&rec.ResponseStatus, &rec.ResponseBody, &rec.ErrorMessage, &payloadRaw, &rec.CreatedAt,
		); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(payloadRaw, &rec.Payload)
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *Repository) ClaimDueWebhookDeliveries(ctx context.Context, batchSize int) ([]PendingWebhookDelivery, error) {
	if batchSize <= 0 {
		batchSize = 20
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		SELECT wd.id, we.public_id, we.event_type, we.payload, ep.url, ep.secret_enc, wd.attempt_count, wd.max_attempts
		FROM webhook_deliveries wd
		JOIN webhook_events we ON we.id = wd.webhook_event_id
		JOIN webhook_endpoints ep ON ep.id = wd.webhook_endpoint_id
		WHERE wd.status IN ('pending', 'retrying')
		  AND wd.next_attempt_at <= NOW()
		  AND ep.is_enabled = TRUE
		ORDER BY wd.next_attempt_at ASC
		LIMIT $1
		FOR UPDATE OF wd SKIP LOCKED
	`, batchSize)
	if err != nil {
		return nil, err
	}
	var items []PendingWebhookDelivery
	for rows.Next() {
		var item PendingWebhookDelivery
		if err := rows.Scan(
			&item.DeliveryID, &item.EventPublicID, &item.EventType, &item.PayloadJSON,
			&item.EndpointURL, &item.SecretEnc, &item.AttemptCount, &item.MaxAttempts,
		); err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, item)
	}
	rows.Close()

	// Push next_attempt_at out slightly while in-flight
	for _, it := range items {
		_, _ = tx.Exec(ctx, `UPDATE webhook_deliveries SET next_attempt_at = NOW() + INTERVAL '30 seconds' WHERE id = $1`, it.DeliveryID)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return items, nil
}

func (r *Repository) UpdateWebhookDeliveryResult(
	ctx context.Context,
	deliveryID uuid.UUID,
	delivered bool,
	attemptCount int,
	maxAttempts int,
	nextAttempt time.Time,
	respStatus *int,
	respBody string,
	errMsg string,
) error {
	status := "delivered"
	if !delivered {
		if attemptCount >= maxAttempts {
			status = "failed"
		} else {
			status = "retrying"
		}
	}
	if len(respBody) > 2048 {
		respBody = respBody[:2048]
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE webhook_deliveries
		SET status = $2,
		    attempt_count = $3,
		    next_attempt_at = $4,
		    last_attempt_at = NOW(),
		    response_status = $5,
		    response_body = $6,
		    error_message = $7,
		    updated_at = NOW()
		WHERE id = $1
	`, deliveryID, status, attemptCount, nextAttempt, respStatus, respBody, errMsg)
	return err
}

func (r *Repository) RetryWebhookDelivery(ctx context.Context, merchantID, deliveryID uuid.UUID) error {
	res, err := r.pool.Exec(ctx, `
		UPDATE webhook_deliveries wd
		SET status = 'pending', next_attempt_at = NOW(), updated_at = NOW()
		FROM webhook_events we
		WHERE wd.id = $1 AND wd.webhook_event_id = we.id AND we.merchant_id = $2
	`, deliveryID, merchantID)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}
