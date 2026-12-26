package cashbank

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

// Service implements F4 Finance, Reconciliation, Payment Batch, Financial Statements, and Closing.
type Service struct {
	pool *pgxpool.Pool
}

// NewService constructs an f4ops Service backed by the given connection pool.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func emptyToNil(s string) *string {
	t := strings.TrimSpace(s)
	if t == "" {
		return nil
	}
	return &t
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func hashParts(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h[:])
}

func requireBranchAccess(actor *auth.Actor, branchID string) error {
	if actor == nil {
		return shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	if branchID == "" {
		return nil
	}
	for _, b := range actor.BranchIDs {
		if b == branchID {
			return nil
		}
	}
	return shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
}

func claimIdempotencyTx(ctx context.Context, tx pgx.Tx, key, scope, actorID, reqHash string) (cached []byte, claimed bool, err error) {
	if strings.TrimSpace(key) == "" {
		return nil, true, nil
	}
	for attempt := 0; attempt < 2; attempt++ {
		tag, err := tx.Exec(ctx, `
			INSERT INTO idempotency_key (key, scope, actor_id, request_hash, status, expires_at)
			VALUES ($1, $2, $3, $4, 'processing', now() + interval '24 hours')
			ON CONFLICT (key) DO NOTHING
		`, key, scope, actorID, reqHash)
		if err != nil {
			return nil, false, shared.Internal("Gagal mengklaim idempotency key.", err)
		}
		if tag.RowsAffected() == 1 {
			return nil, true, nil
		}

		var existingScope, existingActorID, existingHash, existingStatus string
		var existingBody []byte
		err = tx.QueryRow(ctx, `
			SELECT scope, COALESCE(actor_id, ''), request_hash, status, response_body
			FROM idempotency_key
			WHERE key = $1
			FOR UPDATE
		`, key).Scan(&existingScope, &existingActorID, &existingHash, &existingStatus, &existingBody)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, false, shared.Internal("Gagal memeriksa idempotency key.", err)
		}
		if existingScope != scope || existingActorID != actorID || existingHash != reqHash {
			return nil, false, shared.Conflict("Idempotency-Key sudah digunakan untuk permintaan atau pengguna berbeda.")
		}
		if existingStatus == "completed" {
			return existingBody, false, nil
		}
		return nil, false, shared.Conflict("Permintaan dengan Idempotency-Key ini sedang diproses.")
	}
	return nil, false, shared.Conflict("Gagal mengklaim Idempotency-Key karena konflik bersamaan.")
}

func completeIdempotencyTx(ctx context.Context, tx pgx.Tx, key string, responseCode int, body []byte) error {
	if strings.TrimSpace(key) == "" {
		return nil
	}
	if _, err := tx.Exec(ctx, `
		UPDATE idempotency_key
		SET status = 'completed', response_code = $2, response_body = $3
		WHERE key = $1
	`, key, responseCode, body); err != nil {
		return shared.Internal("Gagal menyimpan hasil idempotency key.", err)
	}
	return nil
}

// resolveMappingAccountTx resolves an account ID from account_mapping for scope_type='transaction'.
func resolveMappingAccountTx(ctx context.Context, tx pgx.Tx, scopeKey, mappingKey string) (string, error) {
	var accountID string
	err := tx.QueryRow(ctx, `
		SELECT account_id
		FROM account_mapping
		WHERE scope_type = 'transaction' AND scope_key = $1 AND mapping_key = $2
		LIMIT 1
	`, scopeKey, mappingKey).Scan(&accountID)
	if err == nil {
		return accountID, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", shared.Internal("Gagal membaca pemetaan akun.", err)
	}
	return "", nil
}

// lookupAccountByTypeTx finds the first active non-group account with the given account_type.
func lookupAccountByTypeTx(ctx context.Context, tx pgx.Tx, accountType string) (string, error) {
	var accountID string
	err := tx.QueryRow(ctx, `
		SELECT id
		FROM account
		WHERE account_type = $1 AND is_group = false AND active = true AND frozen = false
		ORDER BY code ASC
		LIMIT 1
	`, accountType).Scan(&accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", shared.Internal("Gagal mencari akun berdasarkan tipe.", err)
	}
	return accountID, nil
}

