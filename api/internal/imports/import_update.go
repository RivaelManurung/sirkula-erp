package imports

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

func parseImportRecords(fileName string, content []byte) (string, [][]string, error) {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(fileName)))
	isXLSX := ext == ".xlsx" || (len(content) >= 4 && content[0] == 'P' && content[1] == 'K' && content[2] == 0x03 && content[3] == 0x04)
	if isXLSX {
		recs, err := shared.ParseXLSX(content)
		if err != nil {
			return "", nil, shared.BadRequest(fmt.Sprintf("Format XLSX tidak valid: %v", err))
		}
		if len(recs) < 2 {
			return "", nil, shared.BadRequest("Berkas XLSX harus berisi header dan minimal satu baris data.")
		}
		return "xlsx", recs, nil
	}

	content = bytes.TrimPrefix(content, []byte{0xEF, 0xBB, 0xBF})
	r := csv.NewReader(bytes.NewReader(content))
	if nl := bytes.IndexByte(content, '\n'); nl >= 0 {
		firstLine := content[:nl]
		if bytes.Count(firstLine, []byte(";")) > bytes.Count(firstLine, []byte(",")) {
			r.Comma = ';'
		}
	} else if bytes.Count(content, []byte(";")) > bytes.Count(content, []byte(",")) {
		r.Comma = ';'
	}
	r.TrimLeadingSpace = true
	recs, err := r.ReadAll()
	if err != nil {
		return "", nil, shared.BadRequest(fmt.Sprintf("Format CSV tidak valid: %v", err))
	}
	if len(recs) < 2 {
		return "", nil, shared.BadRequest("Berkas CSV harus berisi header dan minimal satu baris data.")
	}
	return "csv", recs, nil
}

func modeAllowed(def templateDef, mode string) bool {
	for _, m := range def.modes {
		if m == mode {
			return true
		}
	}
	return false
}

