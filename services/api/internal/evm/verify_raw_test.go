package evm

import (
	"encoding/hex"
	"math/big"
	"testing"

	"github.com/btcsuite/btcd/btcec/v2"
)

func TestVerifySignedEVMWithdrawalTx(t *testing.T) {
	// Well-known private key = 1 -> address 0x7e5f4552091a69125d5dfcb7b8c2659029395bdf
	privBytes := make([]byte, 32)
	privBytes[31] = 1
	priv, _ := btcec.PrivKeyFromBytes(privBytes)
	pubU := priv.PubKey().SerializeUncompressed()
	h := LegacyKeccak256(pubU[1:])
	wantFrom := "0x" + hex.EncodeToString(h[12:])
	if wantFrom != "0x7e5f4552091a69125d5dfcb7b8c2659029395bdf" {
		t.Fatalf("unexpected derived address: %s", wantFrom)
	}

	to := "0x9858EfFD232B4033E47d90003D41EC34EcaEda94"
	valueWei, _ := AmountToWei("0.5")
	rawHex, err := EncodeSignedEIP1559TxForTest(
		HyperEVMTestnetChainID,
		big.NewInt(0),
		big.NewInt(100_000_000),
		big.NewInt(1_000_000_000),
		big.NewInt(21_000),
		to,
		valueWei,
		priv,
	)
	if err != nil {
		t.Fatalf("encode tx failed: %v", err)
	}

	gotFrom, txHash, err := VerifySignedEVMWithdrawalTx(rawHex, HyperEVMTestnetChainID, to, valueWei)
	if err != nil {
		t.Fatalf("expected valid EIP-1559 tx, got %v", err)
	}
	if gotFrom != wantFrom {
		t.Fatalf("recovered signer mismatch: got %s want %s", gotFrom, wantFrom)
	}
	if len(txHash) != 66 {
		t.Fatalf("unexpected txHash: %s", txHash)
	}

	// Reject wrong chain ID
	if _, _, err := VerifySignedEVMWithdrawalTx(rawHex, HyperEVMMainnetChainID, to, valueWei); err == nil {
		t.Fatal("expected error for wrong chain ID")
	}
	// Reject wrong recipient
	if _, _, err := VerifySignedEVMWithdrawalTx(rawHex, HyperEVMTestnetChainID, wantFrom, valueWei); err == nil {
		t.Fatal("expected error for wrong recipient")
	}
	// Reject wrong value
	wrongVal, _ := AmountToWei("0.6")
	if _, _, err := VerifySignedEVMWithdrawalTx(rawHex, HyperEVMTestnetChainID, to, wrongVal); err == nil {
		t.Fatal("expected error for wrong value")
	}

	// Detailed verifier extracts nonce and max gas cost
	_, _, nonce, gasCost, err := VerifySignedEVMWithdrawalTxDetailed(rawHex, HyperEVMTestnetChainID, to, valueWei)
	if err != nil {
		t.Fatalf("expected valid detailed verify, got %v", err)
	}
	if nonce != 0 {
		t.Fatalf("unexpected nonce: got %d want 0", nonce)
	}
	wantGas := big.NewInt(21_000_000_000_000)
	if gasCost.Cmp(wantGas) != 0 {
		t.Fatalf("unexpected max gas cost: got %s want %s", gasCost.String(), wantGas.String())
	}
}

func TestHyperEVMPlatformFeeMath(t *testing.T) {
	oneHype, _ := AmountToWei("1.0")
	minFee := big.NewInt(100_000_000_000_000) // 0.0001 HYPE

	fee := ComputePlatformFeeWei(oneHype, 75, minFee, true)
	want := big.NewInt(7_500_000_000_000_000) // 0.0075 HYPE
	if fee.Cmp(want) != 0 {
		t.Fatalf("0.75%% fee mismatch: got %s want %s", fee.String(), want.String())
	}

	tiny, _ := AmountToWei("0.001")
	if ComputePlatformFeeWei(tiny, 75, minFee, true).Sign() != 0 {
		t.Fatal("expected zero fee below min floor")
	}
	if ComputePlatformFeeWei(oneHype, 75, minFee, false).Sign() != 0 {
		t.Fatal("expected zero fee when disabled")
	}

	minWd := MinWithdrawalWei(75, minFee, true)
	if ComputePlatformFeeWei(minWd, 75, minFee, true).Cmp(minFee) < 0 {
		t.Fatalf("min withdrawal %s should satisfy minFee %s", minWd.String(), minFee.String())
	}
}
