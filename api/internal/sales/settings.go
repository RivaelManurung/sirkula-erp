package sales

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// SalesSetting stores global sales control policies (SAL-04, SAL-10, SAL-23, SAL-26, SAL-27).
type SalesSetting struct {
	ID                           string            `json:"id"`
	RequireSoBeforeInvoice       bool              `json:"requireSoBeforeInvoice"`
	RequireDeliveryBeforeInvoice bool              `json:"requireDeliveryBeforeInvoice"`
	DefaultCreditLimit           string            `json:"defaultCreditLimit"`
	OverdueDaysBlock             int               `json:"overdueDaysBlock"`
	BelowCostPolicy              string            `json:"belowCostPolicy"`
	PriceChangePolicy            string            `json:"priceChangePolicy"`
	RoleDiscountLimits           map[string]string `json:"roleDiscountLimits"`
	UpdatedBy                    *string           `json:"updatedBy,omitempty"`
	UpdatedAt                    time.Time         `json:"updatedAt"`
}

// SalesSettingInput updates global sales settings.
type SalesSettingInput struct {
	RequireSoBeforeInvoice       *bool             `json:"requireSoBeforeInvoice"`
	RequireDeliveryBeforeInvoice *bool             `json:"requireDeliveryBeforeInvoice"`
	DefaultCreditLimit           *string           `json:"defaultCreditLimit"`
	OverdueDaysBlock             *int              `json:"overdueDaysBlock"`
	BelowCostPolicy              *string           `json:"belowCostPolicy"`
	PriceChangePolicy            *string           `json:"priceChangePolicy"`
	RoleDiscountLimits           map[string]string `json:"roleDiscountLimits"`
}

// CustomerSetting stores customer-specific sales controls (SAL-10, SAL-12, SAL-23, SAL-29, INV-26).
type CustomerSetting struct {
	PartyID             string    `json:"partyId"`
	RequireSo           *bool     `json:"requireSo,omitempty"`
	RequireDelivery     *bool     `json:"requireDelivery,omitempty"`
	CreditLimitOverride *string   `json:"creditLimitOverride,omitempty"`
	OverdueDaysBlock    *int      `json:"overdueDaysBlock,omitempty"`
	MinShelfLifeDays    *int      `json:"minShelfLifeDays,omitempty"`
	Frozen              bool      `json:"frozen"`
	FrozenReason        *string   `json:"frozenReason,omitempty"`
	SalespersonID       *string   `json:"salespersonId,omitempty"`
	SalespersonName     *string   `json:"salespersonName,omitempty"`
	UpdatedBy           *string   `json:"updatedBy,omitempty"`
	UpdatedAt           time.Time `json:"updatedAt"`
}

// CustomerSettingInput updates customer-specific sales controls.
type CustomerSettingInput struct {
	RequireSo           *bool   `json:"requireSo"`
	RequireDelivery     *bool   `json:"requireDelivery"`
	CreditLimitOverride *string `json:"creditLimitOverride"`
	OverdueDaysBlock    *int    `json:"overdueDaysBlock"`
	MinShelfLifeDays    *int    `json:"minShelfLifeDays"`
	Frozen              *bool   `json:"frozen"`
	FrozenReason        *string `json:"frozenReason"`
	SalespersonID       *string `json:"salespersonId"`
}

// PriceList represents a customer/group/general price list (SAL-03).
type PriceList struct {
	ID             string          `json:"id"`
	Code           string          `json:"code"`
	Name           string          `json:"name"`
	PartyID        *string         `json:"partyId,omitempty"`
	PartyName      *string         `json:"partyName,omitempty"`
	PartyGroupID   *string         `json:"partyGroupId,omitempty"`
	PartyGroupName *string         `json:"partyGroupName,omitempty"`
	Currency       string          `json:"currency"`
	EffectiveFrom  string          `json:"effectiveFrom"`
	EffectiveTo    *string         `json:"effectiveTo,omitempty"`
	Priority       int             `json:"priority"`
	Active         bool            `json:"active"`
	CreatedBy      string          `json:"createdBy"`
	CreatedAt      time.Time       `json:"createdAt"`
	UpdatedAt      time.Time       `json:"updatedAt"`
	ItemCount      int             `json:"itemCount,omitempty"`
	Items          []PriceListItem `json:"items,omitempty"`
}

