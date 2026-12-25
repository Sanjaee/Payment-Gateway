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

func buildTestSignedSPLTx(t *testing.T, from, to, mint string, decimals uint8, amount int64, includeCreate bool, extraProgram string) []byte {
	t.Helper()
	srcATA, err := DeriveAssociatedTokenAddress(from, mint)
	if err != nil {
		t.Fatalf("srcATA: %v", err)
	}
	dstATA, err := DeriveAssociatedTokenAddress(to, mint)
	if err != nil {
		t.Fatalf("dstATA: %v", err)
	}

	keys := make([]string, 0, 8)
	keyIdx := make(map[string]byte)
	add := func(k string) byte {
		if idx, ok := keyIdx[k]; ok {
			return idx
		}
		idx := byte(len(keys))
		keyIdx[k] = idx
		keys = append(keys, k)
		return idx
	}

	// Writable signer
	add(from)
	// Writable unsigned
	add(srcATA)
	add(dstATA)
	// Readonly unsigned
	add(to)
	add(mint)
	add(SystemProgramID)
	add(TokenProgramID)
	add(AssocTokenProgID)
	if extraProgram != "" {
		add(extraProgram)
	}

	var msg []byte
	msg = append(msg, 1, 0, 5) // header (simplified for test parser)
	msg = append(msg, buildTestCompactU16(len(keys))...)
	for _, k := range keys {
		b, dErr := DecodeBase58(k)
		if dErr != nil || len(b) != 32 {
			t.Fatalf("bad key %q: %v", k, dErr)
		}
		msg = append(msg, b...)
	}
	msg = append(msg, make([]byte, 32)...) // recentBlockhash

	ixCount := 1
	if includeCreate {
		ixCount++
	}
	if extraProgram != "" {
		ixCount++
	}
	msg = append(msg, buildTestCompactU16(ixCount)...)

	if includeCreate {
		msg = append(msg, keyIdx[AssocTokenProgID])
		msg = append(msg, buildTestCompactU16(6)...)
		msg = append(msg, keyIdx[from], keyIdx[dstATA], keyIdx[to], keyIdx[mint], keyIdx[SystemProgramID], keyIdx[TokenProgramID])
		msg = append(msg, buildTestCompactU16(1)...)
		msg = append(msg, 1) // CreateIdempotent
	}

	data := make([]byte, 10)
	data[0] = 12 // TransferChecked
	binary.LittleEndian.PutUint64(data[1:9], uint64(amount))
	data[9] = decimals
	msg = append(msg, keyIdx[TokenProgramID])
	msg = append(msg, buildTestCompactU16(4)...)
	msg = append(msg, keyIdx[srcATA], keyIdx[mint], keyIdx[dstATA], keyIdx[from])
	msg = append(msg, buildTestCompactU16(10)...)
	msg = append(msg, data...)

	if extraProgram != "" {
		msg = append(msg, keyIdx[extraProgram])
		msg = append(msg, buildTestCompactU16(0)...)
		msg = append(msg, buildTestCompactU16(0)...)
	}

	var tx []byte
	tx = append(tx, buildTestCompactU16(1)...)
	tx = append(tx, make([]byte, ed25519.SignatureSize)...)
	tx = append(tx, msg...)
	return tx
}

func TestVerifySignedSPLWithdrawalTx(t *testing.T) {
	from := "9Cr8imaw1Nb8s9KEzNTbhonPwhAVjdcVEJtaCTWqeSeV"
	to := USDCDevnetMint
	mint := USDTMainnetMint

	// Valid CreateIdempotent + TransferChecked
	raw := buildTestSignedSPLTx(t, from, to, mint, 6, 25_000_000, true, "")
	auth, err := VerifySignedSPLWithdrawalTx(raw, to, mint, 6, 25_000_000)
	if err != nil {
		t.Fatalf("expected valid SPL withdrawal tx, got %v", err)
	}
	if auth != from {
		t.Fatalf("authority mismatch: got %s want %s", auth, from)
	}

	// Valid TransferChecked only (without CreateIdempotent)
	rawNoCreate := buildTestSignedSPLTx(t, from, to, mint, 6, 10_000, false, "")
	if _, err := VerifySignedSPLWithdrawalTx(rawNoCreate, to, mint, 6, 10_000); err != nil {
		t.Fatalf("expected valid TransferChecked-only tx, got %v", err)
	}

	// Reject wrong amount
	if _, err := VerifySignedSPLWithdrawalTx(raw, to, mint, 6, 26_000_000); err == nil {
		t.Fatal("expected error for wrong SPL amount")
	}
	// Reject wrong mint
	if _, err := VerifySignedSPLWithdrawalTx(raw, to, USDCMainnetMint, 6, 25_000_000); err == nil {
		t.Fatal("expected error for wrong SPL mint")
	}
	// Reject wrong decimals
	if _, err := VerifySignedSPLWithdrawalTx(raw, to, mint, 9, 25_000_000); err == nil {
		t.Fatal("expected error for wrong SPL decimals")
	}
	// Reject wrong destination owner/ATA
	if _, err := VerifySignedSPLWithdrawalTx(raw, TokenProgramID, mint, 6, 25_000_000); err == nil {
		t.Fatal("expected error for wrong SPL destination")
	}
	// Reject extra unexpected program instruction
	rawExtra := buildTestSignedSPLTx(t, from, to, mint, 6, 25_000_000, true, SystemProgramID)
	if _, err := VerifySignedSPLWithdrawalTx(rawExtra, to, mint, 6, 25_000_000); err == nil {
		t.Fatal("expected error for extra unexpected instruction")
	}
}

