package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"btc-gateway/api/internal/config"
)

func TestResolveInvoiceTarget(t *testing.T) {
	cases := []struct {
		name      string
		code      string
		chain     string
		asset     string
		currency  string
		wantChain string
		wantAsset string
		wantCode  string
		wantErr   bool
	}{
		{"default btc", "", "", "", "", "bitcoin", "BTC", "BTC", false},
		{"code btc", "BTC", "", "", "", "bitcoin", "BTC", "BTC", false},
		{"code sol lower", "sol", "", "", "", "solana", "SOL", "SOL", false},
		{"code usdc_sol", "USDC_SOL", "", "", "", "solana", "USDC", "USDC_SOL", false},
		{"code usdc", "USDC", "", "", "", "solana", "USDC", "USDC_SOL", false},
		{"legacy chain sol", "", "solana", "USDC", "", "solana", "USDC", "USDC_SOL", false},
		{"legacy chain sol default", "", "solana", "", "", "solana", "SOL", "SOL", false},
		{"currency sol", "", "", "", "SOL", "solana", "SOL", "SOL", false},
		{"unknown code", "DOGE_XYZ", "", "", "", "", "", "", true},
		{"invalid chain", "", "ethereum", "ETH", "", "", "", "", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ch, asset, code, err := resolveInvoiceTarget(tc.code, tc.chain, tc.asset, tc.currency)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %q %q %q", ch, asset, code)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if ch != tc.wantChain || asset != tc.wantAsset || code != tc.wantCode {
				t.Fatalf("got (%s, %s, %s), want (%s, %s, %s)", ch, asset, code, tc.wantChain, tc.wantAsset, tc.wantCode)
			}
		})
	}
}

func TestBuildCurrencyCatalog(t *testing.T) {
	srv := &Server{
		cfg: config.Config{
			Network:    "mainnet",
			SolNetwork: "mainnet-beta",
		},
	}

	all := srv.buildCurrencyCatalog(false, false)
	list := all["currencies"].([]map[string]any)
	if len(list) != 3 {
		t.Fatalf("expected 3 currencies in full catalog, got %d", len(list))
	}

	wantCodes := map[string]string{
		"BTC":      "BTC",
		"SOL":      "SOL",
		"USDC_SOL": "USDC",
	}
	for _, entry := range list {
		code, _ := entry["code"].(string)
		currency, _ := entry["currency"].(string)
		if wantCur, ok := wantCodes[code]; !ok || currency != wantCur {
			t.Fatalf("unexpected entry code=%q currency=%q", code, currency)
		}
		wlReq, ok := entry["whitelabel_request"].(map[string]any)
		if !ok || wlReq["code"] != code || wlReq["currency"] != currency || wlReq["endpoint"] != "/v1/invoices" {
			t.Fatalf("invalid whitelabel_request for %s: %+v", code, entry["whitelabel_request"])
		}
	}

	filtered := srv.buildCurrencyCatalog(false, true)
	fList := filtered["currencies"].([]map[string]any)
	if len(fList) != 1 || fList[0]["code"] != "BTC" {
		t.Fatalf("expected only BTC when Solana disabled & onlyEnabled=true, got %+v", fList)
	}
}

func TestCurrenciesEndpointRequiresAPIKey(t *testing.T) {
	srv := &Server{
		cfg: config.Config{
			Network:       "mainnet",
			SolNetwork:    "mainnet-beta",
			AllowedOrigin: "https://zacrypt.com",
		},
	}
	router := srv.Router()

	reqPublic := httptest.NewRequest(http.MethodGet, "/api/v1/currencies", nil)
	recPublic := httptest.NewRecorder()
	router.ServeHTTP(recPublic, reqPublic)
	if recPublic.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for removed public /api/v1/currencies, got %d body=%s", recPublic.Code, recPublic.Body.String())
	}

	reqNoKey := httptest.NewRequest(http.MethodGet, "/v1/currencies", nil)
	recNoKey := httptest.NewRecorder()
	router.ServeHTTP(recNoKey, reqNoKey)
	if recNoKey.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated /v1/currencies, got %d body=%s", recNoKey.Code, recNoKey.Body.String())
	}
}
