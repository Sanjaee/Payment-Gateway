package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"btc-gateway/api/internal/invoice"
	"btc-gateway/api/internal/rates"
	"btc-gateway/api/internal/repository"
	"btc-gateway/api/internal/security"
	"btc-gateway/api/internal/solana"
	"btc-gateway/api/internal/withdrawal"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func (s *Server) attachUSDQuote(resp map[string]any, asset string, amount float64) {
	if s.priceFeed == nil || amount <= 0 {
		return
	}
	sym := strings.ToUpper(strings.TrimSpace(asset))
	snap := s.priceFeed.Snapshot()
	var rate float64
	src := snap.ActiveSource
	if ap, ok := snap.Assets[sym]; ok && ap.USD > 0 {
		rate = ap.USD
		if ap.Source != "" {
			src = ap.Source
		}
	} else if sym == "USDC" || sym == "USDT" {
		rate = 1.0
		src = "peg"
	}
	if rate <= 0 {
		return
	}
	resp["quote_currency"] = "USD"
	resp["usd_rate"] = rate
	resp["usd_amount"] = fmt.Sprintf("%.2f", amount*rate)
	if src != "" {
		resp["usd_source"] = src
	}
}

func resolveInvoiceTarget(code, chain, asset, currency string) (resolvedChain, resolvedAsset, resolvedCode string, err error) {
	norm := func(v string) string {
		return strings.ToUpper(strings.TrimSpace(v))
	}
	c := norm(code)
	ch := strings.ToLower(strings.TrimSpace(chain))
	a := norm(asset)
	cur := norm(currency)

	if c != "" {
		switch c {
		case "BTC", "BTC_MAINNET", "BTC_SIGNET", "BTC_REGTEST", "BITCOIN":
			return "bitcoin", "BTC", "BTC", nil
		case "SOL", "SOL_MAINNET", "SOL_DEVNET", "SOLANA":
			return "solana", "SOL", "SOL", nil
		case "USDC", "USDC_SOL", "USDC_SPL":
			return "solana", "USDC", "USDC_SOL", nil
		case "USDT", "USDT_SOL", "USDT_SPL":
			return "solana", "USDT", "USDT_SOL", nil
		case "HYPE", "HYPE_HYPEREVM", "HYPEREVM":
			return "hyperevm", "HYPE", "HYPE", nil
		default:
			return "", "", "", fmt.Errorf("unsupported currency code %q (supported: BTC, SOL, USDC_SOL, USDT_SOL, HYPE)", code)
		}
	}

	if ch != "" && ch != "bitcoin" && ch != "solana" && ch != "hyperevm" {
		return "", "", "", errors.New("chain must be bitcoin, solana, or hyperevm")
	}

	candidate := a
	if candidate == "" {
		candidate = cur
	}
	if ch == "hyperevm" {
		switch candidate {
		case "", "HYPE", "HYPE_HYPEREVM":
			return "hyperevm", "HYPE", "HYPE", nil
		default:
			return "", "", "", fmt.Errorf("unsupported HyperEVM asset %q (supported: HYPE)", candidate)
		}
	}
	if ch == "solana" {
		switch candidate {
		case "", "SOL", "SOL_MAINNET", "SOL_DEVNET":
			return "solana", "SOL", "SOL", nil
		case "USDC", "USDC_SOL", "USDC_SPL":
			return "solana", "USDC", "USDC_SOL", nil
		case "USDT", "USDT_SOL", "USDT_SPL":
			return "solana", "USDT", "USDT_SOL", nil
		default:
			return "", "", "", fmt.Errorf("unsupported Solana asset %q (supported: SOL, USDC, USDT)", candidate)
		}
	}

	switch candidate {
	case "", "BTC", "BTC_MAINNET", "BTC_SIGNET", "BTC_REGTEST", "BITCOIN":
		return "bitcoin", "BTC", "BTC", nil
	case "SOL", "SOL_MAINNET", "SOL_DEVNET", "SOLANA":
		return "solana", "SOL", "SOL", nil
	case "USDC", "USDC_SOL", "USDC_SPL":
		return "solana", "USDC", "USDC_SOL", nil
	case "USDT", "USDT_SOL", "USDT_SPL":
		return "solana", "USDT", "USDT_SOL", nil
	case "HYPE", "HYPE_HYPEREVM", "HYPEREVM":
		return "hyperevm", "HYPE", "HYPE", nil
	default:
		return "bitcoin", candidate, candidate, nil
	}
}

func usdcMintForNetwork(solNetwork string) string {
	if strings.EqualFold(strings.TrimSpace(solNetwork), "mainnet-beta") {
		return "EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v"
	}
	return "4zMMC9srt5Ri5X14GAgXhaHii3GnPAEERYPJgZJDncDU"
}

type coinSpec struct {
	Decimals int
	MinUnits int64
	MinFrac  int
}

