package master

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// PartyGroup represents a customer/supplier group with defaults (MD-14).
type PartyGroup struct {
	ID                   string    `json:"id"`
	Kind                 string    `json:"kind"`
	Code                 string    `json:"code"`
	Name                 string    `json:"name"`
	ParentID             *string   `json:"parentId"`
	DefaultPaymentTermID *string   `json:"defaultPaymentTermId"`
	DefaultPriceListID   *string   `json:"defaultPriceListId"`
	DefaultCreditLimit   string    `json:"defaultCreditLimit"`
	Active               bool      `json:"active"`
	CreatedAt            time.Time `json:"createdAt"`
	UpdatedAt            time.Time `json:"updatedAt"`
}

// Territory represents a sales/distribution territory (MD-14).
type Territory struct {
	ID        string    `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	ParentID  *string   `json:"parentId"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// PartyAddress represents an address belonging to a party.
type PartyAddress struct {
	ID          string    `json:"id"`
	PartyID     string    `json:"partyId"`
	Label       string    `json:"label"`
	AddressType string    `json:"addressType"`
	Address     string    `json:"address"`
	City        *string   `json:"city"`
	PostalCode  *string   `json:"postalCode"`
	IsDefault   bool      `json:"isDefault"`
	CreatedAt   time.Time `json:"createdAt"`
}

// PartyContact represents a contact person belonging to a party.
type PartyContact struct {
	ID        string    `json:"id"`
	PartyID   string    `json:"partyId"`
	Name      string    `json:"name"`
	RoleTitle *string   `json:"roleTitle"`
	Phone     *string   `json:"phone"`
	Email     *string   `json:"email"`
	IsPrimary bool      `json:"isPrimary"`
	CreatedAt time.Time `json:"createdAt"`
}

// Party represents a customer and/or supplier master record (MD-06, MD-14, MD-15).
type Party struct {
	ID            string         `json:"id"`
	Code          string         `json:"code"`
	Name          string         `json:"name"`
	IsCustomer    bool           `json:"isCustomer"`
	IsSupplier    bool           `json:"isSupplier"`
	GroupID       *string        `json:"groupId"`
	TerritoryID   *string        `json:"territoryId"`
	PaymentTermID *string        `json:"paymentTermId"`
	NPWP          *string        `json:"npwp"`
	NIK           *string        `json:"nik"`
	NITKU         *string        `json:"nitku"`
	TaxCategory   *string        `json:"taxCategory"`
	CreditLimit   string         `json:"creditLimit"`
	OwnerID       *string        `json:"ownerId"`
	BranchID      *string        `json:"branchId"`
	Active        bool           `json:"active"`
	Addresses     []PartyAddress `json:"addresses,omitempty"`
	Contacts      []PartyContact `json:"contacts,omitempty"`
	CreatedAt     time.Time      `json:"createdAt"`
	UpdatedAt     time.Time      `json:"updatedAt"`
}

// =========================================================================
// PartyGroup CRUD
// =========================================================================

type CreatePartyGroupInput struct {
	Kind                 string  `json:"kind"`
	Code                 string  `json:"code"`
	Name                 string  `json:"name"`
	ParentID             *string `json:"parentId"`
	DefaultPaymentTermID *string `json:"defaultPaymentTermId"`
	DefaultPriceListID   *string `json:"defaultPriceListId"`
	DefaultCreditLimit   string  `json:"defaultCreditLimit"`
	Active               *bool   `json:"active"`
}

type UpdatePartyGroupInput struct {
	Kind                 *string `json:"kind"`
	Name                 *string `json:"name"`
	ParentID             *string `json:"parentId"`
	DefaultPaymentTermID *string `json:"defaultPaymentTermId"`
	DefaultPriceListID   *string `json:"defaultPriceListId"`
	DefaultCreditLimit   *string `json:"defaultCreditLimit"`
	Active               *bool   `json:"active"`
}

func (s *Service) ListPartyGroups(ctx context.Context, actor *auth.Actor, kind string) ([]PartyGroup, error) {
	if err := auth.AuthorizeAny(actor, []string{"contacts:view", "sales_orders:view", "purchase_orders:view"}, ""); err != nil {
		return nil, err
	}
	where := ""
	args := []any{}
	if v := strings.TrimSpace(kind); v != "" {
		where = "WHERE kind = $1"
		args = append(args, v)
	}
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT id, kind, code, name, parent_id, default_payment_term_id, default_price_list_id, default_credit_limit::text, active, created_at, updated_at
		FROM party_group %s
		ORDER BY code ASC
	`, where), args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca grup kontak.", err)
	}
	defer rows.Close()

	out := []PartyGroup{}
	for rows.Next() {
		var g PartyGroup
		if err := rows.Scan(&g.ID, &g.Kind, &g.Code, &g.Name, &g.ParentID, &g.DefaultPaymentTermID, &g.DefaultPriceListID, &g.DefaultCreditLimit, &g.Active, &g.CreatedAt, &g.UpdatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai grup kontak.", err)
		}
		out = append(out, g)
	}
	return out, nil
}

func (s *Service) CreatePartyGroup(ctx context.Context, actor *auth.Actor, in CreatePartyGroupInput, meta system.AuditMeta) (*PartyGroup, error) {
	if err := auth.Authorize(actor, "contacts:create", ""); err != nil {
		return nil, err
	}
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = "both"
	}
	if kind != "customer" && kind != "supplier" && kind != "both" {
		return nil, shared.BadRequest("kind grup kontak harus 'customer', 'supplier', atau 'both'.")
	}
	code := strings.TrimSpace(in.Code)
	name := strings.TrimSpace(in.Name)
	if code == "" || name == "" {
		return nil, shared.BadRequest("Kode dan nama grup kontak wajib diisi.")
	}
	limitStr := "0.00"
	if strings.TrimSpace(in.DefaultCreditLimit) != "" {
		l, err := shared.ParseMoney(in.DefaultCreditLimit)
		if err != nil {
			return nil, err
		}
		if l.IsNegative() {
			return nil, shared.BadRequest("Limit kredit default tidak boleh negatif.")
		}
		limitStr = shared.FormatMoney(l)
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var g PartyGroup
	err = tx.QueryRow(ctx, `
		INSERT INTO party_group (id, kind, code, name, parent_id, default_payment_term_id, default_price_list_id, default_credit_limit, active)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9)
		RETURNING id, kind, code, name, parent_id, default_payment_term_id, default_price_list_id, default_credit_limit::text, active, created_at, updated_at
	`, shared.NewID("pgrp"), kind, code, name, trimPtr(in.ParentID), trimPtr(in.DefaultPaymentTermID), trimPtr(in.DefaultPriceListID), limitStr, active).Scan(
		&g.ID, &g.Kind, &g.Code, &g.Name, &g.ParentID, &g.DefaultPaymentTermID, &g.DefaultPriceListID, &g.DefaultCreditLimit, &g.Active, &g.CreatedAt, &g.UpdatedAt,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode grup kontak sudah digunakan.")
		}
		return nil, shared.Internal("Gagal membuat grup kontak.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "party_group_create", "party_group", &g.ID, nil, nil, g, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log grup kontak.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan grup kontak.", err)
	}
	return &g, nil
}

func (s *Service) UpdatePartyGroup(ctx context.Context, actor *auth.Actor, id string, in UpdatePartyGroupInput, meta system.AuditMeta) (*PartyGroup, error) {
	if err := auth.Authorize(actor, "contacts:create", ""); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var before PartyGroup
	err = tx.QueryRow(ctx, `
		SELECT id, kind, code, name, parent_id, default_payment_term_id, default_price_list_id, default_credit_limit::text, active, created_at, updated_at
		FROM party_group WHERE id = $1 FOR UPDATE
	`, id).Scan(&before.ID, &before.Kind, &before.Code, &before.Name, &before.ParentID, &before.DefaultPaymentTermID, &before.DefaultPriceListID, &before.DefaultCreditLimit, &before.Active, &before.CreatedAt, &before.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Grup kontak tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca grup kontak.", err)
	}

	kind := before.Kind
	if in.Kind != nil {
		v := strings.TrimSpace(*in.Kind)
		if v != "customer" && v != "supplier" && v != "both" {
			return nil, shared.BadRequest("kind grup kontak tidak valid.")
		}
		kind = v
	}
	name := before.Name
	if in.Name != nil {
		v := strings.TrimSpace(*in.Name)
		if v == "" {
			return nil, shared.BadRequest("Nama grup kontak tidak boleh kosong.")
		}
		name = v
	}
	parentID := before.ParentID
	if in.ParentID != nil {
		parentID = trimPtr(in.ParentID)
	}
	ptID := before.DefaultPaymentTermID
	if in.DefaultPaymentTermID != nil {
		ptID = trimPtr(in.DefaultPaymentTermID)
	}
	plID := before.DefaultPriceListID
	if in.DefaultPriceListID != nil {
		plID = trimPtr(in.DefaultPriceListID)
	}
	limitStr := before.DefaultCreditLimit
	if in.DefaultCreditLimit != nil {
		l, err := shared.ParseMoney(*in.DefaultCreditLimit)
		if err != nil {
			return nil, err
		}
		if l.IsNegative() {
			return nil, shared.BadRequest("Limit kredit default tidak boleh negatif.")
		}
		limitStr = shared.FormatMoney(l)
	}
	active := before.Active
	if in.Active != nil {
		active = *in.Active
	}

	var after PartyGroup
	err = tx.QueryRow(ctx, `
		UPDATE party_group
		SET kind = $2, name = $3, parent_id = $4, default_payment_term_id = $5,
		    default_price_list_id = $6, default_credit_limit = $7::numeric, active = $8, updated_at = now()
		WHERE id = $1
		RETURNING id, kind, code, name, parent_id, default_payment_term_id, default_price_list_id, default_credit_limit::text, active, created_at, updated_at
	`, id, kind, name, parentID, ptID, plID, limitStr, active).Scan(
		&after.ID, &after.Kind, &after.Code, &after.Name, &after.ParentID, &after.DefaultPaymentTermID, &after.DefaultPriceListID, &after.DefaultCreditLimit, &after.Active, &after.CreatedAt, &after.UpdatedAt,
	)
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui grup kontak.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "party_group_update", "party_group", &after.ID, nil, before, after, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log grup kontak.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan grup kontak.", err)
	}
	return &after, nil
}

// =========================================================================
// Territory CRUD
// =========================================================================

type CreateTerritoryInput struct {
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	ParentID *string `json:"parentId"`
	Active   *bool   `json:"active"`
}

type UpdateTerritoryInput struct {
	Name     *string `json:"name"`
	ParentID *string `json:"parentId"`
	Active   *bool   `json:"active"`
}

func (s *Service) ListTerritories(ctx context.Context, actor *auth.Actor) ([]Territory, error) {
	if err := auth.AuthorizeAny(actor, []string{"contacts:view", "sales_orders:view"}, ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, code, name, parent_id, active, created_at, updated_at
		FROM territory
		ORDER BY code ASC
	`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca wilayah.", err)
	}
	defer rows.Close()

	out := []Territory{}
	for rows.Next() {
		var t Territory
		if err := rows.Scan(&t.ID, &t.Code, &t.Name, &t.ParentID, &t.Active, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai wilayah.", err)
		}
		out = append(out, t)
	}
	return out, nil
}

