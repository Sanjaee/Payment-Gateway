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

// VerifySignedEVMWithdrawalTx strictly decodes and cryptographically verifies a signed
// EIP-1559 (Type-2) native HYPE withdrawal transaction, returning normalized (fromAddr, txHash).
func VerifySignedEVMWithdrawalTx(rawHex string, expectedChainID int64, expectedTo string, expectedValueWei *big.Int) (string, string, error) {
	cleaned := strings.TrimSpace(rawHex)
	cleaned = strings.TrimPrefix(strings.TrimPrefix(cleaned, "0x"), "0X")
	if len(cleaned) < 20 || len(cleaned) > 4096 {
		return "", "", errors.New("invalid raw EVM transaction hex length")
	}
	raw, err := hex.DecodeString(cleaned)
	if err != nil {
		return "", "", errors.New("invalid raw EVM transaction hex encoding")
	}
	if len(raw) < 2 || raw[0] != 0x02 {
		return "", "", errors.New("only EIP-1559 (type 0x02) transactions are accepted")
	}
	item, consumed, err := rlpDecode(raw[1:])
	if err != nil {
		return "", "", fmt.Errorf("invalid RLP payload: %w", err)
	}
	if consumed != len(raw)-1 {
		return "", "", errors.New("unexpected trailing bytes in EVM transaction")
	}
	if !item.isList || len(item.list) != 12 {
		return "", "", errors.New("expected 12 fields in EIP-1559 transaction")
	}
	f := item.list
	for _, idx := range []int{0, 1, 2, 3, 4, 5, 6, 7, 9, 10, 11} {
		if f[idx].isList {
			return "", "", fmt.Errorf("unexpected list at tx field %d", idx)
		}
	}
	if !f[8].isList || len(f[8].list) != 0 {
		return "", "", errors.New("accessList must be empty on native transfer")
	}
	chainID := rlpBytesToBigInt(f[0].bytes)
	if chainID.Cmp(big.NewInt(expectedChainID)) != 0 {
		return "", "", fmt.Errorf("chain ID mismatch: got %s want %d", chainID.String(), expectedChainID)
	}
	gasLimit := rlpBytesToBigInt(f[4].bytes)
	if gasLimit.Cmp(big.NewInt(21_000)) < 0 || gasLimit.Cmp(big.NewInt(100_000)) > 0 {
		return "", "", fmt.Errorf("unexpected gas limit %s", gasLimit.String())
	}
	if len(f[5].bytes) != 20 {
		return "", "", errors.New("destination address must be 20 bytes")
	}
	wantToBytes, err := DecodeAddressBytes(expectedTo)
	if err != nil {
		return "", "", err
	}
	if !bytes.Equal(f[5].bytes, wantToBytes) {
		return "", "", errors.New("destination address mismatch in signed EVM transaction")
	}
	valueWei := rlpBytesToBigInt(f[6].bytes)
	if expectedValueWei == nil || expectedValueWei.Sign() <= 0 || valueWei.Cmp(expectedValueWei) != 0 {
		return "", "", fmt.Errorf("transfer value mismatch: got %s want %s", valueWei.String(), expectedValueWei.String())
	}
	if len(f[7].bytes) != 0 {
		return "", "", errors.New("native HYPE withdrawal must have empty calldata")
	}

	yParityBig := rlpBytesToBigInt(f[9].bytes)
	if !yParityBig.IsUint64() || yParityBig.Uint64() > 1 {
		return "", "", errors.New("invalid yParity in EIP-1559 signature")
	}
	yParity := byte(yParityBig.Uint64())

	rVal := rlpBytesToBigInt(f[10].bytes)
	sVal := rlpBytesToBigInt(f[11].bytes)
	if rVal.Sign() <= 0 || sVal.Sign() <= 0 || len(f[10].bytes) > 32 || len(f[11].bytes) > 32 {
		return "", "", errors.New("invalid r/s signature scalar")
	}
	// Reject malleable high-S signatures (EIP-2).
	halfN := new(big.Int).Rsh(btcec.S256().N, 1)
	if sVal.Cmp(halfN) > 0 {
		return "", "", errors.New("non-canonical high-S signature rejected")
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
		return "", "", fmt.Errorf("failed to recover EVM signer: %w", err)
	}
	uncompressed := pub.SerializeUncompressed() // 65 bytes: 0x04 || X || Y
	addrHash := LegacyKeccak256(uncompressed[1:])
	fromAddr := "0x" + hex.EncodeToString(addrHash[12:])

	txHashBytes := LegacyKeccak256(raw)
	txHash := "0x" + hex.EncodeToString(txHashBytes[:])
	return fromAddr, txHash, nil
}
