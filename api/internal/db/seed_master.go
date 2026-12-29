package db

import (
	"context"
	"encoding/json"
	"fmt"

	"sirkula/api/internal/master"
	"sirkula/api/internal/platform"
)

// SeedF1 inserts idempotent Phase F1 baseline master data:
// fiscal year, Indonesian COA template (unverified V-01), account mappings,
// effective-dated tax code (verified=false), payment terms, UOMs, warehouses,
// and default system settings.
func SeedMaster(ctx context.Context, connStr string) error {
	pool, err := OpenPool(ctx, connStr)
	if err != nil {
		return err
	}
	defer pool.Close()

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 1. Fiscal Year FY2026 (MD-13)
	if _, err := tx.Exec(ctx, `
		INSERT INTO fiscal_year (id, code, name, start_date, end_date, status)
		VALUES ('fy-2026', 'FY2026', 'Tahun Buku 2026', '2026-01-01', '2026-12-31', 'open')
		ON CONFLICT (code) DO NOTHING
	`); err != nil {
		return fmt.Errorf("seed fiscal_year: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE accounting_period
		SET fiscal_year_id = 'fy-2026'
		WHERE fiscal_year_id IS NULL
		  AND start_date >= '2026-01-01'::date
		  AND end_date <= '2026-12-31'::date
	`); err != nil {
		return fmt.Errorf("link period fiscal_year: %w", err)
	}

	// 2. Default Indonesian COA template (MD-08, Lampiran A V-01 unverified)
	tpl := master.DefaultCOATemplate()
	codeToID := make(map[string]string, len(tpl.Accounts))
	for _, row := range tpl.Accounts {
		id := "acc-" + row.Code
		codeToID[row.Code] = id
	}
	for _, row := range tpl.Accounts {
		id := codeToID[row.Code]
		var parentID *string
		if row.ParentCode != nil && *row.ParentCode != "" {
			if pid, ok := codeToID[*row.ParentCode]; ok {
				parentID = &pid
			}
		}
		var cf *string
		if row.CashFlowCategory != nil && *row.CashFlowCategory != "" {
			c := *row.CashFlowCategory
			cf = &c
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO account (id, parent_id, code, name, root_type, account_type, is_group, currency, cash_flow_category, active, frozen)
			VALUES ($1, $2, $3, $4, $5, $6, $7, 'IDR', $8, true, false)
			ON CONFLICT (code) DO NOTHING
		`, id, parentID, row.Code, row.Name, row.RootType, row.AccountType, row.IsGroup, cf); err != nil {
			return fmt.Errorf("seed account %s: %w", row.Code, err)
		}
	}

	// Helper to resolve actual account ID by code (in case DB already had rows).
	findAccID := func(accountType string) (string, error) {
		var id string
		err := tx.QueryRow(ctx, `
			SELECT id FROM account
			WHERE account_type = $1 AND is_group = false AND active = true
			ORDER BY code ASC LIMIT 1
		`, accountType).Scan(&id)
		return id, err
	}

	// 3. Default account mappings (MD-09)
	mappings := []struct {
		id, scopeType, scopeKey, mappingKey, accType string
	}{
		{"map-inv-stock", "transaction", "inventory", "stock_account", "stock"},
		{"map-inv-transit", "transaction", "inventory", "stock_transit", "stock_transit"},
		{"map-inv-opening", "transaction", "inventory", "opening_clearing", "opening_clearing"},
		{"map-fin-opening", "transaction", "finance", "opening_clearing", "opening_clearing"},
		{"map-fin-ar", "transaction", "sales", "receivable_account", "receivable"},
		{"map-fin-ap", "transaction", "purchasing", "payable_account", "payable"},
	}
	for _, m := range mappings {
		accID, err := findAccID(m.accType)
		if err != nil {
			continue
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO account_mapping (id, scope_type, scope_key, mapping_key, account_id, updated_by)
			VALUES ($1, $2, $3, $4, $5, 'seed')
			ON CONFLICT (scope_type, scope_key, mapping_key) DO NOTHING
		`, m.id, m.scopeType, m.scopeKey, m.mappingKey, accID); err != nil {
			return fmt.Errorf("seed account_mapping %s: %w", m.mappingKey, err)
		}
	}

	// C-06: inventory variance account must point to 5-2900 (Selisih Penyesuaian Persediaan),
	// never the first expense account (5-1100 Selisih Produksi).
	if _, err := tx.Exec(ctx, `
		INSERT INTO account_mapping (id, scope_type, scope_key, mapping_key, account_id, updated_by)
		SELECT 'map-inv-variance', 'transaction', 'inventory', 'variance_account', id, 'seed'
		FROM account WHERE code = '5-2900' AND is_group = false AND active = true
		ON CONFLICT (scope_type, scope_key, mapping_key) DO UPDATE
		SET account_id = EXCLUDED.account_id
		WHERE account_mapping.updated_by = 'seed'
		  AND EXISTS (SELECT 1 FROM account a WHERE a.id = account_mapping.account_id AND a.code = '5-1100')
	`); err != nil {
		return fmt.Errorf("seed account_mapping inventory.variance_account: %w", err)
	}

	// Production mappings (MFG-05) point at their own accounts, never at inventory.
	// B-22: 5-1110 is reserved by migration 0010 for Selisih Harga Pembelian, so labor_applied_account uses 5-1140.
	for key, code := range map[string]string{
		"wip_account": "1-1520", "variance_account": "5-1100", "labor_applied_account": "5-1140",
		"overhead_applied_account": "5-1120", "subcontract_expense_account": "5-1130",
	} {
		if _, err := tx.Exec(ctx, `
			INSERT INTO account_mapping (id, scope_type, scope_key, mapping_key, account_id, updated_by)
			SELECT $1, 'transaction', 'production', $2, id, 'seed' FROM account WHERE code = $3 AND is_group = false
			ON CONFLICT (scope_type, scope_key, mapping_key) DO UPDATE
			SET account_id = EXCLUDED.account_id
			WHERE $2 = 'labor_applied_account'
			  AND account_mapping.updated_by = 'seed'
			  AND EXISTS (SELECT 1 FROM account a WHERE a.id = account_mapping.account_id AND a.code = '5-1110')
		`, "map-prod-"+key, key, code); err != nil {
			return fmt.Errorf("seed account_mapping %s: %w", key, err)
		}
	}

	// 4. Default tax code PPN_UMUM (MD-10, TAX-01, verified=false per Lampiran A V-04)
	taxOutID, _ := findAccID("tax_output")
	var taxOutPtr *string
	if taxOutID != "" {
		taxOutPtr = &taxOutID
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO tax_code (id, code, name, tax_kind, treatment, price_inclusive, account_id, party_category, item_category, active)
		VALUES ('tax-ppn-umum', 'PPN_UMUM', 'PPN Umum 12% (DPP 11/12) — belum diverifikasi', 'ppn', 'taxable', false, $1, 'pkp', 'non_mewah', true)
		ON CONFLICT (code) DO NOTHING
	`, taxOutPtr); err != nil {
		return fmt.Errorf("seed tax_code PPN_UMUM: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO tax_rate (id, tax_code_id, rate_percent, dpp_numerator, dpp_denominator, effective_from, legal_basis, verified, note)
		VALUES ('tr-ppn-umum-2025', 'tax-ppn-umum', 12.0000, 11, 12, '2025-01-01', 'PMK 131/2024', false, 'Belum diverifikasi ulang dari pasal asli (Lampiran A V-04).')
		ON CONFLICT (tax_code_id, effective_from) DO NOTHING
	`); err != nil {
		return fmt.Errorf("seed tax_rate PPN_UMUM: %w", err)
	}

	// 5. Default payment terms (MD-07)
	terms := []struct {
		id, code, name string
		days           int
	}{
		{"term-cod", "COD", "Tunai / COD", 0},
		{"term-net30", "NET30", "Net 30 Hari", 30},
	}
	for _, t := range terms {
		if _, err := tx.Exec(ctx, `
			INSERT INTO payment_term (id, code, name, active)
			VALUES ($1, $2, $3, true)
			ON CONFLICT (code) DO NOTHING
		`, t.id, t.code, t.name); err != nil {
			return fmt.Errorf("seed payment_term %s: %w", t.code, err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO payment_term_line (id, payment_term_id, line_no, portion_percent, days, base)
			VALUES ($1, $2, 1, 100.0000, $3, 'invoice_date')
			ON CONFLICT (payment_term_id, line_no) DO NOTHING
		`, t.id+"-l1", t.id, t.days); err != nil {
			return fmt.Errorf("seed payment_term_line %s: %w", t.code, err)
		}
	}

	// 6. Default UOMs (MD-04)
	uoms := []struct {
		id, code, name string
		intOnly        bool
	}{
		{"uom-pcs", "PCS", "Pieces", true},
		{"uom-dus", "DUS", "Dus", true},
		{"uom-kg", "KG", "Kilogram", false},
	}
	for _, u := range uoms {
		if _, err := tx.Exec(ctx, `
			INSERT INTO uom (id, code, name, is_integer_only, active)
			VALUES ($1, $2, $3, $4, true)
			ON CONFLICT (code) DO NOTHING
		`, u.id, u.code, u.name, u.intOnly); err != nil {
			return fmt.Errorf("seed uom %s: %w", u.code, err)
		}
	}

	// 7. Default warehouses per seeded branch (MD-02)
	stockAccID, _ := findAccID("stock")
	transitAccID, _ := findAccID("stock_transit")
	if transitAccID == "" {
		transitAccID = stockAccID
	}
	var stockAccPtr, transitAccPtr *string
	if stockAccID != "" {
		stockAccPtr = &stockAccID
	}
	if transitAccID != "" {
		transitAccPtr = &transitAccID
	}

	warehouses := []struct {
		id, branchID, code, name, whType string
		accPtr                           *string
	}{
		{"wh-jkt-utama", "branch-jkt", "WH-JKT-UTAMA", "Gudang Utama Jakarta", "regular", stockAccPtr},
		{"wh-jkt-transit", "branch-jkt", "WH-JKT-TRANSIT", "Gudang Transit Jakarta", "transit", transitAccPtr},
		{"wh-jkt-karantina", "branch-jkt", "WH-JKT-KARANTINA", "Gudang Karantina Jakarta", "quarantine", stockAccPtr},
		{"wh-sby-utama", "branch-sby", "WH-SBY-UTAMA", "Gudang Utama Surabaya", "regular", stockAccPtr},
		{"wh-sby-transit", "branch-sby", "WH-SBY-TRANSIT", "Gudang Transit Surabaya", "transit", transitAccPtr},
		{"wh-sby-karantina", "branch-sby", "WH-SBY-KARANTINA", "Gudang Karantina Surabaya", "quarantine", stockAccPtr},
	}
	for _, w := range warehouses {
		var branchExists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM branch WHERE id = $1)`, w.branchID).Scan(&branchExists); err != nil || !branchExists {
			continue
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO warehouse (id, branch_id, code, name, type, stock_account_id, active)
			VALUES ($1, $2, $3, $4, $5, $6, true)
			ON CONFLICT (code) DO NOTHING
		`, w.id, w.branchID, w.code, w.name, w.whType, w.accPtr); err != nil {
			return fmt.Errorf("seed warehouse %s: %w", w.code, err)
		}
	}
	// Link default warehouse on branches if unset
	_, _ = tx.Exec(ctx, `UPDATE branch SET default_warehouse_id = 'wh-jkt-utama' WHERE id = 'branch-jkt' AND default_warehouse_id IS NULL`)
	_, _ = tx.Exec(ctx, `UPDATE branch SET default_warehouse_id = 'wh-sby-utama' WHERE id = 'branch-sby' AND default_warehouse_id IS NULL`)

	// 8. Default system settings (ADM-24)
	def := platform.DefaultSystemSettings()
	settingKV := map[string]any{
		platform.SettingTimezone:               def.Timezone,
		platform.SettingDateFormat:             def.DateFormat,
		platform.SettingNumberFormat:           def.NumberFormat,
		platform.SettingSessionTTLMinutes:      def.SessionTtlMinutes,
		platform.SettingPasswordMinLength:      def.PasswordMinLength,
		platform.SettingPasswordRequireUpper:   def.PasswordRequireUpper,
		platform.SettingPasswordRequireDigit:   def.PasswordRequireDigit,
		platform.SettingUploadMaxBytes:         def.UploadMaxBytes,
		platform.SettingUploadAllowedMimeTypes: def.UploadAllowedMimeTypes,
	}
	for k, v := range settingKV {
		raw, _ := json.Marshal(v)
		if _, err := tx.Exec(ctx, `
			INSERT INTO system_setting (key, value, description, updated_by)
			VALUES ($1, $2, 'Default F1', 'seed')
			ON CONFLICT (key) DO NOTHING
		`, k, raw); err != nil {
			return fmt.Errorf("seed system_setting %s: %w", k, err)
		}
	}

	return tx.Commit(ctx)
}