// PriceListItem represents a single price tier row in a price list.
type PriceListItem struct {
	ID          string `json:"id"`
	PriceListID string `json:"priceListId"`
	ItemID      string `json:"itemId"`
	ItemSKU     string `json:"itemSku,omitempty"`
	ItemName    string `json:"itemName,omitempty"`
	UomID       string `json:"uomId"`
	UomCode     string `json:"uomCode,omitempty"`
	MinQty      string `json:"minQty"`
	UnitPrice   string `json:"unitPrice"`
}

// PriceListFilter filters ListPriceLists.
type PriceListFilter struct {
	Search       string
	PartyID      string
	PartyGroupID string
	Active       *bool
	Limit        int
	Offset       int
}

// PriceListItemInput represents a price tier to insert/replace.
type PriceListItemInput struct {
	ItemID    string `json:"itemId"`
	UomID     string `json:"uomId"`
	MinQty    string `json:"minQty"`
	UnitPrice string `json:"unitPrice"`
}

// PriceListInput creates or updates a price list.
type PriceListInput struct {
	Code          string               `json:"code"`
	Name          string               `json:"name"`
	PartyID       string               `json:"partyId"`
	PartyGroupID  string               `json:"partyGroupId"`
	Currency      string               `json:"currency"`
	EffectiveFrom string               `json:"effectiveFrom"`
	EffectiveTo   string               `json:"effectiveTo"`
	Priority      *int                 `json:"priority"`
	Active        *bool                `json:"active"`
	Items         []PriceListItemInput `json:"items"`
}

// ResolvedPrice is the effective price computed for a customer/item/uom/qty/date.
type ResolvedPrice struct {
	PriceListID   string `json:"priceListId"`
	PriceListCode string `json:"priceListCode"`
	PriceListName string `json:"priceListName"`
	Scope         string `json:"scope"` // customer | group | general
	ItemID        string `json:"itemId"`
	UomID         string `json:"uomId"`
	MinQty        string `json:"minQty"`
	UnitPrice     string `json:"unitPrice"`
	Currency      string `json:"currency"`
	EffectiveFrom string `json:"effectiveFrom"`
	EffectiveTo   string `json:"effectiveTo,omitempty"`
}

func loadSalesSettingTx(ctx context.Context, tx pgx.Tx) (*SalesSetting, error) {
	s := &SalesSetting{
		ID:                           "default",
		RequireSoBeforeInvoice:       true,
		RequireDeliveryBeforeInvoice: true,
		DefaultCreditLimit:           "0.00",
		OverdueDaysBlock:             0,
		BelowCostPolicy:              "warn",
		PriceChangePolicy:            "warn",
		RoleDiscountLimits:           map[string]string{},
	}
	var rawLimits []byte
	var defLimit string
	err := tx.QueryRow(ctx, `
		SELECT id, require_so_before_invoice, require_delivery_before_invoice,
		       default_credit_limit::text, overdue_days_block,
		       below_cost_policy, price_change_policy, role_discount_limits,
		       updated_by, updated_at
		FROM sales_setting WHERE id = 'default'
	`).Scan(
		&s.ID, &s.RequireSoBeforeInvoice, &s.RequireDeliveryBeforeInvoice,
		&defLimit, &s.OverdueDaysBlock,
		&s.BelowCostPolicy, &s.PriceChangePolicy, &rawLimits,
		&s.UpdatedBy, &s.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, nil
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca pengaturan penjualan.", err)
	}
	s.DefaultCreditLimit = moneyStr(mustDec(defLimit))
	if len(rawLimits) > 0 {
		_ = json.Unmarshal(rawLimits, &s.RoleDiscountLimits)
	}
	if s.RoleDiscountLimits == nil {
		s.RoleDiscountLimits = map[string]string{}
	}
	return s, nil
}

// GetSalesSetting returns the singleton sales control settings.
func (s *Service) GetSalesSetting(ctx context.Context, actor *auth.Actor) (*SalesSetting, error) {
	if err := requireAnyPerm(actor, [][2]string{{"sales_orders", "view"}, {"admin_settings", "view"}}); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)
	return loadSalesSettingTx(ctx, tx)
}

