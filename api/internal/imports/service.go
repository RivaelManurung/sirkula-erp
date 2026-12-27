package imports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

const (
	KindAccounts       = "accounts"
	KindItems          = "items"
	KindParties        = "parties"
	KindWarehouses     = "warehouses"
	KindStockOpening   = "stock_opening"
	KindFinanceOpening = "finance_opening"
	KindPurchaseOrders = "purchase_orders"
)

const (
	ModeCreate = "create"
	ModeUpdate = "update"
)

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

type ColumnMeta struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Required bool   `json:"required"`
}

type ExportMeta struct {
	Entity  string       `json:"entity"`
	Label   string       `json:"label"`
	Columns []ColumnMeta `json:"columns"`
}

type ImportKindMeta struct {
	Kind       string       `json:"kind"`
	Label      string       `json:"label"`
	NaturalKey string       `json:"naturalKey,omitempty"`
	Modes      []string     `json:"modes"`
	Columns    []ColumnMeta `json:"columns"`
}

type ImportRowError struct {
	Row     int    `json:"row"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

type CommittedSummary struct {
	Created int `json:"created"`
	Updated int `json:"updated"`
}

type ImportBatch struct {
	ID               string           `json:"id"`
	Kind             string           `json:"kind"`
	Mode             string           `json:"mode"`
	FileFormat       string           `json:"fileFormat"`
	Columns          []string         `json:"columns"`
	FileName         string           `json:"fileName"`
	FileSHA256       string           `json:"fileSha256"`
	Status           string           `json:"status"`
	TotalRows        int              `json:"totalRows"`
	ValidRows        int              `json:"validRows"`
	ErrorRows        int              `json:"errorRows"`
	PreviewData      json.RawMessage  `json:"previewData"`
	ErrorData        json.RawMessage  `json:"errorData"`
	CommittedIDs     json.RawMessage  `json:"committedIds"`
	CommittedSummary json.RawMessage  `json:"committedSummary,omitempty"`
	CreatedBy        string           `json:"createdBy"`
	CommittedBy      *string          `json:"committedBy"`
	CommittedAt      *time.Time       `json:"committedAt"`
	CreatedAt        time.Time        `json:"createdAt"`
	UpdatedAt        time.Time        `json:"updatedAt"`
	Errors           []ImportRowError `json:"errors,omitempty"`
}

type templateDef struct {
	filename   string
	label      string
	naturalKey string
	modes      []string
	headers    []string
	labels     map[string]string
	required   map[string]bool
	sample     []string
}

var templates = map[string]templateDef{
	KindAccounts: {
		filename:   "template_accounts.csv",
		label:      "Bagan Akun",
		naturalKey: "code",
		modes:      []string{ModeCreate, ModeUpdate},
		headers:    []string{"code", "name", "root_type", "account_type", "is_group", "parent_code", "currency", "cash_flow_category"},
		labels: map[string]string{
			"code": "Kode", "name": "Nama", "root_type": "Root Type", "account_type": "Tipe Akun",
			"is_group": "Grup", "parent_code": "Akun Induk", "currency": "Mata Uang", "cash_flow_category": "Arus Kas",
		},
		required: map[string]bool{"code": true, "name": true, "root_type": true, "account_type": true},
		sample:   []string{"1101", "Kas Besar", "asset", "cash", "false", "1100", "IDR", "operating"},
	},
	KindItems: {
		filename:   "template_items.csv",
		label:      "Barang",
		naturalKey: "sku",
		modes:      []string{ModeCreate, ModeUpdate},
		headers:    []string{"sku", "name", "item_type", "base_uom_code", "category_code", "has_batch", "has_serial", "has_expiry", "brand", "barcode"},
		labels: map[string]string{
			"sku": "SKU", "name": "Nama", "item_type": "Tipe", "base_uom_code": "Satuan Dasar",
			"category_code": "Kategori", "has_batch": "Batch", "has_serial": "Serial",
			"has_expiry": "Kedaluwarsa", "brand": "Merek", "barcode": "Barcode",
		},
		required: map[string]bool{"sku": true, "name": true, "item_type": true, "base_uom_code": true},
		sample:   []string{"BRG-001", "Contoh Barang", "stock", "PCS", "", "false", "false", "false", "Sirkula", "899000000001"},
	},
	KindParties: {
		filename:   "template_parties.csv",
		label:      "Kontak",
		naturalKey: "code",
		modes:      []string{ModeCreate, ModeUpdate},
		headers:    []string{"code", "name", "is_customer", "is_supplier", "npwp", "nik", "credit_limit", "branch_code"},
		labels: map[string]string{
			"code": "Kode", "name": "Nama", "is_customer": "Pelanggan", "is_supplier": "Pemasok",
			"npwp": "NPWP", "nik": "NIK", "credit_limit": "Limit Kredit", "branch_code": "Cabang",
		},
		required: map[string]bool{"code": true, "name": true, "is_customer": true, "is_supplier": true},
		sample:   []string{"CST-001", "PT Contoh Pelanggan", "true", "false", "", "", "0.00", ""},
	},
	KindWarehouses: {
		filename:   "template_warehouses.csv",
		label:      "Gudang",
		naturalKey: "code",
		modes:      []string{ModeCreate, ModeUpdate},
		headers:    []string{"code", "name", "branch_code", "type", "active"},
		labels: map[string]string{
			"code": "Kode", "name": "Nama", "branch_code": "Cabang", "type": "Tipe", "active": "Aktif",
		},
		required: map[string]bool{"code": true, "name": true, "branch_code": true, "type": true},
		sample:   []string{"GDG-PST-02", "Gudang Sekunder", "PST", "normal", "true"},
	},
	KindStockOpening: {
		filename: "template_stock_opening.csv",
		label:    "Saldo Awal Stok",
		modes:    []string{ModeCreate},
		headers:  []string{"branch_code", "doc_date", "item_sku", "warehouse_code", "uom_code", "qty", "unit_cost", "batch_no", "mfg_date", "expiry_date", "serial_no"},
		labels: map[string]string{
			"branch_code": "Cabang", "doc_date": "Tanggal Dokumen", "item_sku": "SKU Barang",
			"warehouse_code": "Gudang", "uom_code": "Satuan", "qty": "Qty", "unit_cost": "Biaya Satuan",
			"batch_no": "No Batch", "mfg_date": "Tgl Produksi", "expiry_date": "Tgl Kedaluwarsa", "serial_no": "No Serial",
		},
		required: map[string]bool{
			"branch_code": true, "doc_date": true, "item_sku": true, "warehouse_code": true,
			"uom_code": true, "qty": true, "unit_cost": true,
		},
		sample: []string{"JKT", "2026-01-01", "BRG-001", "GDG-JKT-UTAMA", "PCS", "10", "25000", "", "", "", ""},
	},
	KindFinanceOpening: {
		filename: "template_finance_opening.csv",
		label:    "Saldo Awal Keuangan",
		modes:    []string{ModeCreate},
		headers:  []string{"branch_code", "doc_date", "kind", "account_code", "party_code", "ref_number", "original_date", "due_date", "debit", "credit", "memo"},
		labels: map[string]string{
			"branch_code": "Cabang", "doc_date": "Tanggal Dokumen", "kind": "Jenis",
			"account_code": "Kode Akun", "party_code": "Kode Kontak", "ref_number": "No Referensi",
			"original_date": "Tgl Asal", "due_date": "Jatuh Tempo", "debit": "Debit", "credit": "Kredit", "memo": "Memo",
		},
		required: map[string]bool{"branch_code": true, "doc_date": true, "kind": true, "account_code": true},
		sample:   []string{"PST", "2026-01-01", "gl", "1101", "", "OPEN-001", "2026-01-01", "", "1000000.00", "0.00", "Saldo awal kas"},
	},
	KindPurchaseOrders: {
		filename: "template_purchase_orders.csv",
		label:    "Pesanan Pembelian",
		modes:    []string{ModeCreate},
		headers:  []string{"po_group", "vendor_code", "branch_code", "doc_date", "needed_date", "item_sku", "uom_code", "qty", "unit_price", "discount_percent", "warehouse_code", "payment_term_code", "currency", "notes", "line_notes"},
		labels: map[string]string{
			"po_group": "Grup PO", "vendor_code": "Kode Pemasok", "branch_code": "Cabang", "doc_date": "Tanggal PO",
			"needed_date": "Tanggal Butuh", "item_sku": "SKU Barang", "uom_code": "Satuan", "qty": "Qty",
			"unit_price": "Harga Satuan", "discount_percent": "Diskon (%)", "warehouse_code": "Gudang",
			"payment_term_code": "Termin Bayar", "currency": "Mata Uang", "notes": "Catatan PO", "line_notes": "Catatan Baris",
		},
		required: map[string]bool{
			"vendor_code": true, "branch_code": true, "doc_date": true, "item_sku": true, "qty": true,
		},
		sample: []string{"PO-001", "SUP-001", "JKT", "2026-12-27", "2027-01-05", "BRG-001", "PCS", "10", "25000", "0", "WH-JKT-UTAMA", "", "IDR", "Catatan impor", ""},
	},
}

// ListImportKinds returns metadata for all supported import kinds (Putaran 2 B).
func ListImportKinds() []ImportKindMeta {
	order := []string{KindItems, KindParties, KindAccounts, KindWarehouses, KindStockOpening, KindFinanceOpening, KindPurchaseOrders}
	out := make([]ImportKindMeta, 0, len(order))
	for _, k := range order {
		def := templates[k]
		cols := make([]ColumnMeta, 0, len(def.headers))
		for _, h := range def.headers {
			lbl := def.labels[h]
			if lbl == "" {
				lbl = h
			}
			cols = append(cols, ColumnMeta{
				Key:      h,
				Label:    lbl,
				Required: def.required[h],
			})
		}
		out = append(out, ImportKindMeta{
			Kind:       k,
			Label:      def.label,
			NaturalKey: def.naturalKey,
			Modes:      def.modes,
			Columns:    cols,
		})
	}
	return out
}

// GetTemplateCSV returns a formula-injection-safe CSV template for the specified import kind (ADM-11).
func GetTemplateCSV(kind string) (string, []byte, error) {
	fname, _, data, err := GetTemplate(kind, "csv", nil)
	return fname, data, err
}

// GetTemplate returns a formula-injection-safe CSV or XLSX template with optional column selection (Putaran 2 B).
func GetTemplate(kind, format string, selectedCols []string) (string, string, []byte, error) {
	def, ok := templates[kind]
	if !ok {
		return "", "", nil, shared.BadRequest(fmt.Sprintf("Jenis template impor tidak dikenal: %s", kind))
	}
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		format = "csv"
	}
	if format != "csv" && format != "xlsx" {
		return "", "", nil, shared.BadRequest("Format template harus csv atau xlsx.")
	}

	idxMap := make(map[string]int, len(def.headers))
	for i, h := range def.headers {
		idxMap[h] = i
	}

	var headers []string
	var sample []string
	if len(selectedCols) == 0 {
		headers = def.headers
		sample = def.sample
	} else {
		seen := map[string]bool{}
		for _, raw := range selectedCols {
			k := strings.ToLower(strings.TrimSpace(raw))
			if k == "" || seen[k] {
				continue
			}
			i, exists := idxMap[k]
			if !exists {
				return "", "", nil, shared.BadRequest(fmt.Sprintf("Kolom tidak dikenal untuk template %s: %s", kind, k))
			}
			seen[k] = true
			headers = append(headers, k)
			if i < len(def.sample) {
				sample = append(sample, def.sample[i])
			} else {
				sample = append(sample, "")
			}
		}
		if len(headers) == 0 {
			headers = def.headers
			sample = def.sample
		}
	}

	if format == "xlsx" {
		data, err := shared.BuildSafeXLSX(def.label, headers, [][]string{sample})
		if err != nil {
			return "", "", nil, shared.Internal("Gagal membuat template XLSX.", err)
		}
		fname := strings.TrimSuffix(def.filename, ".csv") + ".xlsx"
		return fname, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", data, nil
	}
	data, err := shared.BuildSafeCSV(headers, [][]string{sample})
	if err != nil {
		return "", "", nil, shared.Internal("Gagal membuat template CSV.", err)
	}
	return def.filename, "text/csv; charset=utf-8", data, nil
}

// ListImportBatches lists recent import batches (ADM-11).
func (s *Service) ListImportBatches(ctx context.Context, actor *auth.Actor) ([]ImportBatch, error) {
	if err := auth.Authorize(actor, "admin_settings:view", ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, kind, mode, file_format, columns, file_name, file_sha256, status, total_rows, valid_rows, error_rows,
		       preview_data, error_data, committed_ids, committed_summary, created_by, committed_by, committed_at, created_at, updated_at
		FROM import_batch
		ORDER BY created_at DESC
		LIMIT 100
	`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar batch impor.", err)
	}
	defer rows.Close()

	out := []ImportBatch{}
	for rows.Next() {
		var b ImportBatch
		var colsRaw json.RawMessage
		if err := rows.Scan(
			&b.ID, &b.Kind, &b.Mode, &b.FileFormat, &colsRaw, &b.FileName, &b.FileSHA256, &b.Status,
			&b.TotalRows, &b.ValidRows, &b.ErrorRows,
			&b.PreviewData, &b.ErrorData, &b.CommittedIDs, &b.CommittedSummary,
			&b.CreatedBy, &b.CommittedBy, &b.CommittedAt, &b.CreatedAt, &b.UpdatedAt,
		); err != nil {
			return nil, shared.Internal("Gagal memindai data batch impor.", err)
		}
		_ = json.Unmarshal(colsRaw, &b.Columns)
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca seluruh batch impor.", err)
	}
	return out, nil
}