// ValidateImportRecords validates CSV or XLSX records for create or update mode (Putaran 2 B).
func ValidateImportRecords(kind, mode string, records [][]string) (*ValidationResult, []string, error) {
	def, ok := templates[kind]
	if !ok {
		return nil, nil, shared.BadRequest(fmt.Sprintf("Jenis impor tidak dikenal: %s", kind))
	}
	if mode == "" {
		mode = ModeCreate
	}
	if !modeAllowed(def, mode) {
		return nil, nil, shared.BadRequest(fmt.Sprintf("Mode %q tidak didukung untuk jenis impor %s.", mode, kind))
	}
	if len(records) < 2 {
		return nil, nil, shared.BadRequest("Berkas impor harus berisi header dan minimal satu baris data.")
	}

	headerIdx := make(map[string]int, len(records[0]))
	var cols []string
	for i, h := range records[0] {
		key := strings.ToLower(strings.TrimSpace(h))
		if key != "" {
			if _, dup := headerIdx[key]; !dup {
				headerIdx[key] = i
				cols = append(cols, key)
			}
		}
	}

	hasCol := func(c string) bool {
		_, ok := headerIdx[c]
		return ok
	}

	if mode == ModeUpdate {
		if def.naturalKey == "" {
			return nil, nil, shared.BadRequest(fmt.Sprintf("Jenis impor %s tidak memiliki kunci alami untuk mode perbarui.", kind))
		}
		if !hasCol(def.naturalKey) {
			return nil, nil, shared.BadRequest(fmt.Sprintf("Kolom kunci alami %q wajib ada pada header untuk mode perbarui.", def.naturalKey))
		}
	}

	cell := func(row []string, col string) string {
		i, exists := headerIdx[col]
		if !exists || i >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[i])
	}

	res := &ValidationResult{
		PreviewRows: []map[string]string{},
		Errors:      []ImportRowError{},
	}
	seenKeys := make(map[string]int)

	for idx := 1; idx < len(records); idx++ {
		rawRow := records[idx]
		rowNum := idx + 1

		empty := true
		for _, v := range rawRow {
			if strings.TrimSpace(v) != "" {
				empty = false
				break
			}
		}
		if empty {
			continue
		}

		res.TotalRows++
		rowMap := make(map[string]string, len(def.headers))
		for _, h := range def.headers {
			if hasCol(h) {
				rowMap[h] = cell(rawRow, h)
			}
		}

		var rowErrs []ImportRowError
		addErr := func(field, msg string) {
			rowErrs = append(rowErrs, ImportRowError{Row: rowNum, Field: field, Message: msg})
		}

		if mode == ModeUpdate {
			keyVal := strings.ToLower(rowMap[def.naturalKey])
			if keyVal == "" {
				addErr(def.naturalKey, fmt.Sprintf("Kolom %s wajib diisi.", def.naturalKey))
			} else if prev, dup := seenKeys[keyVal]; dup {
				addErr(def.naturalKey, fmt.Sprintf("Nilai %s duplikat dalam berkas (baris %d).", def.naturalKey, prev))
			} else {
				seenKeys[keyVal] = rowNum
			}
			// Validasi hanya kolom yang ada dan tidak kosong
			switch kind {
			case KindAccounts:
				if v := strings.ToLower(rowMap["root_type"]); v != "" {
					if !validRootTypes[v] {
						addErr("root_type", "root_type tidak valid.")
					}
					rowMap["root_type"] = v
				}
				if v := strings.ToLower(rowMap["account_type"]); v != "" {
					if !validAccountTypes[v] {
						addErr("account_type", "account_type tidak valid.")
					}
					rowMap["account_type"] = v
				}
				if v := rowMap["is_group"]; v != "" {
					if _, ok := parseBoolField(v); !ok {
						addErr("is_group", "is_group harus true/false.")
					}
				}
				if v := strings.ToLower(rowMap["cash_flow_category"]); v != "" {
					if !validCashFlowCategories[v] {
						addErr("cash_flow_category", "cash_flow_category harus operating/investing/financing.")
					}
					rowMap["cash_flow_category"] = v
				}
			case KindItems:
				if v := strings.ToLower(rowMap["item_type"]); v != "" {
					if v != "stock" && v != "service" {
						addErr("item_type", "item_type harus stock atau service.")
					}
					rowMap["item_type"] = v
				}
				for _, bf := range []string{"has_batch", "has_serial", "has_expiry"} {
					if v := rowMap[bf]; v != "" {
						if _, ok := parseBoolField(v); !ok {
							addErr(bf, bf+" harus true/false.")
						}
					}
				}
			case KindParties:
				for _, bf := range []string{"is_customer", "is_supplier"} {
					if v := rowMap[bf]; v != "" {
						if _, ok := parseBoolField(v); !ok {
							addErr(bf, bf+" harus true/false.")
						}
					}
				}
				if v := rowMap["credit_limit"]; v != "" {
					if d, err := shared.ParseMoney(v); err != nil || d.IsNegative() {
						addErr("credit_limit", "credit_limit harus berupa angka desimal >= 0.")
					}
				}
			case KindWarehouses:
				if v := strings.ToLower(rowMap["type"]); v != "" {
					if v != "normal" && v != "quarantine" && v != "transit" && v != "damaged" && v != "wip" && v != "vendor" {
						addErr("type", "type gudang tidak valid.")
					}
					rowMap["type"] = v
				}
				if v := rowMap["active"]; v != "" {
					if _, ok := parseBoolField(v); !ok {
						addErr("active", "active harus true/false.")
					}
				}
			}
		} else {
			// Create mode validation
			switch kind {
			case KindWarehouses:
				code := rowMap["code"]
				name := rowMap["name"]
				bCode := rowMap["branch_code"]
				whType := strings.ToLower(rowMap["type"])
				if whType == "" {
					whType = "normal"
				}
				if code == "" {
					addErr("code", "Kode gudang wajib diisi.")
				} else if prev, dup := seenKeys[strings.ToLower(code)]; dup {
					addErr("code", fmt.Sprintf("Kode gudang duplikat dalam berkas (baris %d).", prev))
				} else {
					seenKeys[strings.ToLower(code)] = rowNum
				}
				if name == "" {
					addErr("name", "Nama gudang wajib diisi.")
				}
				if bCode == "" {
					addErr("branch_code", "branch_code wajib diisi.")
				}
				if whType != "normal" && whType != "quarantine" && whType != "transit" && whType != "damaged" && whType != "wip" && whType != "vendor" {
					addErr("type", "type gudang tidak valid.")
				}
				if v := rowMap["active"]; v != "" {
					if _, ok := parseBoolField(v); !ok {
						addErr("active", "active harus true/false.")
					}
				}
				rowMap["type"] = whType
			default:
				// Reuse existing CSV row validator via reconstructing minimal CSV buffer
				var buf bytes.Buffer
				w := csv.NewWriter(&buf)
				_ = w.Write(records[0])
				_ = w.Write(rawRow)
				w.Flush()
				single, err := ValidateImportCSV(kind, buf.Bytes())
				if err != nil {
					addErr("", err.Error())
				} else {
					if len(single.PreviewRows) > 0 {
						rowMap = single.PreviewRows[0]
					}
					for _, e := range single.Errors {
						e.Row = rowNum
						rowErrs = append(rowErrs, e)
					}
					// Check duplicate natural key across rows
					if def.naturalKey != "" && rowMap[def.naturalKey] != "" {
						kv := strings.ToLower(rowMap[def.naturalKey])
						if prev, dup := seenKeys[kv]; dup {
							addErr(def.naturalKey, fmt.Sprintf("Nilai %s duplikat dalam berkas (baris %d).", def.naturalKey, prev))
						} else {
							seenKeys[kv] = rowNum
						}
					}
				}
			}
		}

		if len(rowErrs) > 0 {
			res.ErrorRows++
			res.Errors = append(res.Errors, rowErrs...)
		} else {
			res.ValidRows++
		}
		res.PreviewRows = append(res.PreviewRows, rowMap)
	}

	return res, cols, nil
}

