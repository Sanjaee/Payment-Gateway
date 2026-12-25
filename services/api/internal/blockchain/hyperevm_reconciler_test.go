package blockchain

import (
	"testing"

	"btc-gateway/api/internal/evm"
)

func TestMatchHyperEVMAmount(t *testing.T) {
	exp, _ := evm.AmountToWei("1.0")
	exact, _ := evm.AmountToWei("1.0")
	slightlyOver, _ := evm.AmountToWei("1.005")
	tooHigh, _ := evm.AmountToWei("1.5")
	under, _ := evm.AmountToWei("0.999")

	if !matchHyperEVMAmount(exact, exp) {
		t.Fatal("expected exact amount to match")
	}
	if !matchHyperEVMAmount(slightlyOver, exp) {
		t.Fatal("expected +0.5% to match")
	}
	if matchHyperEVMAmount(tooHigh, exp) {
		t.Fatal("expected +50% unrelated deposit to be rejected")
	}
	if matchHyperEVMAmount(under, exp) {
		t.Fatal("expected underpayment to be rejected")
	}
}
