package platform

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

type Service struct {
	pool      *pgxpool.Pool
	uploadDir string
}

func NewService(pool *pgxpool.Pool, uploadDir string) *Service {
	if strings.TrimSpace(uploadDir) == "" {
		uploadDir = "./uploads"
	}
	return &Service{
		pool:      pool,
		uploadDir: filepath.Clean(uploadDir),
	}
}

// ValidatePasswordPolicy validates a plaintext password against effective password policy rules.
func ValidatePasswordPolicy(password string, settings SystemSettings) error {
	minLen := settings.PasswordMinLength
	if minLen < 8 {
		minLen = 8
	}
	if len([]rune(password)) < minLen {
		return shared.BadRequest("Kata sandi tidak memenuhi panjang minimum yang ditentukan.")
	}
	if settings.PasswordRequireUpper {
		hasUpper := false
		for _, r := range password {
			if unicode.IsUpper(r) {
				hasUpper = true
				break
			}
		}
		if !hasUpper {
			return shared.BadRequest("Kata sandi harus mengandung minimal satu huruf kapital.")
		}
	}
	if settings.PasswordRequireDigit {
		hasDigit := false
		for _, r := range password {
			if unicode.IsDigit(r) {
				hasDigit = true
				break
			}
		}
		if !hasDigit {
			return shared.BadRequest("Kata sandi harus mengandung minimal satu angka.")
		}
	}
	return nil
}

