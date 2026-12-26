package master

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestComputeTaxAmount(t *testing.T) {
	t.Run("exclusive 11/12 12% exact", func(t *testing.T) {
		base := decimal.RequireFromString("1000000.00")
		rate := decimal.RequireFromString("12")
		res := ComputeTaxAmount(base, rate, 11, 12, "taxable", false)

		if res.BaseAmount != "1000000.00" {
			t.Fatalf("expected BaseAmount=1000000.00, got %s", res.BaseAmount)
		}
		if res.DPPAmount != "916666.67" {
			t.Fatalf("expected DPPAmount=916666.67, got %s", res.DPPAmount)
		}
		if res.TaxAmount != "110000.00" {
			t.Fatalf("expected TaxAmount=110000.00, got %s", res.TaxAmount)
		}
		if res.TotalAmount != "1110000.00" {
			t.Fatalf("expected TotalAmount=1110000.00, got %s", res.TotalAmount)
		}
	})

	t.Run("inclusive 11/12 12%", func(t *testing.T) {
		total := decimal.RequireFromString("1110000.00")
		rate := decimal.RequireFromString("12")
		res := ComputeTaxAmount(total, rate, 11, 12, "taxable", true)

		if res.BaseAmount != "1000000.00" {
			t.Fatalf("expected BaseAmount=1000000.00, got %s", res.BaseAmount)
		}
		if res.DPPAmount != "916666.67" {
			t.Fatalf("expected DPPAmount=916666.67, got %s", res.DPPAmount)
		}
		if res.TaxAmount != "110000.00" {
			t.Fatalf("expected TaxAmount=110000.00, got %s", res.TaxAmount)
		}
		if res.TotalAmount != "1110000.00" {
			t.Fatalf("expected TotalAmount=1110000.00, got %s", res.TotalAmount)
		}
	})

	t.Run("exempt zero tax", func(t *testing.T) {
		base := decimal.RequireFromString("500000.00")
		rate := decimal.RequireFromString("12")
		for _, treatment := range []string{"zero_rated", "exempt", "non_object"} {
			res := ComputeTaxAmount(base, rate, 11, 12, treatment, false)
			if res.TaxAmount != "0.00" {
				t.Fatalf("treatment %s: expected TaxAmount=0.00, got %s", treatment, res.TaxAmount)
			}
			if res.TotalAmount != "500000.00" {
				t.Fatalf("treatment %s: expected TotalAmount=500000.00, got %s", treatment, res.TotalAmount)
			}
		}
	})
}

func TestPaymentTermValidationAndSchedule(t *testing.T) {
	t.Run("rejects portion sum != 100", func(t *testing.T) {
		_, err := ValidatePaymentTermLines([]PaymentTermLineInput{
			{PortionPercent: "40", Days: 0, Base: "invoice_date"},
			{PortionPercent: "50", Days: 30, Base: "invoice_date"},
		})
		if err == nil {
			t.Fatal("expected error for sum 90%, got nil")
		}
	})

	t.Run("accepts 100% and generates balanced schedule with remainder on last line", func(t *testing.T) {
		norm, err := ValidatePaymentTermLines([]PaymentTermLineInput{
			{PortionPercent: "33.3333", Days: 0, Base: "invoice_date"},
			{PortionPercent: "33.3333", Days: 30, Base: "invoice_date"},
			{PortionPercent: "33.3334", Days: 0, Base: "end_of_month"},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		lines := make([]PaymentTermLine, len(norm))
		for i, n := range norm {
			lines[i] = PaymentTermLine{
				LineNo:         n.LineNo,
				PortionPercent: n.Portion.StringFixed(4),
				Days:           n.Days,
				Base:           n.Base,
			}
		}
		invDate := time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC)
		total := decimal.RequireFromString("100000.00")
		sched, err := BuildPaymentSchedule(lines, invDate, total)
		if err != nil {
			t.Fatalf("unexpected error building schedule: %v", err)
		}
		if len(sched) != 3 {
			t.Fatalf("expected 3 schedule lines, got %d", len(sched))
		}
		if sched[0].DueDate != "2026-02-10" || sched[1].DueDate != "2026-03-12" || sched[2].DueDate != "2026-02-28" {
			t.Fatalf("unexpected due dates: %+v", sched)
		}
		sum := decimal.Zero
		for _, s := range sched {
			sum = sum.Add(decimal.RequireFromString(s.Amount))
		}
		if !sum.Equal(total) {
			t.Fatalf("schedule sum %s != total %s", sum.StringFixed(2), total.StringFixed(2))
		}
	})
}

func TestBuildAccountTree(t *testing.T) {
	parentA := "acc-1"
	parentB := "acc-1-1"
	accounts := []Account{
		{ID: "acc-1-2", ParentID: &parentB, Code: "1-1200", Name: "Bank", RootType: "asset"},
		{ID: "acc-1", Code: "1", Name: "Aset", RootType: "asset", IsGroup: true},
		{ID: "acc-1-1", ParentID: &parentA, Code: "1-1000", Name: "Aset Lancar", RootType: "asset", IsGroup: true},
		{ID: "acc-1-1-1", ParentID: &parentB, Code: "1-1100", Name: "Kas", RootType: "asset"},
	}

	tree := BuildAccountTree(accounts)
	if len(tree) != 1 {
		t.Fatalf("expected 1 root, got %d", len(tree))
	}
	if tree[0].Code != "1" {
		t.Fatalf("expected root code 1, got %s", tree[0].Code)
	}
	if len(tree[0].Children) != 1 || tree[0].Children[0].Code != "1-1000" {
		t.Fatalf("unexpected level-1 children: %+v", tree[0].Children)
	}
	leaves := tree[0].Children[0].Children
	if len(leaves) != 2 || leaves[0].Code != "1-1100" || leaves[1].Code != "1-1200" {
		t.Fatalf("expected sorted leaves [1-1100, 1-1200], got %+v", leaves)
	}

	tpl := DefaultCOATemplate()
	if tpl.Verified {
		t.Fatal("default COA template must be verified=false")
	}
	if len(tpl.Accounts) == 0 {
		t.Fatal("default COA template must not be empty")
	}
}
