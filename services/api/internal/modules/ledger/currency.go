package ledger

import (
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const cny = "CNY"

var (
	ledgerCurrencies  = []string{cny, "USD", "EUR", "JPY"}
	assetCurrencies   = []string{cny, "USD", "EUR", "JPY", "HKD"}
	assetFXCurrencies = []string{"USD", "EUR", "JPY", "HKD"}
)

func normalizeCurrencyFromSet(currency string, allowEmptyAsCNY bool, allowed []string, errMsg string) (string, error) {
	c := strings.ToUpper(strings.TrimSpace(currency))
	if c == "" && allowEmptyAsCNY {
		return cny, nil
	}
	if slices.Contains(allowed, c) {
		return c, nil
	}
	return "", validation(errMsg)
}

func normalizeCurrency(currency string) (string, error) {
	return normalizeCurrencyFromSet(currency, true, ledgerCurrencies, "币种须为 CNY、USD、EUR 或 JPY")
}

func normalizeAssetCurrency(currency string) (string, error) {
	return normalizeCurrencyFromSet(currency, true, assetCurrencies, "币种须为 CNY、USD、EUR、JPY 或 HKD")
}

func normalizeFXCurrency(currency string) (string, error) {
	return normalizeCurrencyFromSet(currency, false, assetFXCurrencies, "外币须为 USD、EUR、JPY 或 HKD")
}

var exchangeRatePattern = regexp.MustCompile(`^[0-9]{1,8}(\.[0-9]{1,8})?$`)

func normalizeRate(rate string) (string, error) {
	rate = strings.TrimSpace(rate)
	if !exchangeRatePattern.MatchString(rate) {
		return "", validation("请输入大于零的汇率，整数和小数各最多八位")
	}
	whole, fraction, _ := strings.Cut(rate, ".")
	whole = strings.TrimLeft(whole, "0")
	fraction = strings.TrimRight(fraction, "0")
	if whole == "" {
		if fraction == "" {
			return "", validation("汇率须大于零")
		}
		whole = "0"
	}
	if fraction != "" {
		return whole + "." + fraction, nil
	}
	return whole, nil
}

// convertToCNYMinor converts an amount in minor units of currency to CNY minor units (fen)
// using an exact rational rate (CNY per 1 major unit of currency).
func convertToCNYMinor(currency string, amountMinor int64, rate string) (int64, error) {
	if currency == cny {
		return amountMinor, nil
	}
	if amountMinor == 0 {
		return 0, nil
	}
	ratio, ok := new(big.Rat).SetString(strings.TrimSpace(rate))
	if !ok || ratio.Sign() <= 0 {
		return 0, validation("汇率无效")
	}
	cents := new(big.Rat).SetInt64(amountMinor)
	neg := cents.Sign() < 0
	if neg {
		cents.Neg(cents)
	}
	// 日元最小单位是 1 日元，其他支持币种的最小单位是 0.01。
	if currency == "JPY" {
		cents.Mul(cents, big.NewRat(100, 1))
	}
	cents.Mul(cents, ratio)
	// FloatString rounds the exact rational value to the nearest cent, halves away from zero.
	converted, err := strconv.ParseInt(cents.FloatString(0), 10, 64)
	if err != nil || converted > maxMinor {
		return 0, amountOutOfRange()
	}
	if neg {
		return -converted, nil
	}
	return converted, nil
}

func repaymentDebit(currency string, amountMinor int64, rate string) (int64, error) {
	debit, err := convertToCNYMinor(currency, amountMinor, rate)
	if err != nil {
		return 0, err
	}
	if debit <= 0 {
		return 0, validation("折算后的人民币扣款须至少为 0.01 元")
	}
	return debit, nil
}
