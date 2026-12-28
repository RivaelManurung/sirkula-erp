package auth

// Restrict returns a copy of the actor narrowed to the given permissions and
// branches (ADM-17 API tokens). The result is always an intersection with the
// actor's current access, so it can never grant more than the actor holds.
func (a *Actor) Restrict(permissions, branchIDs []string) *Actor {
	out := &Actor{
		ID:                   a.ID,
		inheritedConstraints: map[string]PermissionConstraint{},
		Name:                 a.Name,
		Email:                a.Email,
		Active:               a.Active,
		Roles:                append([]RoleRef{}, a.Roles...),
		Permissions:          []string{},
		Branches:             []BranchRef{},
		BranchIDs:            []string{},
		permSet:              map[string]bool{},
		branchSet:            map[string]bool{},
		constraintGrants:     map[string][]PermissionConstraint{},
	}
	// Export and other derived views still apply the owner's source-data restrictions
	// even when the token has no scope to open the source directly.
	for _, permission := range []string{"costing:view", "inventory:view", "purchase_orders:view", "sales_orders:view"} {
		for _, grant := range a.constraintGrants[permission] {
			out.constraintGrants[permission] = append(out.constraintGrants[permission], grant.Clone())
		}
		if c := a.constraintFor(permission); !c.IsEmpty() {
			out.inheritedConstraints[permission] = c.Clone()
		}
	}
	wanted := make(map[string]bool, len(branchIDs))
	for _, id := range branchIDs {
		wanted[id] = true
	}
	for _, b := range a.Branches {
		if wanted[b.ID] {
			out.branchSet[b.ID] = true
			out.Branches = append(out.Branches, b)
			out.BranchIDs = append(out.BranchIDs, b.ID)
		}
	}
	var mergedConstraints map[string]PermissionConstraint
	for _, p := range permissions {
		if !a.permSet[p] || out.permSet[p] {
			continue
		}
		if c, ok := a.PermissionConstraints[p]; ok && !c.IsEmpty() {
			nc := c.Clone()
			// Intersect branch constraints with the restricted token branches.
			if len(nc.BranchIDs) > 0 {
				var narrowed []string
				for _, bid := range nc.BranchIDs {
					if out.branchSet[bid] {
						narrowed = append(narrowed, bid)
					}
				}
				if len(narrowed) == 0 {
					// No overlapping branch between grant constraint and token scope: deny permission.
					continue
				}
				nc.BranchIDs = narrowed
			}
			if !nc.IsEmpty() {
				if mergedConstraints == nil {
					mergedConstraints = map[string]PermissionConstraint{}
				}
				mergedConstraints[p] = nc
			}
		}
		if _, ok := out.constraintGrants[p]; !ok {
			for _, grant := range a.constraintGrants[p] {
				out.constraintGrants[p] = append(out.constraintGrants[p], grant.Clone())
			}
		}
		out.permSet[p] = true
		out.Permissions = append(out.Permissions, p)
	}
	if len(mergedConstraints) > 0 {
		out.PermissionConstraints = mergedConstraints
	}
	return out
}
