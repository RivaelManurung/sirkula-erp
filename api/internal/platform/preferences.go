package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

const (
	SettingAccentColor   = "accentColor"
	SettingLogoFile      = "companyLogoFile"
	SettingLogoMimeType  = "companyLogoMimeType"
	SettingLogoUpdatedAt = "companyLogoUpdatedAt"

	MaxCompanyLogoBytes = 1024 * 1024 // 1 MB
	MaxCompanyLogoDim   = 2048
)

var AllowedAccentColors = []string{"indigo", "blue", "teal", "emerald", "slate", "amber"}
var AllowedTableDensities = []string{"compact", "normal", "comfortable"}

var hexColor = regexp.MustCompile(`^#[0-9a-f]{6}$`)

func isAllowedAccentColor(v string) bool {
	if hexColor.MatchString(v) {
		return true
	}
	for _, c := range AllowedAccentColors {
		if c == v {
			return true
		}
	}
	return false
}

func isAllowedTableDensity(v string) bool {
	for _, d := range AllowedTableDensities {
		if d == v {
			return true
		}
	}
	return false
}

type CompanyPreferences struct {
	AccentColor         string   `json:"accentColor"`
	AllowedAccentColors []string `json:"allowedAccentColors"`
	HasLogo             bool     `json:"hasLogo"`
	LogoURL             *string  `json:"logoUrl"`
	LogoMimeType        *string  `json:"logoMimeType"`
	LogoUpdatedAt       *string  `json:"logoUpdatedAt"`
}

type CompanyPreferencesInput struct {
	AccentColor string `json:"accentColor"`
	Reason      string `json:"reason"`
}

type UserPreferences struct {
	TableDensity         string   `json:"tableDensity"`
	HiddenDashboardCards []string `json:"hiddenDashboardCards"`
}

type UserPreferencesInput struct {
	TableDensity         *string   `json:"tableDensity"`
	HiddenDashboardCards *[]string `json:"hiddenDashboardCards"`
}

func (s *Service) readSettingString(ctx context.Context, key string) (string, bool) {
	var raw json.RawMessage
	if err := s.pool.QueryRow(ctx, `SELECT value FROM system_setting WHERE key = $1`, key).Scan(&raw); err != nil {
		return "", false
	}
	var val string
	if err := json.Unmarshal(raw, &val); err != nil {
		return "", false
	}
	return val, true
}

