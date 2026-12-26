// Package f7payroll berisi payroll: komponen gaji, PPh 21, BPJS, THR, slip, kasbon, dan
// penyelesaian keluar (HR-07..HR-13, HR-15, HR-16).
//
// Data per orang hanya untuk hr_payroll:create/approve/post dan karyawan pemiliknya. Izin
// hr_payroll:view saja (Finance, Akuntan) hanya melihat total per run. Jurnal selalu agregat,
// dan audit log tidak memuat nilai gaji.
package f7payroll

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/f7hr"
	"sirkula/api/internal/purchasing"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

const (
	PermView    = "hr_payroll:view"
	PermCreate  = "hr_payroll:create"
	PermApprove = "hr_payroll:approve"
	PermPost    = "hr_payroll:post"
	PermCancel  = "hr_payroll:cancel"
	// Pembayaran uang keluar mengikuti hak F2.
	PermPay        = "invoices_payments:post"
	PermPayPrepare = "invoices_payments:create"
)

// Service menjalankan operasi payroll.
type Service struct {
	pool *pgxpool.Pool
	hr   *f7hr.Service
	pur  *purchasing.Service
}

// NewService membuat Service; hr dipakai membuka data terenkripsi, pur untuk alur pembayaran F2.
func NewService(pool *pgxpool.Pool, hr *f7hr.Service, pur *purchasing.Service) *Service {
	return &Service{pool: pool, hr: hr, pur: pur}
}

type querier = f7hr.Querier

// manage memeriksa hak melihat/mengelola data per orang.
func manage(actor *auth.Actor, branchID string, perms ...string) error {
	if len(perms) == 0 {
		perms = []string{PermCreate, PermApprove, PermPost}
	}
	return auth.AuthorizeAny(actor, perms, branchID)
}

func scope(actor *auth.Actor, branchID string, perms ...string) ([]string, error) {
	branchID = strings.TrimSpace(branchID)
	if err := manage(actor, branchID, perms...); err != nil {
		return nil, err
	}
	if branchID != "" {
		return []string{branchID}, nil
	}
	return append([]string{}, actor.BranchIDs...), nil
}

func (s *Service) inTx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return dbErr(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return dbErr(err)
	}
	return nil
}

// dbErr tidak meneruskan pesan database karena bisa memuat data gaji.
func dbErr(err error) error {
	if err == nil || shared.AsAppError(err) != nil {
		return err
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "23505":
			return shared.Conflict("Data yang sama sudah ada.")
		case "23503":
			return shared.BadRequest("Data rujukan tidak ditemukan.")
		case "23514":
			return shared.BadRequest("Data melanggar aturan.")
		case "22003", "22007", "22008", "22P02":
			return shared.BadRequest("Format data tidak valid.")
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return shared.NotFound("Data tidak ditemukan.")
	}
	return shared.Internal("Gagal memproses payroll.", err)
}

// audit mencatat aksi. after TIDAK boleh memuat nilai gaji, potongan, atau data pribadi.
func audit(ctx context.Context, tx pgx.Tx, actor *auth.Actor, action, entity, id, branchID string, after any, reason string, meta system.AuditMeta) error {
	var b *string
	if branchID != "" {
		b = &branchID
	}
	if err := system.WriteAuditTx(ctx, tx, actor, action, entity, &id, b, nil, after, reason, meta); err != nil {
		return shared.Internal("Gagal mencatat audit.", err)
	}
	return nil
}

func collect[T any](ctx context.Context, q querier, scan func(pgx.Rows, *T) error, sql string, args ...any) ([]T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, dbErr(err)
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var v T
		if err := scan(rows, &v); err != nil {
			return nil, dbErr(err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, dbErr(err)
	}
	return out, nil
}

const dateLayout = "2006-01-02"

func parseDate(raw, label string) (time.Time, error) {
	t, err := time.Parse(dateLayout, strings.TrimSpace(raw))
	if err != nil {
		return t, shared.BadRequest(label + " wajib berformat YYYY-MM-DD.")
	}
	return t, nil
}

// parsePeriod membaca masa YYYY-MM dan mengembalikan tanggal awal dan akhirnya.
func parsePeriod(raw string) (time.Time, time.Time, error) {
	t, err := time.Parse("2006-01", strings.TrimSpace(raw))
	if err != nil {
		return t, t, shared.BadRequest("Periode harus berformat YYYY-MM.")
	}
	return t, t.AddDate(0, 1, -1), nil
}

func iso(t time.Time) string { return t.Format(dateLayout) }

func today() time.Time {
	t, _ := time.Parse(dateLayout, shared.TodayDate(shared.DefaultTimezone))
	return t
}

// money membaca nominal masukan; nol diperbolehkan, negatif tidak.
func money(raw, label string) (decimal.Decimal, error) {
	d, err := shared.ParseMoney(raw)
	if err != nil || d.IsNegative() {
		return decimal.Zero, shared.BadRequest(label + " harus berupa angka tidak negatif (maks. 2 desimal).")
	}
	return d, nil
}

// dec hanya untuk teks numeric yang berasal dari database.
func dec(s string) decimal.Decimal {
	d, _ := decimal.NewFromString(s)
	return d
}

func fm(d decimal.Decimal) string { return shared.FormatMoney(d) }
