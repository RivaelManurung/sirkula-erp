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
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Email       string      `json:"email"`
	Active      bool        `json:"active"`
	Roles       []RoleRef   `json:"roles"`
	Permissions []string    `json:"permissions"`
	Branches    []BranchRef `json:"branches"`
	BranchIDs   []string    `json:"branchIds"`

	permSet   map[string]bool
	branchSet map[string]bool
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

func (a *Actor) HasAnyPermission(perms ...string) bool {
	for _, p := range perms {
		if a.HasPermission(p) {
			return true
		}
	}
	return false
}

// Authorize checks both permission and optional branch scoping (AC-11).
func Authorize(actor *Actor, permission string, branchID string) error {
	if actor == nil {
		return shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	if !actor.Active {
		return shared.Forbidden("Akun Anda sedang dinonaktifkan.")
	}
	if permission != "" && !actor.HasPermission(permission) {
		return shared.Forbidden(fmt.Sprintf("Anda tidak memiliki izin %s.", permission))
	}
	if branchID != "" && !actor.HasBranch(branchID) {
		return shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	return nil
}

// AuthorizeAny checks that actor has at least one of the given permissions and branch access.
func AuthorizeAny(actor *Actor, perms []string, branchID string) error {
	if actor == nil {
		return shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	if !actor.Active {
		return shared.Forbidden("Akun Anda sedang dinonaktifkan.")
	}
	if len(perms) > 0 && !actor.HasAnyPermission(perms...) {
		return shared.Forbidden("Anda tidak memiliki izin untuk aksi ini.")
	}
	if branchID != "" && !actor.HasBranch(branchID) {
		return shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
	}
	return nil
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

func (s *Service) writeAuthAudit(ctx context.Context, actorID *string, email, action, reason string, meta LoginMeta) {
	after, _ := json.Marshal(map[string]any{"email": email})
	_, _ = s.pool.Exec(ctx, `
		INSERT INTO audit_log (id, actor_id, actor_email, action, entity, entity_id, after, reason, request_id, ip)
		VALUES ($1, $2, $3, $4, 'auth', $5, $6, $7, $8, $9)
	`, shared.NewID("aud"), actorID, email, action, actorID, after, reason, meta.RequestID, meta.IP)
}

// Login enforces active check, lockout (5x -> 15m), bcrypt verify, session creation, and audit logging.
func (s *Service) Login(ctx context.Context, email, password string, meta LoginMeta) (*LoginResult, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || password == "" {
		return nil, shared.BadRequest("Email dan kata sandi wajib diisi.")
	}

	var (
		userID       string
		name         string
		passwordHash string
		active       bool
		failed       int
		lockedUntil  *time.Time
	)
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, password_hash, active, failed_login_attempts, locked_until
		FROM app_user
		WHERE lower(email) = $1
	`, email).Scan(&userID, &name, &passwordHash, &active, &failed, &lockedUntil)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			s.writeAuthAudit(ctx, nil, email, "login_failed", "Email tidak terdaftar", meta)
			return nil, shared.Unauthenticated("Email atau kata sandi salah.")
		}
		return nil, shared.Internal("Gagal memeriksa akun.", err)
	}

	now := time.Now().UTC()

	// Active check first
	if !active {
		s.writeAuthAudit(ctx, &userID, email, "login_blocked_inactive", "Akun nonaktif", meta)
		return nil, shared.Forbidden("Akun Anda sedang dinonaktifkan.")
	}

	// Lockout check BEFORE password check (cannot bypass with correct password!)
	if lockedUntil != nil && lockedUntil.After(now) {
		s.writeAuthAudit(ctx, &userID, email, "login_blocked_locked", "Akun terkunci sementara", meta)
		return nil, shared.AccountLocked("Terlalu banyak percobaan gagal. Akun dikunci sementara selama 15 menit.")
	}

	if !CheckPassword(passwordHash, password) {
		newFailed := failed + 1
		var newLockedUntil *time.Time
		reason := fmt.Sprintf("Kata sandi salah (%d/%d)", newFailed, MaxFailedLoginAttempts)
		if newFailed >= MaxFailedLoginAttempts {
			t := now.Add(LockoutDuration)
			newLockedUntil = &t
			reason = "Akun dikunci 15 menit karena percobaan gagal berulang"
		}
		_, _ = s.pool.Exec(ctx, `
			UPDATE app_user
			SET failed_login_attempts = $1, locked_until = $2, updated_at = now()
			WHERE id = $3
		`, newFailed, newLockedUntil, userID)
		s.writeAuthAudit(ctx, &userID, email, "login_failed", reason, meta)
		if newLockedUntil != nil {
			return nil, shared.AccountLocked("Terlalu banyak percobaan gagal. Akun dikunci sementara selama 15 menit.")
		}
		return nil, shared.Unauthenticated("Email atau kata sandi salah.")
	}

	// Success: reset failed counter, create session
	token, err := generateOpaqueToken()
	if err != nil {
		return nil, shared.Internal("Gagal membuat token sesi.", err)
	}
	expiresAt := now.Add(s.sessionTTL)
	tokenHash := HashSessionToken(token)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi login.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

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

	after, _ := json.Marshal(map[string]any{"email": email, "sessionId": sessID})
	if _, err := tx.Exec(ctx, `
		INSERT INTO audit_log (id, actor_id, actor_email, action, entity, entity_id, after, reason, request_id, ip)
		VALUES ($1, $2, $3, 'login_success', 'auth', $2, $4, 'Login berhasil', $5, $6)
	`, shared.NewID("aud"), userID, email, after, meta.RequestID, meta.IP); err != nil {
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
	tokenHash := HashSessionToken(rawToken)
	var userID, email string
	err := s.pool.QueryRow(ctx, `
		UPDATE session s
		SET revoked_at = now(), updated_at = now()
		FROM app_user u
		WHERE s.token_hash = $1 AND s.revoked_at IS NULL AND u.id = s.user_id
		RETURNING u.id, u.email
	`, tokenHash).Scan(&userID, &email)
	if err == nil {
		s.writeAuthAudit(ctx, &userID, email, "logout", "Logout pengguna", meta)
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

func (s *Service) LoadActorByID(ctx context.Context, userID string) (*Actor, error) {
	actor := &Actor{
		Roles:       []RoleRef{},
		Permissions: []string{},
		Branches:    []BranchRef{},
		BranchIDs:   []string{},
		permSet:     map[string]bool{},
		branchSet:   map[string]bool{},
	}
	err := s.pool.QueryRow(ctx, `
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

	roleRows, err := s.pool.Query(ctx, `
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

	permRows, err := s.pool.Query(ctx, `
		SELECT DISTINCT rp.resource, rp.action
		FROM user_role ur
		JOIN role_permission rp ON rp.role_id = ur.role_id
		WHERE ur.user_id = $1
		ORDER BY rp.resource, rp.action
	`, userID)
	if err != nil {
		return nil, shared.Internal("Gagal memuat hak akses.", err)
	}
	defer permRows.Close()
	for permRows.Next() {
		var res, act string
		if err := permRows.Scan(&res, &act); err != nil {
			return nil, err
		}
		key := res + ":" + act
		actor.Permissions = append(actor.Permissions, key)
		actor.permSet[key] = true
	}

	branchRows, err := s.pool.Query(ctx, `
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
