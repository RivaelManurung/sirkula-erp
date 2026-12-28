package auth

import "testing"

func TestConstrainedAuthorizationRequiresContext(t *testing.T) {
	limit := "100.00"
	actor := &Actor{
		ID: "employee", Active: true,
		permSet:   map[string]bool{"purchase_orders:approve": true, "sales_orders:view": true},
		branchSet: map[string]bool{"north": true},
		PermissionConstraints: map[string]PermissionConstraint{
			"purchase_orders:approve": {MaxAmount: &limit, BranchIDs: []string{"north"}},
			"sales_orders:view":       {OwnOnly: true},
		},
	}
	for _, tc := range []struct {
		name, permission string
		context          AuthContext
	}{
		{"approval amount", "purchase_orders:approve", AuthContext{BranchID: "north"}},
		{"approval branch", "purchase_orders:approve", AuthContext{Amount: "75"}},
		{"record owner", "sales_orders:view", AuthContext{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := AuthorizeWithContext(actor, tc.permission, tc.context); err == nil {
				t.Fatal("authorization requires the constrained attribute")
			}
		})
	}
	if err := AuthorizeWithContext(actor, "purchase_orders:approve", AuthContext{BranchID: "north", Amount: "100"}); err != nil {
		t.Fatal(err)
	}
	if err := AuthorizeWithContext(actor, "sales_orders:view", AuthContext{OwnerUserID: actor.ID}); err != nil {
		t.Fatal(err)
	}
}

func TestCostPermissionRequiresVisibleCosts(t *testing.T) {
	actor := &Actor{
		Active:                true,
		permSet:               map[string]bool{"costing:view": true, "inventory:view": true},
		PermissionConstraints: map[string]PermissionConstraint{"costing:view": {HideCost: true}},
	}
	if err := Authorize(actor, "costing:view", ""); err == nil {
		t.Fatal("cost-only actions require visible costs")
	}
	if err := AuthorizeAny(actor, []string{"costing:view"}, ""); err == nil {
		t.Fatal("alternative authorization requires visible costs")
	}
	if err := AuthorizeAny(actor, []string{"costing:view", "inventory:view"}, ""); err != nil {
		t.Fatal(err)
	}
	if scoped := actor.Restrict([]string{"inventory:view"}, nil); !scoped.ShouldHideCost("inventory:view") {
		t.Fatal("a narrower actor must preserve inherited cost redaction")
	}
}

func TestApprovalLimitUsesGrantForRequestedBranch(t *testing.T) {
	const permission = "purchase_orders:approve"
	lower, higher := "100", "500"
	grants := []PermissionConstraint{
		{BranchIDs: []string{"north"}, MaxAmount: &lower},
		{BranchIDs: []string{"south"}, MaxAmount: &higher},
	}
	actor := &Actor{
		Active:                true,
		permSet:               map[string]bool{permission: true},
		branchSet:             map[string]bool{"north": true, "south": true},
		Branches:              []BranchRef{{ID: "north"}, {ID: "south"}},
		constraintGrants:      map[string][]PermissionConstraint{permission: grants},
		PermissionConstraints: map[string]PermissionConstraint{permission: CombineConstraints(grants)},
	}
	for _, candidate := range []*Actor{actor, actor.Restrict([]string{permission}, []string{"north", "south"})} {
		if err := AuthorizeWithContext(candidate, permission, AuthContext{BranchID: "north", Amount: "300"}); err == nil {
			t.Error("the north grant has a limit of 100")
		}
		if err := AuthorizeWithContext(candidate, permission, AuthContext{BranchID: "south", Amount: "300"}); err != nil {
			t.Error(err)
		}
	}
}

func TestCostRedactionAcrossBranchGrants(t *testing.T) {
	const permission = "purchase_orders:view"
	grants := []PermissionConstraint{
		{BranchIDs: []string{"north"}, HideCost: true},
		{BranchIDs: []string{"south"}},
	}
	actor := &Actor{
		Active:                true,
		permSet:               map[string]bool{permission: true},
		branchSet:             map[string]bool{"north": true, "south": true},
		BranchIDs:             []string{"north", "south"},
		Branches:              []BranchRef{{ID: "north"}, {ID: "south"}},
		constraintGrants:      map[string][]PermissionConstraint{permission: grants},
		PermissionConstraints: map[string]PermissionConstraint{permission: CombineConstraints(grants)},
	}
	if !actor.ShouldHideCost(permission) {
		t.Error("a response spanning branches must preserve cost redaction in the north")
	}
	if !actor.Restrict([]string{"inventory:export"}, []string{"north"}).ShouldHideCost(permission) {
		t.Error("scope narrowing must preserve source cost redaction")
	}
}