func (s *Service) CreateTerritory(ctx context.Context, actor *auth.Actor, in CreateTerritoryInput, meta system.AuditMeta) (*Territory, error) {
	if err := auth.Authorize(actor, "contacts:create", ""); err != nil {
		return nil, err
	}
	code := strings.TrimSpace(in.Code)
	name := strings.TrimSpace(in.Name)
	if code == "" || name == "" {
		return nil, shared.BadRequest("Kode dan nama wilayah wajib diisi.")
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var t Territory
	err = tx.QueryRow(ctx, `
		INSERT INTO territory (id, code, name, parent_id, active)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, code, name, parent_id, active, created_at, updated_at
	`, shared.NewID("ter"), code, name, trimPtr(in.ParentID), active).Scan(&t.ID, &t.Code, &t.Name, &t.ParentID, &t.Active, &t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode wilayah sudah digunakan.")
		}
		return nil, shared.Internal("Gagal membuat wilayah.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "territory_create", "territory", &t.ID, nil, nil, t, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log wilayah.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan wilayah.", err)
	}
	return &t, nil
}

func (s *Service) UpdateTerritory(ctx context.Context, actor *auth.Actor, id string, in UpdateTerritoryInput, meta system.AuditMeta) (*Territory, error) {
	if err := auth.Authorize(actor, "contacts:create", ""); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var before Territory
	err = tx.QueryRow(ctx, `
		SELECT id, code, name, parent_id, active, created_at, updated_at
		FROM territory WHERE id = $1 FOR UPDATE
	`, id).Scan(&before.ID, &before.Code, &before.Name, &before.ParentID, &before.Active, &before.CreatedAt, &before.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Wilayah tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca wilayah.", err)
	}

	name := before.Name
	if in.Name != nil {
		v := strings.TrimSpace(*in.Name)
		if v == "" {
			return nil, shared.BadRequest("Nama wilayah tidak boleh kosong.")
		}
		name = v
	}
	parentID := before.ParentID
	if in.ParentID != nil {
		parentID = trimPtr(in.ParentID)
	}
	active := before.Active
	if in.Active != nil {
		active = *in.Active
	}

	var after Territory
	err = tx.QueryRow(ctx, `
		UPDATE territory
		SET name = $2, parent_id = $3, active = $4, updated_at = now()
		WHERE id = $1
		RETURNING id, code, name, parent_id, active, created_at, updated_at
	`, id, name, parentID, active).Scan(&after.ID, &after.Code, &after.Name, &after.ParentID, &after.Active, &after.CreatedAt, &after.UpdatedAt)
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui wilayah.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "territory_update", "territory", &after.ID, nil, before, after, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log wilayah.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan wilayah.", err)
	}
	return &after, nil
}

