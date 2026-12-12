package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"btc-gateway/api/internal/auth"
	"btc-gateway/api/internal/config"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func newMultiWalletTestServer() *Server {
	return &Server{
		cfg: config.Config{
			Network: "signet",
		},
	}
}

func withChiParam(r *http.Request, key, val string) *http.Request {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add(key, val)
	return r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rctx))
}

func TestMultiWalletRequiresGoogleSession(t *testing.T) {
	srv := newMultiWalletTestServer()
	walletOnlyUser := auth.SessionUser{
		UserID:           uuid.New(),
		MerchantID:       uuid.New(),
		Email:            "wallet-1234abcd@wallet.local",
		AuthMethod:       "wallet",
		HasGoogleAccount: false,
	}

	// 1. Add wallet rejected for wallet-only session
	reqAdd := httptest.NewRequest(http.MethodPost, "/api/v1/wallets", strings.NewReader(`{}`)).
		WithContext(auth.WithSessionUser(context.Background(), walletOnlyUser))
	recAdd := httptest.NewRecorder()
	srv.handleAddWallet(recAdd, reqAdd)
	if recAdd.Code != http.StatusForbidden || !strings.Contains(recAdd.Body.String(), "google_auth_required") {
		t.Fatalf("expected 403 google_auth_required on add wallet, got %d: %s", recAdd.Code, recAdd.Body.String())
	}

	// 2. Activate wallet rejected for wallet-only session
	reqAct := httptest.NewRequest(http.MethodPost, "/api/v1/wallets/"+uuid.NewString()+"/activate", nil).
		WithContext(auth.WithSessionUser(context.Background(), walletOnlyUser))
	recAct := httptest.NewRecorder()
	srv.handleActivateWallet(recAct, reqAct)
	if recAct.Code != http.StatusForbidden || !strings.Contains(recAct.Body.String(), "google_auth_required") {
		t.Fatalf("expected 403 google_auth_required on activate wallet, got %d: %s", recAct.Code, recAct.Body.String())
	}

	// 3. Delete wallet rejected for wallet-only session
	reqDel := httptest.NewRequest(http.MethodDelete, "/api/v1/wallets/"+uuid.NewString(), nil).
		WithContext(auth.WithSessionUser(context.Background(), walletOnlyUser))
	recDel := httptest.NewRecorder()
	srv.handleDeleteWallet(recDel, reqDel)
	if recDel.Code != http.StatusForbidden || !strings.Contains(recDel.Body.String(), "google_auth_required") {
		t.Fatalf("expected 403 google_auth_required on delete wallet, got %d: %s", recDel.Code, recDel.Body.String())
	}

	// 4. Google-authenticated user WITHOUT HasGoogleAccount=true also cannot bypass
	noGoogleLinkUser := auth.SessionUser{
		UserID:           uuid.New(),
		MerchantID:       uuid.New(),
		AuthMethod:       "google",
		HasGoogleAccount: false,
	}
	reqBypass := httptest.NewRequest(http.MethodPost, "/api/v1/wallets", strings.NewReader(`{}`)).
		WithContext(auth.WithSessionUser(context.Background(), noGoogleLinkUser))
	recBypass := httptest.NewRecorder()
	srv.handleAddWallet(recBypass, reqBypass)
	if recBypass.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when oauth_accounts link is absent, got %d", recBypass.Code)
	}
}

func TestMultiWalletGoogleInputValidation(t *testing.T) {
	srv := newMultiWalletTestServer()
	googleUser := auth.SessionUser{
		UserID:           uuid.New(),
		MerchantID:       uuid.New(),
		Email:            "merchant@example.com",
		AuthMethod:       "google",
		HasGoogleAccount: true,
	}

	_, _, tprv, _ := deriveTestSignetBIP84XpubAndSign(t, "dummy")
	fp := "1234abcd"
	tprvBody := fmt.Sprintf(`{
		"label": "Secondary Wallet",
		"master_fingerprint": %q,
		"mnemonic_word_count": 12,
		"has_bip39_passphrase": false,
		"accounts": [{
			"purpose": "bip84",
			"account_index": 0,
			"derivation_path": "m/84'/1'/0'",
			"account_xpub": %q,
			"external_descriptor": "wpkh([%s/84'/1'/0']%s/0/*)",
			"internal_descriptor": "wpkh([%s/84'/1'/0']%s/1/*)"
		}]
	}`, fp, tprv, fp, tprv, fp, tprv)

	reqTprv := httptest.NewRequest(http.MethodPost, "/api/v1/wallets", strings.NewReader(tprvBody)).
		WithContext(auth.WithSessionUser(context.Background(), googleUser))
	recTprv := httptest.NewRecorder()
	srv.handleAddWallet(recTprv, reqTprv)
	if recTprv.Code != http.StatusBadRequest || !strings.Contains(recTprv.Body.String(), "custody_or_descriptor_error") {
		t.Fatalf("expected 400 custody_or_descriptor_error for tprv, got %d: %s", recTprv.Code, recTprv.Body.String())
	}

	// Bad fingerprint rejected
	reqBadFP := httptest.NewRequest(http.MethodPost, "/api/v1/wallets", strings.NewReader(`{"master_fingerprint":"zzzz","accounts":[]}`)).
		WithContext(auth.WithSessionUser(context.Background(), googleUser))
	recBadFP := httptest.NewRecorder()
	srv.handleAddWallet(recBadFP, reqBadFP)
	if recBadFP.Code != http.StatusBadRequest || !strings.Contains(recBadFP.Body.String(), "invalid_fingerprint") {
		t.Fatalf("expected 400 invalid_fingerprint, got %d: %s", recBadFP.Code, recBadFP.Body.String())
	}

	// Bad UUID on activate and delete rejected
	reqActBadID := withChiParam(
		httptest.NewRequest(http.MethodPost, "/api/v1/wallets/not-a-uuid/activate", nil).
			WithContext(auth.WithSessionUser(context.Background(), googleUser)),
		"id", "not-a-uuid",
	)
	recActBadID := httptest.NewRecorder()
	srv.handleActivateWallet(recActBadID, reqActBadID)
	if recActBadID.Code != http.StatusBadRequest || !strings.Contains(recActBadID.Body.String(), "invalid_wallet_id") {
		t.Fatalf("expected 400 invalid_wallet_id on activate, got %d: %s", recActBadID.Code, recActBadID.Body.String())
	}

	reqDelBadID := withChiParam(
		httptest.NewRequest(http.MethodDelete, "/api/v1/wallets/not-a-uuid", nil).
			WithContext(auth.WithSessionUser(context.Background(), googleUser)),
		"id", "not-a-uuid",
	)
	recDelBadID := httptest.NewRecorder()
	srv.handleDeleteWallet(recDelBadID, reqDelBadID)
	if recDelBadID.Code != http.StatusBadRequest || !strings.Contains(recDelBadID.Body.String(), "invalid_wallet_id") {
		t.Fatalf("expected 400 invalid_wallet_id on delete, got %d: %s", recDelBadID.Code, recDelBadID.Body.String())
	}
}
