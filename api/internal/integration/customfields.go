package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/platform"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

type entityDef struct {
	table    string
	resource string
	label    string // SQL expression for a human label
	code     string // SQL expression for the code/number column
	branch   string // SQL expression, NULL when the entity has no branch
	owner    string // SQL expression, NULL when the entity has no owner
	status   string // SQL expression, NULL for master data
}

var entities = map[string]entityDef{
	"item":           {"item", "items", "t.sku || ' · ' || t.name", "t.sku", "NULL::text", "NULL::text", "NULL::text"},
	"party":          {"party", "contacts", "t.code || ' · ' || t.name", "t.code", "t.branch_id", "t.owner_id", "NULL::text"},
	"sales_order":    {"sales_order", "sales_orders", "COALESCE(NULLIF(t.doc_number, ''), 'Draf ' || t.doc_date::text)", "COALESCE(t.doc_number, '')", "t.branch_id", "t.owner_id", "t.status"},
	"purchase_order": {"purchase_order", "purchase_orders", "COALESCE(NULLIF(t.number, ''), 'Draf ' || t.doc_date::text)", "COALESCE(t.number, '')", "t.branch_id", "NULL::text", "t.status"},
}

var (
	keyPattern    = regexp.MustCompile(`^[a-z][a-z0-9_]{1,48}$`)
	numberPattern = regexp.MustCompile(`^-?(0|[1-9]\d{0,29})(\.\d{1,12})?$`)
	fieldTypes    = []string{"text", "textarea", "number", "date", "boolean", "select", "multiselect", "link"}
)

