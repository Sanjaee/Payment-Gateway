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
}
