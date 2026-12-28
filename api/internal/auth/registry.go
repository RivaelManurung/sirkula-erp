package auth

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/shopspring/decimal"

	"sirkula/api/internal/shared"
)

// ActionDef describes a permission action with a human-readable Indonesian label.
type ActionDef struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// Default action labels used across modules. Custom actions can register their own label.
var ActionLabels = map[string]string{
	ActionView:       "Melihat",
	ActionCreate:     "Membuat & mengubah",
	ActionPost:       "Memposting",
	ActionApprove:    "Menyetujui",
	ActionCancel:     "Membatalkan",
	ActionExport:     "Mengekspor",
	"update":         "Memperbarui",
	"delete":         "Menghapus",
	"override_price": "Mengubah harga di luar standar",
	"backup_worker":  "Menjalankan pencadangan otomatis",
}

// Standard action definitions exposed by the registry endpoint.
var AllActionDefs = []ActionDef{
	{Key: ActionView, Label: ActionLabels[ActionView]},
	{Key: ActionCreate, Label: ActionLabels[ActionCreate]},
	{Key: ActionPost, Label: ActionLabels[ActionPost]},
	{Key: ActionApprove, Label: ActionLabels[ActionApprove]},
	{Key: ActionCancel, Label: ActionLabels[ActionCancel]},
	{Key: ActionExport, Label: ActionLabels[ActionExport]},
	{Key: "update", Label: ActionLabels["update"]},
	{Key: "delete", Label: ActionLabels["delete"]},
	{Key: "override_price", Label: ActionLabels["override_price"]},
	{Key: "backup_worker", Label: ActionLabels["backup_worker"]},
}

// Constraint capability constants for a permission definition.
const (
	ConstraintBranches  = "branchIds"
	ConstraintMaxAmount = "maxAmount"
	ConstraintOwnOnly   = "ownOnly"
	ConstraintHideCost  = "hideCost"
)

// PermissionDef is the single source of truth for a feature permission in the registry.
type PermissionDef struct {
	Key                 string   `json:"key"`
	Module              string   `json:"module"`
	ModuleLabel         string   `json:"moduleLabel"`
	Resource            string   `json:"resource"`
	ResourceLabel       string   `json:"resourceLabel"`
	Action              string   `json:"action"`
	ActionLabel         string   `json:"actionLabel"`
	Label               string   `json:"label"`
	Description         string   `json:"description"`
	Sensitive           bool     `json:"sensitive"`
	SupportsConstraints []string `json:"supportsConstraints,omitempty"`
}

// RegistryResourceGroup groups permissions under a resource inside a module.
type RegistryResourceGroup struct {
	Key         string          `json:"key"`
	Label       string          `json:"label"`
	Permissions []PermissionDef `json:"permissions"`
}

// RegistryModuleGroup groups resources under a module.
type RegistryModuleGroup struct {
	Key       string                  `json:"key"`
	Label     string                  `json:"label"`
	Resources []RegistryResourceGroup `json:"resources"`
}

// PermissionConstraint narrows a single permission grant without float math.
type PermissionConstraint struct {
	BranchIDs []string `json:"branchIds,omitempty"`
	MaxAmount *string  `json:"maxAmount,omitempty"`
	OwnOnly   bool     `json:"ownOnly,omitempty"`
	HideCost  bool     `json:"hideCost,omitempty"`
}

// IsEmpty returns true when no constraint restricts the permission grant.
func (c PermissionConstraint) IsEmpty() bool {
	return len(c.BranchIDs) == 0 && (c.MaxAmount == nil || strings.TrimSpace(*c.MaxAmount) == "") && !c.OwnOnly && !c.HideCost
}

// SupportsConstraint reports whether def declares constraint key in SupportsConstraints.
func (def PermissionDef) SupportsConstraint(name string) bool {
	return slices.Contains(def.SupportsConstraints, name)
}

// ValidateConstraintSupported rejects any non-empty constraint field not declared in def.SupportsConstraints.
func ValidateConstraintSupported(def PermissionDef, c PermissionConstraint) error {
	if len(c.BranchIDs) > 0 && !def.SupportsConstraint(ConstraintBranches) {
		return fmt.Errorf("batasan branchIds tidak didukung pada izin %s", def.Key)
	}
	if c.MaxAmount != nil && strings.TrimSpace(*c.MaxAmount) != "" && !def.SupportsConstraint(ConstraintMaxAmount) {
		return fmt.Errorf("batasan maxAmount tidak didukung pada izin %s", def.Key)
	}
	if c.OwnOnly && !def.SupportsConstraint(ConstraintOwnOnly) {
		return fmt.Errorf("batasan ownOnly tidak didukung pada izin %s", def.Key)
	}
	if c.HideCost && !def.SupportsConstraint(ConstraintHideCost) {
		return fmt.Errorf("batasan hideCost tidak didukung pada izin %s", def.Key)
	}
	return nil
}

