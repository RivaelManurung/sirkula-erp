package f5catalog

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Bundle represents a sales bundle header (MD-17).
type Bundle struct {
	ID         string            `json:"id"`
	ItemID     string            `json:"itemId"`
	ItemSKU    string            `json:"itemSku"`
	ItemName   string            `json:"itemName"`
	Name       string            `json:"name"`
	Active     bool              `json:"active"`
	Notes      *string           `json:"notes"`
	CreatedBy  string            `json:"createdBy"`
	CreatedAt  time.Time         `json:"createdAt"`
	UpdatedAt  time.Time         `json:"updatedAt"`
	Components []BundleComponent `json:"components"`
}

// BundleComponent represents a single component inside a bundle.
type BundleComponent struct {
	ID                string `json:"id"`
	BundleID          string `json:"bundleId"`
	ComponentItemID   string `json:"componentItemId"`
	ComponentSKU      string `json:"componentSku"`
	ComponentItemName string `json:"componentItemName"`
	UOMID             string `json:"uomId"`
	UOMCode           string `json:"uomCode"`
	Qty               string `json:"qty"`
}

// BundleComponentInput holds input for one component line.
type BundleComponentInput struct {
	ComponentItemID string `json:"componentItemId"`
	UOMID           string `json:"uomId"`
	Qty             string `json:"qty"`
}

// CreateBundleInput holds fields for creating a bundle.
type CreateBundleInput struct {
	ItemID     string                 `json:"itemId"`
	Name       string                 `json:"name"`
	Active     *bool                  `json:"active"`
	Notes      string                 `json:"notes"`
	Components []BundleComponentInput `json:"components"`
}

// UpdateBundleInput holds fields for updating a bundle.
type UpdateBundleInput struct {
	Name       string                 `json:"name"`
	Active     *bool                  `json:"active"`
	Notes      string                 `json:"notes"`
	Components []BundleComponentInput `json:"components"`
}

// ExpandedBundle holds the component quantities scaled by requested bundle qty.
type ExpandedBundle struct {
	BundleID   string              `json:"bundleId"`
	ItemID     string              `json:"itemId"`
	BundleName string              `json:"bundleName"`
	Qty        string              `json:"qty"`
	Components []ExpandedComponent `json:"components"`
}

// ExpandedComponent holds a single scaled component line.
type ExpandedComponent struct {
	ComponentItemID   string `json:"componentItemId"`
	ComponentSKU      string `json:"componentSku"`
	ComponentItemName string `json:"componentItemName"`
	UOMID             string `json:"uomId"`
	UOMCode           string `json:"uomCode"`
	UnitQty           string `json:"unitQty"`
	ScaledQty         string `json:"scaledQty"`
	BaseQty           string `json:"baseQty"`
}

// ListBundles lists sales bundles optionally filtered by search query (MD-17).
func (s *Service) ListBundles(ctx context.Context, actor *auth.Actor, query string) ([]Bundle, error) {
	if err := auth.Authorize(actor, "items:view", ""); err != nil {
		return nil, err
	}
	q := strings.TrimSpace(query)
	sql := `
		SELECT b.id, b.item_id, i.sku, i.name, b.name, b.active, b.notes, b.created_by, b.created_at, b.updated_at
		FROM item_bundle b
		JOIN item i ON i.id = b.item_id
	`
	args := []any{}
	if q != "" {
		sql += ` WHERE b.name ILIKE $1 OR i.sku ILIKE $1 OR i.name ILIKE $1`
		args = append(args, "%"+q+"%")
	}
	sql += ` ORDER BY b.name ASC`

	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar paket jual.", err)
	}
	defer rows.Close()

	out := []Bundle{}
	for rows.Next() {
		var b Bundle
		if err := rows.Scan(&b.ID, &b.ItemID, &b.ItemSKU, &b.ItemName, &b.Name, &b.Active, &b.Notes, &b.CreatedBy, &b.CreatedAt, &b.UpdatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai paket jual.", err)
		}
		b.Components = []BundleComponent{}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca paket jual.", err)
	}
	return out, nil
}

