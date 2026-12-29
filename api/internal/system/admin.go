package system

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

type Service struct {
	pool             *pgxpool.Pool
	authSvc          *auth.Service
	backupDir        string
	backupPassphrase string
}

func NewService(pool *pgxpool.Pool, authSvc *auth.Service, backupDir, backupPassphrase string) *Service {
	if backupDir == "" {
		backupDir = "./backups"
	}
	return &Service{
		pool:             pool,
		authSvc:          authSvc,
		backupDir:        backupDir,
		backupPassphrase: backupPassphrase,
	}
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// --- Company (ADM-05) ---

type Company struct {
	ID                   string    `json:"id"`
	Name                 string    `json:"name"`
	LegalName            string    `json:"legalName"`
	NPWP                 *string   `json:"npwp"`
	IsPKP                bool      `json:"isPkp"`
	TaxRegime            string    `json:"taxRegime"`
	Address              *string   `json:"address"`
	Phone                *string   `json:"phone"`
	Email                *string   `json:"email"`
	LogoURL              *string   `json:"logoUrl"`
	Letterhead           *string   `json:"letterhead"`
	BaseCurrency         string    `json:"baseCurrency"`
	FiscalYearStartMonth int       `json:"fiscalYearStartMonth"`
	UpdatedAt            time.Time `json:"updatedAt"`
	PosTaxCodeID         *string   `json:"posTaxCodeId"`
}

type CompanyBasic struct {
	ID                   string    `json:"id"`
	Name                 string    `json:"name"`
	LegalName            string    `json:"legalName"`
	IsPKP                bool      `json:"isPkp"`
	LogoURL              *string   `json:"logoUrl"`
	Letterhead           *string   `json:"letterhead"`
	BaseCurrency         string    `json:"baseCurrency"`
	FiscalYearStartMonth int       `json:"fiscalYearStartMonth"`
	UpdatedAt            time.Time `json:"updatedAt"`
}

func (s *Service) GetCompany(ctx context.Context, actor *auth.Actor) (any, error) {
	if err := auth.Authorize(actor, "", ""); err != nil {
		return nil, err
	}
	var c Company
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, legal_name, npwp, is_pkp, tax_regime, address, phone, email, logo_url, letterhead, base_currency, fiscal_year_start_month, updated_at, pos_tax_code_id
		FROM company WHERE id = 'default'
	`).Scan(&c.ID, &c.Name, &c.LegalName, &c.NPWP, &c.IsPKP, &c.TaxRegime, &c.Address, &c.Phone, &c.Email, &c.LogoURL, &c.Letterhead, &c.BaseCurrency, &c.FiscalYearStartMonth, &c.UpdatedAt, &c.PosTaxCodeID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Profil perusahaan belum diatur.")
		}
		return nil, shared.Internal("Gagal membaca profil perusahaan.", err)
	}
	if auth.Authorize(actor, "admin_settings:view", "") != nil {
		return &CompanyBasic{
			ID:                   c.ID,
			Name:                 c.Name,
			LegalName:            c.LegalName,
			IsPKP:                c.IsPKP,
			LogoURL:              c.LogoURL,
			Letterhead:           c.Letterhead,
			BaseCurrency:         c.BaseCurrency,
			FiscalYearStartMonth: c.FiscalYearStartMonth,
			UpdatedAt:            c.UpdatedAt,
		}, nil
	}
	return &c, nil
}

type UpdateCompanyInput struct {
	Name                 *string `json:"name"`
	LegalName            *string `json:"legalName"`
	NPWP                 *string `json:"npwp"`
	IsPKP                *bool   `json:"isPkp"`
	TaxRegime            *string `json:"taxRegime"`
	Address              *string `json:"address"`
	Phone                *string `json:"phone"`
	Email                *string `json:"email"`
	LogoURL              *string `json:"logoUrl"`
	Letterhead           *string `json:"letterhead"`
	BaseCurrency         *string `json:"baseCurrency"`
	FiscalYearStartMonth *int    `json:"fiscalYearStartMonth"`
	PosTaxCodeID         *string `json:"posTaxCodeId"`
	Reason               string  `json:"reason"`
}

func (s *Service) UpdateCompany(ctx context.Context, actor *auth.Actor, in UpdateCompanyInput, meta AuditMeta) (*Company, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var prev Company
	err = tx.QueryRow(ctx, `
		SELECT id, name, legal_name, npwp, is_pkp, tax_regime, address, phone, email, logo_url, letterhead, base_currency, fiscal_year_start_month, updated_at, pos_tax_code_id
		FROM company WHERE id = 'default' FOR UPDATE
	`).Scan(&prev.ID, &prev.Name, &prev.LegalName, &prev.NPWP, &prev.IsPKP, &prev.TaxRegime, &prev.Address, &prev.Phone, &prev.Email, &prev.LogoURL, &prev.Letterhead, &prev.BaseCurrency, &prev.FiscalYearStartMonth, &prev.UpdatedAt, &prev.PosTaxCodeID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca profil perusahaan.", err)
	}

	name := prev.Name
	if in.Name != nil {
		trimmed := strings.TrimSpace(*in.Name)
		if trimmed == "" {
			return nil, shared.BadRequest("Nama perusahaan tidak boleh kosong.")
		}
		name = trimmed
	}
	legalName := prev.LegalName
	if in.LegalName != nil {
		trimmed := strings.TrimSpace(*in.LegalName)
		if trimmed == "" {
			return nil, shared.BadRequest("Nama badan hukum tidak boleh kosong.")
		}
		legalName = trimmed
	}
	npwp := prev.NPWP
	if in.NPWP != nil {
		npwp = in.NPWP
	}
	isPKP := prev.IsPKP
	if in.IsPKP != nil {
		isPKP = *in.IsPKP
	}
	regime := prev.TaxRegime
	if in.TaxRegime != nil {
		if trimmed := strings.TrimSpace(*in.TaxRegime); trimmed != "" {
			regime = trimmed
		}
	}
	address := prev.Address
	if in.Address != nil {
		address = in.Address
	}
	phone := prev.Phone
	if in.Phone != nil {
		phone = in.Phone
	}
	email := prev.Email
	if in.Email != nil {
		email = in.Email
	}
	logoURL := prev.LogoURL
	if in.LogoURL != nil {
		logoURL = in.LogoURL
	}
	letterhead := prev.Letterhead
	if in.Letterhead != nil {
		letterhead = in.Letterhead
	}
	baseCurrency := prev.BaseCurrency
	if in.BaseCurrency != nil {
		if trimmed := strings.ToUpper(strings.TrimSpace(*in.BaseCurrency)); trimmed != "" {
			baseCurrency = trimmed
		}
	}
	fiscalMonth := prev.FiscalYearStartMonth
	if in.FiscalYearStartMonth != nil {
		if *in.FiscalYearStartMonth < 1 || *in.FiscalYearStartMonth > 12 {
			return nil, shared.BadRequest("Bulan awal tahun buku harus 1 sampai 12.")
		}
		fiscalMonth = *in.FiscalYearStartMonth
	}

	posTaxCode := prev.PosTaxCodeID
	if in.PosTaxCodeID != nil {
		posTaxCode = nil
		if id := strings.TrimSpace(*in.PosTaxCodeID); id != "" {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tax_code WHERE id = $1 AND active AND tax_kind = 'ppn')`, id).Scan(&ok); err != nil {
				return nil, shared.Internal("Gagal memeriksa kode pajak.", err)
			}
			if !ok {
				return nil, shared.BadRequest("Kode pajak kasir harus kode PPN yang aktif.")
			}
			posTaxCode = &id
		}
	}

	var updated Company
	err = tx.QueryRow(ctx, `
		UPDATE company
		SET name = $1, legal_name = $2, npwp = $3, is_pkp = $4, tax_regime = $5,
		    address = $6, phone = $7, email = $8, logo_url = $9, letterhead = $10,
		    base_currency = $11, fiscal_year_start_month = $12, updated_by = $13, updated_at = now(),
		    pos_tax_code_id = $14
		WHERE id = 'default'
		RETURNING id, name, legal_name, npwp, is_pkp, tax_regime, address, phone, email, logo_url, letterhead, base_currency, fiscal_year_start_month, updated_at, pos_tax_code_id
	`, name, legalName, npwp, isPKP, regime, address, phone, email, logoURL, letterhead, baseCurrency, fiscalMonth, actor.ID, posTaxCode).Scan(
		&updated.ID, &updated.Name, &updated.LegalName, &updated.NPWP, &updated.IsPKP, &updated.TaxRegime,
		&updated.Address, &updated.Phone, &updated.Email, &updated.LogoURL, &updated.Letterhead,
		&updated.BaseCurrency, &updated.FiscalYearStartMonth, &updated.UpdatedAt, &updated.PosTaxCodeID,
	)
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui profil perusahaan.", err)
	}
	id := "default"
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		reason = "Pembaruan profil perusahaan"
	}
	if err := WriteAuditTx(ctx, tx, actor, "company_update", "company", &id, nil, prev, updated, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit profil perusahaan.", err)
	}
	return &updated, nil
}

