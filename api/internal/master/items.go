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

// ItemCategory represents an item category (MD-03).
type ItemCategory struct {
	ID        string    `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	ParentID  *string   `json:"parentId"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// UOM represents a unit of measure (MD-04).
type UOM struct {
	ID            string    `json:"id"`
	Code          string    `json:"code"`
	Name          string    `json:"name"`
	IsIntegerOnly bool      `json:"isIntegerOnly"`
	Active        bool      `json:"active"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// ItemUOM represents a conversion factor between an item's UOM and its base UOM (MD-04).
type ItemUOM struct {
	ID               string `json:"id"`
	ItemID           string `json:"itemId"`
	UOMID            string `json:"uomId"`
	UOMCode          string `json:"uomCode,omitempty"`
	UOMName          string `json:"uomName,omitempty"`
	ConversionFactor string `json:"conversionFactor"`
}

// ItemBarcode represents a barcode mapped to an item and UOM (MD-05).
type ItemBarcode struct {
	ID        string    `json:"id"`
	ItemID    string    `json:"itemId"`
	UOMID     string    `json:"uomId"`
	UOMCode   string    `json:"uomCode,omitempty"`
	Barcode   string    `json:"barcode"`
	CreatedAt time.Time `json:"createdAt"`
}

// Item represents a master item (MD-03, MD-04, MD-05, MD-15).
// No cost fields are returned here because F1 item master does not store cost.
type Item struct {
	ID               string        `json:"id"`
	SKU              string        `json:"sku"`
	Name             string        `json:"name"`
	CategoryID       *string       `json:"categoryId"`
	ItemType         string        `json:"itemType"`
	BaseUOMID        string        `json:"baseUomId"`
	PurchaseUOMID    *string       `json:"purchaseUomId"`
	SalesUOMID       *string       `json:"salesUomId"`
	HasBatch         bool          `json:"hasBatch"`
	HasSerial        bool          `json:"hasSerial"`
	HasExpiry        bool          `json:"hasExpiry"`
	Brand            *string       `json:"brand"`
	Manufacturer     *string       `json:"manufacturer"`
	PartNumber       *string       `json:"partNumber"`
	Weight           *string       `json:"weight"`
	ShelfLifeDays    *int          `json:"shelfLifeDays"`
	LeadTimeDays     *int          `json:"leadTimeDays"`
	WarrantyDays     *int          `json:"warrantyDays"`
	TaxCategory      *string       `json:"taxCategory"`
	MinShelfLifeDays int           `json:"minShelfLifeDays"`
	IsTemplate       bool          `json:"isTemplate"`
	Active           bool          `json:"active"`
	UOMs             []ItemUOM     `json:"uoms,omitempty"`
	Barcodes         []ItemBarcode `json:"barcodes,omitempty"`
	CreatedAt        time.Time     `json:"createdAt"`
	UpdatedAt        time.Time     `json:"updatedAt"`
}

// =========================================================================
// ItemCategory CRUD
// =========================================================================

type CreateItemCategoryInput struct {
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	ParentID *string `json:"parentId"`
	Active   *bool   `json:"active"`
}

type UpdateItemCategoryInput struct {
	Name     *string `json:"name"`
	ParentID *string `json:"parentId"`
	Active   *bool   `json:"active"`
}

func (s *Service) ListItemCategories(ctx context.Context, actor *auth.Actor) ([]ItemCategory, error) {
	if err := auth.AuthorizeAny(actor, []string{"items:view", "inventory:view", "sales_orders:view", "purchase_orders:view", "pos:view"}, ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, code, name, parent_id, active, created_at, updated_at
		FROM item_category
		ORDER BY code ASC
	`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca kategori barang.", err)
	}
	defer rows.Close()

	out := []ItemCategory{}
	for rows.Next() {
		var c ItemCategory
		if err := rows.Scan(&c.ID, &c.Code, &c.Name, &c.ParentID, &c.Active, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai kategori barang.", err)
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *Service) CreateItemCategory(ctx context.Context, actor *auth.Actor, in CreateItemCategoryInput, meta system.AuditMeta) (*ItemCategory, error) {
	if err := auth.Authorize(actor, "items:create", ""); err != nil {
		return nil, err
	}
	code := strings.TrimSpace(in.Code)
	name := strings.TrimSpace(in.Name)
	if code == "" || name == "" {
		return nil, shared.BadRequest("Kode dan nama kategori barang wajib diisi.")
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

	var c ItemCategory
	err = tx.QueryRow(ctx, `
		INSERT INTO item_category (id, code, name, parent_id, active)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, code, name, parent_id, active, created_at, updated_at
	`, shared.NewID("icat"), code, name, trimPtr(in.ParentID), active).Scan(&c.ID, &c.Code, &c.Name, &c.ParentID, &c.Active, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode kategori barang sudah digunakan.")
		}
		if isForeignKeyViolation(err) {
			return nil, shared.BadRequest("Kategori induk tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membuat kategori barang.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "item_category_create", "item_category", &c.ID, nil, nil, c, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log kategori barang.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan kategori barang.", err)
	}
	return &c, nil
}

func (s *Service) UpdateItemCategory(ctx context.Context, actor *auth.Actor, id string, in UpdateItemCategoryInput, meta system.AuditMeta) (*ItemCategory, error) {
	if err := auth.Authorize(actor, "items:create", ""); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var before ItemCategory
	err = tx.QueryRow(ctx, `
		SELECT id, code, name, parent_id, active, created_at, updated_at
		FROM item_category WHERE id = $1 FOR UPDATE
	`, id).Scan(&before.ID, &before.Code, &before.Name, &before.ParentID, &before.Active, &before.CreatedAt, &before.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Kategori barang tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca kategori barang.", err)
	}

	name := before.Name
	if in.Name != nil {
		v := strings.TrimSpace(*in.Name)
		if v == "" {
			return nil, shared.BadRequest("Nama kategori barang tidak boleh kosong.")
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

	var after ItemCategory
	err = tx.QueryRow(ctx, `
		UPDATE item_category
		SET name = $2, parent_id = $3, active = $4, updated_at = now()
		WHERE id = $1
		RETURNING id, code, name, parent_id, active, created_at, updated_at
	`, id, name, parentID, active).Scan(&after.ID, &after.Code, &after.Name, &after.ParentID, &after.Active, &after.CreatedAt, &after.UpdatedAt)
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui kategori barang.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "item_category_update", "item_category", &after.ID, nil, before, after, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log kategori barang.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan kategori barang.", err)
	}
	return &after, nil
}

// =========================================================================
// UOM CRUD
// =========================================================================

type CreateUOMInput struct {
	Code          string `json:"code"`
	Name          string `json:"name"`
	IsIntegerOnly bool   `json:"isIntegerOnly"`
	Active        *bool  `json:"active"`
}

type UpdateUOMInput struct {
	Name          *string `json:"name"`
	IsIntegerOnly *bool   `json:"isIntegerOnly"`
	Active        *bool   `json:"active"`
}

func (s *Service) ListUOMs(ctx context.Context, actor *auth.Actor) ([]UOM, error) {
	if err := auth.AuthorizeAny(actor, []string{"items:view", "inventory:view", "sales_orders:view", "purchase_orders:view", "pos:view"}, ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, code, name, is_integer_only, active, created_at, updated_at
		FROM uom
		ORDER BY code ASC
	`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca satuan.", err)
	}
	defer rows.Close()

	out := []UOM{}
	for rows.Next() {
		var u UOM
		if err := rows.Scan(&u.ID, &u.Code, &u.Name, &u.IsIntegerOnly, &u.Active, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai satuan.", err)
		}
		out = append(out, u)
	}
	return out, nil
}

func (s *Service) CreateUOM(ctx context.Context, actor *auth.Actor, in CreateUOMInput, meta system.AuditMeta) (*UOM, error) {
	if err := auth.Authorize(actor, "items:create", ""); err != nil {
		return nil, err
	}
	code := strings.TrimSpace(in.Code)
	name := strings.TrimSpace(in.Name)
	if code == "" || name == "" {
		return nil, shared.BadRequest("Kode dan nama satuan wajib diisi.")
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

	var u UOM
	err = tx.QueryRow(ctx, `
		INSERT INTO uom (id, code, name, is_integer_only, active)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, code, name, is_integer_only, active, created_at, updated_at
	`, shared.NewID("uom"), code, name, in.IsIntegerOnly, active).Scan(&u.ID, &u.Code, &u.Name, &u.IsIntegerOnly, &u.Active, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode satuan sudah digunakan.")
		}
		return nil, shared.Internal("Gagal membuat satuan.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "uom_create", "uom", &u.ID, nil, nil, u, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log satuan.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan satuan.", err)
	}
	return &u, nil
}

func (s *Service) UpdateUOM(ctx context.Context, actor *auth.Actor, id string, in UpdateUOMInput, meta system.AuditMeta) (*UOM, error) {
	if err := auth.Authorize(actor, "items:create", ""); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var before UOM
	err = tx.QueryRow(ctx, `
		SELECT id, code, name, is_integer_only, active, created_at, updated_at
		FROM uom WHERE id = $1 FOR UPDATE
	`, id).Scan(&before.ID, &before.Code, &before.Name, &before.IsIntegerOnly, &before.Active, &before.CreatedAt, &before.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Satuan tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca satuan.", err)
	}

	name := before.Name
	if in.Name != nil {
		v := strings.TrimSpace(*in.Name)
		if v == "" {
			return nil, shared.BadRequest("Nama satuan tidak boleh kosong.")
		}
		name = v
	}
	isInt := before.IsIntegerOnly
	if in.IsIntegerOnly != nil {
		isInt = *in.IsIntegerOnly
	}
	active := before.Active
	if in.Active != nil {
		active = *in.Active
	}

	var after UOM
	err = tx.QueryRow(ctx, `
		UPDATE uom
		SET name = $2, is_integer_only = $3, active = $4, updated_at = now()
		WHERE id = $1
		RETURNING id, code, name, is_integer_only, active, created_at, updated_at
	`, id, name, isInt, active).Scan(&after.ID, &after.Code, &after.Name, &after.IsIntegerOnly, &after.Active, &after.CreatedAt, &after.UpdatedAt)
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui satuan.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "uom_update", "uom", &after.ID, nil, before, after, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log satuan.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan satuan.", err)
	}
	return &after, nil
}

// =========================================================================
// Items
// =========================================================================

type ItemFilter struct {
	CategoryID string
	ItemType   string
	Active     *bool
	Q          string
	Limit      int
	Offset     int
	Filters    []shared.ListFilter
	SortBy     string
	SortDir    string
}

type CreateItemInput struct {
	SKU              string  `json:"sku"`
	Name             string  `json:"name"`
	CategoryID       *string `json:"categoryId"`
	ItemType         string  `json:"itemType"`
	BaseUOMID        string  `json:"baseUomId"`
	PurchaseUOMID    *string `json:"purchaseUomId"`
	SalesUOMID       *string `json:"salesUomId"`
	HasBatch         bool    `json:"hasBatch"`
	HasSerial        bool    `json:"hasSerial"`
	HasExpiry        bool    `json:"hasExpiry"`
	Brand            *string `json:"brand"`
	Manufacturer     *string `json:"manufacturer"`
	PartNumber       *string `json:"partNumber"`
	Weight           *string `json:"weight"`
	ShelfLifeDays    *int    `json:"shelfLifeDays"`
	LeadTimeDays     *int    `json:"leadTimeDays"`
	WarrantyDays     *int    `json:"warrantyDays"`
	TaxCategory      *string `json:"taxCategory"`
	MinShelfLifeDays int     `json:"minShelfLifeDays"`
	IsTemplate       bool    `json:"isTemplate"`
	Active           *bool   `json:"active"`
}

type UpdateItemInput struct {
	Name             *string `json:"name"`
	CategoryID       *string `json:"categoryId"`
	ItemType         *string `json:"itemType"`
	BaseUOMID        *string `json:"baseUomId"`
	PurchaseUOMID    *string `json:"purchaseUomId"`
	SalesUOMID       *string `json:"salesUomId"`
	HasBatch         *bool   `json:"hasBatch"`
	HasSerial        *bool   `json:"hasSerial"`
	HasExpiry        *bool   `json:"hasExpiry"`
	Brand            *string `json:"brand"`
	Manufacturer     *string `json:"manufacturer"`
	PartNumber       *string `json:"partNumber"`
	Weight           *string `json:"weight"`
	ShelfLifeDays    *int    `json:"shelfLifeDays"`
	LeadTimeDays     *int    `json:"leadTimeDays"`
	WarrantyDays     *int    `json:"warrantyDays"`
	TaxCategory      *string `json:"taxCategory"`
	MinShelfLifeDays *int    `json:"minShelfLifeDays"`
	IsTemplate       *bool   `json:"isTemplate"`
	Active           *bool   `json:"active"`
}

type ItemUOMInput struct {
	UOMID            string `json:"uomId"`
	ConversionFactor string `json:"conversionFactor"`
}

type AddItemBarcodeInput struct {
	UOMID   string `json:"uomId"`
	Barcode string `json:"barcode"`
}

const itemSelectCols = `
	id, sku, name, category_id, item_type, base_uom_id, purchase_uom_id, sales_uom_id,
	has_batch, has_serial, has_expiry, brand, manufacturer, part_number, weight::text,
	shelf_life_days, lead_time_days, warranty_days, tax_category, min_shelf_life_days,
	is_template, active, created_at, updated_at
`

func scanItem(row pgx.Row) (Item, error) {
	var it Item
	err := row.Scan(
		&it.ID, &it.SKU, &it.Name, &it.CategoryID, &it.ItemType, &it.BaseUOMID, &it.PurchaseUOMID, &it.SalesUOMID,
		&it.HasBatch, &it.HasSerial, &it.HasExpiry, &it.Brand, &it.Manufacturer, &it.PartNumber, &it.Weight,
		&it.ShelfLifeDays, &it.LeadTimeDays, &it.WarrantyDays, &it.TaxCategory, &it.MinShelfLifeDays,
		&it.IsTemplate, &it.Active, &it.CreatedAt, &it.UpdatedAt,
	)
	return it, err
}

func (s *Service) ListItems(ctx context.Context, actor *auth.Actor, f ItemFilter) ([]Item, int, error) {
	if err := auth.AuthorizeAny(actor, []string{"items:view", "inventory:view", "sales_orders:view", "purchase_orders:view", "pos:view"}, ""); err != nil {
		return nil, 0, err
	}
	limit, offset := normalizePagination(f.Limit, f.Offset)

	where := "WHERE 1=1"
	args := []any{}
	idx := 1

	if v := strings.TrimSpace(f.CategoryID); v != "" {
		where += fmt.Sprintf(" AND category_id = $%d", idx)
		args = append(args, v)
		idx++
	}
	if v := strings.TrimSpace(f.ItemType); v != "" {
		where += fmt.Sprintf(" AND item_type = $%d", idx)
		args = append(args, v)
		idx++
	}
	if f.Active != nil {
		where += fmt.Sprintf(" AND active = $%d", idx)
		args = append(args, *f.Active)
		idx++
	}
	if v := strings.TrimSpace(f.Q); v != "" {
		where += fmt.Sprintf(" AND (sku ILIKE $%d OR name ILIKE $%d OR COALESCE(brand,'') ILIKE $%d OR COALESCE(part_number,'') ILIKE $%d)", idx, idx, idx, idx)
		args = append(args, "%"+v+"%")
		idx++
	}
	extraSQL, extraArgs, nextIdx, err := shared.BuildFilterSQL(f.Filters, map[string]shared.FilterFieldSpec{
		"sku":        {Column: "sku", Type: shared.FieldText},
		"name":       {Column: "name", Type: shared.FieldText},
		"itemType":   {Column: "item_type", Type: shared.FieldText},
		"categoryId": {Column: "category_id", Type: shared.FieldText},
		"active":     {Column: "active", Type: shared.FieldBool},
		"brand":      {Column: "brand", Type: shared.FieldText},
		"barcode":    {Column: "id", Type: shared.FieldText},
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
		"sku":       "sku",
		"name":      "name",
		"itemType":  "item_type",
		"active":    "active",
		"createdAt": "created_at",
		"updatedAt": "updated_at",
	}, "sku ASC")
	if err != nil {
		return nil, 0, err
	}

	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM item "+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung jumlah barang.", err)
	}

	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT %s FROM item %s
		ORDER BY %s
		LIMIT $%d OFFSET $%d
	`, itemSelectCols, where, orderSQL, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar barang.", err)
	}
	defer rows.Close()

	out := []Item{}
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return nil, 0, shared.Internal("Gagal memindai barang.", err)
		}
		out = append(out, it)
	}
	return out, total, nil
}

func (s *Service) GetItemByID(ctx context.Context, actor *auth.Actor, id string) (*Item, error) {
	if err := auth.AuthorizeAny(actor, []string{"items:view", "inventory:view", "sales_orders:view", "purchase_orders:view", "pos:view"}, ""); err != nil {
		return nil, err
	}
	it, err := scanItem(s.pool.QueryRow(ctx, `SELECT `+itemSelectCols+` FROM item WHERE id = $1`, strings.TrimSpace(id)))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Barang tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca barang.", err)
	}

	uRows, err := s.pool.Query(ctx, `
		SELECT iu.id, iu.item_id, iu.uom_id, u.code, u.name, iu.conversion_factor::text
		FROM item_uom iu
		JOIN uom u ON u.id = iu.uom_id
		WHERE iu.item_id = $1
		ORDER BY iu.conversion_factor ASC
	`, it.ID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca konversi satuan barang.", err)
	}
	it.UOMs = []ItemUOM{}
	for uRows.Next() {
		var iu ItemUOM
		if err := uRows.Scan(&iu.ID, &iu.ItemID, &iu.UOMID, &iu.UOMCode, &iu.UOMName, &iu.ConversionFactor); err != nil {
			uRows.Close()
			return nil, shared.Internal("Gagal memindai konversi satuan.", err)
		}
		it.UOMs = append(it.UOMs, iu)
	}
	uRows.Close()

	bRows, err := s.pool.Query(ctx, `
		SELECT ib.id, ib.item_id, ib.uom_id, u.code, ib.barcode, ib.created_at
		FROM item_barcode ib
		JOIN uom u ON u.id = ib.uom_id
		WHERE ib.item_id = $1
		ORDER BY ib.created_at ASC
	`, it.ID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca barcode barang.", err)
	}
	it.Barcodes = []ItemBarcode{}
	for bRows.Next() {
		var b ItemBarcode
		if err := bRows.Scan(&b.ID, &b.ItemID, &b.UOMID, &b.UOMCode, &b.Barcode, &b.CreatedAt); err != nil {
			bRows.Close()
			return nil, shared.Internal("Gagal memindai barcode barang.", err)
		}
		it.Barcodes = append(it.Barcodes, b)
	}
	bRows.Close()

	return &it, nil
}

func validateItemTrackingTx(ctx context.Context, tx pgx.Tx, itemType, baseUOMID string, hasBatch, hasSerial, hasExpiry bool) error {
	if itemType != "stock" && itemType != "service" {
		return shared.BadRequest("itemType harus 'stock' atau 'service'.")
	}
	if itemType == "service" && (hasBatch || hasSerial || hasExpiry) {
		return shared.BadRequest("Barang tipe jasa tidak boleh memiliki pelacakan batch, serial, atau kadaluarsa.")
	}
	if hasExpiry && !hasBatch {
		return shared.BadRequest("Pelacakan kadaluarsa (hasExpiry) mewajibkan pelacakan batch (hasBatch).")
	}
	var isIntegerOnly bool
	err := tx.QueryRow(ctx, `SELECT is_integer_only FROM uom WHERE id = $1`, baseUOMID).Scan(&isIntegerOnly)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.BadRequest("Satuan dasar (baseUomId) tidak ditemukan.")
		}
		return shared.Internal("Gagal memeriksa satuan dasar.", err)
	}
	if hasSerial && !isIntegerOnly {
		return shared.BadRequest("Pelacakan nomor seri (hasSerial) mewajibkan satuan dasar bertipe bilangan bulat (isIntegerOnly).")
	}
	return nil
}