// PreviewImport validates a CSV or XLSX upload for create or update mode and saves a preview batch (Putaran 2 B).
func (s *Service) PreviewImport(ctx context.Context, actor *auth.Actor, kind, mode, fileName string, content []byte, meta system.AuditMeta) (*ImportBatch, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	kind = strings.TrimSpace(kind)
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = ModeCreate
	}
	if reqPerm := importRequiredPerm(kind); reqPerm != "admin_settings:create" {
		if err := auth.Authorize(actor, reqPerm, ""); err != nil {
			return nil, err
		}
	}
	def, ok := templates[kind]
	if !ok {
		return nil, shared.BadRequest(fmt.Sprintf("Jenis impor tidak dikenal: %s", kind))
	}
	if !modeAllowed(def, mode) {
		return nil, shared.BadRequest(fmt.Sprintf("Mode %q tidak didukung untuk jenis impor %s.", mode, kind))
	}
	if len(content) == 0 {
		return nil, shared.BadRequest("Isi berkas impor tidak boleh kosong.")
	}

	sum := sha256.Sum256(content)
	fileHash := hex.EncodeToString(sum[:])

	var existingID string
	err := s.pool.QueryRow(ctx, `
		SELECT id FROM import_batch
		WHERE kind = $1 AND mode = $2 AND file_sha256 = $3 AND status = 'committed'
		LIMIT 1
	`, kind, mode, fileHash).Scan(&existingID)
	if err == nil {
		return nil, shared.Conflict(fmt.Sprintf("Berkas impor yang sama sudah pernah dikomit pada batch %s (AC-16).", existingID))
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.Internal("Gagal memeriksa duplikasi berkas impor.", err)
	}

	fileFormat, records, err := parseImportRecords(fileName, content)
	if err != nil {
		return nil, err
	}
	valRes, cols, err := ValidateImportRecords(kind, mode, records)
	if err != nil {
		return nil, err
	}

	// Pada mode update, pastikan kunci alami benar-benar ada di database saat pratinjau.
	if mode == ModeUpdate {
		if err := s.validateNaturalKeysExist(ctx, kind, def.naturalKey, valRes); err != nil {
			return nil, err
		}
	}

	previewJSON, err := json.Marshal(valRes.PreviewRows)
	if err != nil {
		return nil, shared.Internal("Gagal menyusun data pratinjau impor.", err)
	}
	errJSON, err := json.Marshal(valRes.Errors)
	if err != nil {
		return nil, shared.Internal("Gagal menyusun data error impor.", err)
	}
	colsJSON, _ := json.Marshal(cols)

	safeFileName := filepath.Base(strings.TrimSpace(fileName))
	if safeFileName == "" || safeFileName == "." {
		safeFileName = kind + "." + fileFormat
	}

	batch := &ImportBatch{
		ID:           shared.NewID("imp"),
		Kind:         kind,
		Mode:         mode,
		FileFormat:   fileFormat,
		Columns:      cols,
		FileName:     safeFileName,
		FileSHA256:   fileHash,
		Status:       "preview",
		TotalRows:    valRes.TotalRows,
		ValidRows:    valRes.ValidRows,
		ErrorRows:    valRes.ErrorRows,
		PreviewData:  previewJSON,
		ErrorData:    errJSON,
		CommittedIDs: json.RawMessage(`[]`),
		CreatedBy:    actor.ID,
		Errors:       valRes.Errors,
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi pratinjau impor.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	err = tx.QueryRow(ctx, `
		INSERT INTO import_batch (id, kind, mode, file_format, columns, file_name, file_sha256, status, total_rows, valid_rows, error_rows, preview_data, error_data, committed_ids, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'preview', $8, $9, $10, $11, $12, '[]'::jsonb, $13)
		RETURNING created_at, updated_at
	`, batch.ID, batch.Kind, batch.Mode, batch.FileFormat, colsJSON, batch.FileName, batch.FileSHA256, batch.TotalRows, batch.ValidRows, batch.ErrorRows, batch.PreviewData, batch.ErrorData, batch.CreatedBy).Scan(&batch.CreatedAt, &batch.UpdatedAt)
	if err != nil {
		return nil, shared.Internal("Gagal menyimpan batch pratinjau impor.", err)
	}

	if err := writeImportAuditTx(ctx, tx, actor, "import.preview", batch.ID, map[string]any{
		"kind":       batch.Kind,
		"mode":       batch.Mode,
		"fileFormat": batch.FileFormat,
		"fileName":   batch.FileName,
		"totalRows":  batch.TotalRows,
		"validRows":  batch.ValidRows,
		"errorRows":  batch.ErrorRows,
	}, "Pratinjau impor data", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit pratinjau impor.", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pratinjau impor.", err)
	}
	return batch, nil
}

