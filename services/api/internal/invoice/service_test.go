package invoice

import (
	"testing"
	"time"

	"btc-gateway/api/internal/repository"
)

func TestComputeInvoiceStatusStateMachine(t *testing.T) {
	now := time.Now().UTC()
	future := now.Add(15 * time.Minute)
	past := now.Add(-5 * time.Minute)
	detectedOnTime := now.Add(-1 * time.Minute)
	detectedLate := now.Add(1 * time.Minute)

	// 1. Pending before expiry with 0 received
	if got := repository.ComputeInvoiceStatus(10000, 0, 0, false, nil, future, now); got != "pending" {
		t.Fatalf("expected pending, got %s", got)
	}

	// 2. Expired after expiry with 0 received
	if got := repository.ComputeInvoiceStatus(10000, 0, 0, false, nil, past, now); got != "expired" {
		t.Fatalf("expected expired, got %s", got)
	}

	// 3. Mempool 0-conf full payment -> detected (never confirmed!)
	if got := repository.ComputeInvoiceStatus(10000, 10000, 0, false, &detectedOnTime, future, now); got != "detected" {
		t.Fatalf("expected detected, got %s", got)
	}

	// 4. Confirming when 1 conf < required 3 confs
	if got := repository.ComputeInvoiceStatus(10000, 10000, 0, true, &detectedOnTime, future, now); got != "confirming" {
		t.Fatalf("expected confirming, got %s", got)
	}

	// 5. Exact confirmed
	if got := repository.ComputeInvoiceStatus(10000, 10000, 10000, true, &detectedOnTime, future, now); got != "confirmed" {
		t.Fatalf("expected confirmed, got %s", got)
	}

	// 6. Overpaid
	if got := repository.ComputeInvoiceStatus(10000, 12500, 12500, true, &detectedOnTime, future, now); got != "overpaid" {
		t.Fatalf("expected overpaid, got %s", got)
	}

	// 7. Underpaid (confirmed partial amount < required)
	if got := repository.ComputeInvoiceStatus(10000, 6000, 6000, true, &detectedOnTime, future, now); got != "underpaid" {
		t.Fatalf("expected underpaid, got %s", got)
	}

	// 8. Late payment (detected after expiresAt)
	if got := repository.ComputeInvoiceStatus(10000, 10000, 10000, true, &detectedLate, now, detectedLate); got != "late_payment" {
		t.Fatalf("expected late_payment, got %s", got)
	}
}

func TestInvoicePopulateDerivedAmounts(t *testing.T) {
	// Partial / Underpaid
	partial := repository.InvoiceRecord{RequiredSats: 100000, ReceivedSats: 40000, ConfirmedSats: 40000}
	partial.PopulateDerivedAmounts()
	if partial.RemainingSats != 60000 || partial.RemainingBTC != "0.00060000" {
		t.Fatalf("expected remaining 60000 / 0.00060000, got %d / %s", partial.RemainingSats, partial.RemainingBTC)
	}
	if partial.OverpaidSats != 0 || partial.ReceivedBTC != "0.00040000" {
		t.Fatalf("unexpected partial overpaid/received: overpaid=%d received=%s", partial.OverpaidSats, partial.ReceivedBTC)
	}

	// Exact
	exact := repository.InvoiceRecord{RequiredSats: 100000, ReceivedSats: 100000, ConfirmedSats: 100000}
	exact.PopulateDerivedAmounts()
	if exact.RemainingSats != 0 || exact.OverpaidSats != 0 {
		t.Fatalf("expected 0 remaining & 0 overpaid for exact payment, got rem=%d over=%d", exact.RemainingSats, exact.OverpaidSats)
	}

	// Overpaid
	over := repository.InvoiceRecord{RequiredSats: 100000, ReceivedSats: 125000, ConfirmedSats: 125000}
	over.PopulateDerivedAmounts()
	if over.RemainingSats != 0 || over.OverpaidSats != 25000 || over.OverpaidBTC != "0.00025000" {
		t.Fatalf("expected overpaid 25000 / 0.00025000, got rem=%d over=%d (%s)", over.RemainingSats, over.OverpaidSats, over.OverpaidBTC)
	}
}
