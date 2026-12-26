// Package f7hr berisi SDM: karyawan, organisasi, kontrak, absensi, cuti, dan lembur (HR-01..HR-06).
//
// Data karyawan hanya untuk pemegang hr_payroll:create/approve/post. Izin hr_payroll:view saja
// (Finance, Akuntan: "total jurnal") tidak cukup.
package f7hr

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

const (
	PermView    = "hr_payroll:view"
	PermCreate  = "hr_payroll:create"
	PermPost    = "hr_payroll:post"
	PermApprove = "hr_payroll:approve"
	PermCancel  = "hr_payroll:cancel"
)

// Service menjalankan operasi SDM.
type Service struct {
	pool *pgxpool.Pool
	key  []byte
}

// NewService membuat Service. secrets adalah rahasia server untuk menurunkan kunci enkripsi data pribadi.
func NewService(pool *pgxpool.Pool, secrets ...string) *Service {
	s := &Service{pool: pool}
	if joined := strings.Join(secrets, ""); joined != "" {
		sum := sha256.Sum256([]byte("sirkula-hr-pii|" + joined))
		s.key = sum[:]
	}
	return s
}

// Querier dipenuhi oleh *pgxpool.Pool dan pgx.Tx.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func (s *Service) gcm() (cipher.AEAD, error) {
	if s.key == nil {
		return nil, shared.Internal("Rahasia server belum dikonfigurasi.", errors.New("no hr key"))
	}
	block, err := aes.NewCipher(s.key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// seal mengenkripsi; aad mengikat ciphertext ke baris dan kolomnya.
func (s *Service) seal(plain, aad string) (string, error) {
	if plain == "" {
		return "", nil
	}
	g, err := s.gcm()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", shared.Internal("Gagal mengenkripsi data.", err)
	}
	return base64.StdEncoding.EncodeToString(g.Seal(nonce, nonce, []byte(plain), []byte(aad))), nil
}

func (s *Service) open(enc, aad string) (string, error) {
	if enc == "" {
		return "", nil
	}
	g, err := s.gcm()
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil || len(raw) < g.NonceSize() {
		return "", shared.Internal("Data terenkripsi rusak.", err)
	}
	plain, err := g.Open(nil, raw[:g.NonceSize()], raw[g.NonceSize():], []byte(aad))
	if err != nil {
		return "", shared.Internal("Data terenkripsi tidak dapat dibuka.", err)
	}
	return string(plain), nil
}

func (s *Service) blindIndex(v string) *string {
	if v == "" {
		return nil
	}
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(v))
	out := hex.EncodeToString(mac.Sum(nil))
	return &out
}

// access memeriksa bahwa actor punya salah satu izin dan, bila diisi, akses cabang.
func access(actor *auth.Actor, branchID string, perms ...string) error {
	if len(perms) == 0 {
		perms = []string{PermCreate, PermApprove, PermPost}
	}
	return auth.AuthorizeAny(actor, perms, branchID)
}

// scope mengembalikan cabang yang boleh dibaca; branchID kosong berarti semua milik actor.
func scope(actor *auth.Actor, branchID string) ([]string, error) {
	branchID = strings.TrimSpace(branchID)
	if err := access(actor, branchID); err != nil {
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

// dbErr menerjemahkan galat database; pesan database tidak diteruskan karena bisa memuat data pribadi.
func dbErr(err error) error {
	if shared.AsAppError(err) != nil {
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
			if strings.Contains(pg.Message, "terkunci") {
				return shared.PeriodLocked("Periode absensi terkunci.")
			}
			return shared.BadRequest("Data melanggar aturan.")
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return shared.NotFound("Data tidak ditemukan.")
	}
	return shared.Internal("Gagal memproses data SDM.", err)
}

// audit mencatat aksi. after tidak boleh memuat data pribadi atau jenis cuti.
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

const dateLayout = "2006-01-02"

func parseDate(raw, label string) (time.Time, error) {
	t, err := time.Parse(dateLayout, strings.TrimSpace(raw))
	if err != nil {
		return t, shared.BadRequest(label + " wajib berformat YYYY-MM-DD.")
	}
	return t, nil
}

func iso(t time.Time) string { return t.Format(dateLayout) }

func today() time.Time {
	t, _ := time.Parse(dateLayout, shared.TodayDate(shared.DefaultTimezone))
	return t
}

func nilIfEmpty(s string) *string {
	if t := strings.TrimSpace(s); t != "" {
		return &t
	}
	return nil
}

// collect menjalankan query dan memindai tiap baris; hasil selalu slice non-nil.
func collect[T any](ctx context.Context, q Querier, scan func(pgx.Rows, *T) error, sql string, args ...any) ([]T, error) {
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

// refuseSelf menegakkan pemisahan tugas: pembuat dan karyawan yang bersangkutan tidak boleh memutuskan.
func refuseSelf(actor *auth.Actor, requestedBy, subjectUserID string) error {
	if actor.ID == requestedBy {
		return shared.Forbidden("Pembuat tidak boleh menyetujui pengajuannya sendiri.")
	}
	if subjectUserID != "" && actor.ID == subjectUserID {
		return shared.Forbidden("Anda tidak boleh memutuskan pengajuan atas nama Anda sendiri.")
	}
	return nil
}
