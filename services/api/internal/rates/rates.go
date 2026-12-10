package rates

import (
	"context"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"btc-gateway/api/internal/redisclient"
)

const SatsPerBTC int64 = 100_000_000

var supportedCurrencies = map[string]bool{
	"BTC": true,
}

type Quote struct {
	BaseCurrency  string    `json:"base_currency"`
	QuoteCurrency string    `json:"quote_currency"`
	RateNumeric   string    `json:"rate_numeric"`
	Source        string    `json:"source"`
	FetchedAt     time.Time `json:"fetched_at"`
	ExpiresAt     time.Time `json:"expires_at"`
}

type Service struct {
	mode  string
	redis *redisclient.Client
}

func NewService(mode string, redis *redisclient.Client) *Service {
	return &Service{
		mode:  strings.ToLower(strings.TrimSpace(mode)),
		redis: redis,
	}
}

func IsSupportedCurrency(code string) bool {
	return supportedCurrencies[strings.ToUpper(strings.TrimSpace(code))]
}

func (s *Service) GetQuote(_ context.Context, currency string, validityMinutes int) (Quote, error) {
	cur := strings.ToUpper(strings.TrimSpace(currency))
	if cur == "" {
		cur = "BTC"
	}
	if cur != "BTC" {
		return Quote{}, fmt.Errorf("only BTC is supported (fiat conversion is disabled)")
	}
	if validityMinutes <= 0 {
		validityMinutes = 15
	}
	now := time.Now().UTC()
	exp := now.Add(time.Duration(validityMinutes) * time.Minute)

	return Quote{
		BaseCurrency:  "BTC",
		QuoteCurrency: "BTC",
		RateNumeric:   "1.00000000",
		Source:        "native",
		FetchedAt:     now,
		ExpiresAt:     exp,
	}, nil
}

// AmountToSatoshis converts a positive decimal BTC amount string to integer satoshis using exact rational math.
// Zero floating-point arithmetic is used. Rounds half-up to nearest integer satoshi (minimum 1 satoshi).
func AmountToSatoshis(currency, amountStr, _ string) (int64, error) {
	cur := strings.ToUpper(strings.TrimSpace(currency))
	if cur == "" {
		cur = "BTC"
	}
	if cur != "BTC" {
		return 0, fmt.Errorf("only BTC is supported")
	}

	amtRat, ok := new(big.Rat).SetString(strings.TrimSpace(amountStr))
	if !ok || amtRat.Sign() <= 0 {
		return 0, fmt.Errorf("amount must be a positive decimal number")
	}

	satsRat := new(big.Rat).Mul(amtRat, big.NewRat(SatsPerBTC, 1))
	return roundRatToInt64(satsRat)
}

// SatoshisToBTCString formats integer satoshis into an exact 8-decimal BTC string without floats.
func SatoshisToBTCString(sats int64) string {
	neg := sats < 0
	if neg {
		sats = -sats
	}
	whole := sats / SatsPerBTC
	frac := sats % SatsPerBTC
	out := fmt.Sprintf("%d.%08d", whole, frac)
	if neg {
		return "-" + out
	}
	return out
}

func roundRatToInt64(r *big.Rat) (int64, error) {
	if r.Sign() <= 0 {
		return 0, fmt.Errorf("amount must be positive")
	}
	half := big.NewRat(1, 2)
	shifted := new(big.Rat).Add(r, half)
	num := new(big.Int).Quo(shifted.Num(), shifted.Denom())
	if !num.IsInt64() {
		return 0, fmt.Errorf("satoshi amount overflows int64")
	}
	val, err := strconv.ParseInt(num.String(), 10, 64)
	if err != nil || val <= 0 {
		return 0, fmt.Errorf("satoshi amount out of bounds")
	}
	return val, nil
}
