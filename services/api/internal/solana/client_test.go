package solana

import (
	"testing"
)

func TestBase58AndAddressValidation(t *testing.T) {
	if err := ValidateAddress(USDCMainnetMint); err != nil {
		t.Fatalf("expected valid mainnet USDC mint, got %v", err)
	}
	if err := ValidateAddress(USDCDevnetMint); err != nil {
		t.Fatalf("expected valid devnet USDC mint, got %v", err)
	}
	if err := ValidateAddress(SystemProgramID); err != nil {
		t.Fatalf("expected valid system program id, got %v", err)
	}
	if err := ValidateAddress("not-a-valid-address-0OIl"); err == nil {
		t.Fatal("expected invalid base58 characters to be rejected")
	}
	if err := ValidateAddress("bc1qxy2kgdygjrsqtzq2n0yrf2493p83kkfjhx0wlh"); err == nil {
		t.Fatal("expected bitcoin address to be rejected as solana address")
	}

	raw, err := DecodeBase58(USDCMainnetMint)
	if err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if got := EncodeBase58(raw); got != USDCMainnetMint {
		t.Fatalf("roundtrip mismatch: got %s want %s", got, USDCMainnetMint)
	}
}

func TestAmountConversionExactInteger(t *testing.T) {
	lamports, err := AmountToBaseUnits("1.5", 9)
	if err != nil || lamports != 1_500_000_000 {
		t.Fatalf("expected 1500000000 lamports, got %d err=%v", lamports, err)
	}
	usdc, err := AmountToBaseUnits("25.00", 6)
	if err != nil || usdc != 25_000_000 {
		t.Fatalf("expected 25000000 usdc units, got %d err=%v", usdc, err)
	}
	if _, err := AmountToBaseUnits("1.0000001", 6); err == nil {
		t.Fatal("expected excess decimal precision error")
	}
	if _, err := AmountToBaseUnits("-5", 6); err == nil {
		t.Fatal("expected negative amount error")
	}
	if got := FormatBaseUnits(25_120_000, 6); got != "25.120000" {
		t.Fatalf("unexpected format: %s", got)
	}
	if got := FormatBaseUnits(1_000_000_001, 9); got != "1.000000001" {
		t.Fatalf("unexpected SOL format: %s", got)
	}
}

func TestTrustedUSDCMintIsolation(t *testing.T) {
	mMain, dMain, ok := TrustedUSDCMint("mainnet-beta")
	if !ok || mMain != USDCMainnetMint || dMain != 6 {
		t.Fatalf("unexpected mainnet USDC: %s %d %v", mMain, dMain, ok)
	}
	mDev, dDev, ok := TrustedUSDCMint("devnet")
	if !ok || mDev != USDCDevnetMint || dDev != 6 {
		t.Fatalf("unexpected devnet USDC: %s %d %v", mDev, dDev, ok)
	}
	if mMain == mDev {
		t.Fatal("mainnet and devnet USDC mints must never be equal")
	}
	if _, _, ok := TrustedUSDCMint("regtest"); ok {
		t.Fatal("regtest should not have a solana USDC mint")
	}
}
