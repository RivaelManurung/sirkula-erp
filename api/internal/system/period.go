package system

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

func isExclusionViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23P01"
}

type AccountingPeriod struct {
	ID           string     `json:"id"`
	Code         string     `json:"code"`
	Name         string     `json:"name"`
	StartDate    string     `json:"startDate"`
	EndDate      string     `json:"endDate"`
	Status       string     `json:"status"`
	LockedAt     *time.Time `json:"lockedAt"`
	LockedBy     *string    `json:"lockedBy"`
	ReopenedAt   *time.Time `json:"reopenedAt"`
	ReopenedBy   *string    `json:"reopenedBy"`
	ReopenReason *string    `json:"reopenReason"`
}

func (s *Service) ListPeriods(ctx context.Context, actor *auth.Actor) ([]AccountingPeriod, error) {
	if err := auth.AuthorizeAny(actor, []string{"accounting:view", "documents:view", "admin_settings:view"}, ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, code, name, start_date::text, end_date::text, status, locked_at, locked_by, reopened_at, reopened_by, reopen_reason
		FROM accounting_period
		ORDER BY start_date DESC
	`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca periode akuntansi.", err)
	}
	defer rows.Close()

	out := []AccountingPeriod{}
	for rows.Next() {
		var p AccountingPeriod
		if err := rows.Scan(&p.ID, &p.Code, &p.Name, &p.StartDate, &p.EndDate, &p.Status, &p.LockedAt, &p.LockedBy, &p.ReopenedAt, &p.ReopenedBy, &p.ReopenReason); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

type CreatePeriodInput struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
}

func (s *Service) CreatePeriod(ctx context.Context, actor *auth.Actor, in CreatePeriodInput, meta AuditMeta) (*AccountingPeriod, error) {
	if err := auth.Authorize(actor, "accounting:create", ""); err != nil {
		return nil, err
	}
	in.Code = strings.TrimSpace(in.Code)
	in.Name = strings.TrimSpace(in.Name)
	in.StartDate = strings.TrimSpace(in.StartDate)
	in.EndDate = strings.TrimSpace(in.EndDate)
	if in.Code == "" || in.Name == "" || in.StartDate == "" || in.EndDate == "" {
		return nil, shared.BadRequest("Kode, nama, tanggal mulai, dan tanggal akhir wajib diisi.")
	}
	if in.EndDate < in.StartDate {
		return nil, shared.BadRequest("Tanggal akhir tidak boleh sebelum tanggal mulai.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var overlapCode string
	err = tx.QueryRow(ctx, `
		SELECT code FROM accounting_period
		WHERE start_date <= $2::date AND end_date >= $1::date
		LIMIT 1
	`, in.StartDate, in.EndDate).Scan(&overlapCode)
	if err == nil {
		return nil, shared.Conflict("Periode bertabrakan dengan periode lain (" + overlapCode + ").")
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.Internal("Gagal memeriksa tumpang tindih periode.", err)
	}

	id := shared.NewID("period")
	var p AccountingPeriod
	err = tx.QueryRow(ctx, `
		INSERT INTO accounting_period (id, code, name, start_date, end_date, status)
		VALUES ($1, $2, $3, $4::date, $5::date, 'open')
		RETURNING id, code, name, start_date::text, end_date::text, status, locked_at, locked_by, reopened_at, reopened_by, reopen_reason
	`, id, in.Code, in.Name, in.StartDate, in.EndDate).Scan(
		&p.ID, &p.Code, &p.Name, &p.StartDate, &p.EndDate, &p.Status, &p.LockedAt, &p.LockedBy, &p.ReopenedAt, &p.ReopenedBy, &p.ReopenReason,
	)
	if err != nil {
		if isExclusionViolation(err) {
			return nil, shared.Conflict("Periode bertabrakan dengan periode lain.")
		}
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode periode sudah ada.")
		}
		return nil, shared.Internal("Gagal membuat periode.", err)
	}

	if err := WriteAuditTx(ctx, tx, actor, "period_create", "accounting_period", &p.ID, nil, nil, p, "Buat periode baru", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit periode.", err)
	}
	return &p, nil
}

func (s *Service) LockPeriod(ctx context.Context, actor *auth.Actor, periodID, reason string, meta AuditMeta) (*AccountingPeriod, error) {
	if err := auth.Authorize(actor, "accounting:post", ""); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var prevStatus string
	err = tx.QueryRow(ctx, `SELECT status FROM accounting_period WHERE id = $1 FOR UPDATE`, periodID).Scan(&prevStatus)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Periode tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca periode.", err)
	}
	if prevStatus == "locked" {
		return nil, shared.Conflict("Periode sudah terkunci.")
	}

	var p AccountingPeriod
	err = tx.QueryRow(ctx, `
		UPDATE accounting_period
		SET status = 'locked', locked_at = now(), locked_by = $2, updated_at = now()
		WHERE id = $1
		RETURNING id, code, name, start_date::text, end_date::text, status, locked_at, locked_by, reopened_at, reopened_by, reopen_reason
	`, periodID, actor.ID).Scan(
		&p.ID, &p.Code, &p.Name, &p.StartDate, &p.EndDate, &p.Status, &p.LockedAt, &p.LockedBy, &p.ReopenedAt, &p.ReopenedBy, &p.ReopenReason,
	)
	if err != nil {
		return nil, shared.Internal("Gagal mengunci periode.", err)
	}
	if reason == "" {
		reason = "Kunci periode akuntansi"
	}
	if err := WriteAuditTx(ctx, tx, actor, "period_lock", "accounting_period", &p.ID, nil, map[string]any{"status": prevStatus}, p, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit kunci periode.", err)
	}
	return &p, nil
}

func (s *Service) ReopenPeriod(ctx context.Context, actor *auth.Actor, periodID, reason string, meta AuditMeta) (*AccountingPeriod, error) {
	if err := auth.Authorize(actor, "accounting:cancel", ""); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan wajib diisi untuk membuka kembali periode yang terkunci.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var prevStatus string
	err = tx.QueryRow(ctx, `SELECT status FROM accounting_period WHERE id = $1 FOR UPDATE`, periodID).Scan(&prevStatus)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Periode tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca periode.", err)
	}
	if prevStatus == "open" {
		return nil, shared.Conflict("Periode sudah dalam keadaan terbuka.")
	}

	var p AccountingPeriod
	err = tx.QueryRow(ctx, `
		UPDATE accounting_period
		SET status = 'open', reopened_at = now(), reopened_by = $2, reopen_reason = $3, updated_at = now()
		WHERE id = $1
		RETURNING id, code, name, start_date::text, end_date::text, status, locked_at, locked_by, reopened_at, reopened_by, reopen_reason
	`, periodID, actor.ID, reason).Scan(
		&p.ID, &p.Code, &p.Name, &p.StartDate, &p.EndDate, &p.Status, &p.LockedAt, &p.LockedBy, &p.ReopenedAt, &p.ReopenedBy, &p.ReopenReason,
	)
	if err != nil {
		return nil, shared.Internal("Gagal membuka kembali periode.", err)
	}
	if err := WriteAuditTx(ctx, tx, actor, "period_reopen", "accounting_period", &p.ID, nil, map[string]any{"status": prevStatus}, p, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit buka kembali periode.", err)
	}
	return &p, nil
}

// RequireOpenPeriodTx finds the period covering postingDate and ensures it is open (BR-09, INV-T09).
func RequireOpenPeriodTx(ctx context.Context, tx pgx.Tx, postingDate string) (string, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, code, status
		FROM accounting_period
		WHERE start_date <= $1::date AND end_date >= $1::date
		ORDER BY start_date ASC, id ASC
		LIMIT 2
		FOR SHARE
	`, postingDate)
	if err != nil {
		return "", shared.Internal("Gagal memeriksa periode akuntansi.", err)
	}
	defer rows.Close()

	type match struct {
		id     string
		code   string
		status string
	}
	var matches []match
	for rows.Next() {
		var m match
		if err := rows.Scan(&m.id, &m.code, &m.status); err != nil {
			return "", shared.Internal("Gagal membaca periode akuntansi.", err)
		}
		matches = append(matches, m)
	}
	if err := rows.Err(); err != nil {
		return "", shared.Internal("Gagal membaca periode akuntansi.", err)
	}
	if len(matches) == 0 {
		return "", shared.PeriodLocked("Tidak ada periode akuntansi untuk tanggal posting " + postingDate + ".")
	}
	if len(matches) > 1 {
		return "", shared.Conflict("Ditemukan lebih dari satu periode akuntansi untuk tanggal posting " + postingDate + ".")
	}
	if matches[0].status != "open" {
		return "", shared.PeriodLocked("Periode " + matches[0].code + " sudah terkunci; posting atau pembatalan ditolak.")
	}
	return matches[0].id, nil
}
