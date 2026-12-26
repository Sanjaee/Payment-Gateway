package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"btc-gateway/api/internal/config"
	"btc-gateway/api/internal/rates"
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
		{"code usdt_sol", "USDT_SOL", "", "", "", "solana", "USDT", "USDT_SOL", false},
		{"code usdt", "USDT", "", "", "", "solana", "USDT", "USDT_SOL", false},
		{"code usdt_spl", "USDT_SPL", "", "", "", "solana", "USDT", "USDT_SOL", false},
		{"legacy chain sol", "", "solana", "USDC", "", "solana", "USDC", "USDC_SOL", false},
		{"legacy chain sol usdt", "", "solana", "USDT", "", "solana", "USDT", "USDT_SOL", false},
		{"legacy chain sol default", "", "solana", "", "", "solana", "SOL", "SOL", false},
		{"currency sol", "", "", "", "SOL", "solana", "SOL", "SOL", false},
		{"currency usdt", "", "", "", "USDT", "solana", "USDT", "USDT_SOL", false},
		{"code hype", "HYPE", "", "", "", "hyperevm", "HYPE", "HYPE", false},
		{"legacy chain hyperevm", "", "hyperevm", "HYPE", "", "hyperevm", "HYPE", "HYPE", false},
		{"currency hype", "", "", "", "HYPE", "hyperevm", "HYPE", "HYPE", false},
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

	all := srv.buildCurrencyCatalog(false, false, "", "")
	list := all["currencies"].([]map[string]any)
	if len(list) != 5 {
		t.Fatalf("expected 5 currencies in full catalog, got %d", len(list))
	}

	wantCodes := map[string]string{
		"BTC":      "BTC",
		"SOL":      "SOL",
		"USDC_SOL": "USDC",
		"USDT_SOL": "USDT",
		"HYPE":     "HYPE",
	}
	for _, entry := range list {
		code, _ := entry["code"].(string)
		currency, _ := entry["currency"].(string)
		if wantCur, ok := wantCodes[code]; !ok || currency != wantCur {
			t.Fatalf("unexpected entry code=%q currency=%q", code, currency)
		}
		imgURL, _ := entry["image_url"].(string)
		if imgURL == "" {
			t.Fatalf("expected non-empty image_url for %s", code)
		}
		for _, removed := range []string{"icon", "cid", "symbol", "asset", "price_usd_numeric"} {
			if _, exists := entry[removed]; exists {
				t.Fatalf("expected redundant field %q to be removed for %s", removed, code)
			}
		}
		wlReq, ok := entry["whitelabel_request"].(map[string]any)
		if !ok || wlReq["code"] != code || wlReq["endpoint"] != "/v1/invoices" || wlReq["mode"] != "whitelabel" {
			t.Fatalf("invalid whitelabel_request for %s: %+v", code, entry["whitelabel_request"])
		}
		for _, removed := range []string{"currency", "chain", "asset"} {
			if _, exists := wlReq[removed]; exists {
				t.Fatalf("expected redundant whitelabel_request field %q to be removed for %s", removed, code)
			}
		}
	}

	filtered := srv.buildCurrencyCatalog(false, true, "", "")
	fList := filtered["currencies"].([]map[string]any)
	if len(fList) != 1 || fList[0]["code"] != "BTC" {
		t.Fatalf("expected only BTC when Solana disabled & onlyEnabled=true, got %+v", fList)
	}

	snap := rates.MarketSnapshot{
		ActiveSource: "binance_vision",
		Connected:    true,
		UpdatedAt:    time.Now().UTC(),
		Assets: map[string]rates.AssetPrice{
			"BTC":  {Symbol: "BTC", USD: 49261.18, Source: "binance_vision"},
			"SOL":  {Symbol: "SOL", USD: 61.28, Source: "binance_vision"},
			"USDC": {Symbol: "USDC", USD: 1.00, Source: "peg"},
			"USDT": {Symbol: "USDT", USD: 1.00, Source: "peg"},
		},
	}
	calc := srv.buildCurrencyCatalogFromSnapshot(true, true, "1.00", "", snap)
	if calc["quote_amount_usd"] != "1.00" {
		t.Fatalf("expected quote_amount_usd=1.00, got %v", calc["quote_amount_usd"])
	}
	calcList := calc["currencies"].([]map[string]any)
	if len(calcList) != 4 {
		t.Fatalf("expected 4 calculated currencies, got %d", len(calcList))
	}
	wantEst := map[string]string{
		"BTC":      "0.00002030",
		"SOL":      "0.016318538",
		"USDC_SOL": "1.00",
		"USDT_SOL": "1.00",
	}
	for _, entry := range calcList {
		code := entry["code"].(string)
		if entry["estimated_amount"] != wantEst[code] {
			t.Fatalf("%s estimated_amount = %v, want %s", code, entry["estimated_amount"], wantEst[code])
		}
		if entry["meets_minimum"] != true {
			t.Fatalf("%s expected meets_minimum=true, got %v", code, entry["meets_minimum"])
		}
		wl := entry["whitelabel_request"].(map[string]any)
		if wl["amount_usd"] != "1.00" {
			t.Fatalf("%s expected whitelabel_request.amount_usd=1.00, got %+v", code, wl)
		}
	}

	single := srv.buildCurrencyCatalogFromSnapshot(true, true, "1.00", "BTC", snap)
	sList := single["currencies"].([]map[string]any)
	if len(sList) != 1 || sList[0]["code"] != "BTC" || sList[0]["estimated_amount"] != "0.00002030" {
		t.Fatalf("expected single BTC calculated entry, got %+v", sList)
	}

	dust := srv.buildCurrencyCatalogFromSnapshot(true, true, "0.05", "BTC", snap)
	dList := dust["currencies"].([]map[string]any)
	if len(dList) != 1 || dList[0]["meets_minimum"] != false || dList[0]["min_amount_usd"] != "0.27" {
		t.Fatalf("expected dust BTC entry with meets_minimum=false min=0.27, got %+v", dList)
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

func TestCurrencyIconURLModesAndAllowlist(t *testing.T) {
	srvDefault := &Server{cfg: config.Config{Network: "mainnet", SolNetwork: "mainnet-beta"}}
	if got := srvDefault.currencyIconURL("BTC"); got != "https://lostmedia.pro/uploads/chain-btc.png" {
		t.Fatalf("default icon URL mismatch: %q", got)
	}

	srvCustom := &Server{cfg: config.Config{CurrencyIconBaseURL: "https://cdn.example.com/coins/"}}
	if got := srvCustom.currencyIconURL("USDT_SOL"); got != "https://cdn.example.com/coins/usdt.png" {
		t.Fatalf("custom base icon URL mismatch: %q", got)
	}

	srvR2 := &Server{
		cfg: config.Config{
			PublicBaseURL:     "https://zacrypt.com",
			R2Endpoint:        "https://example.r2.cloudflarestorage.com",
			R2Bucket:          "lostmedia",
			R2AccessKeyID:     "key",
			R2SecretAccessKey: "secret",
		},
	}
	if got := srvR2.currencyIconURL("HYPE"); got != "https://zacrypt.com/v1/assets/currencies/hype.png" {
		t.Fatalf("r2 proxy icon URL mismatch: %q", got)
	}

	router := srvDefault.Router()
	for _, bad := range []string{"unknown.png", "..%2fsecret", "btc.svg"} {
		req := httptest.NewRequest(http.MethodGet, "/v1/assets/currencies/"+bad, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for %q, got %d", bad, rec.Code)
		}
	}
}
