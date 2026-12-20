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