func currencySpecForAsset(asset string) coinSpec {
	switch strings.ToUpper(strings.TrimSpace(asset)) {
	case "SOL", "HYPE":
		return coinSpec{Decimals: 9, MinUnits: 100_000, MinFrac: 9}
	case "USDC", "USDT":
		return coinSpec{Decimals: 6, MinUnits: 10_000, MinFrac: 2}
	default:
		return coinSpec{Decimals: 8, MinUnits: 546, MinFrac: 8}
	}
}

func cleanRawJSONString(raw json.RawMessage) string {
	s := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	if s == "" || s == "null" {
		return ""
	}
	return s
}

func (s *Server) lookupAssetUSD(asset string) (float64, string) {
	sym := strings.ToUpper(strings.TrimSpace(asset))
	if sym == "USDC" || sym == "USDT" {
		return 1.0, "peg"
	}
	if s.priceFeed == nil {
		return 0, ""
	}
	snap := s.priceFeed.Snapshot()
	if ap, ok := snap.Assets[sym]; ok && ap.USD > 0 {
		src := ap.Source
		if src == "" {
			src = snap.ActiveSource
		}
		return ap.USD, src
	}
	return 0, ""
}

func applyUSDCalculation(entry map[string]any, asset string, amountUSDStr string, priceUSD float64) {
	if amountUSDStr == "" {
		return
	}
	spec := currencySpecForAsset(asset)
	entry["quote_amount_usd"] = amountUSDStr
	if wl, ok := entry["whitelabel_request"].(map[string]any); ok {
		wl["amount_usd"] = amountUSDStr
	}
	if priceUSD <= 0 {
		entry["quote_available"] = false
		return
	}
	conv, err := rates.ConvertUSDToUnits(amountUSDStr, priceUSD, spec.Decimals, spec.MinUnits, spec.MinFrac)
	if err != nil {
		entry["quote_available"] = false
		return
	}
	entry["quote_available"] = true
	entry["estimated_amount"] = conv.Display
	entry["estimated_units"] = conv.Units
	entry["meets_minimum"] = conv.MeetsMinimum
	entry["min_amount_usd"] = conv.MinAmountUSD
}

func (s *Server) buildCurrencyCatalog(solanaEnabled bool, onlyEnabled bool, amountUSDStr string, filterCode string) map[string]any {
	var snap rates.MarketSnapshot
	if s.priceFeed != nil {
		snap = s.priceFeed.Snapshot()
	}
	return s.buildCurrencyCatalogFromSnapshot(solanaEnabled, onlyEnabled, amountUSDStr, filterCode, snap)
}