// =========================================================================
// Parties (Customer / Supplier)
// =========================================================================

type PartyFilter struct {
	Kind         string // "customer", "supplier", or ""
	GroupID      string
	TerritoryID  string
	Q            string
	Active       *bool
	OwnerScopeID string // ADM-21: if non-empty, only parties with owner_id == OwnerScopeID
	Limit        int
	Offset       int
	Filters      []shared.ListFilter
	SortBy       string
	SortDir      string
}

type PartyAddressInput struct {
	Label       string  `json:"label"`
	AddressType string  `json:"addressType"`
	Address     string  `json:"address"`
	City        *string `json:"city"`
	PostalCode  *string `json:"postalCode"`
	IsDefault   bool    `json:"isDefault"`
}

type PartyContactInput struct {
	Name      string  `json:"name"`
	RoleTitle *string `json:"roleTitle"`
	Phone     *string `json:"phone"`
	Email     *string `json:"email"`
	IsPrimary bool    `json:"isPrimary"`
}

type CreatePartyInput struct {
	Code          string              `json:"code"`
	Name          string              `json:"name"`
	IsCustomer    bool                `json:"isCustomer"`
	IsSupplier    bool                `json:"isSupplier"`
	GroupID       *string             `json:"groupId"`
	TerritoryID   *string             `json:"territoryId"`
	PaymentTermID *string             `json:"paymentTermId"`
	NPWP          *string             `json:"npwp"`
	NIK           *string             `json:"nik"`
	NITKU         *string             `json:"nitku"`
	TaxCategory   *string             `json:"taxCategory"`
	CreditLimit   string              `json:"creditLimit"`
	OwnerID       *string             `json:"ownerId"`
	BranchID      *string             `json:"branchId"`
	Active        *bool               `json:"active"`
	Addresses     []PartyAddressInput `json:"addresses"`
	Contacts      []PartyContactInput `json:"contacts"`
}