// GetImportBatch returns a single import batch by ID (ADM-11).
func (s *Service) GetImportBatch(ctx context.Context, actor *auth.Actor, batchID string) (*ImportBatch, error) {
	if err := auth.Authorize(actor, "admin_settings:view", ""); err != nil {
		return nil, err
	}
	var b ImportBatch
	var colsRaw json.RawMessage
	err := s.pool.QueryRow(ctx, `
		SELECT id, kind, mode, file_format, columns, file_name, file_sha256, status, total_rows, valid_rows, error_rows,
		       preview_data, error_data, committed_ids, committed_summary, created_by, committed_by, committed_at, created_at, updated_at
		FROM import_batch
		WHERE id = $1
	`, batchID).Scan(
		&b.ID, &b.Kind, &b.Mode, &b.FileFormat, &colsRaw, &b.FileName, &b.FileSHA256, &b.Status,
		&b.TotalRows, &b.ValidRows, &b.ErrorRows,
		&b.PreviewData, &b.ErrorData, &b.CommittedIDs, &b.CommittedSummary,
		&b.CreatedBy, &b.CommittedBy, &b.CommittedAt, &b.CreatedAt, &b.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Batch impor tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca batch impor.", err)
	}
	_ = json.Unmarshal(colsRaw, &b.Columns)
	_ = json.Unmarshal(b.ErrorData, &b.Errors)
	return &b, nil
}

func nullableStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func isUniqueViolation(err error) bool {
	var pgErr interface{ SQLState() string }
	return errors.As(err, &pgErr) && pgErr.SQLState() == "23505"
}

// writeImportAuditTx is a small helper to avoid repeating parameters.
func writeImportAuditTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, action, batchID string, after any, reason string, meta system.AuditMeta) error {
	return system.WriteAuditTx(ctx, tx, actor, action, "import_batch", &batchID, nil, nil, after, reason, meta)
}
