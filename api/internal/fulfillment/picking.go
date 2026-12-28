package fulfillment

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// PickList represents a warehouse picking & packing document (SAL-17).
type PickList struct {
	ID            string           `json:"id"`
	Number        *string          `json:"number"`
	BranchID      string           `json:"branchId"`
	BranchCode    string           `json:"branchCode,omitempty"`
	WarehouseID   string           `json:"warehouseId"`
	WarehouseName string           `json:"warehouseName,omitempty"`
	SalesOrderID  *string          `json:"salesOrderId"`
	SalesOrderNo  *string          `json:"salesOrderNumber,omitempty"`
	DocDate       string           `json:"docDate"`
	Status        string           `json:"status"`
	Version       int              `json:"version"`
	PickerName    *string          `json:"pickerName"`
	Notes         *string          `json:"notes"`
	CreatedBy     string           `json:"createdBy"`
	ConfirmedBy   *string          `json:"confirmedBy"`
	ConfirmedAt   *time.Time       `json:"confirmedAt"`
	PackedAt      *time.Time       `json:"packedAt"`
	CreatedAt     time.Time        `json:"createdAt"`
	UpdatedAt     time.Time        `json:"updatedAt"`
	Lines         []PickListLine   `json:"lines"`
	Packages      []PackingPackage `json:"packages"`
}

// PickListLine represents one item line on a pick list.
type PickListLine struct {
	ID               string  `json:"id"`
	PickListID       string  `json:"pickListId"`
	LineNo           int     `json:"lineNo"`
	SalesOrderLineID *string `json:"salesOrderLineId"`
	ItemID           string  `json:"itemId"`
	SKU              string  `json:"sku,omitempty"`
	ItemName         string  `json:"itemName,omitempty"`
	UOMID            string  `json:"uomId"`
	UOMCode          string  `json:"uomCode,omitempty"`
	RequestedQty     string  `json:"requestedQty"`
	PickedQty        string  `json:"pickedQty"`
	BatchNo          *string `json:"batchNo"`
	SerialNo         *string `json:"serialNo"`
	LocationCode     *string `json:"locationCode"`
}

// PackingPackage represents a parcel/box produced when packing a pick list.
type PackingPackage struct {
	ID         string  `json:"id"`
	PickListID string  `json:"pickListId"`
	PackageNo  string  `json:"packageNo"`
	WeightKG   string  `json:"weightKg"`
	Dimensions *string `json:"dimensions"`
	Notes      *string `json:"notes"`
}

// PickListFilter filters ListPickLists.
type PickListFilter struct {
	BranchID    string
	WarehouseID string
	Status      string
	Query       string
	Limit       int
	Offset      int
}

// PickListLineInput is an input line for creating/updating a pick list.
type PickListLineInput struct {
	SalesOrderLineID string `json:"salesOrderLineId"`
	ItemID           string `json:"itemId"`
	UOMID            string `json:"uomId"`
	RequestedQty     string `json:"requestedQty"`
	PickedQty        string `json:"pickedQty"`
	BatchNo          string `json:"batchNo"`
	SerialNo         string `json:"serialNo"`
	LocationCode     string `json:"locationCode"`
}

// PickListInput creates or updates a pick list.
type PickListInput struct {
	BranchID     string              `json:"branchId"`
	WarehouseID  string              `json:"warehouseId"`
	SalesOrderID string              `json:"salesOrderId"`
	DocDate      string              `json:"docDate"`
	PickerName   string              `json:"pickerName"`
	Notes        string              `json:"notes"`
	Version      int                 `json:"version"`
	Lines        []PickListLineInput `json:"lines"`
}

// PackageInput describes a single package created during PackPickList.
type PackageInput struct {
	PackageNo  string `json:"packageNo"`
	WeightKG   string `json:"weightKg"`
	Dimensions string `json:"dimensions"`
	Notes      string `json:"notes"`
}