func TestVerifySignedSPLWithdrawalTxWithPlatformFee(t *testing.T) {
	from := "9Cr8imaw1Nb8s9KEzNTbhonPwhAVjdcVEJtaCTWqeSeV"
	to := USDCDevnetMint
	treasury := "DyCtWjBwB3rWCzDcaXiRun4o6x43n7XNqrYprd6pYs71"
	mint := USDTMainnetMint

	// Fee math: 0.50% (50 bps), min 50,000 ($0.05)
	if got := ComputeSPLPlatformFeeUnits(100_000_000, 50, 50_000, true); got != 500_000 {
		t.Fatalf("expected 500000 fee units, got %d", got)
	}
	if got := ComputeSPLPlatformFeeUnits(5_000_000, 50, 50_000, true); got != 0 {
		t.Fatalf("expected 0 fee units below min floor, got %d", got)
	}
	minWd := MinSPLWithdrawalUnits(50, 50_000, true)
	if minWd != 10_000_000 {
		t.Fatalf("expected min withdrawal 10000000 ($10.00), got %d", minWd)
	}

	buildAtomic := func(amt, feeAmt int64, feeOwner string) []byte {
		srcATA, _ := DeriveAssociatedTokenAddress(from, mint)
		dstATA, _ := DeriveAssociatedTokenAddress(to, mint)
		feeATA, _ := DeriveAssociatedTokenAddress(feeOwner, mint)
		keys := make([]string, 0, 12)
		keyIdx := map[string]byte{}
		add := func(k string) byte {
			if idx, ok := keyIdx[k]; ok {
				return idx
			}
			idx := byte(len(keys))
			keyIdx[k] = idx
			keys = append(keys, k)
			return idx
		}
		add(from)
		add(srcATA)
		add(dstATA)
		add(feeATA)
		add(to)
		add(feeOwner)
		add(mint)
		add(SystemProgramID)
		add(TokenProgramID)
		add(AssocTokenProgID)

		var msg []byte
		msg = append(msg, 1, 0, 6)
		msg = append(msg, buildTestCompactU16(len(keys))...)
		for _, k := range keys {
			b, err := DecodeBase58(k)
			if err != nil {
				t.Fatalf("decode key %s: %v", k, err)
			}
			msg = append(msg, b...)
		}
		msg = append(msg, make([]byte, 32)...)
		msg = append(msg, buildTestCompactU16(4)...)

		// CreateIdempotent dest ATA
		msg = append(msg, keyIdx[AssocTokenProgID], 6, keyIdx[from], keyIdx[dstATA], keyIdx[to], keyIdx[mint], keyIdx[SystemProgramID], keyIdx[TokenProgramID], 1, 1)
		// TransferChecked dest
		d1 := make([]byte, 10)
		d1[0] = 12
		binary.LittleEndian.PutUint64(d1[1:9], uint64(amt))
		d1[9] = 6
		msg = append(msg, keyIdx[TokenProgramID], 4, keyIdx[srcATA], keyIdx[mint], keyIdx[dstATA], keyIdx[from], 10)
		msg = append(msg, d1...)
		// CreateIdempotent treasury ATA
		msg = append(msg, keyIdx[AssocTokenProgID], 6, keyIdx[from], keyIdx[feeATA], keyIdx[feeOwner], keyIdx[mint], keyIdx[SystemProgramID], keyIdx[TokenProgramID], 1, 1)
		// TransferChecked treasury
		d2 := make([]byte, 10)
		d2[0] = 12
		binary.LittleEndian.PutUint64(d2[1:9], uint64(feeAmt))
		d2[9] = 6
		msg = append(msg, keyIdx[TokenProgramID], 4, keyIdx[srcATA], keyIdx[mint], keyIdx[feeATA], keyIdx[from], 10)
		msg = append(msg, d2...)

		tx := append(buildTestCompactU16(1), make([]byte, ed25519.SignatureSize)...)
		return append(tx, msg...)
	}

	rawAtomic := buildAtomic(100_000_000, 500_000, treasury)
	auth, err := VerifySignedSPLWithdrawalTxWithFee(rawAtomic, to, mint, 6, 100_000_000, treasury, 500_000)
	if err != nil {
		t.Fatalf("expected valid atomic SPL fee tx, got %v", err)
	}
	if auth != from {
		t.Fatalf("authority mismatch: got %s want %s", auth, from)
	}

	// Tampered fee amount rejected
	if _, err := VerifySignedSPLWithdrawalTxWithFee(rawAtomic, to, mint, 6, 100_000_000, treasury, 600_000); err == nil {
		t.Fatal("expected error for tampered SPL platform fee")
	}
	// Missing fee instruction rejected
	rawNoFee := buildTestSignedSPLTx(t, from, to, mint, 6, 100_000_000, true, "")
	if _, err := VerifySignedSPLWithdrawalTxWithFee(rawNoFee, to, mint, 6, 100_000_000, treasury, 500_000); err == nil {
		t.Fatal("expected error when SPL platform fee output missing")
	}
	// Wrong treasury owner rejected
	if _, err := VerifySignedSPLWithdrawalTxWithFee(rawAtomic, to, mint, 6, 100_000_000, USDCMainnetMint, 500_000); err == nil {
		t.Fatal("expected error for wrong SPL treasury address")
	}
}
