// Package f6workflow memuat delegasi dan persetujuan massal/terlambat (APR-05..07),
// template cetak (DOC-05), arsip (DOC-06), dan pivot (RPT-07).
package f6workflow

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/f6workflow/delegation"
	"sirkula/api/internal/purchasing"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Service adalah layanan F6 bagian workflow.
type Service struct {
	pool       *pgxpool.Pool
	purchasing *purchasing.Service
}

func NewService(pool *pgxpool.Pool, p *purchasing.Service) *Service {
	return &Service{pool: pool, purchasing: p}
}

func requireUser(actor *auth.Actor) error { return auth.Authorize(actor, "", "") }

func isDate(v string) bool {
	_, err := time.Parse("2006-01-02", v)
	return err == nil
}

// Delegation adalah satu baris delegasi beserta nama untuk ditampilkan.
type Delegation struct {
	ID            string `json:"id"`
	DelegatorID   string `json:"delegatorId"`
	DelegatorName string `json:"delegatorName"`
	DelegateID    string `json:"delegateId"`
	DelegateName  string `json:"delegateName"`
	StartDate     string `json:"startDate"`
	EndDate       string `json:"endDate"`
	Reason        string `json:"reason"`
	Active        bool   `json:"active"`
	State         string `json:"state"`
	CanEdit       bool   `json:"canEdit"`
}

type DelegationInput struct {
	DelegatorID string `json:"delegatorId"`
	DelegateID  string `json:"delegateId"`
	StartDate   string `json:"startDate"`
	EndDate     string `json:"endDate"`
	Reason      string `json:"reason"`
	Active      *bool  `json:"active"`
}

type UserOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

const delegationSelect = `
	SELECT d.id, d.delegator_id, COALESCE(a.name, '(pengguna dihapus)'), d.delegate_id, COALESCE(b.name, '(pengguna dihapus)'),
	       d.start_date::text, d.end_date::text, d.reason, d.active,
	       CASE WHEN NOT d.active THEN 'nonaktif'
	            WHEN d.end_date < ` + delegation.TodaySQL + ` THEN 'berakhir'
	            WHEN d.start_date > ` + delegation.TodaySQL + ` THEN 'akan_datang'
	            ELSE 'berlaku' END
	FROM approval_delegation d
	LEFT JOIN app_user a ON a.id = d.delegator_id
	LEFT JOIN app_user b ON b.id = d.delegate_id`

func scanDelegation(row pgx.Row, actor *auth.Actor) (*Delegation, error) {
	var d Delegation
	if err := row.Scan(&d.ID, &d.DelegatorID, &d.DelegatorName, &d.DelegateID, &d.DelegateName, &d.StartDate, &d.EndDate, &d.Reason, &d.Active, &d.State); err != nil {
		return nil, err
	}
	d.CanEdit = d.DelegatorID == actor.ID || (actor.HasPermission("admin_settings:create") && d.DelegateID != actor.ID)
	return &d, nil
}

// UserOptions mengembalikan nama pengguna aktif untuk pemilih delegasi.
func (s *Service) UserOptions(ctx context.Context, actor *auth.Actor) ([]UserOption, error) {
	if err := requireUser(actor); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT id, name FROM app_user WHERE active ORDER BY name, id`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca pengguna.", err)
	}
	defer rows.Close()
	out := []UserOption{}
	for rows.Next() {
		var u UserOption
		if err := rows.Scan(&u.ID, &u.Name); err != nil {
			return nil, shared.Internal("Gagal membaca pengguna.", err)
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// ListDelegations menampilkan milik sendiri (sebagai pemberi/penerima); admin melihat semua.
func (s *Service) ListDelegations(ctx context.Context, actor *auth.Actor) ([]Delegation, error) {
	if err := requireUser(actor); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, delegationSelect+`
		WHERE $1 OR d.delegator_id = $2 OR d.delegate_id = $2
		ORDER BY d.start_date DESC, d.id DESC`, actor.HasPermission("admin_settings:view"), actor.ID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca delegasi.", err)
	}
	defer rows.Close()
	out := []Delegation{}
	for rows.Next() {
		d, err := scanDelegation(rows, actor)
		if err != nil {
			return nil, shared.Internal("Gagal membaca delegasi.", err)
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

// authorizeDelegation: untuk diri sendiri selalu boleh; untuk orang lain hanya admin,
// dan admin tidak boleh menunjuk dirinya sebagai penerima (tidak memberi wewenang ke diri sendiri).
func authorizeDelegation(actor *auth.Actor, delegatorID, delegateID string) error {
	if delegatorID == actor.ID {
		return nil
	}
	if !actor.HasPermission("admin_settings:create") {
		return shared.Forbidden("Delegasi untuk pengguna lain hanya boleh dibuat oleh admin.")
	}
	if delegateID == actor.ID {
		return shared.Forbidden("Anda tidak boleh mendelegasikan wewenang pengguna lain kepada diri sendiri.")
	}
	return nil
}

func (s *Service) validateDelegationTx(ctx context.Context, tx pgx.Tx, in DelegationInput) error {
	if in.DelegateID == "" || in.DelegatorID == "" {
		return shared.BadRequest("Pemberi dan penerima delegasi wajib diisi.")
	}
	if in.DelegateID == in.DelegatorID {
		return shared.BadRequest("Pemberi dan penerima delegasi harus orang yang berbeda.")
	}
	if !isDate(in.StartDate) || !isDate(in.EndDate) {
		return shared.BadRequest("Tanggal mulai dan selesai wajib diisi.")
	}
	if in.EndDate < in.StartDate {
		return shared.BadRequest("Tanggal selesai tidak boleh sebelum tanggal mulai.")
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM app_user WHERE id = ANY($1) AND active`, []string{in.DelegatorID, in.DelegateID}).Scan(&n); err != nil {
		return shared.Internal("Gagal memeriksa pengguna.", err)
	}
	if n != 2 {
		return shared.BadRequest("Pengguna tidak ditemukan atau nonaktif.")
	}
	return nil
}

