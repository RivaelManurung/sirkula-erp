package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
	"sirkula/api/internal/workflow/printtpl"
)

const (
	maxHeaderBytes = 8 * 1024
	maxFooterRunes = 1000
)

var printDocTypes = map[string]bool{
	"purchase_order": true, "goods_receipt": true, "vendor_bill": true, "payment": true, "purchase_return": true,
	"debit_note": true, "quotation": true, "sales_order": true, "delivery_note": true, "sales_invoice": true,
	"customer_receipt": true, "sales_return": true, "credit_note": true,
}

// PrintTemplate adalah template cetak per jenis dokumen.
type PrintTemplate struct {
	ID          string            `json:"id"`
	DocType     string            `json:"docType"`
	Name        string            `json:"name"`
	HeaderHTML  string            `json:"headerHtml"`
	ColumnsJSON []printtpl.Column `json:"columnsJson"`
	FooterNotes string            `json:"footerNotes"`
	Signers     string            `json:"signers"`
	IsDefault   bool              `json:"isDefault"`
	Active      bool              `json:"active"`
	UpdatedAt   time.Time         `json:"updatedAt"`
}

type PrintTemplateInput struct {
	DocType     string            `json:"docType"`
	Name        string            `json:"name"`
	HeaderHTML  string            `json:"headerHtml"`
	ColumnsJSON []printtpl.Column `json:"columnsJson"`
	FooterNotes string            `json:"footerNotes"`
	Signers     string            `json:"signers"`
	IsDefault   bool              `json:"isDefault"`
	Active      *bool             `json:"active"`
}

const templateCols = `id, doc_type, name, header_html, columns_json, footer_notes, signers, is_default, active, updated_at`

func scanTemplate(row pgx.Row) (*PrintTemplate, error) {
	var t PrintTemplate
	var cols []byte
	if err := row.Scan(&t.ID, &t.DocType, &t.Name, &t.HeaderHTML, &cols, &t.FooterNotes, &t.Signers, &t.IsDefault, &t.Active, &t.UpdatedAt); err != nil {
		return nil, err
	}
	t.ColumnsJSON = []printtpl.Column{}
	_ = json.Unmarshal(cols, &t.ColumnsJSON)
	return &t, nil
}

func authorizeTemplateView(actor *auth.Actor) error {
	return auth.AuthorizeAny(actor, []string{"admin_settings:view", "documents:view"}, "")
}

