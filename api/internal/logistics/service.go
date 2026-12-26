// Package f6ops berisi drop-ship (SAL-15), settlement marketplace (SAL-20),
// rekap PPh final UMKM (TAX-11), PPh 22 marketplace (TAX-12), dan lokasi bin/rak (INV-12).
package logistics

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Service menjalankan operasi F6 bagian ops.
type Service struct {
	pool *pgxpool.Pool
}

// NewService membuat Service di atas pool database.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func requireBranch(actor *auth.Actor, branchID string) error {
	if actor == nil {
		return shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	if !actor.HasBranch(branchID) {
		return shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	return nil
}

// scopeBranches mengembalikan cabang yang boleh dibaca; branchID kosong berarti semua milik actor.
func scopeBranches(actor *auth.Actor, branchID string) ([]string, error) {
	if actor == nil {
		return nil, shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	if b := strings.TrimSpace(branchID); b != "" {
		if err := requireBranch(actor, b); err != nil {
			return nil, err
		}
		return []string{b}, nil
	}
	return append([]string{}, actor.BranchIDs...), nil
}

func parseDate(raw, label string) (string, error) {
	t := strings.TrimSpace(raw)
	if _, err := time.Parse("2006-01-02", t); err != nil {
		return "", shared.BadRequest(label + " wajib berformat YYYY-MM-DD.")
	}
	return t, nil
}

// money membaca nilai uang non-negatif; kosong dianggap nol.
func money(raw, label string) (decimal.Decimal, error) {
	if strings.TrimSpace(raw) == "" {
		return decimal.Zero, nil
	}
	d, err := shared.ParseMoney(raw)
	if err != nil {
		return decimal.Zero, shared.BadRequest(label + " harus angka desimal dengan paling banyak 2 angka di belakang koma.")
	}
	if d.IsNegative() {
		return decimal.Zero, shared.BadRequest(label + " tidak boleh negatif.")
	}
	return d, nil
}

func positiveQty(raw string) (decimal.Decimal, error) {
	d, err := shared.ParseQty(raw)
	if err != nil || !d.IsPositive() {
		return decimal.Zero, shared.BadRequest("Kuantitas harus lebih dari 0 (paling banyak 6 angka di belakang koma).")
	}
	return d, nil
}

func pgCode(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

func emptyToNil(s string) *string {
	if t := strings.TrimSpace(s); t != "" {
		return &t
	}
	return nil
}

func hashJSON(v any) string {
	raw, _ := json.Marshal(v)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func audit(ctx context.Context, tx pgx.Tx, actor *auth.Actor, action, entity, id, branchID string, after any, reason string, meta system.AuditMeta) error {
	if err := system.WriteAuditTx(ctx, tx, actor, action, entity, &id, &branchID, nil, after, reason, meta); err != nil {
		return shared.Internal("Gagal mencatat audit.", err)
	}
	return nil
}

// claimKey mengklaim Idempotency-Key. claimed=false berarti permintaan yang sama sudah selesai.
func claimKey(ctx context.Context, tx pgx.Tx, key, scope, actorID, reqHash string) (claimed bool, err error) {
	if strings.TrimSpace(key) == "" {
		return true, nil
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO idempotency_key (key, scope, actor_id, request_hash, status, expires_at)
		VALUES ($1, $2, $3, $4, 'completed', now() + interval '24 hours')
		ON CONFLICT (key) DO NOTHING
	`, key, scope, actorID, reqHash)
	if err != nil {
		return false, shared.Internal("Gagal mengklaim idempotency key.", err)
	}
	if tag.RowsAffected() == 1 {
		return true, nil
	}
	// Baris hanya terlihat bila transaksi pemiliknya sudah commit.
	var s, a, h string
	if err := tx.QueryRow(ctx, `SELECT scope, COALESCE(actor_id, ''), request_hash FROM idempotency_key WHERE key = $1`, key).Scan(&s, &a, &h); err != nil {
		return false, shared.Internal("Gagal memeriksa idempotency key.", err)
	}
	if s != scope || a != actorID || h != reqHash {
		return false, shared.Conflict("Idempotency-Key sudah digunakan untuk permintaan atau pengguna berbeda.")
	}
	return false, nil
}

func checkParty(ctx context.Context, q querier, partyID, role, label string) error {
	var ok, active bool
	err := q.QueryRow(ctx, `SELECT `+role+`, active FROM party WHERE id = $1`, partyID).Scan(&ok, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return shared.BadRequest(label + " tidak ditemukan.")
	}
	if err != nil {
		return shared.Internal("Gagal memeriksa "+strings.ToLower(label)+".", err)
	}
	if !ok || !active {
		return shared.BadRequest(label + " tidak aktif atau bukan jenis kontak yang sesuai.")
	}
	return nil
}
