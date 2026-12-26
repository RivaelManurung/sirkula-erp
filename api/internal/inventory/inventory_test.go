package inventory

import (
	"testing"

	"github.com/shopspring/decimal"
)

func d(s string) decimal.Decimal {
	v, err := decimal.NewFromString(s)
	if err != nil {
		panic(err)
	}
	return v
}

// AC-02: 8@10 + 4@16 - 10 => avg 12, out 120, remaining 2@24.
func TestMovingAverage_AC02(t *testing.T) {
	vd1, q1, v1, err := ComputeMovingAverageIn(decimal.Zero, decimal.Zero, d("8"), d("10"), false)
	if err != nil {
		t.Fatalf("unexpected error on step 1: %v", err)
	}
	if !vd1.Equal(d("80")) || !q1.Equal(d("8")) || !v1.Equal(d("80")) {
		t.Fatalf("step 1 mismatch: vd=%s q=%s v=%s", vd1, q1, v1)
	}

	vd2, q2, v2, err := ComputeMovingAverageIn(q1, v1, d("4"), d("16"), false)
	if err != nil {
		t.Fatalf("unexpected error on step 2: %v", err)
	}
	if !vd2.Equal(d("64")) || !q2.Equal(d("12")) || !v2.Equal(d("144")) {
		t.Fatalf("step 2 mismatch: vd=%s q=%s v=%s", vd2, q2, v2)
	}

	avgOut, vd3, q3, v3, err := ComputeMovingAverageOut(q2, v2, d("10"))
	if err != nil {
		t.Fatalf("unexpected error on step 3: %v", err)
	}
	if !avgOut.Equal(d("12")) {
		t.Fatalf("expected avgOut=12, got %s", avgOut)
	}
	if !vd3.Equal(d("-120")) {
		t.Fatalf("expected valueDelta=-120, got %s", vd3)
	}
	if !q3.Equal(d("2")) || !v3.Equal(d("24")) {
		t.Fatalf("expected rem 2@24, got %s@%s", q3, v3)
	}
}

// AC-33: sum of allocations must equal line base qty.
func TestValidateAllocationSum_AC33(t *testing.T) {
	if err := ValidateAllocationSum(d("10"), []StockAllocation{
		{BaseQty: d("6")},
		{BaseQty: d("4")},
	}); err != nil {
		t.Fatalf("expected valid allocation sum, got %v", err)
	}

	if err := ValidateAllocationSum(d("10"), []StockAllocation{
		{BaseQty: d("6")},
		{BaseQty: d("3")},
	}); err == nil {
		t.Fatal("expected error for mismatched allocation sum, got nil")
	}

	if err := ValidateAllocationSum(d("10"), nil); err == nil {
		t.Fatal("expected error for empty allocations, got nil")
	}

	if err := ValidateAllocationSum(d("10"), []StockAllocation{
		{BaseQty: d("10")},
		{BaseQty: d("0")},
	}); err == nil {
		t.Fatal("expected error for zero allocation qty, got nil")
	}
}

// AC-35: when qty reaches 0, drain entire remaining value so value is strictly 0.
func TestZeroQtyValueDrain_AC35(t *testing.T) {
	// Simulate 3 units with remaining value 10.00 (unit cost 3.333333... does not multiply back evenly).
	unitCost, valueDelta, newQty, newVal, err := ComputeMovingAverageOut(d("3"), d("10.00"), d("3"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !newQty.IsZero() {
		t.Fatalf("expected newQty=0, got %s", newQty)
	}
	if !newVal.IsZero() {
		t.Fatalf("expected newVal=0, got %s", newVal)
	}
	if !valueDelta.Equal(d("-10.00")) {
		t.Fatalf("expected valueDelta=-10.00 (full drain), got %s", valueDelta)
	}
	if !unitCost.Equal(d("3.333333")) {
		t.Fatalf("expected unitCost=3.333333, got %s", unitCost)
	}
}

// BR-21: zero incoming cost rejected unless is_bonus_sample=true.
func TestIncomingZeroCost_BR21(t *testing.T) {
	if _, _, _, err := ComputeMovingAverageIn(decimal.Zero, decimal.Zero, d("5"), decimal.Zero, false); err == nil {
		t.Fatal("expected error for zero incoming cost when isBonusSample=false")
	}
	vd, q, v, err := ComputeMovingAverageIn(d("5"), d("100"), d("5"), decimal.Zero, true)
	if err != nil {
		t.Fatalf("expected bonus/sample zero cost to succeed, got %v", err)
	}
	if !vd.IsZero() || !q.Equal(d("10")) || !v.Equal(d("100")) {
		t.Fatalf("unexpected bonus/sample result: vd=%s q=%s v=%s", vd, q, v)
	}
}

// BR-01: negative stock rejected.
func TestNegativeStock_BR01(t *testing.T) {
	if _, _, _, _, err := ComputeMovingAverageOut(d("2"), d("20"), d("3")); err == nil {
		t.Fatal("expected error when outgoing qty exceeds balance")
	}
}
