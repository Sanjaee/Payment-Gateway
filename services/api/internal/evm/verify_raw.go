package evm

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/btcsuite/btcd/btcec/v2"
	"github.com/btcsuite/btcd/btcec/v2/ecdsa"
)

// rlpItem represents either a byte slice or a list of RLP items.
type rlpItem struct {
	isList bool
	bytes  []byte
	list   []rlpItem
}

func rlpDecode(data []byte) (rlpItem, int, error) {
	if len(data) == 0 {
		return rlpItem{}, 0, errors.New("rlp: empty input")
	}
	prefix := data[0]
	switch {
	case prefix <= 0x7f:
		return rlpItem{bytes: []byte{prefix}}, 1, nil
	case prefix <= 0xb7:
		l := int(prefix - 0x80)
		if 1+l > len(data) {
			return rlpItem{}, 0, errors.New("rlp: truncated short string")
		}
		if l == 1 && data[1] < 0x80 {
			return rlpItem{}, 0, errors.New("rlp: non-canonical single byte string")
		}
		out := make([]byte, l)
		copy(out, data[1:1+l])
		return rlpItem{bytes: out}, 1 + l, nil
	case prefix <= 0xbf:
		lenOfLen := int(prefix - 0xb7)
		if 1+lenOfLen > len(data) {
			return rlpItem{}, 0, errors.New("rlp: truncated long string length")
		}
		if data[1] == 0 {
			return rlpItem{}, 0, errors.New("rlp: leading zero in length")
		}
		l := 0
		for i := 0; i < lenOfLen; i++ {
			l = (l << 8) | int(data[1+i])
		}
		if l < 56 || 1+lenOfLen+l > len(data) {
			return rlpItem{}, 0, errors.New("rlp: invalid long string length")
		}
		out := make([]byte, l)
		copy(out, data[1+lenOfLen:1+lenOfLen+l])
		return rlpItem{bytes: out}, 1 + lenOfLen + l, nil
	case prefix <= 0xf7:
		l := int(prefix - 0xc0)
		if 1+l > len(data) {
			return rlpItem{}, 0, errors.New("rlp: truncated short list")
		}
		items, err := rlpDecodeListItems(data[1 : 1+l])
		if err != nil {
			return rlpItem{}, 0, err
		}
		return rlpItem{isList: true, list: items}, 1 + l, nil
	default:
		lenOfLen := int(prefix - 0xf7)
		if 1+lenOfLen > len(data) {
			return rlpItem{}, 0, errors.New("rlp: truncated long list length")
		}
		if data[1] == 0 {
			return rlpItem{}, 0, errors.New("rlp: leading zero in list length")
		}
		l := 0
		for i := 0; i < lenOfLen; i++ {
			l = (l << 8) | int(data[1+i])
		}
		if l < 56 || 1+lenOfLen+l > len(data) {
			return rlpItem{}, 0, errors.New("rlp: invalid long list length")
		}
		items, err := rlpDecodeListItems(data[1+lenOfLen : 1+lenOfLen+l])
		if err != nil {
			return rlpItem{}, 0, err
		}
		return rlpItem{isList: true, list: items}, 1 + lenOfLen + l, nil
	}
}

func rlpDecodeListItems(data []byte) ([]rlpItem, error) {
	items := make([]rlpItem, 0)
	off := 0
	for off < len(data) {
		it, n, err := rlpDecode(data[off:])
		if err != nil {
			return nil, err
		}
		items = append(items, it)
		off += n
	}
	return items, nil
}

func rlpEncodeLength(l int, offset byte) []byte {
	if l < 56 {
		return []byte{offset + byte(l)}
	}
	var lenBytes []byte
	tmp := l
	for tmp > 0 {
		lenBytes = append([]byte{byte(tmp & 0xff)}, lenBytes...)
		tmp >>= 8
	}
	return append([]byte{offset + 55 + byte(len(lenBytes))}, lenBytes...)
}

func rlpEncodeBytes(b []byte) []byte {
	if len(b) == 1 && b[0] < 0x80 {
		return []byte{b[0]}
	}
	return append(rlpEncodeLength(len(b), 0x80), b...)
}

func rlpEncodeItem(it rlpItem) []byte {
	if !it.isList {
		return rlpEncodeBytes(it.bytes)
	}
	var buf bytes.Buffer
	for _, child := range it.list {
		buf.Write(rlpEncodeItem(child))
	}
	return append(rlpEncodeLength(buf.Len(), 0xc0), buf.Bytes()...)
}

func rlpBytesToBigInt(b []byte) *big.Int {
	if len(b) == 0 {
		return big.NewInt(0)
	}
	return new(big.Int).SetBytes(b)
}

func bigIntToMinBytes(v *big.Int) []byte {
	if v == nil || v.Sign() == 0 {
		return nil
	}
	return v.Bytes()
}

