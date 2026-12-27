package catalog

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

// PromoRule represents a promotional discount or free-item rule (SAL-13).
type PromoRule struct {
	ID              string    `json:"id"`
	Code            string    `json:"code"`
	Name            string    `json:"name"`
	PromoType       string    `json:"promoType"` // percent_discount | fixed_discount | free_item
	BranchID        *string   `json:"branchId"`
	ItemID          *string   `json:"itemId"`
	MinQty          string    `json:"minQty"`
	MinAmount       string    `json:"minAmount"`
	DiscountPercent string    `json:"discountPercent"`
	DiscountAmount  string    `json:"discountAmount"`
	FreeItemID      *string   `json:"freeItemId"`
	FreeQty         string    `json:"freeQty"`
	Priority        int       `json:"priority"`
	Stackable       bool      `json:"stackable"`
	StartDate       string    `json:"startDate"`
	EndDate         *string   `json:"endDate"`
	Active          bool      `json:"active"`
	Notes           *string   `json:"notes"`
	CreatedBy       string    `json:"createdBy"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

// PromoFilter filters ListPromos.
type PromoFilter struct {
	BranchID string
	ItemID   string
	Active   *bool
	Date     string
}

// CreatePromoInput holds fields for creating a promo rule (SAL-13).
type CreatePromoInput struct {
	Code            string `json:"code"`
	Name            string `json:"name"`
	PromoType       string `json:"promoType"`
	BranchID        string `json:"branchId"`
	ItemID          string `json:"itemId"`
	MinQty          string `json:"minQty"`
	MinAmount       string `json:"minAmount"`
	DiscountPercent string `json:"discountPercent"`
	DiscountAmount  string `json:"discountAmount"`
	FreeItemID      string `json:"freeItemId"`
	FreeQty         string `json:"freeQty"`
	Priority        int    `json:"priority"`
	Stackable       bool   `json:"stackable"`
	StartDate       string `json:"startDate"`
	EndDate         string `json:"endDate"`
	Active          *bool  `json:"active"`
	Notes           string `json:"notes"`
}

// UpdatePromoInput holds fields for updating a promo rule (SAL-13).
type UpdatePromoInput struct {
	Name            string `json:"name"`
	PromoType       string `json:"promoType"`
	BranchID        string `json:"branchId"`
	ItemID          string `json:"itemId"`
	MinQty          string `json:"minQty"`
	MinAmount       string `json:"minAmount"`
	DiscountPercent string `json:"discountPercent"`
	DiscountAmount  string `json:"discountAmount"`
	FreeItemID      string `json:"freeItemId"`
	FreeQty         string `json:"freeQty"`
	Priority        *int   `json:"priority"`
	Stackable       *bool  `json:"stackable"`
	StartDate       string `json:"startDate"`
	EndDate         string `json:"endDate"`
	Active          *bool  `json:"active"`
	Notes           string `json:"notes"`
}

// EvaluatePromoLineInput represents a single cart/order line for promo evaluation.
type EvaluatePromoLineInput struct {
	ItemID string `json:"itemId"`
	Qty    string `json:"qty"`
	Amount string `json:"amount"`
}

// EvaluatePromosInput holds parameters for promo evaluation (SAL-13).
type EvaluatePromosInput struct {
	Date     string                   `json:"date"`
	BranchID string                   `json:"branchId"`
	ItemID   string                   `json:"itemId"`
	Qty      string                   `json:"qty"`
	Amount   string                   `json:"amount"`
	Lines    []EvaluatePromoLineInput `json:"lines"`
}

// AppliedPromo describes one promo rule applied during evaluation.
type AppliedPromo struct {
	PromoID         string  `json:"promoId"`
	Code            string  `json:"code"`
	Name            string  `json:"name"`
	PromoType       string  `json:"promoType"`
	Priority        int     `json:"priority"`
	Stackable       bool    `json:"stackable"`
	DiscountPercent string  `json:"discountPercent"`
	DiscountAmount  string  `json:"discountAmount"`
	FreeItemID      *string `json:"freeItemId"`
	FreeQty         string  `json:"freeQty"`
}

// FreeItemReward describes a free item earned from evaluated promos.
type FreeItemReward struct {
	ItemID string `json:"itemId"`
	Qty    string `json:"qty"`
}

// EvaluatePromosResult returns the computed discount and free items from active promos.
type EvaluatePromosResult struct {
	Date          string           `json:"date"`
	BranchID      string           `json:"branchId"`
	GrossAmount   string           `json:"grossAmount"`
	TotalDiscount string           `json:"totalDiscount"`
	NetAmount     string           `json:"netAmount"`
	AppliedPromos []AppliedPromo   `json:"appliedPromos"`
	FreeItems     []FreeItemReward `json:"freeItems"`
}

func validatePromoFields(promoType string, discountPct, discountAmt, freeQty decimal.Decimal, freeItemID, startDate, endDate string) error {
	switch promoType {
	case "percent_discount":
		if !discountPct.IsPositive() || discountPct.GreaterThan(decimal.NewFromInt(100)) {
			return shared.BadRequest("Persentase diskon harus lebih dari 0 dan maksimal 100.")
		}
	case "fixed_discount":
		if !discountAmt.IsPositive() {
			return shared.BadRequest("Nominal diskon harus lebih dari 0.")
		}
	case "free_item":
		if strings.TrimSpace(freeItemID) == "" {
			return shared.BadRequest("Barang gratis wajib dipilih untuk promo free_item.")
		}
		if !freeQty.IsPositive() {
			return shared.BadRequest("Kuantitas barang gratis harus lebih dari 0.")
		}
	default:
		return shared.BadRequest("Tipe promo harus percent_discount, fixed_discount, atau free_item.")
	}
	if strings.TrimSpace(startDate) == "" {
		return shared.BadRequest("Tanggal mulai promo wajib diisi.")
	}
	if strings.TrimSpace(endDate) != "" && strings.TrimSpace(endDate) < strings.TrimSpace(startDate) {
		return shared.BadRequest("Tanggal berakhir promo tidak boleh sebelum tanggal mulai.")
	}
	return nil
}

// ListPromos lists promo rules matching filter (SAL-13).
func (s *Service) ListPromos(ctx context.Context, actor *auth.Actor, f PromoFilter) ([]PromoRule, error) {
	if err := auth.AuthorizeAny(actor, []string{"sales_orders:view", "pricing:view"}, f.BranchID); err != nil {
		return nil, err
	}
	conds := []string{}
	args := []any{}
	idx := 1
	if v := strings.TrimSpace(f.BranchID); v != "" {
		conds = append(conds, fmt.Sprintf("(branch_id IS NULL OR branch_id = $%d)", idx))
		args = append(args, v)
		idx++
	}
	if v := strings.TrimSpace(f.ItemID); v != "" {
		conds = append(conds, fmt.Sprintf("(item_id IS NULL OR item_id = $%d)", idx))
		args = append(args, v)
		idx++
	}
	if f.Active != nil {
		conds = append(conds, fmt.Sprintf("active = $%d", idx))
		args = append(args, *f.Active)
		idx++
	}
	if v := strings.TrimSpace(f.Date); v != "" {
		conds = append(conds, fmt.Sprintf("start_date <= $%d::date AND (end_date IS NULL OR end_date >= $%d::date)", idx, idx))
		args = append(args, v)
		idx++
	}

	sql := `
		SELECT id, code, name, promo_type, branch_id, item_id,
		       min_qty::text, min_amount::text, discount_percent::text, discount_amount::text,
		       free_item_id, free_qty::text, priority, stackable,
		       start_date::text, end_date::text, active, notes,
		       created_by, created_at, updated_at
		FROM promo_rule
	`
	if len(conds) > 0 {
		sql += " WHERE " + strings.Join(conds, " AND ")
	}
	sql += " ORDER BY priority ASC, code ASC"

	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar promo.", err)
	}
	defer rows.Close()

	out := []PromoRule{}
	for rows.Next() {
		var p PromoRule
		if err := rows.Scan(
			&p.ID, &p.Code, &p.Name, &p.PromoType, &p.BranchID, &p.ItemID,
			&p.MinQty, &p.MinAmount, &p.DiscountPercent, &p.DiscountAmount,
			&p.FreeItemID, &p.FreeQty, &p.Priority, &p.Stackable,
			&p.StartDate, &p.EndDate, &p.Active, &p.Notes,
			&p.CreatedBy, &p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, shared.Internal("Gagal memindai aturan promo.", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca aturan promo.", err)
	}
	return out, nil
}

// GetPromo retrieves a single promo rule by ID (SAL-13).
func (s *Service) GetPromo(ctx context.Context, actor *auth.Actor, id string) (*PromoRule, error) {
	if err := auth.AuthorizeAny(actor, []string{"sales_orders:view", "pricing:view"}, ""); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, shared.BadRequest("ID promo wajib diisi.")
	}
	p, err := s.getPromoWithQuerier(ctx, s.pool, id)
	if err != nil {
		return nil, err
	}
	if p.BranchID != nil {
		if err := requireBranchAccess(actor, *p.BranchID); err != nil {
			return nil, err
		}
	}
	return p, nil
}

func (s *Service) getPromoWithQuerier(ctx context.Context, q rowQuerier, id string) (*PromoRule, error) {
	var p PromoRule
	err := q.QueryRow(ctx, `
		SELECT id, code, name, promo_type, branch_id, item_id,
		       min_qty::text, min_amount::text, discount_percent::text, discount_amount::text,
		       free_item_id, free_qty::text, priority, stackable,
		       start_date::text, end_date::text, active, notes,
		       created_by, created_at, updated_at
		FROM promo_rule
		WHERE id = $1
	`, id).Scan(
		&p.ID, &p.Code, &p.Name, &p.PromoType, &p.BranchID, &p.ItemID,
		&p.MinQty, &p.MinAmount, &p.DiscountPercent, &p.DiscountAmount,
		&p.FreeItemID, &p.FreeQty, &p.Priority, &p.Stackable,
		&p.StartDate, &p.EndDate, &p.Active, &p.Notes,
		&p.CreatedBy, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Aturan promo tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca aturan promo.", err)
	}
	return &p, nil
}

// CreatePromo creates a new promotional rule (SAL-13).
func (s *Service) CreatePromo(ctx context.Context, actor *auth.Actor, in CreatePromoInput, meta system.AuditMeta) (*PromoRule, error) {
	if err := auth.AuthorizeAny(actor, []string{"sales_orders:create", "pricing:view"}, strings.TrimSpace(in.BranchID)); err != nil {
		return nil, err
	}
	in.Code = strings.TrimSpace(in.Code)
	in.Name = strings.TrimSpace(in.Name)
	in.PromoType = strings.TrimSpace(in.PromoType)
	if in.Code == "" || in.Name == "" {
		return nil, shared.BadRequest("Kode dan nama promo wajib diisi.")
	}
	minQty, err := parseOptionalQty(in.MinQty)
	if err != nil {
		return nil, err
	}
	minAmt, err := parseOptionalMoney(in.MinAmount)
	if err != nil {
		return nil, err
	}
	discPct, err := parsePercent(in.DiscountPercent)
	if err != nil {
		return nil, err
	}
	discAmt, err := parseOptionalMoney(in.DiscountAmount)
	if err != nil {
		return nil, err
	}
	freeQty, err := parseOptionalQty(in.FreeQty)
	if err != nil {
		return nil, err
	}
	if err := validatePromoFields(in.PromoType, discPct, discAmt, freeQty, in.FreeItemID, in.StartDate, in.EndDate); err != nil {
		return nil, err
	}
	priority := in.Priority
	if priority <= 0 {
		priority = 10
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

	id := shared.NewID("prm")
	if _, err := tx.Exec(ctx, `
		INSERT INTO promo_rule (
			id, code, name, promo_type, branch_id, item_id,
			min_qty, min_amount, discount_percent, discount_amount,
			free_item_id, free_qty, priority, stackable,
			start_date, end_date, active, notes, created_by
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			$7::numeric, $8::numeric, $9::numeric, $10::numeric,
			$11, $12::numeric, $13, $14,
			$15::date, $16::date, $17, $18, $19
		)
	`, id, in.Code, in.Name, in.PromoType, emptyToNil(in.BranchID), emptyToNil(in.ItemID),
		shared.FormatQty(minQty), shared.FormatMoney(minAmt), discPct.StringFixed(4), shared.FormatMoney(discAmt),
		emptyToNil(in.FreeItemID), shared.FormatQty(freeQty), priority, in.Stackable,
		strings.TrimSpace(in.StartDate), emptyToNil(in.EndDate), active, emptyToNil(in.Notes), actor.ID); err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode promo sudah digunakan: " + in.Code)
		}
		if isForeignKeyViolation(err) {
			return nil, shared.BadRequest("Cabang atau barang pada aturan promo tidak valid.")
		}
		return nil, shared.Internal("Gagal membuat aturan promo.", err)
	}

	p, err := s.getPromoWithQuerier(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "promo_create", "promo_rule", &p.ID, p.BranchID, nil, p, "Buat aturan promo", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan aturan promo.", err)
	}
	return p, nil
}

// UpdatePromo updates an existing promo rule (SAL-13).
func (s *Service) UpdatePromo(ctx context.Context, actor *auth.Actor, id string, in UpdatePromoInput, meta system.AuditMeta) (*PromoRule, error) {
	if err := auth.AuthorizeAny(actor, []string{"sales_orders:create", "pricing:view"}, ""); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, shared.BadRequest("ID promo wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	before, err := s.getPromoWithQuerier(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if before.BranchID != nil {
		if err := requireBranchAccess(actor, *before.BranchID); err != nil {
			return nil, err
		}
	}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = before.Name
	}
	promoType := strings.TrimSpace(in.PromoType)
	if promoType == "" {
		promoType = before.PromoType
	}
	branchID := before.BranchID
	if in.BranchID != "" {
		branchID = emptyToNil(in.BranchID)
	}
	itemID := before.ItemID
	if in.ItemID != "" {
		itemID = emptyToNil(in.ItemID)
	}
	minQtyStr := before.MinQty
	if strings.TrimSpace(in.MinQty) != "" {
		d, err := shared.ParseQty(in.MinQty)
		if err != nil {
			return nil, err
		}
		minQtyStr = shared.FormatQty(d)
	}
	minAmtStr := before.MinAmount
	if strings.TrimSpace(in.MinAmount) != "" {
		d, err := shared.ParseMoney(in.MinAmount)
		if err != nil {
			return nil, err
		}
		minAmtStr = shared.FormatMoney(d)
	}
	discPct, _ := decimal.NewFromString(before.DiscountPercent)
	if strings.TrimSpace(in.DiscountPercent) != "" {
		d, err := parsePercent(in.DiscountPercent)
		if err != nil {
			return nil, err
		}
		discPct = d
	}
	discAmt, _ := decimal.NewFromString(before.DiscountAmount)
	if strings.TrimSpace(in.DiscountAmount) != "" {
		d, err := shared.ParseMoney(in.DiscountAmount)
		if err != nil {
			return nil, err
		}
		discAmt = d
	}
	freeItemID := before.FreeItemID
	if in.FreeItemID != "" {
		freeItemID = emptyToNil(in.FreeItemID)
	}
	freeQty, _ := decimal.NewFromString(before.FreeQty)
	if strings.TrimSpace(in.FreeQty) != "" {
		d, err := shared.ParseQty(in.FreeQty)
		if err != nil {
			return nil, err
		}
		freeQty = d
	}
	priority := before.Priority
	if in.Priority != nil && *in.Priority > 0 {
		priority = *in.Priority
	}
	stackable := before.Stackable
	if in.Stackable != nil {
		stackable = *in.Stackable
	}
	startDate := before.StartDate
	if strings.TrimSpace(in.StartDate) != "" {
		startDate = strings.TrimSpace(in.StartDate)
	}
	endDate := before.EndDate
	if in.EndDate != "" {
		endDate = emptyToNil(in.EndDate)
	}
	active := before.Active
	if in.Active != nil {
		active = *in.Active
	}
	notes := before.Notes
	if in.Notes != "" {
		notes = emptyToNil(in.Notes)
	}

	if err := validatePromoFields(promoType, discPct, discAmt, freeQty, derefStr(freeItemID), startDate, derefStr(endDate)); err != nil {
		return nil, err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE promo_rule
		SET name = $2, promo_type = $3, branch_id = $4, item_id = $5,
		    min_qty = $6::numeric, min_amount = $7::numeric,
		    discount_percent = $8::numeric, discount_amount = $9::numeric,
		    free_item_id = $10, free_qty = $11::numeric,
		    priority = $12, stackable = $13, start_date = $14::date, end_date = $15::date,
		    active = $16, notes = $17, updated_at = now()
		WHERE id = $1
	`, id, name, promoType, branchID, itemID,
		minQtyStr, minAmtStr, discPct.StringFixed(4), shared.FormatMoney(discAmt),
		freeItemID, shared.FormatQty(freeQty), priority, stackable, startDate, endDate, active, notes); err != nil {
		return nil, shared.Internal("Gagal memperbarui aturan promo.", err)
	}

	after, err := s.getPromoWithQuerier(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "promo_update", "promo_rule", &after.ID, after.BranchID, before, after, "Ubah aturan promo", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan aturan promo.", err)
	}
	return after, nil
}

