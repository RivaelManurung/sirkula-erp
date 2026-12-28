package shared

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/shopspring/decimal"
)

// strictMoneyRe enforces canonical decimal strings fitting numeric(20,2):
// optional leading minus, 1-18 integer digits, optional 1-2 fractional digits.
var strictMoneyRe = regexp.MustCompile(`^-?\d{1,18}(\.\d{1,2})?$`)

// ParseMoney parses a decimal string strictly (no float64 conversion).
func ParseMoney(raw string) (decimal.Decimal, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return decimal.Zero, BadRequest("nilai uang tidak boleh kosong")
	}
	if !strictMoneyRe.MatchString(trimmed) {
		return decimal.Zero, BadRequest(fmt.Sprintf("format uang tidak valid: %s", raw))
	}
	d, err := decimal.NewFromString(trimmed)
	if err != nil {
		return decimal.Zero, BadRequest(fmt.Sprintf("format uang tidak valid: %s", raw))
	}
	return d, nil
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

// strictQtyRe enforces canonical decimal strings fitting numeric(20,6).
var strictQtyRe = regexp.MustCompile(`^-?\d{1,14}(\.\d{1,6})?$`)

// strictFactorRe enforces canonical decimal strings fitting numeric(20,9).
var strictFactorRe = regexp.MustCompile(`^\d{1,11}(\.\d{1,9})?$`)

// strictRateRe enforces canonical decimal strings fitting numeric(20,8).
var strictRateRe = regexp.MustCompile(`^\d{1,12}(\.\d{1,8})?$`)

// ParseQty parses a quantity or unit cost string strictly (numeric(20,6)).
func ParseQty(raw string) (decimal.Decimal, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return decimal.Zero, BadRequest("nilai jumlah tidak boleh kosong")
	}
	if !strictQtyRe.MatchString(trimmed) {
		return decimal.Zero, BadRequest(fmt.Sprintf("format jumlah tidak valid: %s", raw))
	}
	d, err := decimal.NewFromString(trimmed)
	if err != nil {
		return decimal.Zero, BadRequest(fmt.Sprintf("format jumlah tidak valid: %s", raw))
	}
	return d, nil
}

// FormatQty formats a decimal quantity as fixed 6-decimal string.
func FormatQty(d decimal.Decimal) string {
	return d.StringFixed(6)
}

// ParseFactor parses a conversion factor string strictly (numeric(20,9)).
func ParseFactor(raw string) (decimal.Decimal, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return decimal.Zero, BadRequest("faktor konversi tidak boleh kosong")
	}
	if !strictFactorRe.MatchString(trimmed) {
		return decimal.Zero, BadRequest(fmt.Sprintf("format faktor konversi tidak valid: %s", raw))
	}
	d, err := decimal.NewFromString(trimmed)
	if err != nil || !d.IsPositive() {
		return decimal.Zero, BadRequest(fmt.Sprintf("faktor konversi harus lebih dari 0: %s", raw))
	}
	return d, nil
}

// FormatFactor formats a conversion factor as fixed 9-decimal string.
func FormatFactor(d decimal.Decimal) string {
	return d.StringFixed(9)
}

// ParseRate parses an exchange rate or tax rate string strictly (numeric(20,8)).
func ParseRate(raw string) (decimal.Decimal, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return decimal.Zero, BadRequest("nilai tarif/kurs tidak boleh kosong")
	}
	if !strictRateRe.MatchString(trimmed) {
		return decimal.Zero, BadRequest(fmt.Sprintf("format tarif/kurs tidak valid: %s", raw))
	}
	d, err := decimal.NewFromString(trimmed)
	if err != nil {
		return decimal.Zero, BadRequest(fmt.Sprintf("format tarif/kurs tidak valid: %s", raw))
	}
	return d, nil
}

// RoundMoney rounds a decimal to 2 decimal places using half-up rounding.
func RoundMoney(d decimal.Decimal) decimal.Decimal {
	return d.Round(2)
}