// Clone returns a deep copy of the constraint.
func (c PermissionConstraint) Clone() PermissionConstraint {
	out := PermissionConstraint{
		OwnOnly:  c.OwnOnly,
		HideCost: c.HideCost,
	}
	if len(c.BranchIDs) > 0 {
		out.BranchIDs = slices.Clone(c.BranchIDs)
	}
	if c.MaxAmount != nil && strings.TrimSpace(*c.MaxAmount) != "" {
		v := strings.TrimSpace(*c.MaxAmount)
		out.MaxAmount = &v
	}
	return out
}

// Normalize validates decimal maxAmount and deduplicates/sorts branchIds.
func (c PermissionConstraint) Normalize() (PermissionConstraint, error) {
	out := PermissionConstraint{
		OwnOnly:  c.OwnOnly,
		HideCost: c.HideCost,
	}
	if len(c.BranchIDs) > 0 {
		seen := make(map[string]bool, len(c.BranchIDs))
		for _, id := range c.BranchIDs {
			id = strings.TrimSpace(id)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			out.BranchIDs = append(out.BranchIDs, id)
		}
		sort.Strings(out.BranchIDs)
	}
	if c.MaxAmount != nil {
		raw := strings.TrimSpace(*c.MaxAmount)
		if raw != "" {
			d, err := decimal.NewFromString(raw)
			if err != nil {
				return out, fmt.Errorf("batas nominal tidak valid: %s", raw)
			}
			if d.IsNegative() {
				return out, fmt.Errorf("batas nominal tidak boleh negatif: %s", raw)
			}
			formatted := d.StringFixed(2)
			out.MaxAmount = &formatted
		}
	}
	return out, nil
}

// Equal returns true if two normalized constraints are identical.
func (c PermissionConstraint) Equal(other PermissionConstraint) bool {
	if c.OwnOnly != other.OwnOnly || c.HideCost != other.HideCost {
		return false
	}
	a := slices.Clone(c.BranchIDs)
	b := slices.Clone(other.BranchIDs)
	sort.Strings(a)
	sort.Strings(b)
	if !slices.Equal(a, b) {
		return false
	}
	am := ""
	if c.MaxAmount != nil {
		am = strings.TrimSpace(*c.MaxAmount)
	}
	bm := ""
	if other.MaxAmount != nil {
		bm = strings.TrimSpace(*other.MaxAmount)
	}
	if am == "" && bm == "" {
		return true
	}
	da, ea := decimal.NewFromString(am)
	db, eb := decimal.NewFromString(bm)
	if ea != nil || eb != nil {
		return am == bm
	}
	return da.Equal(db)
}

// CombineConstraints merges multiple grants for the SAME permission held by a user
// across multiple roles (effective access = union of grants):
//   - branchIds: if any grant has no branch limit, result has no branch limit; otherwise union.
//   - maxAmount: if any grant has no amount limit, result has no amount limit; otherwise highest decimal.
//   - ownOnly: true only when ALL grants require ownOnly.
//   - hideCost: true only when ALL grants require hideCost.
func CombineConstraints(list []PermissionConstraint) PermissionConstraint {
	if len(list) == 0 {
		return PermissionConstraint{}
	}
	var out PermissionConstraint
	unrestrictedBranches := false
	branchSet := map[string]bool{}
	unlimitedAmount := false
	var maxDec *decimal.Decimal
	allOwnOnly := true
	allHideCost := true

	for _, c := range list {
		if len(c.BranchIDs) == 0 {
			unrestrictedBranches = true
		} else {
			for _, id := range c.BranchIDs {
				id = strings.TrimSpace(id)
				if id != "" {
					branchSet[id] = true
				}
			}
		}
		if c.MaxAmount == nil || strings.TrimSpace(*c.MaxAmount) == "" {
			unlimitedAmount = true
		} else if !unlimitedAmount {
			if d, err := decimal.NewFromString(strings.TrimSpace(*c.MaxAmount)); err == nil {
				if maxDec == nil || d.GreaterThan(*maxDec) {
					v := d
					maxDec = &v
				}
			}
		}
		if !c.OwnOnly {
			allOwnOnly = false
		}
		if !c.HideCost {
			allHideCost = false
		}
	}

	if !unrestrictedBranches && len(branchSet) > 0 {
		for id := range branchSet {
			out.BranchIDs = append(out.BranchIDs, id)
		}
		sort.Strings(out.BranchIDs)
	}
	if !unlimitedAmount && maxDec != nil {
		s := maxDec.StringFixed(2)
		out.MaxAmount = &s
	}
	out.OwnOnly = allOwnOnly
	out.HideCost = allHideCost
	return out
}

