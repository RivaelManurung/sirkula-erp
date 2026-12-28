package system

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

// RolePermissionDTO is the enriched permission grant returned on roles and diffs.
type RolePermissionDTO struct {
	Resource    string                     `json:"resource"`
	Action      string                     `json:"action"`
	Key         string                     `json:"key"`
	Label       string                     `json:"label"`
	Sensitive   bool                       `json:"sensitive"`
	Constraints *auth.PermissionConstraint `json:"constraints,omitempty"`
	Summary     string                     `json:"summary"`
}

// RolePermissionInput accepts either resource+action or key, plus optional constraints.
type RolePermissionInput struct {
	Resource    string                     `json:"resource"`
	Action      string                     `json:"action"`
	Key         string                     `json:"key"`
	Constraints *auth.PermissionConstraint `json:"constraints,omitempty"`
}

type normalizedGrant struct {
	Resource    string
	Action      string
	Key         string
	Constraints auth.PermissionConstraint
}

func normalizeRolePermissionInputs(raw []RolePermissionInput) ([]normalizedGrant, error) {
	seenIdx := map[string]int{}
	out := make([]normalizedGrant, 0, len(raw))
	for _, in := range raw {
		res := strings.TrimSpace(in.Resource)
		act := strings.TrimSpace(in.Action)
		key := strings.TrimSpace(in.Key)
		if key != "" && (res == "" || act == "") {
			parts := strings.SplitN(key, ":", 2)
			if len(parts) == 2 {
				if res == "" {
					res = strings.TrimSpace(parts[0])
				}
				if act == "" {
					act = strings.TrimSpace(parts[1])
				}
			}
		}
		if res == "" || act == "" {
			return nil, shared.BadRequest("Izin harus memiliki resource dan action atau key yang valid.")
		}
		fullKey := res + ":" + act
		// Default deny: reject unknown permission keys not in the registry.
		def, ok := auth.LookupPermission(fullKey)
		if !ok {
			return nil, shared.BadRequest("Izin tidak dikenal dalam registri: " + fullKey)
		}
		var normC auth.PermissionConstraint
		if in.Constraints != nil {
			var err error
			normC, err = in.Constraints.Normalize()
			if err != nil {
				return nil, shared.BadRequest(err.Error())
			}
			if err := auth.ValidateConstraintSupported(def, normC); err != nil {
				return nil, shared.BadRequest(err.Error())
			}
		}
		if idx, exists := seenIdx[fullKey]; exists {
			out[idx].Constraints = normC
			continue
		}
		seenIdx[fullKey] = len(out)
		out = append(out, normalizedGrant{
			Resource:    res,
			Action:      act,
			Key:         fullKey,
			Constraints: normC,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

func (s *Service) loadBranchNames(ctx context.Context, q rowsQuerier) (map[string]string, error) {
	rows, err := q.Query(ctx, `SELECT id, name FROM branch`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, rows.Err()
}

func buildRolePermissionDTO(res, act string, c auth.PermissionConstraint, branchNames map[string]string) RolePermissionDTO {
	key := res + ":" + act
	def, ok := auth.LookupPermission(key)
	if !ok {
		def = auth.PermissionDef{Key: key, Resource: res, Action: act, Label: key}
	}
	var cPtr *auth.PermissionConstraint
	if !c.IsEmpty() {
		cc := c.Clone()
		cPtr = &cc
	}
	return RolePermissionDTO{
		Resource:    res,
		Action:      act,
		Key:         key,
		Label:       def.Label,
		Sensitive:   def.Sensitive,
		Constraints: cPtr,
		Summary:     auth.DescribeGrantID(def, c, branchNames),
	}
}

func parseConstraintJSON(raw []byte) auth.PermissionConstraint {
	if len(raw) == 0 {
		return auth.PermissionConstraint{}
	}
	var c auth.PermissionConstraint
	_ = json.Unmarshal(raw, &c)
	return c
}

func marshalConstraintJSON(c auth.PermissionConstraint) ([]byte, error) {
	if c.IsEmpty() {
		return []byte("{}"), nil
	}
	return json.Marshal(c)
}

// CopyRoleInput defines payload for copying a role into a new custom role.
type CopyRoleInput struct {
	Code        string  `json:"code"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Reason      string  `json:"reason"`
}

func (s *Service) CopyRole(ctx context.Context, actor *auth.Actor, sourceRoleID string, in CopyRoleInput, meta AuditMeta) (*RoleDTO, []auth.RiskyPermissionPair, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, nil, err
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return nil, nil, shared.BadRequest("Alasan wajib diisi untuk menyalin peran.")
	}
	code := strings.ToLower(strings.TrimSpace(in.Code))
	name := strings.TrimSpace(in.Name)
	if code == "" || name == "" {
		return nil, nil, shared.BadRequest("Kode dan nama peran baru wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var srcCode, srcName string
	var srcDesc *string
	err = tx.QueryRow(ctx, `SELECT code, name, description FROM role WHERE id = $1`, sourceRoleID).Scan(&srcCode, &srcName, &srcDesc)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, shared.NotFound("Peran sumber tidak ditemukan.")
		}
		return nil, nil, shared.Internal("Gagal membaca peran sumber.", err)
	}
	if err := checkRolesGrantable(ctx, tx, actor, []string{sourceRoleID}); err != nil {
		return nil, nil, err
	}

	branchNames, err := s.loadBranchNames(ctx, tx)
	if err != nil {
		return nil, nil, shared.Internal("Gagal membaca data cabang.", err)
	}

	pRows, err := tx.Query(ctx, `
		SELECT resource, action, COALESCE(constraints, '{}'::jsonb)
		FROM role_permission
		WHERE role_id = $1
		ORDER BY resource, action
	`, sourceRoleID)
	if err != nil {
		return nil, nil, shared.Internal("Gagal membaca izin peran sumber.", err)
	}
	var grants []normalizedGrant
	for pRows.Next() {
		var res, act string
		var rawC []byte
		if err := pRows.Scan(&res, &act, &rawC); err != nil {
			pRows.Close()
			return nil, nil, shared.Internal("Gagal memindai izin peran sumber.", err)
		}
		grants = append(grants, normalizedGrant{
			Resource:    res,
			Action:      act,
			Key:         res + ":" + act,
			Constraints: parseConstraintJSON(rawC),
		})
	}
	pRows.Close()

	desc := in.Description
	if desc == nil {
		desc = srcDesc
	}
	newRoleID := shared.NewID("role")
	var r RoleDTO
	err = tx.QueryRow(ctx, `
		INSERT INTO role (id, code, name, description, is_system)
		VALUES ($1, $2, $3, $4, false)
		RETURNING id, code, name, description, is_system
	`, newRoleID, code, name, desc).Scan(&r.ID, &r.Code, &r.Name, &r.Description, &r.IsSystem)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, nil, shared.Conflict("Kode peran sudah digunakan.")
		}
		return nil, nil, shared.Internal("Gagal membuat salinan peran.", err)
	}

	pairs := make([]auth.PermissionPair, 0, len(grants))
	r.Permissions = make([]RolePermissionDTO, 0, len(grants))
	for _, g := range grants {
		cJSON, err := marshalConstraintJSON(g.Constraints)
		if err != nil {
			return nil, nil, shared.Internal("Gagal menyandikan batasan izin.", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO role_permission (id, role_id, resource, action, permission_key, constraints)
			VALUES ($1, $2, $3, $4, $5, $6)
		`, shared.NewID("rperm"), r.ID, g.Resource, g.Action, g.Key, cJSON); err != nil {
			return nil, nil, shared.Internal("Gagal menyalin izin peran.", err)
		}
		pairs = append(pairs, auth.PermissionPair{Resource: g.Resource, Action: g.Action})
		r.Permissions = append(r.Permissions, buildRolePermissionDTO(g.Resource, g.Action, g.Constraints, branchNames))
	}
	warnings := auth.DetectRiskyPairs(pairs)
	if warnings == nil {
		warnings = []auth.RiskyPermissionPair{}
	}
	r.RiskyPairs = warnings

	auditPayload := map[string]any{
		"sourceRoleId":   sourceRoleID,
		"sourceRoleCode": srcCode,
		"role":           r,
	}
	if err := WriteAuditTx(ctx, tx, actor, "role_copy", "role", &r.ID, nil, nil, auditPayload, reason, meta); err != nil {
		return nil, nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, shared.Internal("Gagal commit salinan peran.", err)
	}
	return &r, warnings, nil
}

// RoleDiffInput computes added/removed/modified grants before saving.
type RoleDiffInput struct {
	RoleID      string                `json:"roleId"`
	Permissions []RolePermissionInput `json:"permissions"`
}

// RoleDiffResult summarizes unsaved permission changes in readable Indonesian.
type RoleDiffResult struct {
	Added      []RolePermissionDTO        `json:"added"`
	Removed    []RolePermissionDTO        `json:"removed"`
	Modified   []RolePermissionDTO        `json:"modified"`
	RiskyPairs []auth.RiskyPermissionPair `json:"riskyPairs"`
}

func (s *Service) PreviewRoleDiff(ctx context.Context, actor *auth.Actor, in RoleDiffInput) (*RoleDiffResult, error) {
	if err := auth.Authorize(actor, "admin_settings:view", ""); err != nil {
		return nil, err
	}
	nextGrants, err := normalizeRolePermissionInputs(in.Permissions)
	if err != nil {
		return nil, err
	}
	branchNames, err := s.loadBranchNames(ctx, s.pool)
	if err != nil {
		return nil, shared.Internal("Gagal membaca cabang.", err)
	}

	prevMap := map[string]normalizedGrant{}
	if id := strings.TrimSpace(in.RoleID); id != "" {
		rows, err := s.pool.Query(ctx, `
			SELECT resource, action, COALESCE(constraints, '{}'::jsonb)
			FROM role_permission
			WHERE role_id = $1
		`, id)
		if err != nil {
			return nil, shared.Internal("Gagal membaca izin peran sebelumnya.", err)
		}
		defer rows.Close()
		for rows.Next() {
			var res, act string
			var rawC []byte
			if err := rows.Scan(&res, &act, &rawC); err != nil {
				return nil, shared.Internal("Gagal memindai izin sebelumnya.", err)
			}
			key := res + ":" + act
			prevMap[key] = normalizedGrant{
				Resource:    res,
				Action:      act,
				Key:         key,
				Constraints: parseConstraintJSON(rawC),
			}
		}
	}

	nextMap := make(map[string]normalizedGrant, len(nextGrants))
	pairs := make([]auth.PermissionPair, 0, len(nextGrants))
	for _, g := range nextGrants {
		nextMap[g.Key] = g
		pairs = append(pairs, auth.PermissionPair{Resource: g.Resource, Action: g.Action})
	}

	res := &RoleDiffResult{
		Added:      []RolePermissionDTO{},
		Removed:    []RolePermissionDTO{},
		Modified:   []RolePermissionDTO{},
		RiskyPairs: auth.DetectRiskyPairs(pairs),
	}
	if res.RiskyPairs == nil {
		res.RiskyPairs = []auth.RiskyPermissionPair{}
	}

	for _, g := range nextGrants {
		prev, existed := prevMap[g.Key]
		if !existed {
			res.Added = append(res.Added, buildRolePermissionDTO(g.Resource, g.Action, g.Constraints, branchNames))
		} else if !prev.Constraints.Equal(g.Constraints) {
			res.Modified = append(res.Modified, buildRolePermissionDTO(g.Resource, g.Action, g.Constraints, branchNames))
		}
	}
	removedKeys := make([]string, 0)
	for k := range prevMap {
		if _, still := nextMap[k]; !still {
			removedKeys = append(removedKeys, k)
		}
	}
	sort.Strings(removedKeys)
	for _, k := range removedKeys {
		p := prevMap[k]
		res.Removed = append(res.Removed, buildRolePermissionDTO(p.Resource, p.Action, p.Constraints, branchNames))
	}
	return res, nil
}

// RoleAuditEntry represents an audit log record for a role change.
type RoleAuditEntry struct {
	ID         string          `json:"id"`
	ActorID    *string         `json:"actorId"`
	ActorEmail *string         `json:"actorEmail"`
	Action     string          `json:"action"`
	Entity     string          `json:"entity"`
	EntityID   *string         `json:"entityId"`
	Reason     *string         `json:"reason"`
	Before     json.RawMessage `json:"before"`
	After      json.RawMessage `json:"after"`
	CreatedAt  time.Time       `json:"createdAt"`
}

func (s *Service) ListRoleAudit(ctx context.Context, actor *auth.Actor, roleID string) ([]RoleAuditEntry, error) {
	if err := auth.AuthorizeAny(actor, []string{"admin_settings:view", "audit_log:view"}, ""); err != nil {
		return nil, err
	}
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM role WHERE id = $1)`, roleID).Scan(&exists); err != nil {
		return nil, shared.Internal("Gagal memeriksa peran.", err)
	}
	if !exists {
		return nil, shared.NotFound("Peran tidak ditemukan.")
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, actor_id, actor_email, action, entity, entity_id, reason, before, after, at
		FROM audit_log
		WHERE entity = 'role' AND entity_id = $1
		ORDER BY at DESC
		LIMIT 100
	`, roleID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca jejak audit peran.", err)
	}
	defer rows.Close()
	out := []RoleAuditEntry{}
	for rows.Next() {
		var e RoleAuditEntry
		if err := rows.Scan(&e.ID, &e.ActorID, &e.ActorEmail, &e.Action, &e.Entity, &e.EntityID, &e.Reason, &e.Before, &e.After, &e.CreatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai jejak audit peran.", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// PermissionGrantDetail describes one role's grant and its own constraints without merging across roles.
type PermissionGrantDetail struct {
	RoleID      string                     `json:"roleId"`
	RoleCode    string                     `json:"roleCode"`
	RoleName    string                     `json:"roleName"`
	Constraints *auth.PermissionConstraint `json:"constraints,omitempty"`
	Summary     string                     `json:"summary"`
}

func summarizePermissionGrants(def auth.PermissionDef, grants []PermissionGrantDetail, rawConstraints []auth.PermissionConstraint, branchNames map[string]string) (*auth.PermissionConstraint, string) {
	if len(grants) == 0 || len(rawConstraints) == 0 {
		return nil, auth.DescribeGrantID(def, auth.PermissionConstraint{}, branchNames)
	}
	allEqual := true
	first := rawConstraints[0]
	for _, c := range rawConstraints[1:] {
		if !first.Equal(c) {
			allEqual = false
			break
		}
	}
	if allEqual {
		var cPtr *auth.PermissionConstraint
		if !first.IsEmpty() {
			cc := first.Clone()
			cPtr = &cc
		}
		return cPtr, auth.DescribeGrantID(def, first, branchNames)
	}
	parts := make([]string, 0, len(grants))
	for _, g := range grants {
		parts = append(parts, g.RoleName+": "+g.Summary)
	}
	return nil, strings.Join(parts, "; ")
}

// WhoCanEntry describes a single active user who holds the queried permission.
type WhoCanEntry struct {
	UserID      string                     `json:"userId"`
	Name        string                     `json:"name"`
	Email       string                     `json:"email"`
	Roles       []auth.RoleRef             `json:"roles"`
	Branches    []auth.BranchRef           `json:"branches"`
	Constraints *auth.PermissionConstraint `json:"constraints,omitempty"`
	Grants      []PermissionGrantDetail    `json:"grants"`
	Summary     string                     `json:"summary"`
}

// WhoCanResult is returned by GET /api/rbac/who-can.
type WhoCanResult struct {
	Permission struct {
		Key       string `json:"key"`
		Label     string `json:"label"`
		Sensitive bool   `json:"sensitive"`
	} `json:"permission"`
	Data []WhoCanEntry `json:"data"`
}

func (s *Service) WhoCan(ctx context.Context, actor *auth.Actor, permKey, branchFilter, search string) (*WhoCanResult, error) {
	if err := auth.Authorize(actor, "admin_settings:view", ""); err != nil {
		return nil, err
	}
	permKey = strings.TrimSpace(permKey)
	if permKey == "" {
		return nil, shared.BadRequest("Parameter permission wajib diisi.")
	}
	def, ok := auth.LookupPermission(permKey)
	if !ok {
		return nil, shared.BadRequest("Izin tidak dikenal dalam registri: " + permKey)
	}

	branchNames, err := s.loadBranchNames(ctx, s.pool)
	if err != nil {
		return nil, shared.Internal("Gagal membaca data cabang.", err)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT u.id, u.name, u.email, r.id, r.code, r.name, COALESCE(rp.constraints, '{}'::jsonb)
		FROM app_user u
		JOIN user_role ur ON ur.user_id = u.id
		JOIN role r ON r.id = ur.role_id
		JOIN role_permission rp ON rp.role_id = r.id
		WHERE u.active = true
		  AND (rp.permission_key = $1 OR (rp.resource || ':' || rp.action) = $1)
		ORDER BY u.name, r.code
	`, permKey)
	if err != nil {
		return nil, shared.Internal("Gagal mencari pengguna dengan izin tersebut.", err)
	}
	defer rows.Close()

	type agg struct {
		entry       WhoCanEntry
		roleSeen    map[string]bool
		constraints []auth.PermissionConstraint
		grants      []PermissionGrantDetail
	}
	byUser := map[string]*agg{}
	order := []string{}
	qLower := strings.ToLower(strings.TrimSpace(search))

	for rows.Next() {
		var uid, uname, uemail, rid, rcode, rname string
		var rawC []byte
		if err := rows.Scan(&uid, &uname, &uemail, &rid, &rcode, &rname, &rawC); err != nil {
			return nil, shared.Internal("Gagal memindai data pengguna.", err)
		}
		if qLower != "" && !strings.Contains(strings.ToLower(uname+" "+uemail), qLower) {
			continue
		}
		a, exists := byUser[uid]
		if !exists {
			a = &agg{
				entry: WhoCanEntry{
					UserID:   uid,
					Name:     uname,
					Email:    uemail,
					Roles:    []auth.RoleRef{},
					Branches: []auth.BranchRef{},
					Grants:   []PermissionGrantDetail{},
				},
				roleSeen: map[string]bool{},
			}
			byUser[uid] = a
			order = append(order, uid)
		}
		if !a.roleSeen[rid] {
			a.roleSeen[rid] = true
			a.entry.Roles = append(a.entry.Roles, auth.RoleRef{ID: rid, Code: rcode, Name: rname})
		}
		c := parseConstraintJSON(rawC)
		var cPtr *auth.PermissionConstraint
		if !c.IsEmpty() {
			cc := c.Clone()
			cPtr = &cc
		}
		a.constraints = append(a.constraints, c)
		a.grants = append(a.grants, PermissionGrantDetail{
			RoleID:      rid,
			RoleCode:    rcode,
			RoleName:    rname,
			Constraints: cPtr,
			Summary:     auth.DescribeGrantID(def, c, branchNames),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca baris pengguna.", err)
	}

	result := &WhoCanResult{Data: []WhoCanEntry{}}
	result.Permission.Key = def.Key
	result.Permission.Label = def.Label
	result.Permission.Sensitive = def.Sensitive
	if len(order) == 0 {
		return result, nil
	}

	bRows, err := s.pool.Query(ctx, `
		SELECT ub.user_id, b.id, b.code, b.name
		FROM user_branch ub
		JOIN branch b ON b.id = ub.branch_id
		WHERE ub.user_id = ANY($1)
		ORDER BY b.code
	`, order)
	if err != nil {
		return nil, shared.Internal("Gagal membaca cabang pengguna.", err)
	}
	defer bRows.Close()
	for bRows.Next() {
		var uid string
		var b auth.BranchRef
		if err := bRows.Scan(&uid, &b.ID, &b.Code, &b.Name); err != nil {
			return nil, shared.Internal("Gagal memindai cabang pengguna.", err)
		}
		if a, ok := byUser[uid]; ok {
			a.entry.Branches = append(a.entry.Branches, b)
		}
	}

	branchFilter = strings.TrimSpace(branchFilter)
	for _, uid := range order {
		a := byUser[uid]
		matchingGrants := a.grants
		matchingConstraints := a.constraints
		if branchFilter != "" {
			hasBranch := false
			for _, b := range a.entry.Branches {
				if b.ID == branchFilter {
					hasBranch = true
					break
				}
			}
			if !hasBranch {
				continue
			}
			matchingGrants = []PermissionGrantDetail{}
			matchingConstraints = []auth.PermissionConstraint{}
			for i, c := range a.constraints {
				if len(c.BranchIDs) == 0 {
					matchingGrants = append(matchingGrants, a.grants[i])
					matchingConstraints = append(matchingConstraints, c)
					continue
				}
				for _, bid := range c.BranchIDs {
					if bid == branchFilter {
						matchingGrants = append(matchingGrants, a.grants[i])
						matchingConstraints = append(matchingConstraints, c)
						break
					}
				}
			}
			if len(matchingGrants) == 0 {
				continue
			}
		}
		cPtr, summary := summarizePermissionGrants(def, matchingGrants, matchingConstraints, branchNames)
		a.entry.Constraints = cPtr
		a.entry.Grants = matchingGrants
		a.entry.Summary = summary
		result.Data = append(result.Data, a.entry)
	}
	return result, nil
}

// EffectivePermissionEntry describes one effective permission for a user with per-role grants preserved.
type EffectivePermissionEntry struct {
	Key           string                     `json:"key"`
	Module        string                     `json:"module"`
	ModuleLabel   string                     `json:"moduleLabel"`
	Resource      string                     `json:"resource"`
	ResourceLabel string                     `json:"resourceLabel"`
	Action        string                     `json:"action"`
	ActionLabel   string                     `json:"actionLabel"`
	Label         string                     `json:"label"`
	Sensitive     bool                       `json:"sensitive"`
	SourceRoles   []string                   `json:"sourceRoles"`
	Constraints   *auth.PermissionConstraint `json:"constraints,omitempty"`
	Grants        []PermissionGrantDetail    `json:"grants"`
	Summary       string                     `json:"summary"`
}

// EffectivePermissionsResult is returned by GET /api/users/:id/effective-permissions.
type EffectivePermissionsResult struct {
	User struct {
		ID       string           `json:"id"`
		Name     string           `json:"name"`
		Email    string           `json:"email"`
		Active   bool             `json:"active"`
		Roles    []auth.RoleRef   `json:"roles"`
		Branches []auth.BranchRef `json:"branches"`
	} `json:"user"`
	Permissions []EffectivePermissionEntry `json:"permissions"`
	RiskyPairs  []auth.RiskyPermissionPair `json:"riskyPairs"`
}

func (s *Service) GetUserEffectivePermissions(ctx context.Context, actor *auth.Actor, targetUserID string) (*EffectivePermissionsResult, error) {
	if actor == nil {
		return nil, shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	if actor.ID != targetUserID {
		if err := auth.Authorize(actor, "admin_settings:view", ""); err != nil {
			return nil, err
		}
	}

	target, err := s.authSvc.LoadActorByID(ctx, targetUserID)
	if err != nil {
		return nil, err
	}
	if target == nil {
		return nil, shared.NotFound("Pengguna tidak ditemukan.")
	}

	branchNames, err := s.loadBranchNames(ctx, s.pool)
	if err != nil {
		return nil, shared.Internal("Gagal membaca data cabang.", err)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT r.id, r.code, r.name, rp.resource, rp.action, COALESCE(rp.constraints, '{}'::jsonb)
		FROM user_role ur
		JOIN role r ON r.id = ur.role_id
		JOIN role_permission rp ON rp.role_id = r.id
		WHERE ur.user_id = $1
		ORDER BY rp.resource, rp.action, r.name
	`, targetUserID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca izin efektif pengguna.", err)
	}
	defer rows.Close()

	type rawGrant struct {
		roleID   string
		roleCode string
		roleName string
		c        auth.PermissionConstraint
	}
	type agg struct {
		res      string
		act      string
		roles    []string
		roleSeen map[string]bool
		grants   []rawGrant
	}
	byKey := map[string]*agg{}
	keys := []string{}
	pairs := []auth.PermissionPair{}

	for rows.Next() {
		var rid, rcode, rname, res, act string
		var rawC []byte
		if err := rows.Scan(&rid, &rcode, &rname, &res, &act, &rawC); err != nil {
			return nil, shared.Internal("Gagal memindai izin efektif.", err)
		}
		key := res + ":" + act
		a, exists := byKey[key]
		if !exists {
			a = &agg{res: res, act: act, roleSeen: map[string]bool{}}
			byKey[key] = a
			keys = append(keys, key)
			pairs = append(pairs, auth.PermissionPair{Resource: res, Action: act})
		}
		if !a.roleSeen[rname] {
			a.roleSeen[rname] = true
			a.roles = append(a.roles, rname)
		}
		a.grants = append(a.grants, rawGrant{
			roleID:   rid,
			roleCode: rcode,
			roleName: rname,
			c:        parseConstraintJSON(rawC),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca baris izin efektif.", err)
	}

	out := &EffectivePermissionsResult{
		Permissions: make([]EffectivePermissionEntry, 0, len(keys)),
		RiskyPairs:  auth.DetectRiskyPairs(pairs),
	}
	if out.RiskyPairs == nil {
		out.RiskyPairs = []auth.RiskyPermissionPair{}
	}
	out.User.ID = target.ID
	out.User.Name = target.Name
	out.User.Email = target.Email
	out.User.Active = target.Active
	out.User.Roles = target.Roles
	out.User.Branches = target.Branches

	sort.Strings(keys)
	for _, key := range keys {
		a := byKey[key]
		def, ok := auth.LookupPermission(key)
		if !ok {
			def = auth.PermissionDef{Key: key, Resource: a.res, Action: a.act, Label: key}
		}
		grantDetails := make([]PermissionGrantDetail, 0, len(a.grants))
		rawConstraints := make([]auth.PermissionConstraint, 0, len(a.grants))
		for _, g := range a.grants {
			var cPtr *auth.PermissionConstraint
			if !g.c.IsEmpty() {
				cc := g.c.Clone()
				cPtr = &cc
			}
			grantDetails = append(grantDetails, PermissionGrantDetail{
				RoleID:      g.roleID,
				RoleCode:    g.roleCode,
				RoleName:    g.roleName,
				Constraints: cPtr,
				Summary:     auth.DescribeGrantID(def, g.c, branchNames),
			})
			rawConstraints = append(rawConstraints, g.c)
		}
		cPtr, summary := summarizePermissionGrants(def, grantDetails, rawConstraints, branchNames)
		out.Permissions = append(out.Permissions, EffectivePermissionEntry{
			Key:           key,
			Module:        def.Module,
			ModuleLabel:   def.ModuleLabel,
			Resource:      def.Resource,
			ResourceLabel: def.ResourceLabel,
			Action:        def.Action,
			ActionLabel:   def.ActionLabel,
			Label:         def.Label,
			Sensitive:     def.Sensitive,
			SourceRoles:   a.roles,
			Constraints:   cPtr,
			Grants:        grantDetails,
			Summary:       summary,
		})
	}
	return out, nil
}
