package integration

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// TokenPrefix marks raw API tokens.
const TokenPrefix = "sk_live_"

// APIToken is the public view of a token; the raw value and hash never appear.
type APIToken struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Prefix      string     `json:"prefix"`
	UserName    string     `json:"userName"`
	Scopes      []string   `json:"scopes"`
	BranchIDs   []string   `json:"branchIds"`
	BranchNames []string   `json:"branchNames"`
	Status      string     `json:"status"` // active | expired | revoked
	ExpiresAt   *time.Time `json:"expiresAt"`
	RevokedAt   *time.Time `json:"revokedAt"`
	LastUsedAt  *time.Time `json:"lastUsedAt"`
	CreatedAt   time.Time  `json:"createdAt"`
	RawToken    string     `json:"token,omitempty"` // only in the create response
}

// TokenInput creates a token. ExpiresAt is RFC3339 or YYYY-MM-DD (end of that day, UTC).
type TokenInput struct {
	Name      string   `json:"name"`
	Scopes    []string `json:"scopes"`
	BranchIDs []string `json:"branchIds"`
	ExpiresAt string   `json:"expiresAt"`
}

const tokenSelect = `
	SELECT t.id, t.name, t.prefix, COALESCE(u.name, ''), t.scopes, t.branch_ids,
	       COALESCE((SELECT jsonb_agg(b.name ORDER BY b.name) FROM branch b WHERE t.branch_ids ? b.id), '[]'::jsonb),
	       CASE WHEN t.revoked_at IS NOT NULL THEN 'revoked'
	            WHEN t.expires_at IS NOT NULL AND t.expires_at <= now() THEN 'expired'
	            ELSE 'active' END,
	       t.expires_at, t.revoked_at, t.last_used_at, t.created_at
	FROM api_token t LEFT JOIN app_user u ON u.id = t.user_id`

func scanToken(row pgx.Row) (APIToken, error) {
	var t APIToken
	err := row.Scan(&t.ID, &t.Name, &t.Prefix, &t.UserName, &t.Scopes, &t.BranchIDs, &t.BranchNames,
		&t.Status, &t.ExpiresAt, &t.RevokedAt, &t.LastUsedAt, &t.CreatedAt)
	return t, err
}

// ListTokens returns every token.
func (s *Service) ListTokens(ctx context.Context, actor *auth.Actor) ([]APIToken, error) {
	if err := auth.Authorize(actor, "admin_settings:view", ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, tokenSelect+` ORDER BY t.created_at DESC`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca token API.", err)
	}
	defer rows.Close()
	out := []APIToken{}
	for rows.Next() {
		t, err := scanToken(rows)
		if err != nil {
			return nil, shared.Internal("Gagal membaca token API.", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// CreateToken issues a token bound to the actor, limited to a subset of the actor's access.
func (s *Service) CreateToken(ctx context.Context, actor *auth.Actor, in TokenInput, meta system.AuditMeta) (*APIToken, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 100 {
		return nil, shared.BadRequest("Nama token wajib diisi (maks. 100 karakter).")
	}
	scopes := uniqueSorted(in.Scopes)
	if len(scopes) == 0 {
		return nil, shared.BadRequest("Pilih minimal satu hak akses untuk token.")
	}
	for _, p := range scopes {
		if !actor.HasPermission(p) {
			return nil, shared.Forbidden("Token tidak boleh memiliki izin yang tidak Anda miliki: " + p)
		}
	}
	branches := uniqueSorted(in.BranchIDs)
	if len(branches) == 0 {
		return nil, shared.BadRequest("Pilih minimal satu cabang untuk token.")
	}
	for _, b := range branches {
		if !actor.HasBranch(b) {
			return nil, shared.Forbidden("Token tidak boleh menjangkau cabang yang tidak Anda akses.")
		}
	}
	var expires *time.Time
	if raw := strings.TrimSpace(in.ExpiresAt); raw != "" {
		t, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			d, derr := time.Parse("2006-01-02", raw)
			if derr != nil {
				return nil, shared.BadRequest("Format tanggal kedaluwarsa harus YYYY-MM-DD atau RFC3339.")
			}
			t = d.Add(24*time.Hour - time.Second)
		}
		if !t.After(time.Now()) {
			return nil, shared.BadRequest("Tanggal kedaluwarsa harus di masa depan.")
		}
		expires = &t
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return nil, shared.Internal("Gagal membuat token.", err)
	}
	raw := TokenPrefix + base64.RawURLEncoding.EncodeToString(buf)
	id := shared.NewID("tok")
	scopesJSON, _ := json.Marshal(scopes)
	branchJSON, _ := json.Marshal(branches)

	var out APIToken
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO api_token (id, name, prefix, token_hash, user_id, scopes, branch_ids, expires_at, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $5)
		`, id, name, raw[:len(TokenPrefix)+6], auth.HashSessionToken(raw), actor.ID, scopesJSON, branchJSON, expires); err != nil {
			return err
		}
		t, err := scanToken(tx.QueryRow(ctx, tokenSelect+` WHERE t.id = $1`, id))
		if err != nil {
			return err
		}
		out = t
		return system.WriteAuditTx(ctx, tx, actor, "api_token_create", "api_token", &id, nil, nil, t, "", meta)
	})
	if err != nil {
		return nil, shared.Internal("Gagal menyimpan token API.", err)
	}
	out.RawToken = raw
	return &out, nil
}

// RevokeToken disables a token permanently.
func (s *Service) RevokeToken(ctx context.Context, actor *auth.Actor, id string, meta system.AuditMeta) (*APIToken, error) {
	if err := auth.Authorize(actor, "admin_settings:cancel", ""); err != nil {
		return nil, err
	}
	var out APIToken
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE api_token SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return shared.NotFound("Token aktif tidak ditemukan.")
		}
		if out, err = scanToken(tx.QueryRow(ctx, tokenSelect+` WHERE t.id = $1`, id)); err != nil {
			return err
		}
		return system.WriteAuditTx(ctx, tx, actor, "api_token_revoke", "api_token", &id, nil, nil, out, "", meta)
	})
	if err != nil {
		if shared.AsAppError(err) != nil {
			return nil, err
		}
		return nil, shared.Internal("Gagal mencabut token.", err)
	}
	return &out, nil
}

// Authenticate resolves a raw bearer token into a restricted actor and the
// token's display prefix. Revoked, expired and orphaned tokens are rejected.
func (s *Service) Authenticate(ctx context.Context, authSvc *auth.Service, raw string) (*auth.Actor, string, error) {
	invalid := shared.Unauthenticated("Token API tidak valid, kedaluwarsa, atau sudah dicabut.")
	if !strings.HasPrefix(raw, TokenPrefix) {
		return nil, "", invalid
	}
	var (
		userID, prefix   string
		scopes, branches []string
	)
	err := s.pool.QueryRow(ctx, `
		UPDATE api_token SET last_used_at = now()
		WHERE token_hash = $1 AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > now())
		RETURNING user_id, prefix, scopes, branch_ids
	`, auth.HashSessionToken(raw)).Scan(&userID, &prefix, &scopes, &branches)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", invalid
	}
	if err != nil {
		return nil, "", shared.Internal("Gagal memeriksa token API.", err)
	}
	owner, err := authSvc.LoadActorByID(ctx, userID)
	if err != nil {
		return nil, "", err
	}
	if owner == nil || !owner.Active {
		return nil, "", invalid
	}
	return owner.Restrict(scopes, branches), prefix, nil
}

func uniqueSorted(in []string) []string {
	out := []string{}
	for _, v := range in {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