func (s *Service) CreateItem(ctx context.Context, actor *auth.Actor, in CreateItemInput, meta system.AuditMeta) (*Item, error) {
	if err := auth.Authorize(actor, "items:create", ""); err != nil {
		return nil, err
	}
	sku := strings.TrimSpace(in.SKU)
	name := strings.TrimSpace(in.Name)
	itemType := strings.TrimSpace(in.ItemType)
	if itemType == "" {
		itemType = "stock"
	}
	baseUOMID := strings.TrimSpace(in.BaseUOMID)
	if sku == "" || name == "" || baseUOMID == "" {
		return nil, shared.BadRequest("SKU, nama, dan satuan dasar wajib diisi.")
	}
	var weightStr *string
	if in.Weight != nil && strings.TrimSpace(*in.Weight) != "" {
		w, err := shared.ParseQty(*in.Weight)
		if err != nil {
			return nil, shared.BadRequest("Format berat tidak valid.")
		}
		if w.IsNegative() {
			return nil, shared.BadRequest("Berat barang tidak boleh negatif.")
		}
		ws := shared.FormatQty(w)
		weightStr = &ws
	}
	if in.ShelfLifeDays != nil && *in.ShelfLifeDays < 0 {
		return nil, shared.BadRequest("Umur simpan tidak boleh negatif.")
	}
	if in.LeadTimeDays != nil && *in.LeadTimeDays < 0 {
		return nil, shared.BadRequest("Lead time tidak boleh negatif.")
	}
	if in.WarrantyDays != nil && *in.WarrantyDays < 0 {
		return nil, shared.BadRequest("Masa garansi tidak boleh negatif.")
	}
	if in.MinShelfLifeDays < 0 {
		return nil, shared.BadRequest("Minimal sisa umur simpan tidak boleh negatif.")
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

	if err := validateItemTrackingTx(ctx, tx, itemType, baseUOMID, in.HasBatch, in.HasSerial, in.HasExpiry); err != nil {
		return nil, err
	}

	it, err := scanItem(tx.QueryRow(ctx, `
		INSERT INTO item (
			id, sku, name, category_id, item_type, base_uom_id, purchase_uom_id, sales_uom_id,
			has_batch, has_serial, has_expiry, brand, manufacturer, part_number, weight,
			shelf_life_days, lead_time_days, warranty_days, tax_category, min_shelf_life_days, is_template, active
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8,
			$9, $10, $11, $12, $13, $14, $15::numeric,
			$16, $17, $18, $19, $20, $21, $22
		)
		RETURNING `+itemSelectCols,
		shared.NewID("itm"), sku, name, trimPtr(in.CategoryID), itemType, baseUOMID, trimPtr(in.PurchaseUOMID), trimPtr(in.SalesUOMID),
		in.HasBatch, in.HasSerial, in.HasExpiry, trimPtr(in.Brand), trimPtr(in.Manufacturer), trimPtr(in.PartNumber), weightStr,
		in.ShelfLifeDays, in.LeadTimeDays, in.WarrantyDays, trimPtr(in.TaxCategory), in.MinShelfLifeDays, in.IsTemplate, active,
	))
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("SKU barang sudah digunakan.")
		}
		if isForeignKeyViolation(err) {
			return nil, shared.BadRequest("Kategori atau satuan tidak ditemukan.")
		}
		if isCheckViolation(err) {
			return nil, shared.BadRequest("Konfigurasi pelacakan barang tidak valid.")
		}
		return nil, shared.Internal("Gagal membuat barang.", err)
	}

	// Ensure base UOM conversion row exists with factor 1.
	if _, err := tx.Exec(ctx, `
		INSERT INTO item_uom (id, item_id, uom_id, conversion_factor)
		VALUES ($1, $2, $3, 1.000000000)
		ON CONFLICT (item_id, uom_id) DO NOTHING
	`, shared.NewID("iuom"), it.ID, it.BaseUOMID); err != nil {
		return nil, shared.Internal("Gagal menyimpan satuan dasar barang.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "item_create", "item", &it.ID, nil, nil, it, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log barang.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan barang.", err)
	}
	return &it, nil
}

