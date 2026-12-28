package purchasing

import (
	"encoding/json"
	"testing"

	"sirkula/api/internal/auth"
)

func TestPurchaseOrderRedactsNestedApprovalAmount(t *testing.T) {
	for _, hidden := range []bool{true, false} {
		actor := &auth.Actor{PermissionConstraints: map[string]auth.PermissionConstraint{
			"purchase_orders:view": {HideCost: hidden},
		}}
		po := PurchaseOrder{
			BranchID: "north", GrandTotal: "288.00",
			Approval: &approvalInfo{DocType: "purchase_order", Amount: "288.00"},
		}
		scrubPOCost(actor, &po)
		data, err := json.Marshal(po)
		if err != nil {
			t.Fatal(err)
		}
		var fields struct {
			GrandTotal *string `json:"grandTotal"`
			Approval   struct {
				Amount *string `json:"amount"`
			} `json:"approval"`
		}
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		if (fields.GrandTotal == nil) != hidden || (fields.Approval.Amount == nil) != hidden {
			t.Errorf("hideCost=%v: purchase total and approval amount must follow the same policy", hidden)
		}
	}
}
