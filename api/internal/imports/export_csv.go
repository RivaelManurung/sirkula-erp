package imports

import (
	"context"
	"fmt"
	"strings"
	"time"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

type exportDef struct {
	label   string
	perm    string
	columns []ColumnMeta
}

var exportDefs = map[string]exportDef{
	"items": {
		label: "Barang",
		perm:  "items:export",
		columns: []ColumnMeta{
			{Key: "sku", Label: "SKU", Required: true},
			{Key: "name", Label: "Nama", Required: true},
			{Key: "item_type", Label: "Tipe", Required: true},
			{Key: "base_uom_code", Label: "Satuan Dasar", Required: true},
			{Key: "category_code", Label: "Kategori", Required: false},
			{Key: "has_batch", Label: "Batch", Required: false},
			{Key: "has_serial", Label: "Serial", Required: false},
			{Key: "has_expiry", Label: "Kedaluwarsa", Required: false},
			{Key: "brand", Label: "Merek", Required: false},
			{Key: "barcode", Label: "Barcode", Required: false},
			{Key: "active", Label: "Aktif", Required: false},
		},
	},
	"parties": {
		label: "Kontak",
		perm:  "contacts:export",
		columns: []ColumnMeta{
			{Key: "code", Label: "Kode", Required: true},
			{Key: "name", Label: "Nama", Required: true},
			{Key: "is_customer", Label: "Pelanggan", Required: true},
			{Key: "is_supplier", Label: "Pemasok", Required: true},
			{Key: "npwp", Label: "NPWP", Required: false},
			{Key: "nik", Label: "NIK", Required: false},
			{Key: "credit_limit", Label: "Limit Kredit", Required: false},
			{Key: "branch_code", Label: "Cabang", Required: false},
			{Key: "active", Label: "Aktif", Required: false},
		},
	},
	"accounts": {
		label: "Bagan Akun",
		perm:  "accounting:export",
		columns: []ColumnMeta{
			{Key: "code", Label: "Kode", Required: true},
			{Key: "name", Label: "Nama", Required: true},
			{Key: "root_type", Label: "Root Type", Required: true},
			{Key: "account_type", Label: "Tipe Akun", Required: true},
			{Key: "is_group", Label: "Grup", Required: false},
			{Key: "parent_code", Label: "Akun Induk", Required: false},
			{Key: "currency", Label: "Mata Uang", Required: false},
			{Key: "cash_flow_category", Label: "Arus Kas", Required: false},
			{Key: "active", Label: "Aktif", Required: false},
		},
	},
	"warehouses": {
		label: "Gudang",
		perm:  "inventory:export",
		columns: []ColumnMeta{
			{Key: "code", Label: "Kode", Required: true},
			{Key: "name", Label: "Nama", Required: true},
			{Key: "branch_code", Label: "Cabang", Required: true},
			{Key: "type", Label: "Tipe", Required: true},
			{Key: "active", Label: "Aktif", Required: false},
		},
	},
	"stock_balances": {
		label: "Saldo Stok",
		perm:  "inventory:export",
		columns: []ColumnMeta{
			{Key: "sku", Label: "SKU", Required: true},
			{Key: "name", Label: "Nama Barang", Required: true},
			{Key: "warehouse_code", Label: "Gudang", Required: true},
			{Key: "branch_code", Label: "Cabang", Required: true},
			{Key: "qty", Label: "Qty", Required: true},
			{Key: "reserved_qty", Label: "Qty Dipesan", Required: false},
			{Key: "value", Label: "Nilai Stok", Required: false},
		},
	},
	"fixed_assets": {
		label: "Aset Tetap",
		perm:  "accounting:export",
		columns: []ColumnMeta{
			{Key: "code", Label: "Kode", Required: true},
			{Key: "name", Label: "Nama", Required: true},
			{Key: "category_code", Label: "Kategori", Required: true},
			{Key: "branch_code", Label: "Cabang", Required: true},
			{Key: "location", Label: "Lokasi", Required: false},
			{Key: "custodian_name", Label: "Penanggung Jawab", Required: false},
			{Key: "acquisition_date", Label: "Tgl Perolehan", Required: true},
			{Key: "acquisition_cost", Label: "Harga Perolehan", Required: true},
			{Key: "residual_value", Label: "Nilai Residu", Required: false},
			{Key: "useful_life_months", Label: "Umur Manfaat (Bln)", Required: false},
			{Key: "method", Label: "Metode", Required: false},
			{Key: "fiscal_group", Label: "Kelompok Fiskal", Required: false},
			{Key: "accum_depreciation_commercial", Label: "Akumulasi Penyusutan", Required: false},
			{Key: "status", Label: "Status", Required: false},
		},
	},
	"employees": {
		label: "Karyawan",
		perm:  "hr_payroll:view",
		// Data pribadi terenkripsi (nik_enc, npwp_enc, bank_account_enc, bank_holder_enc, religion_enc, nik_hash) TIDAK pernah diekspor.
		columns: []ColumnMeta{
			{Key: "employee_number", Label: "NIP", Required: true},
			{Key: "full_name", Label: "Nama Lengkap", Required: true},
			{Key: "branch_code", Label: "Cabang", Required: true},
			{Key: "department_code", Label: "Departemen", Required: false},
			{Key: "position_name", Label: "Jabatan", Required: false},
			{Key: "join_date", Label: "Tgl Masuk", Required: true},
			{Key: "end_date", Label: "Tgl Keluar", Required: false},
			{Key: "ptkp_status", Label: "Status PTKP", Required: false},
			{Key: "work_days_per_week", Label: "Hari Kerja/Minggu", Required: false},
			{Key: "bank_name", Label: "Nama Bank", Required: false},
			{Key: "active", Label: "Aktif", Required: false},
		},
	},
}

// GetExportColumns returns exportable column metadata for an entity (Putaran 2 A).
func GetExportColumns(actor *auth.Actor, entity string, includeCost bool) (*ExportMeta, error) {
	entity = strings.ToLower(strings.TrimSpace(entity))
	def, ok := exportDefs[entity]
	if !ok {
		return nil, shared.BadRequest(fmt.Sprintf("Entitas ekspor tidak dikenal: %s", entity))
	}
	if err := auth.Authorize(actor, def.perm, ""); err != nil {
		return nil, err
	}
	cols := make([]ColumnMeta, 0, len(def.columns))
	for _, c := range def.columns {
		if entity == "stock_balances" && c.Key == "value" && (!includeCost || actor.ShouldHideCost("inventory:view")) {
			continue
		}
		cols = append(cols, c)
	}
	return &ExportMeta{
		Entity:  entity,
		Label:   def.label,
		Columns: cols,
	}, nil
}

// ExportEntityCSV maintains backward compatibility for callers expecting CSV bytes.
func (s *Service) ExportEntityCSV(ctx context.Context, actor *auth.Actor, entity string, params map[string]string, includeCost bool) (string, []byte, error) {
	if params == nil {
		params = map[string]string{}
	}
	if params["format"] == "" {
		params["format"] = "csv"
	}
	fname, _, data, err := s.ExportEntity(ctx, actor, entity, params, includeCost)
	return fname, data, err
}

// ExportEntity exports master/stock/asset/employee data as formula-safe CSV or XLSX (Putaran 2 A).
func (s *Service) ExportEntity(ctx context.Context, actor *auth.Actor, entity string, params map[string]string, includeCost bool) (string, string, []byte, error) {
	entity = strings.ToLower(strings.TrimSpace(entity))
	def, ok := exportDefs[entity]
	if !ok {
		return "", "", nil, shared.BadRequest(fmt.Sprintf("Entitas ekspor tidak dikenal: %s", entity))
	}
	if entity == "stock_balances" && actor.ShouldHideCost("inventory:view") {
		includeCost = false
	}

	branchID := strings.TrimSpace(params["branchId"])
	if entity == "items" || entity == "accounts" {
		if err := auth.Authorize(actor, def.perm, ""); err != nil {
			return "", "", nil, err
		}
	} else {
		if err := auth.Authorize(actor, def.perm, branchID); err != nil {
			return "", "", nil, err
		}
	}

	if (entity == "stock_balances" || entity == "warehouses") && branchID != "" && !actor.HasBranchFor("inventory:view", branchID) {
		return "", "", nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}

	format := strings.ToLower(strings.TrimSpace(params["format"]))
	if format == "" {
		format = "csv"
	}
	if format != "csv" && format != "xlsx" {
		return "", "", nil, shared.BadRequest("Format ekspor harus csv atau xlsx.")
	}

	scope := strings.ToLower(strings.TrimSpace(params["scope"]))
	if scope == "" {
		if hasAnyFilter(params) {
			scope = "filtered"
		} else {
			scope = "all"
		}
	}
	if scope != "all" && scope != "filtered" && scope != "template" {
		return "", "", nil, shared.BadRequest("Parameter scope harus all, filtered, atau template.")
	}

	// Resolve selected columns
	allowedMap := make(map[string]ColumnMeta, len(def.columns))
	for _, c := range def.columns {
		allowedMap[c.Key] = c
	}

	var selected []ColumnMeta
	rawCols := strings.TrimSpace(params["columns"])
	if rawCols == "" {
		for _, c := range def.columns {
			if entity == "stock_balances" && c.Key == "value" && !includeCost {
				continue
			}
			selected = append(selected, c)
		}
	} else {
		seen := map[string]bool{}
		for _, part := range strings.Split(rawCols, ",") {
			k := strings.ToLower(strings.TrimSpace(part))
			if k == "" || seen[k] {
				continue
			}
			cm, exists := allowedMap[k]
			if !exists {
				return "", "", nil, shared.BadRequest(fmt.Sprintf("Kolom tidak dikenal untuk ekspor %s: %s", entity, k))
			}
			if entity == "stock_balances" && k == "value" && !includeCost {
				return "", "", nil, shared.Forbidden("Anda tidak memiliki izin costing:view untuk mengekspor nilai stok.")
			}
			seen[k] = true
			selected = append(selected, cm)
		}
		if len(selected) == 0 {
			return "", "", nil, shared.BadRequest("Pilih minimal satu kolom untuk diekspor.")
		}
	}

	// Header labels: use human-readable Indonesian labels for CSV/XLSX
	headers := make([]string, len(selected))
	for i, c := range selected {
		headers[i] = c.Label
	}

	var rows [][]string
	if scope != "template" {
		applyFilter := scope == "filtered"
		var err error
		rows, err = s.queryExportRows(ctx, actor, entity, params, applyFilter, selected)
		if err != nil {
			return "", "", nil, err
		}
	}

	if format == "xlsx" {
		data, err := shared.BuildSafeXLSX(def.label, headers, rows)
		if err != nil {
			return "", "", nil, shared.Internal("Gagal menyusun berkas XLSX.", err)
		}
		return entity + ".xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", data, nil
	}
	data, err := shared.BuildSafeCSV(headers, rows)
	if err != nil {
		return "", "", nil, shared.Internal("Gagal menyusun berkas CSV.", err)
	}
	return entity + ".csv", "text/csv; charset=utf-8", data, nil
}

func hasAnyFilter(params map[string]string) bool {
	keys := []string{"q", "itemType", "categoryId", "active", "branchId", "status", "warehouseId", "departmentId", "isCustomer", "isSupplier", "rootType", "type"}
	for _, k := range keys {
		if strings.TrimSpace(params[k]) != "" {
			return true
		}
	}
	return false
}

func (s *Service) queryExportRows(ctx context.Context, actor *auth.Actor, entity string, params map[string]string, applyFilter bool, selected []ColumnMeta) ([][]string, error) {
	pickRow := func(rec map[string]string) []string {
		out := make([]string, len(selected))
		for i, c := range selected {
			out[i] = rec[c.Key]
		}
		return out
	}

	branchID := ""
	if applyFilter {
		branchID = strings.TrimSpace(params["branchId"])
	}

	switch entity {
	case "items":
		where := "WHERE 1=1"
		args := []any{}
		idx := 1
		if applyFilter {
			if qStr := strings.TrimSpace(params["q"]); qStr != "" {
				where += fmt.Sprintf(" AND (i.sku ILIKE $%d OR i.name ILIKE $%d)", idx, idx)
				args = append(args, "%"+qStr+"%")
				idx++
			}
			if itemTypeFilter := strings.TrimSpace(params["itemType"]); itemTypeFilter != "" {
				where += fmt.Sprintf(" AND i.item_type = $%d", idx)
				args = append(args, itemTypeFilter)
				idx++
			}
			if catFilter := strings.TrimSpace(params["categoryId"]); catFilter != "" {
				where += fmt.Sprintf(" AND i.category_id = $%d", idx)
				args = append(args, catFilter)
				idx++
			}
			if activeFilter := strings.TrimSpace(params["active"]); activeFilter == "true" || activeFilter == "false" {
				where += fmt.Sprintf(" AND i.active = $%d", idx)
				args = append(args, activeFilter == "true")
				idx++
			}
		}
		rowsDB, err := s.pool.Query(ctx, `
			SELECT i.sku, i.name, i.item_type, u.code, COALESCE(c.code, ''),
			       i.has_batch, i.has_serial, i.has_expiry, COALESCE(i.brand, ''),
			       COALESCE((SELECT ib.barcode FROM item_barcode ib WHERE ib.item_id = i.id ORDER BY ib.created_at LIMIT 1), ''),
			       i.active
			FROM item i
			JOIN uom u ON u.id = i.base_uom_id
			LEFT JOIN item_category c ON c.id = i.category_id
			`+where+`
			ORDER BY i.sku
		`, args...)
		if err != nil {
			return nil, shared.Internal("Gagal mengekspor data barang.", err)
		}
		defer rowsDB.Close()

		var rows [][]string
		for rowsDB.Next() {
			var sku, name, itemType, uomCode, catCode, brand, barcode string
			var hasBatch, hasSerial, hasExpiry, active bool
			if err := rowsDB.Scan(&sku, &name, &itemType, &uomCode, &catCode, &hasBatch, &hasSerial, &hasExpiry, &brand, &barcode, &active); err != nil {
				return nil, shared.Internal("Gagal memindai baris barang.", err)
			}
			rows = append(rows, pickRow(map[string]string{
				"sku": sku, "name": name, "item_type": exportItemTypeLabel(itemType), "base_uom_code": uomCode,
				"category_code": catCode, "has_batch": boolStr(hasBatch), "has_serial": boolStr(hasSerial),
				"has_expiry": boolStr(hasExpiry), "brand": brand, "barcode": barcode, "active": boolStr(active),
			}))
		}
		return rows, nil

	case "parties":
		where := "WHERE (p.branch_id IS NULL OR p.branch_id = ANY($1))"
		args := []any{actor.AllowedBranchIDs(exportDefs[entity].perm)}
		idx := 2
		if branchID != "" {
			where += fmt.Sprintf(" AND p.branch_id = $%d", idx)
			args = append(args, branchID)
			idx++
		}
		if applyFilter {
			if qStr := strings.TrimSpace(params["q"]); qStr != "" {
				where += fmt.Sprintf(" AND (p.code ILIKE $%d OR p.name ILIKE $%d)", idx, idx)
				args = append(args, "%"+qStr+"%")
				idx++
			}
			if v := strings.TrimSpace(params["isCustomer"]); v == "true" || v == "false" {
				where += fmt.Sprintf(" AND p.is_customer = $%d", idx)
				args = append(args, v == "true")
				idx++
			}
			if v := strings.TrimSpace(params["isSupplier"]); v == "true" || v == "false" {
				where += fmt.Sprintf(" AND p.is_supplier = $%d", idx)
				args = append(args, v == "true")
				idx++
			}
			if v := strings.TrimSpace(params["active"]); v == "true" || v == "false" {
				where += fmt.Sprintf(" AND p.active = $%d", idx)
				args = append(args, v == "true")
				idx++
			}
		}
		rowsDB, err := s.pool.Query(ctx, `
			SELECT p.code, p.name, p.is_customer, p.is_supplier, COALESCE(p.npwp, ''), COALESCE(p.nik, ''),
			       p.credit_limit::text, COALESCE(b.name, b.code, ''), p.active
			FROM party p
			LEFT JOIN branch b ON b.id = p.branch_id
			`+where+`
			ORDER BY p.code
		`, args...)
		if err != nil {
			return nil, shared.Internal("Gagal mengekspor data kontak.", err)
		}
		defer rowsDB.Close()

		var rows [][]string
		for rowsDB.Next() {
			var code, name, npwp, nik, creditLimit, bCode string
			var isCust, isSupp, active bool
			if err := rowsDB.Scan(&code, &name, &isCust, &isSupp, &npwp, &nik, &creditLimit, &bCode, &active); err != nil {
				return nil, shared.Internal("Gagal memindai baris kontak.", err)
			}
			rows = append(rows, pickRow(map[string]string{
				"code": code, "name": name, "is_customer": boolStr(isCust), "is_supplier": boolStr(isSupp),
				"npwp": npwp, "nik": nik, "credit_limit": creditLimit, "branch_code": bCode, "active": boolStr(active),
			}))
		}
		return rows, nil

	case "accounts":
		where := "WHERE 1=1"
		args := []any{}
		idx := 1
		if applyFilter {
			if qStr := strings.TrimSpace(params["q"]); qStr != "" {
				where += fmt.Sprintf(" AND (a.code ILIKE $%d OR a.name ILIKE $%d)", idx, idx)
				args = append(args, "%"+qStr+"%")
				idx++
			}
			if rt := strings.TrimSpace(params["rootType"]); rt != "" {
				where += fmt.Sprintf(" AND a.root_type = $%d", idx)
				args = append(args, rt)
				idx++
			}
			if v := strings.TrimSpace(params["active"]); v == "true" || v == "false" {
				where += fmt.Sprintf(" AND a.active = $%d", idx)
				args = append(args, v == "true")
				idx++
			}
		}
		rowsDB, err := s.pool.Query(ctx, `
			SELECT a.code, a.name, a.root_type, a.account_type, a.is_group,
			       COALESCE(p.code, ''), a.currency, COALESCE(a.cash_flow_category, ''), a.active
			FROM account a
			LEFT JOIN account p ON p.id = a.parent_id
			`+where+`
			ORDER BY a.code
		`, args...)
		if err != nil {
			return nil, shared.Internal("Gagal mengekspor daftar akun.", err)
		}
		defer rowsDB.Close()

		var rows [][]string
		for rowsDB.Next() {
			var code, name, rootType, accType, parentCode, currency, cf string
			var isGroup, active bool
			if err := rowsDB.Scan(&code, &name, &rootType, &accType, &isGroup, &parentCode, &currency, &cf, &active); err != nil {
				return nil, shared.Internal("Gagal memindai baris akun.", err)
			}
			rows = append(rows, pickRow(map[string]string{
				"code": code, "name": name, "root_type": exportRootTypeLabel(rootType), "account_type": exportAccountTypeLabel(accType),
				"is_group": boolStr(isGroup), "parent_code": parentCode, "currency": currency,
				"cash_flow_category": exportCashFlowLabel(cf), "active": boolStr(active),
			}))
		}
		return rows, nil

	case "warehouses":
		where := "WHERE w.branch_id = ANY($1)"
		args := []any{actor.AllowedBranchIDs("inventory:view")}
		idx := 2
		if branchID != "" {
			where += fmt.Sprintf(" AND w.branch_id = $%d", idx)
			args = append(args, branchID)
			idx++
		}
		if applyFilter {
			if qStr := strings.TrimSpace(params["q"]); qStr != "" {
				where += fmt.Sprintf(" AND (w.code ILIKE $%d OR w.name ILIKE $%d)", idx, idx)
				args = append(args, "%"+qStr+"%")
				idx++
			}
			if v := strings.TrimSpace(params["type"]); v != "" {
				where += fmt.Sprintf(" AND w.type = $%d", idx)
				args = append(args, v)
				idx++
			}
			if v := strings.TrimSpace(params["active"]); v == "true" || v == "false" {
				where += fmt.Sprintf(" AND w.active = $%d", idx)
				args = append(args, v == "true")
				idx++
			}
		}
		rowsDB, err := s.pool.Query(ctx, `
			SELECT w.code, w.name, b.name, w.type, w.active
			FROM warehouse w
			JOIN branch b ON b.id = w.branch_id
			`+where+`
			ORDER BY w.code
		`, args...)
		if err != nil {
			return nil, shared.Internal("Gagal mengekspor data gudang.", err)
		}
		defer rowsDB.Close()

		var rows [][]string
		for rowsDB.Next() {
			var code, name, bCode, whType string
			var active bool
			if err := rowsDB.Scan(&code, &name, &bCode, &whType, &active); err != nil {
				return nil, shared.Internal("Gagal memindai baris gudang.", err)
			}
			rows = append(rows, pickRow(map[string]string{
				"code": code, "name": name, "branch_code": bCode, "type": exportWarehouseTypeLabel(whType), "active": boolStr(active),
			}))
		}
		return rows, nil

	case "stock_balances":
		where := "WHERE w.branch_id = ANY($1)"
		args := []any{actor.AllowedBranchIDs("inventory:view")}
		idx := 2
		if branchID != "" {
			where += fmt.Sprintf(" AND w.branch_id = $%d", idx)
			args = append(args, branchID)
			idx++
		}
		if applyFilter {
			if whID := strings.TrimSpace(params["warehouseId"]); whID != "" {
				where += fmt.Sprintf(" AND sb.warehouse_id = $%d", idx)
				args = append(args, whID)
				idx++
			}
			if qStr := strings.TrimSpace(params["q"]); qStr != "" {
				where += fmt.Sprintf(" AND (i.sku ILIKE $%d OR i.name ILIKE $%d)", idx, idx)
				args = append(args, "%"+qStr+"%")
				idx++
			}
		}
		rowsDB, err := s.pool.Query(ctx, `
			SELECT i.sku, i.name, w.name, b.name, sb.qty::text, sb.reserved_qty::text, sb.value::text
			FROM stock_balance sb
			JOIN item i ON i.id = sb.item_id
			JOIN warehouse w ON w.id = sb.warehouse_id
			JOIN branch b ON b.id = w.branch_id
			`+where+`
			ORDER BY b.code, w.code, i.sku
		`, args...)
		if err != nil {
			return nil, shared.Internal("Gagal mengekspor saldo stok.", err)
		}
		defer rowsDB.Close()

		var rows [][]string
		for rowsDB.Next() {
			var sku, name, wCode, bCode, qty, reserved, value string
			if err := rowsDB.Scan(&sku, &name, &wCode, &bCode, &qty, &reserved, &value); err != nil {
				return nil, shared.Internal("Gagal memindai baris saldo stok.", err)
			}
			rows = append(rows, pickRow(map[string]string{
				"sku": sku, "name": name, "warehouse_code": wCode, "branch_code": bCode,
				"qty": qty, "reserved_qty": reserved, "value": value,
			}))
		}
		return rows, nil

	case "fixed_assets":
		where := "WHERE fa.branch_id = ANY($1)"
		args := []any{actor.AllowedBranchIDs(exportDefs[entity].perm)}
		idx := 2
		if branchID != "" {
			where += fmt.Sprintf(" AND fa.branch_id = $%d", idx)
			args = append(args, branchID)
			idx++
		}
		if applyFilter {
			if qStr := strings.TrimSpace(params["q"]); qStr != "" {
				where += fmt.Sprintf(" AND (fa.code ILIKE $%d OR fa.name ILIKE $%d)", idx, idx)
				args = append(args, "%"+qStr+"%")
				idx++
			}
			if st := strings.TrimSpace(params["status"]); st != "" {
				where += fmt.Sprintf(" AND fa.status = $%d", idx)
				args = append(args, st)
				idx++
			}
			if catID := strings.TrimSpace(params["categoryId"]); catID != "" {
				where += fmt.Sprintf(" AND fa.category_id = $%d", idx)
				args = append(args, catID)
				idx++
			}
		}
		rowsDB, err := s.pool.Query(ctx, `
			SELECT fa.code, fa.name, ac.name, b.name, fa.location, fa.custodian_name,
			       fa.acquisition_date, fa.acquisition_cost::text, fa.residual_value::text,
			       fa.useful_life_months::text, fa.method, fa.fiscal_group,
			       fa.accum_depreciation_commercial::text, fa.status
			FROM fixed_asset fa
			JOIN asset_category ac ON ac.id = fa.category_id
			JOIN branch b ON b.id = fa.branch_id
			`+where+`
			ORDER BY fa.code
		`, args...)
		if err != nil {
			return nil, shared.Internal("Gagal mengekspor aset tetap.", err)
		}
		defer rowsDB.Close()

		var rows [][]string
		for rowsDB.Next() {
			var code, name, catCode, bCode, loc, cust, cost, res, life, method, fg, accum, status string
			var acqDate time.Time
			if err := rowsDB.Scan(&code, &name, &catCode, &bCode, &loc, &cust, &acqDate, &cost, &res, &life, &method, &fg, &accum, &status); err != nil {
				return nil, shared.Internal("Gagal memindai baris aset tetap.", err)
			}
			rows = append(rows, pickRow(map[string]string{
				"code": code, "name": name, "category_code": catCode, "branch_code": bCode,
				"location": loc, "custodian_name": cust, "acquisition_date": formatExportDate(acqDate),
				"acquisition_cost": cost, "residual_value": res, "useful_life_months": life,
				"method": exportAssetMethodLabel(method), "fiscal_group": exportFiscalGroupLabel(fg),
				"accum_depreciation_commercial": accum, "status": exportAssetStatusLabel(status),
			}))
		}
		return rows, nil

	case "employees":
		where := "WHERE e.branch_id = ANY($1)"
		args := []any{actor.AllowedBranchIDs(exportDefs[entity].perm)}
		idx := 2
		if branchID != "" {
			where += fmt.Sprintf(" AND e.branch_id = $%d", idx)
			args = append(args, branchID)
			idx++
		}
		if applyFilter {
			if qStr := strings.TrimSpace(params["q"]); qStr != "" {
				where += fmt.Sprintf(" AND (e.employee_number ILIKE $%d OR e.full_name ILIKE $%d)", idx, idx)
				args = append(args, "%"+qStr+"%")
				idx++
			}
			if deptID := strings.TrimSpace(params["departmentId"]); deptID != "" {
				where += fmt.Sprintf(" AND e.department_id = $%d", idx)
				args = append(args, deptID)
				idx++
			}
			if v := strings.TrimSpace(params["active"]); v == "true" || v == "false" {
				where += fmt.Sprintf(" AND e.active = $%d", idx)
				args = append(args, v == "true")
				idx++
			}
		}
		// Sengaja TIDAK memilih nik_enc, npwp_enc, bank_account_enc, bank_holder_enc, religion_enc, nik_hash.
		rowsDB, err := s.pool.Query(ctx, `
			SELECT e.employee_number, e.full_name, b.name, COALESCE(d.name, d.code, ''), e.position_name,
			       e.join_date, e.end_date, e.ptkp_status, e.work_days_per_week::text, e.bank_name, e.active
			FROM hr_employee e
			JOIN branch b ON b.id = e.branch_id
			LEFT JOIN hr_department d ON d.id = e.department_id
			`+where+`
			ORDER BY e.employee_number
		`, args...)
		if err != nil {
			return nil, shared.Internal("Gagal mengekspor data karyawan.", err)
		}
		defer rowsDB.Close()

		var rows [][]string
		for rowsDB.Next() {
			var empNo, fullName, bCode, deptCode, posName, ptkp, workDays, bankName string
			var joinDate time.Time
			var endDate *time.Time
			var active bool
			if err := rowsDB.Scan(&empNo, &fullName, &bCode, &deptCode, &posName, &joinDate, &endDate, &ptkp, &workDays, &bankName, &active); err != nil {
				return nil, shared.Internal("Gagal memindai baris karyawan.", err)
			}
			endStr := ""
			if endDate != nil {
				endStr = formatExportDate(*endDate)
			}
			rows = append(rows, pickRow(map[string]string{
				"employee_number": empNo, "full_name": fullName, "branch_code": bCode,
				"department_code": deptCode, "position_name": posName,
				"join_date": formatExportDate(joinDate), "end_date": endStr,
				"ptkp_status": ptkp, "work_days_per_week": workDays, "bank_name": bankName, "active": boolStr(active),
			}))
		}
		return rows, nil

	default:
		return nil, shared.BadRequest(fmt.Sprintf("Entitas ekspor tidak dikenal: %s", entity))
	}
}

func boolStr(v bool) string {
	if v {
		return "Ya"
	}
	return "Tidak"
}

func formatExportDate(t time.Time) string {
	return t.Format("02-01-2006")
}

func exportItemTypeLabel(v string) string {
	switch v {
	case "stock":
		return "Stok"
	case "non_stock":
		return "Non-stok"
	case "service":
		return "Jasa"
	default:
		return v
	}
}

func exportRootTypeLabel(v string) string {
	switch v {
	case "asset":
		return "Aset"
	case "liability":
		return "Liabilitas"
	case "equity":
		return "Ekuitas"
	case "income":
		return "Pendapatan"
	case "expense":
		return "Beban"
	default:
		return v
	}
}

func exportAccountTypeLabel(v string) string {
	labels := map[string]string{
		"cash":             "Kas",
		"bank":             "Bank",
		"receivable":       "Piutang",
		"payable":          "Utang",
		"stock":            "Persediaan",
		"stock_transit":    "Persediaan Dalam Perjalanan",
		"grni":             "GRNI",
		"tax":              "Pajak",
		"fixed_asset":      "Aset Tetap",
		"accum_dep":        "Akumulasi Penyusutan",
		"cogs":             "HPP",
		"income":           "Pendapatan",
		"expense":          "Beban",
		"equity":           "Ekuitas",
		"opening_clearing": "Penampung Saldo Awal",
		"general":          "Umum",
	}
	if lbl, ok := labels[v]; ok {
		return lbl
	}
	return v
}

func exportCashFlowLabel(v string) string {
	switch v {
	case "operating":
		return "Operasi"
	case "investing":
		return "Investasi"
	case "financing":
		return "Pendanaan"
	default:
		return v
	}
}

func exportWarehouseTypeLabel(v string) string {
	switch v {
	case "regular":
		return "Reguler"
	case "transit":
		return "Transit"
	case "quarantine":
		return "Karantina"
	default:
		return v
	}
}

func exportAssetMethodLabel(v string) string {
	switch v {
	case "straight_line":
		return "Garis lurus"
	case "declining_balance":
		return "Saldo menurun"
	case "non_depreciable":
		return "Tidak disusutkan"
	default:
		return v
	}
}

func exportFiscalGroupLabel(v string) string {
	labels := map[string]string{
		"group_1":           "Kelompok 1",
		"group_2":           "Kelompok 2",
		"group_3":           "Kelompok 3",
		"group_4":           "Kelompok 4",
		"building_perm":     "Bangunan Permanen",
		"building_non_perm": "Bangunan Tidak Permanen",
		"non_depreciable":   "Tidak disusutkan",
	}
	if lbl, ok := labels[v]; ok {
		return lbl
	}
	return v
}

func exportAssetStatusLabel(v string) string {
	switch v {
	case "draft":
		return "Draf"
	case "active":
		return "Aktif"
	case "fully_depreciated":
		return "Tersusut penuh"
	case "disposed":
		return "Dilepas"
	default:
		return v
	}
}