func (s *Service) UpdateItem(ctx context.Context, actor *auth.Actor, id string, in UpdateItemInput, meta system.AuditMeta) (*Item, error) {
	if err := auth.Authorize(actor, "items:create", ""); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	before, err := scanItem(tx.QueryRow(ctx, `SELECT `+itemSelectCols+` FROM item WHERE id = $1 FOR UPDATE`, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Barang tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca barang.", err)
	}

	name := before.Name
	if in.Name != nil {
		v := strings.TrimSpace(*in.Name)
		if v == "" {
			return nil, shared.BadRequest("Nama barang tidak boleh kosong.")
		}
		name = v
	}
	categoryID := before.CategoryID
	if in.CategoryID != nil {
		categoryID = trimPtr(in.CategoryID)
	}
	itemType := before.ItemType
	if in.ItemType != nil {
		itemType = strings.TrimSpace(*in.ItemType)
	}
	baseUOMID := before.BaseUOMID
	if in.BaseUOMID != nil {
		baseUOMID = strings.TrimSpace(*in.BaseUOMID)
	}
	purchaseUOMID := before.PurchaseUOMID
	if in.PurchaseUOMID != nil {
		purchaseUOMID = trimPtr(in.PurchaseUOMID)
	}
	salesUOMID := before.SalesUOMID
	if in.SalesUOMID != nil {
		salesUOMID = trimPtr(in.SalesUOMID)
	}
	hasBatch := before.HasBatch
	if in.HasBatch != nil {
		hasBatch = *in.HasBatch
	}
	hasSerial := before.HasSerial
	if in.HasSerial != nil {
		hasSerial = *in.HasSerial
	}
	hasExpiry := before.HasExpiry
	if in.HasExpiry != nil {
		hasExpiry = *in.HasExpiry
	}
	brand := before.Brand
	if in.Brand != nil {
		brand = trimPtr(in.Brand)
	}
	manufacturer := before.Manufacturer
	if in.Manufacturer != nil {
		manufacturer = trimPtr(in.Manufacturer)
	}
	partNumber := before.PartNumber
	if in.PartNumber != nil {
		partNumber = trimPtr(in.PartNumber)
	}
	weight := before.Weight
	if in.Weight != nil {
		if strings.TrimSpace(*in.Weight) == "" {
			weight = nil
		} else {
			w, err := shared.ParseQty(*in.Weight)
			if err != nil {
				return nil, shared.BadRequest("Format berat tidak valid.")
			}
			if w.IsNegative() {
				return nil, shared.BadRequest("Berat barang tidak boleh negatif.")
			}
			ws := shared.FormatQty(w)
			weight = &ws
		}
	}
	shelfLife := before.ShelfLifeDays
	if in.ShelfLifeDays != nil {
		if *in.ShelfLifeDays < 0 {
			return nil, shared.BadRequest("Umur simpan tidak boleh negatif.")
		}
		shelfLife = in.ShelfLifeDays
	}
	leadTime := before.LeadTimeDays
	if in.LeadTimeDays != nil {
		if *in.LeadTimeDays < 0 {
			return nil, shared.BadRequest("Lead time tidak boleh negatif.")
		}
		leadTime = in.LeadTimeDays
	}
	warranty := before.WarrantyDays
	if in.WarrantyDays != nil {
		if *in.WarrantyDays < 0 {
			return nil, shared.BadRequest("Masa garansi tidak boleh negatif.")
		}
		warranty = in.WarrantyDays
	}
	taxCategory := before.TaxCategory
	if in.TaxCategory != nil {
		taxCategory = trimPtr(in.TaxCategory)
	}
	minShelfLife := before.MinShelfLifeDays
	if in.MinShelfLifeDays != nil {
		minShelfLife = *in.MinShelfLifeDays
	}
	isTemplate := before.IsTemplate
	if in.IsTemplate != nil {
		isTemplate = *in.IsTemplate
	}
	active := before.Active
	if in.Active != nil {
		active = *in.Active
	}

	if before.IsTemplate && !isTemplate {
		var hasVariants bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM item WHERE parent_item_id = $1)`, id).Scan(&hasVariants); err != nil {
			return nil, shared.Internal("Gagal memeriksa varian barang.", err)
		}
		if hasVariants {
			return nil, shared.Conflict("Barang template sudah memiliki varian; status template tidak dapat dimatikan.")
		}
	}

	if err := validateItemTrackingTx(ctx, tx, itemType, baseUOMID, hasBatch, hasSerial, hasExpiry); err != nil {
		return nil, err
	}

	structuralChanged := baseUOMID != before.BaseUOMID ||
		hasBatch != before.HasBatch ||
		hasSerial != before.HasSerial ||
		hasExpiry != before.HasExpiry ||
		itemType != before.ItemType

	if structuralChanged {
		var usedInStock bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM stock_ledger WHERE item_id = $1)`, id).Scan(&usedInStock); err != nil {
			return nil, shared.Internal("Gagal memeriksa penggunaan barang di buku stok.", err)
		}
		if usedInStock {
			return nil, shared.Conflict("Barang sudah memiliki mutasi stok; baseUomId, hasBatch, hasSerial, hasExpiry, dan itemType tidak dapat diubah.")
		}
	}

	after, err := scanItem(tx.QueryRow(ctx, `
		UPDATE item
		SET name = $2, category_id = $3, item_type = $4, base_uom_id = $5,
		    purchase_uom_id = $6, sales_uom_id = $7, has_batch = $8, has_serial = $9, has_expiry = $10,
		    brand = $11, manufacturer = $12, part_number = $13, weight = $14::numeric,
		    shelf_life_days = $15, lead_time_days = $16, warranty_days = $17,
		    tax_category = $18, min_shelf_life_days = $19, is_template = $20, active = $21, updated_at = now()
		WHERE id = $1
		RETURNING `+itemSelectCols,
		id, name, categoryID, itemType, baseUOMID,
		purchaseUOMID, salesUOMID, hasBatch, hasSerial, hasExpiry,
		brand, manufacturer, partNumber, weight,
		shelfLife, leadTime, warranty,
		taxCategory, minShelfLife, isTemplate, active,
	))
	if err != nil {
		if isForeignKeyViolation(err) {
			return nil, shared.BadRequest("Kategori atau satuan tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal memperbarui barang.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "item_update", "item", &after.ID, nil, before, after, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log barang.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan barang.", err)
	}
	return &after, nil
}

