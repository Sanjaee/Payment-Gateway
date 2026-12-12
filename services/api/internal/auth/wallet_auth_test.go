package auth

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"btc-gateway/api/internal/security"

	"github.com/btcsuite/btcd/btcec/v2"
	"github.com/btcsuite/btcd/btcec/v2/ecdsa"
)

func TestWalletChallengeRoundTripAndTamperRejection(t *testing.T) {
	secret := "test-super-secret-hmac-key-for-wallet-auth"
	token, msg, expiresAt, err := GenerateWalletChallenge(secret, "signet")
	if err != nil {
		t.Fatalf("GenerateWalletChallenge failed: %v", err)
	}
	if token == "" || !strings.HasPrefix(msg, "btc-gateway-wallet-auth:signet:") {
		t.Fatalf("unexpected challenge outputs: token=%q msg=%q", token, msg)
	}
	if time.Until(expiresAt) <= 4*time.Minute {
		t.Fatalf("expected ~5m TTL, got %v", expiresAt)
	}

	nonce, verifiedMsg, err := VerifyWalletChallengeToken(secret, "signet", token)
	if err != nil {
		t.Fatalf("VerifyWalletChallengeToken failed: %v", err)
	}
	if len(nonce) != 64 || verifiedMsg != msg {
		t.Fatalf("mismatch nonce=%q verifiedMsg=%q msg=%q", nonce, verifiedMsg, msg)
	}

	// Wrong network rejected
	if _, _, err := VerifyWalletChallengeToken(secret, "mainnet", token); err == nil {
		t.Fatal("expected wrong network to be rejected")
	}

	// Tampered HMAC rejected
	parts := strings.SplitN(token, ".", 2)
	tampered := parts[0] + ".0000" + parts[1][4:]
	if _, _, err := VerifyWalletChallengeToken(secret, "signet", tampered); err == nil {
		t.Fatal("expected tampered HMAC to be rejected")
	}

	// Expired token rejected
	expiredRaw, _ := json.Marshal(walletChallengePayload{
		Nonce:     nonce,
		Network:   "signet",
		ExpiresAt: time.Now().UTC().Add(-10 * time.Second).Unix(),
	})
	encExp := base64.RawURLEncoding.EncodeToString(expiredRaw)
	expToken := encExp + "." + security.SignHMACSHA256(secret, encExp)
	if _, _, err := VerifyWalletChallengeToken(secret, "signet", expToken); err == nil {
		t.Fatal("expected expired challenge token to be rejected")
	}
}

func TestVerifyCompactECDSASignature(t *testing.T) {
	privKey, err := btcec.NewPrivateKey()
	if err != nil {
		t.Fatalf("NewPrivateKey failed: %v", err)
	}
	pubBytes := privKey.PubKey().SerializeCompressed()
	message := "btc-gateway-wallet-auth:signet:" + strings.Repeat("ab", 32)
	digest := sha256.Sum256([]byte(message))

	// ecdsa.SignCompact produces 65 bytes: [recoveryHeader, r(32), s(32)].
	compact65 := ecdsa.SignCompact(privKey, digest[:], true)
	sigHex := hex.EncodeToString(compact65[1:])

	if err := VerifyCompactECDSASignature(pubBytes, message, sigHex); err != nil {
		t.Fatalf("expected valid signature to verify, got: %v", err)
	}

	// Wrong message fails
	if err := VerifyCompactECDSASignature(pubBytes, message+"!", sigHex); err == nil {
		t.Fatal("expected wrong message to fail verification")
	}

	// Wrong public key fails
	otherPriv, _ := btcec.NewPrivateKey()
	if err := VerifyCompactECDSASignature(otherPriv.PubKey().SerializeCompressed(), message, sigHex); err == nil {
		t.Fatal("expected wrong public key to fail verification")
	}

	// Truncated hex fails
	if err := VerifyCompactECDSASignature(pubBytes, message, sigHex[:64]); err == nil {
		t.Fatal("expected truncated signature to fail verification")
	}

	// Zero signature rejected
	if err := VerifyCompactECDSASignature(pubBytes, message, strings.Repeat("00", 64)); err == nil {
		t.Fatal("expected all-zero signature to be rejected")
	}
}