type UpdatePartyInput struct {
	Name          *string `json:"name"`
	IsCustomer    *bool   `json:"isCustomer"`
	IsSupplier    *bool   `json:"isSupplier"`
	GroupID       *string `json:"groupId"`
	TerritoryID   *string `json:"territoryId"`
	PaymentTermID *string `json:"paymentTermId"`
	NPWP          *string `json:"npwp"`
	NIK           *string `json:"nik"`
	NITKU         *string `json:"nitku"`
	TaxCategory   *string `json:"taxCategory"`
	CreditLimit   *string `json:"creditLimit"`
	OwnerID       *string `json:"ownerId"`
	BranchID      *string `json:"branchId"`
	Active        *bool   `json:"active"`
}

const partySelectCols = `
	id, code, name, is_customer, is_supplier, group_id, territory_id, payment_term_id,
	npwp, nik, nitku, tax_category, credit_limit::text, owner_id, branch_id, active,
	created_at, updated_at
`

func scanParty(row pgx.Row) (Party, error) {
	var p Party
	err := row.Scan(
		&p.ID, &p.Code, &p.Name, &p.IsCustomer, &p.IsSupplier, &p.GroupID, &p.TerritoryID, &p.PaymentTermID,
		&p.NPWP, &p.NIK, &p.NITKU, &p.TaxCategory, &p.CreditLimit, &p.OwnerID, &p.BranchID, &p.Active,
		&p.CreatedAt, &p.UpdatedAt,
	)
	return p, err
}