func (s *Server) buildCurrencyCatalogFromSnapshot(solanaEnabled bool, onlyEnabled bool, amountUSDStr string, filterCode string, snap rates.MarketSnapshot) map[string]any {
	var (
		btcUSD, btcChg float64
		btcSrc         string
		solUSD, solChg float64
		solSrc         string
		activeSource   = snap.ActiveSource
		connected      = snap.Connected
		updatedAt      = time.Now().UTC()
	)
	if !snap.UpdatedAt.IsZero() {
		updatedAt = snap.UpdatedAt
	}
	if ap, ok := snap.Assets["BTC"]; ok && ap.USD > 0 {
		btcUSD = ap.USD
		btcChg = ap.Change24hPct
		btcSrc = ap.Source
	}
	if ap, ok := snap.Assets["SOL"]; ok && ap.USD > 0 {
		solUSD = ap.USD
		solChg = ap.Change24hPct
		solSrc = ap.Source
	}

	btcEntry := map[string]any{
		"code":                  "BTC",
		"currency":              "BTC",
		"cid":                   "BTC",
		"symbol":                "BTC",
		"name":                  "Bitcoin",
		"chain":                 "bitcoin",
		"network":               s.cfg.Network,
		"asset":                 "BTC",
		"decimals":              8,
		"min_amount":            "0.00000546",
		"change_24h_pct":        btcChg,
		"price_source":          btcSrc,
		"white_label_supported": true,
		"enabled":               true,
		"icon":                  s.currencyIconURL("BTC"),
		"image_url":             s.currencyIconURL("BTC"),
		"whitelabel_request": map[string]any{
			"endpoint": "/v1/invoices",
			"method":   "POST",
			"code":     "BTC",
			"currency": "BTC",
			"chain":    "bitcoin",
			"asset":    "BTC",
			"mode":     "whitelabel",
		},
	}
	if btcUSD > 0 {
		btcEntry["price_usd"] = fmt.Sprintf("%.2f", btcUSD)
		btcEntry["price_usd_numeric"] = btcUSD
	}
	applyUSDCalculation(btcEntry, "BTC", amountUSDStr, btcUSD)

	solEntry := map[string]any{
		"code":                  "SOL",
		"currency":              "SOL",
		"cid":                   "SOL",
		"symbol":                "SOL",
		"name":                  "Solana",
		"chain":                 "solana",
		"network":               s.cfg.SolNetwork,
		"asset":                 "SOL",
		"decimals":              9,
		"min_amount":            "0.000100000",
		"change_24h_pct":        solChg,
		"price_source":          solSrc,
		"white_label_supported": true,
		"enabled":               solanaEnabled,
		"icon":                  s.currencyIconURL("SOL"),
		"image_url":             s.currencyIconURL("SOL"),
		"whitelabel_request": map[string]any{
			"endpoint": "/v1/invoices",
			"method":   "POST",
			"code":     "SOL",
			"currency": "SOL",
			"chain":    "solana",
			"asset":    "SOL",
			"mode":     "whitelabel",
		},
	}
	if solUSD > 0 {
		solEntry["price_usd"] = fmt.Sprintf("%.2f", solUSD)
		solEntry["price_usd_numeric"] = solUSD
	}
	applyUSDCalculation(solEntry, "SOL", amountUSDStr, solUSD)

	usdcEntry := map[string]any{
		"code":                  "USDC_SOL",
		"currency":              "USDC",
		"cid":                   "USDC",
		"symbol":                "USDC",
		"name":                  "USD Coin (Solana SPL)",
		"chain":                 "solana",
		"network":               s.cfg.SolNetwork,
		"asset":                 "USDC",
		"decimals":              6,
		"min_amount":            "0.01",
		"token_mint":            usdcMintForNetwork(s.cfg.SolNetwork),
		"price_usd":             "1.00",
		"price_usd_numeric":     1.0,
		"change_24h_pct":        0.0,
		"price_source":          "peg",
		"white_label_supported": true,
		"enabled":               solanaEnabled,
		"icon":                  s.currencyIconURL("USDC_SOL"),
		"image_url":             s.currencyIconURL("USDC_SOL"),
		"whitelabel_request": map[string]any{
			"endpoint": "/v1/invoices",
			"method":   "POST",
			"code":     "USDC_SOL",
			"currency": "USDC",
			"chain":    "solana",
			"asset":    "USDC",
			"mode":     "whitelabel",
		},
	}
	applyUSDCalculation(usdcEntry, "USDC", amountUSDStr, 1.0)

	usdtMint, _, _ := solana.TrustedUSDTMint(s.cfg.SolNetwork)
	usdtEntry := map[string]any{
		"code":                  "USDT_SOL",
		"currency":              "USDT",
		"cid":                   "USDT",
		"symbol":                "USDT",
		"name":                  "Tether USD (Solana SPL)",
		"chain":                 "solana",
		"network":               s.cfg.SolNetwork,
		"asset":                 "USDT",
		"decimals":              6,
		"min_amount":            "0.01",
		"token_mint":            usdtMint,
		"price_usd":             "1.00",
		"price_usd_numeric":     1.0,
		"change_24h_pct":        0.0,
		"price_source":          "peg",
		"white_label_supported": true,
		"enabled":               solanaEnabled,
		"icon":                  s.currencyIconURL("USDT_SOL"),
		"image_url":             s.currencyIconURL("USDT_SOL"),
		"whitelabel_request": map[string]any{
			"endpoint": "/v1/invoices",
			"method":   "POST",
			"code":     "USDT_SOL",
			"currency": "USDT",
			"chain":    "solana",
			"asset":    "USDT",
			"mode":     "whitelabel",
		},
	}
	applyUSDCalculation(usdtEntry, "USDT", amountUSDStr, 1.0)

	var hypeUSD, hypeChg float64
	var hypeSrc string
	if ap, ok := snap.Assets["HYPE"]; ok && ap.USD > 0 {
		hypeUSD = ap.USD
		hypeChg = ap.Change24hPct
		hypeSrc = ap.Source
	}
	hypeEnabled := s.hypeMgr != nil && s.hypeMgr.Mode() != "disabled"
	hypeNet := s.cfg.HypeNetwork
	if hypeNet == "" {
		hypeNet = "testnet"
	}
	hypeEntry := map[string]any{
		"code":                  "HYPE",
		"currency":              "HYPE",
		"cid":                   "HYPE",
		"symbol":                "HYPE",
		"name":                  "Hyperliquid (HyperEVM)",
		"chain":                 "hyperevm",
		"network":               hypeNet,
		"asset":                 "HYPE",
		"decimals":              9,
		"min_amount":            "0.000100000",
		"change_24h_pct":        hypeChg,
		"price_source":          hypeSrc,
		"white_label_supported": true,
		"enabled":               hypeEnabled,
		"icon":                  s.currencyIconURL("HYPE"),
		"image_url":             s.currencyIconURL("HYPE"),
		"whitelabel_request": map[string]any{
			"endpoint": "/v1/invoices",
			"method":   "POST",
			"code":     "HYPE",
			"currency": "HYPE",
			"chain":    "hyperevm",
			"asset":    "HYPE",
			"mode":     "whitelabel",
		},
	}
	if hypeUSD > 0 {
		hypeEntry["price_usd"] = fmt.Sprintf("%.2f", hypeUSD)
		hypeEntry["price_usd_numeric"] = hypeUSD
	}
	applyUSDCalculation(hypeEntry, "HYPE", amountUSDStr, hypeUSD)

	all := []map[string]any{btcEntry, solEntry, usdcEntry, usdtEntry, hypeEntry}
	currencies := make([]map[string]any, 0, len(all))
	normFilter := strings.ToUpper(strings.TrimSpace(filterCode))
	for _, entry := range all {
		if onlyEnabled {
			if en, _ := entry["enabled"].(bool); !en {
				continue
			}
		}
		if normFilter != "" {
			if code, _ := entry["code"].(string); !strings.EqualFold(code, normFilter) {
				continue
			}
		}
		currencies = append(currencies, entry)
	}

	out := map[string]any{
		"currencies":          currencies,
		"count":               len(currencies),
		"quote_currency":      "USD",
		"live_feed_connected": connected,
		"active_price_source": activeSource,
		"updated_at":          updatedAt.UTC().Format(time.RFC3339),
	}
	if amountUSDStr != "" {
		out["quote_amount_usd"] = amountUSDStr
	}
	return out
}

