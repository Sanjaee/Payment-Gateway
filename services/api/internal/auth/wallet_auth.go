package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"btc-gateway/api/internal/security"

	"github.com/btcsuite/btcd/btcec/v2"
	"github.com/btcsuite/btcd/btcec/v2/ecdsa"
)

const WalletChallengeTTL = 5 * time.Minute

type walletChallengePayload struct {
	Nonce     string `json:"nonce"`
	Network   string `json:"network"`
	ExpiresAt int64  `json:"exp"`
}

func formatWalletChallengeMessage(network, nonce string) string {
	return "btc-gateway-wallet-auth:" + network + ":" + nonce
}

// GenerateWalletChallenge creates an HMAC-signed, network-bound challenge token
// and deterministic signing message for passwordless non-custodial wallet sign-in.
func GenerateWalletChallenge(secret, network string) (token, message string, expiresAt time.Time, err error) {
	if strings.TrimSpace(secret) == "" {
		return "", "", time.Time{}, fmt.Errorf("session secret is required")
	}
	if strings.TrimSpace(network) == "" {
		return "", "", time.Time{}, fmt.Errorf("network is required")
	}

	nonceBytes := make([]byte, 32)
	if _, err := rand.Read(nonceBytes); err != nil {
		return "", "", time.Time{}, fmt.Errorf("generate challenge nonce: %w", err)
	}
	nonce := hex.EncodeToString(nonceBytes)
	expiresAt = time.Now().UTC().Add(WalletChallengeTTL)

	rawPayload, err := json.Marshal(walletChallengePayload{
		Nonce:     nonce,
		Network:   network,
		ExpiresAt: expiresAt.Unix(),
	})
	if err != nil {
		return "", "", time.Time{}, err
	}
	encodedPayload := base64.RawURLEncoding.EncodeToString(rawPayload)
	sig := security.SignHMACSHA256(secret, encodedPayload)
	return encodedPayload + "." + sig, formatWalletChallengeMessage(network, nonce), expiresAt, nil
}

// VerifyWalletChallengeToken validates an HMAC-signed wallet auth challenge token
// and returns its nonce and canonical signing message if valid and unexpired.
func VerifyWalletChallengeToken(secret, expectedNetwork, token string) (nonce, message string, err error) {
	if strings.TrimSpace(secret) == "" {
		return "", "", fmt.Errorf("session secret is required")
	}
	parts := strings.SplitN(strings.TrimSpace(token), ".", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("invalid challenge token format")
	}
	expectedSig := security.SignHMACSHA256(secret, parts[0])
	if !hmac.Equal([]byte(parts[1]), []byte(expectedSig)) {
		return "", "", fmt.Errorf("invalid challenge signature")
	}

	rawPayload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", "", fmt.Errorf("invalid challenge encoding")
	}
	var payload walletChallengePayload
	if err := json.Unmarshal(rawPayload, &payload); err != nil {
		return "", "", fmt.Errorf("invalid challenge payload")
	}
	if payload.Network != expectedNetwork {
		return "", "", fmt.Errorf("challenge network mismatch")
	}
	if len(payload.Nonce) != 64 {
		return "", "", fmt.Errorf("invalid challenge nonce")
	}
	if _, err := hex.DecodeString(payload.Nonce); err != nil {
		return "", "", fmt.Errorf("invalid challenge nonce encoding")
	}
	if time.Now().UTC().Unix() > payload.ExpiresAt {
		return "", "", fmt.Errorf("wallet challenge expired")
	}
	return payload.Nonce, formatWalletChallengeMessage(payload.Network, payload.Nonce), nil
}

// VerifyCompactECDSASignature verifies a 64-byte compact (r || s) ECDSA signature
// over sha256(message) against a 33-byte compressed secp256k1 public key.
func VerifyCompactECDSASignature(compressedPubKey []byte, message, sigHex string) error {
	pubKey, err := btcec.ParsePubKey(compressedPubKey)
	if err != nil {
		return fmt.Errorf("invalid compressed public key: %w", err)
	}
	sigBytes, err := hex.DecodeString(strings.TrimSpace(sigHex))
	if err != nil || len(sigBytes) != 64 {
		return fmt.Errorf("signature must be 64 bytes hex-encoded")
	}

	var r, s btcec.ModNScalar
	if overflow := r.SetByteSlice(sigBytes[:32]); overflow {
		return fmt.Errorf("invalid signature r scalar")
	}
	if overflow := s.SetByteSlice(sigBytes[32:]); overflow {
		return fmt.Errorf("invalid signature s scalar")
	}
	if r.IsZero() || s.IsZero() {
		return fmt.Errorf("zero signature scalar rejected")
	}

	digest := sha256.Sum256([]byte(message))
	sig := ecdsa.NewSignature(&r, &s)
	if !sig.Verify(digest[:], pubKey) {
		return fmt.Errorf("wallet signature verification failed")
	}
	return nil
}