// accountBookBalanceTx computes sum(debit - credit) for a GL account as of a date (optionally filtered by branch).
func accountBookBalanceTx(ctx context.Context, tx pgx.Tx, accountID, asOfDate, branchID string) (decimal.Decimal, error) {
	query := `
		SELECT COALESCE(sum(jl.debit - jl.credit), 0)::text
		FROM journal_line jl
		JOIN journal_entry je ON je.id = jl.entry_id
		WHERE jl.account_id = $1 AND je.posting_date <= $2::date
	`
	args := []any{accountID, asOfDate}
	if strings.TrimSpace(branchID) != "" {
		query += ` AND jl.branch_id = $3`
		args = append(args, branchID)
	}
	var raw string
	if err := tx.QueryRow(ctx, query, args...).Scan(&raw); err != nil {
		return decimal.Zero, shared.Internal("Gagal menghitung saldo buku akun.", err)
	}
	d, err := decimal.NewFromString(raw)
	if err != nil {
		return decimal.Zero, shared.Internal("Format saldo buku tidak valid.", err)
	}
	return d, nil
}

func parseOptionalMoney(raw string) (decimal.Decimal, error) {
	t := strings.TrimSpace(raw)
	if t == "" {
		return decimal.Zero, nil
	}
	return shared.ParseMoney(t)
}

func escHTML(s string) string {
	return html.EscapeString(s)
}

func companyNamePool(ctx context.Context, pool *pgxpool.Pool) string {
	var name string
	if err := pool.QueryRow(ctx, `SELECT COALESCE(name, 'Sirkula ERP') FROM company LIMIT 1`).Scan(&name); err != nil {
		return "Sirkula ERP"
	}
	return name
}

func branchNamePool(ctx context.Context, pool *pgxpool.Pool, branchID string) string {
	if strings.TrimSpace(branchID) == "" {
		return "Semua Cabang"
	}
	var code, name string
	if err := pool.QueryRow(ctx, `SELECT code, name FROM branch WHERE id = $1`, branchID).Scan(&code, &name); err != nil {
		return branchID
	}
	return fmt.Sprintf("%s - %s", code, name)
}

// buildReportHTML renders an escaped A4-ready HTML table report.
func buildReportHTML(title, companyName, subtitle string, headers []string, rows [][]string, footerNotes []string) []byte {
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="id"><head><meta charset="utf-8"><title>`)
	b.WriteString(escHTML(title))
	b.WriteString(`</title><style>
body{font-family:Inter,system-ui,-apple-system,sans-serif;color:#111827;margin:24px;font-size:12px;}
h1{font-size:18px;margin:0 0 4px 0;}
.meta{color:#4b5563;margin-bottom:16px;font-size:11px;}
table{width:100%;border-collapse:collapse;margin-top:8px;}
th,td{border:1px solid #d1d5db;padding:6px 8px;text-align:left;vertical-align:top;}
th{background:#f3f4f6;font-weight:600;}
.num{text-align:right;font-variant-numeric:tabular-nums;}
.notes{margin-top:16px;color:#4b5563;font-size:11px;}
@media print{body{margin:12mm;}}
</style></head><body>`)
	b.WriteString(`<h1>` + escHTML(title) + `</h1>`)
	b.WriteString(`<div class="meta">` + escHTML(companyName))
	if subtitle != "" {
		b.WriteString(` &middot; ` + escHTML(subtitle))
	}
	b.WriteString(`</div><table><thead><tr>`)
	for _, h := range headers {
		b.WriteString(`<th>` + escHTML(h) + `</th>`)
	}
	b.WriteString(`</tr></thead><tbody>`)
	for _, r := range rows {
		b.WriteString(`<tr>`)
		for _, cell := range r {
			b.WriteString(`<td>` + escHTML(cell) + `</td>`)
		}
		b.WriteString(`</tr>`)
	}
	b.WriteString(`</tbody></table>`)
	if len(footerNotes) > 0 {
		b.WriteString(`<div class="notes">`)
		for _, n := range footerNotes {
			b.WriteString(`<div>` + escHTML(n) + `</div>`)
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`</body></html>`)
	return []byte(b.String())
}
