package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"btc-gateway/api/internal/repository"
	"btc-gateway/api/internal/security"
)

const SignatureHeader = "X-BTCGateway-Signature"

// BuildSignatureHeader creates `t=<unix>,v1=<hmac_sha256(secret, "<unix>.<payload>")>`.
func BuildSignatureHeader(secret string, timestamp int64, payload []byte) string {
	signedMsg := fmt.Sprintf("%d.%s", timestamp, string(payload))
	sig := security.SignHMACSHA256(secret, signedMsg)
	return fmt.Sprintf("t=%d,v1=%s", timestamp, sig)
}

// VerifySignatureHeader verifies a webhook signature and enforces replay tolerance.
func VerifySignatureHeader(secret, headerVal string, payload []byte, now time.Time, maxSkew time.Duration) bool {
	var ts int64
	var v1 string
	for _, part := range strings.Split(headerVal, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		switch kv[0] {
		case "t":
			parsed, err := strconv.ParseInt(kv[1], 10, 64)
			if err == nil {
				ts = parsed
			}
		case "v1":
			v1 = kv[1]
		}
	}
	if ts <= 0 || v1 == "" {
		return false
	}
	delta := now.Unix() - ts
	if delta < 0 {
		delta = -delta
	}
	if time.Duration(delta)*time.Second > maxSkew {
		return false
	}
	expected := security.SignHMACSHA256(secret, fmt.Sprintf("%d.%s", ts, string(payload)))
	return hmac.Equal([]byte(expected), []byte(v1))
}

type Worker struct {
	repo       *repository.Repository
	encKey     string
	httpClient *http.Client
	logger     *slog.Logger
}

func NewWorker(repo *repository.Repository, encKey, network string, logger *slog.Logger) *Worker {
	allowPrivate := network == "regtest"
	return &Worker{
		repo:   repo,
		encKey: encKey,
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
			Transport: &http.Transport{
				DialContext:           security.SafeDialContext(allowPrivate),
				MaxIdleConns:          32,
				IdleConnTimeout:       30 * time.Second,
				TLSHandshakeTimeout:   5 * time.Second,
				ExpectContinueTimeout: 1 * time.Second,
			},
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		logger: logger,
	}
}

func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.ProcessBatch(ctx)
		}
	}
}

func (w *Worker) ProcessBatch(ctx context.Context) {
	items, err := w.repo.ClaimDueWebhookDeliveries(ctx, 20)
	if err != nil {
		w.logger.Error("claim_webhook_deliveries_failed", slog.String("error", err.Error()))
		return
	}
	for _, item := range items {
		w.deliverOne(ctx, item)
	}
}

func (w *Worker) deliverOne(ctx context.Context, item repository.PendingWebhookDelivery) {
	attempt := item.AttemptCount + 1
	secret, err := security.DecryptAESGCM(w.encKey, item.SecretEnc)
	if err != nil {
		nextAt := time.Now().UTC().Add(backoffDuration(attempt))
		_ = w.repo.UpdateWebhookDeliveryResult(ctx, item.DeliveryID, false, attempt, item.MaxAttempts, nextAt, nil, "", "failed to decrypt webhook secret")
		return
	}

	ts := time.Now().UTC().Unix()
	sigHeader := BuildSignatureHeader(secret, ts, item.PayloadJSON)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, item.EndpointURL, bytes.NewReader(item.PayloadJSON))
	if err != nil {
		nextAt := time.Now().UTC().Add(backoffDuration(attempt))
		_ = w.repo.UpdateWebhookDeliveryResult(ctx, item.DeliveryID, false, attempt, item.MaxAttempts, nextAt, nil, "", err.Error())
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "BTC-Gateway-Webhook/1.0")
	req.Header.Set("X-BTCGateway-Event", item.EventType)
	req.Header.Set("X-BTCGateway-Delivery", item.DeliveryID.String())
	req.Header.Set(SignatureHeader, sigHeader)

	resp, err := w.httpClient.Do(req)
	if err != nil {
		nextAt := time.Now().UTC().Add(backoffDuration(attempt))
		_ = w.repo.UpdateWebhookDeliveryResult(ctx, item.DeliveryID, false, attempt, item.MaxAttempts, nextAt, nil, "", err.Error())
		return
	}
	defer resp.Body.Close()

	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	statusCode := resp.StatusCode
	delivered := statusCode >= 200 && statusCode < 300
	nextAt := time.Now().UTC().Add(backoffDuration(attempt))
	errMsg := ""
	if !delivered {
		errMsg = fmt.Sprintf("remote returned HTTP %d", statusCode)
	}
	summary := fmt.Sprintf("HTTP %d", statusCode)
	_ = w.repo.UpdateWebhookDeliveryResult(ctx, item.DeliveryID, delivered, attempt, item.MaxAttempts, nextAt, &statusCode, summary, errMsg)
}

func backoffDuration(attempt int) time.Duration {
	switch attempt {
	case 1:
		return 10 * time.Second
	case 2:
		return 30 * time.Second
	case 3:
		return 2 * time.Minute
	case 4:
		return 10 * time.Minute
	case 5:
		return 30 * time.Minute
	default:
		return 1 * time.Hour
	}
}
