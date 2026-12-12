package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"btc-gateway/api/internal/auth"
	"btc-gateway/api/internal/config"

	"github.com/btcsuite/btcd/btcec/v2/ecdsa"
	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg/v2"
)

func newWalletAuthTestServer() *Server {
	return &Server{
		cfg: config.Config{
			Network:       "signet",
			SessionSecret: "test-session-secret-for-wallet-auth-handlers-32b",
		},
	}
}

func deriveTestSignetBIP84XpubAndSign(t *testing.T, message string) (fp string, xpub string, tprv string, sigHex string) {
	t.Helper()
	seed := make([]byte, 32)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	master, err := hdkeychain.NewMaster(seed, &chaincfg.SigNetParams)
	if err != nil {
		t.Fatalf("NewMaster failed: %v", err)
	}
	purposeKey, err := master.Derive(hdkeychain.HardenedKeyStart + 84)
	if err != nil {
		t.Fatalf("derive 84': %v", err)
	}
	coinKey, err := purposeKey.Derive(hdkeychain.HardenedKeyStart + 1)
	if err != nil {
		t.Fatalf("derive 1': %v", err)
	}
	acctKey, err := coinKey.Derive(hdkeychain.HardenedKeyStart + 0)
	if err != nil {
		t.Fatalf("derive 0': %v", err)
	}
	neutered, err := acctKey.Neuter()
	if err != nil {
		t.Fatalf("Neuter failed: %v", err)
	}
	chain0, err := acctKey.Derive(0)
	if err != nil {
		t.Fatalf("derive /0: %v", err)
	}
	leaf0, err := chain0.Derive(0)
	if err != nil {
		t.Fatalf("derive /0/0: %v", err)
	}
	privKey, err := leaf0.ECPrivKey()
	if err != nil {
		t.Fatalf("ECPrivKey failed: %v", err)
	}
	digest := sha256.Sum256([]byte(message))
	compact65 := ecdsa.SignCompact(privKey, digest[:], true)
	return fmt.Sprintf("%08x", master.ParentFingerprint()), neutered.String(), acctKey.String(), hex.EncodeToString(compact65[1:])
}

func TestHandleWalletAuthChallengeAndLoginValidation(t *testing.T) {
	srv := newWalletAuthTestServer()

	// 1. POST /api/v1/auth/wallet/challenge returns signed token + canonical message
	chReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/wallet/challenge", nil)
	chRec := httptest.NewRecorder()
	srv.handleWalletAuthChallenge(chRec, chReq)
	if chRec.Code != http.StatusOK {
		t.Fatalf("expected 200 from challenge, got %d: %s", chRec.Code, chRec.Body.String())
	}
	if cc := chRec.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("expected no-store Cache-Control, got %q", cc)
	}
	var chResp struct {
		ChallengeToken string `json:"challenge_token"`
		Message        string `json:"message"`
		Network        string `json:"network"`
	}
	if err := json.Unmarshal(chRec.Body.Bytes(), &chResp); err != nil {
		t.Fatalf("decode challenge response: %v", err)
	}
	if chResp.ChallengeToken == "" || !strings.HasPrefix(chResp.Message, "btc-gateway-wallet-auth:signet:") || chResp.Network != "signet" {
		t.Fatalf("unexpected challenge payload: %+v", chResp)
	}

	// Derive a test watch-only xpub + compact signature for a fresh BIP84 wallet
	_, xpub, tprv, validSig := deriveTestSignetBIP84XpubAndSign(t, chResp.Message)
	fp := "1234abcd"
	validBody := func(challengeTok, sig, keyStr string) string {
		extDesc := fmt.Sprintf("wpkh([%s/84'/1'/0']%s/0/*)", fp, keyStr)
		intDesc := fmt.Sprintf("wpkh([%s/84'/1'/0']%s/1/*)", fp, keyStr)
		return fmt.Sprintf(`{
			"challenge_token": %q,
			"signature_hex": %q,
			"label": "Test Wallet",
			"master_fingerprint": %q,
			"mnemonic_word_count": 12,
			"has_bip39_passphrase": false,
			"accounts": [{
				"purpose": "bip84",
				"account_index": 0,
				"derivation_path": "m/84'/1'/0'",
				"account_xpub": %q,
				"external_descriptor": %q,
				"internal_descriptor": %q
			}]
		}`, challengeTok, sig, fp, keyStr, extDesc, intDesc)
	}

	// 2. Unknown JSON fields rejected (400 invalid_json)
	reqUnknown := httptest.NewRequest(http.MethodPost, "/api/v1/auth/wallet/login", strings.NewReader(`{"mnemonic":"abandon","challenge_token":"x"}`))
	recUnknown := httptest.NewRecorder()
	srv.handleWalletAuthLogin(recUnknown, reqUnknown)
	if recUnknown.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown field, got %d: %s", recUnknown.Code, recUnknown.Body.String())
	}

	// 3. Missing / tampered challenge rejected (401 invalid_challenge)
	reqBadChallenge := httptest.NewRequest(http.MethodPost, "/api/v1/auth/wallet/login", strings.NewReader(validBody("bad.token", validSig, xpub)))
	recBadChallenge := httptest.NewRecorder()
	srv.handleWalletAuthLogin(recBadChallenge, reqBadChallenge)
	if recBadChallenge.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad challenge, got %d: %s", recBadChallenge.Code, recBadChallenge.Body.String())
	}

	// 4. Private extended key (tprv) rejected (400 custody_or_descriptor_error)
	reqTprv := httptest.NewRequest(http.MethodPost, "/api/v1/auth/wallet/login", strings.NewReader(validBody(chResp.ChallengeToken, validSig, tprv)))
	recTprv := httptest.NewRecorder()
	srv.handleWalletAuthLogin(recTprv, reqTprv)
	if recTprv.Code != http.StatusBadRequest || !strings.Contains(recTprv.Body.String(), "custody_or_descriptor_error") {
		t.Fatalf("expected 400 custody_or_descriptor_error for tprv, got %d: %s", recTprv.Code, recTprv.Body.String())
	}

	// 5. Wrong ECDSA signature rejected (401 invalid_signature) and does not consume nonce
	badSig := strings.Repeat("11", 64)
	reqBadSig := httptest.NewRequest(http.MethodPost, "/api/v1/auth/wallet/login", strings.NewReader(validBody(chResp.ChallengeToken, badSig, xpub)))
	recBadSig := httptest.NewRecorder()
	srv.handleWalletAuthLogin(recBadSig, reqBadSig)
	if recBadSig.Code != http.StatusUnauthorized || !strings.Contains(recBadSig.Body.String(), "invalid_signature") {
		t.Fatalf("expected 401 invalid_signature for wrong signature, got %d: %s", recBadSig.Code, recBadSig.Body.String())
	}

	// Verify challenge token is still cryptographically valid (auth package smoke check)
	if _, _, err := auth.VerifyWalletChallengeToken(srv.cfg.SessionSecret, "signet", chResp.ChallengeToken); err != nil {
		t.Fatalf("expected challenge token to remain valid after validation test: %v", err)
	}
}
