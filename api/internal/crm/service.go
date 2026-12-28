// Package f7crm berisi lead (CRM-01), pipeline peluang (CRM-02), aktivitas (CRM-03),
// riwayat 360 (CRM-04), konversi (CRM-05), target dan komisi (CRM-07), dan forecast (CRM-08).
// Paket ini tidak menulis ledger.
package crm

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/master"
	"sirkula/api/internal/sales"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Service menjalankan operasi CRM.
type Service struct {
	pool    *pgxpool.Pool
	parties *master.Service
	sales   *sales.Service
}

// NewService membuat Service di atas layanan master dan penjualan yang sudah ada.
func NewService(pool *pgxpool.Pool, parties *master.Service, salesSvc *sales.Service) *Service {
	return &Service{pool: pool, parties: parties, sales: salesSvc}
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// ownerScoped mengikuti aturan paket sales: peran "sales" saja hanya melihat miliknya.
func ownerScoped(actor *auth.Actor) bool {
	scoped := false
	for _, r := range actor.Roles {
		switch r.Code {
		case "admin_sistem", "pemilik", "manajer_penjualan", "finance", "akuntan", "auditor":
			return false
		case "sales":
			scoped = true
		}
	}
	return scoped
}

func need(actor *auth.Actor, perms ...string) error {
	if actor == nil {
		return shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	for _, p := range perms {
		if !actor.HasPermission(p) {
			return shared.Forbidden("Anda tidak memiliki izin " + p + ".")
		}
	}
	return nil
}

// ownerScopedFor checks role-based owner scoping plus per-branch ownOnly constraints on sales_orders:view.
func ownerScopedFor(actor *auth.Actor, branchID string) bool {
	if ownerScoped(actor) {
		return true
	}
	return actor.RequiresOwnerScope("sales_orders:view") && !slices.Contains(actor.OtherOwnerBranchIDs("sales_orders:view"), branchID)
}

// access memeriksa cabang (termasuk batasan branchIds pada sales_orders:view) dan kepemilikan satu catatan.
func access(actor *auth.Actor, branchID, ownerID string) error {
	if !actor.HasBranchFor("sales_orders:view", branchID) {
		return shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	if ownerScopedFor(actor, branchID) && ownerID != actor.ID {
		return shared.Forbidden("Data ini milik sales lain.")
	}
	return nil
}

// filter menyusun WHERE berparameter.
type filter struct {
	where []string
	args  []any
}

func (f *filter) add(cond string, v any) {
	f.args = append(f.args, v)
	f.where = append(f.where, strings.ReplaceAll(cond, "?", fmt.Sprintf("$%d", len(f.args))))
}

func (f *filter) sql() string {
	if len(f.where) == 0 {
		return "true"
	}
	return strings.Join(f.where, " AND ")
}

func (f *filter) addOwnerScope(actor *auth.Actor, branchCol, ownerCol string) {
	other := actor.OtherOwnerBranchIDs("sales_orders:view")
	if len(other) == 0 {
		f.add(ownerCol+" = ?", actor.ID)
		return
	}
	f.args = append(f.args, actor.ID, other)
	f.where = append(f.where, fmt.Sprintf("(%s = $%d OR %s = ANY($%d))", ownerCol, len(f.args)-1, branchCol, len(f.args)))
}

// scope membatasi ke cabang actor (menghormati batasan branchIds dan ownOnly pada sales_orders:view). ownerCol boleh kosong.
func scope(actor *auth.Actor, branchID, branchCol, ownerCol string) (*filter, error) {
	f := &filter{}
	if branchID != "" {
		if !actor.HasBranchFor("sales_orders:view", branchID) {
			return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
		}
		f.add(branchCol+" = ?", branchID)
	} else {
		f.add(branchCol+" = ANY(?)", actor.AllowedBranchIDs("sales_orders:view"))
	}
	if ownerCol != "" {
		if ownerScoped(actor) {
			f.add(ownerCol+" = ?", actor.ID)
		} else if actor.RequiresOwnerScope("sales_orders:view") {
			f.addOwnerScope(actor, branchCol, ownerCol)
		}
	}
	return f, nil
}

// resolveOwner memastikan pemilik adalah pengguna aktif yang punya akses ke cabang.
func resolveOwner(ctx context.Context, q querier, actor *auth.Actor, ownerID, branchID string) (string, error) {
	ownerID = strings.TrimSpace(ownerID)
	if ownerID == "" || ownerID == actor.ID {
		return actor.ID, nil
	}
	if ownerScopedFor(actor, branchID) {
		return "", shared.Forbidden("Anda hanya dapat memakai nama sendiri sebagai pemilik.")
	}
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app_user u JOIN user_branch b ON b.user_id = u.id
		WHERE u.id = $1 AND u.active AND b.branch_id = $2)`, ownerID, branchID).Scan(&ok); err != nil {
		return "", shared.Internal("Gagal memeriksa pemilik.", err)
	}
	if !ok {
		return "", shared.BadRequest("Pemilik tidak aktif atau tidak punya akses ke cabang ini.")
	}
	return ownerID, nil
}

// Owner adalah pilihan pemilik/sales.
type Owner struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ListOwners mengembalikan pengguna cabang yang boleh membuat penawaran.
func (s *Service) ListOwners(ctx context.Context, actor *auth.Actor, branchID string) ([]Owner, error) {
	if err := need(actor, "sales_orders:view"); err != nil {
		return nil, err
	}
	f, err := scope(actor, branchID, "ub.branch_id", "u.id")
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT u.id, u.name FROM app_user u
		JOIN user_branch ub ON ub.user_id = u.id
		WHERE u.active AND EXISTS (SELECT 1 FROM user_role ur JOIN role_permission rp ON rp.role_id = ur.role_id
			WHERE ur.user_id = u.id AND rp.resource = 'sales_orders' AND rp.action = 'create')
		AND `+f.sql()+` ORDER BY u.name`, f.args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar sales.", err)
	}
	return collect(rows, func(r pgx.Rows, o *Owner) error { return r.Scan(&o.ID, &o.Name) })
}

func collect[T any](rows pgx.Rows, scan func(pgx.Rows, *T) error) ([]T, error) {
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var v T
		if err := scan(rows, &v); err != nil {
			return nil, shared.Internal("Gagal membaca data CRM.", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca data CRM.", err)
	}
	return out, nil
}

func dec(s string) decimal.Decimal {
	d, _ := decimal.NewFromString(s)
	return d
}

func money(raw, label string) (decimal.Decimal, error) {
	if strings.TrimSpace(raw) == "" {
		return decimal.Zero, nil
	}
	d, err := shared.ParseMoney(raw)
	if err != nil || d.IsNegative() || len(d.Truncate(0).String()) > 18 || !d.Equal(d.Round(2)) {
		return decimal.Zero, shared.BadRequest(label + " harus angka desimal tidak negatif, paling banyak 2 angka di belakang koma.")
	}
	return d, nil
}

func percent(raw, label string) (decimal.Decimal, error) {
	d, err := decimal.NewFromString(strings.TrimSpace(raw))
	if err != nil || d.IsNegative() || d.GreaterThan(decimal.NewFromInt(100)) || !d.Equal(d.Round(2)) {
		return decimal.Zero, shared.BadRequest(label + " harus 0 sampai 100, paling banyak 2 angka di belakang koma.")
	}
	return d, nil
}

// optDate mengembalikan nil untuk tanggal kosong.
func optDate(raw, label string) (*string, error) {
	t := strings.TrimSpace(raw)
	if t == "" {
		return nil, nil
	}
	if _, err := time.Parse("2006-01-02", t); err != nil {
		return nil, shared.BadRequest(label + " harus berformat YYYY-MM-DD.")
	}
	return &t, nil
}

func nilIfEmpty(s string) *string {
	if t := strings.TrimSpace(s); t != "" {
		return &t
	}
	return nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func versionOK(got, want int) error {
	if got != want {
		return shared.Conflict("Data sudah diubah pengguna lain; muat ulang.")
	}
	return nil
}

func audit(ctx context.Context, tx pgx.Tx, actor *auth.Actor, action, entity, id, branchID string, before, after any, meta system.AuditMeta) error {
	var branch *string
	if branchID != "" {
		branch = &branchID
	}
	if err := system.WriteAuditTx(ctx, tx, actor, action, entity, &id, branch, before, after, "", meta); err != nil {
		return shared.Internal("Gagal mencatat audit.", err)
	}
	return nil
}

func (s *Service) tx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("Gagal membuka transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return shared.Internal("Gagal menyimpan perubahan.", err)
	}
	return nil
}

// loadErr membedakan data tidak ada dari kesalahan database.
func loadErr(err error, what string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return shared.NotFound(what + " tidak ditemukan.")
	}
	return shared.Internal("Gagal membaca "+strings.ToLower(what)+".", err)
}