// moduleOrder controls display ordering in the registry response.
var moduleOrder = []string{
	"master",
	"sales",
	"purchasing",
	"inventory",
	"pos",
	"finance",
	"hr",
	"production",
	"system",
}

var (
	regMu       sync.RWMutex
	registryMap = map[string]PermissionDef{}
	registrySeq []string
)

// RegisterPermission adds or replaces a permission definition in the single source of truth registry.
// Panics if key is empty or missing resource/action separator.
func RegisterPermission(def PermissionDef) {
	key := strings.TrimSpace(def.Key)
	if key == "" && def.Resource != "" && def.Action != "" {
		key = def.Resource + ":" + def.Action
	}
	if key == "" {
		panic("auth.RegisterPermission: permission key is required")
	}
	parts := strings.SplitN(key, ":", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		panic("auth.RegisterPermission: invalid permission key: " + key)
	}
	def.Key = key
	if def.Resource == "" {
		def.Resource = parts[0]
	}
	if def.Action == "" {
		def.Action = parts[1]
	}
	if def.ActionLabel == "" {
		if lbl, ok := ActionLabels[def.Action]; ok {
			def.ActionLabel = lbl
		}
	}

	regMu.Lock()
	defer regMu.Unlock()
	if _, exists := registryMap[key]; !exists {
		registrySeq = append(registrySeq, key)
	}
	registryMap[key] = def
}

// UnregisterPermission removes a permission key from the registry (intended for tests).
func UnregisterPermission(key string) {
	regMu.Lock()
	defer regMu.Unlock()
	if _, exists := registryMap[key]; !exists {
		return
	}
	delete(registryMap, key)
	for i, k := range registrySeq {
		if k == key {
			registrySeq = append(registrySeq[:i], registrySeq[i+1:]...)
			break
		}
	}
}

// LookupPermission returns the registered definition for key, or false if unknown (default deny).
func LookupPermission(key string) (PermissionDef, bool) {
	regMu.RLock()
	defer regMu.RUnlock()
	def, ok := registryMap[strings.TrimSpace(key)]
	if ok && len(def.SupportsConstraints) > 0 {
		def.SupportsConstraints = slices.Clone(def.SupportsConstraints)
	}
	return def, ok
}

// IsKnownPermission returns true if key exists in the registry.
func IsKnownPermission(key string) bool {
	_, ok := LookupPermission(key)
	return ok
}

// AllPermissions returns a snapshot of all registered permissions in deterministic order.
func AllPermissions() []PermissionDef {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make([]PermissionDef, 0, len(registrySeq))
	for _, k := range registrySeq {
		def := registryMap[k]
		if len(def.SupportsConstraints) > 0 {
			def.SupportsConstraints = slices.Clone(def.SupportsConstraints)
		}
		out = append(out, def)
	}
	return out
}

// SearchRegistry filters permissions by free-text query and optional module key,
// returning both the grouped module tree and flat permission list.
func SearchRegistry(query, moduleFilter string) ([]RegistryModuleGroup, []PermissionDef) {
	q := strings.ToLower(strings.TrimSpace(query))
	modFilter := strings.ToLower(strings.TrimSpace(moduleFilter))

	all := AllPermissions()
	matched := make([]PermissionDef, 0, len(all))
	for _, p := range all {
		if modFilter != "" && strings.ToLower(p.Module) != modFilter {
			continue
		}
		if q != "" {
			hay := strings.ToLower(strings.Join([]string{
				p.Label, p.Description, p.ModuleLabel, p.ResourceLabel, p.ActionLabel, p.Key,
			}, " "))
			if !strings.Contains(hay, q) {
				continue
			}
		}
		matched = append(matched, p)
	}

	modIdx := map[string]int{}
	modResIdx := map[string]map[string]int{}
	modules := make([]RegistryModuleGroup, 0)

	for _, p := range matched {
		mi, ok := modIdx[p.Module]
		if !ok {
			mi = len(modules)
			modIdx[p.Module] = mi
			modResIdx[p.Module] = map[string]int{}
			modules = append(modules, RegistryModuleGroup{
				Key:       p.Module,
				Label:     p.ModuleLabel,
				Resources: []RegistryResourceGroup{},
			})
		}
		ri, ok := modResIdx[p.Module][p.Resource]
		if !ok {
			ri = len(modules[mi].Resources)
			modResIdx[p.Module][p.Resource] = ri
			modules[mi].Resources = append(modules[mi].Resources, RegistryResourceGroup{
				Key:         p.Resource,
				Label:       p.ResourceLabel,
				Permissions: []PermissionDef{},
			})
		}
		modules[mi].Resources[ri].Permissions = append(modules[mi].Resources[ri].Permissions, p)
	}

	orderPos := map[string]int{}
	for i, m := range moduleOrder {
		orderPos[m] = i
	}
	sort.SliceStable(modules, func(i, j int) bool {
		pi, oki := orderPos[modules[i].Key]
		pj, okj := orderPos[modules[j].Key]
		if oki && okj {
			return pi < pj
		}
		if oki {
			return true
		}
		if okj {
			return false
		}
		return modules[i].Label < modules[j].Label
	})

	return modules, matched
}

