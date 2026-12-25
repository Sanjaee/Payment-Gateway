package evm

import (
	"math/big"
	"testing"
)

func TestAddressAndChecksum(t *testing.T) {
	raw := "0x9858effd232b4033e47d90003d41ec34ecaeda94"
	if err := ValidateAddress(raw); err != nil {
		t.Fatalf("expected valid address, got %v", err)
	}
	gotCS := ToChecksumAddress(raw)
	wantCS := "0x9858EfFD232B4033E47d90003D41EC34EcaEda94"
	if gotCS != wantCS {
		t.Fatalf("EIP-55 mismatch: got %s want %s", gotCS, wantCS)
	}
	if err := ValidateAddress("bc1qxy2kgdygjrsqtzq2n0yrf2493p83kkfjhx0wlh"); err == nil {
		t.Fatal("expected BTC address to be rejected")
	}
}

func TestExactWeiAndGweiMath(t *testing.T) {
	gwei, err := AmountToGwei("1.5")
	if err != nil || gwei != 1_500_000_000 {
		t.Fatalf("expected 1500000000 gwei, got %d err=%v", gwei, err)
	}
	if FormatGwei(gwei) != "1.500000000" {
		t.Fatalf("unexpected FormatGwei: %s", FormatGwei(gwei))
	}
	wei, err := AmountToWei("1.25")
	if err != nil {
		t.Fatalf("AmountToWei failed: %v", err)
	}
	wantWei := new(big.Int).Mul(big.NewInt(125), new(big.Int).Exp(big.NewInt(10), big.NewInt(16), nil))
	if wei.Cmp(wantWei) != 0 {
		t.Fatalf("wei mismatch: got %s want %s", wei.String(), wantWei.String())
	}
	if FormatWei(wei, 9) != "1.250000000" {
		t.Fatalf("FormatWei mismatch: %s", FormatWei(wei, 9))
	}
	if _, err := AmountToGwei("0.0000000001"); err == nil {
		t.Fatal("expected error for >9 decimal gwei invoice")
	}
}

func TestChainIDAndPayURI(t *testing.T) {
	idMain, ok := ChainIDForNetwork("mainnet")
	if !ok || idMain != 999 {
		t.Fatalf("expected mainnet chainId 999, got %d %v", idMain, ok)
	}
	idTest, ok := ChainIDForNetwork("testnet")
	if !ok || idTest != 998 {
		t.Fatalf("expected testnet chainId 998, got %d %v", idTest, ok)
	}
	uri := BuildHyperEVMPayURI("0x9858effd232b4033e47d90003d41ec34ecaeda94", "testnet", "1.0")
	want := "ethereum:0x9858EfFD232B4033E47d90003D41EC34EcaEda94@998?value=1000000000000000000"
	if uri != want {
		t.Fatalf("URI mismatch: got %s want %s", uri, want)
	}
}