// ListPickLists returns pick lists scoped to the actor's accessible branches (SAL-17).
func (s *Service) ListPickLists(ctx context.Context, actor *auth.Actor, f PickListFilter) ([]PickList, int, error) {
	permissions := []string{"inventory:view", "delivery_notes:view"}
	if err := auth.AuthorizeAny(actor, permissions, strings.TrimSpace(f.BranchID)); err != nil {
		return nil, 0, err
	}
	allowedBranches := actor.AllowedBranchIDsForAny(permissions...)
	if len(allowedBranches) == 0 {
		return []PickList{}, 0, nil
	}
	limit, offset := normalizeLimitOffset(f.Limit, f.Offset)

	where := `pl.branch_id = ANY($1)`
	args := []any{allowedBranches}
	idx := 2
	if strings.TrimSpace(f.BranchID) != "" {
		where += ` AND pl.branch_id = $` + itoa(idx)
		args = append(args, strings.TrimSpace(f.BranchID))
		idx++
	}
	if strings.TrimSpace(f.WarehouseID) != "" {
		where += ` AND pl.warehouse_id = $` + itoa(idx)
		args = append(args, strings.TrimSpace(f.WarehouseID))
		idx++
	}
	if strings.TrimSpace(f.Status) != "" {
		where += ` AND pl.status = $` + itoa(idx)
		args = append(args, strings.TrimSpace(f.Status))
		idx++
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + q + "%"
		where += fmt.Sprintf(` AND (COALESCE(pl.number, '') ILIKE $%d OR COALESCE(pl.picker_name, '') ILIKE $%d OR COALESCE(pl.notes, '') ILIKE $%d)`, idx, idx, idx)
		args = append(args, like)
		idx++
	}

	var total int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM pick_list pl WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung daftar pick list.", err)
	}

	query := fmt.Sprintf(`
		SELECT pl.id, pl.number, pl.branch_id, b.code, pl.warehouse_id, w.name,
		       pl.sales_order_id, so.doc_number, pl.doc_date::text, pl.status, pl.version,
		       pl.picker_name, pl.notes, pl.created_by, pl.confirmed_by, pl.confirmed_at,
		       pl.packed_at, pl.created_at, pl.updated_at
		FROM pick_list pl
		JOIN branch b ON b.id = pl.branch_id
		JOIN warehouse w ON w.id = pl.warehouse_id
		LEFT JOIN sales_order so ON so.id = pl.sales_order_id
		WHERE %s
		ORDER BY pl.created_at DESC, pl.id DESC
		LIMIT $%d OFFSET $%d
	`, where, idx, idx+1)
	args = append(args, limit, offset)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal mengambil daftar pick list.", err)
	}
	defer rows.Close()

	items := make([]PickList, 0)
	for rows.Next() {
		var pl PickList
		if err := rows.Scan(
			&pl.ID, &pl.Number, &pl.BranchID, &pl.BranchCode, &pl.WarehouseID, &pl.WarehouseName,
			&pl.SalesOrderID, &pl.SalesOrderNo, &pl.DocDate, &pl.Status, &pl.Version,
			&pl.PickerName, &pl.Notes, &pl.CreatedBy, &pl.ConfirmedBy, &pl.ConfirmedAt,
			&pl.PackedAt, &pl.CreatedAt, &pl.UpdatedAt,
		); err != nil {
			return nil, 0, shared.Internal("Gagal membaca baris pick list.", err)
		}
		pl.Lines = []PickListLine{}
		pl.Packages = []PackingPackage{}
		items = append(items, pl)
	}
	return items, total, nil
}

// GetPickList returns a single pick list with its lines and packing packages (SAL-17).
func (s *Service) GetPickList(ctx context.Context, actor *auth.Actor, id string) (*PickList, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)
	pl, err := s.getPickListTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := auth.AuthorizeAny(actor, []string{"inventory:view", "delivery_notes:view"}, pl.BranchID); err != nil {
		return nil, err
	}
	return pl, nil
}

