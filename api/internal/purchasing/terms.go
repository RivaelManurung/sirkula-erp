package purchasing

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

type TermsTemplate struct {
	ID        string    `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Content   string    `json:"content"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type TermsTemplateInput struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Active  *bool  `json:"active"`
}

func (s *Service) ListTermsTemplates(ctx context.Context, actor *auth.Actor) ([]TermsTemplate, error) {
	if err := auth.Authorize(actor, "documents:view", ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT id, code, name, content, active, created_at, updated_at FROM terms_template ORDER BY code`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca template syarat.", err)
	}
	defer rows.Close()
	out := []TermsTemplate{}
	for rows.Next() {
		var t TermsTemplate
		if err := rows.Scan(&t.ID, &t.Code, &t.Name, &t.Content, &t.Active, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai template syarat.", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Service) CreateTermsTemplate(ctx context.Context, actor *auth.Actor, in TermsTemplateInput, meta system.AuditMeta) (*TermsTemplate, error) {
	if err := auth.Authorize(actor, "documents:create", ""); err != nil {
		return nil, err
	}
	code, name, content := strings.TrimSpace(in.Code), strings.TrimSpace(in.Name), strings.TrimSpace(in.Content)
	if code == "" || name == "" || content == "" {
		return nil, shared.BadRequest("Kode, nama, dan isi template wajib diisi.")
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
	id := shared.NewID("tt")
	if _, err := tx.Exec(ctx, `INSERT INTO terms_template (id, code, name, content, active) VALUES ($1, $2, $3, $4, $5)`, id, code, name, content, active); err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode template syarat sudah digunakan.")
		}
		return nil, shared.Internal("Gagal menyimpan template syarat.", err)
	}
	var t TermsTemplate
	if err := tx.QueryRow(ctx, `SELECT id, code, name, content, active, created_at, updated_at FROM terms_template WHERE id = $1`, id).
		Scan(&t.ID, &t.Code, &t.Name, &t.Content, &t.Active, &t.CreatedAt, &t.UpdatedAt); err != nil {
		return nil, shared.Internal("Gagal membaca template syarat.", err)
	}
	if err := writeDocAuditTx(ctx, tx, actor, "terms_template_create", "terms_template", t.ID, "", nil, t, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit template syarat.", err)
	}
	return &t, nil
}

func (s *Service) UpdateTermsTemplate(ctx context.Context, actor *auth.Actor, id string, in TermsTemplateInput, meta system.AuditMeta) (*TermsTemplate, error) {
	if err := auth.Authorize(actor, "documents:create", ""); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var before TermsTemplate
	err = tx.QueryRow(ctx, `SELECT id, code, name, content, active, created_at, updated_at FROM terms_template WHERE id = $1 FOR UPDATE`, id).
		Scan(&before.ID, &before.Code, &before.Name, &before.Content, &before.Active, &before.CreatedAt, &before.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Template syarat tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal mengunci template syarat.", err)
	}
	after := before
	if strings.TrimSpace(in.Code) != "" {
		after.Code = strings.TrimSpace(in.Code)
	}
	if strings.TrimSpace(in.Name) != "" {
		after.Name = strings.TrimSpace(in.Name)
	}
	if strings.TrimSpace(in.Content) != "" {
		after.Content = strings.TrimSpace(in.Content)
	}
	if in.Active != nil {
		after.Active = *in.Active
	}
	if _, err := tx.Exec(ctx, `UPDATE terms_template SET code = $2, name = $3, content = $4, active = $5, updated_at = now() WHERE id = $1`,
		id, after.Code, after.Name, after.Content, after.Active); err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode template syarat sudah digunakan.")
		}
		return nil, shared.Internal("Gagal memperbarui template syarat.", err)
	}
	if err := tx.QueryRow(ctx, `SELECT id, code, name, content, active, created_at, updated_at FROM terms_template WHERE id = $1`, id).
		Scan(&after.ID, &after.Code, &after.Name, &after.Content, &after.Active, &after.CreatedAt, &after.UpdatedAt); err != nil {
		return nil, shared.Internal("Gagal membaca template syarat.", err)
	}
	if err := writeDocAuditTx(ctx, tx, actor, "terms_template_update", "terms_template", after.ID, "", before, after, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit template syarat.", err)
	}
	return &after, nil
}

// resolveTermsTx snapshots the template content into the document (DOC-09).
func resolveTermsTx(ctx context.Context, tx pgx.Tx, templateID string) (string, string, error) {
	templateID = strings.TrimSpace(templateID)
	if templateID == "" {
		return "", "", nil
	}
	var content string
	err := tx.QueryRow(ctx, `SELECT content FROM terms_template WHERE id = $1 AND active = true`, templateID).Scan(&content)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", shared.BadRequest("Template syarat tidak ditemukan atau tidak aktif.")
	}
	if err != nil {
		return "", "", shared.Internal("Gagal membaca template syarat.", err)
	}
	return templateID, content, nil
}
