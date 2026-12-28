package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"sirkula/api/internal/shared"
)

const (
	SessionCookieName      = "sirkula_session"
	MaxFailedLoginAttempts = 5
	LockoutDuration        = 15 * time.Minute
)

// dummyPasswordHash is precomputed at init so unknown-email login attempts
// still pay the same bcrypt cost and avoid timing-based email enumeration.
var dummyPasswordHash []byte

func init() {
	h, err := bcrypt.GenerateFromPassword([]byte("sirkula-dummy-password-for-timing"), bcrypt.DefaultCost)
	if err != nil {
		panic(fmt.Sprintf("failed to initialize dummy bcrypt hash: %v", err))
	}
	dummyPasswordHash = h
}

type RoleRef struct {
	ID   string `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

type BranchRef struct {
	ID   string `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

type Actor struct {
	ID                    string                          `json:"id"`
	Name                  string                          `json:"name"`
	Email                 string                          `json:"email"`
	Active                bool                            `json:"active"`
	Roles                 []RoleRef                       `json:"roles"`
	Permissions           []string                        `json:"permissions"`
	PermissionConstraints map[string]PermissionConstraint `json:"permissionConstraints,omitempty"`
	Branches              []BranchRef                     `json:"branches"`
	BranchIDs             []string                        `json:"branchIds"`

	permSet              map[string]bool
	branchSet            map[string]bool
	inheritedConstraints map[string]PermissionConstraint
	constraintGrants     map[string][]PermissionConstraint
}

func (a *Actor) HasPermission(perm string) bool {
	if a == nil {
		return false
	}
	return a.permSet[perm]
}

func (a *Actor) HasBranch(branchID string) bool {
	if a == nil {
		return false
	}
	return a.branchSet[branchID]
}

func (a *Actor) constraintFor(permission string) PermissionConstraint {
	if a == nil {
		return PermissionConstraint{}
	}
	if c, ok := a.PermissionConstraints[permission]; ok {
		return c
	}
	return a.inheritedConstraints[permission]
}

// HasBranchFor reports whether the actor can access branchID for the given permission,
// honoring both the user's assigned branches and any per-permission branchIds constraint.
func (a *Actor) HasBranchFor(permission, branchID string) bool {
	if !a.HasBranch(branchID) {
		return false
	}
	if permission != "" {
		if c := a.constraintFor(permission); len(c.BranchIDs) > 0 {
			return slices.Contains(c.BranchIDs, branchID)
		}
	}
	return true
}

// AllowedBranchIDs returns the intersection of the actor's assigned branches and any
// branchIds constraint configured on permission. Never returns nil.
func (a *Actor) AllowedBranchIDs(permission string) []string {
	if a == nil || len(a.BranchIDs) == 0 {
		return []string{}
	}
	if permission != "" {
		if c := a.constraintFor(permission); len(c.BranchIDs) > 0 {
			out := make([]string, 0, len(a.BranchIDs))
			for _, id := range a.BranchIDs {
				if slices.Contains(c.BranchIDs, id) {
					out = append(out, id)
				}
			}
			return out
		}
	}
	return slices.Clone(a.BranchIDs)
}

// AllowedBranchIDsForAny returns the branches allowed by at least one held grant.
func (a *Actor) AllowedBranchIDsForAny(permissions ...string) []string {
	branches := []string{}
	if a != nil {
		for _, branch := range a.BranchIDs {
			if AuthorizeAny(a, permissions, branch) == nil {
				branches = append(branches, branch)
			}
		}
	}
	return branches
}

func (a *Actor) HasAnyPermission(perms ...string) bool {
	for _, p := range perms {
		if a.HasPermission(p) {
			return true
		}
	}
	return false
}

// Authorize checks both permission and optional branch scoping (AC-11),
// including per-permission branchIds constraints.
func Authorize(actor *Actor, permission string, branchID string) error {
	if actor == nil {
		return shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	if !actor.Active {
		return shared.Forbidden("Akun Anda sedang dinonaktifkan.")
	}
	if permission != "" && (!actor.HasPermission(permission) || (permission == "costing:view" && actor.ShouldHideCost(permission))) {
		return shared.Forbidden(fmt.Sprintf("Anda tidak memiliki izin %s.", permission))
	}
	if branchID != "" && !actor.HasBranchFor(permission, branchID) {
		return shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	return nil
}

// AuthorizeAny checks that actor has at least one of the given permissions and branch access
// for at least one of those held permissions (honoring per-permission branchIds constraints).
func AuthorizeAny(actor *Actor, perms []string, branchID string) error {
	if actor == nil {
		return shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	if !actor.Active {
		return shared.Forbidden("Akun Anda sedang dinonaktifkan.")
	}
	if len(perms) == 0 {
		if branchID != "" && !actor.HasBranch(branchID) {
			return shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
		}
		return nil
	}
	hasAny := false
	for _, p := range perms {
		if !actor.HasPermission(p) || (p == "costing:view" && actor.ShouldHideCost(p)) {
			continue
		}
		hasAny = true
		if branchID == "" || actor.HasBranchFor(p, branchID) {
			return nil
		}
	}
	if !hasAny {
		return shared.Forbidden("Anda tidak memiliki izin untuk aksi ini.")
	}
	return shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
}

func HashPassword(plain string) (string, error) {
	if len(plain) < 8 {
		return "", shared.BadRequest("Kata sandi minimal 8 karakter.")
	}
	b, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func CheckPassword(hash, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}

func HashSessionToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func generateOpaqueToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

type Service struct {
	pool       *pgxpool.Pool
	sessionTTL time.Duration
}

func NewService(pool *pgxpool.Pool, sessionTTL time.Duration) *Service {
	if sessionTTL <= 0 {
		sessionTTL = 24 * time.Hour
	}
	return &Service{pool: pool, sessionTTL: sessionTTL}
}

type LoginMeta struct {
	IP        string
	UserAgent string
	RequestID string
}

type LoginResult struct {
	Token     string
	ExpiresAt time.Time
	Actor     *Actor
}

func (s *Service) writeAuthAuditTx(ctx context.Context, tx pgx.Tx, actorID *string, email, action, reason string, meta LoginMeta, extra map[string]any) error {
	payload := map[string]any{"email": email}
	for k, v := range extra {
		payload[k] = v
	}
	after, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal audit payload: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit_log (id, actor_id, actor_email, action, entity, entity_id, after, reason, request_id, ip)
		VALUES ($1, $2, $3, $4, 'auth', $5, $6, $7, $8, $9)
	`, shared.NewID("aud"), actorID, email, action, actorID, after, reason, meta.RequestID, meta.IP); err != nil {
		return err
	}
	return nil
}

// Login locks the user row inside a transaction, always verifies bcrypt before revealing
// lockout/inactive status, updates failed attempts atomically, and writes audit logs in-tx.
func (s *Service) Login(ctx context.Context, email, password string, meta LoginMeta) (*LoginResult, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || password == "" {
		return nil, shared.BadRequest("Email dan kata sandi wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi login.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		userID       string
		name         string
		passwordHash string
		active       bool
		failed       int
		lockedUntil  *time.Time
		now          time.Time
	)
	err = tx.QueryRow(ctx, `
		SELECT id, name, password_hash, active, failed_login_attempts, locked_until, now()
		FROM app_user
		WHERE lower(email) = $1
		FOR UPDATE
	`, email).Scan(&userID, &name, &passwordHash, &active, &failed, &lockedUntil, &now)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			_ = bcrypt.CompareHashAndPassword(dummyPasswordHash, []byte(password))
			if err := s.writeAuthAuditTx(ctx, tx, nil, email, "auth.login_failed", "Email tidak terdaftar", meta, nil); err != nil {
				return nil, shared.Internal("Gagal mencatat audit login.", err)
			}
			if err := tx.Commit(ctx); err != nil {
				return nil, shared.Internal("Gagal commit audit login.", err)
			}
			return nil, shared.Unauthenticated("Email atau kata sandi salah.")
		}
		return nil, shared.Internal("Gagal memeriksa akun.", err)
	}

	// Always run bcrypt to keep timing consistent across all branches.
	passwordOK := CheckPassword(passwordHash, password)

	// Active lockout: respond identically regardless of password correctness.
	if lockedUntil != nil && lockedUntil.After(now) {
		if err := s.writeAuthAuditTx(ctx, tx, &userID, email, "auth.login_locked", "Akun terkunci sementara", meta, nil); err != nil {
			return nil, shared.Internal("Gagal mencatat audit login.", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, shared.Internal("Gagal commit audit login.", err)
		}
		return nil, shared.AccountLocked("Terlalu banyak percobaan gagal. Akun dikunci sementara selama 15 menit.")
	}

	// Expired lockout: reset counter and lock timestamp before evaluating this attempt.
	if lockedUntil != nil && !lockedUntil.After(now) {
		failed = 0
		lockedUntil = nil
		if _, err := tx.Exec(ctx, `
			UPDATE app_user
			SET failed_login_attempts = 0, locked_until = NULL, updated_at = now()
			WHERE id = $1
		`, userID); err != nil {
			return nil, shared.Internal("Gagal mereset status kunci akun.", err)
		}
	}

	// Inactive account: do not leak active status via 403 or password-dependent responses.
	if !active {
		if err := s.writeAuthAuditTx(ctx, tx, &userID, email, "auth.login_inactive", "Akun nonaktif", meta, nil); err != nil {
			return nil, shared.Internal("Gagal mencatat audit login.", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, shared.Internal("Gagal commit audit login.", err)
		}
		return nil, shared.Unauthenticated("Email atau kata sandi salah.")
	}

	if !passwordOK {
		newFailed := failed + 1
		reason := fmt.Sprintf("Kata sandi salah (%d/%d)", newFailed, MaxFailedLoginAttempts)
		if newFailed >= MaxFailedLoginAttempts {
			reason = "Akun dikunci 15 menit karena percobaan gagal berulang"
		}
		if _, err := tx.Exec(ctx, `
			UPDATE app_user
			SET failed_login_attempts = $2::int,
			    locked_until = CASE
			        WHEN $2::int >= $3::int THEN now() + interval '15 minutes'
			        ELSE NULL
			    END,
			    updated_at = now()
			WHERE id = $1
		`, userID, newFailed, MaxFailedLoginAttempts); err != nil {
			return nil, shared.Internal("Gagal memperbarui status login.", err)
		}
		if err := s.writeAuthAuditTx(ctx, tx, &userID, email, "auth.login_failed", reason, meta, nil); err != nil {
			return nil, shared.Internal("Gagal mencatat audit login.", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, shared.Internal("Gagal commit login.", err)
		}
		return nil, shared.Unauthenticated("Email atau kata sandi salah.")
	}

	// Success: reset failed counter, create session, write audit log in the same tx.
	token, err := generateOpaqueToken()
	if err != nil {
		return nil, shared.Internal("Gagal membuat token sesi.", err)
	}
	ttl := s.sessionTTL
	var ttlRaw string
	if qerr := tx.QueryRow(ctx, `SELECT COALESCE(value->>'minutes', trim(both '"' from value::text)) FROM system_setting WHERE key = 'session_ttl_minutes'`).Scan(&ttlRaw); qerr == nil {
		if mins, perr := strconv.Atoi(strings.TrimSpace(ttlRaw)); perr == nil && mins >= 15 && mins <= 10080 {
			ttl = time.Duration(mins) * time.Minute
		}
	}
	expiresAt := now.UTC().Add(ttl)
	tokenHash := HashSessionToken(token)

	if _, err := tx.Exec(ctx, `
		UPDATE app_user
		SET failed_login_attempts = 0, locked_until = NULL, updated_at = now()
		WHERE id = $1
	`, userID); err != nil {
		return nil, shared.Internal("Gagal memperbarui status login.", err)
	}

	sessID := shared.NewID("sess")
	if _, err := tx.Exec(ctx, `
		INSERT INTO session (id, user_id, token_hash, expires_at, ip_address, user_agent)
		VALUES ($1, $2, $3, $4, $5, $6)
	`, sessID, userID, tokenHash, expiresAt, meta.IP, meta.UserAgent); err != nil {
		return nil, shared.Internal("Gagal menyimpan sesi.", err)
	}

	if err := s.writeAuthAuditTx(ctx, tx, &userID, email, "auth.login_success", "Login berhasil", meta, map[string]any{"sessionId": sessID}); err != nil {
		return nil, shared.Internal("Gagal mencatat audit login.", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit login.", err)
	}

	actor, err := s.LoadActorByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &LoginResult{
		Token:     token,
		ExpiresAt: expiresAt,
		Actor:     actor,
	}, nil
}

func (s *Service) Logout(ctx context.Context, rawToken string, meta LoginMeta) error {
	if rawToken == "" {
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("Gagal memulai transaksi logout.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tokenHash := HashSessionToken(rawToken)
	var userID, email string
	err = tx.QueryRow(ctx, `
		UPDATE session s
		SET revoked_at = now(), updated_at = now()
		FROM app_user u
		WHERE s.token_hash = $1 AND s.revoked_at IS NULL AND u.id = s.user_id
		RETURNING u.id, u.email
	`, tokenHash).Scan(&userID, &email)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return shared.Internal("Gagal mencabut sesi.", err)
	}

	if err := s.writeAuthAuditTx(ctx, tx, &userID, email, "logout", "Logout pengguna", meta, nil); err != nil {
		return shared.Internal("Gagal mencatat audit logout.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return shared.Internal("Gagal commit logout.", err)
	}
	return nil
}

func (s *Service) LoadActorBySessionToken(ctx context.Context, rawToken string) (*Actor, error) {
	if strings.TrimSpace(rawToken) == "" {
		return nil, nil
	}
	tokenHash := HashSessionToken(rawToken)
	var userID string
	err := s.pool.QueryRow(ctx, `
		SELECT user_id
		FROM session
		WHERE token_hash = $1
		  AND revoked_at IS NULL
		  AND expires_at > now()
	`, tokenHash).Scan(&userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, shared.Internal("Gagal memeriksa sesi.", err)
	}
	actor, err := s.LoadActorByID(ctx, userID)
	if err != nil || actor == nil || !actor.Active {
		return nil, err
	}
	return actor, nil
}

type actorQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func (s *Service) LoadActorByID(ctx context.Context, userID string) (*Actor, error) {
	return loadActorByID(ctx, s.pool, userID)
}

// LoadActorByIDTx resolves current grants using the transaction that uses them.
func LoadActorByIDTx(ctx context.Context, tx pgx.Tx, userID string) (*Actor, error) {
	return loadActorByID(ctx, tx, userID)
}

func loadActorByID(ctx context.Context, q actorQuerier, userID string) (*Actor, error) {
	actor := &Actor{
		Roles:       []RoleRef{},
		Permissions: []string{},
		Branches:    []BranchRef{},
		BranchIDs:   []string{},
		permSet:     map[string]bool{},
		branchSet:   map[string]bool{},
	}
	err := q.QueryRow(ctx, `
		SELECT id, name, email, active
		FROM app_user
		WHERE id = $1
	`, userID).Scan(&actor.ID, &actor.Name, &actor.Email, &actor.Active)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, shared.Internal("Gagal memuat pengguna.", err)
	}

	roleRows, err := q.Query(ctx, `
		SELECT r.id, r.code, r.name
		FROM user_role ur
		JOIN role r ON r.id = ur.role_id
		WHERE ur.user_id = $1
		ORDER BY r.code
	`, userID)
	if err != nil {
		return nil, shared.Internal("Gagal memuat peran pengguna.", err)
	}
	defer roleRows.Close()
	for roleRows.Next() {
		var r RoleRef
		if err := roleRows.Scan(&r.ID, &r.Code, &r.Name); err != nil {
			return nil, err
		}
		actor.Roles = append(actor.Roles, r)
	}

	if err := roleRows.Err(); err != nil {
		return nil, err
	}

	permRows, err := q.Query(ctx, `
		SELECT rp.resource, rp.action, COALESCE(rp.constraints, '{}'::jsonb)
		FROM user_role ur
		JOIN role_permission rp ON rp.role_id = ur.role_id
		WHERE ur.user_id = $1
		ORDER BY rp.resource, rp.action
	`, userID)
	if err != nil {
		return nil, shared.Internal("Gagal memuat hak akses.", err)
	}
	defer permRows.Close()
	constraintsByKey := map[string][]PermissionConstraint{}
	for permRows.Next() {
		var res, act string
		var rawConstraints []byte
		if err := permRows.Scan(&res, &act, &rawConstraints); err != nil {
			return nil, err
		}
		key := res + ":" + act
		if !actor.permSet[key] {
			actor.Permissions = append(actor.Permissions, key)
			actor.permSet[key] = true
		}
		var c PermissionConstraint
		if len(rawConstraints) > 0 {
			if err := json.Unmarshal(rawConstraints, &c); err != nil {
				return nil, shared.Internal("Gagal membaca batasan izin.", err)
			}
		}
		constraintsByKey[key] = append(constraintsByKey[key], c)
	}
	if err := permRows.Err(); err != nil {
		return nil, err
	}
	actor.constraintGrants = constraintsByKey
	merged := map[string]PermissionConstraint{}
	for key, list := range constraintsByKey {
		c := CombineConstraints(list)
		if !c.IsEmpty() {
			merged[key] = c
		}
	}
	if len(merged) > 0 {
		actor.PermissionConstraints = merged
	}

	branchRows, err := q.Query(ctx, `
		SELECT b.id, b.code, b.name
		FROM user_branch ub
		JOIN branch b ON b.id = ub.branch_id
		WHERE ub.user_id = $1
		ORDER BY b.code
	`, userID)
	if err != nil {
		return nil, shared.Internal("Gagal memuat cabang pengguna.", err)
	}
	defer branchRows.Close()
	for branchRows.Next() {
		var b BranchRef
		if err := branchRows.Scan(&b.ID, &b.Code, &b.Name); err != nil {
			return nil, err
		}
		actor.Branches = append(actor.Branches, b)
		actor.BranchIDs = append(actor.BranchIDs, b.ID)
		actor.branchSet[b.ID] = true
	}

	if err := branchRows.Err(); err != nil {
		return nil, err
	}
	return actor, nil
}

func (s *Service) RevokeAllUserSessions(ctx context.Context, userID string) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE session
		SET revoked_at = now(), updated_at = now()
		WHERE user_id = $1 AND revoked_at IS NULL
	`, userID)
	if err != nil {
		return 0, shared.Internal("Gagal mencabut sesi pengguna.", err)
	}
	return tag.RowsAffected(), nil
}