func (s *Service) ReplaceItemUOMs(ctx context.Context, actor *auth.Actor, itemID string, uoms []ItemUOMInput, meta system.AuditMeta) ([]ItemUOM, error) {
	if err := auth.Authorize(actor, "items:create", ""); err != nil {
		return nil, err
	}
	itemID = strings.TrimSpace(itemID)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var baseUOMID string
	err = tx.QueryRow(ctx, `SELECT base_uom_id FROM item WHERE id = $1 FOR UPDATE`, itemID).Scan(&baseUOMID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Barang tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca barang.", err)
	}

	seen := map[string]bool{}
	type normRow struct {
		uomID  string
		factor string
	}
	rowsToInsert := make([]normRow, 0, len(uoms)+1)
	hasBase := false
	for _, u := range uoms {
		uid := strings.TrimSpace(u.UOMID)
		if uid == "" {
			return nil, shared.BadRequest("Satuan wajib dipilih.")
		}
		if seen[uid] {
			return nil, shared.BadRequest("uomId duplikat dalam daftar konversi.")
		}
		seen[uid] = true
		f, err := shared.ParseFactor(u.ConversionFactor)
		if err != nil {
			return nil, err
		}
		if uid == baseUOMID {
			hasBase = true
			rowsToInsert = append(rowsToInsert, normRow{uomID: uid, factor: "1.000000000"})
			continue
		}
		rowsToInsert = append(rowsToInsert, normRow{uomID: uid, factor: shared.FormatFactor(f)})
	}
	if !hasBase {
		rowsToInsert = append(rowsToInsert, normRow{uomID: baseUOMID, factor: "1.000000000"})
	}

	if _, err := tx.Exec(ctx, `DELETE FROM item_uom WHERE item_id = $1`, itemID); err != nil {
		return nil, shared.Internal("Gagal menghapus konversi satuan lama.", err)
	}
	out := make([]ItemUOM, 0, len(rowsToInsert))
	for _, r := range rowsToInsert {
		var iu ItemUOM
		err = tx.QueryRow(ctx, `
			INSERT INTO item_uom (id, item_id, uom_id, conversion_factor)
			VALUES ($1, $2, $3, $4::numeric)
			RETURNING id, item_id, uom_id, conversion_factor::text
		`, shared.NewID("iuom"), itemID, r.uomID, r.factor).Scan(&iu.ID, &iu.ItemID, &iu.UOMID, &iu.ConversionFactor)
		if err != nil {
			if isForeignKeyViolation(err) {
				return nil, shared.BadRequest("Satuan tidak ditemukan: " + r.uomID)
			}
			return nil, shared.Internal("Gagal menyimpan konversi satuan.", err)
		}
		out = append(out, iu)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "item_uoms_replace", "item", &itemID, nil, nil, out, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log konversi satuan.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan konversi satuan.", err)
	}
	return out, nil
}