func EncodeSignedEIP1559TxForTest(chainID int64, nonce, maxPriorityFee, maxFee, gasLimit *big.Int, toAddr string, valueWei *big.Int, privKey *btcec.PrivateKey) (string, error) {
	toBytes, err := DecodeAddressBytes(toAddr)
	if err != nil {
		return "", err
	}
	unsigned := rlpItem{
		isList: true,
		list: []rlpItem{
			{bytes: bigIntToMinBytes(big.NewInt(chainID))},
			{bytes: bigIntToMinBytes(nonce)},
			{bytes: bigIntToMinBytes(maxPriorityFee)},
			{bytes: bigIntToMinBytes(maxFee)},
			{bytes: bigIntToMinBytes(gasLimit)},
			{bytes: toBytes},
			{bytes: bigIntToMinBytes(valueWei)},
			{bytes: nil}, // empty data
			{isList: true, list: nil},
		},
	}
	unsignedPayload := append([]byte{0x02}, rlpEncodeItem(unsigned)...)
	digest := LegacyKeccak256(unsignedPayload)

	compact := ecdsa.SignCompact(privKey, digest[:], false) // [27+recId, r(32), s(32)]
	yParity := compact[0] - 27
	rBytes := bigIntToMinBytes(new(big.Int).SetBytes(compact[1:33]))
	sBytes := bigIntToMinBytes(new(big.Int).SetBytes(compact[33:65]))

	var yBytes []byte
	if yParity != 0 {
		yBytes = []byte{yParity}
	}
	signedList := rlpItem{
		isList: true,
		list: append(append([]rlpItem{}, unsigned.list...),
			rlpItem{bytes: yBytes},
			rlpItem{bytes: rBytes},
			rlpItem{bytes: sBytes},
		),
	}
	raw := append([]byte{0x02}, rlpEncodeItem(signedList)...)
	return "0x" + hex.EncodeToString(raw), nil
}

// DefaultMinPlatformFeeWei is 0.0001 HYPE (10^14 wei).
var DefaultMinPlatformFeeWei = big.NewInt(100_000_000_000_000)

// ComputePlatformFeeWei computes the integer wei platform fee using exact big.Int arithmetic.
func ComputePlatformFeeWei(amountWei *big.Int, feeBPS int, minWei *big.Int, enabled bool) *big.Int {
	if !enabled || feeBPS <= 0 || amountWei == nil || amountWei.Sign() <= 0 {
		return big.NewInt(0)
	}
	floor := new(big.Int).Set(DefaultMinPlatformFeeWei)
	if minWei != nil && minWei.Sign() > 0 {
		floor = new(big.Int).Set(minWei)
	}
	fee := new(big.Int).Mul(amountWei, big.NewInt(int64(feeBPS)))
	fee.Div(fee, big.NewInt(10_000))
	if fee.Cmp(floor) < 0 {
		return big.NewInt(0)
	}
	return fee
}

// MinWithdrawalWei returns the minimum HYPE withdrawal (in wei) required so the platform fee
// meets minWei when platform fees are enabled.
func MinWithdrawalWei(feeBPS int, minWei *big.Int, enabled bool) *big.Int {
	floor := new(big.Int).Set(DefaultMinPlatformFeeWei)
	if !enabled || feeBPS <= 0 {
		return floor
	}
	if minWei != nil && minWei.Sign() > 0 {
		floor = new(big.Int).Set(minWei)
	}
	num := new(big.Int).Mul(floor, big.NewInt(10_000))
	den := big.NewInt(int64(feeBPS))
	num.Add(num, new(big.Int).Sub(den, big.NewInt(1)))
	minAmt := num.Div(num, den)
	if minAmt.Cmp(DefaultMinPlatformFeeWei) < 0 {
		return new(big.Int).Set(DefaultMinPlatformFeeWei)
	}
	return minAmt
}

// VerifySignedEVMWithdrawalTx strictly decodes and cryptographically verifies a signed
// EIP-1559 (Type-2) native HYPE withdrawal transaction, returning normalized (fromAddr, txHash).
func VerifySignedEVMWithdrawalTx(rawHex string, expectedChainID int64, expectedTo string, expectedValueWei *big.Int) (string, string, error) {
	fromAddr, txHash, _, _, err := VerifySignedEVMWithdrawalTxDetailed(rawHex, expectedChainID, expectedTo, expectedValueWei)
	return fromAddr, txHash, err
}

