package master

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

// FiscalYear represents an accounting fiscal year (MD-13).
type FiscalYear struct {
	ID        string    `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	StartDate string    `json:"startDate"`
	EndDate   string    `json:"endDate"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type CreateFiscalYearInput struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
}

type UpdateFiscalYearInput struct {
	Name   *string `json:"name"`
	Status *string `json:"status"`
	Reason string  `json:"reason"`
}

func (s *Service) ListFiscalYears(ctx context.Context, actor *auth.Actor) ([]FiscalYear, error) {
	if err := auth.AuthorizeAny(actor, []string{"accounting:view", "admin_settings:view", "documents:view"}, ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, code, name, start_date::text, end_date::text, status, created_at, updated_at
		FROM fiscal_year
		ORDER BY start_date DESC
	`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca tahun fiskal.", err)
	}
	defer rows.Close()

	out := []FiscalYear{}
	for rows.Next() {
		var fy FiscalYear
		if err := rows.Scan(&fy.ID, &fy.Code, &fy.Name, &fy.StartDate, &fy.EndDate, &fy.Status, &fy.CreatedAt, &fy.UpdatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai tahun fiskal.", err)
		}
		out = append(out, fy)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca daftar tahun fiskal.", err)
	}
	return out, nil
}

func (s *Service) CreateFiscalYear(ctx context.Context, actor *auth.Actor, in CreateFiscalYearInput, meta system.AuditMeta) (*FiscalYear, error) {
	if err := auth.Authorize(actor, "accounting:create", ""); err != nil {
		return nil, err
	}
	code := strings.TrimSpace(in.Code)
	name := strings.TrimSpace(in.Name)
	if code == "" || name == "" {
		return nil, shared.BadRequest("Kode dan nama tahun fiskal wajib diisi.")
	}
	startT, err := parseISODate(in.StartDate, "tanggal mulai")
	if err != nil {
		return nil, err
	}
	endT, err := parseISODate(in.EndDate, "tanggal akhir")
	if err != nil {
		return nil, err
	}
	if endT.Before(startT) {
		return nil, shared.BadRequest("Tanggal akhir tidak boleh sebelum tanggal mulai.")
	}
	startDate := startT.Format("2006-01-02")
	endDate := endT.Format("2006-01-02")

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	id := shared.NewID("fy")
	var fy FiscalYear
	err = tx.QueryRow(ctx, `
		INSERT INTO fiscal_year (id, code, name, start_date, end_date, status)
		VALUES ($1, $2, $3, $4::date, $5::date, 'open')
		RETURNING id, code, name, start_date::text, end_date::text, status, created_at, updated_at
	`, id, code, name, startDate, endDate).Scan(
		&fy.ID, &fy.Code, &fy.Name, &fy.StartDate, &fy.EndDate, &fy.Status, &fy.CreatedAt, &fy.UpdatedAt,
	)
	if err != nil {
		if isExclusionViolation(err) {
			return nil, shared.Conflict("Rentang tanggal tahun fiskal bertabrakan dengan tahun fiskal lain.")
		}
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode tahun fiskal sudah digunakan.")
		}
		return nil, shared.Internal("Gagal membuat tahun fiskal.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "fiscal_year_create", "fiscal_year", &fy.ID, nil, nil, fy, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log tahun fiskal.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan tahun fiskal.", err)
	}
	return &fy, nil
}

func (s *Service) UpdateFiscalYear(ctx context.Context, actor *auth.Actor, id string, in UpdateFiscalYearInput, meta system.AuditMeta) (*FiscalYear, error) {
	if err := auth.Authorize(actor, "accounting:create", ""); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, shared.BadRequest("ID tahun fiskal wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var before FiscalYear
	err = tx.QueryRow(ctx, `
		SELECT id, code, name, start_date::text, end_date::text, status, created_at, updated_at
		FROM fiscal_year
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(
		&before.ID, &before.Code, &before.Name, &before.StartDate, &before.EndDate, &before.Status, &before.CreatedAt, &before.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Tahun fiskal tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca tahun fiskal.", err)
	}

	name := before.Name
	if in.Name != nil {
		v := strings.TrimSpace(*in.Name)
		if v == "" {
			return nil, shared.BadRequest("Nama tahun fiskal tidak boleh kosong.")
		}
		name = v
	}

	status := before.Status
	if in.Status != nil {
		v := strings.TrimSpace(*in.Status)
		if v != "open" && v != "closed" {
			return nil, shared.BadRequest("Status tahun fiskal harus 'open' atau 'closed'.")
		}
		status = v
	}

	var after FiscalYear
	err = tx.QueryRow(ctx, `
		UPDATE fiscal_year
		SET name = $2, status = $3, updated_at = now()
		WHERE id = $1
		RETURNING id, code, name, start_date::text, end_date::text, status, created_at, updated_at
	`, id, name, status).Scan(
		&after.ID, &after.Code, &after.Name, &after.StartDate, &after.EndDate, &after.Status, &after.CreatedAt, &after.UpdatedAt,
	)
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui tahun fiskal.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "fiscal_year_update", "fiscal_year", &after.ID, nil, before, after, strings.TrimSpace(in.Reason), meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log tahun fiskal.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan tahun fiskal.", err)
	}
	return &after, nil
}