func lowerFirst(s string) string {
	if s == "" {
		return ""
	}
	r := []rune(s)
	// Preserve acronyms like "POS", "PO", "COA" when the second rune is uppercase.
	if len(r) >= 2 && r[1] >= 'A' && r[1] <= 'Z' {
		return s
	}
	if r[0] >= 'A' && r[0] <= 'Z' {
		r[0] = r[0] - 'A' + 'a'
	}
	return string(r)
}

// registerStandardResource registers the given actions for a resource with uniform Indonesian copy.
func registerStandardResource(module, moduleLabel, resource, resourceLabel string, actions []string, sensitiveActions map[string]bool, constraints []string, descByAction map[string]string) {
	for _, act := range actions {
		actLabel := ActionLabels[act]
		if actLabel == "" {
			actLabel = act
		}
		resText := lowerFirst(resourceLabel)
		label := fmt.Sprintf("%s %s", actLabel, resText)
		desc := ""
		if descByAction != nil {
			desc = descByAction[act]
		}
		if desc == "" {
			desc = fmt.Sprintf("Memberi izin untuk %s pada %s.", strings.ToLower(actLabel), resText)
		}
		RegisterPermission(PermissionDef{
			Key:                 resource + ":" + act,
			Module:              module,
			ModuleLabel:         moduleLabel,
			Resource:            resource,
			ResourceLabel:       resourceLabel,
			Action:              act,
			ActionLabel:         actLabel,
			Label:               label,
			Description:         desc,
			Sensitive:           sensitiveActions[act],
			SupportsConstraints: slices.Clone(constraints),
		})
	}
}

