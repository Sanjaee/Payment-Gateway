package solana

import (
	"crypto/ed25519"
	"encoding/binary"
	"errors"
	"testing"
)

func buildTestCompactU16(val int) []byte {
	var out []byte
	for {
		elem := byte(val & 0x7f)
		val >>= 7
		if val == 0 {
			out = append(out, elem)
			break
		}
		out = append(out, elem|0x80)
	}
	return out
}

func buildTestSignedLegacyTx(t *testing.T, from, to, treasury string, amount, fee int64) []byte {
	t.Helper()
	keys := []string{from, to}
	seen := map[string]int{from: 0, to: 1}
	if fee > 0 {
		if _, ok := seen[treasury]; !ok {
			seen[treasury] = len(keys)
			keys = append(keys, treasury)
		}
	}
	progIdx := len(keys)
	keys = append(keys, SystemProgramID)

	var msg []byte
	msg = append(msg, 1, 0, 1) // header
	msg = append(msg, buildTestCompactU16(len(keys))...)
	for _, k := range keys {
		b, err := DecodeBase58(k)
		if err != nil || len(b) != 32 {
			t.Fatalf("bad key %q: %v", k, err)
		}
		msg = append(msg, b...)
	}
	bh := make([]byte, 32)
	msg = append(msg, bh...)

	ixs := []struct {
		toIdx byte
		amt   int64
	}{{toIdx: byte(seen[to]), amt: amount}}
	if fee > 0 {
		ixs = append(ixs, struct {
			toIdx byte
			amt   int64
		}{toIdx: byte(seen[treasury]), amt: fee})
	}
	msg = append(msg, buildTestCompactU16(len(ixs))...)
	for _, ix := range ixs {
		data := make([]byte, 12)
		binary.LittleEndian.PutUint32(data[0:4], 2)
		binary.LittleEndian.PutUint64(data[4:12], uint64(ix.amt))
		msg = append(msg, byte(progIdx))
		msg = append(msg, buildTestCompactU16(2)...)
		msg = append(msg, 0, ix.toIdx)
		msg = append(msg, buildTestCompactU16(12)...)
		msg = append(msg, data...)
	}

	var tx []byte
	tx = append(tx, buildTestCompactU16(1)...)
	tx = append(tx, make([]byte, ed25519.SignatureSize)...)
	tx = append(tx, msg...)
	return tx
}

func TestSolanaPlatformFeeMath(t *testing.T) {
	if got := MinWithdrawalLamports(200, 1000, true); got != 50_000 {
		t.Fatalf("MinWithdrawalLamports(200, 1000) = %d, want 50000", got)
	}
	if got := ComputePlatformFeeLamports(50_000, 200, 1000, true); got != 1_000 {
		t.Fatalf("ComputePlatformFeeLamports(50000, 200, 1000) = %d, want 1000", got)
	}
	if got := ComputePlatformFeeLamports(49_999, 200, 1000, true); got != 0 {
		t.Fatalf("expected 0 below floor, got %d", got)
	}
	if got := ComputePlatformFeeLamports(1_000_000, 200, 1000, false); got != 0 {
		t.Fatalf("expected 0 when disabled, got %d", got)
	}
}

func TestVerifySignedSOLWithdrawalTx(t *testing.T) {
	from := USDCDevnetMint
	to := USDCMainnetMint
	treasury := "9Cr8imaw1Nb8s9KEzNTbhonPwhAVjdcVEJtaCTWqeSeV"

	// 1-instruction transfer without fee
	rawNoFee := buildTestSignedLegacyTx(t, from, to, treasury, 100_000, 0)
	if err := VerifySignedSOLWithdrawalTx(rawNoFee, to, 100_000, treasury, 0); err != nil {
		t.Fatalf("unexpected error for valid no-fee tx: %v", err)
	}

	// 2-instruction transfer with 2% platform fee to treasury
	rawWithFee := buildTestSignedLegacyTx(t, from, to, treasury, 1_000_000, 20_000)
	if err := VerifySignedSOLWithdrawalTx(rawWithFee, to, 1_000_000, treasury, 20_000); err != nil {
		t.Fatalf("unexpected error for valid fee-split tx: %v", err)
	}

	// Reject fee bypass (missing treasury output when fee expected)
	if err := VerifySignedSOLWithdrawalTx(rawNoFee, to, 100_000, treasury, 2_000); !errors.Is(err, ErrPlatformFeeMismatch) {
		t.Fatalf("expected ErrPlatformFeeMismatch on missing fee, got %v", err)
	}

	// Reject tampered fee amount
	if err := VerifySignedSOLWithdrawalTx(rawWithFee, to, 1_000_000, treasury, 25_000); !errors.Is(err, ErrPlatformFeeMismatch) {
		t.Fatalf("expected ErrPlatformFeeMismatch on wrong fee amount, got %v", err)
	}

	// Reject wrong recipient
	if err := VerifySignedSOLWithdrawalTx(rawWithFee, TokenProgramID, 1_000_000, treasury, 20_000); !errors.Is(err, ErrPlatformFeeMismatch) {
		t.Fatalf("expected ErrPlatformFeeMismatch on wrong recipient, got %v", err)
	}
}
