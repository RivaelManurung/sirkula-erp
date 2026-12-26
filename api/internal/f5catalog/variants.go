package f5catalog

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// VariantItem represents a child item created from a template item (MD-12).
type VariantItem struct {
	ID                string          `json:"id"`
	SKU               string          `json:"sku"`
	Name              string          `json:"name"`
	ParentItemID      string          `json:"parentItemId"`
	CategoryID        *string         `json:"categoryId"`
	ItemType          string          `json:"itemType"`
	BaseUOMID         string          `json:"baseUomId"`
	BaseUOMCode       string          `json:"baseUomCode"`
	HasBatch          bool            `json:"hasBatch"`
	HasSerial         bool            `json:"hasSerial"`
	HasExpiry         bool            `json:"hasExpiry"`
	Brand             *string         `json:"brand"`
	PartNumber        *string         `json:"partNumber"`
	DefaultSalesPrice string          `json:"defaultSalesPrice"`
	VariantAttributes json.RawMessage `json:"variantAttributes"`
	Active            bool            `json:"active"`
	CreatedAt         time.Time       `json:"createdAt"`
	UpdatedAt         time.Time       `json:"updatedAt"`
}

// CreateVariantInput holds fields for creating a variant child item (MD-12).
type CreateVariantInput struct {
	SKU               string          `json:"sku"`
	Name              string          `json:"name"`
	PartNumber        string          `json:"partNumber"`
	DefaultSalesPrice string          `json:"defaultSalesPrice"`
	VariantAttributes json.RawMessage `json:"variantAttributes"`
	Active            *bool           `json:"active"`
}

