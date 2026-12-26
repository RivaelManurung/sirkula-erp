package auth

// Restrict returns a copy of the actor narrowed to the given permissions and
// branches (ADM-17 API tokens). The result is always an intersection with the
// actor's current access, so it can never grant more than the actor holds.
func (a *Actor) Restrict(permissions, branchIDs []string) *Actor {
	out := &Actor{
		ID:          a.ID,
		Name:        a.Name,
		Email:       a.Email,
		Active:      a.Active,
		Roles:       append([]RoleRef{}, a.Roles...),
		Permissions: []string{},
		Branches:    []BranchRef{},
		BranchIDs:   []string{},
		permSet:     map[string]bool{},
		branchSet:   map[string]bool{},
	}
	for _, p := range permissions {
		if a.permSet[p] && !out.permSet[p] {
			out.permSet[p] = true
			out.Permissions = append(out.Permissions, p)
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
	return out
}