// ChangeOwnPassword verifies the actor's current password, enforces policy, updates the hash,
// revokes all active sessions for the actor, and writes an audit log entry (ADM-20).
func (s *Service) ChangeOwnPassword(ctx context.Context, actor *auth.Actor, currentPassword, newPassword string, meta system.AuditMeta) error {
	if err := auth.Authorize(actor, "", ""); err != nil {
		return err
	}
	if currentPassword == "" || newPassword == "" {
		return shared.BadRequest("Kata sandi saat ini dan kata sandi baru wajib diisi.")
	}

	settings, err := s.loadSystemSettings(ctx)
	if err != nil {
		return err
	}
	if err := ValidatePasswordPolicy(newPassword, *settings); err != nil {
		return err
	}

	newHash, err := auth.HashPassword(newPassword)
	if err != nil {
		return err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("Gagal memulai transaksi ubah kata sandi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var currentHash string
	err = tx.QueryRow(ctx, `
		SELECT password_hash
		FROM app_user
		WHERE id = $1
		FOR UPDATE
	`, actor.ID).Scan(&currentHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.NotFound("Pengguna tidak ditemukan.")
		}
		return shared.Internal("Gagal membaca data pengguna.", err)
	}

	if !auth.CheckPassword(currentHash, currentPassword) {
		return shared.BadRequest("Kata sandi saat ini tidak sesuai.")
	}

	if _, err := tx.Exec(ctx, `
		UPDATE app_user
		SET password_hash = $2, failed_login_attempts = 0, locked_until = NULL, updated_at = now()
		WHERE id = $1
	`, actor.ID, newHash); err != nil {
		return shared.Internal("Gagal memperbarui kata sandi.", err)
	}

	tag, err := tx.Exec(ctx, `
		UPDATE session
		SET revoked_at = now(), updated_at = now()
		WHERE user_id = $1 AND revoked_at IS NULL
	`, actor.ID)
	if err != nil {
		return shared.Internal("Gagal mencabut sesi pengguna.", err)
	}

	entityID := actor.ID
	if err := system.WriteAuditTx(ctx, tx, actor, "user.password_changed", "app_user", &entityID, nil, nil, map[string]any{
		"sessionsRevoked": tag.RowsAffected(),
	}, "Pengguna mengganti kata sandi sendiri", meta); err != nil {
		return shared.Internal("Gagal mencatat audit ubah kata sandi.", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return shared.Internal("Gagal menyimpan perubahan kata sandi.", err)
	}
	return nil
}

// AdminResetPassword resets a target user's password with a mandatory reason, revokes all of the
// target user's active sessions, and writes an audit log entry (ADM-20).
func (s *Service) AdminResetPassword(ctx context.Context, actor *auth.Actor, targetUserID, newPassword, reason string, meta system.AuditMeta) error {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return err
	}
	targetUserID = strings.TrimSpace(targetUserID)
	if targetUserID == "" {
		return shared.BadRequest("ID pengguna tujuan wajib diisi.")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return shared.BadRequest("Alasan reset kata sandi wajib diisi.")
	}

	settings, err := s.loadSystemSettings(ctx)
	if err != nil {
		return err
	}
	if err := ValidatePasswordPolicy(newPassword, *settings); err != nil {
		return err
	}

	newHash, err := auth.HashPassword(newPassword)
	if err != nil {
		return err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("Gagal memulai transaksi reset kata sandi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var targetEmail string
	err = tx.QueryRow(ctx, `
		SELECT email
		FROM app_user
		WHERE id = $1
		FOR UPDATE
	`, targetUserID).Scan(&targetEmail)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return shared.NotFound("Pengguna tidak ditemukan.")
		}
		return shared.Internal("Gagal membaca data pengguna tujuan.", err)
	}
	if err := system.CheckAdminOverUser(ctx, tx, actor, targetUserID); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE app_user
		SET password_hash = $2, failed_login_attempts = 0, locked_until = NULL, updated_at = now()
		WHERE id = $1
	`, targetUserID, newHash); err != nil {
		return shared.Internal("Gagal memperbarui kata sandi pengguna.", err)
	}

	tag, err := tx.Exec(ctx, `
		UPDATE session
		SET revoked_at = now(), updated_at = now()
		WHERE user_id = $1 AND revoked_at IS NULL
	`, targetUserID)
	if err != nil {
		return shared.Internal("Gagal mencabut sesi pengguna tujuan.", err)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "user.password_reset", "app_user", &targetUserID, nil, nil, map[string]any{
		"targetEmail":     targetEmail,
		"sessionsRevoked": tag.RowsAffected(),
	}, reason, meta); err != nil {
		return shared.Internal("Gagal mencatat audit reset kata sandi.", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return shared.Internal("Gagal menyimpan reset kata sandi.", err)
	}
	return nil
}

// EffectiveAccess describes a user's resolved permissions, branches, and SoD flags (ADM-22).
type EffectiveAccess struct {
	UserID           string                     `json:"userId"`
	Name             string                     `json:"name"`
	Email            string                     `json:"email"`
	Active           bool                       `json:"active"`
	Roles            []auth.RoleRef             `json:"roles"`
	Permissions      []string                   `json:"permissions"`
	PermissionMatrix map[string][]string        `json:"permissionMatrix"`
	Branches         []auth.BranchRef           `json:"branches"`
	HasCostingAccess bool                       `json:"hasCostingAccess"`
	IsOwnerScoped    bool                       `json:"isOwnerScoped"`
	RiskyPairs       []auth.RiskyPermissionPair `json:"riskyPairs"`
}

// HasCostingAccess reports whether the actor can view costing/margin data.
func HasCostingAccess(actor *auth.Actor) bool {
	if actor == nil {
		return false
	}
	return actor.HasPermission("costing:view")
}

// IsOwnerScoped reports whether the actor has the sales role without an overriding manager/owner/admin role.
func IsOwnerScoped(actor *auth.Actor) bool {
	if actor == nil {
		return false
	}
	hasSales := false
	for _, r := range actor.Roles {
		switch r.Code {
		case "admin_sistem", "pemilik", "manajer_penjualan":
			return false
		case "sales":
			hasSales = true
		}
	}
	return hasSales
}

// GetEffectiveAccess resolves effective roles, permissions, branch scope, and risky SoD pairs (ADM-22).
func (s *Service) GetEffectiveAccess(ctx context.Context, actor *auth.Actor, targetUserIDOrMe string) (*EffectiveAccess, error) {
	if err := auth.Authorize(actor, "", ""); err != nil {
		return nil, err
	}

	target := actor
	targetKey := strings.TrimSpace(targetUserIDOrMe)
	if targetKey != "" && targetKey != "me" && targetKey != actor.ID {
		if err := auth.Authorize(actor, "admin_settings:view", ""); err != nil {
			return nil, err
		}
		loaded, err := auth.NewService(s.pool, 0).LoadActorByID(ctx, targetKey)
		if err != nil {
			return nil, err
		}
		if loaded == nil {
			return nil, shared.NotFound("Pengguna tidak ditemukan.")
		}
		target = loaded
	}

	matrix := make(map[string][]string)
	pairs := make([]auth.PermissionPair, 0, len(target.Permissions))
	for _, p := range target.Permissions {
		res, act, ok := strings.Cut(p, ":")
		if !ok {
			continue
		}
		matrix[res] = append(matrix[res], act)
		pairs = append(pairs, auth.PermissionPair{Resource: res, Action: act})
	}

	risky := auth.DetectRiskyPairs(pairs)
	if risky == nil {
		risky = []auth.RiskyPermissionPair{}
	}

	return &EffectiveAccess{
		UserID:           target.ID,
		Name:             target.Name,
		Email:            target.Email,
		Active:           target.Active,
		Roles:            target.Roles,
		Permissions:      target.Permissions,
		PermissionMatrix: matrix,
		Branches:         target.Branches,
		HasCostingAccess: HasCostingAccess(target),
		IsOwnerScoped:    IsOwnerScoped(target),
		RiskyPairs:       risky,
	}, nil
}
