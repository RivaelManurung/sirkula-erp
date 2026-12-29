package shared

import (
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestMoneyDecimalNoFloatDrift(t *testing.T) {
	got, err := AddMoneyStrings("0.10", "0.20")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "0.30" {
		t.Fatalf("expected 0.30, got %s", got)
	}

	got2, err := AddMoneyStrings("1000000.00", "110000.00")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got2 != "1110000.00" {
		t.Fatalf("expected 1110000.00, got %s", got2)
	}
}

func TestParseMoneyStrictValidation(t *testing.T) {
	validCases := []struct {
		input string
		want  string
	}{
		{"0", "0.00"},
		{"150000", "150000.00"},
		{"150000.0", "150000.00"},
		{"150000.00", "150000.00"},
		{"-10.50", "-10.50"},
		{"999999999999999999.99", "999999999999999999.99"},
	}
	for _, tc := range validCases {
		got, err := ParseMoney(tc.input)
		if err != nil {
			t.Fatalf("ParseMoney(%q) unexpected error: %v", tc.input, err)
		}
		if FormatMoney(got) != tc.want {
			t.Fatalf("ParseMoney(%q) = %s, want %s", tc.input, FormatMoney(got), tc.want)
		}
	}

	invalidCases := []string{
		"",
		"150.000",
		"1.500",
		"10.005",
		"1e5",
		"1E-2",
		"100,00",
		"999999999999999999999",
		"abc",
	}
	for _, input := range invalidCases {
		_, err := ParseMoney(input)
		if err == nil {
			t.Fatalf("ParseMoney(%q) expected error, got nil", input)
		}
		var appErr *AppError
		if !errors.As(err, &appErr) || appErr.HTTPStatus != http.StatusBadRequest {
			t.Fatalf("ParseMoney(%q) expected 400 AppError, got %v", input, err)
		}
	}
}

func TestSafeCSVNeutralizesFormulaInjection(t *testing.T) {
	b, err := BuildSafeCSV([]string{"A", "B", "C", "D"}, [][]string{{"=SUM(A1)", "+1+1", "-2", "@cmd"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	csv := string(b)
	for _, want := range []string{"'=SUM(A1)", "'+1+1", "'-2", "'@cmd"} {
		if !strings.Contains(csv, want) {
			t.Fatalf("expected CSV to contain %q, got %s", want, csv)
		}
	}
}

func TestRedactValueRemovesSecrets(t *testing.T) {
	in := map[string]any{
		"email":    "a@b.c",
		"password": "supersecretpassword",
		"nested": map[string]any{
			"api_key": "12345",
			"note":    "aman",
		},
	}
	out := RedactValue(in).(map[string]any)
	if out["password"] != "[REDACTED]" {
		t.Fatalf("expected password redacted, got %v", out["password"])
	}
	nested := out["nested"].(map[string]any)
	if nested["api_key"] != "[REDACTED]" {
		t.Fatalf("expected api_key redacted, got %v", nested["api_key"])
	}
	if nested["note"] != "aman" {
		t.Fatalf("expected note untouched, got %v", nested["note"])
	}
}

func TestParseQtyUserFriendlyErrorMessages(t *testing.T) {
	for _, input := range []string{"", "abc", "1e2"} {
		_, err := ParseQty(input)
		if err == nil {
			t.Fatalf("ParseQty(%q) expected error, got nil", input)
		}
		if strings.Contains(strings.ToLower(err.Error()), "qty") {
			t.Fatalf("ParseQty(%q) error should not expose technical 'qty': %s", input, err.Error())
		}
		if !strings.Contains(strings.ToLower(err.Error()), "jumlah") {
			t.Fatalf("ParseQty(%q) error should use user-facing 'jumlah': %s", input, err.Error())
		}
	}
}

func TestPublicMessage(t *testing.T) {
	for input, want := range map[string]string{
		"Jurnal tidak seimbang (INV-T01).":  "Jurnal tidak seimbang.",
		"Stok kurang (BR-12, AC-38).":       "Stok kurang.",
		"Tarif PPh 23 (jasa) belum diatur.": "Tarif PPh 23 (jasa) belum diatur.",
	} {
		if got := PublicMessage(input); got != want {
			t.Errorf("PublicMessage(%q) = %q, want %q", input, got, want)
		}
	}
}