func (s *Service) CreateDelegation(ctx context.Context, actor *auth.Actor, in DelegationInput, meta system.AuditMeta) (*Delegation, error) {
	if err := requireUser(actor); err != nil {
		return nil, err
	}
	if in.DelegatorID == "" {
		in.DelegatorID = actor.ID
	}
	if err := authorizeDelegation(actor, in.DelegatorID, in.DelegateID); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := s.validateDelegationTx(ctx, tx, in); err != nil {
		return nil, err
	}
	id := shared.NewID("dlg")
	active := in.Active == nil || *in.Active
	if _, err := tx.Exec(ctx, `
		INSERT INTO approval_delegation (id, delegator_id, delegate_id, start_date, end_date, reason, active, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		id, in.DelegatorID, in.DelegateID, in.StartDate, in.EndDate, in.Reason, active, actor.ID); err != nil {
		return nil, shared.Internal("Gagal menyimpan delegasi.", err)
	}
	out, err := scanDelegation(tx.QueryRow(ctx, delegationSelect+` WHERE d.id = $1`, id), actor)
	if err != nil {
		return nil, shared.Internal("Gagal membaca delegasi.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "approval_delegation_create", "approval_delegation", &id, nil, nil, out, in.Reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan delegasi.", err)
	}
	return out, nil
}

// UpdateDelegation: pemberi delegasi tidak dapat diganti.
func (s *Service) UpdateDelegation(ctx context.Context, actor *auth.Actor, id string, in DelegationInput, meta system.AuditMeta) (*Delegation, error) {
	if err := requireUser(actor); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	before, err := scanDelegation(tx.QueryRow(ctx, delegationSelect+` WHERE d.id = $1 FOR UPDATE OF d`, id), actor)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Delegasi tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca delegasi.", err)
	}
	if in.DelegateID == "" {
		in.DelegateID = before.DelegateID
	}
	if err := authorizeDelegation(actor, before.DelegatorID, before.DelegateID); err != nil {
		return nil, err
	}
	if err := authorizeDelegation(actor, before.DelegatorID, in.DelegateID); err != nil {
		return nil, err
	}
	in.DelegatorID = before.DelegatorID
	if in.StartDate == "" {
		in.StartDate = before.StartDate
	}
	if in.EndDate == "" {
		in.EndDate = before.EndDate
	}
	active := before.Active
	if in.Active != nil {
		active = *in.Active
	}
	// Menonaktifkan harus selalu bisa, walau salah satu pengguna sudah nonaktif.
	if active {
		if err := s.validateDelegationTx(ctx, tx, in); err != nil {
			return nil, err
		}
	} else if !isDate(in.StartDate) || !isDate(in.EndDate) || in.EndDate < in.StartDate || in.DelegateID == in.DelegatorID {
		return nil, shared.BadRequest("Data delegasi tidak valid.")
	}
	if _, err := tx.Exec(ctx, `
		UPDATE approval_delegation SET delegate_id = $2, start_date = $3, end_date = $4, reason = $5, active = $6, updated_at = now() WHERE id = $1`,
		id, in.DelegateID, in.StartDate, in.EndDate, in.Reason, active); err != nil {
		return nil, shared.Internal("Gagal memperbarui delegasi.", err)
	}
	after, err := scanDelegation(tx.QueryRow(ctx, delegationSelect+` WHERE d.id = $1`, id), actor)
	if err != nil {
		return nil, shared.Internal("Gagal membaca delegasi.", err)
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "approval_delegation_update", "approval_delegation", &id, nil, before, after, in.Reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal memperbarui delegasi.", err)
	}
	return after, nil
}
