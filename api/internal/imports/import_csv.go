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
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

var validRootTypes = map[string]bool{
	"asset": true, "liability": true, "equity": true, "income": true, "expense": true,
}

var validAccountTypes = map[string]bool{
	"cash": true, "bank": true, "receivable": true, "payable": true,
	"advance_customer": true, "advance_supplier": true,
	"stock": true, "stock_transit": true, "grni": true,
	"tax_input": true, "tax_output": true, "tax_payable": true, "tax_prepaid": true,
	"fixed_asset": true, "accumulated_depreciation": true,
	"revenue": true, "cogs": true, "expense": true, "equity": true,
	"retained_earnings": true, "opening_clearing": true,
	"interbranch": true, "rounding": true, "other": true,
}

var validCashFlowCategories = map[string]bool{
	"operating": true, "investing": true, "financing": true,
}

var validFinanceOpeningKinds = map[string]bool{
	"receivable": true, "payable": true, "advance": true, "gl": true,
}

// ValidationResult holds parsed and validated CSV rows for preview/commit.
type ValidationResult struct {
	TotalRows   int
	ValidRows   int
	ErrorRows   int
	PreviewRows []map[string]string
	Errors      []ImportRowError
}

func parseBoolField(raw string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "false", "0", "tidak", "no":
		return false, true
	case "true", "1", "ya", "yes":
		return true, true
	default:
		return false, false
	}
}

// parseImportDecimal menolak format angka ambigu seperti "1.000" atau "2.500"
// yang bisa berarti seribu (id-ID) atau desimal (en-US) (A-01).
func parseImportDecimal(raw string) (decimal.Decimal, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return decimal.Zero, errors.New("format angka tidak valid")
	}
	if strings.Contains(s, ",") {
		return decimal.Zero, errors.New("format angka tidak valid: gunakan titik sebagai desimal tanpa pemisah ribuan")
	}
	if parts := strings.Split(s, "."); len(parts) == 2 && len(parts[1]) == 3 {
		intPart := strings.TrimPrefix(parts[0], "-")
		if len(intPart) >= 1 && len(intPart) <= 3 {
			return decimal.Zero, errors.New("format angka tidak valid (ambigu pemisah ribuan/desimal seperti 1.000)")
		}
	} else if len(parts) > 2 {
		return decimal.Zero, errors.New("format angka tidak valid: jangan gunakan pemisah ribuan")
	}
	d, err := shared.ParseQty(s)
	if err != nil {
		return decimal.Zero, errors.New("format angka tidak valid")
	}
	return d, nil
}

func importRequiredPerm(kind string) string {
	switch kind {
	case KindItems:
		return "items:create"
	case KindParties:
		return "contacts:create"
	case KindStockOpening:
		return "inventory:create"
	case KindFinanceOpening:
		return "accounting:post"
	default:
		return "admin_settings:create"
	}
}

func isValidISODate(raw string) bool {
	if strings.TrimSpace(raw) == "" {
		return false
	}
	_, err := time.Parse("2006-01-02", strings.TrimSpace(raw))
	return err == nil
}

