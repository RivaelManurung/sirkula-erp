package system

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"strings"
	"time"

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
}

func (s *Service) GetCompany(ctx context.Context, actor *auth.Actor) (*Company, error) {
	if err := auth.Authorize(actor, "", ""); err != nil {
		return nil, err
	}
	var c Company
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, legal_name, npwp, is_pkp, tax_regime, address, phone, email, logo_url, letterhead, base_currency, fiscal_year_start_month, updated_at
		FROM company WHERE id = 'default'
	`).Scan(&c.ID, &c.Name, &c.LegalName, &c.NPWP, &c.IsPKP, &c.TaxRegime, &c.Address, &c.Phone, &c.Email, &c.LogoURL, &c.Letterhead, &c.BaseCurrency, &c.FiscalYearStartMonth, &c.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Profil perusahaan belum diatur.")
		}
		return nil, shared.Internal("Gagal membaca profil perusahaan.", err)
	}
	return &c, nil
}

type UpdateCompanyInput struct {
	Name                 string  `json:"name"`
	LegalName            string  `json:"legalName"`
	NPWP                 *string `json:"npwp"`
	IsPKP                *bool   `json:"isPkp"`
	TaxRegime            string  `json:"taxRegime"`
	Address              *string `json:"address"`
	Phone                *string `json:"phone"`
	Email                *string `json:"email"`
	LogoURL              *string `json:"logoUrl"`
	Letterhead           *string `json:"letterhead"`
	FiscalYearStartMonth *int    `json:"fiscalYearStartMonth"`
	Reason               string  `json:"reason"`
}

func (s *Service) UpdateCompany(ctx context.Context, actor *auth.Actor, in UpdateCompanyInput, meta AuditMeta) (*Company, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	in.Name = strings.TrimSpace(in.Name)
	in.LegalName = strings.TrimSpace(in.LegalName)
	if in.Name == "" || in.LegalName == "" {
		return nil, shared.BadRequest("Nama dan nama badan hukum wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var prev Company
	err = tx.QueryRow(ctx, `
		SELECT id, name, legal_name, npwp, is_pkp, tax_regime, address, phone, email, logo_url, letterhead, base_currency, fiscal_year_start_month, updated_at
		FROM company WHERE id = 'default' FOR UPDATE
	`).Scan(&prev.ID, &prev.Name, &prev.LegalName, &prev.NPWP, &prev.IsPKP, &prev.TaxRegime, &prev.Address, &prev.Phone, &prev.Email, &prev.LogoURL, &prev.Letterhead, &prev.BaseCurrency, &prev.FiscalYearStartMonth, &prev.UpdatedAt)
	if err != nil {
		return nil, shared.Internal("Gagal membaca profil perusahaan.", err)
	}

	isPKP := prev.IsPKP
	if in.IsPKP != nil {
		isPKP = *in.IsPKP
	}
	regime := strings.TrimSpace(in.TaxRegime)
	if regime == "" {
		regime = prev.TaxRegime
	}
	fiscalMonth := prev.FiscalYearStartMonth
	if in.FiscalYearStartMonth != nil {
		if *in.FiscalYearStartMonth < 1 || *in.FiscalYearStartMonth > 12 {
			return nil, shared.BadRequest("Bulan awal tahun buku harus 1 sampai 12.")
		}
		fiscalMonth = *in.FiscalYearStartMonth
	}

	var updated Company
	err = tx.QueryRow(ctx, `
		UPDATE company
		SET name = $1, legal_name = $2, npwp = $3, is_pkp = $4, tax_regime = $5,
		    address = $6, phone = $7, email = $8, logo_url = $9, letterhead = $10,
		    fiscal_year_start_month = $11, updated_by = $12, updated_at = now()
		WHERE id = 'default'
		RETURNING id, name, legal_name, npwp, is_pkp, tax_regime, address, phone, email, logo_url, letterhead, base_currency, fiscal_year_start_month, updated_at
	`, in.Name, in.LegalName, in.NPWP, isPKP, regime, in.Address, in.Phone, in.Email, in.LogoURL, in.Letterhead, fiscalMonth, actor.ID).Scan(
		&updated.ID, &updated.Name, &updated.LegalName, &updated.NPWP, &updated.IsPKP, &updated.TaxRegime,
		&updated.Address, &updated.Phone, &updated.Email, &updated.LogoURL, &updated.Letterhead,
		&updated.BaseCurrency, &updated.FiscalYearStartMonth, &updated.UpdatedAt,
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
			return nil, shared.Conflict("Kode cabang sudah digunakan.")
		}
		return nil, shared.Internal("Gagal membuat cabang.", err)
	}
	// Automatically grant creator access to the new branch
	_, _ = tx.Exec(ctx, `
		INSERT INTO user_branch (user_id, branch_id, assigned_by)
		VALUES ($1, $2, $1) ON CONFLICT DO NOTHING
	`, actor.ID, b.ID)
	if err := WriteAuditTx(ctx, tx, actor, "branch_create", "branch", &b.ID, &b.ID, nil, b, "Tambah cabang baru", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit cabang.", err)
	}
	return &b, nil
}

func (s *Service) UpdateBranch(ctx context.Context, actor *auth.Actor, branchID string, in BranchInput, meta AuditMeta) (*Branch, error) {
	if err := auth.Authorize(actor, "branches:create", branchID); err != nil {
		return nil, err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return nil, shared.BadRequest("Nama cabang wajib diisi.")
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
	active := prev.Active
	if in.Active != nil {
		active = *in.Active
	}
	series := strings.ToUpper(strings.TrimSpace(in.DocSeries))
	if series == "" {
		series = prev.DocSeries
	}
	var updated Branch
	err = tx.QueryRow(ctx, `
		UPDATE branch
		SET name = $2, address = $3, phone = $4, nitku = $5, doc_series = $6, default_warehouse_id = $7, active = $8, updated_at = now()
		WHERE id = $1
		RETURNING id, code, name, address, phone, nitku, doc_series, default_warehouse_id, active, created_at, updated_at
	`, branchID, in.Name, in.Address, in.Phone, in.NITKU, series, in.DefaultWarehouseID, active).Scan(
		&updated.ID, &updated.Code, &updated.Name, &updated.Address, &updated.Phone, &updated.NITKU, &updated.DocSeries, &updated.DefaultWarehouseID, &updated.Active, &updated.CreatedAt, &updated.UpdatedAt,
	)
	if err != nil {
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
	rows := [][]string{
		{b.Code, b.Name, b.DocSeries, derefStr(b.NITKU), derefStr(b.Address), derefStr(b.Phone), fmt.Sprintf("%t", b.Active)},
	}
	_ = WriteAuditPool(ctx, s.pool, actor, "branch_export", "branch", &b.ID, &b.ID, nil, map[string]any{"code": b.Code}, "Ekspor CSV cabang", meta)
	return shared.BuildSafeCSV([]string{"Kode", "Nama", "Seri Dokumen", "NITKU", "Alamat", "Telepon", "Aktif"}, rows)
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
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM doc_record WHERE branch_id = $1`, branchID).Scan(&docCount)
	_ = WriteAuditPool(ctx, s.pool, actor, "branch_print", "branch", &b.ID, &b.ID, nil, map[string]any{"code": b.Code}, "Cetak ringkasan cabang", meta)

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