// UpdateSalesSetting updates the singleton sales control settings.
func (s *Service) UpdateSalesSetting(ctx context.Context, actor *auth.Actor, in SalesSettingInput, meta system.AuditMeta) (*SalesSetting, error) {
	if err := requirePerm(actor, "admin_settings", "create"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	cur, err := loadSalesSettingTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	before := *cur

	if in.RequireSoBeforeInvoice != nil {
		cur.RequireSoBeforeInvoice = *in.RequireSoBeforeInvoice
	}
	if in.RequireDeliveryBeforeInvoice != nil {
		cur.RequireDeliveryBeforeInvoice = *in.RequireDeliveryBeforeInvoice
	}
	if in.DefaultCreditLimit != nil {
		d, err := parseOptionalMoney(*in.DefaultCreditLimit)
		if err != nil || d.IsNegative() {
			return nil, shared.BadRequest("Plafon kredit default harus berupa angka desimal >= 0.")
		}
		cur.DefaultCreditLimit = moneyStr(d)
	}
	if in.OverdueDaysBlock != nil {
		if *in.OverdueDaysBlock < 0 {
			return nil, shared.BadRequest("Batas hari jatuh tempo tidak boleh negatif.")
		}
		cur.OverdueDaysBlock = *in.OverdueDaysBlock
	}
	if in.BelowCostPolicy != nil {
		p := strings.ToLower(strings.TrimSpace(*in.BelowCostPolicy))
		if p != "allow" && p != "warn" && p != "block" {
			return nil, shared.BadRequest("belowCostPolicy harus allow, warn, atau block.")
		}
		cur.BelowCostPolicy = p
	}
	if in.PriceChangePolicy != nil {
		p := strings.ToLower(strings.TrimSpace(*in.PriceChangePolicy))
		if p != "allow" && p != "warn" && p != "block" {
			return nil, shared.BadRequest("priceChangePolicy harus allow, warn, atau block.")
		}
		cur.PriceChangePolicy = p
	}
	if in.RoleDiscountLimits != nil {
		cleaned := make(map[string]string, len(in.RoleDiscountLimits))
		for k, v := range in.RoleDiscountLimits {
			role := strings.TrimSpace(k)
			if role == "" {
				continue
			}
			d, err := decimal.NewFromString(strings.TrimSpace(v))
			if err != nil || d.IsNegative() || d.GreaterThan(decimal.NewFromInt(100)) {
				return nil, shared.BadRequest("Batas diskon peran " + role + " harus antara 0 dan 100.")
			}
			cleaned[role] = d.StringFixed(4)
		}
		cur.RoleDiscountLimits = cleaned
	}

	limitsJSON, _ := json.Marshal(cur.RoleDiscountLimits)
	err = tx.QueryRow(ctx, `
		INSERT INTO sales_setting (
			id, require_so_before_invoice, require_delivery_before_invoice,
			default_credit_limit, overdue_days_block,
			below_cost_policy, price_change_policy, role_discount_limits,
			updated_by, updated_at
		) VALUES ('default', $1, $2, $3::numeric, $4, $5, $6, $7::jsonb, $8, now())
		ON CONFLICT (id) DO UPDATE SET
			require_so_before_invoice = EXCLUDED.require_so_before_invoice,
			require_delivery_before_invoice = EXCLUDED.require_delivery_before_invoice,
			default_credit_limit = EXCLUDED.default_credit_limit,
			overdue_days_block = EXCLUDED.overdue_days_block,
			below_cost_policy = EXCLUDED.below_cost_policy,
			price_change_policy = EXCLUDED.price_change_policy,
			role_discount_limits = EXCLUDED.role_discount_limits,
			updated_by = EXCLUDED.updated_by,
			updated_at = now()
		RETURNING updated_at
	`, cur.RequireSoBeforeInvoice, cur.RequireDeliveryBeforeInvoice,
		cur.DefaultCreditLimit, cur.OverdueDaysBlock,
		cur.BelowCostPolicy, cur.PriceChangePolicy, limitsJSON,
		actor.ID,
	).Scan(&cur.UpdatedAt)
	if err != nil {
		return nil, shared.Internal("Gagal menyimpan pengaturan penjualan.", err)
	}
	cur.UpdatedBy = &actor.ID

	entityID := "default"
	if err := system.WriteAuditTx(ctx, tx, actor, "sales_setting.update", "sales_setting", &entityID, nil, before, cur, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return cur, nil
}

func loadCustomerSettingTx(ctx context.Context, tx pgx.Tx, partyID string) (*CustomerSetting, error) {
	cs := &CustomerSetting{
		PartyID: partyID,
		Frozen:  false,
	}
	var limitStr *string
	err := tx.QueryRow(ctx, `
		SELECT cs.party_id, cs.require_so, cs.require_delivery,
		       cs.credit_limit_override::text, cs.overdue_days_block, cs.min_shelf_life_days,
		       cs.frozen, cs.frozen_reason, cs.salesperson_id, u.name,
		       cs.updated_by, cs.updated_at
		FROM customer_setting cs
		LEFT JOIN app_user u ON u.id = cs.salesperson_id
		WHERE cs.party_id = $1
	`, partyID).Scan(
		&cs.PartyID, &cs.RequireSo, &cs.RequireDelivery,
		&limitStr, &cs.OverdueDaysBlock, &cs.MinShelfLifeDays,
		&cs.Frozen, &cs.FrozenReason, &cs.SalespersonID, &cs.SalespersonName,
		&cs.UpdatedBy, &cs.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return cs, nil
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca pengaturan pelanggan.", err)
	}
	if limitStr != nil {
		v := moneyStr(mustDec(*limitStr))
		cs.CreditLimitOverride = &v
	}
	return cs, nil
}

// GetCustomerSetting returns customer-specific sales settings.
func (s *Service) GetCustomerSetting(ctx context.Context, actor *auth.Actor, partyID string) (*CustomerSetting, error) {
	if err := requirePerm(actor, "contacts", "view"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT true FROM party WHERE id = $1`, partyID).Scan(&exists); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Pelanggan tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal memeriksa pelanggan.", err)
	}
	return loadCustomerSettingTx(ctx, tx, partyID)
}

// UpdateCustomerSetting updates customer-specific sales settings.
func (s *Service) UpdateCustomerSetting(ctx context.Context, actor *auth.Actor, partyID string, in CustomerSettingInput, meta system.AuditMeta) (*CustomerSetting, error) {
	if err := requirePerm(actor, "contacts", "create"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	var exists bool
	if err := tx.QueryRow(ctx, `SELECT true FROM party WHERE id = $1`, partyID).Scan(&exists); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Pelanggan tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal memeriksa pelanggan.", err)
	}

	before, err := loadCustomerSettingTx(ctx, tx, partyID)
	if err != nil {
		return nil, err
	}
	cur := *before

	if in.RequireSo != nil {
		cur.RequireSo = in.RequireSo
	}
	if in.RequireDelivery != nil {
		cur.RequireDelivery = in.RequireDelivery
	}
	if in.CreditLimitOverride != nil {
		trimmed := strings.TrimSpace(*in.CreditLimitOverride)
		if trimmed == "" {
			cur.CreditLimitOverride = nil
		} else {
			d, err := shared.ParseMoney(trimmed)
			if err != nil || d.IsNegative() {
				return nil, shared.BadRequest("creditLimitOverride harus berupa angka desimal >= 0.")
			}
			v := moneyStr(d)
			cur.CreditLimitOverride = &v
		}
	}
	if in.OverdueDaysBlock != nil {
		if *in.OverdueDaysBlock < 0 {
			return nil, shared.BadRequest("overdueDaysBlock tidak boleh negatif.")
		}
		cur.OverdueDaysBlock = in.OverdueDaysBlock
	}
	if in.MinShelfLifeDays != nil {
		if *in.MinShelfLifeDays < 0 {
			return nil, shared.BadRequest("minShelfLifeDays tidak boleh negatif.")
		}
		cur.MinShelfLifeDays = in.MinShelfLifeDays
	}
	if in.Frozen != nil {
		cur.Frozen = *in.Frozen
	}
	if in.FrozenReason != nil {
		cur.FrozenReason = strPtr(*in.FrozenReason)
	}
	if in.SalespersonID != nil {
		cur.SalespersonID = strPtr(*in.SalespersonID)
	}

	err = tx.QueryRow(ctx, `
		INSERT INTO customer_setting (
			party_id, require_so, require_delivery, credit_limit_override,
			overdue_days_block, min_shelf_life_days, frozen, frozen_reason,
			salesperson_id, updated_by, updated_at
		) VALUES ($1, $2, $3, $4::numeric, $5, $6, $7, $8, $9, $10, now())
		ON CONFLICT (party_id) DO UPDATE SET
			require_so = EXCLUDED.require_so,
			require_delivery = EXCLUDED.require_delivery,
			credit_limit_override = EXCLUDED.credit_limit_override,
			overdue_days_block = EXCLUDED.overdue_days_block,
			min_shelf_life_days = EXCLUDED.min_shelf_life_days,
			frozen = EXCLUDED.frozen,
			frozen_reason = EXCLUDED.frozen_reason,
			salesperson_id = EXCLUDED.salesperson_id,
			updated_by = EXCLUDED.updated_by,
			updated_at = now()
		RETURNING updated_at
	`, partyID, cur.RequireSo, cur.RequireDelivery, cur.CreditLimitOverride,
		cur.OverdueDaysBlock, cur.MinShelfLifeDays, cur.Frozen, cur.FrozenReason,
		cur.SalespersonID, actor.ID,
	).Scan(&cur.UpdatedAt)
	if err != nil {
		if isForeignKeyViolation(err) {
			return nil, shared.BadRequest("Salesperson tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal menyimpan pengaturan pelanggan.", err)
	}

	res, err := loadCustomerSettingTx(ctx, tx, partyID)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "customer_setting.update", "customer_setting", &partyID, nil, before, res, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// ListPriceLists returns paginated price lists.
func (s *Service) ListPriceLists(ctx context.Context, actor *auth.Actor, f PriceListFilter) ([]PriceList, int, error) {
	if err := requireAnyPerm(actor, [][2]string{{"price_lists", "view"}, {"sales_orders", "view"}}); err != nil {
		return nil, 0, err
	}
	limit, offset := normalizePaging(f.Limit, f.Offset)
	where := []string{"1=1"}
	args := []any{}
	addArg := func(v any) string {
		args = append(args, v)
		return "$" + string(rune('0'+len(args)))
	}
	if s := strings.TrimSpace(f.Search); s != "" {
		where = append(where, "(pl.code ILIKE "+addArg("%"+s+"%")+" OR pl.name ILIKE "+argsPlaceholder(len(args))+")")
	}
	if f.PartyID != "" {
		where = append(where, "pl.party_id = "+addArg(f.PartyID))
	}
	if f.PartyGroupID != "" {
		where = append(where, "pl.party_group_id = "+addArg(f.PartyGroupID))
	}
	if f.Active != nil {
		where = append(where, "pl.active = "+addArg(*f.Active))
	}
	// Replace addArg safely using fmt when >9 args (here max 5 args, still use helper below).
	_ = addArg
	cond := strings.Join(where, " AND ")

	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM price_list pl WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, shared.Internal("Gagal menghitung daftar harga.", err)
	}

	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, `
		SELECT pl.id, pl.code, pl.name, pl.party_id, p.name,
		       pl.party_group_id, pg.name, pl.currency,
		       pl.effective_from::text, pl.effective_to::text,
		       pl.priority, pl.active, pl.created_by, pl.created_at, pl.updated_at,
		       (SELECT count(*) FROM price_list_item pli WHERE pli.price_list_id = pl.id)
		FROM price_list pl
		LEFT JOIN party p ON p.id = pl.party_id
		LEFT JOIN party_group pg ON pg.id = pl.party_group_id
		WHERE `+cond+`
		ORDER BY pl.priority ASC, pl.effective_from DESC, pl.code ASC
		LIMIT `+argsPlaceholder(len(args)-1)+` OFFSET `+argsPlaceholder(len(args)), args...)
	if err != nil {
		return nil, 0, shared.Internal("Gagal membaca daftar harga.", err)
	}
	defer rows.Close()

	list := []PriceList{}
	for rows.Next() {
		var pl PriceList
		if err := rows.Scan(
			&pl.ID, &pl.Code, &pl.Name, &pl.PartyID, &pl.PartyName,
			&pl.PartyGroupID, &pl.PartyGroupName, &pl.Currency,
			&pl.EffectiveFrom, &pl.EffectiveTo,
			&pl.Priority, &pl.Active, &pl.CreatedBy, &pl.CreatedAt, &pl.UpdatedAt,
			&pl.ItemCount,
		); err != nil {
			return nil, 0, shared.Internal("Gagal memindai daftar harga.", err)
		}
		list = append(list, pl)
	}
	return list, total, nil
}

func argsPlaceholder(n int) string {
	return "$" + decimal.NewFromInt(int64(n)).String()
}

func loadPriceListTx(ctx context.Context, tx pgx.Tx, id string) (*PriceList, error) {
	var pl PriceList
	err := tx.QueryRow(ctx, `
		SELECT pl.id, pl.code, pl.name, pl.party_id, p.name,
		       pl.party_group_id, pg.name, pl.currency,
		       pl.effective_from::text, pl.effective_to::text,
		       pl.priority, pl.active, pl.created_by, pl.created_at, pl.updated_at
		FROM price_list pl
		LEFT JOIN party p ON p.id = pl.party_id
		LEFT JOIN party_group pg ON pg.id = pl.party_group_id
		WHERE pl.id = $1
	`, id).Scan(
		&pl.ID, &pl.Code, &pl.Name, &pl.PartyID, &pl.PartyName,
		&pl.PartyGroupID, &pl.PartyGroupName, &pl.Currency,
		&pl.EffectiveFrom, &pl.EffectiveTo,
		&pl.Priority, &pl.Active, &pl.CreatedBy, &pl.CreatedAt, &pl.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Daftar harga tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar harga.", err)
	}

	rows, err := tx.Query(ctx, `
		SELECT pli.id, pli.price_list_id, pli.item_id, i.sku, i.name,
		       pli.uom_id, u.code, pli.min_qty::text, pli.unit_price::text
		FROM price_list_item pli
		JOIN item i ON i.id = pli.item_id
		JOIN uom u ON u.id = pli.uom_id
		WHERE pli.price_list_id = $1
		ORDER BY i.sku ASC, u.code ASC, pli.min_qty ASC
	`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris daftar harga.", err)
	}
	defer rows.Close()

	pl.Items = []PriceListItem{}
	for rows.Next() {
		var it PriceListItem
		var minQty, unitPrice string
		if err := rows.Scan(&it.ID, &it.PriceListID, &it.ItemID, &it.ItemSKU, &it.ItemName, &it.UomID, &it.UomCode, &minQty, &unitPrice); err != nil {
			return nil, shared.Internal("Gagal memindai baris daftar harga.", err)
		}
		it.MinQty = qtyStr(mustDec(minQty))
		it.UnitPrice = mustDec(unitPrice).StringFixed(6)
		pl.Items = append(pl.Items, it)
	}
	pl.ItemCount = len(pl.Items)
	return &pl, nil
}

// GetPriceList returns a price list and its items.
func (s *Service) GetPriceList(ctx context.Context, actor *auth.Actor, id string) (*PriceList, error) {
	if err := requireAnyPerm(actor, [][2]string{{"price_lists", "view"}, {"sales_orders", "view"}}); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)
	return loadPriceListTx(ctx, tx, id)
}

func validateAndInsertPriceListItemsTx(ctx context.Context, tx pgx.Tx, priceListID string, items []PriceListItemInput) error {
	for _, it := range items {
		itemID := strings.TrimSpace(it.ItemID)
		uomID := strings.TrimSpace(it.UomID)
		if itemID == "" || uomID == "" {
			return shared.BadRequest("Barang dan satuan wajib diisi pada setiap baris daftar harga.")
		}
		minQty := decimal.NewFromInt(1)
		if strings.TrimSpace(it.MinQty) != "" {
			var err error
			minQty, err = parseStrictQty(it.MinQty, "jumlah minimum")
			if err != nil {
				return err
			}
		}
		if !minQty.IsPositive() {
			return shared.BadRequest("Jumlah minimum harus lebih dari 0.")
		}
		price, err := decimal.NewFromString(strings.TrimSpace(it.UnitPrice))
		if err != nil || price.IsNegative() {
			return shared.BadRequest("Harga satuan harus berupa angka desimal >= 0.")
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO price_list_item (id, price_list_id, item_id, uom_id, min_qty, unit_price)
			VALUES ($1, $2, $3, $4, $5::numeric, $6::numeric)
		`, shared.NewID("pli"), priceListID, itemID, uomID, minQty.StringFixed(6), price.StringFixed(6)); err != nil {
			if isUniqueViolation(err) {
				return shared.Conflict("Duplikat kombinasi barang, satuan, dan jumlah minimum dalam daftar harga.")
			}
			if isForeignKeyViolation(err) {
				return shared.BadRequest("Barang atau satuan pada daftar harga tidak ditemukan.")
			}
			return shared.Internal("Gagal menyimpan baris daftar harga.", err)
		}
	}
	return nil
}

// CreatePriceList creates a new price list with optional items.
func (s *Service) CreatePriceList(ctx context.Context, actor *auth.Actor, in PriceListInput, meta system.AuditMeta) (*PriceList, error) {
	if err := requirePerm(actor, "price_lists", "create"); err != nil {
		return nil, err
	}
	code := strings.TrimSpace(in.Code)
	name := strings.TrimSpace(in.Name)
	if code == "" || name == "" {
		return nil, shared.BadRequest("Kode dan nama daftar harga wajib diisi.")
	}
	effFrom := defaultDate(in.EffectiveFrom)
	if !validDate(effFrom) {
		return nil, shared.BadRequest("Format tanggal mulai berlaku harus YYYY-MM-DD.")
	}
	var effTo *string
	if strings.TrimSpace(in.EffectiveTo) != "" {
		v := strings.TrimSpace(in.EffectiveTo)
		if !validDate(v) {
			return nil, shared.BadRequest("Format tanggal akhir berlaku harus YYYY-MM-DD.")
		}
		if v < effFrom {
			return nil, shared.BadRequest("Tanggal akhir berlaku tidak boleh lebih awal dari tanggal mulai berlaku.")
		}
		effTo = &v
	}
	currency := strings.TrimSpace(in.Currency)
	if currency == "" {
		currency = "IDR"
	}
	priority := 100
	if in.Priority != nil {
		priority = *in.Priority
	}
	active := boolVal(in.Active, true)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	id := shared.NewID("pl")
	if _, err := tx.Exec(ctx, `
		INSERT INTO price_list (
			id, code, name, party_id, party_group_id, currency,
			effective_from, effective_to, priority, active, created_by
		) VALUES ($1, $2, $3, $4, $5, $6, $7::date, $8::date, $9, $10, $11)
	`, id, code, name, strPtr(in.PartyID), strPtr(in.PartyGroupID), currency,
		effFrom, effTo, priority, active, actor.ID); err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode daftar harga sudah digunakan.")
		}
		if isForeignKeyViolation(err) {
			return nil, shared.BadRequest("Pelanggan atau grup pelanggan tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membuat daftar harga.", err)
	}
	if len(in.Items) > 0 {
		if err := validateAndInsertPriceListItemsTx(ctx, tx, id, in.Items); err != nil {
			return nil, err
		}
	}
	res, err := loadPriceListTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "price_list.create", "price_list", &id, nil, nil, res, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// UpdatePriceList updates header fields (and replaces items if Items slice is non-nil).
func (s *Service) UpdatePriceList(ctx context.Context, actor *auth.Actor, id string, in PriceListInput, meta system.AuditMeta) (*PriceList, error) {
	if err := requirePerm(actor, "price_lists", "create"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	before, err := loadPriceListTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	code := strings.TrimSpace(in.Code)
	if code == "" {
		code = before.Code
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = before.Name
	}
	effFrom := before.EffectiveFrom
	if strings.TrimSpace(in.EffectiveFrom) != "" {
		effFrom = strings.TrimSpace(in.EffectiveFrom)
		if !validDate(effFrom) {
			return nil, shared.BadRequest("Format tanggal mulai berlaku harus YYYY-MM-DD.")
		}
	}
	effTo := before.EffectiveTo
	if in.EffectiveTo != "" {
		v := strings.TrimSpace(in.EffectiveTo)
		if !validDate(v) {
			return nil, shared.BadRequest("Format tanggal akhir berlaku harus YYYY-MM-DD.")
		}
		effTo = &v
	}
	if effTo != nil && *effTo < effFrom {
		return nil, shared.BadRequest("Tanggal akhir berlaku tidak boleh lebih awal dari tanggal mulai berlaku.")
	}
	currency := strings.TrimSpace(in.Currency)
	if currency == "" {
		currency = before.Currency
	}
	priority := before.Priority
	if in.Priority != nil {
		priority = *in.Priority
	}
	active := boolVal(in.Active, before.Active)

	if _, err := tx.Exec(ctx, `
		UPDATE price_list
		SET code = $2, name = $3, party_id = $4, party_group_id = $5, currency = $6,
		    effective_from = $7::date, effective_to = $8::date, priority = $9, active = $10, updated_at = now()
		WHERE id = $1
	`, id, code, name, strPtr(in.PartyID), strPtr(in.PartyGroupID), currency,
		effFrom, effTo, priority, active); err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode daftar harga sudah digunakan.")
		}
		if isForeignKeyViolation(err) {
			return nil, shared.BadRequest("Pelanggan atau grup pelanggan tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal memperbarui daftar harga.", err)
	}
	if in.Items != nil {
		if _, err := tx.Exec(ctx, `DELETE FROM price_list_item WHERE price_list_id = $1`, id); err != nil {
			return nil, shared.Internal("Gagal menghapus baris daftar harga lama.", err)
		}
		if err := validateAndInsertPriceListItemsTx(ctx, tx, id, in.Items); err != nil {
			return nil, err
		}
	}
	res, err := loadPriceListTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "price_list.update", "price_list", &id, nil, before, res, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

// ReplacePriceListItems replaces all items of a price list in one transaction.
func (s *Service) ReplacePriceListItems(ctx context.Context, actor *auth.Actor, id string, items []PriceListItemInput, meta system.AuditMeta) (*PriceList, error) {
	if err := requirePerm(actor, "price_lists", "create"); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)

	before, err := loadPriceListTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM price_list_item WHERE price_list_id = $1`, id); err != nil {
		return nil, shared.Internal("Gagal menghapus baris daftar harga lama.", err)
	}
	if err := validateAndInsertPriceListItemsTx(ctx, tx, id, items); err != nil {
		return nil, err
	}
	_, _ = tx.Exec(ctx, `UPDATE price_list SET updated_at = now() WHERE id = $1`, id)
	res, err := loadPriceListTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "price_list.replace_items", "price_list", &id, nil, before, res, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyelesaikan transaksi.", err)
	}
	return res, nil
}

func resolvePriceTx(ctx context.Context, tx pgx.Tx, customerID, itemID, uomID string, qty decimal.Decimal, refDate string) (*ResolvedPrice, error) {
	var groupID *string
	if strings.TrimSpace(customerID) != "" {
		_ = tx.QueryRow(ctx, `SELECT group_id FROM party WHERE id = $1`, customerID).Scan(&groupID)
	}
	if !qty.IsPositive() {
		qty = decimal.NewFromInt(1)
	}
	refDate = defaultDate(refDate)

	var rp ResolvedPrice
	var minQtyStr, unitPriceStr string
	var effTo *string
	var tier int
	err := tx.QueryRow(ctx, `
		SELECT pl.id, pl.code, pl.name,
		       CASE
		           WHEN pl.party_id = $1 THEN 1
		           WHEN pl.party_group_id = $2 THEN 2
		           ELSE 3
		       END AS tier,
		       pli.item_id, pli.uom_id, pli.min_qty::text, pli.unit_price::text,
		       pl.currency, pl.effective_from::text, pl.effective_to::text
		FROM price_list pl
		JOIN price_list_item pli ON pli.price_list_id = pl.id
		WHERE pl.active = true
		  AND pl.effective_from <= $5::date
		  AND (pl.effective_to IS NULL OR pl.effective_to >= $5::date)
		  AND (
		      (pl.party_id IS NOT NULL AND pl.party_id = $1)
		      OR (pl.party_id IS NULL AND pl.party_group_id IS NOT NULL AND pl.party_group_id = $2)
		      OR (pl.party_id IS NULL AND pl.party_group_id IS NULL)
		  )
		  AND pli.item_id = $3
		  AND pli.uom_id = $4
		  AND pli.min_qty <= $6::numeric
		ORDER BY tier ASC, pl.priority ASC, pli.min_qty DESC, pl.effective_from DESC
		LIMIT 1
	`, strPtr(customerID), groupID, itemID, uomID, refDate, qty.StringFixed(6)).Scan(
		&rp.PriceListID, &rp.PriceListCode, &rp.PriceListName, &tier,
		&rp.ItemID, &rp.UomID, &minQtyStr, &unitPriceStr,
		&rp.Currency, &rp.EffectiveFrom, &effTo,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Harga tidak ditemukan pada daftar harga aktif untuk kombinasi ini.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal menyelesaikan harga efektif.", err)
	}
	switch tier {
	case 1:
		rp.Scope = "customer"
	case 2:
		rp.Scope = "group"
	default:
		rp.Scope = "general"
	}
	rp.MinQty = qtyStr(mustDec(minQtyStr))
	rp.UnitPrice = mustDec(unitPriceStr).StringFixed(6)
	if effTo != nil {
		rp.EffectiveTo = *effTo
	}
	return &rp, nil
}

// ResolvePrice returns the effective unit price for a customer, item, UoM, qty, and date (SAL-03).
func (s *Service) ResolvePrice(ctx context.Context, actor *auth.Actor, customerID, itemID, uomID, qtyRaw, dateStr string) (*ResolvedPrice, error) {
	if err := requireAnyPerm(actor, [][2]string{{"sales_orders", "view"}, {"price_lists", "view"}}); err != nil {
		return nil, err
	}
	if strings.TrimSpace(itemID) == "" || strings.TrimSpace(uomID) == "" {
		return nil, shared.BadRequest("Barang dan satuan wajib diisi.")
	}
	qty := decimal.NewFromInt(1)
	if strings.TrimSpace(qtyRaw) != "" {
		var err error
		qty, err = parseStrictQty(qtyRaw, "jumlah")
		if err != nil {
			return nil, err
		}
	}
	refDate := defaultDate(dateStr)
	if !validDate(refDate) {
		return nil, shared.BadRequest("Format date harus YYYY-MM-DD.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal membuka transaksi.", err)
	}
	defer tx.Rollback(ctx)
	return resolvePriceTx(ctx, tx, customerID, itemID, uomID, qty, refDate)
}
