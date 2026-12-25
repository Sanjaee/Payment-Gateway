package rates

import (
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

const DefaultMaxUSDWhole int64 = 100_000_000

var positiveDecimalRe = regexp.MustCompile(`^\d+(\.\d{1,8})?$`)

// ConversionResult holds an exact integer-unit conversion from USD into a target crypto asset.
type ConversionResult struct {
	Units          int64   `json:"units"`
	Display        string  `json:"display"`
	MeetsMinimum   bool    `json:"meets_minimum"`
	MinAmountUSD   string  `json:"min_amount_usd"`
	QuoteAmountUSD string  `json:"quote_amount_usd"`
	PriceUSD       float64 `json:"price_usd"`
}

// ValidatePositiveDecimal strictly validates a positive decimal string (up to 8 fractional digits)
// using rational arithmetic with zero floating-point math.
func ValidatePositiveDecimal(raw string, maxWhole int64) (string, *big.Rat, error) {
	if maxWhole <= 0 {
		maxWhole = DefaultMaxUSDWhole
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !positiveDecimalRe.MatchString(trimmed) {
		return "", nil, fmt.Errorf("amount_usd must be a positive decimal number with up to 8 decimal places")
	}

	rat, ok := new(big.Rat).SetString(trimmed)
	if !ok || rat.Sign() <= 0 {
		return "", nil, fmt.Errorf("amount_usd must be greater than zero")
	}

	maxRat := big.NewRat(maxWhole, 1)
	if rat.Cmp(maxRat) > 0 {
		return "", nil, fmt.Errorf("amount_usd exceeds maximum allowed value (%d)", maxWhole)
	}

	return normalizeUSDString(trimmed), rat, nil
}

func normalizeUSDString(trimmed string) string {
	parts := strings.SplitN(trimmed, ".", 2)
	whole := strings.TrimLeft(parts[0], "0")
	if whole == "" {
		whole = "0"
	}
	if len(parts) == 1 {
		return whole + ".00"
	}
	frac := strings.TrimRight(parts[1], "0")
	for len(frac) < 2 {
		frac += "0"
	}
	return whole + "." + frac
}

// FormatBaseUnits formats integer base units into an exact decimal string without floats.
// Trailing zeros past minFrac are trimmed.
func FormatBaseUnits(units int64, decimals int, minFrac int) string {
	if decimals <= 0 {
		return strconv.FormatInt(units, 10)
	}
	if minFrac < 0 {
		minFrac = 0
	}
	if minFrac > decimals {
		minFrac = decimals
	}
	neg := units < 0
	if neg {
		units = -units
	}
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)
	u := big.NewInt(units)
	whole := new(big.Int)
	rem := new(big.Int)
	whole.QuoRem(u, scale, rem)

	frac := fmt.Sprintf("%0*s", decimals, rem.String())
	if minFrac < decimals {
		frac = strings.TrimRight(frac, "0")
		if len(frac) < minFrac {
			frac += strings.Repeat("0", minFrac-len(frac))
		}
	}
	out := whole.String()
	if frac != "" {
		out += "." + frac
	}
	if neg {
		return "-" + out
	}
	return out
}

// ConvertUSDToUnits converts a positive USD decimal string into integer base units of a crypto asset
// using exact rational arithmetic (math/big.Rat) rounded half-up to the nearest integer unit.
func ConvertUSDToUnits(amountUSDStr string, priceUSD float64, decimals int, minUnits int64, minFrac int) (ConversionResult, error) {
	normalizedUSD, usdRat, err := ValidatePositiveDecimal(amountUSDStr, DefaultMaxUSDWhole)
	if err != nil {
		return ConversionResult{}, err
	}
	if math.IsNaN(priceUSD) || math.IsInf(priceUSD, 0) || priceUSD <= 0 {
		return ConversionResult{}, fmt.Errorf("live USD price is unavailable")
	}
	if decimals < 0 || decimals > 12 {
		return ConversionResult{}, fmt.Errorf("unsupported decimals: %d", decimals)
	}
	if minUnits < 1 {
		minUnits = 1
	}

	priceStr := strconv.FormatFloat(priceUSD, 'f', 8, 64)
	priceRat, ok := new(big.Rat).SetString(priceStr)
	if !ok || priceRat.Sign() <= 0 {
		return ConversionResult{}, fmt.Errorf("live USD price is invalid")
	}

	scaleInt := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)
	scaleRat := new(big.Rat).SetInt(scaleInt)

	// units = round_half_up((usd / price) * 10^decimals)
	rawUnits := new(big.Rat).Quo(usdRat, priceRat)
	rawUnits.Mul(rawUnits, scaleRat)

	half := big.NewRat(1, 2)
	shifted := new(big.Rat).Add(rawUnits, half)
	roundedInt := new(big.Int).Quo(shifted.Num(), shifted.Denom())
	if !roundedInt.IsInt64() {
		return ConversionResult{}, fmt.Errorf("converted crypto amount overflows int64")
	}
	units := roundedInt.Int64()
	if units < 0 {
		units = 0
	}

	// minAmountUSD = ceil_to_cents((minUnits / 10^decimals) * priceUSD)
	minUSDRat := new(big.Rat).Mul(big.NewRat(minUnits, 1), priceRat)
	minUSDRat.Quo(minUSDRat, scaleRat)
	minCentsRat := new(big.Rat).Mul(minUSDRat, big.NewRat(100, 1))
	ceilCents := new(big.Int).Add(minCentsRat.Num(), new(big.Int).Sub(minCentsRat.Denom(), big.NewInt(1)))
	ceilCents.Quo(ceilCents, minCentsRat.Denom())
	if ceilCents.Sign() <= 0 {
		ceilCents = big.NewInt(1)
	}
	minCentsInt := ceilCents.Int64()
	minAmountUSD := fmt.Sprintf("%d.%02d", minCentsInt/100, minCentsInt%100)

	return ConversionResult{
		Units:          units,
		Display:        FormatBaseUnits(units, decimals, minFrac),
		MeetsMinimum:   units >= minUnits,
		MinAmountUSD:   minAmountUSD,
		QuoteAmountUSD: normalizedUSD,
		PriceUSD:       priceUSD,
	}, nil
}
