package imports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	KindStockOpening   = "stock_opening"
	KindFinanceOpening = "finance_opening"
)

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

type ImportRowError struct {
	Row     int    `json:"row"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

type ImportBatch struct {
	ID           string           `json:"id"`
	Kind         string           `json:"kind"`
	FileName     string           `json:"fileName"`
	FileSHA256   string           `json:"fileSha256"`
	Status       string           `json:"status"`
	TotalRows    int              `json:"totalRows"`
	ValidRows    int              `json:"validRows"`
	ErrorRows    int              `json:"errorRows"`
	PreviewData  json.RawMessage  `json:"previewData"`
	ErrorData    json.RawMessage  `json:"errorData"`
	CommittedIDs json.RawMessage  `json:"committedIds"`
	CreatedBy    string           `json:"createdBy"`
	CommittedBy  *string          `json:"committedBy"`
	CommittedAt  *time.Time       `json:"committedAt"`
	CreatedAt    time.Time        `json:"createdAt"`
	UpdatedAt    time.Time        `json:"updatedAt"`
	Errors       []ImportRowError `json:"errors,omitempty"`
}

type templateDef struct {
	filename string
	headers  []string
	sample   []string
}

var templates = map[string]templateDef{
	KindAccounts: {
		filename: "template_accounts.csv",
		headers:  []string{"code", "name", "root_type", "account_type", "is_group", "parent_code", "currency", "cash_flow_category"},
		sample:   []string{"1101", "Kas Besar", "asset", "cash", "false", "1100", "IDR", "operating"},
	},
	KindItems: {
		filename: "template_items.csv",
		headers:  []string{"sku", "name", "item_type", "base_uom_code", "category_code", "has_batch", "has_serial", "has_expiry", "brand", "barcode"},
		sample:   []string{"BRG-001", "Contoh Barang", "stock", "PCS", "", "false", "false", "false", "Sirkula", "899000000001"},
	},
	KindParties: {
		filename: "template_parties.csv",
		headers:  []string{"code", "name", "is_customer", "is_supplier", "npwp", "nik", "credit_limit", "branch_code"},
		sample:   []string{"CST-001", "PT Contoh Pelanggan", "true", "false", "", "", "0.00", ""},
	},
	KindStockOpening: {
		filename: "template_stock_opening.csv",
		headers:  []string{"branch_code", "doc_date", "item_sku", "warehouse_code", "uom_code", "qty", "unit_cost", "batch_no", "mfg_date", "expiry_date", "serial_no"},
		sample:   []string{"JKT", "2026-01-01", "BRG-001", "GDG-JKT-UTAMA", "PCS", "10", "25000", "", "", "", ""},
	},
	KindFinanceOpening: {
		filename: "template_finance_opening.csv",
		headers:  []string{"branch_code", "doc_date", "kind", "account_code", "party_code", "ref_number", "original_date", "due_date", "debit", "credit", "memo"},
		sample:   []string{"PST", "2026-01-01", "gl", "1101", "", "OPEN-001", "2026-01-01", "", "1000000.00", "0.00", "Saldo awal kas"},
	},
}

// GetTemplateCSV returns a formula-injection-safe CSV template for the specified import kind (ADM-11).
func GetTemplateCSV(kind string) (string, []byte, error) {
	def, ok := templates[kind]
	if !ok {
		return "", nil, shared.BadRequest(fmt.Sprintf("Jenis template impor tidak dikenal: %s", kind))
	}
	data, err := shared.BuildSafeCSV(def.headers, [][]string{def.sample})
	if err != nil {
		return "", nil, shared.Internal("Gagal membuat template CSV.", err)
	}
	return def.filename, data, nil
}

// ListImportBatches lists recent import batches (ADM-11).
func (s *Service) ListImportBatches(ctx context.Context, actor *auth.Actor) ([]ImportBatch, error) {
	if err := auth.Authorize(actor, "admin_settings:view", ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, kind, file_name, file_sha256, status, total_rows, valid_rows, error_rows,
		       preview_data, error_data, committed_ids, created_by, committed_by, committed_at, created_at, updated_at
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
		if err := rows.Scan(
			&b.ID, &b.Kind, &b.FileName, &b.FileSHA256, &b.Status,
			&b.TotalRows, &b.ValidRows, &b.ErrorRows,
			&b.PreviewData, &b.ErrorData, &b.CommittedIDs,
			&b.CreatedBy, &b.CommittedBy, &b.CommittedAt, &b.CreatedAt, &b.UpdatedAt,
		); err != nil {
			return nil, shared.Internal("Gagal memindai data batch impor.", err)
		}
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
	err := s.pool.QueryRow(ctx, `
		SELECT id, kind, file_name, file_sha256, status, total_rows, valid_rows, error_rows,
		       preview_data, error_data, committed_ids, created_by, committed_by, committed_at, created_at, updated_at
		FROM import_batch
		WHERE id = $1
	`, batchID).Scan(
		&b.ID, &b.Kind, &b.FileName, &b.FileSHA256, &b.Status,
		&b.TotalRows, &b.ValidRows, &b.ErrorRows,
		&b.PreviewData, &b.ErrorData, &b.CommittedIDs,
		&b.CreatedBy, &b.CommittedBy, &b.CommittedAt, &b.CreatedAt, &b.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Batch impor tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca batch impor.", err)
	}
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
