package accounting

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

func TestControlAccountTypes(t *testing.T) {
	blocked := []string{
		"receivable",
		"payable",
		"advance_customer",
		"advance_supplier",
		"stock",
		"stock_transit",
		"grni",
	}
	for _, typ := range blocked {
		if !IsControlAccountType(typ) {
			t.Errorf("expected %q to be a control account type", typ)
		}
	}

	allowed := []string{"cash", "bank", "revenue", "expense", "equity", "other"}
	for _, typ := range allowed {
		if IsControlAccountType(typ) {
			t.Errorf("expected %q NOT to be a control account type", typ)
		}
	}
}

func TestPartyRequiredAccountTypes(t *testing.T) {
	required := []string{"receivable", "payable", "advance_customer", "advance_supplier"}
	for _, typ := range required {
		if !IsPartyRequiredAccountType(typ) {
			t.Errorf("expected %q to require partyId", typ)
		}
	}
	optional := []string{"cash", "bank", "stock", "grni", "expense"}
	for _, typ := range optional {
		if IsPartyRequiredAccountType(typ) {
			t.Errorf("expected %q NOT to require partyId", typ)
		}
	}
}

func TestValidateJournalBalance(t *testing.T) {
	d100 := decimal.RequireFromString("100.00")
	d50 := decimal.RequireFromString("50.00")

	t.Run("balanced single branch", func(t *testing.T) {
		lines := []JournalLineInput{
			{AccountID: "a1", BranchID: "b1", Debit: d100, Credit: decimal.Zero},
			{AccountID: "a2", BranchID: "b1", Debit: decimal.Zero, Credit: d100},
		}
		if err := ValidateJournalBalance(lines); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("balanced multi branch", func(t *testing.T) {
		lines := []JournalLineInput{
			{AccountID: "a1", BranchID: "b1", Debit: d100, Credit: decimal.Zero},
			{AccountID: "a2", BranchID: "b1", Debit: decimal.Zero, Credit: d100},
			{AccountID: "a3", BranchID: "b2", Debit: d50, Credit: decimal.Zero},
			{AccountID: "a4", BranchID: "b2", Debit: decimal.Zero, Credit: d50},
		}
		if err := ValidateJournalBalance(lines); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("unbalanced total rejected INV-T01", func(t *testing.T) {
		lines := []JournalLineInput{
			{AccountID: "a1", BranchID: "b1", Debit: d100, Credit: decimal.Zero},
			{AccountID: "a2", BranchID: "b1", Debit: decimal.Zero, Credit: d50},
		}
		err := ValidateJournalBalance(lines)
		if err == nil || !strings.Contains(err.Error(), "INV-T01") {
			t.Fatalf("expected INV-T01 error, got: %v", err)
		}
	})

	t.Run("unbalanced per branch rejected INV-T13", func(t *testing.T) {
		lines := []JournalLineInput{
			{AccountID: "a1", BranchID: "b1", Debit: d100, Credit: decimal.Zero},
			{AccountID: "a2", BranchID: "b2", Debit: decimal.Zero, Credit: d100},
		}
		err := ValidateJournalBalance(lines)
		if err == nil || !strings.Contains(err.Error(), "INV-T13") {
			t.Fatalf("expected INV-T13 error, got: %v", err)
		}
	})

	t.Run("fewer than 2 lines rejected", func(t *testing.T) {
		lines := []JournalLineInput{
			{AccountID: "a1", BranchID: "b1", Debit: d100, Credit: decimal.Zero},
		}
		if err := ValidateJournalBalance(lines); err == nil {
			t.Fatal("expected error for single line")
		}
	})

	t.Run("both debit and credit positive rejected", func(t *testing.T) {
		lines := []JournalLineInput{
			{AccountID: "a1", BranchID: "b1", Debit: d100, Credit: d50},
			{AccountID: "a2", BranchID: "b1", Debit: decimal.Zero, Credit: d50},
		}
		if err := ValidateJournalBalance(lines); err == nil {
			t.Fatal("expected error when both debit and credit are positive")
		}
	})

	t.Run("missing branch rejected", func(t *testing.T) {
		lines := []JournalLineInput{
			{AccountID: "a1", BranchID: "", Debit: d100, Credit: decimal.Zero},
			{AccountID: "a2", BranchID: "b1", Debit: decimal.Zero, Credit: d100},
		}
		if err := ValidateJournalBalance(lines); err == nil {
			t.Fatal("expected error for missing branchId")
		}
	})
}

func TestReportToCSVNeutralization(t *testing.T) {
	rep := &ReportResponse{
		Columns: []ReportColumn{
			{Key: "memo", Label: "Keterangan"},
			{Key: "debit", Label: "Debit"},
		},
		Rows: []map[string]any{
			{"memo": "=SUM(A1:A2)", "debit": "100.00"},
			{"memo": "+cmd|' /C calc'!A0", "debit": "0.00"},
		},
	}
	data, err := reportToCSV(rep)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	out := string(data)
	if !strings.Contains(out, "'=SUM(A1:A2)") {
		t.Errorf("expected neutralized formula cell in CSV, got:\n%s", out)
	}
	if !strings.Contains(out, "'+cmd|' /C calc'!A0") {
		t.Errorf("expected neutralized + formula cell in CSV, got:\n%s", out)
	}
}

func TestReportToPrintHTMLEscaping(t *testing.T) {
	rep := &ReportResponse{
		Meta: ReportMeta{
			Title:       "Buku Besar <script>",
			CompanyName: "PT Test & Co",
		},
		Columns: []ReportColumn{
			{Key: "memo", Label: "Keterangan"},
		},
		Rows: []map[string]any{
			{"memo": `<img src=x onerror=alert(1)>`},
		},
	}
	out := string(reportToPrintHTML(rep))
	if strings.Contains(out, "<script>") {
		t.Error("expected title HTML to be escaped")
	}
	if strings.Contains(out, "<img src=x") {
		t.Error("expected row HTML to be escaped")
	}
	if !strings.Contains(out, "PT Test &amp; Co") {
		t.Error("expected company name HTML to be escaped")
	}
}