// --- Branches (MD-01, AC-11) ---

type Branch struct {
	ID                 string    `json:"id"`
	Code               string    `json:"code"`
	Name               string    `json:"name"`
	Address            *string   `json:"address"`
	Phone              *string   `json:"phone"`
	NITKU              *string   `json:"nitku"`
	DocSeries          string    `json:"docSeries"`
	DefaultWarehouseID *string   `json:"defaultWarehouseId"`
	Active             bool      `json:"active"`
	CreatedAt          time.Time `json:"createdAt"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

func (s *Service) ListBranches(ctx context.Context, actor *auth.Actor) ([]Branch, error) {
	if err := auth.Authorize(actor, "branches:view", ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, code, name, address, phone, nitku, doc_series, default_warehouse_id, active, created_at, updated_at
		FROM branch
		WHERE id = ANY($1)
		ORDER BY code
	`, actor.BranchIDs)
	if err != nil {
		return nil, shared.Internal("Gagal membaca cabang.", err)
	}
	defer rows.Close()
	out := []Branch{}
	for rows.Next() {
		var b Branch
		if err := rows.Scan(&b.ID, &b.Code, &b.Name, &b.Address, &b.Phone, &b.NITKU, &b.DocSeries, &b.DefaultWarehouseID, &b.Active, &b.CreatedAt, &b.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

func (s *Service) GetBranchByID(ctx context.Context, actor *auth.Actor, branchID string) (*Branch, error) {
	if err := auth.Authorize(actor, "branches:view", branchID); err != nil {
		return nil, err
	}
	var b Branch
	err := s.pool.QueryRow(ctx, `
		SELECT id, code, name, address, phone, nitku, doc_series, default_warehouse_id, active, created_at, updated_at
		FROM branch WHERE id = $1
	`, branchID).Scan(&b.ID, &b.Code, &b.Name, &b.Address, &b.Phone, &b.NITKU, &b.DocSeries, &b.DefaultWarehouseID, &b.Active, &b.CreatedAt, &b.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Cabang tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca cabang.", err)
	}
	return &b, nil
}

type BranchInput struct {
	Code               string  `json:"code"`
	Name               string  `json:"name"`
	Address            *string `json:"address"`
	Phone              *string `json:"phone"`
	NITKU              *string `json:"nitku"`
	DocSeries          string  `json:"docSeries"`
	DefaultWarehouseID *string `json:"defaultWarehouseId"`
	Active             *bool   `json:"active"`
}

func (s *Service) CreateBranch(ctx context.Context, actor *auth.Actor, in BranchInput, meta AuditMeta) (*Branch, error) {
	if err := auth.Authorize(actor, "branches:create", ""); err != nil {
		return nil, err
	}
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	in.Name = strings.TrimSpace(in.Name)
	in.DocSeries = strings.ToUpper(strings.TrimSpace(in.DocSeries))
	if in.DocSeries == "" {
		in.DocSeries = in.Code
	}
	if in.Code == "" || in.Name == "" {
		return nil, shared.BadRequest("Kode dan nama cabang wajib diisi.")
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var existingSeriesID string
	err = tx.QueryRow(ctx, `SELECT id FROM branch WHERE lower(doc_series) = lower($1) LIMIT 1`, in.DocSeries).Scan(&existingSeriesID)
	if err == nil {
		return nil, shared.Conflict("Seri dokumen sudah digunakan cabang lain.")
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.Internal("Gagal memeriksa keunikan seri dokumen.", err)
	}

	id := "branch-" + strings.ToLower(in.Code)
	var b Branch
	err = tx.QueryRow(ctx, `
		INSERT INTO branch (id, code, name, address, phone, nitku, doc_series, default_warehouse_id, active)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, code, name, address, phone, nitku, doc_series, default_warehouse_id, active, created_at, updated_at
	`, id, in.Code, in.Name, in.Address, in.Phone, in.NITKU, in.DocSeries, in.DefaultWarehouseID, active).Scan(
		&b.ID, &b.Code, &b.Name, &b.Address, &b.Phone, &b.NITKU, &b.DocSeries, &b.DefaultWarehouseID, &b.Active, &b.CreatedAt, &b.UpdatedAt,
	)
	if err != nil {
		if isUniqueViolation(err) {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && strings.Contains(pgErr.ConstraintName, "doc_series") {
				return nil, shared.Conflict("Seri dokumen sudah digunakan cabang lain.")
			}
			return nil, shared.Conflict("Kode cabang sudah digunakan.")
		}
		return nil, shared.Internal("Gagal membuat cabang.", err)
	}
	// Automatically grant creator access to the new branch
	if _, err := tx.Exec(ctx, `
		INSERT INTO user_branch (user_id, branch_id, assigned_by)
		VALUES ($1, $2, $1) ON CONFLICT DO NOTHING
	`, actor.ID, b.ID); err != nil {
		return nil, shared.Internal("Gagal memberikan akses cabang kepada pembuat.", err)
	}
	if err := WriteAuditTx(ctx, tx, actor, "branch_create", "branch", &b.ID, &b.ID, nil, b, "Tambah cabang baru", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit cabang.", err)
	}
	return &b, nil
}

type UpdateBranchInput struct {
	Name               *string `json:"name"`
	Address            *string `json:"address"`
	Phone              *string `json:"phone"`
	NITKU              *string `json:"nitku"`
	DocSeries          *string `json:"docSeries"`
	DefaultWarehouseID *string `json:"defaultWarehouseId"`
	Active             *bool   `json:"active"`
}

func (s *Service) UpdateBranch(ctx context.Context, actor *auth.Actor, branchID string, in UpdateBranchInput, meta AuditMeta) (*Branch, error) {
	if err := auth.Authorize(actor, "branches:create", branchID); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var prev Branch
	err = tx.QueryRow(ctx, `
		SELECT id, code, name, address, phone, nitku, doc_series, default_warehouse_id, active, created_at, updated_at
		FROM branch WHERE id = $1 FOR UPDATE
	`, branchID).Scan(&prev.ID, &prev.Code, &prev.Name, &prev.Address, &prev.Phone, &prev.NITKU, &prev.DocSeries, &prev.DefaultWarehouseID, &prev.Active, &prev.CreatedAt, &prev.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Cabang tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca cabang.", err)
	}
	name := prev.Name
	if in.Name != nil {
		trimmed := strings.TrimSpace(*in.Name)
		if trimmed == "" {
			return nil, shared.BadRequest("Nama cabang tidak boleh kosong.")
		}
		name = trimmed
	}
	address := prev.Address
	if in.Address != nil {
		address = in.Address
	}
	phone := prev.Phone
	if in.Phone != nil {
		phone = in.Phone
	}
	nitku := prev.NITKU
	if in.NITKU != nil {
		nitku = in.NITKU
	}
	series := prev.DocSeries
	if in.DocSeries != nil {
		s := strings.ToUpper(strings.TrimSpace(*in.DocSeries))
		if s == "" {
			return nil, shared.BadRequest("Seri dokumen cabang tidak boleh kosong.")
		}
		series = s
	}
	var existingSeriesID string
	err = tx.QueryRow(ctx, `SELECT id FROM branch WHERE lower(doc_series) = lower($1) AND id <> $2 LIMIT 1`, series, branchID).Scan(&existingSeriesID)
	if err == nil {
		return nil, shared.Conflict("Seri dokumen sudah digunakan cabang lain.")
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.Internal("Gagal memeriksa keunikan seri dokumen.", err)
	}
	defaultWh := prev.DefaultWarehouseID
	if in.DefaultWarehouseID != nil {
		defaultWh = in.DefaultWarehouseID
	}
	active := prev.Active
	if in.Active != nil {
		active = *in.Active
	}
	var updated Branch
	err = tx.QueryRow(ctx, `
		UPDATE branch
		SET name = $2, address = $3, phone = $4, nitku = $5, doc_series = $6, default_warehouse_id = $7, active = $8, updated_at = now()
		WHERE id = $1
		RETURNING id, code, name, address, phone, nitku, doc_series, default_warehouse_id, active, created_at, updated_at
	`, branchID, name, address, phone, nitku, series, defaultWh, active).Scan(
		&updated.ID, &updated.Code, &updated.Name, &updated.Address, &updated.Phone, &updated.NITKU, &updated.DocSeries, &updated.DefaultWarehouseID, &updated.Active, &updated.CreatedAt, &updated.UpdatedAt,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Seri dokumen sudah digunakan cabang lain.")
		}
		return nil, shared.Internal("Gagal memperbarui cabang.", err)
	}
	if err := WriteAuditTx(ctx, tx, actor, "branch_update", "branch", &updated.ID, &updated.ID, prev, updated, "Ubah data cabang", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit cabang.", err)
	}
	return &updated, nil
}

func (s *Service) ExportBranchCSV(ctx context.Context, actor *auth.Actor, branchID string, meta AuditMeta) ([]byte, error) {
	if err := auth.AuthorizeAny(actor, []string{"branches:export", "audit_log:export", "documents:export"}, branchID); err != nil {
		return nil, err
	}
	b, err := s.GetBranchByID(ctx, actor, branchID)
	if err != nil {
		return nil, err
	}
	branchStatus := "Aktif"
	if !b.Active {
		branchStatus = "Nonaktif"
	}
	rows := [][]string{
		{"CABANG", b.Code, b.Name, branchStatus, b.CreatedAt.Format("2006-01-02"), "", derefStr(b.NITKU)},
	}
	docRows, err := s.pool.Query(ctx, `
		SELECT COALESCE(number, id), doc_type, status, doc_date::text, total_amount::text, COALESCE(notes, '')
		FROM doc_record
		WHERE branch_id = $1
		ORDER BY created_at DESC
	`, branchID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca dokumen cabang untuk ekspor CSV.", err)
	}
	defer docRows.Close()
	docCount := 0
	for docRows.Next() {
		var docNum, docType, status, docDate, totalAmount, notes string
		if err := docRows.Scan(&docNum, &docType, &status, &docDate, &totalAmount, &notes); err != nil {
			return nil, shared.Internal("Gagal memindai dokumen cabang.", err)
		}
		rows = append(rows, []string{"DOKUMEN", docNum, docType, status, docDate, totalAmount, notes})
		docCount++
	}
	if err := docRows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca seluruh dokumen cabang.", err)
	}
	if err := WriteAuditPool(ctx, s.pool, actor, "branch_export", "branch", &b.ID, &b.ID, nil, map[string]any{"code": b.Code, "documentCount": docCount}, "Ekspor CSV cabang", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit ekspor cabang.", err)
	}
	return shared.BuildSafeCSV([]string{"Tipe Baris", "Kode/Nomor", "Nama/Jenis", "Status", "Tanggal", "Nominal", "NITKU/Catatan"}, rows)
}

func (s *Service) RenderBranchPrintHTML(ctx context.Context, actor *auth.Actor, branchID string, meta AuditMeta) (string, error) {
	if err := auth.Authorize(actor, "branches:view", branchID); err != nil {
		return "", err
	}
	b, err := s.GetBranchByID(ctx, actor, branchID)
	if err != nil {
		return "", err
	}
	var docCount int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM doc_record WHERE branch_id = $1`, branchID).Scan(&docCount); err != nil {
		return "", shared.Internal("Gagal menghitung dokumen cabang.", err)
	}
	if err := WriteAuditPool(ctx, s.pool, actor, "branch_print", "branch", &b.ID, &b.ID, nil, map[string]any{"code": b.Code}, "Cetak ringkasan cabang", meta); err != nil {
		return "", shared.Internal("Gagal mencatat audit cetak cabang.", err)
	}

	esc := html.EscapeString
	status := "Aktif"
	if !b.Active {
		status = "Nonaktif"
	}
	return fmt.Sprintf(`<!doctype html>
<html lang="id"><head><meta charset="utf-8"><title>Profil Cabang %s</title>
<style>body{font-family:Inter,system-ui,sans-serif;color:#171717;max-width:720px;margin:32px auto;font-size:13px}h1{font-size:18px;margin:0 0 12px}table{width:100%%;border-collapse:collapse}th,td{border:1px solid #d4d4d4;padding:8px;text-align:left}</style>
</head><body>
<h1>Ringkasan Cabang: %s (%s)</h1>
<table>
<tr><th>Kode</th><td>%s</td></tr>
<tr><th>Nama</th><td>%s</td></tr>
<tr><th>Seri Dokumen</th><td>%s</td></tr>
<tr><th>NITKU</th><td>%s</td></tr>
<tr><th>Alamat</th><td>%s</td></tr>
<tr><th>Telepon</th><td>%s</td></tr>
<tr><th>Status</th><td>%s</td></tr>
<tr><th>Jumlah Dokumen</th><td>%d</td></tr>
</table>
</body></html>`,
		esc(b.Code), esc(b.Name), esc(b.Code),
		esc(b.Code), esc(b.Name), esc(b.DocSeries),
		esc(derefStr(b.NITKU)), esc(derefStr(b.Address)), esc(derefStr(b.Phone)),
		esc(status), docCount,
	), nil
}

// --- Roles & Users (ADM-02, ADM-03) ---

// Account administration never hands out more than the admin holds where it matters.
// A role is privileged when it is pemilik or can change users and settings; only
// someone holding all of its permissions may grant it, edit it, or take over an
// account that has it. Ordinary business roles stay administrable by Admin Sistem,
// which by design holds no transaction permissions (PRD section 2).

type rowsQuerier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func isAdminPermission(resource, action string) bool {
	return resource == "admin_settings" && action != auth.ActionView
}

// checkRolesGrantable rejects privileged roles that exceed the actor's own permissions.
func checkRolesGrantable(ctx context.Context, q rowsQuerier, actor *auth.Actor, roleIDs []string) error {
	rows, err := q.Query(ctx, `
		SELECT r.id, r.code, COALESCE(p.resource, ''), COALESCE(p.action, '')
		FROM role r LEFT JOIN role_permission p ON p.role_id = r.id
		WHERE r.id = ANY($1)
	`, roleIDs)
	if err != nil {
		return shared.Internal("Gagal memeriksa izin peran.", err)
	}
	defer rows.Close()
	privileged, missing := map[string]bool{}, map[string]bool{}
	actorIsOwner := slices.ContainsFunc(actor.Roles, func(r auth.RoleRef) bool { return r.Code == "pemilik" })
	for rows.Next() {
		var id, code, res, act string
		if err := rows.Scan(&id, &code, &res, &act); err != nil {
			return shared.Internal("Gagal memeriksa izin peran.", err)
		}
		if (code == "akuntan" || code == "keuangan" || code == "finance") && !actorIsOwner {
			return shared.Forbidden("Hanya peran pemilik yang boleh mengelola akun keuangan atau akuntan.")
		}
		if code == "pemilik" || isAdminPermission(res, act) {
			privileged[id] = true
		}
		if res != "" && !actor.HasPermission(res+":"+act) {
			missing[id] = true
		}
	}
	if err := rows.Err(); err != nil {
		return shared.Internal("Gagal memeriksa izin peran.", err)
	}
	for id := range privileged {
		if missing[id] {
			return shared.Forbidden("Peran ini memiliki wewenang di atas wewenang Anda.")
		}
	}
	return nil
}

func queryIDs(ctx context.Context, q rowsQuerier, query, arg string) ([]string, error) {
	rows, err := q.Query(ctx, query, arg)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// CheckAdminOverUser rejects taking over an account that outranks the actor or
// reaches branches the actor does not hold.
func CheckAdminOverUser(ctx context.Context, q rowsQuerier, actor *auth.Actor, targetUserID string) error {
	roleIDs, err := queryIDs(ctx, q, `SELECT role_id FROM user_role WHERE user_id = $1`, targetUserID)
	if err != nil {
		return shared.Internal("Gagal membaca peran pengguna.", err)
	}
	branchIDs, err := queryIDs(ctx, q, `SELECT branch_id FROM user_branch WHERE user_id = $1`, targetUserID)
	if err != nil {
		return shared.Internal("Gagal membaca cabang pengguna.", err)
	}
	for _, b := range branchIDs {
		if !actor.HasBranch(b) {
			return shared.Forbidden("Pengguna ini memiliki cabang di luar akses Anda.")
		}
	}
	return checkRolesGrantable(ctx, q, actor, roleIDs)
}

type RoleDTO struct {
	ID          string                     `json:"id"`
	Code        string                     `json:"code"`
	Name        string                     `json:"name"`
	Description *string                    `json:"description"`
	IsSystem    bool                       `json:"isSystem"`
	Permissions []RolePermissionDTO        `json:"permissions"`
	RiskyPairs  []auth.RiskyPermissionPair `json:"riskyPairs"`
}

func (s *Service) ListRoles(ctx context.Context, actor *auth.Actor) ([]RoleDTO, error) {
	if err := auth.Authorize(actor, "admin_settings:view", ""); err != nil {
		return nil, err
	}
	branchNames, err := s.loadBranchNames(ctx, s.pool)
	if err != nil {
		return nil, shared.Internal("Gagal membaca cabang.", err)
	}
	rows, err := s.pool.Query(ctx, `SELECT id, code, name, description, is_system FROM role ORDER BY code`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca peran.", err)
	}
	defer rows.Close()

	roles := []RoleDTO{}
	idxByID := map[string]int{}
	pairsByID := map[string][]auth.PermissionPair{}
	for rows.Next() {
		var r RoleDTO
		r.Permissions = []RolePermissionDTO{}
		r.RiskyPairs = []auth.RiskyPermissionPair{}
		if err := rows.Scan(&r.ID, &r.Code, &r.Name, &r.Description, &r.IsSystem); err != nil {
			return nil, err
		}
		idxByID[r.ID] = len(roles)
		roles = append(roles, r)
	}

	pRows, err := s.pool.Query(ctx, `SELECT role_id, resource, action, COALESCE(constraints, '{}'::jsonb) FROM role_permission ORDER BY resource, action`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca izin peran.", err)
	}
	defer pRows.Close()
	for pRows.Next() {
		var roleID, res, act string
		var rawC []byte
		if err := pRows.Scan(&roleID, &res, &act, &rawC); err != nil {
			return nil, err
		}
		if i, ok := idxByID[roleID]; ok {
			c := parseConstraintJSON(rawC)
			roles[i].Permissions = append(roles[i].Permissions, buildRolePermissionDTO(res, act, c, branchNames))
			pairsByID[roleID] = append(pairsByID[roleID], auth.PermissionPair{Resource: res, Action: act})
		}
	}
	for i := range roles {
		roles[i].RiskyPairs = auth.DetectRiskyPairs(pairsByID[roles[i].ID])
		if roles[i].RiskyPairs == nil {
			roles[i].RiskyPairs = []auth.RiskyPermissionPair{}
		}
	}
	return roles, nil
}

type RoleInput struct {
	Code        string                 `json:"code"`
	Name        *string                `json:"name"`
	Description *string                `json:"description"`
	Permissions *[]RolePermissionInput `json:"permissions"`
	Reason      string                 `json:"reason"`
}

func (s *Service) CreateRole(ctx context.Context, actor *auth.Actor, in RoleInput, meta AuditMeta) (*RoleDTO, []auth.RiskyPermissionPair, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, nil, err
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return nil, nil, shared.BadRequest("Alasan wajib diisi untuk membuat peran.")
	}
	code := strings.ToLower(strings.TrimSpace(in.Code))
	name := ""
	if in.Name != nil {
		name = strings.TrimSpace(*in.Name)
	}
	if code == "" || name == "" {
		return nil, nil, shared.BadRequest("Kode dan nama peran wajib diisi.")
	}
	var rawPerms []RolePermissionInput
	if in.Permissions != nil {
		rawPerms = *in.Permissions
	}
	grants, err := normalizeRolePermissionInputs(rawPerms)
	if err != nil {
		return nil, nil, err
	}
	pairs := make([]auth.PermissionPair, 0, len(grants))
	for _, g := range grants {
		pairs = append(pairs, auth.PermissionPair{Resource: g.Resource, Action: g.Action})
	}
	warnings := auth.DetectRiskyPairs(pairs)
	if warnings == nil {
		warnings = []auth.RiskyPermissionPair{}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	for _, g := range grants {
		if isAdminPermission(g.Resource, g.Action) && !actor.HasPermission(g.Key) {
			return nil, nil, shared.Forbidden("Anda tidak dapat memberikan izin administrasi yang tidak Anda miliki.")
		}
	}

	branchNames, err := s.loadBranchNames(ctx, tx)
	if err != nil {
		return nil, nil, shared.Internal("Gagal membaca cabang.", err)
	}

	roleID := shared.NewID("role")
	var r RoleDTO
	err = tx.QueryRow(ctx, `
		INSERT INTO role (id, code, name, description, is_system)
		VALUES ($1, $2, $3, $4, false)
		RETURNING id, code, name, description, is_system
	`, roleID, code, name, in.Description).Scan(&r.ID, &r.Code, &r.Name, &r.Description, &r.IsSystem)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, nil, shared.Conflict("Kode peran sudah digunakan.")
		}
		return nil, nil, shared.Internal("Gagal membuat peran.", err)
	}
	r.Permissions = make([]RolePermissionDTO, 0, len(grants))
	for _, g := range grants {
		cJSON, err := marshalConstraintJSON(g.Constraints)
		if err != nil {
			return nil, nil, shared.Internal("Gagal menyandikan batasan izin.", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO role_permission (id, role_id, resource, action, permission_key, constraints)
			VALUES ($1, $2, $3, $4, $5, $6)
		`, shared.NewID("rperm"), r.ID, g.Resource, g.Action, g.Key, cJSON); err != nil {
			return nil, nil, shared.Internal("Gagal menyimpan izin peran.", err)
		}
		r.Permissions = append(r.Permissions, buildRolePermissionDTO(g.Resource, g.Action, g.Constraints, branchNames))
	}
	r.RiskyPairs = warnings

	if err := WriteAuditTx(ctx, tx, actor, "role_create", "role", &r.ID, nil, nil, r, reason, meta); err != nil {
		return nil, nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, shared.Internal("Gagal commit peran.", err)
	}
	return &r, warnings, nil
}