func (s *Service) getPickListTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, id string) (*PickList, error) {
	var pl PickList
	err := tx.QueryRow(ctx, `
		SELECT pl.id, pl.number, pl.branch_id, b.code, pl.warehouse_id, w.name,
		       pl.sales_order_id, so.doc_number, pl.doc_date::text, pl.status, pl.version,
		       pl.picker_name, pl.notes, pl.created_by, pl.confirmed_by, pl.confirmed_at,
		       pl.packed_at, pl.created_at, pl.updated_at
		FROM pick_list pl
		JOIN branch b ON b.id = pl.branch_id
		JOIN warehouse w ON w.id = pl.warehouse_id
		LEFT JOIN sales_order so ON so.id = pl.sales_order_id
		WHERE pl.id = $1
	`, id).Scan(
		&pl.ID, &pl.Number, &pl.BranchID, &pl.BranchCode, &pl.WarehouseID, &pl.WarehouseName,
		&pl.SalesOrderID, &pl.SalesOrderNo, &pl.DocDate, &pl.Status, &pl.Version,
		&pl.PickerName, &pl.Notes, &pl.CreatedBy, &pl.ConfirmedBy, &pl.ConfirmedAt,
		&pl.PackedAt, &pl.CreatedAt, &pl.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Pick list tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca pick list.", err)
	}
	if err := requireBranchAccess(actor, pl.BranchID); err != nil {
		return nil, err
	}

	lRows, err := tx.Query(ctx, `
		SELECT l.id, l.pick_list_id, l.line_no, l.sales_order_line_id, l.item_id,
		       i.sku, i.name, l.uom_id, u.code, l.requested_qty::text, l.picked_qty::text,
		       l.batch_no, l.serial_no, l.location_code
		FROM pick_list_line l
		JOIN item i ON i.id = l.item_id
		JOIN uom u ON u.id = l.uom_id
		WHERE l.pick_list_id = $1
		ORDER BY l.line_no ASC
	`, pl.ID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris pick list.", err)
	}
	defer lRows.Close()
	pl.Lines = make([]PickListLine, 0)
	for lRows.Next() {
		var l PickListLine
		if err := lRows.Scan(
			&l.ID, &l.PickListID, &l.LineNo, &l.SalesOrderLineID, &l.ItemID,
			&l.SKU, &l.ItemName, &l.UOMID, &l.UOMCode, &l.RequestedQty, &l.PickedQty,
			&l.BatchNo, &l.SerialNo, &l.LocationCode,
		); err != nil {
			return nil, shared.Internal("Gagal memindai baris pick list.", err)
		}
		pl.Lines = append(pl.Lines, l)
	}

	pRows, err := tx.Query(ctx, `
		SELECT id, pick_list_id, package_no, weight_kg::text, dimensions, notes
		FROM packing_package
		WHERE pick_list_id = $1
		ORDER BY package_no ASC
	`, pl.ID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca data kemasan.", err)
	}
	defer pRows.Close()
	pl.Packages = make([]PackingPackage, 0)
	for pRows.Next() {
		var pkg PackingPackage
		if err := pRows.Scan(&pkg.ID, &pkg.PickListID, &pkg.PackageNo, &pkg.WeightKG, &pkg.Dimensions, &pkg.Notes); err != nil {
			return nil, shared.Internal("Gagal memindai data kemasan.", err)
		}
		pl.Packages = append(pl.Packages, pkg)
	}

	return &pl, nil
}

