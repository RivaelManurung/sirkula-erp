package db

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"sirkula/api/internal/auth"
)

type SeedOptions struct {
	AdminName     string
	AdminEmail    string
	AdminPassword string
}

// SeedF0 inserts idempotent F0 baseline data (company, branches, 12 PRD roles, periods, doc_counter, unverified Lampiran A config, initial admin).
func SeedCore(ctx context.Context, connStr string, opts SeedOptions) error {
	if strings.TrimSpace(opts.AdminEmail) == "" || strings.TrimSpace(opts.AdminPassword) == "" {
		return fmt.Errorf("SEED_ADMIN_EMAIL dan SEED_ADMIN_PASSWORD wajib diisi")
	}

	pool, err := OpenPool(ctx, connStr)
	if err != nil {
		return err
	}
	defer pool.Close()

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 1. Company profile (ADM-05)
	if _, err := tx.Exec(ctx, `
		INSERT INTO company (id, name, legal_name, npwp, is_pkp, tax_regime, address, base_currency, fiscal_year_start_month)
		VALUES ('default', 'Sirkula Nusantara', 'PT Sirkula Nusantara', '', true, 'umum', 'Jakarta', 'IDR', 1)
		ON CONFLICT (id) DO NOTHING
	`); err != nil {
		return fmt.Errorf("seed company: %w", err)
	}

	// 2. Branches (MD-01)
	branches := []struct {
		id, code, name, address, series string
	}{
		{"branch-jkt", "JKT", "Cabang Jakarta", "Jl. Sudirman No. 1, Jakarta", "JKT"},
		{"branch-sby", "SBY", "Cabang Surabaya", "Jl. Basuki Rahmat No. 10, Surabaya", "SBY"},
	}
	for _, b := range branches {
		if _, err := tx.Exec(ctx, `
			INSERT INTO branch (id, code, name, address, doc_series, active)
			VALUES ($1, $2, $3, $4, $5, true)
			ON CONFLICT (id) DO NOTHING
		`, b.id, b.code, b.name, b.address, b.series); err != nil {
			return fmt.Errorf("seed branch %s: %w", b.code, err)
		}
	}

	// 3. 12 PRD §2 roles + permissions (ADM-02)
	for _, r := range auth.DefaultRoles {
		roleID := "role-" + r.Code
		if _, err := tx.Exec(ctx, `
			INSERT INTO role (id, code, name, description, is_system)
			VALUES ($1, $2, $3, $4, true)
			ON CONFLICT (id) DO NOTHING
		`, roleID, r.Code, r.Name, r.Description); err != nil {
			return fmt.Errorf("seed role %s: %w", r.Code, err)
		}
		for res, codes := range r.Permissions {
			for _, action := range auth.ExpandPermissionCodes(codes) {
				permID := fmt.Sprintf("perm-%s-%s-%s", r.Code, res, action)
				if _, err := tx.Exec(ctx, `
					INSERT INTO role_permission (id, role_id, resource, action)
					VALUES ($1, $2, $3, $4)
					ON CONFLICT (role_id, resource, action) DO NOTHING
				`, permID, roleID, res, action); err != nil {
					return fmt.Errorf("seed permission %s:%s: %w", res, action, err)
				}
			}
		}
		for _, ep := range r.ExtraPermissions {
			permID := fmt.Sprintf("perm-%s-%s-%s", r.Code, ep.Resource, ep.Action)
			if _, err := tx.Exec(ctx, `
				INSERT INTO role_permission (id, role_id, resource, action)
				VALUES ($1, $2, $3, $4)
				ON CONFLICT (role_id, resource, action) DO NOTHING
			`, permID, roleID, ep.Resource, ep.Action); err != nil {
				return fmt.Errorf("seed extra permission %s:%s: %w", ep.Resource, ep.Action, err)
			}
		}
	}

	// 4. Accounting periods (ADM-08)
	now := time.Now().UTC()
	curCode := now.Format("2006-01")
	curStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	curEnd := curStart.AddDate(0, 1, -1)
	if _, err := tx.Exec(ctx, `
		INSERT INTO accounting_period (id, code, name, start_date, end_date, status)
		VALUES ($1, $2, $3, $4, $5, 'open')
		ON CONFLICT (code) DO NOTHING
	`, "period-"+curCode, curCode, "Periode "+curCode, curStart.Format("2006-01-02"), curEnd.Format("2006-01-02")); err != nil {
		return fmt.Errorf("seed current period: %w", err)
	}
	// Ensure 2026-12 period also exists for repeatable tests
	if _, err := tx.Exec(ctx, `
		INSERT INTO accounting_period (id, code, name, start_date, end_date, status)
		VALUES ('period-2026-12', '2026-12', 'Desember 2026', '2026-12-01', '2026-12-31', 'open')
		ON CONFLICT (code) DO NOTHING
	`); err != nil {
		return fmt.Errorf("seed 2026-12 period: %w", err)
	}

	// 5. Default doc_counter for DOC_TEST (ADM-06)
	for _, b := range branches {
		counterID := fmt.Sprintf("ctr-DOC_TEST-%s-2612", b.code)
		if _, err := tx.Exec(ctx, `
			INSERT INTO doc_counter (id, doc_type, branch_id, period, prefix, next_seq, padding, format)
			VALUES ($1, 'DOC_TEST', $2, '2612', 'DOC', 1, 4, '{PREFIX}-{SERIES}-{PERIOD}-{SEQ}')
			ON CONFLICT (doc_type, branch_id, period) DO NOTHING
		`, counterID, b.id); err != nil {
			return fmt.Errorf("seed doc_counter: %w", err)
		}
	}

	// 6. Unverified Lampiran A config entries (effective-dated, verified=false)
	configs := []struct {
		id, category, key, label, effectiveFrom, legalBasis, note string
		value                                                     map[string]any
	}{
		{
			id:            "cfg-ppn-2025",
			category:      "tax",
			key:           "ppn_default",
			label:         "Tarif PPN & DPP Nilai Lain",
			effectiveFrom: "2025-01-01",
			legalBasis:    "PMK 131/2024",
			note:          "Belum diverifikasi ulang dari pasal asli (Lampiran A V-04).",
			value:         map[string]any{"rate_percent": "12", "dpp_numerator": 11, "dpp_denominator": 12},
		},
		{
			id:            "cfg-pdp-pp33",
			category:      "compliance",
			key:           "pp_33_2026_effective",
			label:         "Tanggal berlaku PP 33/2026 (UU PDP)",
			effectiveFrom: "2027-01-16",
			legalBasis:    "PP 33/2026",
			note:          "Sumber sekunder menyebut 15 atau 16 Jan 2027; teks resmi belum dibaca (Lampiran A V-16).",
			value:         map[string]any{"status": "belum_diverifikasi", "incident_notify_hours": 72},
		},
		{
			id:            "cfg-retensi-dokumen",
			category:      "compliance",
			key:           "document_retention_years",
			label:         "Masa retensi dokumen pembukuan",
			effectiveFrom: "2025-01-01",
			legalBasis:    "UU KUP Ps. 28(11) & UU 8/1997 Ps. 11",
			note:          "Frasa dokumen elektronik perlu dikonfirmasi (Lampiran A V-17).",
			value:         map[string]any{"years": 10},
		},
	}
	for _, c := range configs {
		valBytes, _ := json.Marshal(c.value)
		if _, err := tx.Exec(ctx, `
			INSERT INTO app_config (id, category, key, label, value, effective_from, legal_basis, verified, note)
			VALUES ($1, $2, $3, $4, $5, $6, $7, false, $8)
			ON CONFLICT (category, key, effective_from) DO NOTHING
		`, c.id, c.category, c.key, c.label, valBytes, c.effectiveFrom, c.legalBasis, c.note); err != nil {
			return fmt.Errorf("seed app_config %s: %w", c.key, err)
		}
	}

	// 7. Initial admin user (idempotent)
	adminName := strings.TrimSpace(opts.AdminName)
	if adminName == "" {
		adminName = "Admin Sirkula"
	}
	adminEmail := strings.ToLower(strings.TrimSpace(opts.AdminEmail))
	hash, err := auth.HashPassword(opts.AdminPassword)
	if err != nil {
		return fmt.Errorf("hash sandi admin: %w", err)
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO app_user (id, name, email, password_hash, active)
		VALUES ('user-admin', $1, $2, $3, true)
		ON CONFLICT (email) DO NOTHING
	`, adminName, adminEmail, hash)
	if err != nil {
		return fmt.Errorf("seed admin user: %w", err)
	}

	// Assign roles (admin_sistem, pemilik, akuntan) and all branches only when admin user is newly created (REV-A15)
	if tag.RowsAffected() == 1 {
		for _, rCode := range []string{"admin_sistem", "pemilik", "akuntan"} {
			if _, err := tx.Exec(ctx, `
				INSERT INTO user_role (user_id, role_id, assigned_by)
				VALUES ('user-admin', $1, 'seed')
				ON CONFLICT (user_id, role_id) DO NOTHING
			`, "role-"+rCode); err != nil {
				return fmt.Errorf("seed admin role %s: %w", rCode, err)
			}
		}
		for _, b := range branches {
			if _, err := tx.Exec(ctx, `
				INSERT INTO user_branch (user_id, branch_id, assigned_by)
				VALUES ('user-admin', $1, 'seed')
				ON CONFLICT (user_id, branch_id) DO NOTHING
			`, b.id); err != nil {
				return fmt.Errorf("seed admin branch %s: %w", b.code, err)
			}
		}
	}

	return tx.Commit(ctx)
}