func (s *Service) ListTemplates(ctx context.Context, actor *auth.Actor) ([]PrintTemplate, error) {
	if err := authorizeTemplateView(actor); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+templateCols+` FROM print_template ORDER BY doc_type, name, id`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca template cetak.", err)
	}
	defer rows.Close()
	out := []PrintTemplate{}
	for rows.Next() {
		t, err := scanTemplate(rows)
		if err != nil {
			return nil, shared.Internal("Gagal membaca template cetak.", err)
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (s *Service) GetTemplate(ctx context.Context, actor *auth.Actor, id string) (*PrintTemplate, error) {
	if err := authorizeTemplateView(actor); err != nil {
		return nil, err
	}
	t, err := scanTemplate(s.pool.QueryRow(ctx, `SELECT `+templateCols+` FROM print_template WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Template cetak tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca template cetak.", err)
	}
	return t, nil
}

func normalizeColumns(in []printtpl.Column) ([]printtpl.Column, error) {
	if len(in) == 0 {
		return printtpl.DefaultColumns(), nil
	}
	known := map[string]string{}
	for _, c := range printtpl.DefaultColumns() {
		known[c.Key] = c.Label
	}
	seen := map[string]bool{}
	out := []printtpl.Column{}
	for _, c := range in {
		def, ok := known[c.Key]
		if !ok || seen[c.Key] {
			return nil, shared.BadRequest("Kolom cetak tidak dikenal atau ganda.")
		}
		seen[c.Key] = true
		c.Label = strings.TrimSpace(c.Label)
		if c.Label == "" {
			c.Label = def
		}
		if utf8.RuneCountInString(c.Label) > 40 {
			return nil, shared.BadRequest("Judul kolom maksimal 40 karakter.")
		}
		out = append(out, c)
	}
	for _, c := range out {
		if c.Key == "description" && c.Visible {
			return out, nil
		}
	}
	return nil, shared.BadRequest("Kolom uraian wajib ditampilkan.")
}

// SaveTemplate membuat (id kosong) atau mengubah template. HTML disanitasi sebelum disimpan.
func (s *Service) SaveTemplate(ctx context.Context, actor *auth.Actor, id string, in PrintTemplateInput, meta system.AuditMeta) (*PrintTemplate, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 100 {
		return nil, shared.BadRequest("Nama template wajib diisi (maksimal 100 karakter).")
	}
	if len(in.HeaderHTML) > maxHeaderBytes || utf8.RuneCountInString(in.FooterNotes) > maxFooterRunes {
		return nil, shared.BadRequest(fmt.Sprintf("Kop maksimal %d byte dan catatan maksimal %d karakter.", maxHeaderBytes, maxFooterRunes))
	}
	in.Signers = strings.TrimSpace(strings.ReplaceAll(in.Signers, "\r", ""))
	if len(printtpl.ParseSigners(in.Signers)) > 4 || utf8.RuneCountInString(in.Signers) > 400 {
		return nil, shared.BadRequest("Tanda tangan maksimal 4 baris dan 400 karakter.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var before *PrintTemplate
	if id != "" {
		before, err = scanTemplate(tx.QueryRow(ctx, `SELECT `+templateCols+` FROM print_template WHERE id = $1 FOR UPDATE`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Template cetak tidak ditemukan.")
		}
		if err != nil {
			return nil, shared.Internal("Gagal membaca template cetak.", err)
		}
		if in.DocType != "" && in.DocType != before.DocType {
			return nil, shared.BadRequest("Jenis dokumen template tidak dapat diubah.")
		}
		in.DocType = before.DocType
	}
	if !printDocTypes[in.DocType] {
		return nil, shared.BadRequest("Jenis dokumen tidak mendukung template cetak.")
	}
	columns, err := normalizeColumns(in.ColumnsJSON)
	if err != nil {
		return nil, err
	}
	cols, _ := json.Marshal(columns)
	header := printtpl.Sanitize(in.HeaderHTML)
	active := in.Active == nil || *in.Active
	if in.Active == nil && before != nil {
		active = before.Active
	}
	// Serialkan pergantian template bawaan per jenis dokumen.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('print_template:' || $1))`, in.DocType); err != nil {
		return nil, shared.Internal("Gagal mengunci template.", err)
	}
	action := "print_template_update"
	if id == "" {
		action = "print_template_create"
		id = shared.NewID("ptpl")
		_, err = tx.Exec(ctx, `
			INSERT INTO print_template (id, doc_type, name, header_html, columns_json, footer_notes, is_default, active, created_by, signers)
			VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7, $8, $9, $10)`,
			id, in.DocType, in.Name, header, string(cols), in.FooterNotes, in.IsDefault, active, actor.ID, in.Signers)
	} else {
		_, err = tx.Exec(ctx, `
			UPDATE print_template SET name = $2, header_html = $3, columns_json = $4::jsonb, footer_notes = $5, is_default = $6, active = $7, signers = $8, updated_at = now()
			WHERE id = $1`, id, in.Name, header, string(cols), in.FooterNotes, in.IsDefault, active, in.Signers)
	}
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, shared.Conflict("Nama template sudah dipakai untuk jenis dokumen ini.")
		}
		return nil, shared.Internal("Gagal menyimpan template cetak.", err)
	}
	if in.IsDefault {
		if _, err := tx.Exec(ctx, `UPDATE print_template SET is_default = false, updated_at = now() WHERE doc_type = $1 AND id <> $2 AND is_default`, in.DocType, id); err != nil {
			return nil, shared.Internal("Gagal mengganti template bawaan.", err)
		}
	}
	after, err := scanTemplate(tx.QueryRow(ctx, `SELECT `+templateCols+` FROM print_template WHERE id = $1`, id))
	if err != nil {
		return nil, shared.Internal("Gagal membaca template cetak.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, action, "print_template", &id, nil, before, after, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan template cetak.", err)
	}
	return after, nil
}