func structToMap(v any) (map[string]any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Server) handleGatewayListCurrencies(w http.ResponseWriter, r *http.Request) {
	apiKey, _ := apiKeyFromContext(r.Context())
	q := r.URL.Query()

	var normalizedUSD string
	if rawUSD := strings.TrimSpace(q.Get("amount_usd")); rawUSD != "" {
		norm, _, err := rates.ValidatePositiveDecimal(rawUSD, rates.DefaultMaxUSDWhole)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_amount_usd", err.Error())
			return
		}
		normalizedUSD = norm
	}

	var filterCode string
	if rawCode := strings.TrimSpace(q.Get("code")); rawCode != "" {
		_, _, resolvedCode, err := resolveInvoiceTarget(rawCode, "", "", "")
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_currency_code", err.Error())
			return
		}
		filterCode = resolvedCode
	}

	solWallets, err := s.repo.ListSolanaWallets(r.Context(), apiKey.UserID, s.cfg.SolNetwork)
	hasSol := err == nil && len(solWallets) > 0
	onlyEnabled := !strings.EqualFold(strings.TrimSpace(q.Get("all")), "true")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, s.buildCurrencyCatalog(hasSol, onlyEnabled, normalizedUSD, filterCode))
}

func (s *Server) handleGatewayCreateInvoice(w http.ResponseWriter, r *http.Request) {
	apiKey, _ := apiKeyFromContext(r.Context())
	_, reqHash, err := readAndHashBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "read_body_error", err.Error())
		return
	}

	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if idemKey != "" {
		storedHash, storedStatus, storedBody, found, err := s.repo.LookupIdempotencyKey(r.Context(), apiKey.MerchantID, idemKey, r.Method, r.URL.Path)
		if err == nil && found {
			if storedHash != reqHash {
				writeError(w, http.StatusConflict, "idempotency_conflict", "Idempotency-Key reused with a different request payload")
				return
			}
			if !json.Valid(storedBody) {
				s.writeInternalError(w, r, "idempotency_corrupt", errors.New("invalid stored idempotency payload"))
				return
			}
			w.Header().Set("X-Idempotency-Replayed", "true")
			writeJSON(w, storedStatus, json.RawMessage(storedBody))
			return
		}
	}

	var req struct {
		ExternalID     string          `json:"external_id"`
		OrderID        string          `json:"order_id"`
		Code           string          `json:"code"`
		Chain          string          `json:"chain"`
		Network        string          `json:"network"`
		Asset          string          `json:"asset"`
		Amount         json.RawMessage `json:"amount"`
		AmountUSD      json.RawMessage `json:"amount_usd"`
		AmountCurrency string          `json:"amount_currency"`
		Currency       string          `json:"currency"`
		Mode           string          `json:"mode"`
		WhiteLabel     bool            `json:"white_label"`
		Description    string          `json:"description"`
		ScriptType     string          `json:"script_type"`
		SuccessURL     string          `json:"success_url"`
		CancelURL      string          `json:"cancel_url"`
		Metadata       map[string]any  `json:"metadata"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if strings.TrimSpace(req.ExternalID) == "" && strings.TrimSpace(req.OrderID) != "" {
		req.ExternalID = strings.TrimSpace(req.OrderID)
	}
	chainCode, resolvedAsset, resolvedCode, targetErr := resolveInvoiceTarget(req.Code, req.Chain, req.Asset, req.Currency)
	if targetErr != nil {
		writeError(w, http.StatusBadRequest, "invalid_currency_code", targetErr.Error())
		return
	}

	amtStr := cleanRawJSONString(req.Amount)
	amtUSDStr := cleanRawJSONString(req.AmountUSD)
	amtCur := strings.ToUpper(strings.TrimSpace(req.AmountCurrency))
	if amtUSDStr != "" && amtStr != "" && amtCur != "USD" {
		writeError(w, http.StatusBadRequest, "ambiguous_amount", "Specify either amount (crypto) or amount_usd (USD), not both")
		return
	}
	if amtUSDStr == "" && amtCur == "USD" {
		amtUSDStr = amtStr
		amtStr = ""
	}
	if amtUSDStr == "" && amtStr == "" {
		writeError(w, http.StatusBadRequest, "missing_amount", "amount or amount_usd is required")
		return
	}

	var (
		lockedUSDAmount string
		lockedUSDRate   float64
		lockedUSDSource string
	)
	if amtUSDStr != "" {
		normalizedUSD, _, err := rates.ValidatePositiveDecimal(amtUSDStr, rates.DefaultMaxUSDWhole)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_amount_usd", err.Error())
			return
		}
		priceUSD, priceSrc := s.lookupAssetUSD(resolvedAsset)
		if priceUSD <= 0 {
			writeError(w, http.StatusServiceUnavailable, "price_feed_unavailable", "Live USD price feed unavailable for "+resolvedAsset)
			return
		}
		spec := currencySpecForAsset(resolvedAsset)
		conv, err := rates.ConvertUSDToUnits(normalizedUSD, priceUSD, spec.Decimals, spec.MinUnits, spec.MinFrac)
		if err != nil {
			writeError(w, http.StatusBadRequest, "conversion_failed", err.Error())
			return
		}
		if !conv.MeetsMinimum {
			minDisplay := rates.FormatBaseUnits(spec.MinUnits, spec.Decimals, spec.MinFrac)
			writeError(w, http.StatusBadRequest, "amount_below_minimum",
				fmt.Sprintf("$%s USD converts to %s %s, below minimum %s %s (minimum ~$%s USD)",
					normalizedUSD, conv.Display, resolvedAsset, minDisplay, resolvedAsset, conv.MinAmountUSD))
			return
		}
		amtStr = conv.Display
		lockedUSDAmount = conv.QuoteAmountUSD
		lockedUSDRate = priceUSD
		lockedUSDSource = priceSrc
	}
	if chainCode == "hyperevm" {
		mode := strings.ToLower(strings.TrimSpace(req.Mode))
		if mode != "" && mode != "invoice" && mode != "whitelabel" {
			writeError(w, http.StatusBadRequest, "invalid_mode", "mode must be 'invoice' or 'whitelabel'")
			return
		}
		isWhiteLabel := req.WhiteLabel || mode == "whitelabel"
		if isWhiteLabel {
			mode = "whitelabel"
		} else {
			mode = "invoice"
		}
		hypeRec, status, errCode, errMsg := s.handleCreateHyperEVMInvoiceCore(r, repository.CreateMultiChainInvoiceInput{
			MerchantID:      apiKey.MerchantID,
			UserID:          apiKey.UserID,
			ExternalID:      req.ExternalID,
			Network:         req.Network,
			Asset:           "HYPE",
			ExpectedDisplay: amtStr,
			Description:     req.Description,
			SuccessURL:      req.SuccessURL,
			CancelURL:       req.CancelURL,
			Metadata:        req.Metadata,
		})
		if errCode != "" {
			writeError(w, status, errCode, errMsg)
			return
		}
		resp := map[string]any{
			"id":                hypeRec.PublicID,
			"external_id":       hypeRec.ExternalID,
			"mode":              mode,
			"code":              "HYPE",
			"currency":          "HYPE",
			"chain":             hypeRec.Chain,
			"network":           hypeRec.Network,
			"asset":             hypeRec.Asset,
			"amount":            hypeRec.ExpectedAmountDisplay,
			"amount_units":      hypeRec.ExpectedAmountUnits,
			"decimals":          hypeRec.Decimals,
			"receiving_address": hypeRec.ReceivingAddress,
			"status":            hypeRec.Status,
			"expires_at":        hypeRec.ExpiresAt,
		}
		if lockedUSDAmount != "" {
			resp["usd_amount"] = lockedUSDAmount
			resp["usd_rate"] = lockedUSDRate
			resp["usd_source"] = lockedUSDSource
			resp["quote_currency"] = "USD"
		} else if amtFloat, pErr := strconv.ParseFloat(hypeRec.ExpectedAmountDisplay, 64); pErr == nil && amtFloat > 0 {
			s.attachUSDQuote(resp, "HYPE", amtFloat)
		}
		if isWhiteLabel {
			resp["qr"] = repository.BuildPaymentURI(hypeRec.Chain, hypeRec.Network, hypeRec.ReceivingAddress, hypeRec.Asset, hypeRec.ExpectedAmountDisplay, hypeRec.TokenMint)
		} else {
			resp["invoice_url"] = strings.TrimRight(s.cfg.PublicBaseURL, "/") + "/checkout/" + hypeRec.PublicID
		}
		writeJSON(w, http.StatusCreated, resp)
		return
	}
	if chainCode == "solana" {
		mode := strings.ToLower(strings.TrimSpace(req.Mode))
		if mode != "" && mode != "invoice" && mode != "whitelabel" {
			writeError(w, http.StatusBadRequest, "invalid_mode", "mode must be 'invoice' or 'whitelabel'")
			return
		}
		isWhiteLabel := req.WhiteLabel || mode == "whitelabel"
		if isWhiteLabel {
			mode = "whitelabel"
		} else {
			mode = "invoice"
		}
		solRec, status, errCode, errMsg := s.handleCreateSolanaInvoiceCore(r, repository.CreateMultiChainInvoiceInput{
			MerchantID:      apiKey.MerchantID,
			UserID:          apiKey.UserID,
			ExternalID:      req.ExternalID,
			Network:         req.Network,
			Asset:           resolvedAsset,
			ExpectedDisplay: amtStr,
			Description:     req.Description,
			SuccessURL:      req.SuccessURL,
			CancelURL:       req.CancelURL,
			Metadata:        req.Metadata,
		})
		if errCode != "" {
			writeError(w, status, errCode, errMsg)
			return
		}
		resp := map[string]any{
			"id":                solRec.PublicID,
			"external_id":       solRec.ExternalID,
			"mode":              mode,
			"code":              resolvedCode,
			"currency":          solRec.Asset,
			"chain":             solRec.Chain,
			"network":           solRec.Network,
			"asset":             solRec.Asset,
			"token_mint":        solRec.TokenMint,
			"decimals":          solRec.Decimals,
			"amount":            solRec.ExpectedAmountDisplay,
			"expected_units":    solRec.ExpectedAmountUnits,
			"received_units":    solRec.ReceivedAmountUnits,
			"receiving_address": solRec.ReceivingAddress,
			"status":            solRec.Status,
			"expires_at":        solRec.ExpiresAt.UTC().Format(time.RFC3339),
			"created_at":        solRec.CreatedAt.UTC().Format(time.RFC3339),
		}
		if isWhiteLabel {
			resp["qr"] = repository.BuildSolanaPayURI(solRec.ReceivingAddress, solRec.Asset, solRec.ExpectedAmountDisplay, solRec.TokenMint, solRec.ReferencePubkey)
		} else {
			resp["invoice_url"] = strings.TrimRight(s.cfg.PublicBaseURL, "/") + "/checkout/" + solRec.PublicID
		}
		if lockedUSDAmount != "" {
			resp["quote_currency"] = "USD"
			resp["usd_amount"] = lockedUSDAmount
			resp["usd_rate"] = lockedUSDRate
			if lockedUSDSource != "" {
				resp["usd_source"] = lockedUSDSource
			}
		} else if amtFloat, pErr := strconv.ParseFloat(solRec.ExpectedAmountDisplay, 64); pErr == nil && amtFloat > 0 {
			s.attachUSDQuote(resp, solRec.Asset, amtFloat)
		}
		if idemKey != "" {
			if bodyBytes, mErr := json.Marshal(resp); mErr == nil {
				_ = s.repo.StoreIdempotencyKey(r.Context(), apiKey.MerchantID, idemKey, r.Method, r.URL.Path, reqHash, http.StatusCreated, bodyBytes)
			}
		}
		writeJSON(w, http.StatusCreated, resp)
		return
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode != "" && mode != "invoice" && mode != "whitelabel" {
		writeError(w, http.StatusBadRequest, "invalid_mode", "mode must be 'invoice' or 'whitelabel'")
		return
	}
	isWhiteLabel := req.WhiteLabel || mode == "whitelabel"
	if isWhiteLabel {
		mode = "whitelabel"
	} else {
		mode = "invoice"
	}

	rec, err := s.invoiceSvc.Create(r.Context(), invoice.CreateRequest{
		MerchantID:  apiKey.MerchantID,
		UserID:      apiKey.UserID,
		ExternalID:  req.ExternalID,
		Amount:      amtStr,
		Currency:    resolvedAsset,
		Description: req.Description,
		ScriptType:  req.ScriptType,
		SuccessURL:  req.SuccessURL,
		CancelURL:   req.CancelURL,
		Metadata:    req.Metadata,
		ActorType:   "api_key",
		ActorID:     apiKey.KeyID,
		IPAddress:   s.clientIPString(r),
		UserAgent:   r.UserAgent(),
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, "invoice_create_failed", err.Error())
		return
	}

	resp := map[string]any{
		"id":             rec.PublicID,
		"external_id":    rec.ExternalID,
		"mode":           mode,
		"code":           resolvedCode,
		"currency":       "BTC",
		"chain":          "bitcoin",
		"asset":          "BTC",
		"status":         rec.Status,
		"btc_amount":     rec.BTCAmount,
		"required_sats":  rec.RequiredSats,
		"received_sats":  0,
		"received_btc":   "0.00000000",
		"confirmed_sats": 0,
		"remaining_sats": rec.RemainingSats,
		"remaining_btc":  rec.RemainingBTC,
		"overpaid_sats":  0,
		"overpaid_btc":   "0.00000000",
		"btc_address":    rec.DepositAddress,
		"script_type":    rec.ScriptType,
		"expires_at":     rec.ExpiresAt.UTC().Format(time.RFC3339),
		"created_at":     rec.CreatedAt.UTC().Format(time.RFC3339),
	}
	if lockedUSDAmount != "" {
		resp["quote_currency"] = "USD"
		resp["usd_amount"] = lockedUSDAmount
		resp["usd_rate"] = lockedUSDRate
		if lockedUSDSource != "" {
			resp["usd_source"] = lockedUSDSource
		}
	} else {
		s.attachUSDQuote(resp, "BTC", float64(rec.RequiredSats)/1e8)
	}
	if isWhiteLabel {
		resp["qr"] = rec.QR
	} else {
		resp["invoice_url"] = rec.InvoiceURL
	}
	if idemKey != "" {
		if bodyBytes, mErr := json.Marshal(resp); mErr == nil {
			_ = s.repo.StoreIdempotencyKey(r.Context(), apiKey.MerchantID, idemKey, r.Method, r.URL.Path, reqHash, http.StatusCreated, bodyBytes)
		}
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Server) handleGatewayListInvoices(w http.ResponseWriter, r *http.Request) {
	apiKey, _ := apiKeyFromContext(r.Context())
	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("chain")), "solana") {
		solList, err := s.repo.ListMerchantMultiChainInvoices(r.Context(), apiKey.MerchantID, "solana", 50)
		if err != nil {
			s.writeInternalError(w, r, "list_invoices_failed", err)
			return
		}
		baseURL := strings.TrimRight(s.cfg.PublicBaseURL, "/")
		for i := range solList {
			solList[i].InvoiceURL = baseURL + "/checkout/" + solList[i].PublicID
		}
		writeJSON(w, http.StatusOK, map[string]any{"invoices": solList})
		return
	}
	status := r.URL.Query().Get("status")
	list, err := s.repo.ListInvoices(r.Context(), apiKey.MerchantID, s.cfg.Network, status, 50)
	if err != nil {
		s.writeInternalError(w, r, "list_invoices_failed", err)
		return
	}
	if list == nil {
		list = []repository.InvoiceRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"invoices": list})
}

func (s *Server) handleGatewayGetInvoice(w http.ResponseWriter, r *http.Request) {
	apiKey, _ := apiKeyFromContext(r.Context())
	pubID := chi.URLParam(r, "id")
	isWL := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("mode")), "whitelabel") ||
		strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("white_label")), "true")
	rec, err := s.repo.GetInvoiceByPublicID(r.Context(), &apiKey.MerchantID, pubID, s.cfg.PublicBaseURL)
	if err == nil {
		rec.CheckoutURL = ""
		if isWL {
			rec.InvoiceURL = ""
		} else {
			rec.QR = ""
		}
		if payload, mErr := structToMap(rec); mErr == nil {
			payload["code"] = "BTC"
			payload["currency"] = "BTC"
			payload["chain"] = "bitcoin"
			payload["asset"] = "BTC"
			s.attachUSDQuote(payload, "BTC", float64(rec.RequiredSats)/1e8)
			writeJSON(w, http.StatusOK, payload)
			return
		}
		writeJSON(w, http.StatusOK, rec)
		return
	}
	mcRec, mcErr := s.repo.GetMultiChainInvoiceByPublicID(r.Context(), &apiKey.MerchantID, pubID)
	if mcErr != nil {
		writeError(w, http.StatusNotFound, "invoice_not_found", "Invoice not found")
		return
	}
	if isWL {
		mcRec.QR = repository.BuildPaymentURI(mcRec.Chain, mcRec.Network, mcRec.ReceivingAddress, mcRec.Asset, mcRec.ExpectedAmountDisplay, mcRec.TokenMint, mcRec.ReferencePubkey)
	} else {
		mcRec.InvoiceURL = strings.TrimRight(s.cfg.PublicBaseURL, "/") + "/checkout/" + mcRec.PublicID
	}
	if payload, mErr := structToMap(mcRec); mErr == nil {
		code := mcRec.Asset
		if strings.EqualFold(mcRec.Asset, "USDC") {
			code = "USDC_SOL"
		} else if strings.EqualFold(mcRec.Asset, "USDT") {
			code = "USDT_SOL"
		}
		payload["code"] = code
		payload["currency"] = mcRec.Asset
		if amtFloat, pErr := strconv.ParseFloat(mcRec.ExpectedAmountDisplay, 64); pErr == nil && amtFloat > 0 {
			s.attachUSDQuote(payload, mcRec.Asset, amtFloat)
		}
		writeJSON(w, http.StatusOK, payload)
		return
	}
	writeJSON(w, http.StatusOK, mcRec)
}

func (s *Server) handleGatewayListTransactions(w http.ResponseWriter, r *http.Request) {
	apiKey, _ := apiKeyFromContext(r.Context())
	wallet, err := s.repo.GetWalletByUserAndNetwork(r.Context(), apiKey.UserID, s.cfg.Network)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"transactions": []any{}})
		return
	}
	txs, err := s.repo.ListWalletTransactions(r.Context(), wallet.ID, s.cfg.Network, 50)
	if err != nil {
		s.writeInternalError(w, r, "transactions_error", err)
		return
	}
	if txs == nil {
		txs = []repository.TransactionListItem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"transactions": txs})
}

func (s *Server) handleGatewayGetBalance(w http.ResponseWriter, r *http.Request) {
	apiKey, _ := apiKeyFromContext(r.Context())
	wallet, err := s.repo.GetWalletByUserAndNetwork(r.Context(), apiKey.UserID, s.cfg.Network)
	if err != nil {
		writeError(w, http.StatusNotFound, "wallet_not_found", "Wallet not configured")
		return
	}
	b, err := s.repo.GetWalletBalances(r.Context(), wallet.ID, s.cfg.Network)
	if err != nil {
		s.writeInternalError(w, r, "balance_error", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"network":             s.cfg.Network,
		"confirmed_sats":      b.ConfirmedSats,
		"unconfirmed_sats":    b.UnconfirmedSats,
		"total_sats":          b.TotalSats,
		"confirmed_btc":       rates.SatoshisToBTCString(b.ConfirmedSats),
		"unconfirmed_btc":     rates.SatoshisToBTCString(b.UnconfirmedSats),
		"total_btc":           rates.SatoshisToBTCString(b.TotalSats),
		"total_received_sats": b.TotalReceivedSats,
		"total_withdrawn_sats": b.TotalWithdrawnSats,
	})
}

func (s *Server) handleGatewayListWebhooks(w http.ResponseWriter, r *http.Request) {
	apiKey, _ := apiKeyFromContext(r.Context())
	eps, err := s.repo.ListWebhookEndpoints(r.Context(), apiKey.MerchantID)
	if err != nil {
		s.writeInternalError(w, r, "webhooks_error", err)
		return
	}
	if eps == nil {
		eps = []repository.WebhookEndpointRecord{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"endpoints": eps})
}

func (s *Server) handleGatewayCreateWebhook(w http.ResponseWriter, r *http.Request) {
	apiKey, _ := apiKeyFromContext(r.Context())
	var req struct {
		URL         string   `json:"url"`
		Description string   `json:"description"`
		Events      []string `json:"events"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if err := security.ValidateWebhookURL(req.URL, s.cfg.Network); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_url", err.Error())
		return
	}
	ep, secret, err := s.repo.CreateWebhookEndpoint(r.Context(), apiKey.UserID, apiKey.MerchantID, s.cfg.Network, req.URL, req.Description, req.Events, s.cfg.WebhookEncKey)
	if err != nil {
		writeError(w, http.StatusBadRequest, "webhook_create_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"endpoint": ep,
		"secret":   secret,
	})
}

