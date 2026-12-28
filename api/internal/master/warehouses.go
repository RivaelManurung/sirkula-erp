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

var validWarehouseTypes = map[string]bool{
	"regular":    true,
	"transit":    true,
	"quarantine": true,
}

// Warehouse represents a branch-scoped storage warehouse (MD-02).
type Warehouse struct {
	ID             string    `json:"id"`
	BranchID       string    `json:"branchId"`
	Code           string    `json:"code"`
	Name           string    `json:"name"`
	Type           string    `json:"type"`
	StockAccountID *string   `json:"stockAccountId"`
	Active         bool      `json:"active"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

type WarehouseFilter struct {
	BranchID string
	Type     string
	Active   *bool
	Filters  []shared.ListFilter
	SortBy   string
	SortDir  string
}

type CreateWarehouseInput struct {
	BranchID       string  `json:"branchId"`
	Code           string  `json:"code"`
	Name           string  `json:"name"`
	Type           string  `json:"type"`
	StockAccountID *string `json:"stockAccountId"`
	Active         *bool   `json:"active"`
}

type UpdateWarehouseInput struct {
	BranchID       *string `json:"branchId"`
	Name           *string `json:"name"`
	Type           *string `json:"type"`
	StockAccountID *string `json:"stockAccountId"`
	Active         *bool   `json:"active"`
}

func (s *Service) ListWarehouses(ctx context.Context, actor *auth.Actor, f WarehouseFilter) ([]Warehouse, error) {
	branchFilter := strings.TrimSpace(f.BranchID)
	permissions := []string{"inventory:view", "items:view", "sales_orders:view", "purchase_orders:view", "deliveries:view", "goods_receipts:view", "pos:view", "admin_settings:view"}
	if err := auth.AuthorizeAny(actor, permissions, branchFilter); err != nil {
		return nil, err
	}

	where := "WHERE branch_id = ANY($1)"
	args := []any{actor.AllowedBranchIDsForAny(permissions...)}
	idx := 2

	if branchFilter != "" {
		where += fmt.Sprintf(" AND branch_id = $%d", idx)
		args = append(args, branchFilter)
		idx++
	}
	if v := strings.TrimSpace(f.Type); v != "" {
		where += fmt.Sprintf(" AND type = $%d", idx)
		args = append(args, v)
		idx++
	}
	if f.Active != nil {
		where += fmt.Sprintf(" AND active = $%d", idx)
		args = append(args, *f.Active)
		idx++
	}
	extraSQL, extraArgs, _, err := shared.BuildFilterSQL(f.Filters, map[string]shared.FilterFieldSpec{
		"code":      {Column: "code", Type: shared.FieldText},
		"name":      {Column: "name", Type: shared.FieldText},
		"branchId":  {Column: "branch_id", Type: shared.FieldText},
		"type":      {Column: "type", Type: shared.FieldText},
		"active":    {Column: "active", Type: shared.FieldBool},
		"createdAt": {Column: "created_at", Type: shared.FieldTimestamp},
		"updatedAt": {Column: "updated_at", Type: shared.FieldTimestamp},
	}, idx)
	if err != nil {
		return nil, err
	}
	where += extraSQL
	args = append(args, extraArgs...)
	orderSQL, err := shared.BuildSortSQL(f.SortBy, f.SortDir, map[string]string{
		"code":      "code",
		"name":      "name",
		"type":      "type",
		"active":    "active",
		"createdAt": "created_at",
		"updatedAt": "updated_at",
	}, "branch_id ASC, code ASC")
	if err != nil {
		return nil, err
	}

	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT id, branch_id, code, name, type, stock_account_id, active, created_at, updated_at
		FROM warehouse
		%s
		ORDER BY %s
	`, where, orderSQL), args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar gudang.", err)
	}
	defer rows.Close()

	out := []Warehouse{}
	for rows.Next() {
		var w Warehouse
		if err := rows.Scan(&w.ID, &w.BranchID, &w.Code, &w.Name, &w.Type, &w.StockAccountID, &w.Active, &w.CreatedAt, &w.UpdatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai gudang.", err)
		}
		out = append(out, w)
	}
	return out, nil
}

