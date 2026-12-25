package solana

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

const (
	DefaultMinPlatformFeeLamports int64 = 1000
	DefaultMinSPLWithdrawalUnits  int64 = 10_000 // 0.01 USDC / USDT (6 decimals)
)

// ComputeSPLPlatformFeeUnits computes the integer SPL token base-unit platform fee.
func ComputeSPLPlatformFeeUnits(amountUnits int64, feeBPS int, minUnits int64, enabled bool) int64 {
	if !enabled || feeBPS <= 0 || amountUnits <= 0 {
		return 0
	}
	if minUnits < 1000 {
		minUnits = 1000
	}
	fee := (amountUnits * int64(feeBPS)) / 10000
	if fee < minUnits {
		return 0
	}
	return fee
}

// MinSPLWithdrawalUnits returns the minimum SPL withdrawal amount (base units)
// required so the fee meets minUnits when SPL platform fees are enabled.
func MinSPLWithdrawalUnits(feeBPS int, minUnits int64, enabled bool) int64 {
	if !enabled || feeBPS <= 0 {
		return DefaultMinSPLWithdrawalUnits
	}
	if minUnits < 1000 {
		minUnits = 1000
	}
	minAmt := (minUnits*10000 + int64(feeBPS) - 1) / int64(feeBPS)
	if minAmt < DefaultMinSPLWithdrawalUnits {
		return DefaultMinSPLWithdrawalUnits
	}
	return minAmt
}

var ErrPlatformFeeMismatch = errors.New("solana transaction platform fee output verification failed")

// ComputePlatformFeeLamports computes the integer lamport platform fee matching BTC's BPS logic.
func ComputePlatformFeeLamports(amountLamports int64, feeBPS int, minLamports int64, enabled bool) int64 {
	if !enabled || feeBPS <= 0 || amountLamports <= 0 {
		return 0
	}
	if minLamports < DefaultMinPlatformFeeLamports {
		minLamports = DefaultMinPlatformFeeLamports
	}
	fee := (amountLamports * int64(feeBPS)) / 10000
	if fee < minLamports {
		return 0
	}
	return fee
}

// MinWithdrawalLamports returns the minimum SOL withdrawal (in lamports) required so that
// the platform fee output meets minLamports when platform fees are enabled.
func MinWithdrawalLamports(feeBPS int, minLamports int64, enabled bool) int64 {
	if !enabled || feeBPS <= 0 {
		return DefaultMinPlatformFeeLamports
	}
	if minLamports < DefaultMinPlatformFeeLamports {
		minLamports = DefaultMinPlatformFeeLamports
	}
	minAmt := (minLamports*10000 + int64(feeBPS) - 1) / int64(feeBPS)
	if minAmt < DefaultMinPlatformFeeLamports {
		return DefaultMinPlatformFeeLamports
	}
	return minAmt
}

type ParsedRawSOLTransfer struct {
	From     string
	To       string
	Lamports int64
}

func readCompactU16(buf []byte, off int) (int, int, error) {
	val := 0
	for i := 0; i < 3; i++ {
		if off >= len(buf) {
			return 0, 0, errors.New("truncated compact-u16")
		}
		b := buf[off]
		off++
		val |= int(b&0x7f) << (7 * i)
		if (b & 0x80) == 0 {
			return val, off, nil
		}
	}
	return 0, 0, errors.New("compact-u16 overflow")
}

