package repository

import "testing"

func TestPopulateDerivedAmountsQR(t *testing.T) {
	rec := InvoiceRecord{
		DepositAddress: "bcrt1qtest",
		RequiredSats:   100000,
		ReceivedSats:   0,
		ConfirmedSats:  0,
	}
	rec.PopulateDerivedAmounts()

	if rec.QR != "bitcoin:bcrt1qtest?amount=0.00100000" {
		t.Fatalf("expected initial QR bitcoin:bcrt1qtest?amount=0.00100000, got %q", rec.QR)
	}

	rec.ReceivedSats = 40000
	rec.PopulateDerivedAmounts()
	if rec.QR != "bitcoin:bcrt1qtest?amount=0.00060000" {
		t.Fatalf("expected underpaid QR bitcoin:bcrt1qtest?amount=0.00060000, got %q", rec.QR)
	}
}
