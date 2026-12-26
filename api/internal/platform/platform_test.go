package platform

import (
	"testing"

	"sirkula/api/internal/auth"
)

func TestValidatePasswordPolicy(t *testing.T) {
	settings := DefaultSystemSettings()
	settings.PasswordMinLength = 10
	settings.PasswordRequireUpper = true
	settings.PasswordRequireDigit = true

	if err := ValidatePasswordPolicy("short1A", settings); err == nil {
		t.Fatal("expected error for password shorter than minimum length")
	}
	if err := ValidatePasswordPolicy("alllowercase1", settings); err == nil {
		t.Fatal("expected error when uppercase letter is missing")
	}
	if err := ValidatePasswordPolicy("NoDigitsHere", settings); err == nil {
		t.Fatal("expected error when digit is missing")
	}
	if err := ValidatePasswordPolicy("ValidPass123", settings); err != nil {
		t.Fatalf("expected valid password to pass, got: %v", err)
	}
}

func TestNumberingFormatAndPreview(t *testing.T) {
	if err := ValidateNumberingFormat("{PREFIX}-{SERIES}-{PERIOD}-{SEQ}"); err != nil {
		t.Fatalf("expected valid format, got: %v", err)
	}
	if err := ValidateNumberingFormat("{PREFIX}-{SERIES}-{PERIOD}"); err == nil {
		t.Fatal("expected error when {SEQ} is missing")
	}
	if err := ValidateNumberingFormat("{PREFIX}-{UNKNOWN}-{SEQ}"); err == nil {
		t.Fatal("expected error for unknown placeholder")
	}

	got := FormatNumberingTemplate("{PREFIX}-{SERIES}-{PERIOD}-{SEQ}", "SO", "JKT", "202612", 42, 4)
	want := "SO-JKT-202612-0042"
	if got != want {
		t.Fatalf("FormatNumberingTemplate() = %q, want %q", got, want)
	}
}

func TestIsOwnerScoped(t *testing.T) {
	salesOnly := &auth.Actor{
		Roles: []auth.RoleRef{{Code: "sales"}},
	}
	if !IsOwnerScoped(salesOnly) {
		t.Fatal("expected sales-only actor to be owner-scoped")
	}

	salesAndMgr := &auth.Actor{
		Roles: []auth.RoleRef{{Code: "sales"}, {Code: "manajer_penjualan"}},
	}
	if IsOwnerScoped(salesAndMgr) {
		t.Fatal("expected sales+manager actor NOT to be owner-scoped")
	}
}
