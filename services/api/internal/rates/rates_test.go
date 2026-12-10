package rates

import (
	"context"
	"testing"
)

func TestAmountToSatoshisExactRational(t *testing.T) {
	// Direct BTC conversion: 0.00123456 BTC == 123456 sats
	sats, err := AmountToSatoshis("BTC", "0.00123456", "1")
	if err != nil || sats != 123456 {
		t.Fatalf("expected 123456 sats, got %d (%v)", sats, err)
	}

	// Empty currency defaults to pure BTC
	sats, err = AmountToSatoshis("", "0.001", "")
	if err != nil || sats != 100000 {
		t.Fatalf("expected 100000 sats, got %d (%v)", sats, err)
	}

	// Fiat currencies must be rejected
	if _, err := AmountToSatoshis("IDR", "100000", "1550000000"); err == nil {
		t.Fatal("expected IDR to be rejected in pure-BTC mode")
	}
	if _, err := AmountToSatoshis("USD", "95.00", "95000"); err == nil {
		t.Fatal("expected USD to be rejected in pure-BTC mode")
	}

	svc := NewService("static", nil)
	q, err := svc.GetQuote(context.Background(), "BTC", 15)
	if err != nil || q.RateNumeric != "1.00000000" || q.Source != "native" {
		t.Fatalf("unexpected BTC quote: %+v err=%v", q, err)
	}
	if _, err := svc.GetQuote(context.Background(), "USD", 15); err == nil {
		t.Fatal("expected GetQuote(USD) to fail in pure-BTC mode")
	}

	if got := SatoshisToBTCString(100000); got != "0.00100000" {
		t.Fatalf("unexpected BTC string: %s", got)
	}
}
