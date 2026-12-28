package procurement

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

// VendorPriceListLine represents a single item price tier in a vendor price list (PUR-10).
type VendorPriceListLine struct {
	ID           string `json:"id"`
	PriceListID  string `json:"priceListId"`
	ItemID       string `json:"itemId"`
	SKU          string `json:"sku,omitempty"`
	ItemName     string `json:"itemName,omitempty"`
	UOMID        string `json:"uomId"`
	UOMCode      string `json:"uomCode,omitempty"`
	MinQty       string `json:"minQty"`
	UnitPrice    string `json:"unitPrice,omitempty"`
	LeadTimeDays int    `json:"leadTimeDays"`
}

// VendorPriceList represents a vendor price list header and its lines (PUR-10).
type VendorPriceList struct {
	ID            string                `json:"id"`
	VendorID      string                `json:"vendorId"`
	VendorCode    string                `json:"vendorCode,omitempty"`
	VendorName    string                `json:"vendorName,omitempty"`
	Code          string                `json:"code"`
	Name          string                `json:"name"`
	Currency      string                `json:"currency"`
	EffectiveFrom string                `json:"effectiveFrom"`
	EffectiveTo   *string               `json:"effectiveTo"`
	Active        bool                  `json:"active"`
	Notes         *string               `json:"notes"`
	CreatedBy     string                `json:"createdBy"`
	CreatedAt     time.Time             `json:"createdAt"`
	UpdatedAt     time.Time             `json:"updatedAt"`
	Lines         []VendorPriceListLine `json:"lines"`
}

// VendorPriceListLineInput is the input for creating/updating a vendor price list line.
type VendorPriceListLineInput struct {
	ItemID       string `json:"itemId"`
	UOMID        string `json:"uomId"`
	MinQty       string `json:"minQty"`
	UnitPrice    string `json:"unitPrice"`
	LeadTimeDays int    `json:"leadTimeDays"`
}

// VendorPriceListInput is the payload for creating or updating a vendor price list.
type VendorPriceListInput struct {
	VendorID      string                     `json:"vendorId"`
	Code          string                     `json:"code"`
	Name          string                     `json:"name"`
	Currency      string                     `json:"currency"`
	EffectiveFrom string                     `json:"effectiveFrom"`
	EffectiveTo   string                     `json:"effectiveTo"`
	Active        *bool                      `json:"active"`
	Notes         string                     `json:"notes"`
	Lines         []VendorPriceListLineInput `json:"lines"`
}

// VendorPriceListFilter filters vendor price list listings.
type VendorPriceListFilter struct {
	VendorID string
	Active   *bool
	Limit    int
	Offset   int
}

// VendorPriceListImportResult summarizes a batch JSON import/upsert.
type VendorPriceListImportResult struct {
	Created int      `json:"created"`
	Updated int      `json:"updated"`
	Lines   int      `json:"lines"`
	Errors  []string `json:"errors"`
}

