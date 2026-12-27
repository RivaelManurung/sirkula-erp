package imports

import (
	"testing"

	"sirkula/api/internal/shared"
)

func TestRound2ImportKindsAndTemplates(t *testing.T) {
	kinds := ListImportKinds()
	if len(kinds) < 6 {
		t.Fatalf("expected at least 6 import kinds, got %d", len(kinds))
	}
	// XLSX template with selected columns
	fname, ct, data, err := GetTemplate(KindItems, "xlsx", []string{"sku", "name", "brand"})
	if err != nil {
		t.Fatalf("GetTemplate xlsx: %v", err)
	}
	if fname != "template_items.xlsx" {
		t.Fatalf("unexpected filename: %s", fname)
	}
	if ct != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
		t.Fatalf("unexpected content-type: %s", ct)
	}
	rows, err := shared.ParseXLSX(data)
	if err != nil {
		t.Fatalf("ParseXLSX template: %v", err)
	}
	if len(rows) != 2 || len(rows[0]) != 3 || rows[0][0] != "sku" || rows[0][2] != "brand" {
		t.Fatalf("unexpected template rows: %#v", rows)
	}
	// Unknown column rejected
	if _, _, _, err := GetTemplate(KindItems, "csv", []string{"sku", "nonexistent"}); err == nil {
		t.Fatalf("expected error for unknown template column")
	}
}

func TestRound2ValidateUpdateMode(t *testing.T) {
	// Update mode rejected for stock_opening
	if _, _, err := ValidateImportRecords(KindStockOpening, ModeUpdate, [][]string{
		{"branch_code", "doc_date"},
		{"JKT", "2026-01-01"},
	}); err == nil {
		t.Fatalf("expected error for update mode on stock_opening")
	}

	// Update mode requires natural key column in header
	if _, _, err := ValidateImportRecords(KindItems, ModeUpdate, [][]string{
		{"name", "brand"},
		{"Baru", "Merk"},
	}); err == nil {
		t.Fatalf("expected error when natural key sku is missing in update mode")
	}

	// Partial update with empty cell succeeds without error
	res, cols, err := ValidateImportRecords(KindItems, ModeUpdate, [][]string{
		{"sku", "name", "brand"},
		{"BRG-001", "Nama Baru", ""},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.ErrorRows != 0 || res.ValidRows != 1 {
		t.Fatalf("expected 1 valid row, 0 error rows; got valid=%d err=%d (%#v)", res.ValidRows, res.ErrorRows, res.Errors)
	}
	if len(cols) != 3 {
		t.Fatalf("expected 3 cols, got %#v", cols)
	}
}