// EvaluatePromos evaluates active promo rules for a cart/line ordered by priority ASC,
// honoring active date window, branch, item, min_qty, min_amount, and stackable flag (SAL-13).
func (s *Service) EvaluatePromos(ctx context.Context, actor *auth.Actor, in EvaluatePromosInput) (*EvaluatePromosResult, error) {
	if err := auth.AuthorizeAny(actor, []string{"sales_orders:view", "sales_orders:create", "pricing:view"}, strings.TrimSpace(in.BranchID)); err != nil {
		return nil, err
	}
	evalDate := strings.TrimSpace(in.Date)
	if evalDate == "" {
		evalDate = shared.TodayDate(shared.DefaultTimezone)
	}
	branchID := strings.TrimSpace(in.BranchID)

	type parsedLine struct {
		itemID string
		qty    decimal.Decimal
		amount decimal.Decimal
	}
	lines := []parsedLine{}
	totalQty := decimal.Zero
	grossAmount := decimal.Zero

	if len(in.Lines) > 0 {
		for _, l := range in.Lines {
			q, err := parseOptionalQty(l.Qty)
			if err != nil {
				return nil, err
			}
			a, err := parseOptionalMoney(l.Amount)
			if err != nil {
				return nil, err
			}
			if q.IsNegative() || a.IsNegative() {
				return nil, shared.BadRequest("Kuantitas dan nominal evaluasi promo tidak boleh negatif.")
			}
			lines = append(lines, parsedLine{itemID: strings.TrimSpace(l.ItemID), qty: q, amount: a})
			totalQty = totalQty.Add(q)
			grossAmount = grossAmount.Add(a)
		}
	} else {
		q, err := parseOptionalQty(in.Qty)
		if err != nil {
			return nil, err
		}
		a, err := parseOptionalMoney(in.Amount)
		if err != nil {
			return nil, err
		}
		if q.IsNegative() || a.IsNegative() {
			return nil, shared.BadRequest("Kuantitas dan nominal evaluasi promo tidak boleh negatif.")
		}
		if strings.TrimSpace(in.ItemID) != "" {
			lines = append(lines, parsedLine{itemID: strings.TrimSpace(in.ItemID), qty: q, amount: a})
		}
		totalQty = q
		grossAmount = a
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id, code, name, promo_type, branch_id, item_id,
		       min_qty::text, min_amount::text, discount_percent::text, discount_amount::text,
		       free_item_id, free_qty::text, priority, stackable,
		       start_date::text, end_date::text, active, notes,
		       created_by, created_at, updated_at
		FROM promo_rule
		WHERE active = true
		  AND start_date <= $1::date
		  AND (end_date IS NULL OR end_date >= $1::date)
		  AND ($2 = '' OR branch_id IS NULL OR branch_id = $2)
		ORDER BY priority ASC, code ASC
	`, evalDate, branchID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca aturan promo aktif.", err)
	}
	defer rows.Close()

	rules := []PromoRule{}
	for rows.Next() {
		var p PromoRule
		if err := rows.Scan(
			&p.ID, &p.Code, &p.Name, &p.PromoType, &p.BranchID, &p.ItemID,
			&p.MinQty, &p.MinAmount, &p.DiscountPercent, &p.DiscountAmount,
			&p.FreeItemID, &p.FreeQty, &p.Priority, &p.Stackable,
			&p.StartDate, &p.EndDate, &p.Active, &p.Notes,
			&p.CreatedBy, &p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, shared.Internal("Gagal memindai aturan promo aktif.", err)
		}
		rules = append(rules, p)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca aturan promo aktif.", err)
	}

	remainingAmount := grossAmount
	totalDiscount := decimal.Zero
	applied := []AppliedPromo{}
	freeMap := map[string]decimal.Decimal{}
	freeOrder := []string{}
	stopAfterNonStackable := false
	hundred := decimal.NewFromInt(100)

	for _, r := range rules {
		if stopAfterNonStackable {
			break
		}
		if len(applied) > 0 && !r.Stackable {
			continue
		}

		minQty, _ := decimal.NewFromString(r.MinQty)
		minAmt, _ := decimal.NewFromString(r.MinAmount)

		eligibleQty := totalQty
		eligibleAmt := remainingAmount
		if r.ItemID != nil && *r.ItemID != "" {
			matched := false
			itemQty := decimal.Zero
			itemAmt := decimal.Zero
			for _, l := range lines {
				if l.itemID == *r.ItemID {
					matched = true
					itemQty = itemQty.Add(l.qty)
					itemAmt = itemAmt.Add(l.amount)
				}
			}
			if !matched {
				continue
			}
			eligibleQty = itemQty
			eligibleAmt = itemAmt
			if eligibleAmt.GreaterThan(remainingAmount) {
				eligibleAmt = remainingAmount
			}
		}

		if eligibleQty.LessThan(minQty) || eligibleAmt.LessThan(minAmt) {
			continue
		}

		discPct, _ := decimal.NewFromString(r.DiscountPercent)
		discAmt, _ := decimal.NewFromString(r.DiscountAmount)
		freeQty, _ := decimal.NewFromString(r.FreeQty)

		appliedDisc := decimal.Zero
		appliedFreeQty := decimal.Zero

		switch r.PromoType {
		case "percent_discount":
			appliedDisc = shared.RoundMoney(eligibleAmt.Mul(discPct).Div(hundred))
			if appliedDisc.GreaterThan(remainingAmount) {
				appliedDisc = remainingAmount
			}
			remainingAmount = remainingAmount.Sub(appliedDisc)
			totalDiscount = totalDiscount.Add(appliedDisc)
		case "fixed_discount":
			appliedDisc = shared.RoundMoney(discAmt)
			if appliedDisc.GreaterThan(remainingAmount) {
				appliedDisc = remainingAmount
			}
			remainingAmount = remainingAmount.Sub(appliedDisc)
			totalDiscount = totalDiscount.Add(appliedDisc)
		case "free_item":
			if r.FreeItemID != nil && *r.FreeItemID != "" && freeQty.IsPositive() {
				appliedFreeQty = freeQty
				if _, ok := freeMap[*r.FreeItemID]; !ok {
					freeOrder = append(freeOrder, *r.FreeItemID)
				}
				freeMap[*r.FreeItemID] = freeMap[*r.FreeItemID].Add(freeQty)
			}
		}

		applied = append(applied, AppliedPromo{
			PromoID:         r.ID,
			Code:            r.Code,
			Name:            r.Name,
			PromoType:       r.PromoType,
			Priority:        r.Priority,
			Stackable:       r.Stackable,
			DiscountPercent: discPct.StringFixed(4),
			DiscountAmount:  shared.FormatMoney(appliedDisc),
			FreeItemID:      r.FreeItemID,
			FreeQty:         shared.FormatQty(appliedFreeQty),
		})

		if !r.Stackable {
			stopAfterNonStackable = true
		}
	}

	freeItems := make([]FreeItemReward, 0, len(freeOrder))
	for _, iid := range freeOrder {
		freeItems = append(freeItems, FreeItemReward{
			ItemID: iid,
			Qty:    shared.FormatQty(freeMap[iid]),
		})
	}

	return &EvaluatePromosResult{
		Date:          evalDate,
		BranchID:      branchID,
		GrossAmount:   shared.FormatMoney(grossAmount),
		TotalDiscount: shared.FormatMoney(totalDiscount),
		NetAmount:     shared.FormatMoney(remainingAmount),
		AppliedPromos: applied,
		FreeItems:     freeItems,
	}, nil
}