// ListVendorPriceLists lists vendor price lists (PUR-10).
func (s *Service) ListVendorPriceLists(ctx context.Context, actor *auth.Actor, f VendorPriceListFilter) ([]VendorPriceList, int, error) {
	if err := auth.AuthorizeAny(actor, []string{"purchase_orders:view", "contacts:view"}, ""); err != nil {
		return nil, 0, err
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}

	where := `WHERE 1=1`
	args := []any{}
	idx := 1
	if strings.TrimSpace(f.VendorID) != "" {
		where += fmt.Sprintf(" AND v.vendor_id = $%d", idx)
		args = append(args, strings.TrimSpace(f.VendorID))
		idx++
	}
	if f.Active != nil {
		where += fmt.Sprintf(" AND v.active = $%d", idx)
		args = append(args, *f.Active)
		idx++
	}

	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM vendor_price_list v "+where, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung daftar harga pemasok.", err)
	}

	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		SELECT v.id, v.vendor_id, p.code, p.name, v.code, v.name, v.currency,
		       v.effective_from::text, v.effective_to::text, v.active, v.notes,
		       v.created_by, v.created_at, v.updated_at
		FROM vendor_price_list v
		JOIN party p ON p.id = v.vendor_id
		%s
		ORDER BY v.effective_from DESC, v.code ASC
		LIMIT $%d OFFSET $%d
	`, where, idx, idx+1), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar harga pemasok.", err)
	}
	defer rows.Close()

	out := []VendorPriceList{}
	for rows.Next() {
		var v VendorPriceList
		if err := rows.Scan(
			&v.ID, &v.VendorID, &v.VendorCode, &v.VendorName, &v.Code, &v.Name, &v.Currency,
			&v.EffectiveFrom, &v.EffectiveTo, &v.Active, &v.Notes,
			&v.CreatedBy, &v.CreatedAt, &v.UpdatedAt,
		); err != nil {
			return nil, 0, shared.Internal("Gagal memindai daftar harga pemasok.", err)
		}
		v.Lines = []VendorPriceListLine{}
		out = append(out, v)
	}
	return out, total, rows.Err()
}

// GetVendorPriceList fetches a single vendor price list with lines (PUR-10).
func (s *Service) GetVendorPriceList(ctx context.Context, actor *auth.Actor, id string) (*VendorPriceList, error) {
	if err := auth.AuthorizeAny(actor, []string{"purchase_orders:view", "contacts:view"}, ""); err != nil {
		return nil, err
	}
	var v VendorPriceList
	err := s.pool.QueryRow(ctx, `
		SELECT v.id, v.vendor_id, p.code, p.name, v.code, v.name, v.currency,
		       v.effective_from::text, v.effective_to::text, v.active, v.notes,
		       v.created_by, v.created_at, v.updated_at
		FROM vendor_price_list v
		JOIN party p ON p.id = v.vendor_id
		WHERE v.id = $1
	`, id).Scan(
		&v.ID, &v.VendorID, &v.VendorCode, &v.VendorName, &v.Code, &v.Name, &v.Currency,
		&v.EffectiveFrom, &v.EffectiveTo, &v.Active, &v.Notes,
		&v.CreatedBy, &v.CreatedAt, &v.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Daftar harga pemasok tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar harga pemasok.", err)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT l.id, l.price_list_id, l.item_id, i.sku, i.name, l.uom_id, u.code,
		       l.min_qty::text, l.unit_price::text, l.lead_time_days
		FROM vendor_price_list_line l
		JOIN item i ON i.id = l.item_id
		JOIN uom u ON u.id = l.uom_id
		WHERE l.price_list_id = $1
		ORDER BY i.sku ASC, l.min_qty ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris daftar harga pemasok.", err)
	}
	defer rows.Close()

	v.Lines = []VendorPriceListLine{}
	for rows.Next() {
		var l VendorPriceListLine
		if err := rows.Scan(&l.ID, &l.PriceListID, &l.ItemID, &l.SKU, &l.ItemName,
			&l.UOMID, &l.UOMCode, &l.MinQty, &l.UnitPrice, &l.LeadTimeDays); err != nil {
			return nil, shared.Internal("Gagal memindai baris daftar harga pemasok.", err)
		}
		if actor.ShouldHideCost("purchase_orders:view") {
			l.UnitPrice = ""
		}
		v.Lines = append(v.Lines, l)
	}
	return &v, rows.Err()
}

type parsedVPLLine struct {
	itemID       string
	uomID        string
	minQty       decimal.Decimal
	unitPrice    decimal.Decimal
	leadTimeDays int
}

func validateVPLLines(lines []VendorPriceListLineInput) ([]parsedVPLLine, error) {
	out := make([]parsedVPLLine, 0, len(lines))
	for i, l := range lines {
		itemID := strings.TrimSpace(l.ItemID)
		uomID := strings.TrimSpace(l.UOMID)
		if itemID == "" || uomID == "" {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: barang dan satuan wajib diisi.", i+1))
		}
		minQty := decimal.NewFromInt(1)
		if strings.TrimSpace(l.MinQty) != "" {
			var err error
			minQty, err = shared.ParseQty(l.MinQty)
			if err != nil {
				return nil, err
			}
		}
		if !minQty.IsPositive() {
			return nil, shared.BadRequest(fmt.Sprintf("Jumlah minimum pada baris %d harus lebih dari 0.", i+1))
		}
		price, err := decimal.NewFromString(strings.TrimSpace(l.UnitPrice))
		if err != nil || price.IsNegative() {
			return nil, shared.BadRequest(fmt.Sprintf("Harga satuan pada baris %d tidak valid.", i+1))
		}
		out = append(out, parsedVPLLine{
			itemID:       itemID,
			uomID:        uomID,
			minQty:       minQty,
			unitPrice:    price.Round(6),
			leadTimeDays: l.LeadTimeDays,
		})
	}
	return out, nil
}

// CreateVendorPriceList creates a new vendor price list (PUR-10).
func (s *Service) CreateVendorPriceList(ctx context.Context, actor *auth.Actor, in VendorPriceListInput, meta system.AuditMeta) (*VendorPriceList, error) {
	if err := auth.Authorize(actor, "purchase_orders:create", ""); err != nil {
		return nil, err
	}
	in.VendorID = strings.TrimSpace(in.VendorID)
	in.Code = strings.TrimSpace(in.Code)
	in.Name = strings.TrimSpace(in.Name)
	if in.VendorID == "" || in.Code == "" || in.Name == "" {
		return nil, shared.BadRequest("Pemasok, kode, dan nama daftar harga wajib diisi.")
	}
	currency := strings.ToUpper(strings.TrimSpace(in.Currency))
	if currency == "" {
		currency = "IDR"
	}
	effFrom := parseDateOrToday(in.EffectiveFrom)
	active := true
	if in.Active != nil {
		active = *in.Active
	}
	lines, err := validateVPLLines(in.Lines)
	if err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	id := shared.NewID("vpl")
	_, err = tx.Exec(ctx, `
		INSERT INTO vendor_price_list (
			id, vendor_id, code, name, currency, effective_from, effective_to, active, notes, created_by
		) VALUES ($1, $2, $3, $4, $5, $6::date, $7::date, $8, $9, $10)
	`, id, in.VendorID, in.Code, in.Name, currency, effFrom, emptyToNil(in.EffectiveTo), active, emptyToNil(in.Notes), actor.ID)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode daftar harga pemasok sudah digunakan untuk pemasok ini.")
		}
		return nil, shared.Internal("Gagal membuat daftar harga pemasok.", err)
	}

	for _, l := range lines {
		if _, err := tx.Exec(ctx, `
			INSERT INTO vendor_price_list_line (id, price_list_id, item_id, uom_id, min_qty, unit_price, lead_time_days)
			VALUES ($1, $2, $3, $4, $5::numeric, $6::numeric, $7)
			ON CONFLICT (price_list_id, item_id, uom_id, min_qty) DO UPDATE
			SET unit_price = EXCLUDED.unit_price, lead_time_days = EXCLUDED.lead_time_days
		`, shared.NewID("vpll"), id, l.itemID, l.uomID, shared.FormatQty(l.minQty), l.unitPrice.StringFixed(6), l.leadTimeDays); err != nil {
			return nil, shared.Internal("Gagal menyimpan baris daftar harga pemasok.", err)
		}
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "vendor_price_list_create", "vendor_price_list", &id, nil, nil, in, "Buat daftar harga pemasok", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan daftar harga pemasok.", err)
	}
	return s.GetVendorPriceList(ctx, actor, id)
}

// UpdateVendorPriceList updates a vendor price list and replaces its lines if provided (PUR-10).
func (s *Service) UpdateVendorPriceList(ctx context.Context, actor *auth.Actor, id string, in VendorPriceListInput, meta system.AuditMeta) (*VendorPriceList, error) {
	if err := auth.Authorize(actor, "purchase_orders:create", ""); err != nil {
		return nil, err
	}
	existing, err := s.GetVendorPriceList(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	code := strings.TrimSpace(in.Code)
	if code == "" {
		code = existing.Code
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = existing.Name
	}
	currency := strings.ToUpper(strings.TrimSpace(in.Currency))
	if currency == "" {
		currency = existing.Currency
	}
	effFrom := strings.TrimSpace(in.EffectiveFrom)
	if effFrom == "" {
		effFrom = existing.EffectiveFrom
	}
	var effTo *string
	if strings.TrimSpace(in.EffectiveTo) != "" {
		effTo = emptyToNil(in.EffectiveTo)
	} else {
		effTo = existing.EffectiveTo
	}
	active := existing.Active
	if in.Active != nil {
		active = *in.Active
	}
	var notes *string
	if strings.TrimSpace(in.Notes) != "" {
		notes = emptyToNil(in.Notes)
	} else {
		notes = existing.Notes
	}

	var parsedLines []parsedVPLLine
	replaceLines := in.Lines != nil
	if replaceLines {
		parsedLines, err = validateVPLLines(in.Lines)
		if err != nil {
			return nil, err
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	_, err = tx.Exec(ctx, `
		UPDATE vendor_price_list
		SET code = $2, name = $3, currency = $4, effective_from = $5::date,
		    effective_to = $6::date, active = $7, notes = $8, updated_at = now()
		WHERE id = $1
	`, id, code, name, currency, effFrom, effTo, active, notes)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode daftar harga pemasok sudah digunakan untuk pemasok ini.")
		}
		return nil, shared.Internal("Gagal memperbarui daftar harga pemasok.", err)
	}

	if replaceLines {
		if _, err := tx.Exec(ctx, `DELETE FROM vendor_price_list_line WHERE price_list_id = $1`, id); err != nil {
			return nil, shared.Internal("Gagal menghapus baris lama.", err)
		}
		for _, l := range parsedLines {
			if _, err := tx.Exec(ctx, `
				INSERT INTO vendor_price_list_line (id, price_list_id, item_id, uom_id, min_qty, unit_price, lead_time_days)
				VALUES ($1, $2, $3, $4, $5::numeric, $6::numeric, $7)
				ON CONFLICT (price_list_id, item_id, uom_id, min_qty) DO UPDATE
				SET unit_price = EXCLUDED.unit_price, lead_time_days = EXCLUDED.lead_time_days
			`, shared.NewID("vpll"), id, l.itemID, l.uomID, shared.FormatQty(l.minQty), l.unitPrice.StringFixed(6), l.leadTimeDays); err != nil {
				return nil, shared.Internal("Gagal menyimpan baris daftar harga pemasok.", err)
			}
		}
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "vendor_price_list_update", "vendor_price_list", &id, nil, existing, in, "Perbarui daftar harga pemasok", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan daftar harga pemasok.", err)
	}
	return s.GetVendorPriceList(ctx, actor, id)
}

// ImportVendorPriceLists performs a batch JSON import with upsert by (vendor_id, code) and (price_list_id, item_id, uom_id, min_qty) (PUR-10).
func (s *Service) ImportVendorPriceLists(ctx context.Context, actor *auth.Actor, items []VendorPriceListInput, meta system.AuditMeta) (*VendorPriceListImportResult, error) {
	if err := auth.Authorize(actor, "purchase_orders:create", ""); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, shared.BadRequest("Data impor daftar harga pemasok tidak boleh kosong.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	res := &VendorPriceListImportResult{Errors: []string{}}
	for idx, in := range items {
		vendorID := strings.TrimSpace(in.VendorID)
		code := strings.TrimSpace(in.Code)
		name := strings.TrimSpace(in.Name)
		if vendorID == "" || code == "" || name == "" {
			res.Errors = append(res.Errors, fmt.Sprintf("Baris %d: pemasok, kode, dan nama wajib diisi.", idx+1))
			continue
		}
		lines, err := validateVPLLines(in.Lines)
		if err != nil {
			res.Errors = append(res.Errors, fmt.Sprintf("Item %d (%s): %s", idx+1, code, err.Error()))
			continue
		}
		currency := strings.ToUpper(strings.TrimSpace(in.Currency))
		if currency == "" {
			currency = "IDR"
		}
		effFrom := parseDateOrToday(in.EffectiveFrom)
		active := true
		if in.Active != nil {
			active = *in.Active
		}

		var existingID string
		err = tx.QueryRow(ctx, `SELECT id FROM vendor_price_list WHERE vendor_id = $1 AND code = $2`, vendorID, code).Scan(&existingID)
		if errors.Is(err, pgx.ErrNoRows) {
			existingID = shared.NewID("vpl")
			if _, err := tx.Exec(ctx, `
				INSERT INTO vendor_price_list (
					id, vendor_id, code, name, currency, effective_from, effective_to, active, notes, created_by
				) VALUES ($1, $2, $3, $4, $5, $6::date, $7::date, $8, $9, $10)
			`, existingID, vendorID, code, name, currency, effFrom, emptyToNil(in.EffectiveTo), active, emptyToNil(in.Notes), actor.ID); err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("Item %d (%s): gagal insert header.", idx+1, code))
				continue
			}
			res.Created++
		} else if err != nil {
			return nil, shared.Internal("Gagal memeriksa daftar harga pemasok.", err)
		} else {
			if _, err := tx.Exec(ctx, `
				UPDATE vendor_price_list
				SET name = $2, currency = $3, effective_from = $4::date,
				    effective_to = $5::date, active = $6, notes = $7, updated_at = now()
				WHERE id = $1
			`, existingID, name, currency, effFrom, emptyToNil(in.EffectiveTo), active, emptyToNil(in.Notes)); err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("Item %d (%s): gagal update header.", idx+1, code))
				continue
			}
			res.Updated++
		}

		for _, l := range lines {
			if _, err := tx.Exec(ctx, `
				INSERT INTO vendor_price_list_line (id, price_list_id, item_id, uom_id, min_qty, unit_price, lead_time_days)
				VALUES ($1, $2, $3, $4, $5::numeric, $6::numeric, $7)
				ON CONFLICT (price_list_id, item_id, uom_id, min_qty) DO UPDATE
				SET unit_price = EXCLUDED.unit_price, lead_time_days = EXCLUDED.lead_time_days
			`, shared.NewID("vpll"), existingID, l.itemID, l.uomID, shared.FormatQty(l.minQty), l.unitPrice.StringFixed(6), l.leadTimeDays); err != nil {
				res.Errors = append(res.Errors, fmt.Sprintf("Item %d (%s): gagal upsert baris %s.", idx+1, code, l.itemID))
				continue
			}
			res.Lines++
		}
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "vendor_price_list_import", "vendor_price_list", nil, nil, nil, res, "Impor batch daftar harga pemasok", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan impor daftar harga pemasok.", err)
	}
	return res, nil
}