// FormatRupiahDecimal formats a decimal string into "Rp 10.000.000" (or with comma decimals when nonzero) without float.
func FormatRupiahDecimal(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	d, err := decimal.NewFromString(raw)
	if err != nil {
		return "Rp " + raw
	}
	neg := d.IsNegative()
	if neg {
		d = d.Abs()
	}
	fixed := d.StringFixed(2)
	parts := strings.SplitN(fixed, ".", 2)
	intPart := parts[0]
	fracPart := "00"
	if len(parts) == 2 {
		fracPart = parts[1]
	}
	var b strings.Builder
	n := len(intPart)
	for i, ch := range intPart {
		if i > 0 && (n-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(ch)
	}
	out := "Rp " + b.String()
	if fracPart != "00" {
		out += "," + fracPart
	}
	if neg {
		out = "-" + out
	}
	return out
}

// DescribeGrantID produces a readable Indonesian sentence for a permission grant and its constraints.
func DescribeGrantID(perm PermissionDef, c PermissionConstraint, branchNames map[string]string) string {
	base := perm.Label
	if base == "" {
		base = perm.Key
	}
	if c.MaxAmount != nil && strings.TrimSpace(*c.MaxAmount) != "" {
		base += " sampai " + FormatRupiahDecimal(*c.MaxAmount)
	}
	if len(c.BranchIDs) > 0 {
		names := make([]string, 0, len(c.BranchIDs))
		for _, id := range c.BranchIDs {
			if name, ok := branchNames[id]; ok && strings.TrimSpace(name) != "" {
				names = append(names, name)
			} else {
				names = append(names, "cabang tertentu")
			}
		}
		base += " di cabang " + strings.Join(names, ", ")
	}
	var extras []string
	if c.OwnOnly {
		extras = append(extras, "hanya data sendiri")
	}
	if c.HideCost {
		extras = append(extras, "tanpa harga modal")
	}
	if len(extras) > 0 {
		base += " (" + strings.Join(extras, ", ") + ")"
	}
	return base
}

// AuthContext carries runtime context checked against permission constraints.
type AuthContext struct {
	BranchID    string
	Amount      string // decimal string, never float
	OwnerUserID string
}

// AuthorizeWithContext checks permission (default deny), actor branch access,
// and all grant constraints (branchIds, maxAmount, ownOnly).
func AuthorizeWithContext(actor *Actor, permission string, ac AuthContext) error {
	if err := Authorize(actor, permission, ac.BranchID); err != nil {
		return err
	}
	grants := actor.constraintGrants[permission]
	if len(grants) == 0 {
		return authorizeGrant(actor.ID, permission, actor.PermissionConstraints[permission], ac)
	}
	var denied error
	for _, grant := range grants {
		denied = authorizeGrant(actor.ID, permission, grant, ac)
		if denied == nil {
			return nil
		}
	}
	return denied
}

func authorizeGrant(actorID, permission string, c PermissionConstraint, ac AuthContext) error {
	if len(c.BranchIDs) > 0 && !slices.Contains(c.BranchIDs, ac.BranchID) {
		return shared.Forbidden(fmt.Sprintf("Akses ditolak untuk cabang ini pada izin %s.", permission))
	}
	if c.MaxAmount != nil {
		if strings.TrimSpace(ac.Amount) == "" {
			return shared.Forbidden("Nominal wajib tersedia untuk memeriksa wewenang.")
		}
		amt, errAmt := decimal.NewFromString(strings.TrimSpace(ac.Amount))
		lim, errLim := decimal.NewFromString(strings.TrimSpace(*c.MaxAmount))
		if errAmt != nil || errLim != nil {
			return shared.BadRequest("Nominal transaksi tidak valid.")
		}
		if amt.GreaterThan(lim) {
			return shared.Forbidden(fmt.Sprintf("Nominal melebihi batas wewenang Anda (%s).", FormatRupiahDecimal(*c.MaxAmount)))
		}
	}
	if c.OwnOnly && (ac.OwnerUserID == "" || ac.OwnerUserID != actorID) {
		return shared.Forbidden("Anda hanya dapat mengakses data milik sendiri.")
	}
	return nil
}

// HasAmountLimit reports whether amount is needed to evaluate the permission's grants.
func (a *Actor) HasAmountLimit(permission string) bool {
	if a == nil {
		return false
	}
	return a.PermissionConstraints[permission].MaxAmount != nil ||
		slices.ContainsFunc(a.constraintGrants[permission], func(grant PermissionConstraint) bool {
			return grant.MaxAmount != nil
		})
}

// ShouldHideCost reports whether any accessible branch requires redaction for a
// response that does not separate cost data by branch.
func (a *Actor) ShouldHideCost(permission string) bool {
	if a == nil {
		return true
	}
	if a.constraintFor(permission).HideCost || a.constraintFor("costing:view").HideCost {
		return true
	}
	for _, branch := range a.AllowedBranchIDs(permission) {
		if a.ShouldHideCostForBranch(permission, branch) {
			return true
		}
	}
	return false
}

// ShouldHideCostForBranch evaluates the grants applicable to one response row.
func (a *Actor) ShouldHideCostForBranch(permission, branch string) bool {
	return a == nil || a.constraintAppliesToBranch(permission, branch, func(c PermissionConstraint) bool { return c.HideCost }) ||
		a.constraintAppliesToBranch("costing:view", branch, func(c PermissionConstraint) bool { return c.HideCost })
}

// OtherOwnerBranchIDs returns branches where the permission allows records of other owners.
func (a *Actor) OtherOwnerBranchIDs(permission string) []string {
	branches := a.AllowedBranchIDs(permission)
	return slices.DeleteFunc(branches, func(branch string) bool {
		return a.constraintAppliesToBranch(permission, branch, func(c PermissionConstraint) bool { return c.OwnOnly })
	})
}

// RequiresOwnerScope reports whether a result spanning branches needs an owner filter.
func (a *Actor) RequiresOwnerScope(permission string) bool {
	return len(a.OtherOwnerBranchIDs(permission)) != len(a.AllowedBranchIDs(permission))
}

func (a *Actor) constraintAppliesToBranch(permission, branch string, applies func(PermissionConstraint) bool) bool {
	grants := a.constraintGrants[permission]
	if len(grants) == 0 {
		return applies(a.constraintFor(permission))
	}
	found := false
	for _, grant := range grants {
		if len(grant.BranchIDs) > 0 && !slices.Contains(grant.BranchIDs, branch) {
			continue
		}
		if !applies(grant) {
			return false
		}
		found = true
	}
	return found
}