// ValidateImportCSV parses and validates CSV bytes according to the given import kind (ADM-11).
func ValidateImportCSV(kind string, content []byte) (*ValidationResult, error) {
	def, ok := templates[kind]
	if !ok {
		return nil, shared.BadRequest(fmt.Sprintf("Jenis impor tidak dikenal: %s", kind))
	}
	// Strip UTF-8 BOM if present.
	content = bytes.TrimPrefix(content, []byte{0xEF, 0xBB, 0xBF})

	// A-26: deteksi otomatis pemisah titik koma (;) dari ekspor Excel Indonesia.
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
	records, err := r.ReadAll()
	if err != nil {
		return nil, shared.BadRequest(fmt.Sprintf("Format CSV tidak valid: %v", err))
	}
	if len(records) < 2 {
		return nil, shared.BadRequest("Berkas CSV harus berisi header dan minimal satu baris data.")
	}

	headerIdx := make(map[string]int, len(records[0]))
	for i, h := range records[0] {
		key := strings.ToLower(strings.TrimSpace(h))
		if key != "" {
			headerIdx[key] = i
		}
	}
	for _, req := range def.headers {
		if _, exists := headerIdx[req]; !exists {
			// Allow optional columns to be omitted when validating only required headers below.
			continue
		}
	}

	res := &ValidationResult{
		PreviewRows: []map[string]string{},
		Errors:      []ImportRowError{},
	}
	seenKeys := make(map[string]int)

	cell := func(row []string, col string) string {
		i, exists := headerIdx[col]
		if !exists || i >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[i])
	}

	for idx := 1; idx < len(records); idx++ {
		rawRow := records[idx]
		rowNum := idx + 1 // 1-indexed including header

		// Skip completely empty rows.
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
			rowMap[h] = cell(rawRow, h)
		}
		var rowErrs []ImportRowError
		addErr := func(field, msg string) {
			rowErrs = append(rowErrs, ImportRowError{Row: rowNum, Field: field, Message: msg})
		}

		switch kind {
		case KindAccounts:
			code := rowMap["code"]
			name := rowMap["name"]
			rootType := strings.ToLower(rowMap["root_type"])
			accType := strings.ToLower(rowMap["account_type"])
			if code == "" {
				addErr("code", "Kode akun wajib diisi.")
			} else if prev, dup := seenKeys[code]; dup {
				addErr("code", fmt.Sprintf("Kode akun duplikat dalam berkas (baris %d).", prev))
			} else {
				seenKeys[code] = rowNum
			}
			if name == "" {
				addErr("name", "Nama akun wajib diisi.")
			}
			if !validRootTypes[rootType] {
				addErr("root_type", "root_type tidak valid.")
			}
			if !validAccountTypes[accType] {
				addErr("account_type", "account_type tidak valid.")
			}
			if _, ok := parseBoolField(rowMap["is_group"]); !ok {
				addErr("is_group", "is_group harus true/false.")
			}
			cf := strings.ToLower(rowMap["cash_flow_category"])
			if cf != "" && !validCashFlowCategories[cf] {
				addErr("cash_flow_category", "cash_flow_category harus operating/investing/financing.")
			}
			rowMap["root_type"] = rootType
			rowMap["account_type"] = accType
			rowMap["cash_flow_category"] = cf
			if rowMap["currency"] == "" {
				rowMap["currency"] = "IDR"
			}

		case KindItems:
			sku := rowMap["sku"]
			name := rowMap["name"]
			itemType := strings.ToLower(rowMap["item_type"])
			if itemType == "" {
				itemType = "stock"
			}
			uomCode := rowMap["base_uom_code"]
			if sku == "" {
				addErr("sku", "SKU wajib diisi.")
			} else if prev, dup := seenKeys[sku]; dup {
				addErr("sku", fmt.Sprintf("SKU duplikat dalam berkas (baris %d).", prev))
			} else {
				seenKeys[sku] = rowNum
			}
			if name == "" {
				addErr("name", "Nama barang wajib diisi.")
			}
			if uomCode == "" {
				addErr("base_uom_code", "Kode satuan dasar wajib diisi.")
			}
			if itemType != "stock" && itemType != "service" {
				addErr("item_type", "item_type harus stock atau service.")
			}
			hasBatch, okB := parseBoolField(rowMap["has_batch"])
			hasSerial, okS := parseBoolField(rowMap["has_serial"])
			hasExpiry, okE := parseBoolField(rowMap["has_expiry"])
			if !okB {
				addErr("has_batch", "has_batch harus true/false.")
			}
			if !okS {
				addErr("has_serial", "has_serial harus true/false.")
			}
			if !okE {
				addErr("has_expiry", "has_expiry harus true/false.")
			}
			if hasExpiry && !hasBatch {
				addErr("has_expiry", "has_expiry membutuhkan has_batch=true.")
			}
			if itemType == "service" && (hasBatch || hasSerial || hasExpiry) {
				addErr("item_type", "Item jasa tidak boleh memiliki pelacakan batch/serial/expiry.")
			}
			rowMap["item_type"] = itemType

		case KindParties:
			code := rowMap["code"]
			name := rowMap["name"]
			if code == "" {
				addErr("code", "Kode kontak wajib diisi.")
			} else if prev, dup := seenKeys[code]; dup {
				addErr("code", fmt.Sprintf("Kode kontak duplikat dalam berkas (baris %d).", prev))
			} else {
				seenKeys[code] = rowNum
			}
			if name == "" {
				addErr("name", "Nama kontak wajib diisi.")
			}
			isCust, okC := parseBoolField(rowMap["is_customer"])
			isSupp, okS := parseBoolField(rowMap["is_supplier"])
			if !okC {
				addErr("is_customer", "is_customer harus true/false.")
			}
			if !okS {
				addErr("is_supplier", "is_supplier harus true/false.")
			}
			if okC && okS && !isCust && !isSupp {
				addErr("is_customer", "Minimal salah satu dari is_customer atau is_supplier harus true.")
			}
			creditRaw := rowMap["credit_limit"]
			if creditRaw == "" {
				rowMap["credit_limit"] = "0.00"
			} else if d, err := shared.ParseMoney(creditRaw); err != nil || d.IsNegative() {
				addErr("credit_limit", "credit_limit harus berupa angka desimal >= 0.")
			}

		case KindStockOpening:
			branchCode := rowMap["branch_code"]
			docDate := rowMap["doc_date"]
			itemSKU := rowMap["item_sku"]
			whCode := rowMap["warehouse_code"]
			uomCode := rowMap["uom_code"]
			qtyRaw := rowMap["qty"]
			costRaw := rowMap["unit_cost"]
			batchNo := rowMap["batch_no"]
			mfgDate := rowMap["mfg_date"]
			expiryDate := rowMap["expiry_date"]
			serialNo := rowMap["serial_no"]

			if branchCode == "" {
				addErr("branch_code", "branch_code wajib diisi.")
			}
			if !isValidISODate(docDate) {
				addErr("doc_date", "doc_date harus berformat YYYY-MM-DD.")
			}
			if itemSKU == "" {
				addErr("item_sku", "item_sku wajib diisi.")
			}
			if whCode == "" {
				addErr("warehouse_code", "warehouse_code wajib diisi.")
			}
			if uomCode == "" {
				addErr("uom_code", "uom_code wajib diisi.")
			}
			if mfgDate != "" && !isValidISODate(mfgDate) {
				addErr("mfg_date", "mfg_date harus berformat YYYY-MM-DD.")
			}
			if expiryDate != "" && !isValidISODate(expiryDate) {
				addErr("expiry_date", "expiry_date harus berformat YYYY-MM-DD.")
			}
			key := branchCode + "|" + docDate + "|" + itemSKU + "|" + whCode + "|" + batchNo + "|" + serialNo
			if branchCode != "" && itemSKU != "" && whCode != "" {
				if prev, dup := seenKeys[key]; dup {
					addErr("item_sku", fmt.Sprintf("Baris stok awal duplikat dalam berkas (baris %d).", prev))
				} else {
					seenKeys[key] = rowNum
				}
			}
			if qty, err := parseImportDecimal(qtyRaw); err != nil {
				addErr("qty", "qty: "+err.Error())
			} else if !qty.IsPositive() {
				addErr("qty", "qty harus berupa angka desimal > 0.")
			}
			if cost, err := parseImportDecimal(costRaw); err != nil {
				addErr("unit_cost", "unit_cost: "+err.Error())
			} else if cost.IsNegative() {
				addErr("unit_cost", "unit_cost harus berupa angka desimal >= 0.")
			}

		case KindFinanceOpening:
			branchCode := rowMap["branch_code"]
			docDate := rowMap["doc_date"]
			fKind := strings.ToLower(rowMap["kind"])
			accCode := rowMap["account_code"]
			origDate := rowMap["original_date"]
			dueDate := rowMap["due_date"]
			debitRaw := rowMap["debit"]
			creditRaw := rowMap["credit"]

			if branchCode == "" {
				addErr("branch_code", "branch_code wajib diisi.")
			}
			if !isValidISODate(docDate) {
				addErr("doc_date", "doc_date harus berformat YYYY-MM-DD.")
			}
			if !validFinanceOpeningKinds[fKind] {
				addErr("kind", "kind harus receivable/payable/advance/gl.")
			}
			if accCode == "" {
				addErr("account_code", "account_code wajib diisi.")
			}
			if origDate != "" && !isValidISODate(origDate) {
				addErr("original_date", "original_date harus berformat YYYY-MM-DD.")
			}
			if dueDate != "" && !isValidISODate(dueDate) {
				addErr("due_date", "due_date harus berformat YYYY-MM-DD.")
			}
			if debitRaw == "" {
				debitRaw = "0.00"
				rowMap["debit"] = debitRaw
			}
			if creditRaw == "" {
				creditRaw = "0.00"
				rowMap["credit"] = creditRaw
			}
			debit, errD := shared.ParseMoney(debitRaw)
			credit, errC := shared.ParseMoney(creditRaw)
			if errD != nil || debit.IsNegative() {
				addErr("debit", "debit harus berupa angka desimal >= 0.")
			}
			if errC != nil || credit.IsNegative() {
				addErr("credit", "credit harus berupa angka desimal >= 0.")
			}
			if errD == nil && errC == nil && (debit.IsZero() == credit.IsZero()) {
				addErr("debit", "Tepat salah satu dari debit atau credit harus > 0.")
			}
			rowMap["kind"] = fKind
		}

		if len(rowErrs) > 0 {
			res.ErrorRows++
			res.Errors = append(res.Errors, rowErrs...)
		} else {
			res.ValidRows++
		}
		res.PreviewRows = append(res.PreviewRows, rowMap)
	}

	return res, nil
}