type RoleDTO struct {
	ID          string                     `json:"id"`
	Code        string                     `json:"code"`
	Name        string                     `json:"name"`
	Description *string                    `json:"description"`
	IsSystem    bool                       `json:"isSystem"`
	Permissions []auth.PermissionPair      `json:"permissions"`
	RiskyPairs  []auth.RiskyPermissionPair `json:"riskyPairs"`
}

func (s *Service) ListRoles(ctx context.Context, actor *auth.Actor) ([]RoleDTO, error) {
	if err := auth.Authorize(actor, "admin_settings:view", ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT id, code, name, description, is_system FROM role ORDER BY code`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca peran.", err)
	}
	defer rows.Close()

	roles := []RoleDTO{}
	idxByID := map[string]int{}
	for rows.Next() {
		var r RoleDTO
		r.Permissions = []auth.PermissionPair{}
		r.RiskyPairs = []auth.RiskyPermissionPair{}
		if err := rows.Scan(&r.ID, &r.Code, &r.Name, &r.Description, &r.IsSystem); err != nil {
			return nil, err
		}
		idxByID[r.ID] = len(roles)
		roles = append(roles, r)
	}

	pRows, err := s.pool.Query(ctx, `SELECT role_id, resource, action FROM role_permission ORDER BY resource, action`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca izin peran.", err)
	}
	defer pRows.Close()
	for pRows.Next() {
		var roleID, res, act string
		if err := pRows.Scan(&roleID, &res, &act); err != nil {
			return nil, err
		}
		if i, ok := idxByID[roleID]; ok {
			roles[i].Permissions = append(roles[i].Permissions, auth.PermissionPair{Resource: res, Action: act})
		}
	}
	for i := range roles {
		roles[i].RiskyPairs = auth.DetectRiskyPairs(roles[i].Permissions)
		if roles[i].RiskyPairs == nil {
			roles[i].RiskyPairs = []auth.RiskyPermissionPair{}
		}
	}
	return roles, nil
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

func (s *Service) CreateUser(ctx context.Context, actor *auth.Actor, in CreateUserInput, meta AuditMeta) (*UserDTO, []auth.RiskyPermissionPair, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, nil, err
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if in.Name == "" || in.Email == "" {
		return nil, nil, shared.BadRequest("Nama dan email wajib diisi.")
	}
	if len(in.RoleIDs) == 0 {
		return nil, nil, shared.BadRequest("Minimal satu peran wajib dipilih.")
	}
	if len(in.BranchIDs) == 0 {
		return nil, nil, shared.BadRequest("Minimal satu cabang wajib dipilih.")
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return nil, nil, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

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

func (s *Service) UpdateUserAccess(ctx context.Context, actor *auth.Actor, targetUserID string, in UpdateUserAccessInput, meta AuditMeta) ([]auth.RiskyPermissionPair, error) {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return nil, shared.BadRequest("Alasan wajib diisi untuk perubahan peran atau akses pengguna.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var prevActive bool
	err = tx.QueryRow(ctx, `SELECT active FROM app_user WHERE id = $1 FOR UPDATE`, targetUserID).Scan(&prevActive)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Pengguna tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca pengguna.", err)
	}
	newActive := prevActive
	if in.Active != nil {
		newActive = *in.Active
	}
	if _, err := tx.Exec(ctx, `UPDATE app_user SET active = $2, updated_at = now() WHERE id = $1`, targetUserID, newActive); err != nil {
		return nil, shared.Internal("Gagal memperbarui status pengguna.", err)
	}
	if !newActive {
		_, _ = tx.Exec(ctx, `UPDATE session SET revoked_at = now(), updated_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, targetUserID)
	}
	if in.RoleIDs != nil {
		_, _ = tx.Exec(ctx, `DELETE FROM user_role WHERE user_id = $1`, targetUserID)
		for _, rid := range in.RoleIDs {
			if _, err := tx.Exec(ctx, `INSERT INTO user_role (user_id, role_id, assigned_by) VALUES ($1, $2, $3)`, targetUserID, rid, actor.ID); err != nil {
				return nil, shared.BadRequest("Peran tidak valid: " + rid)
			}
		}
	}
	if in.BranchIDs != nil {
		_, _ = tx.Exec(ctx, `DELETE FROM user_branch WHERE user_id = $1`, targetUserID)
		for _, bid := range in.BranchIDs {
			if _, err := tx.Exec(ctx, `INSERT INTO user_branch (user_id, branch_id, assigned_by) VALUES ($1, $2, $3)`, targetUserID, bid, actor.ID); err != nil {
				return nil, shared.BadRequest("Cabang tidak valid: " + bid)
			}
		}
	}
	warnings, _ := s.detectUserRiskyPairsTx(ctx, tx, in.RoleIDs)
	if err := WriteAuditTx(ctx, tx, actor, "user_access_update", "app_user", &targetUserID, nil,
		map[string]any{"active": prevActive},
		map[string]any{"active": newActive, "roleIds": in.RoleIDs, "branchIds": in.BranchIDs, "warnings": warnings},
		reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit perubahan akses.", err)
	}
	return warnings, nil
}

