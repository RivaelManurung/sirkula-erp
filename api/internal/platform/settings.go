package platform

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

const (
	SettingTimezone               = "timezone"
	SettingDateFormat             = "dateFormat"
	SettingNumberFormat           = "numberFormat"
	SettingSessionTTLMinutes      = "sessionTtlMinutes"
	SettingPasswordMinLength      = "passwordMinLength"
	SettingPasswordRequireUpper   = "passwordRequireUpper"
	SettingPasswordRequireDigit   = "passwordRequireDigit"
	SettingUploadMaxBytes         = "uploadMaxBytes"
	SettingUploadAllowedMimeTypes = "uploadAllowedMimeTypes"
)

type SystemSettings struct {
	Timezone               string   `json:"timezone"`
	DateFormat             string   `json:"dateFormat"`
	NumberFormat           string   `json:"numberFormat"`
	SessionTtlMinutes      int      `json:"sessionTtlMinutes"`
	PasswordMinLength      int      `json:"passwordMinLength"`
	PasswordRequireUpper   bool     `json:"passwordRequireUpper"`
	PasswordRequireDigit   bool     `json:"passwordRequireDigit"`
	UploadMaxBytes         int64    `json:"uploadMaxBytes"`
	UploadAllowedMimeTypes []string `json:"uploadAllowedMimeTypes"`
}

type SystemSettingsInput struct {
	Timezone               *string  `json:"timezone"`
	DateFormat             *string  `json:"dateFormat"`
	NumberFormat           *string  `json:"numberFormat"`
	SessionTtlMinutes      *int     `json:"sessionTtlMinutes"`
	PasswordMinLength      *int     `json:"passwordMinLength"`
	PasswordRequireUpper   *bool    `json:"passwordRequireUpper"`
	PasswordRequireDigit   *bool    `json:"passwordRequireDigit"`
	UploadMaxBytes         *int64   `json:"uploadMaxBytes"`
	UploadAllowedMimeTypes []string `json:"uploadAllowedMimeTypes"`
	Reason                 string   `json:"reason"`
}