func buildPartyWhere(f PartyFilter) (string, []any, int) {
	where := "WHERE 1=1"
	args := []any{}
	idx := 1

	switch strings.TrimSpace(f.Kind) {
	case "customer":
		where += " AND is_customer = true"
	case "supplier":
		where += " AND is_supplier = true"
	}
	if v := strings.TrimSpace(f.GroupID); v != "" {
		where += fmt.Sprintf(" AND group_id = $%d", idx)
		args = append(args, v)
		idx++
	}
	if v := strings.TrimSpace(f.TerritoryID); v != "" {
		where += fmt.Sprintf(" AND territory_id = $%d", idx)
		args = append(args, v)
		idx++
	}
	if f.Active != nil {
		where += fmt.Sprintf(" AND active = $%d", idx)
		args = append(args, *f.Active)
		idx++
	}
	if v := strings.TrimSpace(f.OwnerScopeID); v != "" {
		where += fmt.Sprintf(" AND owner_id = $%d", idx)
		args = append(args, v)
		idx++
	}
	if v := strings.TrimSpace(f.Q); v != "" {
		where += fmt.Sprintf(" AND (code ILIKE $%d OR name ILIKE $%d OR COALESCE(npwp,'') ILIKE $%d)", idx, idx, idx)
		args = append(args, "%"+v+"%")
		idx++
	}
	return where, args, idx
}