func (s *Service) upsertSettingStringTx(ctx context.Context, tx pgx.Tx, key, val, desc, actorID string) error {
	raw, err := json.Marshal(val)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO system_setting (key, value, description, updated_by, updated_at)
		VALUES ($1, $2::jsonb, $3, $4, now())
		ON CONFLICT (key) DO UPDATE SET
			value = EXCLUDED.value,
			description = EXCLUDED.description,
			updated_by = EXCLUDED.updated_by,
			updated_at = now()
	`, key, string(raw), desc, actorID)
	return err
}

// GetCompanyPreferences returns display preferences readable by any authenticated user (A2).
func (s *Service) GetCompanyPreferences(ctx context.Context, actor *auth.Actor) (*CompanyPreferences, error) {
	if err := auth.Authorize(actor, "", ""); err != nil {
		return nil, err
	}
	accent := "indigo"
	if v, ok := s.readSettingString(ctx, SettingAccentColor); ok && isAllowedAccentColor(v) {
		accent = v
	}
	out := &CompanyPreferences{
		AccentColor:         accent,
		AllowedAccentColors: append([]string{}, AllowedAccentColors...),
		HasLogo:             false,
	}
	if fileName, ok := s.readSettingString(ctx, SettingLogoFile); ok && strings.TrimSpace(fileName) != "" {
		fullPath := filepath.Join(s.uploadDir, filepath.Base(fileName))
		if info, err := os.Stat(fullPath); err == nil && !info.IsDir() {
			url := "/api/preferences/company/logo"
			out.HasLogo = true
			out.LogoURL = &url
			if mime, ok := s.readSettingString(ctx, SettingLogoMimeType); ok && mime != "" {
				out.LogoMimeType = &mime
			}
			if upd, ok := s.readSettingString(ctx, SettingLogoUpdatedAt); ok && upd != "" {
				out.LogoUpdatedAt = &upd
			}
		}
	}
	return out, nil
}

// UpdateCompanyPreferences updates company accent color (admin_settings:create only, A2).
func (s *Service) UpdateCompanyPreferences(ctx context.Context, actor *auth.Actor, in CompanyPreferencesInput, meta system.AuditMeta) (*CompanyPreferences, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	accent := strings.TrimSpace(strings.ToLower(in.AccentColor))
	if !isAllowedAccentColor(accent) {
		return nil, shared.BadRequest("Warna aksen tidak valid. Pilih salah satu: " + strings.Join(AllowedAccentColors, ", ") + ", atau kode warna seperti #0f766e.")
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		reason = "Pembaruan preferensi tampilan"
	}

	prev, err := s.GetCompanyPreferences(ctx, actor)
	if err != nil {
		return nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi preferensi perusahaan.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := s.upsertSettingStringTx(ctx, tx, SettingAccentColor, accent, "Warna aksen tampilan perusahaan", actor.ID); err != nil {
		return nil, shared.Internal("Gagal menyimpan warna aksen perusahaan.", err)
	}
	entityID := SettingAccentColor
	if err := system.WriteAuditTx(ctx, tx, actor, "company_preferences.updated", "system_setting", &entityID, nil,
		map[string]any{"accentColor": prev.AccentColor},
		map[string]any{"accentColor": accent},
		reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit preferensi perusahaan.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan preferensi perusahaan.", err)
	}
	return s.GetCompanyPreferences(ctx, actor)
}

func validateLogoImage(data []byte) (mimeType, ext string, err error) {
	if len(data) == 0 {
		return "", "", shared.BadRequest("File logo tidak boleh kosong.")
	}
	if len(data) > MaxCompanyLogoBytes {
		return "", "", shared.BadRequest("Ukuran logo melebihi batas maksimum 1 MB.")
	}
	// Check magic bytes AND decode image config to block disguised SVG/HTML/text files.
	switch {
	case bytes.HasPrefix(data, []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}):
		cfg, decErr := png.DecodeConfig(bytes.NewReader(data))
		if decErr != nil {
			return "", "", shared.BadRequest("Isi file PNG tidak valid.")
		}
		if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxCompanyLogoDim || cfg.Height > MaxCompanyLogoDim {
			return "", "", shared.BadRequest("Dimensi logo PNG harus antara 1x1 sampai 2048x2048 piksel.")
		}
		return "image/png", ".png", nil
	case bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}):
		cfg, decErr := jpeg.DecodeConfig(bytes.NewReader(data))
		if decErr != nil {
			return "", "", shared.BadRequest("Isi file JPEG tidak valid.")
		}
		if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxCompanyLogoDim || cfg.Height > MaxCompanyLogoDim {
			return "", "", shared.BadRequest("Dimensi logo JPEG harus antara 1x1 sampai 2048x2048 piksel.")
		}
		return "image/jpeg", ".jpg", nil
	default:
		return "", "", shared.BadRequest("Logo harus berupa file gambar PNG atau JPEG yang valid.")
	}
}

// UploadCompanyLogo validates and stores a custom company logo (admin_settings:create only, A2).
func (s *Service) UploadCompanyLogo(ctx context.Context, actor *auth.Actor, data []byte, meta system.AuditMeta) (*CompanyPreferences, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	mimeType, ext, err := validateLogoImage(data)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(s.uploadDir, 0o755); err != nil {
		return nil, shared.Internal("Gagal menyiapkan direktori unggahan logo.", err)
	}
	oldFile, _ := s.readSettingString(ctx, SettingLogoFile)
	storedName := "company-logo-" + shared.NewID("lg") + ext
	fullPath := filepath.Join(s.uploadDir, storedName)
	if err := os.WriteFile(fullPath, data, 0o600); err != nil {
		return nil, shared.Internal("Gagal menyimpan file logo perusahaan.", err)
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		_ = os.Remove(fullPath)
		return nil, shared.Internal("Gagal memulai transaksi simpan logo.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := s.upsertSettingStringTx(ctx, tx, SettingLogoFile, storedName, "Nama file logo perusahaan", actor.ID); err != nil {
		_ = os.Remove(fullPath)
		return nil, shared.Internal("Gagal menyimpan metadata logo.", err)
	}
	if err := s.upsertSettingStringTx(ctx, tx, SettingLogoMimeType, mimeType, "Tipe MIME logo perusahaan", actor.ID); err != nil {
		_ = os.Remove(fullPath)
		return nil, shared.Internal("Gagal menyimpan tipe MIME logo.", err)
	}
	if err := s.upsertSettingStringTx(ctx, tx, SettingLogoUpdatedAt, nowStr, "Waktu pembaruan logo perusahaan", actor.ID); err != nil {
		_ = os.Remove(fullPath)
		return nil, shared.Internal("Gagal menyimpan waktu pembaruan logo.", err)
	}
	entityID := SettingLogoFile
	if err := system.WriteAuditTx(ctx, tx, actor, "company_logo.updated", "system_setting", &entityID, nil,
		map[string]any{"logoFile": oldFile},
		map[string]any{"logoMimeType": mimeType, "sizeBytes": len(data)},
		"Unggah logo perusahaan", meta); err != nil {
		_ = os.Remove(fullPath)
		return nil, shared.Internal("Gagal mencatat audit unggah logo.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		_ = os.Remove(fullPath)
		return nil, shared.Internal("Gagal menyimpan perubahan logo perusahaan.", err)
	}
	if oldFile != "" && filepath.Base(oldFile) != storedName {
		_ = os.Remove(filepath.Join(s.uploadDir, filepath.Base(oldFile)))
	}
	return s.GetCompanyPreferences(ctx, actor)
}

// GetCompanyLogo returns the raw bytes and MIME type of the uploaded company logo (A2).
func (s *Service) GetCompanyLogo(ctx context.Context, actor *auth.Actor) (data []byte, mimeType string, err error) {
	if err := auth.Authorize(actor, "", ""); err != nil {
		return nil, "", err
	}
	fileName, ok := s.readSettingString(ctx, SettingLogoFile)
	if !ok || strings.TrimSpace(fileName) == "" {
		return nil, "", shared.NotFound("Logo perusahaan belum diunggah.")
	}
	fullPath := filepath.Join(s.uploadDir, filepath.Base(fileName))
	data, err = os.ReadFile(fullPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, "", shared.NotFound("Logo perusahaan tidak ditemukan.")
		}
		return nil, "", shared.Internal("Gagal membaca logo perusahaan.", err)
	}
	mimeType, _ = s.readSettingString(ctx, SettingLogoMimeType)
	if mimeType != "image/png" && mimeType != "image/jpeg" {
		mimeType = "application/octet-stream"
	}
	return data, mimeType, nil
}

// DeleteCompanyLogo removes the custom company logo (admin_settings:create only, A2).
func (s *Service) DeleteCompanyLogo(ctx context.Context, actor *auth.Actor, meta system.AuditMeta) (*CompanyPreferences, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	oldFile, _ := s.readSettingString(ctx, SettingLogoFile)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi hapus logo.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `DELETE FROM system_setting WHERE key IN ($1, $2, $3)`, SettingLogoFile, SettingLogoMimeType, SettingLogoUpdatedAt); err != nil {
		return nil, shared.Internal("Gagal menghapus metadata logo.", err)
	}
	entityID := SettingLogoFile
	if err := system.WriteAuditTx(ctx, tx, actor, "company_logo.deleted", "system_setting", &entityID, nil,
		map[string]any{"logoFile": oldFile}, nil, "Hapus logo perusahaan", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit hapus logo.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan penghapusan logo.", err)
	}
	if oldFile != "" {
		_ = os.Remove(filepath.Join(s.uploadDir, filepath.Base(oldFile)))
	}
	return s.GetCompanyPreferences(ctx, actor)
}

// GetUserPreferences returns the current user's display preferences (A2).
func (s *Service) GetUserPreferences(ctx context.Context, actor *auth.Actor) (*UserPreferences, error) {
	if err := auth.Authorize(actor, "", ""); err != nil {
		return nil, err
	}
	out := &UserPreferences{
		TableDensity:         "normal",
		HiddenDashboardCards: []string{},
	}
	var rawCards json.RawMessage
	err := s.pool.QueryRow(ctx, `
		SELECT table_density, hidden_dashboard_cards
		FROM user_preference
		WHERE user_id = $1
	`, actor.ID).Scan(&out.TableDensity, &rawCards)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca preferensi pengguna.", err)
	}
	if !isAllowedTableDensity(out.TableDensity) {
		out.TableDensity = "normal"
	}
	var cards []string
	if err := json.Unmarshal(rawCards, &cards); err == nil && cards != nil {
		out.HiddenDashboardCards = cards
	}
	return out, nil
}

// UpdateUserPreferences updates the current user's display preferences (A2).
func (s *Service) UpdateUserPreferences(ctx context.Context, actor *auth.Actor, in UserPreferencesInput) (*UserPreferences, error) {
	if err := auth.Authorize(actor, "", ""); err != nil {
		return nil, err
	}
	cur, err := s.GetUserPreferences(ctx, actor)
	if err != nil {
		return nil, err
	}
	density := cur.TableDensity
	if in.TableDensity != nil {
		d := strings.TrimSpace(strings.ToLower(*in.TableDensity))
		if !isAllowedTableDensity(d) {
			return nil, shared.BadRequest("Kepadatan tabel tidak valid. Pilih: compact, normal, atau comfortable.")
		}
		density = d
	}
	cards := cur.HiddenDashboardCards
	if in.HiddenDashboardCards != nil {
		if len(*in.HiddenDashboardCards) > 30 {
			return nil, shared.BadRequest("Daftar kartu Beranda yang disembunyikan terlalu panjang (maks. 30).")
		}
		seen := map[string]struct{}{}
		cleaned := make([]string, 0, len(*in.HiddenDashboardCards))
		for _, c := range *in.HiddenDashboardCards {
			id := strings.TrimSpace(c)
			if id == "" || len(id) > 64 {
				return nil, shared.BadRequest("ID kartu Beranda tidak valid.")
			}
			if _, ok := seen[id]; ok {
				continue
			}
			seen[id] = struct{}{}
			cleaned = append(cleaned, id)
		}
		cards = cleaned
	}
	rawCards, err := json.Marshal(cards)
	if err != nil {
		return nil, shared.Internal("Gagal mengkodekan preferensi kartu Beranda.", err)
	}
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO user_preference (user_id, table_density, hidden_dashboard_cards, updated_at)
		VALUES ($1, $2, $3::jsonb, now())
		ON CONFLICT (user_id) DO UPDATE SET
			table_density = EXCLUDED.table_density,
			hidden_dashboard_cards = EXCLUDED.hidden_dashboard_cards,
			updated_at = now()
	`, actor.ID, density, string(rawCards)); err != nil {
		return nil, shared.Internal("Gagal menyimpan preferensi pengguna.", err)
	}
	return &UserPreferences{
		TableDensity:         density,
		HiddenDashboardCards: cards,
	}, nil
}

