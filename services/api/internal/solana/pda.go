package solana

import (
	"crypto/sha256"
	"errors"
	"math/big"
)

var (
	// Ed25519 field prime: p = 2^255 - 19
	ed25519P = func() *big.Int {
		p := new(big.Int).Lsh(big.NewInt(1), 255)
		return p.Sub(p, big.NewInt(19))
	}()
	// Ed25519 curve constant: d = -121665 * modInv(121666, p) mod p
	ed25519D = func() *big.Int {
		num := big.NewInt(-121665)
		den := new(big.Int).ModInverse(big.NewInt(121666), ed25519P)
		d := new(big.Int).Mul(num, den)
		return d.Mod(d, ed25519P)
	}()
	// Euler criterion exponent: (p - 1) / 2
	ed25519Exp = new(big.Int).Rsh(new(big.Int).Sub(ed25519P, big.NewInt(1)), 1)
	bigOne     = big.NewInt(1)
	pdaMarker  = []byte("ProgramDerivedAddress")
)

// IsOnEd25519Curve reports whether a 32-byte compressed point lies on the Ed25519 curve.
// Matches Solana's curve25519_dalek decompression and @noble/curves Point.fromBytes.
func IsOnEd25519Curve(b []byte) bool {
	if len(b) != 32 {
		return false
	}
	var le [32]byte
	copy(le[:], b)
	sign := (le[31] & 0x80) != 0
	le[31] &= 0x7f

	// Reverse little-endian bytes to big-endian for big.Int.
	var be [32]byte
	for i := 0; i < 32; i++ {
		be[i] = le[31-i]
	}
	y := new(big.Int).SetBytes(be[:])
	if y.Cmp(ed25519P) >= 0 {
		return false
	}

	y2 := new(big.Int).Mul(y, y)
	y2.Mod(y2, ed25519P)

	// u = y^2 - 1 mod p
	u := new(big.Int).Sub(y2, bigOne)
	u.Mod(u, ed25519P)

	// v = d*y^2 + 1 mod p
	v := new(big.Int).Mul(ed25519D, y2)
	v.Add(v, bigOne)
	v.Mod(v, ed25519P)

	vInv := new(big.Int).ModInverse(v, ed25519P)
	if vInv == nil {
		return false
	}
	x2 := new(big.Int).Mul(u, vInv)
	x2.Mod(x2, ed25519P)

	if x2.Sign() == 0 {
		return !sign
	}
	// Quadratic residue check via Euler's criterion: x2^((p-1)/2) == 1 mod p.
	return new(big.Int).Exp(x2, ed25519Exp, ed25519P).Cmp(bigOne) == 0
}

// FindProgramAddress deterministically derives a Solana Program Derived Address (PDA)
// by finding the highest bump seed (255..0) whose SHA-256 hash falls off the Ed25519 curve.
func FindProgramAddress(seeds [][]byte, programID string) (string, uint8, error) {
	if len(seeds) > 16 {
		return "", 0, errors.New("too many PDA seeds")
	}
	for _, s := range seeds {
		if len(s) > 32 {
			return "", 0, errors.New("PDA seed exceeds 32 bytes")
		}
	}
	progBytes, err := DecodeBase58(programID)
	if err != nil || len(progBytes) != 32 {
		return "", 0, errors.New("invalid PDA program id")
	}

	for bump := 255; bump >= 0; bump-- {
		h := sha256.New()
		for _, s := range seeds {
			_, _ = h.Write(s)
		}
		_, _ = h.Write([]byte{byte(bump)})
		_, _ = h.Write(progBytes)
		_, _ = h.Write(pdaMarker)
		digest := h.Sum(nil)
		if !IsOnEd25519Curve(digest) {
			return EncodeBase58(digest), uint8(bump), nil
		}
	}
	return "", 0, errors.New("unable to find off-curve program derived address")
}

// DeriveAssociatedTokenAddress computes the canonical SPL Associated Token Account (ATA) PDA
// for an owner address and SPL token mint address under the standard SPL Token Program.
func DeriveAssociatedTokenAddress(ownerAddr, mintAddr string) (string, error) {
	ownerBytes, err := DecodeBase58(ownerAddr)
	if err != nil || len(ownerBytes) != 32 {
		return "", errors.New("invalid owner address for ATA derivation")
	}
	tokenProgBytes, err := DecodeBase58(TokenProgramID)
	if err != nil || len(tokenProgBytes) != 32 {
		return "", errors.New("invalid token program id")
	}
	mintBytes, err := DecodeBase58(mintAddr)
	if err != nil || len(mintBytes) != 32 {
		return "", errors.New("invalid mint address for ATA derivation")
	}
	addr, _, err := FindProgramAddress([][]byte{ownerBytes, tokenProgBytes, mintBytes}, AssocTokenProgID)
	return addr, err
}