func (s *Service) ListParties(ctx context.Context, actor *auth.Actor, f PartyFilter) ([]Party, int, error) {
	if err := auth.AuthorizeAny(actor, []string{"contacts:view", "sales_orders:view", "purchase_orders:view", "invoices_payments:view"}, ""); err != nil {
		return nil, 0, err
	}
	limit, offset := normalizePagination(f.Limit, f.Offset)
	where, args, idx := buildPartyWhere(f)
	extraSQL, extraArgs, nextIdx, err := shared.BuildFilterSQL(f.Filters, map[string]shared.FilterFieldSpec{
		"code":       {Column: "code", Type: shared.FieldText},
		"name":       {Column: "name", Type: shared.FieldText},
		"branchId":   {Column: "branch_id", Type: shared.FieldText},
		"isCustomer": {Column: "is_customer", Type: shared.FieldBool},
		"isSupplier": {Column: "is_supplier", Type: shared.FieldBool},
		"active":     {Column: "active", Type: shared.FieldBool},
		"email":      {Column: "email", Type: shared.FieldText},
		"phone":      {Column: "phone", Type: shared.FieldText},
		"createdAt":  {Column: "created_at", Type: shared.FieldTimestamp},
		"updatedAt":  {Column: "updated_at", Type: shared.FieldTimestamp},
	}, idx)
	if err != nil {
		return nil, 0, err
	}
	where += extraSQL
	args = append(args, extraArgs...)
	idx = nextIdx
	orderSQL, err := shared.BuildSortSQL(f.SortBy, f.SortDir, map[string]string{
		"code":      "code",
		"name":      "name",
		"active":    "active",
		"createdAt": "created_at",
		"updatedAt": "updated_at",
	}, "code ASC")
	if err != nil {
		return nil, 0, err
	}

	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM party "+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung jumlah kontak.", err)
	}

	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT %s FROM party %s
		ORDER BY %s
		LIMIT $%d OFFSET $%d
	`, partySelectCols, where, orderSQL, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar kontak.", err)
	}
	defer rows.Close()

	out := []Party{}
	for rows.Next() {
		p, err := scanParty(rows)
		if err != nil {
			return nil, 0, shared.Internal("Gagal memindai kontak.", err)
		}
		out = append(out, p)
	}
	return out, total, nil
}

func (s *Service) GetPartyByID(ctx context.Context, actor *auth.Actor, id string, ownerScopeID string) (*Party, error) {
	if err := auth.AuthorizeAny(actor, []string{"contacts:view", "sales_orders:view", "purchase_orders:view", "invoices_payments:view"}, ""); err != nil {
		return nil, err
	}
	p, err := scanParty(s.pool.QueryRow(ctx, `SELECT `+partySelectCols+` FROM party WHERE id = $1`, strings.TrimSpace(id)))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Kontak tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca kontak.", err)
	}
	if strings.TrimSpace(ownerScopeID) != "" {
		if p.OwnerID == nil || *p.OwnerID != strings.TrimSpace(ownerScopeID) {
			return nil, shared.Forbidden("Anda tidak memiliki akses ke kontak ini.")
		}
	}

	aRows, err := s.pool.Query(ctx, `
		SELECT id, party_id, label, address_type, address, city, postal_code, is_default, created_at
		FROM party_address WHERE party_id = $1 ORDER BY is_default DESC, created_at ASC
	`, p.ID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca alamat kontak.", err)
	}
	p.Addresses = []PartyAddress{}
	for aRows.Next() {
		var a PartyAddress
		if err := aRows.Scan(&a.ID, &a.PartyID, &a.Label, &a.AddressType, &a.Address, &a.City, &a.PostalCode, &a.IsDefault, &a.CreatedAt); err != nil {
			aRows.Close()
			return nil, shared.Internal("Gagal memindai alamat kontak.", err)
		}
		p.Addresses = append(p.Addresses, a)
	}
	aRows.Close()

	cRows, err := s.pool.Query(ctx, `
		SELECT id, party_id, name, role_title, phone, email, is_primary, created_at
		FROM party_contact WHERE party_id = $1 ORDER BY is_primary DESC, created_at ASC
	`, p.ID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca narahubung kontak.", err)
	}
	p.Contacts = []PartyContact{}
	for cRows.Next() {
		var c PartyContact
		if err := cRows.Scan(&c.ID, &c.PartyID, &c.Name, &c.RoleTitle, &c.Phone, &c.Email, &c.IsPrimary, &c.CreatedAt); err != nil {
			cRows.Close()
			return nil, shared.Internal("Gagal memindai narahubung kontak.", err)
		}
		p.Contacts = append(p.Contacts, c)
	}
	cRows.Close()

	return &p, nil
}

func (s *Service) CreateParty(ctx context.Context, actor *auth.Actor, in CreatePartyInput, meta system.AuditMeta) (*Party, error) {
	if err := auth.Authorize(actor, "contacts:create", derefString(in.BranchID)); err != nil {
		return nil, err
	}
	code := strings.TrimSpace(in.Code)
	name := strings.TrimSpace(in.Name)
	if code == "" || name == "" {
		return nil, shared.BadRequest("Kode dan nama kontak wajib diisi.")
	}
	if !in.IsCustomer && !in.IsSupplier {
		return nil, shared.BadRequest("Kontak harus berupa pelanggan (isCustomer) dan/atau pemasok (isSupplier).")
	}
	// A-20: validasi digit NPWP (15/16), NIK (16), NITKU (22) bila diisi.
	if err := validatePartyTaxIDs(in.NPWP, in.NIK, in.NITKU); err != nil {
		return nil, err
	}
	limitStr := "0.00"
	if strings.TrimSpace(in.CreditLimit) != "" {
		l, err := shared.ParseMoney(in.CreditLimit)
		if err != nil {
			return nil, err
		}
		if l.IsNegative() {
			return nil, shared.BadRequest("Limit kredit tidak boleh negatif.")
		}
		limitStr = shared.FormatMoney(l)
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	p, err := scanParty(tx.QueryRow(ctx, `
		INSERT INTO party (
			id, code, name, is_customer, is_supplier, group_id, territory_id, payment_term_id,
			npwp, nik, nitku, tax_category, credit_limit, owner_id, branch_id, active
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8,
			$9, $10, $11, $12, $13::numeric, $14, $15, $16
		)
		RETURNING `+partySelectCols,
		shared.NewID("pty"), code, name, in.IsCustomer, in.IsSupplier,
		trimPtr(in.GroupID), trimPtr(in.TerritoryID), trimPtr(in.PaymentTermID),
		trimPtr(in.NPWP), trimPtr(in.NIK), trimPtr(in.NITKU), trimPtr(in.TaxCategory),
		limitStr, trimPtr(in.OwnerID), trimPtr(in.BranchID), active,
	))
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode kontak sudah digunakan.")
		}
		if isForeignKeyViolation(err) {
			return nil, shared.BadRequest("Referensi grup, wilayah, termin, pemilik, atau cabang tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membuat kontak.", err)
	}

	p.Addresses = []PartyAddress{}
	for _, a := range in.Addresses {
		addrType := strings.TrimSpace(a.AddressType)
		if addrType == "" {
			addrType = "billing"
		}
		var saved PartyAddress
		err = tx.QueryRow(ctx, `
			INSERT INTO party_address (id, party_id, label, address_type, address, city, postal_code, is_default)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			RETURNING id, party_id, label, address_type, address, city, postal_code, is_default, created_at
		`, shared.NewID("paddr"), p.ID, strings.TrimSpace(a.Label), addrType, strings.TrimSpace(a.Address), trimPtr(a.City), trimPtr(a.PostalCode), a.IsDefault).Scan(
			&saved.ID, &saved.PartyID, &saved.Label, &saved.AddressType, &saved.Address, &saved.City, &saved.PostalCode, &saved.IsDefault, &saved.CreatedAt,
		)
		if err != nil {
			return nil, shared.Internal("Gagal menyimpan alamat kontak.", err)
		}
		p.Addresses = append(p.Addresses, saved)
	}

	p.Contacts = []PartyContact{}
	for _, c := range in.Contacts {
		var saved PartyContact
		err = tx.QueryRow(ctx, `
			INSERT INTO party_contact (id, party_id, name, role_title, phone, email, is_primary)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
			RETURNING id, party_id, name, role_title, phone, email, is_primary, created_at
		`, shared.NewID("pcon"), p.ID, strings.TrimSpace(c.Name), trimPtr(c.RoleTitle), trimPtr(c.Phone), trimPtr(c.Email), c.IsPrimary).Scan(
			&saved.ID, &saved.PartyID, &saved.Name, &saved.RoleTitle, &saved.Phone, &saved.Email, &saved.IsPrimary, &saved.CreatedAt,
		)
		if err != nil {
			return nil, shared.Internal("Gagal menyimpan narahubung kontak.", err)
		}
		p.Contacts = append(p.Contacts, saved)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "party_create", "party", &p.ID, p.BranchID, nil, p, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log kontak.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan kontak.", err)
	}
	return &p, nil
}

func (s *Service) UpdateParty(ctx context.Context, actor *auth.Actor, id string, in UpdatePartyInput, meta system.AuditMeta) (*Party, error) {
	id = strings.TrimSpace(id)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	before, err := scanParty(tx.QueryRow(ctx, `SELECT `+partySelectCols+` FROM party WHERE id = $1 FOR UPDATE`, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Kontak tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca kontak.", err)
	}

	branchID := derefString(before.BranchID)
	if err := auth.Authorize(actor, "contacts:create", branchID); err != nil {
		return nil, err
	}

	name := before.Name
	if in.Name != nil {
		v := strings.TrimSpace(*in.Name)
		if v == "" {
			return nil, shared.BadRequest("Nama kontak tidak boleh kosong.")
		}
		name = v
	}
	isCustomer := before.IsCustomer
	if in.IsCustomer != nil {
		isCustomer = *in.IsCustomer
	}
	isSupplier := before.IsSupplier
	if in.IsSupplier != nil {
		isSupplier = *in.IsSupplier
	}
	if !isCustomer && !isSupplier {
		return nil, shared.BadRequest("Kontak harus berupa pelanggan dan/atau pemasok.")
	}
	groupID := before.GroupID
	if in.GroupID != nil {
		groupID = trimPtr(in.GroupID)
	}
	territoryID := before.TerritoryID
	if in.TerritoryID != nil {
		territoryID = trimPtr(in.TerritoryID)
	}
	paymentTermID := before.PaymentTermID
	if in.PaymentTermID != nil {
		paymentTermID = trimPtr(in.PaymentTermID)
	}
	npwp := before.NPWP
	if in.NPWP != nil {
		npwp = trimPtr(in.NPWP)
	}
	nik := before.NIK
	if in.NIK != nil {
		nik = trimPtr(in.NIK)
	}
	nitku := before.NITKU
	if in.NITKU != nil {
		nitku = trimPtr(in.NITKU)
	}
	if err := validatePartyTaxIDs(npwp, nik, nitku); err != nil {
		return nil, err
	}
	taxCategory := before.TaxCategory
	if in.TaxCategory != nil {
		taxCategory = trimPtr(in.TaxCategory)
	}
	creditLimit := before.CreditLimit
	if in.CreditLimit != nil {
		l, err := shared.ParseMoney(*in.CreditLimit)
		if err != nil {
			return nil, err
		}
		if l.IsNegative() {
			return nil, shared.BadRequest("Limit kredit tidak boleh negatif.")
		}
		creditLimit = shared.FormatMoney(l)
	}
	ownerID := before.OwnerID
	if in.OwnerID != nil {
		ownerID = trimPtr(in.OwnerID)
	}
	newBranchID := before.BranchID
	if in.BranchID != nil {
		newBranchID = trimPtr(in.BranchID)
		if newBranchID != nil {
			if err := auth.Authorize(actor, "contacts:create", *newBranchID); err != nil {
				return nil, err
			}
		}
	}
	active := before.Active
	if in.Active != nil {
		active = *in.Active
	}

	after, err := scanParty(tx.QueryRow(ctx, `
		UPDATE party
		SET name = $2, is_customer = $3, is_supplier = $4, group_id = $5, territory_id = $6,
		    payment_term_id = $7, npwp = $8, nik = $9, nitku = $10, tax_category = $11,
		    credit_limit = $12::numeric, owner_id = $13, branch_id = $14, active = $15, updated_at = now()
		WHERE id = $1
		RETURNING `+partySelectCols,
		id, name, isCustomer, isSupplier, groupID, territoryID,
		paymentTermID, npwp, nik, nitku, taxCategory,
		creditLimit, ownerID, newBranchID, active,
	))
	if err != nil {
		if isForeignKeyViolation(err) {
			return nil, shared.BadRequest("Referensi grup, wilayah, termin, pemilik, atau cabang tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal memperbarui kontak.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "party_update", "party", &after.ID, after.BranchID, before, after, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log kontak.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan kontak.", err)
	}
	return &after, nil
}

func (s *Service) ExportPartiesCSV(ctx context.Context, actor *auth.Actor, f PartyFilter) ([]byte, error) {
	if err := auth.Authorize(actor, "contacts:export", ""); err != nil {
		return nil, err
	}
	where, args, _ := buildPartyWhere(f)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT %s FROM party %s
		ORDER BY code ASC
	`, partySelectCols, where), args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca kontak untuk ekspor.", err)
	}
	defer rows.Close()

	headers := []string{"Kode", "Nama", "Pelanggan", "Pemasok", "NPWP", "NIK", "NITKU", "Limit Kredit", "Aktif"}
	data := [][]string{}
	for rows.Next() {
		p, err := scanParty(rows)
		if err != nil {
			return nil, shared.Internal("Gagal memindai kontak untuk ekspor.", err)
		}
		cust := "Tidak"
		if p.IsCustomer {
			cust = "Ya"
		}
		supp := "Tidak"
		if p.IsSupplier {
			supp = "Ya"
		}
		act := "Tidak"
		if p.Active {
			act = "Ya"
		}
		data = append(data, []string{
			p.Code, p.Name, cust, supp,
			derefString(p.NPWP), derefString(p.NIK), derefString(p.NITKU),
			p.CreditLimit, act,
		})
	}
	b, err := shared.BuildSafeCSV(headers, data)
	if err != nil {
		return nil, shared.Internal("Gagal membentuk CSV kontak.", err)
	}
	return b, nil
}

// validatePartyTaxIDs validates Indonesian NPWP (15/16 digits), NIK (16 digits), and NITKU (22 digits) (A-20).
func validatePartyTaxIDs(npwp, nik, nitku *string) error {
	digitsOnly := func(s string) (int, bool) {
		n := 0
		for _, r := range s {
			switch {
			case r >= '0' && r <= '9':
				n++
			case r == '.' || r == '-' || r == ' ':
				// allowed formatting separators
			default:
				return 0, false
			}
		}
		return n, true
	}
	if npwp != nil && *npwp != "" {
		n, ok := digitsOnly(*npwp)
		if !ok || (n != 15 && n != 16) {
			return shared.BadRequest("NPWP harus terdiri dari 15 atau 16 digit angka.")
		}
	}
	if nik != nil && *nik != "" {
		n, ok := digitsOnly(*nik)
		if !ok || n != 16 {
			return shared.BadRequest("NIK harus terdiri dari 16 digit angka.")
		}
	}
	if nitku != nil && *nitku != "" {
		n, ok := digitsOnly(*nitku)
		if !ok || n != 22 {
			return shared.BadRequest("NITKU harus terdiri dari 22 digit angka.")
		}
	}
	return nil
}
