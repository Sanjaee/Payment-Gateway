package solana

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

const DefaultMinPlatformFeeLamports int64 = 1000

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
	expectedTo = strings.TrimSpace(expectedTo)
	expectedMint = strings.TrimSpace(expectedMint)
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
	if err != nil || ixCount < 1 || ixCount > 2 {
		return "", errors.New("invalid instruction count in SPL withdrawal transaction")
	}

	createCount := 0
	transferCount := 0
	var authority string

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
			if createCount > 1 {
				return "", errors.New("multiple ATA create instructions are not allowed")
			}
			if len(data) > 1 || (len(data) == 1 && data[0] != 0 && data[0] != 1) {
				return "", errors.New("unexpected ATA instruction discriminator")
			}
			if len(ixAccts) < 6 {
				return "", errors.New("ATA create instruction requires at least 6 accounts")
			}
			if ixAccts[1] != expectedDestATA || ixAccts[2] != expectedTo || ixAccts[3] != expectedMint ||
				ixAccts[4] != SystemProgramID || ixAccts[5] != TokenProgramID {
				return "", errors.New("ATA create instruction accounts do not match expected recipient or mint")
			}
		case TokenProgramID:
			transferCount++
			if transferCount > 1 {
				return "", errors.New("multiple SPL token transfer instructions are not allowed")
			}
			if len(data) != 10 || data[0] != 12 {
				return "", errors.New("expected SPL Token TransferChecked instruction")
			}
			amtU64 := binary.LittleEndian.Uint64(data[1:9])
			dec := data[9]
			if amtU64 != uint64(expectedAmount) {
				return "", fmt.Errorf("SPL transfer amount mismatch: got %d want %d", amtU64, expectedAmount)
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
			if dstATA != expectedDestATA {
				return "", errors.New("SPL transfer destination ATA mismatch")
			}
			expectedSrcATA, sErr := DeriveAssociatedTokenAddress(authAddr, expectedMint)
			if sErr != nil || srcATA != expectedSrcATA {
				return "", errors.New("SPL transfer source ATA does not match authority")
			}
			authority = authAddr
		default:
			return "", fmt.Errorf("unexpected program instruction in SPL withdrawal: %s", progID)
		}
	}

	if off != len(rawTx) {
		return "", errors.New("unexpected trailing bytes in solana transaction")
	}
	if transferCount != 1 {
		return "", errors.New("SPL withdrawal must contain exactly one TransferChecked instruction")
	}
	return authority, nil
}