// GetBundle fetches a bundle with all its components (MD-17).
func (s *Service) GetBundle(ctx context.Context, actor *auth.Actor, bundleID string) (*Bundle, error) {
	if err := auth.Authorize(actor, "items:view", ""); err != nil {
		return nil, err
	}
	bundleID = strings.TrimSpace(bundleID)
	if bundleID == "" {
		return nil, shared.BadRequest("ID paket jual wajib diisi.")
	}
	return s.getBundleWithQuerier(ctx, s.pool, bundleID)
}

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func (s *Service) getBundleWithQuerier(ctx context.Context, q rowQuerier, bundleID string) (*Bundle, error) {
	var b Bundle
	err := q.QueryRow(ctx, `
		SELECT b.id, b.item_id, i.sku, i.name, b.name, b.active, b.notes, b.created_by, b.created_at, b.updated_at
		FROM item_bundle b
		JOIN item i ON i.id = b.item_id
		WHERE b.id = $1
	`, bundleID).Scan(&b.ID, &b.ItemID, &b.ItemSKU, &b.ItemName, &b.Name, &b.Active, &b.Notes, &b.CreatedBy, &b.CreatedAt, &b.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Paket jual tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca paket jual.", err)
	}

	rows, err := q.Query(ctx, `
		SELECT c.id, c.bundle_id, c.component_item_id, i.sku, i.name, c.uom_id, u.code, c.qty::text
		FROM item_bundle_component c
		JOIN item i ON i.id = c.component_item_id
		JOIN uom u ON u.id = c.uom_id
		WHERE c.bundle_id = $1
		ORDER BY i.sku ASC
	`, bundleID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca komponen paket jual.", err)
	}
	defer rows.Close()

	b.Components = []BundleComponent{}
	for rows.Next() {
		var c BundleComponent
		if err := rows.Scan(&c.ID, &c.BundleID, &c.ComponentItemID, &c.ComponentSKU, &c.ComponentItemName, &c.UOMID, &c.UOMCode, &c.Qty); err != nil {
			return nil, shared.Internal("Gagal memindai komponen paket jual.", err)
		}
		b.Components = append(b.Components, c)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca komponen paket jual.", err)
	}
	return &b, nil
}

func validateBundleComponents(parentItemID string, comps []BundleComponentInput) ([]struct {
	itemID string
	uomID  string
	qty    decimal.Decimal
}, error) {
	if len(comps) == 0 {
		return nil, shared.BadRequest("Paket jual minimal harus memiliki satu komponen.")
	}
	seen := make(map[string]bool, len(comps))
	out := make([]struct {
		itemID string
		uomID  string
		qty    decimal.Decimal
	}, 0, len(comps))
	for _, c := range comps {
		cid := strings.TrimSpace(c.ComponentItemID)
		uid := strings.TrimSpace(c.UOMID)
		if cid == "" || uid == "" {
			return nil, shared.BadRequest("Barang komponen dan satuan wajib diisi.")
		}
		if cid == parentItemID {
			return nil, shared.BadRequest("Paket jual tidak boleh berisi dirinya sendiri sebagai komponen.")
		}
		if seen[cid] {
			return nil, shared.BadRequest("Komponen duplikat dalam paket jual.")
		}
		q, err := shared.ParseQty(c.Qty)
		if err != nil || !q.IsPositive() {
			return nil, shared.BadRequest("Kuantitas komponen harus lebih dari 0.")
		}
		seen[cid] = true
		out = append(out, struct {
			itemID string
			uomID  string
			qty    decimal.Decimal
		}{itemID: cid, uomID: uid, qty: q})
	}
	return out, nil
}