// PreviewCSVImport validates a CSV upload, checks duplicate committed SHA-256 (AC-16), and saves a preview batch (ADM-11).
func (s *Service) PreviewCSVImport(ctx context.Context, actor *auth.Actor, kind, fileName string, content []byte, meta system.AuditMeta) (*ImportBatch, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	if reqPerm := importRequiredPerm(kind); reqPerm != "admin_settings:create" {
		if err := auth.Authorize(actor, reqPerm, ""); err != nil {
			return nil, err
		}
	}
	kind = strings.TrimSpace(kind)
	if _, ok := templates[kind]; !ok {
		return nil, shared.BadRequest(fmt.Sprintf("Jenis impor tidak dikenal: %s", kind))
	}
	if len(content) == 0 {
		return nil, shared.BadRequest("Isi berkas CSV tidak boleh kosong.")
	}

	sum := sha256.Sum256(content)
	fileHash := hex.EncodeToString(sum[:])

	var existingID string
	err := s.pool.QueryRow(ctx, `
		SELECT id FROM import_batch
		WHERE kind = $1 AND file_sha256 = $2 AND status = 'committed'
		LIMIT 1
	`, kind, fileHash).Scan(&existingID)
	if err == nil {
		return nil, shared.Conflict(fmt.Sprintf("Berkas impor yang sama sudah pernah dikomit pada batch %s (AC-16).", existingID))
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.Internal("Gagal memeriksa duplikasi berkas impor.", err)
	}

	valRes, err := ValidateImportCSV(kind, content)
	if err != nil {
		return nil, err
	}

	previewJSON, err := json.Marshal(valRes.PreviewRows)
	if err != nil {
		return nil, shared.Internal("Gagal menyusun data pratinjau impor.", err)
	}
	errJSON, err := json.Marshal(valRes.Errors)
	if err != nil {
		return nil, shared.Internal("Gagal menyusun data error impor.", err)
	}

	safeFileName := filepath.Base(strings.TrimSpace(fileName))
	if safeFileName == "" || safeFileName == "." {
		safeFileName = kind + ".csv"
	}

	batch := &ImportBatch{
		ID:           shared.NewID("imp"),
		Kind:         kind,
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
		INSERT INTO import_batch (id, kind, file_name, file_sha256, status, total_rows, valid_rows, error_rows, preview_data, error_data, committed_ids, created_by)
		VALUES ($1, $2, $3, $4, 'preview', $5, $6, $7, $8, $9, '[]'::jsonb, $10)
		RETURNING created_at, updated_at
	`, batch.ID, batch.Kind, batch.FileName, batch.FileSHA256, batch.TotalRows, batch.ValidRows, batch.ErrorRows, batch.PreviewData, batch.ErrorData, batch.CreatedBy).Scan(&batch.CreatedAt, &batch.UpdatedAt)
	if err != nil {
		return nil, shared.Internal("Gagal menyimpan batch pratinjau impor.", err)
	}

	if err := writeImportAuditTx(ctx, tx, actor, "import.preview", batch.ID, map[string]any{
		"kind":      batch.Kind,
		"fileName":  batch.FileName,
		"totalRows": batch.TotalRows,
		"validRows": batch.ValidRows,
		"errorRows": batch.ErrorRows,
	}, "Pratinjau impor CSV", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit pratinjau impor.", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit pratinjau impor.", err)
	}
	return batch, nil
}

// CommitImportBatch atomically commits all validated rows of a preview batch in a single DB transaction (ADM-11, AC-16, BR-12).
func (s *Service) CommitImportBatch(ctx context.Context, actor *auth.Actor, batchID string, meta system.AuditMeta) (*ImportBatch, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	batchID = strings.TrimSpace(batchID)
	if batchID == "" {
		return nil, shared.BadRequest("ID batch impor wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi komit impor.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var batch ImportBatch
	err = tx.QueryRow(ctx, `
		SELECT id, kind, file_name, file_sha256, status, total_rows, valid_rows, error_rows,
		       preview_data, error_data, committed_ids, created_by, committed_by, committed_at, created_at, updated_at
		FROM import_batch
		WHERE id = $1
		FOR UPDATE
	`, batchID).Scan(
		&batch.ID, &batch.Kind, &batch.FileName, &batch.FileSHA256, &batch.Status,
		&batch.TotalRows, &batch.ValidRows, &batch.ErrorRows,
		&batch.PreviewData, &batch.ErrorData, &batch.CommittedIDs,
		&batch.CreatedBy, &batch.CommittedBy, &batch.CommittedAt, &batch.CreatedAt, &batch.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Batch impor tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca batch impor.", err)
	}

	if batch.Status == "committed" {
		return nil, shared.Conflict("Batch impor sudah pernah dikomit (AC-16).")
	}
	if batch.ErrorRows > 0 {
		return nil, shared.BadRequest("Batch impor masih memiliki baris error dan tidak dapat dikomit.")
	}
	if reqPerm := importRequiredPerm(batch.Kind); reqPerm != "admin_settings:create" {
		if err := auth.Authorize(actor, reqPerm, ""); err != nil {
			return nil, err
		}
	}

	var rows []map[string]string
	if err := json.Unmarshal(batch.PreviewData, &rows); err != nil {
		return nil, shared.Internal("Gagal membaca data baris batch impor.", err)
	}

	var committedIDs []string
	switch batch.Kind {
	case KindAccounts:
		committedIDs, err = commitAccountsTx(ctx, tx, rows)
	case KindItems:
		committedIDs, err = commitItemsTx(ctx, tx, rows)
	case KindParties:
		committedIDs, err = commitPartiesTx(ctx, tx, rows)
	case KindStockOpening:
		committedIDs, err = commitStockOpeningTx(ctx, tx, actor, rows)
	case KindFinanceOpening:
		committedIDs, err = commitFinanceOpeningTx(ctx, tx, actor, rows)
	default:
		err = shared.BadRequest(fmt.Sprintf("Jenis impor tidak dikenal: %s", batch.Kind))
	}
	if err != nil {
		return nil, err
	}

	idsJSON, err := json.Marshal(committedIDs)
	if err != nil {
		return nil, shared.Internal("Gagal memformat daftar ID hasil impor.", err)
	}

	err = tx.QueryRow(ctx, `
		UPDATE import_batch
		SET status = 'committed',
		    committed_ids = $2,
		    committed_by = $3,
		    committed_at = now(),
		    updated_at = now()
		WHERE id = $1
		RETURNING status, committed_ids, committed_by, committed_at, updated_at
	`, batch.ID, idsJSON, actor.ID).Scan(&batch.Status, &batch.CommittedIDs, &batch.CommittedBy, &batch.CommittedAt, &batch.UpdatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Berkas impor yang sama sudah pernah dikomit (AC-16).")
		}
		return nil, shared.Internal("Gagal memperbarui status batch impor.", err)
	}

	if err := writeImportAuditTx(ctx, tx, actor, "import.committed", batch.ID, map[string]any{
		"kind":          batch.Kind,
		"fileName":      batch.FileName,
		"committedRows": len(committedIDs),
	}, "Komit impor CSV atomik", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit komit impor.", err)
	}

	if err := tx.Commit(ctx); err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Berkas impor yang sama sudah pernah dikomit (AC-16).")
		}
		return nil, shared.Internal("Gagal commit impor CSV.", err)
	}
	return &batch, nil
}

func commitAccountsTx(ctx context.Context, tx pgx.Tx, rows []map[string]string) ([]string, error) {
	codeToID := make(map[string]string)
	ids := make([]string, 0, len(rows))
	for i, row := range rows {
		id := shared.NewID("acc")
		var parentID *string
		if pc := strings.TrimSpace(row["parent_code"]); pc != "" {
			if pid, ok := codeToID[pc]; ok {
				parentID = &pid
			} else {
				var dbPID string
				err := tx.QueryRow(ctx, `SELECT id FROM account WHERE code = $1`, pc).Scan(&dbPID)
				if err != nil {
					if errors.Is(err, pgx.ErrNoRows) {
						return nil, shared.BadRequest(fmt.Sprintf("Baris %d: parent_code %s tidak ditemukan.", i+2, pc))
					}
					return nil, shared.Internal("Gagal mencari akun induk.", err)
				}
				parentID = &dbPID
			}
		}
		isGroup, _ := parseBoolField(row["is_group"])
		currency := row["currency"]
		if currency == "" {
			currency = "IDR"
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO account (id, parent_id, code, name, root_type, account_type, is_group, currency, cash_flow_category)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		`, id, parentID, row["code"], row["name"], row["root_type"], row["account_type"], isGroup, currency, nullableStr(row["cash_flow_category"])); err != nil {
			if isUniqueViolation(err) {
				return nil, shared.Conflict(fmt.Sprintf("Baris %d: kode akun %s sudah ada.", i+2, row["code"]))
			}
			return nil, shared.Internal("Gagal menyimpan akun hasil impor.", err)
		}
		codeToID[row["code"]] = id
		ids = append(ids, id)
	}
	return ids, nil
}