// ListVariants returns all variant child items belonging to a template parent item (MD-12).
func (s *Service) ListVariants(ctx context.Context, actor *auth.Actor, parentItemID string) ([]VariantItem, error) {
	if err := auth.Authorize(actor, "items:view", ""); err != nil {
		return nil, err
	}
	parentItemID = strings.TrimSpace(parentItemID)
	if parentItemID == "" {
		return nil, shared.BadRequest("ID barang induk wajib diisi.")
	}

	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT true FROM item WHERE id = $1`, parentItemID).Scan(&exists); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Barang induk tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal memeriksa barang induk.", err)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT i.id, i.sku, i.name, i.parent_item_id, i.category_id, i.item_type,
		       i.base_uom_id, u.code, i.has_batch, i.has_serial, i.has_expiry,
		       i.brand, i.part_number, i.default_sales_price::text, i.variant_attributes,
		       i.active, i.created_at, i.updated_at
		FROM item i
		JOIN uom u ON u.id = i.base_uom_id
		WHERE i.parent_item_id = $1
		ORDER BY i.sku ASC
	`, parentItemID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar varian barang.", err)
	}
	defer rows.Close()

	out := []VariantItem{}
	for rows.Next() {
		var v VariantItem
		if err := rows.Scan(
			&v.ID, &v.SKU, &v.Name, &v.ParentItemID, &v.CategoryID, &v.ItemType,
			&v.BaseUOMID, &v.BaseUOMCode, &v.HasBatch, &v.HasSerial, &v.HasExpiry,
			&v.Brand, &v.PartNumber, &v.DefaultSalesPrice, &v.VariantAttributes,
			&v.Active, &v.CreatedAt, &v.UpdatedAt,
		); err != nil {
			return nil, shared.Internal("Gagal memindai varian barang.", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca varian barang.", err)
	}
	return out, nil
}

// CreateVariant creates a child variant item inheriting base fields from a template parent (MD-12).
func (s *Service) CreateVariant(ctx context.Context, actor *auth.Actor, parentItemID string, in CreateVariantInput, meta system.AuditMeta) (*VariantItem, error) {
	if err := auth.Authorize(actor, "items:create", ""); err != nil {
		return nil, err
	}
	parentItemID = strings.TrimSpace(parentItemID)
	in.SKU = strings.TrimSpace(in.SKU)
	in.Name = strings.TrimSpace(in.Name)
	if parentItemID == "" {
		return nil, shared.BadRequest("ID barang induk wajib diisi.")
	}
	if in.SKU == "" {
		return nil, shared.BadRequest("SKU varian wajib diisi.")
	}

	attrs := []byte(`{}`)
	if len(in.VariantAttributes) > 0 {
		var obj map[string]any
		if err := json.Unmarshal(in.VariantAttributes, &obj); err != nil || obj == nil {
			return nil, shared.BadRequest("Atribut varian harus berupa objek JSON yang valid.")
		}
		b, err := json.Marshal(obj)
		if err != nil {
			return nil, shared.BadRequest("Atribut varian tidak dapat diproses.")
		}
		attrs = b
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		parentName        string
		isTemplate        bool
		categoryID        *string
		itemType          string
		baseUOMID         string
		purchaseUOMID     *string
		salesUOMID        *string
		hasBatch          bool
		hasSerial         bool
		hasExpiry         bool
		brand             *string
		manufacturer      *string
		parentWeight      *string
		parentVolume      *string
		shelfLifeDays     *int
		leadTimeDays      *int
		warrantyDays      *int
		taxCategory       *string
		minShelfLifeDays  int
		parentSalesPrice  string
	)
	err = tx.QueryRow(ctx, `
		SELECT name, is_template, category_id, item_type, base_uom_id, purchase_uom_id, sales_uom_id,
		       has_batch, has_serial, has_expiry, brand, manufacturer, weight::text, volume::text,
		       shelf_life_days, lead_time_days, warranty_days, tax_category, min_shelf_life_days,
		       default_sales_price::text
		FROM item
		WHERE id = $1
		FOR SHARE
	`, parentItemID).Scan(
		&parentName, &isTemplate, &categoryID, &itemType, &baseUOMID, &purchaseUOMID, &salesUOMID,
		&hasBatch, &hasSerial, &hasExpiry, &brand, &manufacturer, &parentWeight, &parentVolume,
		&shelfLifeDays, &leadTimeDays, &warrantyDays, &taxCategory, &minShelfLifeDays,
		&parentSalesPrice,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Barang induk tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca barang induk.", err)
	}
	if !isTemplate {
		return nil, shared.BadRequest("Barang induk harus ditandai sebagai template (isTemplate = true) untuk membuat varian.")
	}

	name := in.Name
	if name == "" {
		name = parentName + " (" + in.SKU + ")"
	}

	salesPriceStr := parentSalesPrice
	if strings.TrimSpace(in.DefaultSalesPrice) != "" {
		p, err := shared.ParseMoney(in.DefaultSalesPrice)
		if err != nil {
			return nil, err
		}
		if p.IsNegative() {
			return nil, shared.BadRequest("Harga jual standar tidak boleh negatif.")
		}
		salesPriceStr = shared.FormatMoney(p)
	}

	active := true
	if in.Active != nil {
		active = *in.Active
	}

	id := shared.NewID("itm")
	_, err = tx.Exec(ctx, `
		INSERT INTO item (
			id, sku, name, category_id, item_type, base_uom_id, purchase_uom_id, sales_uom_id,
			has_batch, has_serial, has_expiry, brand, manufacturer, part_number,
			weight, volume, shelf_life_days, lead_time_days, warranty_days, tax_category,
			min_shelf_life_days, default_sales_price, is_template, parent_item_id,
			variant_attributes, is_bundle, active
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8,
			$9, $10, $11, $12, $13, $14,
			$15::numeric, $16::numeric, $17, $18, $19, $20,
			$21, $22::numeric, false, $23,
			$24::jsonb, false, $25
		)
	`, id, in.SKU, name, categoryID, itemType, baseUOMID, purchaseUOMID, salesUOMID,
		hasBatch, hasSerial, hasExpiry, brand, manufacturer, emptyToNil(in.PartNumber),
		parentWeight, parentVolume, shelfLifeDays, leadTimeDays, warrantyDays, taxCategory,
		minShelfLifeDays, salesPriceStr, parentItemID, attrs, active)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("SKU barang sudah digunakan: " + in.SKU)
		}
		return nil, shared.Internal("Gagal membuat varian barang.", err)
	}

	var v VariantItem
	err = tx.QueryRow(ctx, `
		SELECT i.id, i.sku, i.name, i.parent_item_id, i.category_id, i.item_type,
		       i.base_uom_id, u.code, i.has_batch, i.has_serial, i.has_expiry,
		       i.brand, i.part_number, i.default_sales_price::text, i.variant_attributes,
		       i.active, i.created_at, i.updated_at
		FROM item i
		JOIN uom u ON u.id = i.base_uom_id
		WHERE i.id = $1
	`, id).Scan(
		&v.ID, &v.SKU, &v.Name, &v.ParentItemID, &v.CategoryID, &v.ItemType,
		&v.BaseUOMID, &v.BaseUOMCode, &v.HasBatch, &v.HasSerial, &v.HasExpiry,
		&v.Brand, &v.PartNumber, &v.DefaultSalesPrice, &v.VariantAttributes,
		&v.Active, &v.CreatedAt, &v.UpdatedAt,
	)
	if err != nil {
		return nil, shared.Internal("Gagal membaca varian yang baru dibuat.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "item_variant_create", "item", &v.ID, nil, nil, v, "Buat varian barang", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan varian barang.", err)
	}
	return &v, nil
}