// CreateBundle creates a new sales bundle and marks the parent item as is_bundle = true (MD-17).
func (s *Service) CreateBundle(ctx context.Context, actor *auth.Actor, in CreateBundleInput, meta system.AuditMeta) (*Bundle, error) {
	if err := auth.Authorize(actor, "items:create", ""); err != nil {
		return nil, err
	}
	in.ItemID = strings.TrimSpace(in.ItemID)
	in.Name = strings.TrimSpace(in.Name)
	if in.ItemID == "" {
		return nil, shared.BadRequest("ID barang induk paket wajib diisi.")
	}
	if in.Name == "" {
		return nil, shared.BadRequest("Nama paket jual wajib diisi.")
	}
	parsedComps, err := validateBundleComponents(in.ItemID, in.Components)
	if err != nil {
		return nil, err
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

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT true FROM item WHERE id = $1 FOR UPDATE`, in.ItemID).Scan(&exists); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Barang induk paket tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal memeriksa barang induk.", err)
	}

	if _, err := tx.Exec(ctx, `UPDATE item SET is_bundle = true, updated_at = now() WHERE id = $1`, in.ItemID); err != nil {
		return nil, shared.Internal("Gagal menandai barang sebagai paket jual.", err)
	}

	id := shared.NewID("bnd")
	if _, err := tx.Exec(ctx, `
		INSERT INTO item_bundle (id, item_id, name, active, notes, created_by)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, id, in.ItemID, in.Name, active, emptyToNil(in.Notes), actor.ID); err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Barang ini sudah memiliki konfigurasi paket jual.")
		}
		return nil, shared.Internal("Gagal membuat paket jual.", err)
	}

	for _, c := range parsedComps {
		if _, err := resolveConversionFactorTx(ctx, tx, c.itemID, c.uomID); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO item_bundle_component (id, bundle_id, component_item_id, uom_id, qty)
			VALUES ($1, $2, $3, $4, $5::numeric)
		`, shared.NewID("bnc"), id, c.itemID, c.uomID, shared.FormatQty(c.qty)); err != nil {
			if isForeignKeyViolation(err) {
				return nil, shared.BadRequest("Barang komponen atau satuan tidak valid.")
			}
			return nil, shared.Internal("Gagal menyimpan komponen paket jual.", err)
		}
	}

	b, err := s.getBundleWithQuerier(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "bundle_create", "item_bundle", &b.ID, nil, nil, b, "Buat paket jual", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan paket jual.", err)
	}
	return b, nil
}

// UpdateBundle updates a sales bundle's metadata and replaces its components (MD-17).
func (s *Service) UpdateBundle(ctx context.Context, actor *auth.Actor, bundleID string, in UpdateBundleInput, meta system.AuditMeta) (*Bundle, error) {
	if err := auth.Authorize(actor, "items:create", ""); err != nil {
		return nil, err
	}
	bundleID = strings.TrimSpace(bundleID)
	if bundleID == "" {
		return nil, shared.BadRequest("ID paket jual wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	before, err := s.getBundleWithQuerier(ctx, tx, bundleID)
	if err != nil {
		return nil, err
	}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = before.Name
	}
	active := before.Active
	if in.Active != nil {
		active = *in.Active
	}
	notes := emptyToNil(in.Notes)
	if in.Notes == "" {
		notes = before.Notes
	}

	if _, err := tx.Exec(ctx, `
		UPDATE item_bundle
		SET name = $2, active = $3, notes = $4, updated_at = now()
		WHERE id = $1
	`, bundleID, name, active, notes); err != nil {
		return nil, shared.Internal("Gagal memperbarui paket jual.", err)
	}

	if in.Components != nil {
		parsedComps, err := validateBundleComponents(before.ItemID, in.Components)
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM item_bundle_component WHERE bundle_id = $1`, bundleID); err != nil {
			return nil, shared.Internal("Gagal menghapus komponen paket lama.", err)
		}
		for _, c := range parsedComps {
			if _, err := resolveConversionFactorTx(ctx, tx, c.itemID, c.uomID); err != nil {
				return nil, err
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO item_bundle_component (id, bundle_id, component_item_id, uom_id, qty)
				VALUES ($1, $2, $3, $4, $5::numeric)
			`, shared.NewID("bnc"), bundleID, c.itemID, c.uomID, shared.FormatQty(c.qty)); err != nil {
				return nil, shared.Internal("Gagal menyimpan komponen paket jual.", err)
			}
		}
	}

	after, err := s.getBundleWithQuerier(ctx, tx, bundleID)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "bundle_update", "item_bundle", &after.ID, nil, before, after, "Ubah paket jual", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan paket jual.", err)
	}
	return after, nil
}

// ExpandBundle returns the bundle's component list scaled by qty using exact decimal math (MD-17).
func (s *Service) ExpandBundle(ctx context.Context, actor *auth.Actor, bundleID string, qtyStr string) (*ExpandedBundle, error) {
	if err := auth.Authorize(actor, "items:view", ""); err != nil {
		return nil, err
	}
	bundleID = strings.TrimSpace(bundleID)
	if bundleID == "" {
		return nil, shared.BadRequest("ID paket jual wajib diisi.")
	}
	if strings.TrimSpace(qtyStr) == "" {
		qtyStr = "1"
	}
	reqQty, err := shared.ParseQty(qtyStr)
	if err != nil || !reqQty.IsPositive() {
		return nil, shared.BadRequest("Kuantitas ekspansi paket harus lebih dari 0.")
	}

	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi baca.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	b, err := s.getBundleWithQuerier(ctx, tx, bundleID)
	if err != nil {
		return nil, err
	}

	expanded := &ExpandedBundle{
		BundleID:   b.ID,
		ItemID:     b.ItemID,
		BundleName: b.Name,
		Qty:        shared.FormatQty(reqQty),
		Components: make([]ExpandedComponent, 0, len(b.Components)),
	}
	for _, c := range b.Components {
		unitQty, err := decimal.NewFromString(c.Qty)
		if err != nil {
			return nil, shared.Internal("Kuantitas komponen tidak valid.", err)
		}
		scaled := unitQty.Mul(reqQty).Round(6)
		factor, err := resolveConversionFactorTx(ctx, tx, c.ComponentItemID, c.UOMID)
		if err != nil {
			return nil, err
		}
		baseQty := scaled.Mul(factor).Round(6)
		expanded.Components = append(expanded.Components, ExpandedComponent{
			ComponentItemID:   c.ComponentItemID,
			ComponentSKU:      c.ComponentSKU,
			ComponentItemName: c.ComponentItemName,
			UOMID:             c.UOMID,
			UOMCode:           c.UOMCode,
			UnitQty:           shared.FormatQty(unitQty),
			ScaledQty:         shared.FormatQty(scaled),
			BaseQty:           shared.FormatQty(baseQty),
		})
	}
	return expanded, nil
}