// ListSeedMarkers returns persisted seed-demo idempotency markers for a given list path (C8).
func (s *Service) ListSeedMarkers(ctx context.Context, actor *auth.Actor, listPath string) (map[string]string, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	listPath = strings.TrimSpace(listPath)
	if listPath == "" {
		return nil, shared.BadRequest("Parameter alamat daftar wajib diisi.")
	}
	rows, err := s.pool.Query(ctx, `SELECT marker, doc_id FROM seed_marker WHERE list_path = $1`, listPath)
	if err != nil {
		return nil, shared.Internal("Gagal membaca penanda seed.", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var m, id string
		if err := rows.Scan(&m, &id); err != nil {
			return nil, shared.Internal("Gagal memindai penanda seed.", err)
		}
		out[m] = id
	}
	return out, rows.Err()
}

// UpsertSeedMarker saves a seed-demo idempotency marker without polluting document notes (C8).
func (s *Service) UpsertSeedMarker(ctx context.Context, actor *auth.Actor, listPath, marker, docID string) error {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return err
	}
	listPath = strings.TrimSpace(listPath)
	marker = strings.TrimSpace(marker)
	docID = strings.TrimSpace(docID)
	if listPath == "" || marker == "" || docID == "" {
		return shared.BadRequest("Alamat daftar, penanda, dan dokumen wajib diisi.")
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO seed_marker (list_path, marker, doc_id, created_at)
		VALUES ($1, $2, $3, now())
		ON CONFLICT (list_path, marker) DO UPDATE SET doc_id = EXCLUDED.doc_id
	`, listPath, marker, docID)
	if err != nil {
		return shared.Internal("Gagal menyimpan penanda seed.", err)
	}
	return nil
}
