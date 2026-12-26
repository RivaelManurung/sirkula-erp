// Package f6finance berisi keuangan lanjutan F6: jurnal berulang (FIN-15), pendapatan/beban
// ditangguhkan (FIN-27), anggaran (FIN-16), penghapusan piutang (FIN-19), giro mundur (FIN-20),
// proyeksi kas (FIN-21), kurs (FIN-17), dan revaluasi (FIN-18).
package f6finance

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Service menjalankan logika domain keuangan F6.
type Service struct {
	pool *pgxpool.Pool
}

// NewService membuat Service.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

var viewAccounting = []string{"accounting:view", "financial_reports:view"}

// where menyusun klausa WHERE berparameter.
type where struct {
	parts []string
	args  []any
}

// add menambah syarat; setiap "?" diganti nomor parameter yang sama.
func (w *where) add(cond string, v any) {
	w.args = append(w.args, v)
	w.parts = append(w.parts, strings.ReplaceAll(cond, "?", fmt.Sprintf("$%d", len(w.args))))
}

func (w *where) eq(col, v string) {
	if v = strings.TrimSpace(v); v != "" {
		w.add(col+" = ?", v)
	}
}

func (w *where) sql() string {
	if len(w.parts) == 0 {
		return ""
	}
	return " WHERE " + strings.Join(w.parts, " AND ")
}

func collect[T any](ctx context.Context, q querier, scan func(pgx.Row) (*T, error), sql string, args ...any) ([]T, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca data.", err)
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, shared.Internal("Gagal membaca data.", err)
		}
		out = append(out, *v)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca data.", err)
	}
	return out, nil
}

func one[T any](ctx context.Context, q querier, scan func(pgx.Row) (*T, error), notFound, sql string, args ...any) (*T, error) {
	v, err := scan(q.QueryRow(ctx, sql, args...))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound(notFound)
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca data.", err)
	}
	return v, nil
}

func (s *Service) inTx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return nil
}

func audit(ctx context.Context, tx pgx.Tx, actor *auth.Actor, action, entity, id string, branchID *string, before, after any, reason string, meta system.AuditMeta) error {
	if err := system.WriteAuditTx(ctx, tx, actor, action, entity, &id, branchID, before, after, reason, meta); err != nil {
		return shared.Internal("Gagal mencatat audit.", err)
	}
	return nil
}

func emptyToNil(s string) *string {
	if s = strings.TrimSpace(s); s != "" {
		return &s
	}
	return nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

func writeError(err error, dup, fallback string) error {
	switch {
	case isUniqueViolation(err):
		return shared.Conflict(dup)
	case isForeignKeyViolation(err):
		return shared.BadRequest("Data yang dirujuk tidak ditemukan.")
	}
	return shared.Internal(fallback, err)
}

func validDate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// periodBounds mengembalikan tanggal awal dan akhir periode YYYY-MM.
func periodBounds(period string) (string, string, error) {
	t, err := time.Parse("2006-01", strings.TrimSpace(period))
	if err != nil {
		return "", "", shared.BadRequest("Periode harus berformat YYYY-MM.")
	}
	return t.Format("2006-01-02"), t.AddDate(0, 1, -1).Format("2006-01-02"), nil
}

// positiveMoney membaca nominal desimal (maks. 2 desimal) yang harus lebih dari 0.
func positiveMoney(raw, label string) (decimal.Decimal, error) {
	d, err := shared.ParseMoney(raw)
	if err != nil || !d.IsPositive() {
		return decimal.Zero, shared.BadRequest(label + " harus berupa angka lebih dari 0 (maks. 2 desimal).")
	}
	return d, nil
}

func dec(s string) decimal.Decimal {
	d, _ := decimal.NewFromString(s) // hanya untuk teks numeric dari database
	return d
}

type accountInfo struct {
	Code, Name, RootType, AccountType string
}

// postableAccount memastikan akun ada, aktif, bukan induk, dan tidak dibekukan.
func postableAccount(ctx context.Context, q querier, id, label string) (accountInfo, error) {
	var a accountInfo
	var group, active, frozen bool
	err := q.QueryRow(ctx, `SELECT code, name, root_type, account_type, is_group, active, frozen FROM account WHERE id = $1`,
		strings.TrimSpace(id)).Scan(&a.Code, &a.Name, &a.RootType, &a.AccountType, &group, &active, &frozen)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, shared.BadRequest(label + " tidak ditemukan.")
	}
	if err != nil {
		return a, shared.Internal("Gagal membaca akun.", err)
	}
	if group || !active || frozen {
		return a, shared.BadRequest(fmt.Sprintf("%s %s tidak dapat diposting (induk, nonaktif, atau beku).", label, a.Code))
	}
	return a, nil
}

// manualAccount menolak akun kontrol karena draft jurnalnya tidak akan bisa diposting (AC-38).
func manualAccount(ctx context.Context, q querier, id, label string) error {
	a, err := postableAccount(ctx, q, id, label)
	if err != nil {
		return err
	}
	if accounting.IsControlAccountType(a.AccountType) {
		return shared.BadRequest(fmt.Sprintf("%s %s adalah akun kontrol dan tidak boleh dijurnal manual.", label, a.Code))
	}
	return nil
}

func mappedAccount(ctx context.Context, q querier, scopeKey, mappingKey string) string {
	var id string
	_ = q.QueryRow(ctx, `SELECT account_id FROM account_mapping WHERE scope_type = 'transaction' AND scope_key = $1 AND mapping_key = $2`,
		scopeKey, mappingKey).Scan(&id)
	return id
}

// createDraftTx menyimpan jurnal draft; ledger baru terisi saat pengguna mempostingnya di Jurnal Umum.
func createDraftTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, branchID, date, memo string, lines []accounting.JournalLineInput, meta system.AuditMeta) (string, error) {
	id := shared.NewID("jrd")
	if _, err := tx.Exec(ctx, `
		INSERT INTO journal_draft (id, branch_id, doc_date, posting_date, status, version, memo, created_by)
		VALUES ($1, $2, $3::date, $3::date, 'draft', 1, $4, $5)
	`, id, branchID, date, memo, actor.ID); err != nil {
		return "", shared.Internal("Gagal membuat draft jurnal.", err)
	}
	for i, l := range lines {
		if _, err := tx.Exec(ctx, `
			INSERT INTO journal_draft_line (id, draft_id, line_no, account_id, branch_id, party_id, department_id, project_id, debit, credit, memo)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::numeric, $10::numeric, $11)
		`, shared.NewID("jrl"), id, i+1, l.AccountID, l.BranchID, emptyToNil(l.PartyID), emptyToNil(l.DepartmentID),
			emptyToNil(l.ProjectID), shared.FormatMoney(l.Debit), shared.FormatMoney(l.Credit), emptyToNil(l.Memo)); err != nil {
			return "", shared.Internal("Gagal menyimpan baris draft jurnal.", err)
		}
	}
	return id, audit(ctx, tx, actor, "journal_draft_create", "journal_draft", id, &branchID, nil,
		map[string]any{"memo": memo, "postingDate": date, "lines": lines}, memo, meta)
}

// requireAllBranches dipakai untuk data yang berlaku lintas cabang.
func (s *Service) requireAllBranches(ctx context.Context, actor *auth.Actor) error {
	var missing int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM branch WHERE active AND NOT (id = ANY($1))`, actor.BranchIDs).Scan(&missing); err != nil {
		return shared.Internal("Gagal memeriksa cabang.", err)
	}
	if missing > 0 {
		return shared.Forbidden("Data semua cabang hanya boleh diubah pengguna dengan akses ke semua cabang.")
	}
	return nil
}
