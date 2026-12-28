package auth

import (
	"strings"
	"testing"
)

func TestRegistryCompleteness(t *testing.T) {
	perms := AllPermissions()
	if len(perms) == 0 {
		t.Fatal("registry should not be empty")
	}
	seen := map[string]bool{}
	for _, p := range perms {
		if seen[p.Key] {
			t.Errorf("duplicate permission key in registry: %s", p.Key)
		}
		seen[p.Key] = true
		if strings.TrimSpace(p.Module) == "" || strings.TrimSpace(p.ModuleLabel) == "" {
			t.Errorf("permission %s missing module/moduleLabel", p.Key)
		}
		if strings.TrimSpace(p.Resource) == "" || strings.TrimSpace(p.ResourceLabel) == "" {
			t.Errorf("permission %s missing resource/resourceLabel", p.Key)
		}
		if strings.TrimSpace(p.Action) == "" || strings.TrimSpace(p.ActionLabel) == "" {
			t.Errorf("permission %s missing action/actionLabel", p.Key)
		}
		if strings.TrimSpace(p.Label) == "" {
			t.Errorf("permission %s missing Indonesian label", p.Key)
		}
		if strings.TrimSpace(p.Description) == "" {
			t.Errorf("permission %s missing Indonesian description", p.Key)
		}
	}

	for _, r := range DefaultRoles {
		for res, codes := range r.Permissions {
			for _, act := range ExpandPermissionCodes(codes) {
				key := res + ":" + act
				if !IsKnownPermission(key) {
					t.Errorf("default role %s references unregistered permission %s", r.Code, key)
				}
			}
		}
	}

	for _, pair := range RiskyPermissionPairs {
		left := pair.Left.Resource + ":" + pair.Left.Action
		right := pair.Right.Resource + ":" + pair.Right.Action
		if !IsKnownPermission(left) {
			t.Errorf("risky pair %s references unregistered left permission %s", pair.ID, left)
		}
		if !IsKnownPermission(right) {
			t.Errorf("risky pair %s references unregistered right permission %s", pair.ID, right)
		}
	}
}

func TestRegistryDynamicFeatureRegistration(t *testing.T) {
	const testKey = "sample_feature:simulate"
	t.Cleanup(func() { UnregisterPermission(testKey) })

	RegisterPermission(PermissionDef{
		Key:           testKey,
		Module:        "sales",
		ModuleLabel:   "Penjualan",
		Resource:      "sample_feature",
		ResourceLabel: "Fitur contoh",
		Action:        "simulate",
		ActionLabel:   "Menyimulasikan",
		Label:         "Menyimulasikan fitur contoh penjualan",
		Description:   "Izin contoh untuk membuktikan penambahan fitur cukup lewat registri.",
		Sensitive:     false,
	})

	if !IsKnownPermission(testKey) {
		t.Fatalf("expected %s to be registered", testKey)
	}
	mods, flat := SearchRegistry("fitur contoh penjualan", "sales")
	if len(flat) != 1 || flat[0].Key != testKey {
		t.Fatalf("expected search to return %s, got %+v", testKey, flat)
	}
	if len(mods) != 1 || mods[0].Key != "sales" {
		t.Fatalf("expected grouped module sales, got %+v", mods)
	}
}

