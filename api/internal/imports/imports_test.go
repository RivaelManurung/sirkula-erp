package imports

import (
	"bytes"
	"encoding/csv"
	"testing"
)

func TestGetTemplateCSV(t *testing.T) {
	kinds := []string{KindAccounts, KindItems, KindParties, KindStockOpening, KindFinanceOpening}
	for _, k := range kinds {
		name, data, err := GetTemplateCSV(k)
		if err != nil {
			t.Fatalf("GetTemplateCSV(%q) error: %v", k, err)
		}
		if name == "" || len(data) == 0 {
			t.Fatalf("GetTemplateCSV(%q) returned empty name or data", k)
		}
		recs, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
		if err != nil {
			t.Fatalf("GetTemplateCSV(%q) produced invalid CSV: %v", k, err)
		}
		if len(recs) < 2 {
			t.Fatalf("GetTemplateCSV(%q) expected header + sample row, got %d rows", k, len(recs))
		}
	}
	if _, _, err := GetTemplateCSV("unknown_kind"); err == nil {
		t.Fatal("expected error for unknown template kind")
	}
}

func TestValidateImportCSV(t *testing.T) {
	// Duplicate code + invalid root_type
	accountsCSV := []byte("code,name,root_type,account_type,is_group,parent_code,currency,cash_flow_category\n" +
		"1101,Kas Besar,asset,cash,false,,IDR,operating\n" +
		"1101,Kas Kecil,invalid,cash,false,,IDR,operating\n")
	res, err := ValidateImportCSV(KindAccounts, accountsCSV)
	if err != nil {
		t.Fatalf("ValidateImportCSV(accounts) error: %v", err)
	}
	if res.TotalRows != 2 || res.ValidRows != 1 || res.ErrorRows != 1 {
		t.Fatalf("unexpected counts: total=%d valid=%d err=%d", res.TotalRows, res.ValidRows, res.ErrorRows)
	}

	// Stock opening valid + invalid qty
	stockCSV := []byte("branch_code,doc_date,item_sku,warehouse_code,uom_code,qty,unit_cost\n" +
		"PST,2026-01-01,BRG-001,GDG-PST,PCS,10.000000,25000.000000\n" +
		"PST,2026-01-01,BRG-002,GDG-PST,PCS,0,15000.000000\n")
	resStock, err := ValidateImportCSV(KindStockOpening, stockCSV)
	if err != nil {
		t.Fatalf("ValidateImportCSV(stock_opening) error: %v", err)
	}
	if resStock.TotalRows != 2 || resStock.ValidRows != 1 || resStock.ErrorRows != 1 {
		t.Fatalf("unexpected stock counts: total=%d valid=%d err=%d", resStock.TotalRows, resStock.ValidRows, resStock.ErrorRows)
	}
}