func (s *Service) UpdateRole(ctx context.Context, actor *auth.Actor, roleID string, in RoleInput, meta AuditMeta) (*RoleDTO, []auth.RiskyPermissionPair, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, nil, err
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return nil, nil, shared.BadRequest("Alasan wajib diisi untuk mengubah peran.")
	}
	var (
		grants   []normalizedGrant
		warnings []auth.RiskyPermissionPair
		err      error
	)
	if in.Permissions != nil {
		grants, err = normalizeRolePermissionInputs(*in.Permissions)
		if err != nil {
			return nil, nil, err
		}
		pairs := make([]auth.PermissionPair, 0, len(grants))
		for _, g := range grants {
			pairs = append(pairs, auth.PermissionPair{Resource: g.Resource, Action: g.Action})
		}
		warnings = auth.DetectRiskyPairs(pairs)
		if warnings == nil {
			warnings = []auth.RiskyPermissionPair{}
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	branchNames, err := s.loadBranchNames(ctx, tx)
	if err != nil {
		return nil, nil, shared.Internal("Gagal membaca cabang.", err)
	}

	var prev RoleDTO
	err = tx.QueryRow(ctx, `
		SELECT id, code, name, description, is_system
		FROM role WHERE id = $1 FOR UPDATE
	`, roleID).Scan(&prev.ID, &prev.Code, &prev.Name, &prev.Description, &prev.IsSystem)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, shared.NotFound("Peran tidak ditemukan.")
		}
		return nil, nil, shared.Internal("Gagal membaca peran.", err)
	}
	prev.Permissions = []RolePermissionDTO{}
	prevPairs := []auth.PermissionPair{}
	pRows, err := tx.Query(ctx, `SELECT resource, action, COALESCE(constraints, '{}'::jsonb) FROM role_permission WHERE role_id = $1 ORDER BY resource, action`, roleID)
	if err != nil {
		return nil, nil, shared.Internal("Gagal membaca izin peran sebelumnya.", err)
	}
	for pRows.Next() {
		var res, act string
		var rawC []byte
		if err := pRows.Scan(&res, &act, &rawC); err != nil {
			pRows.Close()
			return nil, nil, shared.Internal("Gagal memindai izin peran.", err)
		}
		prev.Permissions = append(prev.Permissions, buildRolePermissionDTO(res, act, parseConstraintJSON(rawC), branchNames))
		prevPairs = append(prevPairs, auth.PermissionPair{Resource: res, Action: act})
	}
	pRows.Close()
	prev.RiskyPairs = auth.DetectRiskyPairs(prevPairs)
	if prev.RiskyPairs == nil {
		prev.RiskyPairs = []auth.RiskyPermissionPair{}
	}

	if err := checkRolesGrantable(ctx, tx, actor, []string{roleID}); err != nil {
		return nil, nil, err
	}
	if in.Permissions != nil {
		held, err := queryIDs(ctx, tx, `SELECT role_id FROM user_role WHERE user_id = $1`, actor.ID)
		if err != nil {
			return nil, nil, shared.Internal("Gagal membaca peran Anda.", err)
		}
		had := make(map[string]bool, len(prev.Permissions))
		for _, p := range prev.Permissions {
			had[p.Key] = true
		}
		for _, g := range grants {
			if had[g.Key] || actor.HasPermission(g.Key) {
				continue
			}
			if isAdminPermission(g.Resource, g.Action) || slices.Contains(held, roleID) {
				return nil, nil, shared.Forbidden("Anda tidak dapat menambah izin untuk diri sendiri atau di atas wewenang Anda.")
			}
		}
	}

	name := prev.Name
	if in.Name != nil {
		if trimmed := strings.TrimSpace(*in.Name); trimmed != "" {
			name = trimmed
		}
	}
	desc := prev.Description
	if in.Description != nil {
		desc = in.Description
	}

	var updated RoleDTO
	err = tx.QueryRow(ctx, `
		UPDATE role
		SET name = $2, description = $3
		WHERE id = $1
		RETURNING id, code, name, description, is_system
	`, roleID, name, desc).Scan(&updated.ID, &updated.Code, &updated.Name, &updated.Description, &updated.IsSystem)
	if err != nil {
		return nil, nil, shared.Internal("Gagal memperbarui peran.", err)
	}

	if in.Permissions != nil {
		if _, err := tx.Exec(ctx, `DELETE FROM role_permission WHERE role_id = $1`, roleID); err != nil {
			return nil, nil, shared.Internal("Gagal menghapus izin peran lama.", err)
		}
		updated.Permissions = make([]RolePermissionDTO, 0, len(grants))
		for _, g := range grants {
			cJSON, err := marshalConstraintJSON(g.Constraints)
			if err != nil {
				return nil, nil, shared.Internal("Gagal menyandikan batasan izin.", err)
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO role_permission (id, role_id, resource, action, permission_key, constraints)
				VALUES ($1, $2, $3, $4, $5, $6)
			`, shared.NewID("rperm"), roleID, g.Resource, g.Action, g.Key, cJSON); err != nil {
				return nil, nil, shared.Internal("Gagal menyimpan izin peran baru.", err)
			}
			updated.Permissions = append(updated.Permissions, buildRolePermissionDTO(g.Resource, g.Action, g.Constraints, branchNames))
		}
		updated.RiskyPairs = warnings
	} else {
		updated.Permissions = prev.Permissions
		updated.RiskyPairs = prev.RiskyPairs
		warnings = prev.RiskyPairs
	}

	if err := WriteAuditTx(ctx, tx, actor, "role_update", "role", &updated.ID, nil, prev, updated, reason, meta); err != nil {
		return nil, nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, shared.Internal("Gagal commit perubahan peran.", err)
	}
	return &updated, warnings, nil
}

type UserDTO struct {
	ID                  string                     `json:"id"`
	Name                string                     `json:"name"`
	Email               string                     `json:"email"`
	Active              bool                       `json:"active"`
	FailedLoginAttempts int                        `json:"failedLoginAttempts"`
	LockedUntil         *time.Time                 `json:"lockedUntil"`
	Roles               []auth.RoleRef             `json:"roles"`
	Branches            []auth.BranchRef           `json:"branches"`
	RiskyPairs          []auth.RiskyPermissionPair `json:"riskyPairs"`
	CreatedAt           time.Time                  `json:"createdAt"`
}

func (s *Service) detectUserRiskyPairsTx(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, roleIDs []string) ([]auth.RiskyPermissionPair, error) {
	if len(roleIDs) == 0 {
		return []auth.RiskyPermissionPair{}, nil
	}
	rows, err := q.Query(ctx, `
		SELECT DISTINCT resource, action FROM role_permission WHERE role_id = ANY($1)
	`, roleIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var perms []auth.PermissionPair
	for rows.Next() {
		var p auth.PermissionPair
		if err := rows.Scan(&p.Resource, &p.Action); err != nil {
			return nil, err
		}
		perms = append(perms, p)
	}
	res := auth.DetectRiskyPairs(perms)
	if res == nil {
		return []auth.RiskyPermissionPair{}, nil
	}
	return res, nil
}

func (s *Service) ListUsers(ctx context.Context, actor *auth.Actor) ([]UserDTO, error) {
	if err := auth.Authorize(actor, "admin_settings:view", ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, email, active, failed_login_attempts, locked_until, created_at
		FROM app_user ORDER BY created_at
	`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca pengguna.", err)
	}
	defer rows.Close()

	users := []UserDTO{}
	idxByID := map[string]int{}
	for rows.Next() {
		var u UserDTO
		u.Roles = []auth.RoleRef{}
		u.Branches = []auth.BranchRef{}
		u.RiskyPairs = []auth.RiskyPermissionPair{}
		if err := rows.Scan(&u.ID, &u.Name, &u.Email, &u.Active, &u.FailedLoginAttempts, &u.LockedUntil, &u.CreatedAt); err != nil {
			return nil, err
		}
		idxByID[u.ID] = len(users)
		users = append(users, u)
	}

	rRows, err := s.pool.Query(ctx, `
		SELECT ur.user_id, r.id, r.code, r.name
		FROM user_role ur JOIN role r ON r.id = ur.role_id ORDER BY r.code
	`)
	if err == nil {
		defer rRows.Close()
		for rRows.Next() {
			var uid string
			var r auth.RoleRef
			if err := rRows.Scan(&uid, &r.ID, &r.Code, &r.Name); err == nil {
				if i, ok := idxByID[uid]; ok {
					users[i].Roles = append(users[i].Roles, r)
				}
			}
		}
	}

	bRows, err := s.pool.Query(ctx, `
		SELECT ub.user_id, b.id, b.code, b.name
		FROM user_branch ub JOIN branch b ON b.id = ub.branch_id ORDER BY b.code
	`)
	if err == nil {
		defer bRows.Close()
		for bRows.Next() {
			var uid string
			var b auth.BranchRef
			if err := bRows.Scan(&uid, &b.ID, &b.Code, &b.Name); err == nil {
				if i, ok := idxByID[uid]; ok {
					users[i].Branches = append(users[i].Branches, b)
				}
			}
		}
	}

	for i := range users {
		roleIDs := make([]string, len(users[i].Roles))
		for j, r := range users[i].Roles {
			roleIDs[j] = r.ID
		}
		if warnings, err := s.detectUserRiskyPairsTx(ctx, s.pool, roleIDs); err == nil {
			users[i].RiskyPairs = warnings
		}
	}

	return users, nil
}

type CreateUserInput struct {
	Name      string   `json:"name"`
	Email     string   `json:"email"`
	Password  string   `json:"password"`
	RoleIDs   []string `json:"roleIds"`
	BranchIDs []string `json:"branchIds"`
	Reason    string   `json:"reason"`
}

func isValidEmail(email string) bool {
	if email == "" || strings.ContainsAny(email, " \t\n\r") {
		return false
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return false
	}
	parts := strings.Split(email, "@")
	if len(parts) != 2 || parts[0] == "" || !strings.Contains(parts[1], ".") {
		return false
	}
	return true
}

func validatePasswordPolicyTx(ctx context.Context, tx pgx.Tx, password string) error {
	minLen := 8
	requireUpper := false
	requireDigit := false

	rows, err := tx.Query(ctx, `SELECT key, value #>> '{}' FROM system_setting WHERE key IN ('password_min_length', 'password_require_upper', 'password_require_digit')`)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var k, v string
			if err := rows.Scan(&k, &v); err == nil {
				switch k {
				case "password_min_length":
					if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 8 {
						minLen = n
					}
				case "password_require_upper":
					requireUpper = strings.EqualFold(strings.TrimSpace(v), "true")
				case "password_require_digit":
					requireDigit = strings.EqualFold(strings.TrimSpace(v), "true")
				}
			}
		}
	}
	if len([]rune(password)) < minLen {
		return shared.BadRequest(fmt.Sprintf("Kata sandi minimal %d karakter.", minLen))
	}
	if requireUpper {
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
	if requireDigit {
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

func (s *Service) CreateUser(ctx context.Context, actor *auth.Actor, in CreateUserInput, meta AuditMeta) (*UserDTO, []auth.RiskyPermissionPair, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, nil, err
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if in.Name == "" || in.Email == "" {
		return nil, nil, shared.BadRequest("Nama dan email wajib diisi.")
	}
	if !isValidEmail(in.Email) {
		return nil, nil, shared.BadRequest("Format email tidak valid.")
	}
	if len(in.RoleIDs) == 0 {
		return nil, nil, shared.BadRequest("Minimal satu peran wajib dipilih.")
	}
	if len(in.BranchIDs) == 0 {
		return nil, nil, shared.BadRequest("Minimal satu cabang wajib dipilih.")
	}
	for _, bid := range in.BranchIDs {
		if !actor.HasBranch(bid) {
			return nil, nil, shared.Forbidden("Anda tidak memiliki akses ke cabang yang diberikan.")
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := validatePasswordPolicyTx(ctx, tx, in.Password); err != nil {
		return nil, nil, err
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return nil, nil, err
	}
	if err := checkRolesGrantable(ctx, tx, actor, in.RoleIDs); err != nil {
		return nil, nil, err
	}

	userID := shared.NewID("user")
	var createdAt time.Time
	err = tx.QueryRow(ctx, `
		INSERT INTO app_user (id, name, email, password_hash, active)
		VALUES ($1, $2, $3, $4, true)
		RETURNING created_at
	`, userID, in.Name, in.Email, hash).Scan(&createdAt)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, nil, shared.Conflict("Email sudah terdaftar.")
		}
		return nil, nil, shared.Internal("Gagal membuat pengguna.", err)
	}
	for _, rid := range in.RoleIDs {
		if _, err := tx.Exec(ctx, `INSERT INTO user_role (user_id, role_id, assigned_by) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, userID, rid, actor.ID); err != nil {
			return nil, nil, shared.BadRequest("Peran tidak valid: " + rid)
		}
	}
	for _, bid := range in.BranchIDs {
		if _, err := tx.Exec(ctx, `INSERT INTO user_branch (user_id, branch_id, assigned_by) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, userID, bid, actor.ID); err != nil {
			return nil, nil, shared.BadRequest("Cabang tidak valid: " + bid)
		}
	}
	warnings, _ := s.detectUserRiskyPairsTx(ctx, tx, in.RoleIDs)
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		reason = "Pembuatan pengguna baru"
	}
	if err := WriteAuditTx(ctx, tx, actor, "user_create", "app_user", &userID, nil, nil, map[string]any{
		"name": in.Name, "email": in.Email, "roleIds": in.RoleIDs, "branchIds": in.BranchIDs, "warnings": warnings,
	}, reason, meta); err != nil {
		return nil, nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, shared.Internal("Gagal commit pengguna.", err)
	}

	u := &UserDTO{
		ID: userID, Name: in.Name, Email: in.Email, Active: true,
		Roles: []auth.RoleRef{}, Branches: []auth.BranchRef{}, RiskyPairs: warnings, CreatedAt: createdAt,
	}
	return u, warnings, nil
}

type UpdateUserAccessInput struct {
	Active    *bool    `json:"active"`
	RoleIDs   []string `json:"roleIds"`
	BranchIDs []string `json:"branchIds"`
	Reason    string   `json:"reason"`
}

func (s *Service) UpdateUserAccess(ctx context.Context, actor *auth.Actor, targetUserID string, in UpdateUserAccessInput, meta AuditMeta) (*UserDTO, []auth.RiskyPermissionPair, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, nil, err
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return nil, nil, shared.BadRequest("Alasan wajib diisi untuk perubahan peran atau akses pengguna.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var u UserDTO
	err = tx.QueryRow(ctx, `
		SELECT id, name, email, active, failed_login_attempts, locked_until, created_at
		FROM app_user WHERE id = $1 FOR UPDATE
	`, targetUserID).Scan(&u.ID, &u.Name, &u.Email, &u.Active, &u.FailedLoginAttempts, &u.LockedUntil, &u.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, shared.NotFound("Pengguna tidak ditemukan.")
		}
		return nil, nil, shared.Internal("Gagal membaca pengguna.", err)
	}
	prevActive := u.Active

	prevRoleIDs := []string{}
	rRows, err := tx.Query(ctx, `SELECT role_id FROM user_role WHERE user_id = $1 ORDER BY role_id`, targetUserID)
	if err != nil {
		return nil, nil, shared.Internal("Gagal membaca peran pengguna sebelumnya.", err)
	}
	for rRows.Next() {
		var rid string
		if err := rRows.Scan(&rid); err != nil {
			rRows.Close()
			return nil, nil, shared.Internal("Gagal memindai peran pengguna.", err)
		}
		prevRoleIDs = append(prevRoleIDs, rid)
	}
	rRows.Close()

	prevBranchIDs := []string{}
	bRows, err := tx.Query(ctx, `SELECT branch_id FROM user_branch WHERE user_id = $1 ORDER BY branch_id`, targetUserID)
	if err != nil {
		return nil, nil, shared.Internal("Gagal membaca cabang pengguna sebelumnya.", err)
	}
	for bRows.Next() {
		var bid string
		if err := bRows.Scan(&bid); err != nil {
			bRows.Close()
			return nil, nil, shared.Internal("Gagal memindai cabang pengguna.", err)
		}
		prevBranchIDs = append(prevBranchIDs, bid)
	}
	bRows.Close()

	rolesChanged := false
	if in.RoleIDs != nil {
		next := slices.Compact(slices.Sorted(slices.Values(in.RoleIDs)))
		prev := slices.Sorted(slices.Values(prevRoleIDs))
		rolesChanged = !slices.Equal(prev, next)
	}
	if targetUserID == actor.ID {
		if rolesChanged {
			return nil, nil, shared.Forbidden("Anda tidak dapat mengubah peran Anda sendiri.")
		}
	} else {
		// Privileged targets need full authority; a role change also needs every
		// target branch, since the new permissions apply there.
		if err := checkRolesGrantable(ctx, tx, actor, prevRoleIDs); err != nil {
			return nil, nil, err
		}
		if rolesChanged {
			for _, b := range prevBranchIDs {
				if !actor.HasBranch(b) {
					return nil, nil, shared.Forbidden("Pengguna ini memiliki cabang di luar akses Anda.")
				}
			}
			if err := checkRolesGrantable(ctx, tx, actor, in.RoleIDs); err != nil {
				return nil, nil, err
			}
		}
	}

	newActive := prevActive
	if in.Active != nil {
		newActive = *in.Active
	}
	if targetUserID == actor.ID && !newActive {
		return nil, nil, shared.Forbidden("Anda tidak dapat menonaktifkan akun Anda sendiri.")
	}
	if _, err := tx.Exec(ctx, `UPDATE app_user SET active = $2, updated_at = now() WHERE id = $1`, targetUserID, newActive); err != nil {
		return nil, nil, shared.Internal("Gagal memperbarui status pengguna.", err)
	}
	if !newActive {
		if _, err := tx.Exec(ctx, `UPDATE session SET revoked_at = now(), updated_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, targetUserID); err != nil {
			return nil, nil, shared.Internal("Gagal mencabut sesi pengguna.", err)
		}
	}

	newRoleIDs := prevRoleIDs
	if in.RoleIDs != nil {
		if _, err := tx.Exec(ctx, `DELETE FROM user_role WHERE user_id = $1`, targetUserID); err != nil {
			return nil, nil, shared.Internal("Gagal menghapus peran lama pengguna.", err)
		}
		newRoleIDs = make([]string, 0, len(in.RoleIDs))
		for _, rid := range in.RoleIDs {
			if _, err := tx.Exec(ctx, `INSERT INTO user_role (user_id, role_id, assigned_by) VALUES ($1, $2, $3)`, targetUserID, rid, actor.ID); err != nil {
				return nil, nil, shared.BadRequest("Peran tidak valid: " + rid)
			}
			newRoleIDs = append(newRoleIDs, rid)
		}
	}

	newBranchIDs := prevBranchIDs
	if in.BranchIDs != nil {
		prevSet := make(map[string]bool, len(prevBranchIDs))
		for _, bid := range prevBranchIDs {
			prevSet[bid] = true
		}
		nextSet := make(map[string]bool, len(in.BranchIDs))
		deduped := make([]string, 0, len(in.BranchIDs))
		for _, bid := range in.BranchIDs {
			if nextSet[bid] {
				continue
			}
			nextSet[bid] = true
			deduped = append(deduped, bid)
		}
		branchesChanged := false
		for bid := range nextSet {
			if !prevSet[bid] {
				branchesChanged = true
				break
			}
		}
		if !branchesChanged {
			for bid := range prevSet {
				if !nextSet[bid] {
					branchesChanged = true
					break
				}
			}
		}
		if targetUserID == actor.ID && branchesChanged {
			return nil, nil, shared.Forbidden("Anda tidak dapat mengubah akses cabang Anda sendiri.")
		}
		for bid := range nextSet {
			if !prevSet[bid] && !actor.HasBranch(bid) {
				return nil, nil, shared.Forbidden("Anda tidak memiliki akses ke cabang yang diubah.")
			}
		}
		for bid := range prevSet {
			if !nextSet[bid] && !actor.HasBranch(bid) {
				return nil, nil, shared.Forbidden("Anda tidak memiliki akses ke cabang yang diubah.")
			}
		}

		if _, err := tx.Exec(ctx, `DELETE FROM user_branch WHERE user_id = $1`, targetUserID); err != nil {
			return nil, nil, shared.Internal("Gagal menghapus cabang lama pengguna.", err)
		}
		newBranchIDs = make([]string, 0, len(deduped))
		for _, bid := range deduped {
			if _, err := tx.Exec(ctx, `INSERT INTO user_branch (user_id, branch_id, assigned_by) VALUES ($1, $2, $3)`, targetUserID, bid, actor.ID); err != nil {
				return nil, nil, shared.BadRequest("Cabang tidak valid: " + bid)
			}
			newBranchIDs = append(newBranchIDs, bid)
		}
	}

	// Load updated role and branch refs
	u.Active = newActive
	u.Roles = []auth.RoleRef{}
	urRows, err := tx.Query(ctx, `
		SELECT r.id, r.code, r.name
		FROM user_role ur JOIN role r ON r.id = ur.role_id
		WHERE ur.user_id = $1 ORDER BY r.code
	`, targetUserID)
	if err != nil {
		return nil, nil, shared.Internal("Gagal membaca peran pengguna.", err)
	}
	for urRows.Next() {
		var r auth.RoleRef
		if err := urRows.Scan(&r.ID, &r.Code, &r.Name); err != nil {
			urRows.Close()
			return nil, nil, shared.Internal("Gagal memindai peran pengguna.", err)
		}
		u.Roles = append(u.Roles, r)
	}
	urRows.Close()

	u.Branches = []auth.BranchRef{}
	ubRows, err := tx.Query(ctx, `
		SELECT b.id, b.code, b.name
		FROM user_branch ub JOIN branch b ON b.id = ub.branch_id
		WHERE ub.user_id = $1 ORDER BY b.code
	`, targetUserID)
	if err != nil {
		return nil, nil, shared.Internal("Gagal membaca cabang pengguna.", err)
	}
	for ubRows.Next() {
		var b auth.BranchRef
		if err := ubRows.Scan(&b.ID, &b.Code, &b.Name); err != nil {
			ubRows.Close()
			return nil, nil, shared.Internal("Gagal memindai cabang pengguna.", err)
		}
		u.Branches = append(u.Branches, b)
	}
	ubRows.Close()

	warnings, err := s.detectUserRiskyPairsTx(ctx, tx, newRoleIDs)
	if err != nil {
		return nil, nil, shared.Internal("Gagal mendeteksi kombinasi izin berisiko.", err)
	}
	u.RiskyPairs = warnings

	if err := WriteAuditTx(ctx, tx, actor, "user_access_update", "app_user", &targetUserID, nil,
		map[string]any{"active": prevActive, "roleIds": prevRoleIDs, "branchIds": prevBranchIDs},
		map[string]any{"active": newActive, "roleIds": newRoleIDs, "branchIds": newBranchIDs, "warnings": warnings},
		reason, meta); err != nil {
		return nil, nil, shared.Internal("Gagal mencatat audit.", err)
	}
	// A-04: pastikan selalu ada minimal satu pengguna aktif dengan admin_settings:create.
	var remainingAdmins int
	if err := tx.QueryRow(ctx, `
		SELECT COUNT(DISTINCT u.id)
		FROM app_user u
		JOIN user_role ur ON ur.user_id = u.id
		JOIN role_permission rp ON rp.role_id = ur.role_id
		WHERE u.active = true AND rp.resource = 'admin_settings' AND rp.action = 'create'
	`).Scan(&remainingAdmins); err != nil {
		return nil, nil, shared.Internal("Gagal memeriksa jumlah admin aktif.", err)
	}
	if remainingAdmins == 0 {
		return nil, nil, shared.Conflict("Perubahan ditolak karena tidak akan tersisa pengguna aktif pengelola sistem.")
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, shared.Internal("Gagal commit perubahan akses.", err)
	}
	return &u, warnings, nil
}

func (s *Service) RevokeUserSessions(ctx context.Context, actor *auth.Actor, targetUserID, reason string, meta AuditMeta) (int64, error) {
	if err := auth.AuthorizeAny(actor, []string{"admin_settings:cancel", "admin_settings:create"}, ""); err != nil {
		return 0, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		UPDATE session SET revoked_at = now(), updated_at = now()
		WHERE user_id = $1 AND revoked_at IS NULL
	`, targetUserID)
	if err != nil {
		return 0, shared.Internal("Gagal mencabut sesi pengguna.", err)
	}
	count := tag.RowsAffected()
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "Pencabutan seluruh sesi pengguna oleh admin"
	}
	if err := WriteAuditTx(ctx, tx, actor, "user_sessions_revoked", "app_user", &targetUserID, nil, nil, map[string]any{"revokedCount": count}, reason, meta); err != nil {
		return 0, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, shared.Internal("Gagal commit pencabutan sesi.", err)
	}
	return count, nil
}

func (s *Service) UnlockUser(ctx context.Context, actor *auth.Actor, targetUserID, reason string, meta AuditMeta) error {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tag, err := tx.Exec(ctx, `
		UPDATE app_user SET failed_login_attempts = 0, locked_until = NULL, updated_at = now()
		WHERE id = $1
	`, targetUserID)
	if err != nil {
		return shared.Internal("Gagal membuka kunci akun.", err)
	}
	if tag.RowsAffected() == 0 {
		return shared.NotFound("Pengguna tidak ditemukan.")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "Buka kunci akun oleh admin"
	}
	if err := WriteAuditTx(ctx, tx, actor, "user_unlock", "app_user", &targetUserID, nil, nil, map[string]any{"unlocked": true}, reason, meta); err != nil {
		return shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return shared.Internal("Gagal commit buka kunci akun.", err)
	}
	return nil
}

// --- Numbering (ADM-06) ---

type DocCounter struct {
	ID         string `json:"id"`
	DocType    string `json:"docType"`
	BranchID   string `json:"branchId"`
	BranchCode string `json:"branchCode"`
	Period     string `json:"period"`
	Prefix     string `json:"prefix"`
	NextSeq    int    `json:"nextSeq"`
	Padding    int    `json:"padding"`
	Format     string `json:"format"`
}

func (s *Service) ListNumbering(ctx context.Context, actor *auth.Actor, branchIDFilter string) ([]DocCounter, error) {
	branchIDFilter = strings.TrimSpace(branchIDFilter)
	if err := auth.Authorize(actor, "admin_settings:view", branchIDFilter); err != nil {
		return nil, err
	}
	var rows pgx.Rows
	var err error
	if branchIDFilter != "" {
		rows, err = s.pool.Query(ctx, `
			SELECT c.id, c.doc_type, c.branch_id, b.code, c.period, c.prefix, c.next_seq, c.padding, c.format
			FROM doc_counter c
			JOIN branch b ON b.id = c.branch_id
			WHERE c.branch_id = $1
			ORDER BY c.doc_type, b.code, c.period
		`, branchIDFilter)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT c.id, c.doc_type, c.branch_id, b.code, c.period, c.prefix, c.next_seq, c.padding, c.format
			FROM doc_counter c
			JOIN branch b ON b.id = c.branch_id
			WHERE c.branch_id = ANY($1)
			ORDER BY c.doc_type, b.code, c.period
		`, actor.BranchIDs)
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca penomoran.", err)
	}
	defer rows.Close()
	out := []DocCounter{}
	for rows.Next() {
		var d DocCounter
		if err := rows.Scan(&d.ID, &d.DocType, &d.BranchID, &d.BranchCode, &d.Period, &d.Prefix, &d.NextSeq, &d.Padding, &d.Format); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

type UpsertNumberingInput struct {
	DocType  string `json:"docType"`
	BranchID string `json:"branchId"`
	Period   string `json:"period"`
	Prefix   string `json:"prefix"`
	Padding  int    `json:"padding"`
	Format   string `json:"format"`
}

func (s *Service) UpsertNumbering(ctx context.Context, actor *auth.Actor, in UpsertNumberingInput, meta AuditMeta) (*DocCounter, error) {
	in.DocType = strings.ToUpper(strings.TrimSpace(in.DocType))
	in.BranchID = strings.TrimSpace(in.BranchID)
	in.Period = strings.TrimSpace(in.Period)
	in.Prefix = strings.ToUpper(strings.TrimSpace(in.Prefix))
	in.Format = strings.TrimSpace(in.Format)

	if err := auth.Authorize(actor, "admin_settings:create", in.BranchID); err != nil {
		return nil, err
	}
	if in.DocType == "" || in.BranchID == "" || in.Period == "" || in.Prefix == "" {
		return nil, shared.BadRequest("Jenis dokumen, cabang, periode, dan awalan wajib diisi.")
	}
	if in.Padding <= 0 || in.Padding > 10 {
		in.Padding = 4
	}
	if in.Format == "" {
		in.Format = "{PREFIX}-{SERIES}-{PERIOD}-{SEQ}"
	}
	if !strings.Contains(in.Format, "{PREFIX}") || !strings.Contains(in.Format, "{SERIES}") || !strings.Contains(in.Format, "{PERIOD}") || !strings.Contains(in.Format, "{SEQ}") {
		return nil, shared.BadRequest("Format penomoran wajib memuat {PREFIX}, {SERIES}, {PERIOD}, dan {SEQ}.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var conflictDocType string
	err = tx.QueryRow(ctx, `
		SELECT doc_type FROM doc_counter WHERE upper(prefix) = upper($1) AND doc_type <> $2 LIMIT 1
	`, in.Prefix, in.DocType).Scan(&conflictDocType)
	if err == nil {
		return nil, shared.Conflict(fmt.Sprintf("Prefix %s sudah digunakan oleh jenis dokumen %s.", in.Prefix, conflictDocType))
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.Internal("Gagal memeriksa keunikan prefix penomoran.", err)
	}

	var prev any
	var prevRow DocCounter
	err = tx.QueryRow(ctx, `
		SELECT id, doc_type, branch_id, period, prefix, next_seq, padding, format
		FROM doc_counter
		WHERE doc_type = $1 AND branch_id = $2 AND period = $3
		FOR UPDATE
	`, in.DocType, in.BranchID, in.Period).Scan(
		&prevRow.ID, &prevRow.DocType, &prevRow.BranchID, &prevRow.Period, &prevRow.Prefix, &prevRow.NextSeq, &prevRow.Padding, &prevRow.Format,
	)
	if err == nil {
		prev = prevRow
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.Internal("Gagal membaca konfigurasi penomoran sebelumnya.", err)
	}

	id := shared.NewID("ctr")
	var d DocCounter
	err = tx.QueryRow(ctx, `
		INSERT INTO doc_counter (id, doc_type, branch_id, period, prefix, next_seq, padding, format)
		VALUES ($1, $2, $3, $4, $5, 1, $6, $7)
		ON CONFLICT (doc_type, branch_id, period)
		DO UPDATE SET prefix = EXCLUDED.prefix, padding = EXCLUDED.padding, format = EXCLUDED.format, updated_at = now()
		RETURNING id, doc_type, branch_id, period, prefix, next_seq, padding, format
	`, id, in.DocType, in.BranchID, in.Period, in.Prefix, in.Padding, in.Format).Scan(
		&d.ID, &d.DocType, &d.BranchID, &d.Period, &d.Prefix, &d.NextSeq, &d.Padding, &d.Format,
	)
	if err != nil {
		return nil, shared.Internal("Gagal menyimpan konfigurasi penomoran.", err)
	}
	if err := WriteAuditTx(ctx, tx, actor, "numbering_upsert", "doc_counter", &d.ID, &d.BranchID, prev, d, "Ubah konfigurasi penomoran", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit konfigurasi penomoran.", err)
	}
	return &d, nil
}

// defaultDocPrefixes adalah awalan nomor untuk tipe dokumen yang belum punya counter.
// Harus unik terhadap awalan modul lain (mis. DN dipakai nota debit penjualan).
var defaultDocPrefixes = map[string]string{
	"PURCHASE_REQUEST": "PR", "PURCHASE_ORDER": "PO", "GOODS_RECEIPT": "GR", "VENDOR_BILL": "VB",
	"PAYMENT": "PAY", "PURCHASE_RETURN": "PRT", "DEBIT_NOTE": "DNP", "TRANSFER_REQUEST": "TRQ",
	"CASH_TRANSFER": "CTF", "CASH_TRANSACTION": "CTX", "STOCK_OPENING": "SOP", "STOCK_ADJUSTMENT": "ADJ",
	"STOCK_VALUE_ADJUSTMENT": "SVA", "STOCK_TRANSFER": "TRF", "STOCK_COUNT": "OPN", "STOCK_DISPOSAL": "DSP",
	"KASBON": "KSB", "PAYROLL": "PRL", "pick_list": "PL", "repack": "RPK", "shipment": "SHP",
}

// NextDocNumberTx atomically increments doc_counter inside the posting transaction (BR-10).
func NextDocNumberTx(ctx context.Context, tx pgx.Tx, docType, branchID, postingDate string) (string, error) {
	periodKey := "0000"
	if len(postingDate) >= 7 {
		// YYYY-MM-DD -> YYMM
		periodKey = postingDate[2:4] + postingDate[5:7]
	}

	var series string
	if err := tx.QueryRow(ctx, `SELECT doc_series FROM branch WHERE id = $1`, branchID).Scan(&series); err != nil {
		return "", shared.NotFound("Cabang tidak ditemukan untuk penomoran.")
	}

	// Inherit prefix, padding, and format from the most recent existing counter for this doc_type
	// (prefer same branch first, then any branch, ordered by period DESC, updated_at DESC).
	var (
		tmplPrefix  string
		tmplPadding int
		tmplFormat  string
	)
	err := tx.QueryRow(ctx, `
		SELECT prefix, padding, format
		FROM doc_counter
		WHERE doc_type = $1
		ORDER BY (branch_id = $2) DESC, period DESC, updated_at DESC
		LIMIT 1
	`, docType, branchID).Scan(&tmplPrefix, &tmplPadding, &tmplFormat)
	if errors.Is(err, pgx.ErrNoRows) {
		tmplPrefix = defaultDocPrefixes[docType]
		if tmplPrefix == "" {
			tmplPrefix = strings.ToUpper(strings.TrimSpace(docType))
		}
		tmplPadding = 4
		tmplFormat = "{PREFIX}-{SERIES}-{PERIOD}-{SEQ}"
	} else if err != nil {
		return "", shared.Internal("Gagal membaca template penomoran.", err)
	}

	counterID := shared.NewID("ctr")
	// Ensure row exists before FOR UPDATE
	_, err = tx.Exec(ctx, `
		INSERT INTO doc_counter (id, doc_type, branch_id, period, prefix, next_seq, padding, format)
		VALUES ($1, $2, $3, $4, $5, 1, $6, $7)
		ON CONFLICT (doc_type, branch_id, period) DO NOTHING
	`, counterID, docType, branchID, periodKey, tmplPrefix, tmplPadding, tmplFormat)
	if err != nil {
		return "", shared.Internal("Gagal menyiapkan counter penomoran.", err)
	}

	var (
		cID     string
		cPrefix string
		nextSeq int
		padding int
		format  string
	)
	err = tx.QueryRow(ctx, `
		SELECT id, prefix, next_seq, padding, format
		FROM doc_counter
		WHERE doc_type = $1 AND branch_id = $2 AND period = $3
		FOR UPDATE
	`, docType, branchID, periodKey).Scan(&cID, &cPrefix, &nextSeq, &padding, &format)
	if err != nil {
		return "", shared.Internal("Gagal mengunci counter penomoran.", err)
	}

	seqStr := fmt.Sprintf("%0*d", padding, nextSeq)
	num := strings.NewReplacer(
		"{PREFIX}", cPrefix,
		"{SERIES}", series,
		"{PERIOD}", periodKey,
		"{SEQ}", seqStr,
	).Replace(format)

	if _, err := tx.Exec(ctx, `UPDATE doc_counter SET next_seq = next_seq + 1, updated_at = now() WHERE id = $1`, cID); err != nil {
		return "", shared.Internal("Gagal menaikkan counter penomoran.", err)
	}
	return num, nil
}

// --- App Config (Lampiran A) ---

type AppConfig struct {
	ID            string          `json:"id"`
	Category      string          `json:"category"`
	Key           string          `json:"key"`
	Label         string          `json:"label"`
	Value         json.RawMessage `json:"value"`
	EffectiveFrom string          `json:"effectiveFrom"`
	EffectiveTo   *string         `json:"effectiveTo"`
	LegalBasis    *string         `json:"legalBasis"`
	Verified      bool            `json:"verified"`
	Note          *string         `json:"note"`
	UpdatedAt     time.Time       `json:"updatedAt"`
}

func (s *Service) ListAppConfig(ctx context.Context, actor *auth.Actor) ([]AppConfig, error) {
	if err := auth.Authorize(actor, "admin_settings:view", ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, category, key, label, value, effective_from::text, effective_to::text, legal_basis, verified, note, updated_at
		FROM app_config
		ORDER BY category, key, effective_from DESC
	`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca konfigurasi sistem.", err)
	}
	defer rows.Close()
	out := []AppConfig{}
	for rows.Next() {
		var c AppConfig
		if err := rows.Scan(&c.ID, &c.Category, &c.Key, &c.Label, &c.Value, &c.EffectiveFrom, &c.EffectiveTo, &c.LegalBasis, &c.Verified, &c.Note, &c.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}