// ParseSignedLegacySOLTransfers strictly decodes a signed legacy Solana transaction and returns
// its SystemProgram.transfer instructions. Rejects versioned headers, non-transfer instructions,
// and malformed lengths so platform fee verification cannot be bypassed.
func ParseSignedLegacySOLTransfers(rawTx []byte) ([]ParsedRawSOLTransfer, error) {
	if len(rawTx) < 100 || len(rawTx) > 1232 {
		return nil, errors.New("invalid solana transaction byte length")
	}
	sigCount, off, err := readCompactU16(rawTx, 0)
	if err != nil || sigCount < 1 || sigCount > 16 {
		return nil, errors.New("invalid signature count in solana transaction")
	}
	sigBytes := sigCount * 64
	if off+sigBytes+3 > len(rawTx) {
		return nil, errors.New("truncated signatures or message header")
	}
	off += sigBytes

	// Reject versioned (v0) message prefix bit when verifying strict legacy withdrawals.
	if (rawTx[off] & 0x80) != 0 {
		return nil, errors.New("unsupported versioned solana transaction")
	}
	off += 3 // header: numRequiredSignatures, numReadonlySigned, numReadonlyUnsigned

	acctCount, off, err := readCompactU16(rawTx, off)
	if err != nil || acctCount < 2 || acctCount > 64 {
		return nil, errors.New("invalid account key count in solana transaction")
	}
	if off+acctCount*32+32 > len(rawTx) {
		return nil, errors.New("truncated account keys or blockhash")
	}
	acctKeys := make([]string, acctCount)
	for i := 0; i < acctCount; i++ {
		acctKeys[i] = EncodeBase58(rawTx[off : off+32])
		off += 32
	}
	off += 32 // recentBlockhash

	ixCount, off, err := readCompactU16(rawTx, off)
	if err != nil || ixCount < 1 || ixCount > 16 {
		return nil, errors.New("invalid instruction count in solana transaction")
	}

	transfers := make([]ParsedRawSOLTransfer, 0, ixCount)
	for i := 0; i < ixCount; i++ {
		if off >= len(rawTx) {
			return nil, errors.New("truncated instruction programIdIndex")
		}
		progIdx := int(rawTx[off])
		off++
		if progIdx >= len(acctKeys) {
			return nil, errors.New("programIdIndex out of range")
		}
		if acctKeys[progIdx] != SystemProgramID {
			return nil, fmt.Errorf("unexpected program instruction: %s", acctKeys[progIdx])
		}

		numAccts, nextOff, err := readCompactU16(rawTx, off)
		if err != nil || numAccts != 2 {
			return nil, errors.New("expected exactly 2 accounts on SystemProgram transfer")
		}
		off = nextOff
		if off+numAccts > len(rawTx) {
			return nil, errors.New("truncated instruction accounts")
		}
		fromIdx := int(rawTx[off])
		toIdx := int(rawTx[off+1])
		off += 2
		if fromIdx >= len(acctKeys) || toIdx >= len(acctKeys) {
			return nil, errors.New("instruction account index out of range")
		}

		dataLen, nextOff, err := readCompactU16(rawTx, off)
		if err != nil || dataLen != 12 {
			return nil, errors.New("expected 12-byte SystemProgram transfer data")
		}
		off = nextOff
		if off+dataLen > len(rawTx) {
			return nil, errors.New("truncated instruction data")
		}
		opCode := binary.LittleEndian.Uint32(rawTx[off : off+4])
		lamportsU64 := binary.LittleEndian.Uint64(rawTx[off+4 : off+12])
		off += 12
		if opCode != 2 {
			return nil, fmt.Errorf("unexpected SystemProgram instruction opcode %d", opCode)
		}
		if lamportsU64 == 0 || lamportsU64 > uint64(^uint64(0)>>1) {
			return nil, errors.New("invalid transfer lamports amount")
		}
		transfers = append(transfers, ParsedRawSOLTransfer{
			From:     acctKeys[fromIdx],
			To:       acctKeys[toIdx],
			Lamports: int64(lamportsU64),
		})
	}
	if off != len(rawTx) {
		return nil, errors.New("unexpected trailing bytes in solana transaction")
	}
	return transfers, nil
}

// VerifySignedSOLWithdrawalTx cryptographically verifies that the signed raw transaction transfers
// exact expectedAmount to expectedTo and (when expectedFee > 0) exact expectedFee to treasuryAddr,
// with zero unexpected third-party outputs.
func VerifySignedSOLWithdrawalTx(rawTx []byte, expectedTo string, expectedAmount int64, treasuryAddr string, expectedFee int64) error {
	expectedTo = strings.TrimSpace(expectedTo)
	treasuryAddr = strings.TrimSpace(treasuryAddr)
	if err := ValidateAddress(expectedTo); err != nil {
		return err
	}
	if expectedAmount <= 0 {
		return errors.New("expected withdrawal amount must be positive")
	}
	if expectedFee > 0 {
		if err := ValidateAddress(treasuryAddr); err != nil {
			return fmt.Errorf("%w: invalid treasury address", ErrPlatformFeeMismatch)
		}
	}

	transfers, err := ParseSignedLegacySOLTransfers(rawTx)
	if err != nil {
		return err
	}

	totalsByDest := make(map[string]int64, 2)
	for _, tr := range transfers {
		totalsByDest[tr.To] += tr.Lamports
	}

	expectedTotals := map[string]int64{expectedTo: expectedAmount}
	if expectedFee > 0 {
		expectedTotals[treasuryAddr] += expectedFee
	}
	if len(totalsByDest) != len(expectedTotals) {
		return fmt.Errorf("%w: unexpected recipient count", ErrPlatformFeeMismatch)
	}
	for dest, want := range expectedTotals {
		got, ok := totalsByDest[dest]
		if !ok || got != want {
			return fmt.Errorf("%w: destination %s amount mismatch (got %d want %d)", ErrPlatformFeeMismatch, dest, got, want)
		}
	}
	return nil
}