func commitItemsTx(ctx context.Context, tx pgx.Tx, rows []map[string]string) ([]string, error) {
	ids := make([]string, 0, len(rows))
	for i, row := range rows {
		var uomID string
		err := tx.QueryRow(ctx, `SELECT id FROM uom WHERE upper(code) = upper($1)`, row["base_uom_code"]).Scan(&uomID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: satuan %s tidak ditemukan.", i+2, row["base_uom_code"]))
			}
			return nil, shared.Internal("Gagal mencari satuan.", err)
		}

		var catID *string
		if cc := strings.TrimSpace(row["category_code"]); cc != "" {
			var dbCatID string
			err := tx.QueryRow(ctx, `SELECT id FROM item_category WHERE code = $1`, cc).Scan(&dbCatID)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nil, shared.BadRequest(fmt.Sprintf("Baris %d: kategori barang %s tidak ditemukan.", i+2, cc))
				}
				return nil, shared.Internal("Gagal mencari kategori barang.", err)
			}
			catID = &dbCatID
		}

		hasBatch, _ := parseBoolField(row["has_batch"])
		hasSerial, _ := parseBoolField(row["has_serial"])
		hasExpiry, _ := parseBoolField(row["has_expiry"])
		id := shared.NewID("itm")
		if _, err := tx.Exec(ctx, `
			INSERT INTO item (id, sku, name, category_id, item_type, base_uom_id, has_batch, has_serial, has_expiry, brand)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		`, id, row["sku"], row["name"], catID, row["item_type"], uomID, hasBatch, hasSerial, hasExpiry, nullableStr(row["brand"])); err != nil {
			if isUniqueViolation(err) {
				return nil, shared.Conflict(fmt.Sprintf("Baris %d: SKU %s sudah ada.", i+2, row["sku"]))
			}
			return nil, shared.Internal("Gagal menyimpan barang hasil impor.", err)
		}

		if bc := strings.TrimSpace(row["barcode"]); bc != "" {
			if _, err := tx.Exec(ctx, `
				INSERT INTO item_barcode (id, item_id, uom_id, barcode)
				VALUES ($1, $2, $3, $4)
			`, shared.NewID("ibc"), id, uomID, bc); err != nil {
				if isUniqueViolation(err) {
					return nil, shared.Conflict(fmt.Sprintf("Baris %d: barcode %s sudah ada.", i+2, bc))
				}
				return nil, shared.Internal("Gagal menyimpan barcode barang.", err)
			}
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func commitPartiesTx(ctx context.Context, tx pgx.Tx, rows []map[string]string) ([]string, error) {
	ids := make([]string, 0, len(rows))
	for i, row := range rows {
		var branchID *string
		if bc := strings.TrimSpace(row["branch_code"]); bc != "" {
			var dbBID string
			err := tx.QueryRow(ctx, `SELECT id FROM branch WHERE code = $1`, bc).Scan(&dbBID)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nil, shared.BadRequest(fmt.Sprintf("Baris %d: cabang %s tidak ditemukan.", i+2, bc))
				}
				return nil, shared.Internal("Gagal mencari cabang.", err)
			}
			branchID = &dbBID
		}
		isCust, _ := parseBoolField(row["is_customer"])
		isSupp, _ := parseBoolField(row["is_supplier"])
		creditLimit, err := shared.ParseMoney(row["credit_limit"])
		if err != nil {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: credit_limit tidak valid.", i+2))
		}
		id := shared.NewID("pty")
		if _, err := tx.Exec(ctx, `
			INSERT INTO party (id, code, name, is_customer, is_supplier, npwp, nik, credit_limit, branch_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		`, id, row["code"], row["name"], isCust, isSupp, nullableStr(row["npwp"]), nullableStr(row["nik"]), shared.FormatMoney(creditLimit), branchID); err != nil {
			if isUniqueViolation(err) {
				return nil, shared.Conflict(fmt.Sprintf("Baris %d: kode kontak %s sudah ada.", i+2, row["code"]))
			}
			return nil, shared.Internal("Gagal menyimpan kontak hasil impor.", err)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// commitStockOpeningTx creates stock_opening DRAFT documents and lines (BR-12: never writes ledger directly).
func commitStockOpeningTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, rows []map[string]string) ([]string, error) {
	type groupKey struct {
		branchCode string
		docDate    string
	}
	groups := make(map[groupKey][]map[string]string)
	var order []groupKey
	for _, r := range rows {
		k := groupKey{branchCode: r["branch_code"], docDate: r["doc_date"]}
		if _, exists := groups[k]; !exists {
			order = append(order, k)
		}
		groups[k] = append(groups[k], r)
	}

	ids := make([]string, 0, len(order))
	for _, k := range order {
		var branchID string
		err := tx.QueryRow(ctx, `SELECT id FROM branch WHERE code = $1`, k.branchCode).Scan(&branchID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, shared.BadRequest(fmt.Sprintf("Cabang %s tidak ditemukan.", k.branchCode))
			}
			return nil, shared.Internal("Gagal mencari cabang.", err)
		}
		if err := auth.Authorize(actor, "", branchID); err != nil {
			return nil, err
		}

		openID := shared.NewID("sop")
		if _, err := tx.Exec(ctx, `
			INSERT INTO stock_opening (id, branch_id, doc_date, posting_date, status, notes, created_by)
			VALUES ($1, $2, $3, $3, 'draft', 'Impor CSV saldo awal stok', $4)
		`, openID, branchID, k.docDate, actor.ID); err != nil {
			return nil, shared.Internal("Gagal membuat draft saldo awal stok.", err)
		}

		for lineIdx, row := range groups[k] {
			var itemID, whID, uomID string
			var hasBatch, hasSerial, hasExpiry, isIntOnly bool
			if err := tx.QueryRow(ctx, `SELECT id, has_batch, has_serial, has_expiry FROM item WHERE upper(sku) = upper($1)`, row["item_sku"]).Scan(&itemID, &hasBatch, &hasSerial, &hasExpiry); err != nil {
				return nil, shared.BadRequest(fmt.Sprintf("Barang SKU %s tidak ditemukan.", row["item_sku"]))
			}
			if err := tx.QueryRow(ctx, `SELECT id FROM warehouse WHERE upper(code) = upper($1) AND branch_id = $2`, row["warehouse_code"], branchID).Scan(&whID); err != nil {
				return nil, shared.BadRequest(fmt.Sprintf("Gudang %s tidak ditemukan pada cabang %s.", row["warehouse_code"], k.branchCode))
			}
			if err := tx.QueryRow(ctx, `SELECT id, is_integer_only FROM uom WHERE upper(code) = upper($1)`, row["uom_code"]).Scan(&uomID, &isIntOnly); err != nil {
				return nil, shared.BadRequest(fmt.Sprintf("Satuan %s tidak ditemukan.", row["uom_code"]))
			}
			qty, err := parseImportDecimal(row["qty"])
			if err != nil {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: qty %s.", lineIdx+2, err.Error()))
			}
			if isIntOnly && !qty.Equal(qty.Truncate(0)) {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: qty pada satuan %s harus bilangan bulat.", lineIdx+2, row["uom_code"]))
			}
			unitCost, err := parseImportDecimal(row["unit_cost"])
			if err != nil {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: unit_cost %s.", lineIdx+2, err.Error()))
			}
			batchNo := strings.TrimSpace(row["batch_no"])
			mfgDate := strings.TrimSpace(row["mfg_date"])
			expiryDate := strings.TrimSpace(row["expiry_date"])
			serialNo := strings.TrimSpace(row["serial_no"])
			if hasBatch && batchNo == "" {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: barang %s wajib mengisi batch_no.", lineIdx+2, row["item_sku"]))
			}
			if hasExpiry && expiryDate == "" {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: barang %s wajib mengisi expiry_date.", lineIdx+2, row["item_sku"]))
			}
			if hasSerial && serialNo == "" {
				return nil, shared.BadRequest(fmt.Sprintf("Baris %d: barang %s wajib mengisi serial_no.", lineIdx+2, row["item_sku"]))
			}
			totalVal := shared.RoundMoney(qty.Mul(unitCost))

			lineID := shared.NewID("sopl")
			if _, err := tx.Exec(ctx, `
				INSERT INTO stock_opening_line (id, opening_id, line_no, item_id, warehouse_id, uom_id, qty, conversion_factor, base_qty, unit_cost, total_value)
				VALUES ($1, $2, $3, $4, $5, $6, $7, '1.000000000', $7, $8, $9)
			`, lineID, openID, lineIdx+1, itemID, whID, uomID, shared.FormatQty(qty), shared.FormatQty(unitCost), shared.FormatMoney(totalVal)); err != nil {
				return nil, shared.Internal("Gagal menyimpan baris saldo awal stok.", err)
			}
			if batchNo != "" || serialNo != "" {
				if _, err := tx.Exec(ctx, `
					INSERT INTO stock_opening_line_allocation (id, line_id, batch_no, mfg_date, expiry_date, serial_no, base_qty)
					VALUES ($1, $2, $3, $4::date, $5::date, $6, $7::numeric)
				`, shared.NewID("sopa"), lineID, nullableStr(batchNo), nullableStr(mfgDate), nullableStr(expiryDate), nullableStr(serialNo), shared.FormatQty(qty)); err != nil {
					return nil, shared.Internal("Gagal menyimpan alokasi batch/serial saldo awal stok.", err)
				}
			}
		}
		ids = append(ids, openID)
	}
	return ids, nil
}

