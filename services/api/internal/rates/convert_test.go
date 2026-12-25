package rates

import (
	"testing"
)

func TestValidatePositiveDecimal(t *testing.T) {
	valid := map[string]string{
		"1":       "1.00",
		"1.5":     "1.50",
		"1.00":    "1.00",
		"012.340": "12.34",
		"0.005":   "0.005",
		"25.99":   "25.99",
	}
	for in, want := range valid {
		got, rat, err := ValidatePositiveDecimal(in, 0)
		if err != nil {
			t.Fatalf("ValidatePositiveDecimal(%q) unexpected error: %v", in, err)
		}
		if got != want || rat.Sign() <= 0 {
			t.Fatalf("ValidatePositiveDecimal(%q) = %q, want %q", in, got, want)
		}
	}

	invalid := []string{"", "0", "0.00", "-1.00", "abc", "NaN", "1e5", "1.123456789", "100000001"}
	for _, in := range invalid {
		if _, _, err := ValidatePositiveDecimal(in, 100_000_000); err == nil {
			t.Fatalf("ValidatePositiveDecimal(%q) expected error, got nil", in)
		}
	}
}

func TestConvertUSDToUnits(t *testing.T) {
	// $1.00 @ $49,261.18 BTC -> 2030 sats = "0.00002030"
	btc, err := ConvertUSDToUnits("1.00", 49261.18, 8, 546, 8)
	if err != nil {
		t.Fatalf("BTC convert failed: %v", err)
	}
	if btc.Units != 2030 || btc.Display != "0.00002030" || !btc.MeetsMinimum || btc.MinAmountUSD != "0.27" {
		t.Fatalf("unexpected BTC result: %+v", btc)
	}

	// Below dust floor: $0.05 @ $49,261.18 BTC -> 101 sats
	dust, err := ConvertUSDToUnits("0.05", 49261.18, 8, 546, 8)
	if err != nil {
		t.Fatalf("BTC dust convert failed: %v", err)
	}
	if dust.Units != 101 || dust.Display != "0.00000101" || dust.MeetsMinimum || dust.MinAmountUSD != "0.27" {
		t.Fatalf("unexpected BTC dust result: %+v", dust)
	}

	// $1.00 @ $61.28 SOL -> 16318538 lamports = "0.016318538"
	sol, err := ConvertUSDToUnits("1.00", 61.28, 9, 100_000, 9)
	if err != nil {
		t.Fatalf("SOL convert failed: %v", err)
	}
	if sol.Units != 16318538 || sol.Display != "0.016318538" || !sol.MeetsMinimum {
		t.Fatalf("unexpected SOL result: %+v", sol)
	}

	// $1.00 @ $1.00 USDC -> 1000000 micro-USDC = "1.00"
	usdc, err := ConvertUSDToUnits("1", 1.00, 6, 10_000, 2)
	if err != nil {
		t.Fatalf("USDC convert failed: %v", err)
	}
	if usdc.Units != 1_000_000 || usdc.Display != "1.00" || !usdc.MeetsMinimum || usdc.QuoteAmountUSD != "1.00" {
		t.Fatalf("unexpected USDC result: %+v", usdc)
	}

	// Tiny amount that rounds to 0 sats should not error, just MeetsMinimum=false
	tiny, err := ConvertUSDToUnits("0.0001", 100_000, 8, 546, 8)
	if err != nil {
		t.Fatalf("tiny convert unexpected error: %v", err)
	}
	if tiny.Units != 0 || tiny.Display != "0.00000000" || tiny.MeetsMinimum {
		t.Fatalf("unexpected tiny result: %+v", tiny)
	}

	// Bad price
	if _, err := ConvertUSDToUnits("1.00", 0, 8, 546, 8); err == nil {
		t.Fatal("expected error for zero priceUSD")
	}
}
