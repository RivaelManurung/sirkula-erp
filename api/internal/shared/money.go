package shared

import (
	"fmt"
	"strings"

	"github.com/shopspring/decimal"
)

// ParseMoney parses a decimal string strictly (no float64 conversion).
func ParseMoney(raw string) (decimal.Decimal, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return decimal.Zero, BadRequest("nilai uang tidak boleh kosong")
	}
	d, err := decimal.NewFromString(trimmed)
	if err != nil {
		return decimal.Zero, BadRequest(fmt.Sprintf("format uang tidak valid: %s", raw))
	}
	return d.Round(2), nil
}

// FormatMoney formats a decimal value as fixed 2-decimal string.
func FormatMoney(d decimal.Decimal) string {
	return d.StringFixed(2)
}

// AddMoneyStrings adds two decimal strings without float arithmetic.
func AddMoneyStrings(a, b string) (string, error) {
	da, err := ParseMoney(a)
	if err != nil {
		return "", err
	}
	db, err := ParseMoney(b)
	if err != nil {
		return "", err
	}
	return FormatMoney(da.Add(db)), nil
}