func (s *Service) CreateWarehouse(ctx context.Context, actor *auth.Actor, in CreateWarehouseInput, meta system.AuditMeta) (*Warehouse, error) {
	branchID := strings.TrimSpace(in.BranchID)
	if branchID == "" {
		return nil, shared.BadRequest("Cabang wajib dipilih.")
	}
	if err := auth.AuthorizeAny(actor, []string{"inventory:create", "admin_settings:create"}, branchID); err != nil {
		return nil, err
	}
	code := strings.TrimSpace(in.Code)
	name := strings.TrimSpace(in.Name)
	whType := strings.TrimSpace(in.Type)
	if whType == "" {
		whType = "regular"
	}
	if code == "" || name == "" {
		return nil, shared.BadRequest("Kode dan nama gudang wajib diisi.")
	}
	if !validWarehouseTypes[whType] {
		return nil, shared.BadRequest("Tipe gudang harus 'regular', 'transit', atau 'quarantine'.")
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

	if whType == "transit" && active {
		var existingCode string
		err = tx.QueryRow(ctx, `
			SELECT code FROM warehouse
			WHERE branch_id = $1 AND type = 'transit' AND active = true
			LIMIT 1
		`, branchID).Scan(&existingCode)
		if err == nil {
			return nil, shared.Conflict("Cabang ini sudah memiliki gudang transit aktif (" + existingCode + ").")
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.Internal("Gagal memeriksa gudang transit aktif.", err)
		}
	}

	var w Warehouse
	err = tx.QueryRow(ctx, `
		INSERT INTO warehouse (id, branch_id, code, name, type, stock_account_id, active)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, branch_id, code, name, type, stock_account_id, active, created_at, updated_at
	`, shared.NewID("wh"), branchID, code, name, whType, trimPtr(in.StockAccountID), active).Scan(
		&w.ID, &w.BranchID, &w.Code, &w.Name, &w.Type, &w.StockAccountID, &w.Active, &w.CreatedAt, &w.UpdatedAt,
	)
	if err != nil {
		if isUniqueViolation(err) {
			if strings.Contains(err.Error(), "idx_warehouse_one_transit_per_branch") {
				return nil, shared.Conflict("Setiap cabang hanya boleh memiliki 1 gudang transit aktif.")
			}
			return nil, shared.Conflict("Kode gudang sudah digunakan.")
		}
		if isForeignKeyViolation(err) {
			return nil, shared.BadRequest("Cabang atau akun stok tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membuat gudang.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "warehouse_create", "warehouse", &w.ID, &w.BranchID, nil, w, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log gudang.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan gudang.", err)
	}
	return &w, nil
}

func (s *Service) UpdateWarehouse(ctx context.Context, actor *auth.Actor, id string, in UpdateWarehouseInput, meta system.AuditMeta) (*Warehouse, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, shared.BadRequest("ID gudang wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var before Warehouse
	err = tx.QueryRow(ctx, `
		SELECT id, branch_id, code, name, type, stock_account_id, active, created_at, updated_at
		FROM warehouse
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(&before.ID, &before.BranchID, &before.Code, &before.Name, &before.Type, &before.StockAccountID, &before.Active, &before.CreatedAt, &before.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Gudang tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca gudang.", err)
	}

	if err := auth.AuthorizeAny(actor, []string{"inventory:create", "admin_settings:create"}, before.BranchID); err != nil {
		return nil, err
	}
	if in.BranchID != nil && strings.TrimSpace(*in.BranchID) != "" && strings.TrimSpace(*in.BranchID) != before.BranchID {
		return nil, shared.BadRequest("Cabang gudang tidak dapat diubah.")
	}

	name := before.Name
	if in.Name != nil {
		v := strings.TrimSpace(*in.Name)
		if v == "" {
			return nil, shared.BadRequest("Nama gudang tidak boleh kosong.")
		}
		name = v
	}
	whType := before.Type
	if in.Type != nil {
		v := strings.TrimSpace(*in.Type)
		if !validWarehouseTypes[v] {
			return nil, shared.BadRequest("Tipe gudang harus 'regular', 'transit', atau 'quarantine'.")
		}
		whType = v
	}
	stockAccID := before.StockAccountID
	if in.StockAccountID != nil {
		stockAccID = trimPtr(in.StockAccountID)
	}
	active := before.Active
	if in.Active != nil {
		active = *in.Active
	}

	// A-12: tolak menonaktifkan atau mengubah tipe gudang bila masih berisi saldo/reservasi.
	if (before.Active && !active) || whType != before.Type {
		var hasStock bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM stock_balance
				WHERE warehouse_id = $1 AND (qty <> 0 OR reserved_qty <> 0)
			)
		`, id).Scan(&hasStock); err != nil {
			return nil, shared.Internal("Gagal memeriksa saldo gudang.", err)
		}
		if hasStock {
			return nil, shared.Conflict("Gudang masih memiliki saldo stok atau reservasi aktif dan tidak dapat dinonaktifkan atau diubah tipenya.")
		}
	}

	if whType == "transit" && active && (before.Type != "transit" || !before.Active) {
		var existingCode string
		err = tx.QueryRow(ctx, `
			SELECT code FROM warehouse
			WHERE branch_id = $1 AND type = 'transit' AND active = true AND id <> $2
			LIMIT 1
		`, before.BranchID, id).Scan(&existingCode)
		if err == nil {
			return nil, shared.Conflict("Cabang ini sudah memiliki gudang transit aktif (" + existingCode + ").")
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.Internal("Gagal memeriksa gudang transit aktif.", err)
		}
	}

	var after Warehouse
	err = tx.QueryRow(ctx, `
		UPDATE warehouse
		SET name = $2, type = $3, stock_account_id = $4, active = $5, updated_at = now()
		WHERE id = $1
		RETURNING id, branch_id, code, name, type, stock_account_id, active, created_at, updated_at
	`, id, name, whType, stockAccID, active).Scan(
		&after.ID, &after.BranchID, &after.Code, &after.Name, &after.Type, &after.StockAccountID, &after.Active, &after.CreatedAt, &after.UpdatedAt,
	)
	if err != nil {
		if isUniqueViolation(err) && strings.Contains(err.Error(), "idx_warehouse_one_transit_per_branch") {
			return nil, shared.Conflict("Setiap cabang hanya boleh memiliki 1 gudang transit aktif.")
		}
		return nil, shared.Internal("Gagal memperbarui gudang.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "warehouse_update", "warehouse", &after.ID, &after.BranchID, before, after, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log gudang.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan gudang.", err)
	}
	return &after, nil
}