func (s *Service) RevokeUserSessions(ctx context.Context, actor *auth.Actor, targetUserID, reason string, meta AuditMeta) (int64, error) {
	if err := auth.AuthorizeAny(actor, []string{"admin_settings:cancel", "admin_settings:create"}, ""); err != nil {
		return 0, err
	}
	count, err := s.authSvc.RevokeAllUserSessions(ctx, targetUserID)
	if err != nil {
		return 0, err
	}
	if reason == "" {
		reason = "Pencabutan seluruh sesi pengguna oleh admin"
	}
	_ = WriteAuditPool(ctx, s.pool, actor, "user_sessions_revoked", "app_user", &targetUserID, nil, nil, map[string]any{"revokedCount": count}, reason, meta)
	return count, nil
}

func (s *Service) UnlockUser(ctx context.Context, actor *auth.Actor, targetUserID, reason string, meta AuditMeta) error {
	if err := auth.Authorize(actor, "admin_settings:create", ""); err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE app_user SET failed_login_attempts = 0, locked_until = NULL, updated_at = now()
		WHERE id = $1
	`, targetUserID)
	if err != nil {
		return shared.Internal("Gagal membuka kunci akun.", err)
	}
	if tag.RowsAffected() == 0 {
		return shared.NotFound("Pengguna tidak ditemukan.")
	}
	if reason == "" {
		reason = "Buka kunci akun oleh admin"
	}
	_ = WriteAuditPool(ctx, s.pool, actor, "user_unlock", "app_user", &targetUserID, nil, nil, map[string]any{"unlocked": true}, reason, meta)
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

func (s *Service) ListNumbering(ctx context.Context, actor *auth.Actor) ([]DocCounter, error) {
	if err := auth.Authorize(actor, "admin_settings:view", ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.doc_type, c.branch_id, b.code, c.period, c.prefix, c.next_seq, c.padding, c.format
		FROM doc_counter c
		JOIN branch b ON b.id = c.branch_id
		ORDER BY c.doc_type, b.code, c.period
	`)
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
	if err := auth.Authorize(actor, "admin_settings:create", in.BranchID); err != nil {
		return nil, err
	}
	in.DocType = strings.ToUpper(strings.TrimSpace(in.DocType))
	in.Period = strings.TrimSpace(in.Period)
	in.Prefix = strings.ToUpper(strings.TrimSpace(in.Prefix))
	if in.DocType == "" || in.BranchID == "" || in.Period == "" || in.Prefix == "" {
		return nil, shared.BadRequest("docType, branchId, period, dan prefix wajib diisi.")
	}
	if in.Padding <= 0 || in.Padding > 10 {
		in.Padding = 4
	}
	if strings.TrimSpace(in.Format) == "" {
		in.Format = "{PREFIX}-{SERIES}-{PERIOD}-{SEQ}"
	}
	id := shared.NewID("ctr")
	var d DocCounter
	err := s.pool.QueryRow(ctx, `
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
	_ = WriteAuditPool(ctx, s.pool, actor, "numbering_upsert", "doc_counter", &d.ID, &d.BranchID, nil, d, "Ubah konfigurasi penomoran", meta)
	return &d, nil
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

	prefix := docType
	if len(prefix) > 4 {
		prefix = prefix[:4]
	}
	counterID := shared.NewID("ctr")
	// Ensure row exists before FOR UPDATE
	_, err := tx.Exec(ctx, `
		INSERT INTO doc_counter (id, doc_type, branch_id, period, prefix, next_seq, padding, format)
		VALUES ($1, $2, $3, $4, $5, 1, 4, '{PREFIX}-{SERIES}-{PERIOD}-{SEQ}')
		ON CONFLICT (doc_type, branch_id, period) DO NOTHING
	`, counterID, docType, branchID, periodKey, prefix)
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
