package imports

import (
	"context"
	"fmt"
	"strings"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

// ExportEntityCSV generates a formula-injection-proof CSV export for master/stock entities (ADM-12).
func (s *Service) ExportEntityCSV(ctx context.Context, actor *auth.Actor, entity string, params map[string]string, includeCost bool) (string, []byte, error) {
	entity = strings.ToLower(strings.TrimSpace(entity))
	branchID := strings.TrimSpace(params["branchId"])

	switch entity {
	case "items":
		if err := auth.Authorize(actor, "items:export", ""); err != nil {
			return "", nil, err
		}
		// A-30: terapkan filter yang sama dengan daftar barang (q, itemType, categoryId, active).
		qStr := strings.TrimSpace(params["q"])
		itemTypeFilter := strings.TrimSpace(params["itemType"])
		catFilter := strings.TrimSpace(params["categoryId"])
		activeFilter := strings.TrimSpace(params["active"])
		where := "WHERE 1=1"
		args := []any{}
		idx := 1
		if qStr != "" {
			where += fmt.Sprintf(" AND (i.sku ILIKE $%d OR i.name ILIKE $%d)", idx, idx)
			args = append(args, "%"+qStr+"%")
			idx++
		}
		if itemTypeFilter != "" {
			where += fmt.Sprintf(" AND i.item_type = $%d", idx)
			args = append(args, itemTypeFilter)
			idx++
		}
		if catFilter != "" {
			where += fmt.Sprintf(" AND i.category_id = $%d", idx)
			args = append(args, catFilter)
			idx++
		}
		if activeFilter == "true" || activeFilter == "false" {
			where += fmt.Sprintf(" AND i.active = $%d", idx)
			args = append(args, activeFilter == "true")
			idx++
		}
		rowsDB, err := s.pool.Query(ctx, `
			SELECT i.sku, i.name, i.item_type, u.code, COALESCE(c.code, ''),
			       i.has_batch, i.has_serial, i.has_expiry, COALESCE(i.brand, ''), i.active
			FROM item i
			JOIN uom u ON u.id = i.base_uom_id
			LEFT JOIN item_category c ON c.id = i.category_id
			`+where+`
			ORDER BY i.sku
		`, args...)
		if err != nil {
			return "", nil, shared.Internal("Gagal mengekspor data barang.", err)
		}
		defer rowsDB.Close()

		headers := []string{"SKU", "Nama", "Tipe", "Satuan Dasar", "Kategori", "Batch", "Serial", "Kedaluwarsa", "Merek", "Aktif"}
		var rows [][]string
		for rowsDB.Next() {
			var sku, name, itemType, uomCode, catCode, brand string
			var hasBatch, hasSerial, hasExpiry, active bool
			if err := rowsDB.Scan(&sku, &name, &itemType, &uomCode, &catCode, &hasBatch, &hasSerial, &hasExpiry, &brand, &active); err != nil {
				return "", nil, shared.Internal("Gagal memindai baris barang.", err)
			}
			rows = append(rows, []string{
				sku, name, itemType, uomCode, catCode,
				boolStr(hasBatch), boolStr(hasSerial), boolStr(hasExpiry), brand, boolStr(active),
			})
		}
		data, err := shared.BuildSafeCSV(headers, rows)
		if err != nil {
			return "", nil, shared.Internal("Gagal menyusun CSV barang.", err)
		}
		return "items.csv", data, nil

	case "parties":
		if err := auth.Authorize(actor, "contacts:export", branchID); err != nil {
			return "", nil, err
		}
		query := `
			SELECT p.code, p.name, p.is_customer, p.is_supplier, COALESCE(p.npwp, ''), COALESCE(p.nik, ''),
			       p.credit_limit::text, COALESCE(b.code, ''), p.active
			FROM party p
			LEFT JOIN branch b ON b.id = p.branch_id
			WHERE (p.branch_id IS NULL OR p.branch_id = ANY($1))
		`
		args := []any{actor.BranchIDs}
		if branchID != "" {
			query += " AND p.branch_id = $2"
			args = append(args, branchID)
		}
		query += " ORDER BY p.code"

		rowsDB, err := s.pool.Query(ctx, query, args...)
		if err != nil {
			return "", nil, shared.Internal("Gagal mengekspor data kontak.", err)
		}
		defer rowsDB.Close()

		headers := []string{"Kode", "Nama", "Pelanggan", "Pemasok", "NPWP", "NIK", "Limit Kredit", "Cabang", "Aktif"}
		var rows [][]string
		for rowsDB.Next() {
			var code, name, npwp, nik, creditLimit, bCode string
			var isCust, isSupp, active bool
			if err := rowsDB.Scan(&code, &name, &isCust, &isSupp, &npwp, &nik, &creditLimit, &bCode, &active); err != nil {
				return "", nil, shared.Internal("Gagal memindai baris kontak.", err)
			}
			rows = append(rows, []string{
				code, name, boolStr(isCust), boolStr(isSupp), npwp, nik, creditLimit, bCode, boolStr(active),
			})
		}
		data, err := shared.BuildSafeCSV(headers, rows)
		if err != nil {
			return "", nil, shared.Internal("Gagal menyusun CSV kontak.", err)
		}
		return "parties.csv", data, nil

	case "accounts":
		if err := auth.Authorize(actor, "accounting:export", ""); err != nil {
			return "", nil, err
		}
		rowsDB, err := s.pool.Query(ctx, `
			SELECT a.code, a.name, a.root_type, a.account_type, a.is_group,
			       COALESCE(p.code, ''), a.currency, COALESCE(a.cash_flow_category, ''), a.active
			FROM account a
			LEFT JOIN account p ON p.id = a.parent_id
			ORDER BY a.code
		`)
		if err != nil {
			return "", nil, shared.Internal("Gagal mengekspor daftar akun.", err)
		}
		defer rowsDB.Close()

		headers := []string{"Kode", "Nama", "Root Type", "Tipe Akun", "Grup", "Akun Induk", "Mata Uang", "Arus Kas", "Aktif"}
		var rows [][]string
		for rowsDB.Next() {
			var code, name, rootType, accType, parentCode, currency, cf string
			var isGroup, active bool
			if err := rowsDB.Scan(&code, &name, &rootType, &accType, &isGroup, &parentCode, &currency, &cf, &active); err != nil {
				return "", nil, shared.Internal("Gagal memindai baris akun.", err)
			}
			rows = append(rows, []string{
				code, name, rootType, accType, boolStr(isGroup), parentCode, currency, cf, boolStr(active),
			})
		}
		data, err := shared.BuildSafeCSV(headers, rows)
		if err != nil {
			return "", nil, shared.Internal("Gagal menyusun CSV akun.", err)
		}
		return "accounts.csv", data, nil

	case "warehouses":
		if err := auth.Authorize(actor, "inventory:export", branchID); err != nil {
			return "", nil, err
		}
		query := `
			SELECT w.code, w.name, b.code, w.type, w.active
			FROM warehouse w
			JOIN branch b ON b.id = w.branch_id
			WHERE w.branch_id = ANY($1)
		`
		args := []any{actor.BranchIDs}
		if branchID != "" {
			query += " AND w.branch_id = $2"
			args = append(args, branchID)
		}
		query += " ORDER BY w.code"

		rowsDB, err := s.pool.Query(ctx, query, args...)
		if err != nil {
			return "", nil, shared.Internal("Gagal mengekspor data gudang.", err)
		}
		defer rowsDB.Close()

		headers := []string{"Kode", "Nama", "Cabang", "Tipe", "Aktif"}
		var rows [][]string
		for rowsDB.Next() {
			var code, name, bCode, whType string
			var active bool
			if err := rowsDB.Scan(&code, &name, &bCode, &whType, &active); err != nil {
				return "", nil, shared.Internal("Gagal memindai baris gudang.", err)
			}
			rows = append(rows, []string{code, name, bCode, whType, boolStr(active)})
		}
		data, err := shared.BuildSafeCSV(headers, rows)
		if err != nil {
			return "", nil, shared.Internal("Gagal menyusun CSV gudang.", err)
		}
		return "warehouses.csv", data, nil

	case "stock_balances":
		if err := auth.Authorize(actor, "inventory:export", branchID); err != nil {
			return "", nil, err
		}
		if includeCost {
			if err := auth.Authorize(actor, "costing:view", branchID); err != nil {
				return "", nil, err
			}
		}
		query := `
			SELECT i.sku, i.name, w.code, b.code, sb.qty::text, sb.reserved_qty::text, sb.value::text
			FROM stock_balance sb
			JOIN item i ON i.id = sb.item_id
			JOIN warehouse w ON w.id = sb.warehouse_id
			JOIN branch b ON b.id = w.branch_id
			WHERE w.branch_id = ANY($1)
		`
		args := []any{actor.BranchIDs}
		if branchID != "" {
			query += " AND w.branch_id = $2"
			args = append(args, branchID)
		}
		query += " ORDER BY b.code, w.code, i.sku"

		rowsDB, err := s.pool.Query(ctx, query, args...)
		if err != nil {
			return "", nil, shared.Internal("Gagal mengekspor saldo stok.", err)
		}
		defer rowsDB.Close()

		headers := []string{"SKU", "Nama Barang", "Gudang", "Cabang", "Qty", "Qty Dipesan"}
		if includeCost {
			headers = append(headers, "Nilai Stok")
		}
		var rows [][]string
		for rowsDB.Next() {
			var sku, name, wCode, bCode, qty, reserved, value string
			if err := rowsDB.Scan(&sku, &name, &wCode, &bCode, &qty, &reserved, &value); err != nil {
				return "", nil, shared.Internal("Gagal memindai baris saldo stok.", err)
			}
			rec := []string{sku, name, wCode, bCode, qty, reserved}
			if includeCost {
				rec = append(rec, value)
			}
			rows = append(rows, rec)
		}
		data, err := shared.BuildSafeCSV(headers, rows)
		if err != nil {
			return "", nil, shared.Internal("Gagal menyusun CSV saldo stok.", err)
		}
		return "stock_balances.csv", data, nil

	default:
		return "", nil, shared.BadRequest(fmt.Sprintf("Entitas ekspor tidak dikenal: %s", entity))
	}
}

func boolStr(v bool) string {
	if v {
		return "true"
	}
	return "false"
}