func (s *Service) validateNaturalKeysExist(ctx context.Context, kind, natKey string, res *ValidationResult) error {
	var table, col string
	switch kind {
	case KindItems:
		table, col = "item", "sku"
	case KindParties:
		table, col = "party", "code"
	case KindAccounts:
		table, col = "account", "code"
	case KindWarehouses:
		table, col = "warehouse", "code"
	default:
		return nil
	}

	rowHasErr := make(map[int]bool)
	for _, e := range res.Errors {
		rowHasErr[e.Row] = true
	}

	for i, row := range res.PreviewRows {
		rowNum := i + 2
		kv := strings.TrimSpace(row[natKey])
		if kv == "" {
			continue
		}
		var exists bool
		if err := s.pool.QueryRow(ctx, fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s WHERE lower(%s) = lower($1))`, table, col), kv).Scan(&exists); err != nil {
			return shared.Internal("Gagal memeriksa kunci alami di database.", err)
		}
		if !exists {
			res.Errors = append(res.Errors, ImportRowError{
				Row:     rowNum,
				Field:   natKey,
				Message: fmt.Sprintf("Data dengan kunci alami %s=%q tidak ditemukan.", natKey, kv),
			})
			if !rowHasErr[rowNum] {
				rowHasErr[rowNum] = true
				res.ErrorRows++
				if res.ValidRows > 0 {
					res.ValidRows--
				}
			}
		}
	}
	return nil
}

func colSet(cols []string) map[string]bool {
	m := make(map[string]bool, len(cols))
	for _, c := range cols {
		m[strings.ToLower(strings.TrimSpace(c))] = true
	}
	return m
}

func commitWarehousesTx(ctx context.Context, tx pgx.Tx, rows []map[string]string) ([]string, error) {
	ids := make([]string, 0, len(rows))
	for i, row := range rows {
		var branchID string
		if err := tx.QueryRow(ctx, `SELECT id FROM branch WHERE upper(code) = upper($1)`, row["branch_code"]).Scan(&branchID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: cabang %s tidak ditemukan.", i+2, row["branch_code"]))
			}
			return nil, shared.Internal("Gagal mencari cabang.", err)
		}
		active := true
		if strings.TrimSpace(row["active"]) != "" {
			active, _ = parseBoolField(row["active"])
		}
		whType := strings.ToLower(strings.TrimSpace(row["type"]))
		if whType == "" {
			whType = "normal"
		}
		id := shared.NewID("wh")
		if _, err := tx.Exec(ctx, `
			INSERT INTO warehouse (id, branch_id, code, name, type, active)
			VALUES ($1, $2, $3, $4, $5, $6)
		`, id, branchID, row["code"], row["name"], whType, active); err != nil {
			if isUniqueViolation(err) {
				return nil, shared.Conflict(fmt.Sprintf("Baris %d: kode gudang %s sudah ada.", i+2, row["code"]))
			}
			return nil, shared.Internal("Gagal menyimpan gudang hasil impor.", err)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func updateItemsTx(ctx context.Context, tx pgx.Tx, rows []map[string]string, cols []string) ([]string, error) {
	present := colSet(cols)
	ids := make([]string, 0, len(rows))
	for i, row := range rows {
		sku := strings.TrimSpace(row["sku"])
		var itemID, curBaseUOM string
		if err := tx.QueryRow(ctx, `SELECT id, base_uom_id FROM item WHERE lower(sku) = lower($1)`, sku).Scan(&itemID, &curBaseUOM); err != nil {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: SKU %s tidak ditemukan.", i+2, sku))
		}
		sets := []string{}
		args := []any{}
		idx := 1
		addSet := func(col string, val any) {
			sets = append(sets, fmt.Sprintf("%s = $%d", col, idx))
			args = append(args, val)
			idx++
		}
		if present["name"] && strings.TrimSpace(row["name"]) != "" {
			addSet("name", strings.TrimSpace(row["name"]))
		}
		if present["item_type"] && strings.TrimSpace(row["item_type"]) != "" {
			addSet("item_type", strings.ToLower(strings.TrimSpace(row["item_type"])))
		}
		if present["base_uom_code"] && strings.TrimSpace(row["base_uom_code"]) != "" {
			var uomID string
			if err := tx.QueryRow(ctx, `SELECT id FROM uom WHERE upper(code) = upper($1)`, row["base_uom_code"]).Scan(&uomID); err != nil {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: satuan %s tidak ditemukan.", i+2, row["base_uom_code"]))
			}
			addSet("base_uom_id", uomID)
			curBaseUOM = uomID
		}
		if present["category_code"] && strings.TrimSpace(row["category_code"]) != "" {
			var catID string
			if err := tx.QueryRow(ctx, `SELECT id FROM item_category WHERE lower(code) = lower($1)`, row["category_code"]).Scan(&catID); err != nil {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: kategori %s tidak ditemukan.", i+2, row["category_code"]))
			}
			addSet("category_id", catID)
		}
		if present["has_batch"] && strings.TrimSpace(row["has_batch"]) != "" {
			b, _ := parseBoolField(row["has_batch"])
			addSet("has_batch", b)
		}
		if present["has_serial"] && strings.TrimSpace(row["has_serial"]) != "" {
			b, _ := parseBoolField(row["has_serial"])
			addSet("has_serial", b)
		}
		if present["has_expiry"] && strings.TrimSpace(row["has_expiry"]) != "" {
			b, _ := parseBoolField(row["has_expiry"])
			addSet("has_expiry", b)
		}
		if present["brand"] && strings.TrimSpace(row["brand"]) != "" {
			addSet("brand", strings.TrimSpace(row["brand"]))
		}
		if len(sets) > 0 {
			sets = append(sets, "updated_at = now()")
			args = append(args, itemID)
			if _, err := tx.Exec(ctx, `UPDATE item SET `+strings.Join(sets, ", ")+fmt.Sprintf(` WHERE id = $%d`, idx), args...); err != nil {
				return nil, shared.Internal("Gagal memperbarui barang hasil impor.", err)
			}
		}
		if present["barcode"] && strings.TrimSpace(row["barcode"]) != "" {
			bc := strings.TrimSpace(row["barcode"])
			if _, err := tx.Exec(ctx, `
				INSERT INTO item_barcode (id, item_id, uom_id, barcode)
				VALUES ($1, $2, $3, $4)
				ON CONFLICT (barcode) DO NOTHING
			`, shared.NewID("ibc"), itemID, curBaseUOM, bc); err != nil {
				return nil, shared.Internal("Gagal memperbarui barcode barang.", err)
			}
		}
		ids = append(ids, itemID)
	}
	return ids, nil
}

func updatePartiesTx(ctx context.Context, tx pgx.Tx, rows []map[string]string, cols []string) ([]string, error) {
	present := colSet(cols)
	ids := make([]string, 0, len(rows))
	for i, row := range rows {
		code := strings.TrimSpace(row["code"])
		var partyID string
		if err := tx.QueryRow(ctx, `SELECT id FROM party WHERE lower(code) = lower($1)`, code).Scan(&partyID); err != nil {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: kode kontak %s tidak ditemukan.", i+2, code))
		}
		sets := []string{}
		args := []any{}
		idx := 1
		addSet := func(col string, val any) {
			sets = append(sets, fmt.Sprintf("%s = $%d", col, idx))
			args = append(args, val)
			idx++
		}
		if present["name"] && strings.TrimSpace(row["name"]) != "" {
			addSet("name", strings.TrimSpace(row["name"]))
		}
		if present["is_customer"] && strings.TrimSpace(row["is_customer"]) != "" {
			b, _ := parseBoolField(row["is_customer"])
			addSet("is_customer", b)
		}
		if present["is_supplier"] && strings.TrimSpace(row["is_supplier"]) != "" {
			b, _ := parseBoolField(row["is_supplier"])
			addSet("is_supplier", b)
		}
		if present["npwp"] && strings.TrimSpace(row["npwp"]) != "" {
			addSet("npwp", strings.TrimSpace(row["npwp"]))
		}
		if present["nik"] && strings.TrimSpace(row["nik"]) != "" {
			addSet("nik", strings.TrimSpace(row["nik"]))
		}
		if present["credit_limit"] && strings.TrimSpace(row["credit_limit"]) != "" {
			cl, err := shared.ParseMoney(row["credit_limit"])
			if err != nil {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: credit_limit tidak valid.", i+2))
			}
			addSet("credit_limit", shared.FormatMoney(cl))
		}
		if present["branch_code"] && strings.TrimSpace(row["branch_code"]) != "" {
			var bID string
			if err := tx.QueryRow(ctx, `SELECT id FROM branch WHERE upper(code) = upper($1)`, row["branch_code"]).Scan(&bID); err != nil {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: cabang %s tidak ditemukan.", i+2, row["branch_code"]))
			}
			addSet("branch_id", bID)
		}
		if len(sets) > 0 {
			sets = append(sets, "updated_at = now()")
			args = append(args, partyID)
			if _, err := tx.Exec(ctx, `UPDATE party SET `+strings.Join(sets, ", ")+fmt.Sprintf(` WHERE id = $%d`, idx), args...); err != nil {
				return nil, shared.Internal("Gagal memperbarui kontak hasil impor.", err)
			}
		}
		ids = append(ids, partyID)
	}
	return ids, nil
}

func updateAccountsTx(ctx context.Context, tx pgx.Tx, rows []map[string]string, cols []string) ([]string, error) {
	present := colSet(cols)
	ids := make([]string, 0, len(rows))
	for i, row := range rows {
		code := strings.TrimSpace(row["code"])
		var accID string
		if err := tx.QueryRow(ctx, `SELECT id FROM account WHERE lower(code) = lower($1)`, code).Scan(&accID); err != nil {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: kode akun %s tidak ditemukan.", i+2, code))
		}
		sets := []string{}
		args := []any{}
		idx := 1
		addSet := func(col string, val any) {
			sets = append(sets, fmt.Sprintf("%s = $%d", col, idx))
			args = append(args, val)
			idx++
		}
		if present["name"] && strings.TrimSpace(row["name"]) != "" {
			addSet("name", strings.TrimSpace(row["name"]))
		}
		if present["root_type"] && strings.TrimSpace(row["root_type"]) != "" {
			addSet("root_type", strings.ToLower(strings.TrimSpace(row["root_type"])))
		}
		if present["account_type"] && strings.TrimSpace(row["account_type"]) != "" {
			addSet("account_type", strings.ToLower(strings.TrimSpace(row["account_type"])))
		}
		if present["is_group"] && strings.TrimSpace(row["is_group"]) != "" {
			b, _ := parseBoolField(row["is_group"])
			addSet("is_group", b)
		}
		if present["parent_code"] && strings.TrimSpace(row["parent_code"]) != "" {
			var pID string
			if err := tx.QueryRow(ctx, `SELECT id FROM account WHERE lower(code) = lower($1)`, row["parent_code"]).Scan(&pID); err != nil {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: parent_code %s tidak ditemukan.", i+2, row["parent_code"]))
			}
			addSet("parent_id", pID)
		}
		if present["currency"] && strings.TrimSpace(row["currency"]) != "" {
			addSet("currency", strings.TrimSpace(row["currency"]))
		}
		if present["cash_flow_category"] && strings.TrimSpace(row["cash_flow_category"]) != "" {
			addSet("cash_flow_category", strings.ToLower(strings.TrimSpace(row["cash_flow_category"])))
		}
		if len(sets) > 0 {
			sets = append(sets, "updated_at = now()")
			args = append(args, accID)
			if _, err := tx.Exec(ctx, `UPDATE account SET `+strings.Join(sets, ", ")+fmt.Sprintf(` WHERE id = $%d`, idx), args...); err != nil {
				return nil, shared.Internal("Gagal memperbarui akun hasil impor.", err)
			}
		}
		ids = append(ids, accID)
	}
	return ids, nil
}

func updateWarehousesTx(ctx context.Context, tx pgx.Tx, rows []map[string]string, cols []string) ([]string, error) {
	present := colSet(cols)
	ids := make([]string, 0, len(rows))
	for i, row := range rows {
		code := strings.TrimSpace(row["code"])
		var whID string
		if err := tx.QueryRow(ctx, `SELECT id FROM warehouse WHERE lower(code) = lower($1)`, code).Scan(&whID); err != nil {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: kode gudang %s tidak ditemukan.", i+2, code))
		}
		sets := []string{}
		args := []any{}
		idx := 1
		addSet := func(col string, val any) {
			sets = append(sets, fmt.Sprintf("%s = $%d", col, idx))
			args = append(args, val)
			idx++
		}
		if present["name"] && strings.TrimSpace(row["name"]) != "" {
			addSet("name", strings.TrimSpace(row["name"]))
		}
		if present["type"] && strings.TrimSpace(row["type"]) != "" {
			addSet("type", strings.ToLower(strings.TrimSpace(row["type"])))
		}
		if present["active"] && strings.TrimSpace(row["active"]) != "" {
			b, _ := parseBoolField(row["active"])
			addSet("active", b)
		}
		if len(sets) > 0 {
			sets = append(sets, "updated_at = now()")
			args = append(args, whID)
			if _, err := tx.Exec(ctx, `UPDATE warehouse SET `+strings.Join(sets, ", ")+fmt.Sprintf(` WHERE id = $%d`, idx), args...); err != nil {
				return nil, shared.Internal("Gagal memperbarui gudang hasil impor.", err)
			}
		}
		ids = append(ids, whID)
	}
	return ids, nil
}
