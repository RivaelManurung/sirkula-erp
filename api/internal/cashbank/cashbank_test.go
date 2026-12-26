package cashbank

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

func TestValidateExpenseClaimInput(t *testing.T) {
	t.Run("petty_cash_count requires fund and countedAmount", func(t *testing.T) {
		_, _, _, _, _, err := validateExpenseClaimInput(ExpenseClaimInput{
			Kind:        "petty_cash_count",
			BranchID:    "br1",
			PostingDate: "2026-12-26",
			FundID:      "",
		})
		if err == nil {
			t.Fatal("expected error for missing fundId")
		}

		_, _, _, counted, _, err := validateExpenseClaimInput(ExpenseClaimInput{
			Kind:          "petty_cash_count",
			BranchID:      "br1",
			PostingDate:   "2026-12-26",
			FundID:        "pcf1",
			CountedAmount: "450000.00",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if counted == nil || !counted.Equal(decimal.RequireFromString("450000.00")) {
			t.Fatalf("unexpected counted amount: %v", counted)
		}
	})

	t.Run("expense sums lines and tax strictly without float", func(t *testing.T) {
		tot, tax, grand, _, lines, err := validateExpenseClaimInput(ExpenseClaimInput{
			Kind:        "expense",
			BranchID:    "br1",
			PostingDate: "2026-12-26",
			Lines: []ExpenseClaimLineInput{
				{ExpenseAccountID: "acc1", Description: "ATK", Amount: "100000.10", TaxAmount: "11000.01"},
				{ExpenseAccountID: "acc2", Description: "Transport", Amount: "50000.20", TaxAmount: "0.00"},
			},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(lines) != 2 {
			t.Fatalf("expected 2 lines, got %d", len(lines))
		}
		if tot.StringFixed(2) != "150000.30" {
			t.Errorf("expected total 150000.30, got %s", tot.StringFixed(2))
		}
		if tax.StringFixed(2) != "11000.01" {
			t.Errorf("expected tax 11000.01, got %s", tax.StringFixed(2))
		}
		if grand.StringFixed(2) != "161000.31" {
			t.Errorf("expected grand 161000.31, got %s", grand.StringFixed(2))
		}
	})

	t.Run("rejects invalid kind", func(t *testing.T) {
		_, _, _, _, _, err := validateExpenseClaimInput(ExpenseClaimInput{
			Kind:        "unknown",
			BranchID:    "br1",
			PostingDate: "2026-12-26",
		})
		if err == nil {
			t.Fatal("expected error for invalid kind")
		}
	})
}

func TestParseStatementLineAndHash(t *testing.T) {
	d, c, s, rb, lh, err := parseStatementLine(BankStatementLineInput{
		TxDate:         "2026-12-01",
		Description:    "Transfer Masuk",
		Reference:      "REF01",
		Credit:         "1000000.00",
		RunningBalance: "5000000.00",
	}, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !d.IsZero() || c.StringFixed(2) != "1000000.00" || s.StringFixed(2) != "1000000.00" {
		t.Fatalf("unexpected amounts: d=%s c=%s s=%s", d, c, s)
	}
	if rb == nil || *rb != "5000000.00" {
		t.Fatalf("unexpected running balance: %v", rb)
	}
	if lh == "" {
		t.Fatal("expected non-empty line hash")
	}

	d2, c2, s2, _, _, err := parseStatementLine(BankStatementLineInput{
		TxDate:      "2026-12-02",
		Description: "Biaya Admin",
		Amount:      "25000.00",
		Direction:   "out",
	}, 2)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d2.StringFixed(2) != "25000.00" || !c2.IsZero() || s2.StringFixed(2) != "-25000.00" {
		t.Fatalf("unexpected out amounts: d=%s c=%s s=%s", d2, c2, s2)
	}

	in := BankStatementInput{
		BankAccountID:  "ba1",
		PeriodStart:    "2026-12-01",
		PeriodEnd:      "2026-12-31",
		OpeningBalance: "0.00",
		ClosingBalance: "1000.00",
		Lines:          []BankStatementLineInput{{TxDate: "2026-12-01", Credit: "1000.00"}},
	}
	if computeContentHash(in) != computeContentHash(in) {
		t.Fatal("expected deterministic content hash")
	}
}

func TestValidatePaymentBatchInput(t *testing.T) {
	total, items, err := validatePaymentBatchInput(PaymentBatchInput{
		BranchID:      "br1",
		BankAccountID: "ba1",
		PaymentDate:   "2026-12-26",
		Items: []PaymentBatchItemInput{
			{BillID: "vb1", VendorID: "p1", Amount: "100000.00"},
			{BillID: "vb2", VendorID: "p2", Amount: "250000.50"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(items) != 2 || total.StringFixed(2) != "350000.50" {
		t.Fatalf("unexpected batch total %s items %d", total.StringFixed(2), len(items))
	}

	_, _, err = validatePaymentBatchInput(PaymentBatchInput{
		BranchID:      "br1",
		BankAccountID: "ba1",
		PaymentDate:   "2026-12-26",
		Items: []PaymentBatchItemInput{
			{BillID: "vb1", VendorID: "p1", Amount: "100.00"},
			{BillID: "vb1", VendorID: "p1", Amount: "200.00"},
		},
	})
	if err == nil {
		t.Fatal("expected error for duplicate billId")
	}
}

func TestReportCSVAndHTMLSafety(t *testing.T) {
	bs := &BalanceSheetReport{
		AsOf:                 "2026-12-31",
		Assets:               []FinancialLine{{AccountCode: "1101", AccountName: "=CMD()", Amount: "1000.00"}},
		Liabilities:          []FinancialLine{},
		Equity:               []FinancialLine{},
		CurrentYearNetIncome: "1000.00",
		TotalAssets:          "1000.00",
		TotalLiabAndEquity:   "1000.00",
		Balanced:             true,
	}
	csvBytes, err := BalanceSheetToCSV(bs)
	if err != nil {
		t.Fatalf("unexpected csv error: %v", err)
	}
	if !strings.Contains(string(csvBytes), "'=CMD()") {
		t.Errorf("expected formula injection neutralization, got:\n%s", string(csvBytes))
	}

	is := &IncomeStatementReport{
		From:         "2026-01-01",
		To:           "2026-12-31",
		Revenue:      []FinancialLine{{AccountCode: "4101", AccountName: "<script>alert(1)</script>", Amount: "500.00"}},
		Expense:      []FinancialLine{},
		TotalRevenue: "500.00",
		TotalExpense: "0.00",
		NetIncome:    "500.00",
	}
	htmlBytes := IncomeStatementToHTML(is, "PT Test & Co")
	out := string(htmlBytes)
	if strings.Contains(out, "<script>") {
		t.Error("expected HTML escaping on account name")
	}
	if !strings.Contains(out, "PT Test &amp; Co") {
		t.Error("expected HTML escaping on company name")
	}
	if !strings.Contains(out, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Error("expected escaped script tag")
	}

	cf := &CashFlowReport{
		From:        "2026-01-01",
		To:          "2026-12-31",
		Operating:   []CashFlowLine{{AccountCode: "4101", AccountName: "+SUM(1,2)", Amount: "500.00"}},
		OpeningCash: "0.00",
		ClosingCash: "500.00",
		Note:        "V-02",
	}
	cfCSV, err := CashFlowToCSV(cf)
	if err != nil {
		t.Fatalf("unexpected cf csv error: %v", err)
	}
	if !strings.Contains(string(cfCSV), "'+SUM(1,2)") {
		t.Errorf("expected formula injection neutralization in cash flow CSV, got:\n%s", string(cfCSV))
	}
}