// CreatePickList creates a new draft pick list, optionally copying lines from a sales order (SAL-17).
func (s *Service) CreatePickList(ctx context.Context, actor *auth.Actor, in PickListInput, meta system.AuditMeta) (*PickList, error) {
	in.BranchID = strings.TrimSpace(in.BranchID)
	in.WarehouseID = strings.TrimSpace(in.WarehouseID)
	in.SalesOrderID = strings.TrimSpace(in.SalesOrderID)
	in.DocDate = strings.TrimSpace(in.DocDate)
	if in.DocDate == "" {
		in.DocDate = shared.TodayDate(shared.DefaultTimezone)
	}
	if in.BranchID == "" || in.WarehouseID == "" {
		return nil, shared.BadRequest("Cabang dan gudang wajib diisi.")
	}
	if err := requireBranchAccess(actor, in.BranchID); err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	var whBranchID string
	if err := tx.QueryRow(ctx, `SELECT branch_id FROM warehouse WHERE id = $1`, in.WarehouseID).Scan(&whBranchID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Gudang tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal memverifikasi gudang.", err)
	}
	if whBranchID != in.BranchID {
		return nil, shared.BadRequest("Gudang tidak berada pada cabang yang dipilih.")
	}

	lines := in.Lines
	if len(lines) == 0 && in.SalesOrderID != "" {
		soRows, err := tx.Query(ctx, `
			SELECT sol.id, sol.item_id, sol.uom_id,
			       GREATEST(sol.qty - (sol.qty_delivered_base / NULLIF(sol.conversion_factor, 0)), 0)::numeric(20,6)::text
			FROM sales_order_line sol
			JOIN sales_order so ON so.id = sol.sales_order_id
			WHERE sol.sales_order_id = $1 AND so.branch_id = $2
			ORDER BY sol.line_no ASC
		`, in.SalesOrderID, in.BranchID)
		if err != nil {
			return nil, shared.Internal("Gagal membaca baris pesanan penjualan.", err)
		}
		for soRows.Next() {
			var solID, itemID, uomID, remQty string
			if err := soRows.Scan(&solID, &itemID, &uomID, &remQty); err != nil {
				soRows.Close()
				return nil, shared.Internal("Gagal memindai baris pesanan penjualan.", err)
			}
			d, err := decimal.NewFromString(remQty)
			if err == nil && d.IsPositive() {
				lines = append(lines, PickListLineInput{
					SalesOrderLineID: solID,
					ItemID:           itemID,
					UOMID:            uomID,
					RequestedQty:     shared.FormatQty(d),
				})
			}
		}
		soRows.Close()
	}

	if len(lines) == 0 {
		return nil, shared.BadRequest("Minimal satu baris barang wajib diisi.")
	}

	id := shared.NewID("pkl")
	num, err := system.NextDocNumberTx(ctx, tx, "pick_list", in.BranchID, in.DocDate)
	if err != nil || num == "" {
		num = fmt.Sprintf("PL-%s-%s", strings.ReplaceAll(in.DocDate, "-", ""), strings.ToUpper(id[len(id)-4:]))
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO pick_list (
			id, number, branch_id, warehouse_id, sales_order_id, doc_date,
			status, version, picker_name, notes, created_by
		) VALUES (
			$1, $2, $3, $4, $5, $6::date,
			'draft', 1, $7, $8, $9
		)
	`, id, num, in.BranchID, in.WarehouseID, emptyToNil(in.SalesOrderID), in.DocDate,
		emptyToNil(in.PickerName), emptyToNil(in.Notes), actor.ID); err != nil {
		return nil, shared.Internal("Gagal menyimpan pick list.", err)
	}

	if err := insertPickListLinesTx(ctx, tx, id, lines); err != nil {
		return nil, err
	}

	created, err := s.getPickListTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "create", "pick_list", &id, &in.BranchID, nil, created, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi pick list.", err)
	}
	return created, nil
}

// UpdatePickList updates a draft pick list and replaces its lines (SAL-17).
func (s *Service) UpdatePickList(ctx context.Context, actor *auth.Actor, id string, in PickListInput, meta system.AuditMeta) (*PickList, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	before, err := s.getPickListTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if before.Status != "draft" {
		return nil, shared.Conflict("Hanya pick list berstatus draft yang dapat diubah.")
	}
	if in.Version > 0 && in.Version != before.Version {
		return nil, shared.Conflict("Pick list telah diubah pengguna lain. Muat ulang data.")
	}
	if len(in.Lines) == 0 {
		return nil, shared.BadRequest("Minimal satu baris barang wajib diisi.")
	}

	docDate := strings.TrimSpace(in.DocDate)
	if docDate == "" {
		docDate = before.DocDate
	}

	if _, err := tx.Exec(ctx, `
		UPDATE pick_list
		SET doc_date = $2::date,
		    picker_name = $3,
		    notes = $4,
		    version = version + 1,
		    updated_at = now()
		WHERE id = $1
	`, id, docDate, emptyToNil(in.PickerName), emptyToNil(in.Notes)); err != nil {
		return nil, shared.Internal("Gagal memperbarui pick list.", err)
	}

	if _, err := tx.Exec(ctx, `DELETE FROM pick_list_line WHERE pick_list_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal menghapus baris lama pick list.", err)
	}
	if err := insertPickListLinesTx(ctx, tx, id, in.Lines); err != nil {
		return nil, err
	}

	after, err := s.getPickListTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "update", "pick_list", &id, &before.BranchID, before, after, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan pick list.", err)
	}
	return after, nil
}

func insertPickListLinesTx(ctx context.Context, tx pgx.Tx, pickListID string, lines []PickListLineInput) error {
	for i, l := range lines {
		itemID := strings.TrimSpace(l.ItemID)
		uomID := strings.TrimSpace(l.UOMID)
		if itemID == "" || uomID == "" {
			return shared.BadRequest(fmt.Sprintf("Baris %d: barang dan satuan wajib diisi.", i+1))
		}
		reqQty, err := shared.ParseQty(l.RequestedQty)
		if err != nil {
			return shared.BadRequest(fmt.Sprintf("Baris %d: kuantitas diminta tidak valid.", i+1))
		}
		if !reqQty.IsPositive() {
			return shared.BadRequest(fmt.Sprintf("Baris %d: kuantitas diminta harus lebih dari 0.", i+1))
		}
		pickedQty := decimal.Zero
		if strings.TrimSpace(l.PickedQty) != "" {
			pq, err := shared.ParseQty(l.PickedQty)
			if err != nil {
				return shared.BadRequest(fmt.Sprintf("Baris %d: kuantitas diambil tidak valid.", i+1))
			}
			if pq.IsNegative() {
				return shared.BadRequest(fmt.Sprintf("Baris %d: kuantitas diambil tidak boleh negatif.", i+1))
			}
			pickedQty = pq
		}

		lid := shared.NewID("pkll")
		if _, err := tx.Exec(ctx, `
			INSERT INTO pick_list_line (
				id, pick_list_id, line_no, sales_order_line_id, item_id, uom_id,
				requested_qty, picked_qty, batch_no, serial_no, location_code
			) VALUES (
				$1, $2, $3, $4, $5, $6,
				$7::numeric, $8::numeric, $9, $10, $11
			)
		`, lid, pickListID, i+1, emptyToNil(l.SalesOrderLineID), itemID, uomID,
			shared.FormatQty(reqQty), shared.FormatQty(pickedQty),
			emptyToNil(l.BatchNo), emptyToNil(l.SerialNo), emptyToNil(l.LocationCode)); err != nil {
			return shared.Internal("Gagal menyimpan baris pick list.", err)
		}
	}
	return nil
}