// commitFinanceOpeningTx creates finance_opening DRAFT documents and lines (BR-12: never writes ledger directly).
func commitFinanceOpeningTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, rows []map[string]string) ([]string, error) {
	type groupKey struct {
		branchCode string
		docDate    string
	}
	groups := make(map[groupKey][]map[string]string)
	var order []groupKey
	for _, r := range rows {
		k := groupKey{branchCode: r["branch_code"], docDate: r["doc_date"]}
		if _, exists := groups[k]; !exists {
			order = append(order, k)
		}
		groups[k] = append(groups[k], r)
	}

	ids := make([]string, 0, len(order))
	for _, k := range order {
		var branchID string
		err := tx.QueryRow(ctx, `SELECT id FROM branch WHERE code = $1`, k.branchCode).Scan(&branchID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, shared.BadRequest(fmt.Sprintf("Cabang %s tidak ditemukan.", k.branchCode))
			}
			return nil, shared.Internal("Gagal mencari cabang.", err)
		}
		if err := auth.Authorize(actor, "", branchID); err != nil {
			return nil, err
		}

		openID := shared.NewID("fop")
		if _, err := tx.Exec(ctx, `
			INSERT INTO finance_opening (id, branch_id, doc_date, posting_date, status, notes, created_by)
			VALUES ($1, $2, $3, $3, 'draft', 'Impor CSV saldo awal keuangan', $4)
		`, openID, branchID, k.docDate, actor.ID); err != nil {
			return nil, shared.Internal("Gagal membuat draft saldo awal keuangan.", err)
		}

		for lineIdx, row := range groups[k] {
			var accountID string
			if err := tx.QueryRow(ctx, `SELECT id FROM account WHERE code = $1`, row["account_code"]).Scan(&accountID); err != nil {
				return nil, shared.BadRequest(fmt.Sprintf("Akun %s tidak ditemukan.", row["account_code"]))
			}
			var partyID *string
			if pc := strings.TrimSpace(row["party_code"]); pc != "" {
				var dbPID string
				if err := tx.QueryRow(ctx, `SELECT id FROM party WHERE code = $1`, pc).Scan(&dbPID); err != nil {
					return nil, shared.BadRequest(fmt.Sprintf("Kontak %s tidak ditemukan.", pc))
				}
				partyID = &dbPID
			}
			debit, err := shared.ParseMoney(row["debit"])
			if err != nil {
				return nil, err
			}
			credit, err := shared.ParseMoney(row["credit"])
			if err != nil {
				return nil, err
			}
			if debit.Equal(decimal.Zero) && credit.Equal(decimal.Zero) {
				return nil, shared.BadRequest("Debit atau kredit harus lebih dari nol.")
			}

			if _, err := tx.Exec(ctx, `
				INSERT INTO finance_opening_line (id, opening_id, line_no, kind, party_id, account_id, ref_number, original_date, due_date, debit, credit, memo)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
			`, shared.NewID("fopl"), openID, lineIdx+1, row["kind"], partyID, accountID,
				nullableStr(row["ref_number"]), nullableStr(row["original_date"]), nullableStr(row["due_date"]),
				shared.FormatMoney(debit), shared.FormatMoney(credit), nullableStr(row["memo"])); err != nil {
				return nil, shared.Internal("Gagal menyimpan baris saldo awal keuangan.", err)
			}
		}
		ids = append(ids, openID)
	}
	return ids, nil
}