func DefaultSystemSettings() SystemSettings {
	return SystemSettings{
		Timezone:             "Asia/Jakarta",
		DateFormat:           "DD/MM/YYYY",
		NumberFormat:         "id-ID",
		SessionTtlMinutes:    1440,
		PasswordMinLength:    8,
		PasswordRequireUpper: false,
		PasswordRequireDigit: false,
		UploadMaxBytes:       10 * 1024 * 1024,
		UploadAllowedMimeTypes: []string{
			"application/pdf",
			"image/jpeg",
			"image/png",
			"text/csv",
			"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
			"application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		},
	}
}

func (s *Service) loadSystemSettings(ctx context.Context) (*SystemSettings, error) {
	cfg := DefaultSystemSettings()
	rows, err := s.pool.Query(ctx, `SELECT key, value FROM system_setting`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca pengaturan sistem.", err)
	}
	defer rows.Close()

	for rows.Next() {
		var key string
		var raw json.RawMessage
		if err := rows.Scan(&key, &raw); err != nil {
			return nil, shared.Internal("Gagal memindai pengaturan sistem.", err)
		}
		switch key {
		case SettingTimezone:
			_ = json.Unmarshal(raw, &cfg.Timezone)
		case SettingDateFormat:
			_ = json.Unmarshal(raw, &cfg.DateFormat)
		case SettingNumberFormat:
			_ = json.Unmarshal(raw, &cfg.NumberFormat)
		case SettingSessionTTLMinutes:
			_ = json.Unmarshal(raw, &cfg.SessionTtlMinutes)
		case SettingPasswordMinLength:
			_ = json.Unmarshal(raw, &cfg.PasswordMinLength)
		case SettingPasswordRequireUpper:
			_ = json.Unmarshal(raw, &cfg.PasswordRequireUpper)
		case SettingPasswordRequireDigit:
			_ = json.Unmarshal(raw, &cfg.PasswordRequireDigit)
		case SettingUploadMaxBytes:
			_ = json.Unmarshal(raw, &cfg.UploadMaxBytes)
		case SettingUploadAllowedMimeTypes:
			var mimes []string
			if err := json.Unmarshal(raw, &mimes); err == nil && len(mimes) > 0 {
				cfg.UploadAllowedMimeTypes = mimes
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca seluruh pengaturan sistem.", err)
	}
	return &cfg, nil
}

// GetSystemSettings returns the current system settings (ADM-24).
func (s *Service) GetSystemSettings(ctx context.Context, actor *auth.Actor) (*SystemSettings, error) {
	if err := auth.Authorize(actor, "admin_settings:view", ""); err != nil {
		return nil, err
	}
	return s.loadSystemSettings(ctx)
}

// UpdateSystemSettings validates and updates system settings with a mandatory reason and audit log (ADM-24).
func (s *Service) UpdateSystemSettings(ctx context.Context, actor *auth.Actor, in SystemSettingsInput, meta system.AuditMeta) (*SystemSettings, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan perubahan pengaturan sistem wajib diisi.")
	}

	before, err := s.loadSystemSettings(ctx)
	if err != nil {
		return nil, err
	}
	after := *before

	if in.Timezone != nil {
		v := strings.TrimSpace(*in.Timezone)
		if v == "" {
			return nil, shared.BadRequest("Zona waktu tidak boleh kosong.")
		}
		if _, err := time.LoadLocation(v); err != nil {
			return nil, shared.BadRequest("Zona waktu tidak valid (contoh: Asia/Jakarta, Asia/Makassar, Asia/Jayapura).")
		}
		after.Timezone = v
	}
	if in.DateFormat != nil {
		v := strings.TrimSpace(*in.DateFormat)
		if v != "DD-MM-YYYY" && v != "DD/MM/YYYY" && v != "YYYY-MM-DD" && v != "DD MMM YYYY" {
			return nil, shared.BadRequest("Format tanggal tidak valid.")
		}
		after.DateFormat = v
	}
	if in.NumberFormat != nil {
		v := strings.TrimSpace(*in.NumberFormat)
		if v != "id-ID" && v != "en-US" {
			return nil, shared.BadRequest("Format angka tidak valid (pilihan: id-ID atau en-US).")
		}
		after.NumberFormat = v
	}
	if in.SessionTtlMinutes != nil {
		if *in.SessionTtlMinutes < 15 || *in.SessionTtlMinutes > 43200 {
			return nil, shared.BadRequest("TTL sesi harus antara 15 hingga 43200 menit.")
		}
		after.SessionTtlMinutes = *in.SessionTtlMinutes
	}
	if in.PasswordMinLength != nil {
		if *in.PasswordMinLength < 8 || *in.PasswordMinLength > 128 {
			return nil, shared.BadRequest("Panjang minimum kata sandi harus antara 8 hingga 128 karakter.")
		}
		after.PasswordMinLength = *in.PasswordMinLength
	}
	if in.PasswordRequireUpper != nil {
		after.PasswordRequireUpper = *in.PasswordRequireUpper
	}
	if in.PasswordRequireDigit != nil {
		after.PasswordRequireDigit = *in.PasswordRequireDigit
	}
	if in.UploadMaxBytes != nil {
		if *in.UploadMaxBytes < 1024 || *in.UploadMaxBytes > 100*1024*1024 {
			return nil, shared.BadRequest("Batas ukuran unggah harus antara 1 KB hingga 100 MB.")
		}
		after.UploadMaxBytes = *in.UploadMaxBytes
	}
	if in.UploadAllowedMimeTypes != nil {
		if len(in.UploadAllowedMimeTypes) == 0 {
			return nil, shared.BadRequest("Daftar MIME type yang diizinkan tidak boleh kosong.")
		}
		cleaned := make([]string, 0, len(in.UploadAllowedMimeTypes))
		for _, m := range in.UploadAllowedMimeTypes {
			norm := normalizeMimeType(m)
			if norm == "" {
				return nil, shared.BadRequest("MIME type tidak valid.")
			}
			cleaned = append(cleaned, norm)
		}
		after.UploadAllowedMimeTypes = cleaned
	}

	entries := []struct {
		key  string
		val  any
		desc string
	}{
		{SettingTimezone, after.Timezone, "Zona waktu aplikasi"},
		{SettingDateFormat, after.DateFormat, "Format tampilan tanggal"},
		{SettingNumberFormat, after.NumberFormat, "Format tampilan angka"},
		{SettingSessionTTLMinutes, after.SessionTtlMinutes, "Masa berlaku sesi (menit)"},
		{SettingPasswordMinLength, after.PasswordMinLength, "Panjang minimum kata sandi"},
		{SettingPasswordRequireUpper, after.PasswordRequireUpper, "Wajib huruf kapital pada kata sandi"},
		{SettingPasswordRequireDigit, after.PasswordRequireDigit, "Wajib angka pada kata sandi"},
		{SettingUploadMaxBytes, after.UploadMaxBytes, "Batas ukuran unggah lampiran (byte)"},
		{SettingUploadAllowedMimeTypes, after.UploadAllowedMimeTypes, "Daftar MIME type lampiran yang diizinkan"},
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi pengaturan sistem.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	for _, e := range entries {
		raw, err := json.Marshal(e.val)
		if err != nil {
			return nil, shared.Internal("Gagal memformat nilai pengaturan sistem.", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO system_setting (key, value, description, updated_by, updated_at)
			VALUES ($1, $2, $3, $4, now())
			ON CONFLICT (key) DO UPDATE SET
				value = EXCLUDED.value,
				description = EXCLUDED.description,
				updated_by = EXCLUDED.updated_by,
				updated_at = now()
		`, e.key, raw, e.desc, actor.ID); err != nil {
			return nil, shared.Internal("Gagal menyimpan pengaturan sistem.", err)
		}
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "system_setting.updated", "system_setting", nil, nil, before, after, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit pengaturan sistem.", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan pengaturan sistem.", err)
	}
	return &after, nil
}

// UserDefaults represents stored and resolved default branch/warehouse values (ADM-23).
type UserDefaults struct {
	UserID              string  `json:"userId"`
	DefaultBranchID     *string `json:"defaultBranchId"`
	DefaultWarehouseID  *string `json:"defaultWarehouseId"`
	ResolvedBranchID    string  `json:"resolvedBranchId"`
	ResolvedWarehouseID *string `json:"resolvedWarehouseId"`
	BranchSource        string  `json:"branchSource"`
	WarehouseSource     string  `json:"warehouseSource"`
}

// GetUserDefaults resolves branch and warehouse defaults in order:
// source -> session -> user_default -> first branch / default warehouse of branch (ADM-23).
func (s *Service) GetUserDefaults(ctx context.Context, actor *auth.Actor, sourceBranch, sourceWH, sessionBranch, sessionWH string) (*UserDefaults, error) {
	if err := auth.Authorize(actor, "", ""); err != nil {
		return nil, err
	}

	var defBranch, defWH *string
	err := s.pool.QueryRow(ctx, `
		SELECT default_branch_id, default_warehouse_id
		FROM user_default
		WHERE user_id = $1
	`, actor.ID).Scan(&defBranch, &defWH)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.Internal("Gagal membaca default pengguna.", err)
	}

	out := &UserDefaults{
		UserID:             actor.ID,
		DefaultBranchID:    defBranch,
		DefaultWarehouseID: defWH,
		BranchSource:       "none",
		WarehouseSource:    "none",
	}

	switch {
	case strings.TrimSpace(sourceBranch) != "" && actor.HasBranch(strings.TrimSpace(sourceBranch)):
		out.ResolvedBranchID = strings.TrimSpace(sourceBranch)
		out.BranchSource = "source"
	case strings.TrimSpace(sessionBranch) != "" && actor.HasBranch(strings.TrimSpace(sessionBranch)):
		out.ResolvedBranchID = strings.TrimSpace(sessionBranch)
		out.BranchSource = "session"
	case defBranch != nil && *defBranch != "" && actor.HasBranch(*defBranch):
		out.ResolvedBranchID = *defBranch
		out.BranchSource = "user_default"
	case len(actor.BranchIDs) > 0:
		out.ResolvedBranchID = actor.BranchIDs[0]
		out.BranchSource = "first_branch"
	}

	switch {
	case strings.TrimSpace(sourceWH) != "":
		wh := strings.TrimSpace(sourceWH)
		out.ResolvedWarehouseID = &wh
		out.WarehouseSource = "source"
	case strings.TrimSpace(sessionWH) != "":
		wh := strings.TrimSpace(sessionWH)
		out.ResolvedWarehouseID = &wh
		out.WarehouseSource = "session"
	case defWH != nil && *defWH != "":
		wh := *defWH
		out.ResolvedWarehouseID = &wh
		out.WarehouseSource = "user_default"
	case out.ResolvedBranchID != "":
		var branchWH *string
		err := s.pool.QueryRow(ctx, `SELECT default_warehouse_id FROM branch WHERE id = $1`, out.ResolvedBranchID).Scan(&branchWH)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.Internal("Gagal membaca gudang default cabang.", err)
		}
		if branchWH != nil && *branchWH != "" {
			out.ResolvedWarehouseID = branchWH
			out.WarehouseSource = "branch_default"
		}
	}

	return out, nil
}

// UpdateUserDefaults persists a user's default branch and warehouse preferences (ADM-23).
func (s *Service) UpdateUserDefaults(ctx context.Context, actor *auth.Actor, defaultBranchID, defaultWarehouseID *string, meta system.AuditMeta) (*UserDefaults, error) {
	if err := auth.Authorize(actor, "", ""); err != nil {
		return nil, err
	}

	var branchPtr, whPtr *string
	if defaultBranchID != nil {
		b := strings.TrimSpace(*defaultBranchID)
		if b != "" {
			if !actor.HasBranch(b) {
				return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
			}
			branchPtr = &b
		}
	}
	if defaultWarehouseID != nil {
		w := strings.TrimSpace(*defaultWarehouseID)
		if w != "" {
			var whBranchID string
			err := s.pool.QueryRow(ctx, `SELECT branch_id FROM warehouse WHERE id = $1`, w).Scan(&whBranchID)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nil, shared.NotFound("Gudang tidak ditemukan.")
				}
				return nil, shared.Internal("Gagal memeriksa gudang default.", err)
			}
			if !actor.HasBranch(whBranchID) {
				return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang gudang ini.")
			}
			if branchPtr != nil && *branchPtr != whBranchID {
				return nil, shared.BadRequest("Gudang default tidak berada pada cabang default yang dipilih.")
			}
			whPtr = &w
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi simpan default pengguna.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var prevBranch, prevWH *string
	err = tx.QueryRow(ctx, `
		SELECT default_branch_id, default_warehouse_id
		FROM user_default
		WHERE user_id = $1
		FOR UPDATE
	`, actor.ID).Scan(&prevBranch, &prevWH)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.Internal("Gagal membaca default pengguna sebelumnya.", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO user_default (user_id, default_branch_id, default_warehouse_id, updated_by, updated_at)
		VALUES ($1, $2, $3, $4, now())
		ON CONFLICT (user_id) DO UPDATE SET
			default_branch_id = EXCLUDED.default_branch_id,
			default_warehouse_id = EXCLUDED.default_warehouse_id,
			updated_by = EXCLUDED.updated_by,
			updated_at = now()
	`, actor.ID, branchPtr, whPtr, actor.ID); err != nil {
		return nil, shared.Internal("Gagal menyimpan default pengguna.", err)
	}

	entityID := actor.ID
	before := map[string]any{"defaultBranchId": prevBranch, "defaultWarehouseId": prevWH}
	after := map[string]any{"defaultBranchId": branchPtr, "defaultWarehouseId": whPtr}
	if err := system.WriteAuditTx(ctx, tx, actor, "user_default.updated", "user_default", &entityID, branchPtr, before, after, "Pembaruan default pengguna", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit default pengguna.", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan default pengguna.", err)
	}
	return s.GetUserDefaults(ctx, actor, "", "", "", "")
}