// ConfirmPickList transitions a pick list from draft -> picked (SAL-17).
// If pickedQty on a line is 0, it defaults to requestedQty.
func (s *Service) ConfirmPickList(ctx context.Context, actor *auth.Actor, id string, meta system.AuditMeta) (*PickList, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	before, err := s.getPickListTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if before.Status != "draft" {
		return nil, shared.Conflict("Hanya pick list berstatus draft yang dapat dikonfirmasi.")
	}
	if len(before.Lines) == 0 {
		return nil, shared.BadRequest("Pick list tidak memiliki baris barang.")
	}

	if _, err := tx.Exec(ctx, `
		UPDATE pick_list_line
		SET picked_qty = requested_qty
		WHERE pick_list_id = $1 AND picked_qty = 0
	`, id); err != nil {
		return nil, shared.Internal("Gagal memperbarui kuantitas ambil.", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE pick_list
		SET status = 'picked',
		    confirmed_by = $2,
		    confirmed_at = now(),
		    version = version + 1,
		    updated_at = now()
		WHERE id = $1
	`, id, actor.ID); err != nil {
		return nil, shared.Internal("Gagal mengonfirmasi pick list.", err)
	}

	after, err := s.getPickListTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "confirm", "pick_list", &id, &before.BranchID, before, after, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan konfirmasi pick list.", err)
	}
	return after, nil
}

// PackPickList transitions a pick list from picked -> packed and records packages[] (SAL-17).
func (s *Service) PackPickList(ctx context.Context, actor *auth.Actor, id string, packages []PackageInput, meta system.AuditMeta) (*PickList, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	before, err := s.getPickListTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if before.Status != "picked" {
		return nil, shared.Conflict("Hanya pick list berstatus picked yang dapat dikemas.")
	}
	if len(packages) == 0 {
		return nil, shared.BadRequest("Minimal satu data kemasan (package) wajib diisi.")
	}

	if _, err := tx.Exec(ctx, `DELETE FROM packing_package WHERE pick_list_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal membersihkan data kemasan sebelumnya.", err)
	}

	seenPkg := map[string]bool{}
	for i, pkg := range packages {
		pkgNo := strings.TrimSpace(pkg.PackageNo)
		if pkgNo == "" {
			pkgNo = fmt.Sprintf("PKG-%02d", i+1)
		}
		if seenPkg[pkgNo] {
			return nil, shared.BadRequest("Nomor kemasan duplikat: " + pkgNo)
		}
		seenPkg[pkgNo] = true

		weight := decimal.Zero
		if strings.TrimSpace(pkg.WeightKG) != "" {
			w, err := shared.ParseQty(pkg.WeightKG)
			if err != nil || w.IsNegative() {
				return nil, shared.BadRequest("Berat kemasan tidak valid pada " + pkgNo)
			}
			weight = w
		}

		pid := shared.NewID("pkg")
		if _, err := tx.Exec(ctx, `
			INSERT INTO packing_package (id, pick_list_id, package_no, weight_kg, dimensions, notes)
			VALUES ($1, $2, $3, $4::numeric, $5, $6)
		`, pid, id, pkgNo, shared.FormatQty(weight), emptyToNil(pkg.Dimensions), emptyToNil(pkg.Notes)); err != nil {
			if isUniqueViolation(err) {
				return nil, shared.Conflict("Nomor kemasan duplikat: " + pkgNo)
			}
			return nil, shared.Internal("Gagal menyimpan data kemasan.", err)
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE pick_list
		SET status = 'packed',
		    packed_at = now(),
		    version = version + 1,
		    updated_at = now()
		WHERE id = $1
	`, id); err != nil {
		return nil, shared.Internal("Gagal memperbarui status kemasan pick list.", err)
	}

	after, err := s.getPickListTx(ctx, tx, actor, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "pack", "pick_list", &id, &before.BranchID, before, after, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi kemasan.", err)
	}
	return after, nil
}

// PrintPickListLabelsHTML renders a printable HTML sheet of packing labels for a pick list (SAL-17).
func (s *Service) PrintPickListLabelsHTML(ctx context.Context, actor *auth.Actor, id string) ([]byte, error) {
	pl, err := s.GetPickList(ctx, actor, id)
	if err != nil {
		return nil, err
	}

	var b strings.Builder
	docNo := derefStr(pl.Number)
	if docNo == "" {
		docNo = pl.ID
	}

	b.WriteString(`<!DOCTYPE html><html lang="id"><head><meta charset="utf-8"><title>Label Kemasan - `)
	b.WriteString(escHTML(docNo))
	b.WriteString(`</title><style>
body{font-family:Inter,system-ui,-apple-system,sans-serif;color:#111827;margin:16px;font-size:12px;}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(280px,1fr));gap:12px;}
.label{border:1px solid #111827;border-radius:4px;padding:12px;page-break-inside:avoid;}
.title{font-size:14px;font-weight:700;margin-bottom:4px;}
.meta{color:#374151;font-size:11px;margin-bottom:8px;}
.barcode{margin:8px 0;text-align:center;}
.code{font-family:ui-monospace,monospace;font-size:12px;font-weight:600;text-align:center;letter-spacing:1px;}
.row{display:flex;justify-content:space-between;font-size:11px;margin-top:4px;border-top:1px dashed #d1d5db;padding-top:4px;}
@media print{body{margin:8mm;}}
</style></head><body><div class="grid">`)

	if len(pl.Packages) > 0 {
		totalPkg := len(pl.Packages)
		for i, pkg := range pl.Packages {
			code := docNo + "-" + pkg.PackageNo
			b.WriteString(`<div class="label">`)
			fmt.Fprintf(&b, `<div class="title">%s &middot; Koli %d/%d</div>`, escHTML(docNo), i+1, totalPkg)
			fmt.Fprintf(&b, `<div class="meta">Gudang: %s &middot; Cabang: %s`, escHTML(pl.WarehouseName), escHTML(pl.BranchCode))
			if pl.SalesOrderNo != nil && *pl.SalesOrderNo != "" {
				fmt.Fprintf(&b, ` &middot; SO: %s`, escHTML(*pl.SalesOrderNo))
			}
			b.WriteString(`</div>`)
			b.WriteString(`<div class="barcode">` + renderBarcodeSVG(code, 220, 48) + `</div>`)
			fmt.Fprintf(&b, `<div class="code">%s</div>`, escHTML(code))
			fmt.Fprintf(&b, `<div class="row"><span>Berat: %s kg</span><span>Dimensi: %s</span></div>`,
				escHTML(pkg.WeightKG), escHTML(derefStr(pkg.Dimensions)))
			if pkg.Notes != nil && strings.TrimSpace(*pkg.Notes) != "" {
				fmt.Fprintf(&b, `<div class="meta" style="margin-top:4px;margin-bottom:0;">Catatan: %s</div>`, escHTML(*pkg.Notes))
			}
			b.WriteString(`</div>`)
		}
	} else {
		b.WriteString(`<div class="label">`)
		fmt.Fprintf(&b, `<div class="title">%s</div>`, escHTML(docNo))
		fmt.Fprintf(&b, `<div class="meta">Gudang: %s &middot; Cabang: %s &middot; Status: %s</div>`,
			escHTML(pl.WarehouseName), escHTML(pl.BranchCode), escHTML(pl.Status))
		b.WriteString(`<div class="barcode">` + renderBarcodeSVG(docNo, 220, 48) + `</div>`)
		fmt.Fprintf(&b, `<div class="code">%s</div>`, escHTML(docNo))
		fmt.Fprintf(&b, `<div class="row"><span>Jumlah Baris: %d</span><span>Tanggal: %s</span></div>`,
			len(pl.Lines), escHTML(pl.DocDate))
		b.WriteString(`</div>`)
	}

	b.WriteString(`</div></body></html>`)
	return []byte(b.String()), nil
}