// Definition is one custom field definition. Definitions are never deleted.
type Definition struct {
	ID         string    `json:"id"`
	Entity     string    `json:"entity"`
	Key        string    `json:"key"`
	Label      string    `json:"label"`
	Type       string    `json:"type"`
	Required   bool      `json:"required"`
	Options    []string  `json:"options"`
	LinkEntity string    `json:"linkEntity"`
	SortOrder  int       `json:"sortOrder"`
	ShowInList bool      `json:"showInList"`
	Filterable bool      `json:"filterable"`
	Active     bool      `json:"active"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// DefinitionInput is used for create and update; nil pointers keep the stored value.
type DefinitionInput struct {
	Entity     *string   `json:"entity"`
	Key        *string   `json:"key"`
	Label      *string   `json:"label"`
	Type       *string   `json:"type"`
	Required   *bool     `json:"required"`
	Options    *[]string `json:"options"`
	LinkEntity *string   `json:"linkEntity"`
	SortOrder  *int      `json:"sortOrder"`
	ShowInList *bool     `json:"showInList"`
	Filterable *bool     `json:"filterable"`
	Active     *bool     `json:"active"`
}

const defCols = `id, entity, key, label, type, required, options, link_entity, sort_order, show_in_list, filterable, active, created_at, updated_at`

func scanDef(row pgx.Row) (Definition, error) {
	var d Definition
	err := row.Scan(&d.ID, &d.Entity, &d.Key, &d.Label, &d.Type, &d.Required, &d.Options, &d.LinkEntity,
		&d.SortOrder, &d.ShowInList, &d.Filterable, &d.Active, &d.CreatedAt, &d.UpdatedAt)
	return d, err
}

func loadDefs(ctx context.Context, q querier, entity string, includeInactive bool) ([]Definition, error) {
	rows, err := q.Query(ctx, `SELECT `+defCols+` FROM custom_field_definition
		WHERE ($1 = '' OR entity = $1) AND ($2 OR active) ORDER BY entity, sort_order, label`, entity, includeInactive)
	if err != nil {
		return nil, shared.Internal("Gagal membaca definisi custom field.", err)
	}
	defer rows.Close()
	out := []Definition{}
	for rows.Next() {
		d, err := scanDef(rows)
		if err != nil {
			return nil, shared.Internal("Gagal membaca definisi custom field.", err)
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ListDefinitions lists definitions for one entity (or all, for administrators).
func (s *Service) ListDefinitions(ctx context.Context, actor *auth.Actor, entity string, includeInactive bool) ([]Definition, error) {
	perms := []string{"admin_settings:view"}
	if entity != "" {
		e, ok := entities[entity]
		if !ok {
			return nil, shared.BadRequest("Entitas custom field tidak dikenal.")
		}
		perms = append(perms, e.resource+":view", e.resource+":create")
	}
	if err := auth.AuthorizeAny(actor, perms, ""); err != nil {
		return nil, err
	}
	return loadDefs(ctx, s.pool, entity, includeInactive)
}

func cleanOptions(in []string) ([]string, error) {
	out := []string{}
	for _, o := range in {
		o = strings.TrimSpace(o)
		if o == "" || slices.Contains(out, o) {
			continue
		}
		if len(o) > 200 {
			return nil, shared.BadRequest("Pilihan maksimal 200 karakter.")
		}
		out = append(out, o)
	}
	return out, nil
}

func checkDefinition(d *Definition) error {
	d.Label = strings.TrimSpace(d.Label)
	if d.Label == "" || len(d.Label) > 100 {
		return shared.BadRequest("Label wajib diisi (maks. 100 karakter).")
	}
	opts, err := cleanOptions(d.Options)
	if err != nil {
		return err
	}
	d.Options = opts
	if d.Type == "select" || d.Type == "multiselect" {
		if len(opts) == 0 {
			return shared.BadRequest("Tipe pilihan wajib memiliki daftar pilihan.")
		}
	} else if len(opts) > 0 {
		return shared.BadRequest("Daftar pilihan hanya untuk tipe pilihan.")
	}
	if d.Type == "link" {
		if _, ok := entities[d.LinkEntity]; !ok {
			return shared.BadRequest("Target tautan tidak dikenal.")
		}
	} else if d.LinkEntity != "" {
		return shared.BadRequest("linkEntity hanya untuk tipe tautan.")
	}
	return nil
}

func val[T any](p *T, fallback T) T {
	if p == nil {
		return fallback
	}
	return *p
}

// CreateDefinition adds a definition.
func (s *Service) CreateDefinition(ctx context.Context, actor *auth.Actor, in DefinitionInput, meta system.AuditMeta) (*Definition, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	d := Definition{
		Entity: val(in.Entity, ""), Key: strings.TrimSpace(val(in.Key, "")), Label: val(in.Label, ""),
		Type: val(in.Type, ""), Required: val(in.Required, false), Options: val(in.Options, nil),
		LinkEntity: val(in.LinkEntity, ""), SortOrder: val(in.SortOrder, 0),
		ShowInList: val(in.ShowInList, false), Filterable: val(in.Filterable, false),
	}
	if _, ok := entities[d.Entity]; !ok {
		return nil, shared.BadRequest("Entitas custom field tidak dikenal.")
	}
	if !keyPattern.MatchString(d.Key) {
		return nil, shared.BadRequest("Kunci harus huruf kecil, angka, atau garis bawah (2-49 karakter, diawali huruf).")
	}
	if !slices.Contains(fieldTypes, d.Type) {
		return nil, shared.BadRequest("Tipe custom field tidak dikenal.")
	}
	if err := checkDefinition(&d); err != nil {
		return nil, err
	}
	opts, _ := json.Marshal(d.Options)
	var out Definition
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = scanDef(tx.QueryRow(ctx, `
			INSERT INTO custom_field_definition (id, entity, key, label, type, required, options, link_entity, sort_order, show_in_list, filterable, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING `+defCols,
			shared.NewID("cfd"), d.Entity, d.Key, d.Label, d.Type, d.Required, opts, d.LinkEntity, d.SortOrder, d.ShowInList, d.Filterable, actor.ID))
		if err != nil {
			return err
		}
		return system.WriteAuditTx(ctx, tx, actor, "custom_field_create", "custom_field_definition", &out.ID, nil, nil, out, "", meta)
	})
	if err != nil {
		if code, _ := pgCode(err); code == "23505" {
			return nil, shared.Conflict("Kunci sudah dipakai pada entitas ini (termasuk field nonaktif).")
		}
		return nil, shared.Internal("Gagal menyimpan definisi custom field.", err)
	}
	return &out, nil
}

// UpdateDefinition changes presentation and activation; entity, key, type and link target are locked.
func (s *Service) UpdateDefinition(ctx context.Context, actor *auth.Actor, id string, in DefinitionInput, meta system.AuditMeta) (*Definition, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	var out Definition
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		before, err := scanDef(tx.QueryRow(ctx, `SELECT `+defCols+` FROM custom_field_definition WHERE id = $1 FOR UPDATE`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.NotFound("Definisi custom field tidak ditemukan.")
		}
		if err != nil {
			return err
		}
		if val(in.Type, before.Type) != before.Type {
			return shared.Conflict("Tipe field yang sudah ada tidak dapat diubah. Buat field baru.")
		}
		if val(in.Key, before.Key) != before.Key || val(in.Entity, before.Entity) != before.Entity ||
			val(in.LinkEntity, before.LinkEntity) != before.LinkEntity {
			return shared.Conflict("Kunci, entitas, dan target tautan tidak dapat diubah.")
		}
		d := before
		d.Label = val(in.Label, d.Label)
		d.Required = val(in.Required, d.Required)
		d.Options = val(in.Options, d.Options)
		d.SortOrder = val(in.SortOrder, d.SortOrder)
		d.ShowInList = val(in.ShowInList, d.ShowInList)
		d.Filterable = val(in.Filterable, d.Filterable)
		d.Active = val(in.Active, d.Active)
		if err := checkDefinition(&d); err != nil {
			return err
		}
		opts, _ := json.Marshal(d.Options)
		out, err = scanDef(tx.QueryRow(ctx, `
			UPDATE custom_field_definition SET label=$2, required=$3, options=$4, sort_order=$5, show_in_list=$6, filterable=$7, active=$8, updated_at=now()
			WHERE id=$1 RETURNING `+defCols, id, d.Label, d.Required, opts, d.SortOrder, d.ShowInList, d.Filterable, d.Active))
		if err != nil {
			return err
		}
		return system.WriteAuditTx(ctx, tx, actor, "custom_field_update", "custom_field_definition", &id, nil, before, out, "", meta)
	})
	if err != nil {
		if shared.AsAppError(err) != nil {
			return nil, err
		}
		return nil, shared.Internal("Gagal memperbarui definisi custom field.", err)
	}
	return &out, nil
}

// Values is the custom data of one record.
type Values struct {
	Custom     map[string]any    `json:"custom"`
	LinkLabels map[string]string `json:"linkLabels"`
	Locked     bool              `json:"locked"`
}

type record struct {
	id, code, label string
	branch, owner   *string
	status          *string
	custom          map[string]any
}

func decodeObject(raw []byte) (map[string]any, error) {
	out := map[string]any{}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&out); err != nil {
		return nil, err
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

func selectRecords(e entityDef) string {
	return fmt.Sprintf(`SELECT t.id, %s, %s, %s, %s, %s, t.custom FROM %s t`, e.code, e.label, e.branch, e.owner, e.status, e.table)
}

func scanRecord(row pgx.Row) (record, error) {
	var r record
	var raw []byte
	if err := row.Scan(&r.id, &r.code, &r.label, &r.branch, &r.owner, &r.status, &raw); err != nil {
		return r, err
	}
	var err error
	r.custom, err = decodeObject(raw)
	return r, err
}

// canSee applies the branch and owner restrictions of the underlying entity.
func canSee(actor *auth.Actor, entity string, r record) bool {
	if r.branch != nil && *r.branch != "" && !actor.HasBranch(*r.branch) {
		return false
	}
	if platform.IsOwnerScoped(actor) {
		switch entity {
		case "sales_order":
			return r.owner != nil && *r.owner == actor.ID
		case "party":
			return r.owner != nil && *r.owner == actor.ID
		}
	}
	return true
}

func loadRecord(ctx context.Context, q querier, actor *auth.Actor, entity, id string, lock bool) (record, error) {
	e := entities[entity]
	sql := selectRecords(e) + ` WHERE t.id = $1`
	if lock {
		sql += ` FOR UPDATE`
	}
	r, err := scanRecord(q.QueryRow(ctx, sql, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return r, shared.NotFound("Data tidak ditemukan.")
	}
	if err != nil {
		return r, shared.Internal("Gagal membaca data.", err)
	}
	if !canSee(actor, entity, r) {
		return r, shared.Forbidden("Anda tidak memiliki akses ke data ini.")
	}
	return r, nil
}

func authorizeEntity(actor *auth.Actor, entity, action string) error {
	e, ok := entities[entity]
	if !ok {
		return shared.BadRequest("Entitas custom field tidak dikenal.")
	}
	return auth.Authorize(actor, e.resource+":"+action, "")
}

func (r record) locked() bool { return r.status != nil && *r.status != "draft" }

func linkLabels(ctx context.Context, q querier, actor *auth.Actor, defs []Definition, custom map[string]any) map[string]string {
	out := map[string]string{}
	for _, d := range defs {
		id, _ := custom[d.Key].(string)
		if d.Type != "link" || id == "" {
			continue
		}
		out[d.Key] = "Tidak tersedia"
		if authorizeEntity(actor, d.LinkEntity, "view") == nil {
			if r, err := loadRecord(ctx, q, actor, d.LinkEntity, id, false); err == nil {
				out[d.Key] = r.label
			}
		}
	}
	return out
}

// GetValues reads the custom values of one record.
func (s *Service) GetValues(ctx context.Context, actor *auth.Actor, entity, id string) (*Values, error) {
	if err := authorizeEntity(actor, entity, "view"); err != nil {
		return nil, err
	}
	r, err := loadRecord(ctx, s.pool, actor, entity, id, false)
	if err != nil {
		return nil, err
	}
	defs, err := loadDefs(ctx, s.pool, entity, false)
	if err != nil {
		return nil, err
	}
	return &Values{Custom: activeOnly(defs, r.custom), LinkLabels: linkLabels(ctx, s.pool, actor, defs, r.custom), Locked: r.locked()}, nil
}

// ListValues reads the values of many records for list columns; unreadable records are omitted.
func (s *Service) ListValues(ctx context.Context, actor *auth.Actor, entity string, ids []string) (map[string]Values, error) {
	if err := authorizeEntity(actor, entity, "view"); err != nil {
		return nil, err
	}
	if len(ids) > 500 {
		return nil, shared.BadRequest("Maksimal 500 data per permintaan.")
	}
	defs, err := loadDefs(ctx, s.pool, entity, false)
	if err != nil {
		return nil, err
	}
	records, err := s.records(ctx, actor, entity, ` WHERE t.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	out := map[string]Values{}
	for _, r := range records {
		out[r.id] = Values{Custom: activeOnly(defs, r.custom), LinkLabels: linkLabels(ctx, s.pool, actor, defs, r.custom), Locked: r.locked()}
	}
	return out, nil
}

func (s *Service) records(ctx context.Context, actor *auth.Actor, entity, where string, args ...any) ([]record, error) {
	rows, err := s.pool.Query(ctx, selectRecords(entities[entity])+where, args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca data.", err)
	}
	defer rows.Close()
	out := []record{}
	for rows.Next() {
		r, err := scanRecord(rows)
		if err != nil {
			return nil, shared.Internal("Gagal membaca data.", err)
		}
		if canSee(actor, entity, r) {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// LinkOption is one selectable link target.
type LinkOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// LinkOptions lists targets the actor may link to.
func (s *Service) LinkOptions(ctx context.Context, actor *auth.Actor, entity, q string) ([]LinkOption, error) {
	if err := authorizeEntity(actor, entity, "view"); err != nil {
		return nil, err
	}
	e := entities[entity]
	records, err := s.records(ctx, actor, entity,
		` WHERE ($1 = '' OR strpos(lower(`+e.label+`), lower($1)) > 0) ORDER BY t.created_at DESC LIMIT 500`, strings.TrimSpace(q))
	if err != nil {
		return nil, err
	}
	out := []LinkOption{}
	for _, r := range records {
		out = append(out, LinkOption{ID: r.id, Label: r.label})
	}
	return out, nil
}

// ExportCSV renders records of an entity with one column per active custom field.
// An empty id exports every readable record.
func (s *Service) ExportCSV(ctx context.Context, actor *auth.Actor, entity, id string) ([]byte, error) {
	if err := authorizeEntity(actor, entity, "export"); err != nil {
		return nil, err
	}
	var records []record
	var err error
	if id != "" {
		var r record
		r, err = loadRecord(ctx, s.pool, actor, entity, id, false)
		records = []record{r}
	} else {
		records, err = s.records(ctx, actor, entity, ` ORDER BY t.created_at`)
	}
	if err != nil {
		return nil, err
	}
	defs, err := loadDefs(ctx, s.pool, entity, false)
	if err != nil {
		return nil, err
	}
	headers := []string{"Kode", "Nama"}
	for _, d := range defs {
		headers = append(headers, d.Label)
	}
	rows := [][]string{}
	for _, r := range records {
		labels := linkLabels(ctx, s.pool, actor, defs, r.custom)
		row := []string{r.code, r.label}
		for _, d := range defs {
			cell := ""
			switch v := r.custom[d.Key].(type) {
			case nil:
			case bool:
				cell = map[bool]string{true: "Ya", false: "Tidak"}[v]
			case []any:
				parts := []string{}
				for _, p := range v {
					parts = append(parts, fmt.Sprint(p))
				}
				cell = strings.Join(parts, "; ")
			default:
				cell = fmt.Sprint(v)
			}
			if label, ok := labels[d.Key]; ok {
				cell = label
			}
			row = append(row, cell)
		}
		rows = append(rows, row)
	}
	return shared.BuildSafeCSV(headers, rows)
}

func activeOnly(defs []Definition, custom map[string]any) map[string]any {
	out := map[string]any{}
	for _, d := range defs {
		if v, ok := custom[d.Key]; ok {
			out[d.Key] = v
		}
	}
	return out
}

func blank(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	}
	return false
}

func normalize(ctx context.Context, q querier, actor *auth.Actor, d Definition, v any) (any, error) {
	bad := func(msg string) (any, error) {
		return nil, shared.BadRequest(fmt.Sprintf("Field %q %s.", d.Label, msg))
	}
	switch d.Type {
	case "boolean":
		if b, ok := v.(bool); ok {
			return b, nil
		}
		return bad("harus bernilai ya atau tidak")
	case "number":
		var text string
		switch n := v.(type) {
		case string:
			text = strings.TrimSpace(n)
		case json.Number:
			text = n.String()
		}
		if !numberPattern.MatchString(text) {
			return bad("harus berupa angka desimal")
		}
		return text, nil
	case "multiselect":
		list, ok := v.([]any)
		if !ok {
			return bad("harus berupa daftar pilihan")
		}
		out := []any{}
		for _, item := range list {
			s, ok := item.(string)
			if !ok || !slices.Contains(d.Options, s) {
				return bad("berisi pilihan di luar daftar")
			}
			if !slices.Contains(out, any(s)) {
				out = append(out, s)
			}
		}
		return out, nil
	}
	s, ok := v.(string)
	if !ok {
		return bad("harus berupa teks")
	}
	switch d.Type {
	case "date":
		if _, err := time.Parse("2006-01-02", s); err != nil {
			return bad("harus berformat YYYY-MM-DD")
		}
	case "select":
		if !slices.Contains(d.Options, s) {
			return bad("berisi pilihan di luar daftar")
		}
	case "link":
		if authorizeEntity(actor, d.LinkEntity, "view") != nil {
			return bad("menaut ke data yang tidak boleh Anda akses")
		}
		if _, err := loadRecord(ctx, q, actor, d.LinkEntity, s, false); err != nil {
			return bad("menaut ke data yang tidak ada atau tidak dapat Anda akses")
		}
	}
	return s, nil
}

// merge validates input against the definitions and merges it over stored values.
// Keys absent from input are kept, null or empty clears, and values of inactive
// definitions are never touched.
func merge(ctx context.Context, q querier, actor *auth.Actor, defs []Definition, stored, input map[string]any) (map[string]any, error) {
	byKey := map[string]Definition{}
	for _, d := range defs {
		byKey[d.Key] = d
	}
	out := map[string]any{}
	for k, v := range stored {
		out[k] = v
	}
	for k, v := range input {
		d, ok := byKey[k]
		unchanged := reflect.DeepEqual(stored[k], v)
		switch {
		case !ok:
			if _, had := stored[k]; !had || !unchanged {
				return nil, shared.BadRequest(fmt.Sprintf("Custom field %q tidak dikenal.", k))
			}
		case blank(v):
			delete(out, k)
		case unchanged:
		default:
			n, err := normalize(ctx, q, actor, d, v)
			if err != nil {
				return nil, err
			}
			out[k] = n
		}
	}
	for _, d := range defs {
		if d.Required && blank(out[d.Key]) {
			return nil, shared.BadRequest(fmt.Sprintf("Field %q wajib diisi.", d.Label))
		}
	}
	return out, nil
}

var errTooLarge = shared.BadRequest("Isian tambahan melebihi batas 64 KB per data.")

var errLocked = shared.Conflict("Dokumen sudah bukan draf; isian tambahan ikut terkunci.")

func saveTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, entity string, r record, next map[string]any, meta system.AuditMeta) error {
	if reflect.DeepEqual(r.custom, next) {
		return nil
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE `+entities[entity].table+` SET custom = $2::jsonb, updated_at = now() WHERE id = $1`, r.id, string(raw)); err != nil {
		if code, constraint := pgCode(err); code == "23514" && strings.HasSuffix(constraint, "_custom_max_size") {
			return errTooLarge
		}
		return err
	}
	return system.WriteAuditTx(ctx, tx, actor, "custom_values_update", entity, &r.id, r.branch,
		map[string]any{"custom": r.custom}, map[string]any{"custom": next}, "", meta)
}

// SetValues validates and stores custom values of an existing record.
func (s *Service) SetValues(ctx context.Context, actor *auth.Actor, entity, id string, input map[string]any, meta system.AuditMeta) (*Values, error) {
	if err := s.store(ctx, actor, entity, id, input, false, meta); err != nil {
		return nil, err
	}
	return s.GetValues(ctx, actor, entity, id)
}

// store writes validated values. justCreated skips the owner restriction, because
// the actor's own domain call created the record a moment ago.
func (s *Service) store(ctx context.Context, actor *auth.Actor, entity, id string, input map[string]any, justCreated bool, meta system.AuditMeta) error {
	if err := authorizeEntity(actor, entity, "create"); err != nil {
		return err
	}
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		r, err := scanRecord(tx.QueryRow(ctx, selectRecords(entities[entity])+` WHERE t.id = $1 FOR UPDATE`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.NotFound("Data tidak ditemukan.")
		}
		if err != nil {
			return err
		}
		if !justCreated && !canSee(actor, entity, r) {
			return shared.Forbidden("Anda tidak memiliki akses ke data ini.")
		}
		if r.locked() {
			return errLocked
		}
		defs, err := loadDefs(ctx, tx, entity, false)
		if err != nil {
			return err
		}
		next, err := merge(ctx, tx, actor, defs, r.custom, input)
		if err != nil {
			return err
		}
		return saveTx(ctx, tx, actor, entity, r, next, meta)
	})
	if err != nil && shared.AsAppError(err) == nil {
		return shared.Internal("Gagal menyimpan isian tambahan.", err)
	}
	return err
}

// Pending is validated custom input waiting for its record to be saved by the
// entity's own domain function.
type Pending struct {
	entity  string
	input   map[string]any
	created bool
}

// Prepare checks the custom part of an entity create (id == "") or update request
// before the domain function runs, so that invalid input saves nothing. It returns
// nil when there is nothing to store, or when the request must be left to the
// domain function to reject (no permission, unknown record).
func (s *Service) Prepare(ctx context.Context, actor *auth.Actor, entity, id string, raw json.RawMessage) (*Pending, error) {
	if authorizeEntity(actor, entity, "create") != nil {
		return nil, nil
	}
	defs, err := loadDefs(ctx, s.pool, entity, false)
	if err != nil {
		return nil, err
	}
	input := map[string]any{}
	if len(raw) > 0 && string(raw) != "null" {
		if input, err = decodeObject(raw); err != nil {
			return nil, shared.BadRequest("custom harus berupa objek JSON.")
		}
	}
	if len(defs) == 0 && len(input) == 0 {
		return nil, nil
	}
	stored := map[string]any{}
	if id != "" {
		r, err := loadRecord(ctx, s.pool, actor, entity, id, false)
		if err != nil {
			return nil, nil
		}
		if r.locked() {
			if len(input) > 0 {
				return nil, errLocked
			}
			return nil, nil
		}
		stored = r.custom
	}
	next, err := merge(ctx, s.pool, actor, defs, stored, input)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		return nil, err
	}
	var fits bool
	if err := s.pool.QueryRow(ctx, `SELECT pg_column_size($1::jsonb) <= 65536`, string(encoded)).Scan(&fits); err != nil {
		return nil, shared.Internal("Gagal memeriksa ukuran isian tambahan.", err)
	}
	if !fits {
		return nil, errTooLarge
	}
	if len(input) == 0 {
		return nil, nil
	}
	return &Pending{entity: entity, input: input, created: id == ""}, nil
}

// Apply stores prepared values on the saved record.
func (s *Service) Apply(ctx context.Context, actor *auth.Actor, p *Pending, id string, meta system.AuditMeta) error {
	return s.store(ctx, actor, p.entity, id, p.input, p.created, meta)
}