// VerifySignedEVMWithdrawalTxDetailed verifies an EIP-1559 (Type-2) native HYPE transfer and
// also returns its verified nonce and maximum gas cost (maxFeePerGas * gasLimit).
func VerifySignedEVMWithdrawalTxDetailed(rawHex string, expectedChainID int64, expectedTo string, expectedValueWei *big.Int) (string, string, uint64, *big.Int, error) {
	cleaned := strings.TrimSpace(rawHex)
	cleaned = strings.TrimPrefix(strings.TrimPrefix(cleaned, "0x"), "0X")
	if len(cleaned) < 20 || len(cleaned) > 4096 {
		return "", "", 0, nil, errors.New("invalid raw EVM transaction hex length")
	}
	raw, err := hex.DecodeString(cleaned)
	if err != nil {
		return "", "", 0, nil, errors.New("invalid raw EVM transaction hex encoding")
	}
	if len(raw) < 2 || raw[0] != 0x02 {
		return "", "", 0, nil, errors.New("only EIP-1559 (type 0x02) transactions are accepted")
	}
	item, consumed, err := rlpDecode(raw[1:])
	if err != nil {
		return "", "", 0, nil, fmt.Errorf("invalid RLP payload: %w", err)
	}
	if consumed != len(raw)-1 {
		return "", "", 0, nil, errors.New("unexpected trailing bytes in EVM transaction")
	}
	if !item.isList || len(item.list) != 12 {
		return "", "", 0, nil, errors.New("expected 12 fields in EIP-1559 transaction")
	}
	f := item.list
	for _, idx := range []int{0, 1, 2, 3, 4, 5, 6, 7, 9, 10, 11} {
		if f[idx].isList {
			return "", "", 0, nil, fmt.Errorf("unexpected list at tx field %d", idx)
		}
	}
	if !f[8].isList || len(f[8].list) != 0 {
		return "", "", 0, nil, errors.New("accessList must be empty on native transfer")
	}
	chainID := rlpBytesToBigInt(f[0].bytes)
	if chainID.Cmp(big.NewInt(expectedChainID)) != 0 {
		return "", "", 0, nil, fmt.Errorf("chain ID mismatch: got %s want %d", chainID.String(), expectedChainID)
	}
	nonceBig := rlpBytesToBigInt(f[1].bytes)
	if !nonceBig.IsUint64() {
		return "", "", 0, nil, errors.New("nonce exceeds uint64 range")
	}
	maxFeePerGas := rlpBytesToBigInt(f[3].bytes)
	gasLimit := rlpBytesToBigInt(f[4].bytes)
	if gasLimit.Cmp(big.NewInt(21_000)) < 0 || gasLimit.Cmp(big.NewInt(100_000)) > 0 {
		return "", "", 0, nil, fmt.Errorf("unexpected gas limit %s", gasLimit.String())
	}
	maxFeeCostWei := new(big.Int).Mul(maxFeePerGas, gasLimit)
	if len(f[5].bytes) != 20 {
		return "", "", 0, nil, errors.New("destination address must be 20 bytes")
	}
	wantToBytes, err := DecodeAddressBytes(expectedTo)
	if err != nil {
		return "", "", 0, nil, err
	}
	if !bytes.Equal(f[5].bytes, wantToBytes) {
		return "", "", 0, nil, errors.New("destination address mismatch in signed EVM transaction")
	}
	valueWei := rlpBytesToBigInt(f[6].bytes)
	if expectedValueWei == nil || expectedValueWei.Sign() <= 0 || valueWei.Cmp(expectedValueWei) != 0 {
		return "", "", 0, nil, fmt.Errorf("transfer value mismatch: got %s want %s", valueWei.String(), expectedValueWei.String())
	}
	if len(f[7].bytes) != 0 {
		return "", "", 0, nil, errors.New("native HYPE withdrawal must have empty calldata")
	}

	yParityBig := rlpBytesToBigInt(f[9].bytes)
	if !yParityBig.IsUint64() || yParityBig.Uint64() > 1 {
		return "", "", 0, nil, errors.New("invalid yParity in EIP-1559 signature")
	}
	yParity := byte(yParityBig.Uint64())

	rVal := rlpBytesToBigInt(f[10].bytes)
	sVal := rlpBytesToBigInt(f[11].bytes)
	if rVal.Sign() <= 0 || sVal.Sign() <= 0 || len(f[10].bytes) > 32 || len(f[11].bytes) > 32 {
		return "", "", 0, nil, errors.New("invalid r/s signature scalar")
	}
	// Reject malleable high-S signatures (EIP-2).
	halfN := new(big.Int).Rsh(btcec.S256().N, 1)
	if sVal.Cmp(halfN) > 0 {
		return "", "", 0, nil, errors.New("non-canonical high-S signature rejected")
	}

	unsigned := rlpItem{isList: true, list: f[:9]}
	unsignedPayload := append([]byte{0x02}, rlpEncodeItem(unsigned)...)
	sighash := LegacyKeccak256(unsignedPayload)

	var compact [65]byte
	compact[0] = 27 + yParity
	rPadded := rVal.Bytes()
	sPadded := sVal.Bytes()
	copy(compact[33-len(rPadded):33], rPadded)
	copy(compact[65-len(sPadded):65], sPadded)

	pub, _, err := ecdsa.RecoverCompact(compact[:], sighash[:])
	if err != nil {
		return "", "", 0, nil, fmt.Errorf("failed to recover EVM signer: %w", err)
	}
	uncompressed := pub.SerializeUncompressed() // 65 bytes: 0x04 || X || Y
	addrHash := LegacyKeccak256(uncompressed[1:])
	fromAddr := "0x" + hex.EncodeToString(addrHash[12:])

	txHashBytes := LegacyKeccak256(raw)
	txHash := "0x" + hex.EncodeToString(txHashBytes[:])
	return fromAddr, txHash, nonceBig.Uint64(), maxFeeCostWei, nil
}