func TestPermissionConstraintsAndRestrict(t *testing.T) {
	if _, err := (PermissionConstraint{MaxAmount: strPtr("-100")}).Normalize(); err == nil {
		t.Error("expected negative maxAmount to be rejected")
	}
	if _, err := (PermissionConstraint{MaxAmount: strPtr("abc")}).Normalize(); err == nil {
		t.Error("expected non-decimal maxAmount to be rejected")
	}
	c1, err := (PermissionConstraint{BranchIDs: []string{"b-sby", "b-jkt", "b-jkt"}, MaxAmount: strPtr("10000000"), OwnOnly: true, HideCost: true}).Normalize()
	if err != nil {
		t.Fatalf("normalize c1: %v", err)
	}
	if *c1.MaxAmount != "10000000.00" {
		t.Fatalf("expected formatted decimal 10000000.00, got %s", *c1.MaxAmount)
	}
	if len(c1.BranchIDs) != 2 || c1.BranchIDs[0] != "b-jkt" {
		t.Fatalf("expected sorted deduped branchIDs, got %v", c1.BranchIDs)
	}

	c2 := PermissionConstraint{BranchIDs: []string{"b-bdg"}, MaxAmount: strPtr("25000000.50"), OwnOnly: false, HideCost: true}
	merged := CombineConstraints([]PermissionConstraint{c1, c2})
	if len(merged.BranchIDs) != 3 {
		t.Fatalf("expected union of 3 branches, got %v", merged.BranchIDs)
	}
	if merged.MaxAmount == nil || *merged.MaxAmount != "25000000.50" {
		t.Fatalf("expected highest maxAmount 25000000.50, got %v", merged.MaxAmount)
	}
	if merged.OwnOnly {
		t.Error("expected OwnOnly=false when one grant is unrestricted")
	}
	if !merged.HideCost {
		t.Error("expected HideCost=true when all grants hide cost")
	}

	// Default deny & AuthorizeWithContext
	actor := &Actor{
		ID:          "u-1",
		Active:      true,
		Permissions: []string{"purchase_orders:approve"},
		PermissionConstraints: map[string]PermissionConstraint{
			"purchase_orders:approve": {
				BranchIDs: []string{"b-jkt"},
				MaxAmount: strPtr("10000000.00"),
				OwnOnly:   true,
				HideCost:  true,
			},
		},
		Branches:  []BranchRef{{ID: "b-jkt", Code: "JKT", Name: "Cabang Jakarta"}, {ID: "b-sby", Code: "SBY", Name: "Cabang Surabaya"}},
		BranchIDs: []string{"b-jkt", "b-sby"},
		permSet:   map[string]bool{"purchase_orders:approve": true},
		branchSet: map[string]bool{"b-jkt": true, "b-sby": true},
	}

	if err := AuthorizeWithContext(actor, "unknown:perm", AuthContext{}); err == nil {
		t.Error("expected default deny for unknown permission")
	}
	if err := AuthorizeWithContext(actor, "purchase_orders:approve", AuthContext{BranchID: "b-jkt", Amount: "10000000.00", OwnerUserID: "u-1"}); err != nil {
		t.Errorf("expected allowed at exact limit: %v", err)
	}
	if err := AuthorizeWithContext(actor, "purchase_orders:approve", AuthContext{BranchID: "b-jkt", Amount: "10000000.01", OwnerUserID: "u-1"}); err == nil {
		t.Error("expected denied above maxAmount")
	}
	if err := AuthorizeWithContext(actor, "purchase_orders:approve", AuthContext{BranchID: "b-sby", Amount: "1000", OwnerUserID: "u-1"}); err == nil {
		t.Error("expected denied for branch outside constraint")
	}
	if err := AuthorizeWithContext(actor, "purchase_orders:approve", AuthContext{BranchID: "b-jkt", Amount: "1000", OwnerUserID: "u-2"}); err == nil {
		t.Error("expected denied for ownOnly violation")
	}
	if !actor.ShouldHideCost("purchase_orders:approve") {
		t.Error("expected ShouldHideCost to return true")
	}

	// API token Restrict must always be an intersection, never wider.
	narrowed := actor.Restrict([]string{"purchase_orders:approve", "admin_settings:create"}, []string{"b-sby"})
	if narrowed.HasPermission("admin_settings:create") {
		t.Error("Restrict must never add permissions actor does not hold")
	}
	if narrowed.HasPermission("purchase_orders:approve") {
		t.Error("Restrict with non-overlapping branch must drop constrained permission")
	}

	validNarrow := actor.Restrict([]string{"purchase_orders:approve"}, []string{"b-jkt"})
	if !validNarrow.HasPermission("purchase_orders:approve") {
		t.Error("expected overlapping branch to retain permission")
	}
	if got := validNarrow.PermissionConstraints["purchase_orders:approve"].MaxAmount; got == nil || *got != "10000000.00" {
		t.Errorf("expected maxAmount preserved after Restrict, got %v", got)
	}

	// Readable Indonesian summary
	def, _ := LookupPermission("purchase_orders:approve")
	summary := DescribeGrantID(def, actor.PermissionConstraints["purchase_orders:approve"], map[string]string{"b-jkt": "Cabang Jakarta"})
	want := "Menyetujui permintaan & PO sampai Rp 10.000.000 di cabang Cabang Jakarta (hanya data sendiri, tanpa harga modal)"
	if summary != want {
		t.Errorf("summary mismatch:\n got: %s\nwant: %s", summary, want)
	}
}

func strPtr(s string) *string { return &s }
