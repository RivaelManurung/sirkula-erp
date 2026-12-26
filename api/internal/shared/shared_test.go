package shared

import (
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