func (s *Service) AddItemBarcode(ctx context.Context, actor *auth.Actor, itemID string, in AddItemBarcodeInput, meta system.AuditMeta) (*ItemBarcode, error) {
	if err := auth.Authorize(actor, "items:create", ""); err != nil {
		return nil, err
	}
	itemID = strings.TrimSpace(itemID)
	uomID := strings.TrimSpace(in.UOMID)
	barcode := strings.TrimSpace(in.Barcode)
	if itemID == "" || uomID == "" || barcode == "" {
		return nil, shared.BadRequest("Barang, satuan, dan barcode wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var b ItemBarcode
	err = tx.QueryRow(ctx, `
		INSERT INTO item_barcode (id, item_id, uom_id, barcode)
		VALUES ($1, $2, $3, $4)
		RETURNING id, item_id, uom_id, barcode, created_at
	`, shared.NewID("brc"), itemID, uomID, barcode).Scan(&b.ID, &b.ItemID, &b.UOMID, &b.Barcode, &b.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Barcode sudah terdaftar pada barang lain.")
		}
		if isForeignKeyViolation(err) {
			return nil, shared.BadRequest("Barang atau satuan tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal menambahkan barcode.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "item_barcode_add", "item_barcode", &b.ID, nil, nil, b, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log barcode.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan barcode.", err)
	}
	return &b, nil
}

func (s *Service) DeleteItemBarcode(ctx context.Context, actor *auth.Actor, itemID, barcodeID string, meta system.AuditMeta) error {
	if err := auth.Authorize(actor, "items:create", ""); err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var before ItemBarcode
	err = tx.QueryRow(ctx, `
		DELETE FROM item_barcode
		WHERE id = $1 AND item_id = $2
		RETURNING id, item_id, uom_id, barcode, created_at
	`, strings.TrimSpace(barcodeID), strings.TrimSpace(itemID)).Scan(&before.ID, &before.ItemID, &before.UOMID, &before.Barcode, &before.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.NotFound("Barcode tidak ditemukan.")
		}
		return shared.Internal("Gagal menghapus barcode.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "item_barcode_delete", "item_barcode", &before.ID, nil, before, nil, "", meta); err != nil {
		return shared.Internal("Gagal mencatat audit log penghapusan barcode.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return shared.Internal("Gagal menghapus barcode.", err)
	}
	return nil
}

type BarcodeLookupResult struct {
	ItemID  string `json:"itemId"`
	SKU     string `json:"sku"`
	Name    string `json:"name"`
	UOMID   string `json:"uomId"`
	UOMCode string `json:"uomCode"`
	Barcode string `json:"barcode"`
}

func (s *Service) LookupItemByBarcode(ctx context.Context, actor *auth.Actor, barcode string) (*BarcodeLookupResult, error) {
	if err := auth.AuthorizeAny(actor, []string{"items:view", "inventory:view", "sales_orders:view", "purchase_orders:view", "pos:view"}, ""); err != nil {
		return nil, err
	}
	barcode = strings.TrimSpace(barcode)
	if barcode == "" {
		return nil, shared.BadRequest("Barcode wajib diisi.")
	}
	var res BarcodeLookupResult
	err := s.pool.QueryRow(ctx, `
		SELECT i.id, i.sku, i.name, ib.uom_id, u.code, ib.barcode
		FROM item_barcode ib
		JOIN item i ON i.id = ib.item_id
		JOIN uom u ON u.id = ib.uom_id
		WHERE ib.barcode = $1
	`, barcode).Scan(&res.ItemID, &res.SKU, &res.Name, &res.UOMID, &res.UOMCode, &res.Barcode)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Barcode tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal mencari barcode.", err)
	}
	return &res, nil
}