// VerifySignedSPLWithdrawalTx strictly decodes a signed legacy Solana transaction and ensures it
// executes at most one Associated Token Account Create/CreateIdempotent instruction (matching the
// exact expected destination ATA, owner, and mint) and exactly one SPL Token TransferChecked
// instruction sending exact expectedAmount with expectedDecimals to expectedTo's canonical ATA.
// Returns the verified authority (sender owner) address.
func VerifySignedSPLWithdrawalTx(rawTx []byte, expectedTo, expectedMint string, expectedDecimals uint8, expectedAmount int64) (string, error) {
	return VerifySignedSPLWithdrawalTxWithFee(rawTx, expectedTo, expectedMint, expectedDecimals, expectedAmount, "", 0)
}

// VerifySignedSPLWithdrawalTxWithFee strictly decodes a signed legacy Solana transaction and
// verifies exact TransferChecked outputs to expectedTo's canonical ATA and (when expectedFeeUnits > 0)
// to treasuryOwner's canonical ATA, with optional CreateIdempotent ATA instructions only for those
// exact owner/mint pairs and zero unexpected programs or recipients.
func VerifySignedSPLWithdrawalTxWithFee(rawTx []byte, expectedTo, expectedMint string, expectedDecimals uint8, expectedAmount int64, treasuryOwner string, expectedFeeUnits int64) (string, error) {
	expectedTo = strings.TrimSpace(expectedTo)
	expectedMint = strings.TrimSpace(expectedMint)
	treasuryOwner = strings.TrimSpace(treasuryOwner)
	if err := ValidateAddress(expectedTo); err != nil {
		return "", err
	}
	if err := ValidateAddress(expectedMint); err != nil {
		return "", err
	}
	if expectedAmount <= 0 {
		return "", errors.New("expected SPL withdrawal amount must be positive")
	}
	expectedDestATA, err := DeriveAssociatedTokenAddress(expectedTo, expectedMint)
	if err != nil {
		return "", err
	}
	var expectedTreasuryATA string
	if expectedFeeUnits > 0 {
		if err := ValidateAddress(treasuryOwner); err != nil {
			return "", fmt.Errorf("%w: invalid SPL treasury address", ErrPlatformFeeMismatch)
		}
		expectedTreasuryATA, err = DeriveAssociatedTokenAddress(treasuryOwner, expectedMint)
		if err != nil {
			return "", err
		}
	}

	if len(rawTx) < 100 || len(rawTx) > 1232 {
		return "", errors.New("invalid solana transaction byte length")
	}
	sigCount, off, err := readCompactU16(rawTx, 0)
	if err != nil || sigCount < 1 || sigCount > 16 {
		return "", errors.New("invalid signature count in solana transaction")
	}
	sigBytes := sigCount * 64
	if off+sigBytes+3 > len(rawTx) {
		return "", errors.New("truncated signatures or message header")
	}
	off += sigBytes

	if (rawTx[off] & 0x80) != 0 {
		return "", errors.New("unsupported versioned solana transaction")
	}
	off += 3 // header

	acctCount, off, err := readCompactU16(rawTx, off)
	if err != nil || acctCount < 4 || acctCount > 64 {
		return "", errors.New("invalid account key count in SPL transaction")
	}
	if off+acctCount*32+32 > len(rawTx) {
		return "", errors.New("truncated account keys or blockhash")
	}
	acctKeys := make([]string, acctCount)
	for i := 0; i < acctCount; i++ {
		acctKeys[i] = EncodeBase58(rawTx[off : off+32])
		off += 32
	}
	off += 32 // recentBlockhash

	ixCount, off, err := readCompactU16(rawTx, off)
	maxIx := 2
	if expectedFeeUnits > 0 {
		maxIx = 4
	}
	if err != nil || ixCount < 1 || ixCount > maxIx {
		return "", errors.New("invalid instruction count in SPL withdrawal transaction")
	}

	createCount := 0
	maxCreates := 1
	if expectedFeeUnits > 0 {
		maxCreates = 2
	}
	transferCount := 0
	var authority string
	totalsByDestATA := make(map[string]int64, 2)

	for i := 0; i < ixCount; i++ {
		if off >= len(rawTx) {
			return "", errors.New("truncated instruction programIdIndex")
		}
		progIdx := int(rawTx[off])
		off++
		if progIdx >= len(acctKeys) {
			return "", errors.New("programIdIndex out of range")
		}
		progID := acctKeys[progIdx]

		numAccts, nextOff, err := readCompactU16(rawTx, off)
		if err != nil || off == nextOff || numAccts > 16 {
			return "", errors.New("invalid instruction account count")
		}
		off = nextOff
		if off+numAccts > len(rawTx) {
			return "", errors.New("truncated instruction accounts")
		}
		ixAccts := make([]string, numAccts)
		for j := 0; j < numAccts; j++ {
			idx := int(rawTx[off+j])
			if idx >= len(acctKeys) {
				return "", errors.New("instruction account index out of range")
			}
			ixAccts[j] = acctKeys[idx]
		}
		off += numAccts

		dataLen, nextOff, err := readCompactU16(rawTx, off)
		if err != nil || dataLen > 64 {
			return "", errors.New("invalid instruction data length")
		}
		off = nextOff
		if off+dataLen > len(rawTx) {
			return "", errors.New("truncated instruction data")
		}
		data := rawTx[off : off+dataLen]
		off += dataLen

		switch progID {
		case AssocTokenProgID:
			createCount++
			if createCount > maxCreates {
				return "", errors.New("multiple ATA create instructions are not allowed")
			}
			if len(data) > 1 || (len(data) == 1 && data[0] != 0 && data[0] != 1) {
				return "", errors.New("unexpected ATA instruction discriminator")
			}
			if len(ixAccts) < 6 {
				return "", errors.New("ATA create instruction requires at least 6 accounts")
			}
			matchesDest := ixAccts[1] == expectedDestATA && ixAccts[2] == expectedTo && ixAccts[3] == expectedMint
			matchesTreasury := expectedFeeUnits > 0 && ixAccts[1] == expectedTreasuryATA && ixAccts[2] == treasuryOwner && ixAccts[3] == expectedMint
			if (!matchesDest && !matchesTreasury) || ixAccts[4] != SystemProgramID || ixAccts[5] != TokenProgramID {
				return "", errors.New("ATA create instruction accounts do not match expected recipient or mint")
			}
		case TokenProgramID:
			transferCount++
			if transferCount > maxCreates {
				return "", errors.New("multiple SPL token transfer instructions are not allowed")
			}
			if len(data) != 10 || data[0] != 12 {
				return "", errors.New("expected SPL Token TransferChecked instruction")
			}
			amtU64 := binary.LittleEndian.Uint64(data[1:9])
			dec := data[9]
			if amtU64 == 0 || amtU64 > uint64(^uint64(0)>>1) {
				return "", errors.New("invalid SPL transfer amount")
			}
			if dec != expectedDecimals {
				return "", fmt.Errorf("SPL transfer decimals mismatch: got %d want %d", dec, expectedDecimals)
			}
			if len(ixAccts) != 4 {
				return "", errors.New("SPL TransferChecked requires exactly 4 accounts")
			}
			srcATA, mint, dstATA, authAddr := ixAccts[0], ixAccts[1], ixAccts[2], ixAccts[3]
			if mint != expectedMint {
				return "", errors.New("SPL transfer mint mismatch")
			}
			expectedSrcATA, sErr := DeriveAssociatedTokenAddress(authAddr, expectedMint)
			if sErr != nil || srcATA != expectedSrcATA {
				return "", errors.New("SPL transfer source ATA does not match authority")
			}
			if authority != "" && authority != authAddr {
				return "", errors.New("SPL transfer authority mismatch across instructions")
			}
			authority = authAddr
			totalsByDestATA[dstATA] += int64(amtU64)
		default:
			return "", fmt.Errorf("unexpected program instruction in SPL withdrawal: %s", progID)
		}
	}

	if off != len(rawTx) {
		return "", errors.New("unexpected trailing bytes in solana transaction")
	}
	if transferCount < 1 {
		return "", errors.New("SPL withdrawal must contain at least one TransferChecked instruction")
	}
	expectedTotals := map[string]int64{expectedDestATA: expectedAmount}
	if expectedFeeUnits > 0 {
		expectedTotals[expectedTreasuryATA] += expectedFeeUnits
	}
	if len(totalsByDestATA) != len(expectedTotals) {
		return "", fmt.Errorf("%w: unexpected SPL recipient count", ErrPlatformFeeMismatch)
	}
	for dstATA, want := range expectedTotals {
		got, ok := totalsByDestATA[dstATA]
		if !ok || got != want {
			return "", fmt.Errorf("%w: SPL transfer amount mismatch for %s (got %d want %d)", ErrPlatformFeeMismatch, dstATA, got, want)
		}
	}
	return authority, nil
}