func (s *Server) handleGatewayDeleteWebhook(w http.ResponseWriter, r *http.Request) {
	apiKey, _ := apiKeyFromContext(r.Context())
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_id", "Invalid webhook ID")
		return
	}
	if err := s.repo.DeleteWebhookEndpoint(r.Context(), apiKey.MerchantID, id); err != nil {
		writeError(w, http.StatusNotFound, "not_found", "Webhook endpoint not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

// handleGatewayRequestWithdrawal creates a non-custodial pending_signature PSBT request.
// The backend NEVER holds keys and NEVER auto-signs or auto-broadcasts withdrawals.
func (s *Server) handleGatewayRequestWithdrawal(w http.ResponseWriter, r *http.Request) {
	apiKey, _ := apiKeyFromContext(r.Context())
	var req struct {
		DestinationAddress string `json:"destination_address"`
		AmountSats         int64  `json:"amount_sats"`
		FeeRateSatVB       int    `json:"fee_rate_sat_vb"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	wallet, err := s.repo.GetWalletByUserAndNetwork(r.Context(), apiKey.UserID, s.cfg.Network)
	if err != nil {
		writeError(w, http.StatusNotFound, "wallet_not_found", "Wallet not configured")
		return
	}
	feeRate := req.FeeRateSatVB
	if feeRate < 1 {
		feeRate = s.withdrawSvc.EstimateFees(r.Context()).NormalSatVB
	}

	wd, err := s.withdrawSvc.PreparePSBT(r.Context(), withdrawal.PrepareRequest{
		MerchantID:         apiKey.MerchantID,
		WalletID:           wallet.ID,
		DestinationAddress: req.DestinationAddress,
		AmountSats:         req.AmountSats,
		FeeRateSatVB:       feeRate,
		RequestedByAPIKey:  &apiKey.ID,
	})
	if err != nil {
		status := http.StatusBadRequest
		code := "withdrawal_request_failed"
		if errors.Is(err, withdrawal.ErrTooManyPendingWithdrawals) {
			status = http.StatusTooManyRequests
			code = "too_many_pending_withdrawals"
		}
		writeError(w, status, code, fmt.Sprintf("Could not prepare non-custodial PSBT: %v", err))
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"withdrawal": wd,
		"non_custodial_notice": "Withdrawal is pending_signature. User must authorize and sign the PSBT locally in the dashboard before broadcast.",
	})
}
