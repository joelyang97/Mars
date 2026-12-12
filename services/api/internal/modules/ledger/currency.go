package ledger

import (
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

const cny = "CNY"

func normalizeCurrency(currency string) (string, error) {
	switch currency {
	case "", cny:
		return cny, nil
	case "USD", "EUR", "JPY":
		return currency, nil
	default:
		return "", validation("币种须为 CNY、USD、EUR 或 JPY")
	}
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

func repaymentDebit(currency string, amountMinor int64, rate string) (int64, error) {
	ratio, ok := new(big.Rat).SetString(rate)
	if !ok {
		return 0, validation("请输入有效的还款汇率")
	}
	cents := new(big.Rat).SetInt64(amountMinor)
	// 日元最小单位是 1 日元，美元和欧元的最小单位是 0.01。
	if currency == "JPY" {
		cents.Mul(cents, big.NewRat(100, 1))
	}
	cents.Mul(cents, ratio)
	// FloatString rounds the exact rational value to the nearest cent, halves away from zero.
	debit, err := strconv.ParseInt(cents.FloatString(0), 10, 64)
	if err != nil || debit > maxMinor {
		return 0, amountOutOfRange()
	}
	if debit <= 0 {
		return 0, validation("折算后的人民币扣款须至少为 0.01 元")
	}
	return debit, nil
}
