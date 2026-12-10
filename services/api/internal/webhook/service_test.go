package webhook

import (
	"testing"
	"time"
)

func TestWebhookHMACSignatureAndReplayProtection(t *testing.T) {
	secret := "whsec_test_1234567890"
	payload := []byte(`{"id":"evt_1","type":"payment.confirmed"}`)
	now := time.Unix(1700000100, 0)

	header := BuildSignatureHeader(secret, now.Unix(), payload)
	if !VerifySignatureHeader(secret, header, payload, now.Add(30*time.Second), 5*time.Minute) {
		t.Fatal("expected valid signature to verify")
	}

	// Tampered payload rejected
	if VerifySignatureHeader(secret, header, []byte(`{"id":"evt_1","type":"tampered"}`), now, 5*time.Minute) {
		t.Fatal("expected tampered payload to fail")
	}

	// Wrong secret rejected
	if VerifySignatureHeader("whsec_wrong", header, payload, now, 5*time.Minute) {
		t.Fatal("expected wrong secret to fail")
	}

	// Replay outside skew window rejected
	if VerifySignatureHeader(secret, header, payload, now.Add(10*time.Minute), 5*time.Minute) {
		t.Fatal("expected expired replay timestamp to fail")
	}
}
