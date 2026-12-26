package f6assets

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Asset is a fixed asset register row (AST-01).
type Asset struct {
	ID                            string `json:"id"`
	Code                          string `json:"code"`
	Name                          string `json:"name"`
	CategoryID                    string `json:"categoryId"`
	CategoryName                  string `json:"categoryName"`
	BranchID                      string `json:"branchId"`
	BranchName                    string `json:"branchName"`
	DepartmentID                  string `json:"departmentId"`
	DepartmentName                string `json:"departmentName"`
	Location                      string `json:"location"`
	CustodianName                 string `json:"custodianName"`
	AcquisitionDate               string `json:"acquisitionDate"`
	AcquisitionCost               string `json:"acquisitionCost"`
	ResidualValue                 string `json:"residualValue"`
	UsefulLifeMonths              int    `json:"usefulLifeMonths"`
	Method                        string `json:"method"`
	FiscalGroup                   string `json:"fiscalGroup"`
	FiscalMethod                  string `json:"fiscalMethod"`
	Status                        string `json:"status"`
	CapitalizationDate            string `json:"capitalizationDate"`
	CapitalizationSourceType      string `json:"capitalizationSourceType"`
	AccumulatedDepreciation       string `json:"accumulatedDepreciation"`
	AccumulatedFiscalDepreciation string `json:"accumulatedFiscalDepreciation"`
	BookValue                     string `json:"bookValue"`
	DisposedAt                    string `json:"disposedAt"`
	DisposalType                  string `json:"disposalType"`
	DisposalProceeds              string `json:"disposalProceeds"`
	DisposalGainLoss              string `json:"disposalGainLoss"`
	Notes                         string `json:"notes"`
	Version                       int    `json:"version"`
}

// AssetInput is the create/update payload.
type AssetInput struct {
	Version          int    `json:"version"`
	Code             string `json:"code"`
	Name             string `json:"name"`
	CategoryID       string `json:"categoryId"`
	BranchID         string `json:"branchId"`
	DepartmentID     string `json:"departmentId"`
	Location         string `json:"location"`
	CustodianName    string `json:"custodianName"`
	AcquisitionDate  string `json:"acquisitionDate"`
	AcquisitionCost  string `json:"acquisitionCost"`
	ResidualValue    string `json:"residualValue"`
	UsefulLifeMonths *int   `json:"usefulLifeMonths"`
	Method           string `json:"method"`
	FiscalGroup      string `json:"fiscalGroup"`
	FiscalMethod     string `json:"fiscalMethod"`
	Notes            string `json:"notes"`
}

// AssetFilter filters the register.
type AssetFilter struct{ BranchID, Status, CategoryID, Query string }

const assetSelect = `
	SELECT f.id, f.code, f.name, f.category_id, c.name, f.branch_id, b.name,
	       COALESCE(f.department_id, ''), COALESCE(d.name, ''), f.location, f.custodian_name,
	       f.acquisition_date::text, f.acquisition_cost::text, f.residual_value::text, f.useful_life_months,
	       f.method, f.fiscal_group, f.fiscal_method, f.status,
	       COALESCE((f.capitalized_at AT TIME ZONE 'UTC')::date::text, ''), COALESCE(f.capitalization_source_type, ''),
	       f.accum_depreciation_commercial::text, f.accum_depreciation_fiscal::text,
	       (CASE WHEN f.status = 'disposed' THEN 0.00 ELSE f.acquisition_cost - f.accum_depreciation_commercial END)::numeric(20,2)::text,
	       COALESCE(f.disposed_at::text, ''), COALESCE(f.disposal_type, ''),
	       f.disposal_proceeds::text, f.disposal_gain_loss::text, f.notes, f.version
	FROM fixed_asset f
	JOIN asset_category c ON c.id = f.category_id
	JOIN branch b ON b.id = f.branch_id
	LEFT JOIN dimension d ON d.id = f.department_id`

func scanAsset(row pgx.Row) (Asset, error) {
	var a Asset
	err := row.Scan(&a.ID, &a.Code, &a.Name, &a.CategoryID, &a.CategoryName, &a.BranchID, &a.BranchName,
		&a.DepartmentID, &a.DepartmentName, &a.Location, &a.CustodianName,
		&a.AcquisitionDate, &a.AcquisitionCost, &a.ResidualValue, &a.UsefulLifeMonths,
		&a.Method, &a.FiscalGroup, &a.FiscalMethod, &a.Status,
		&a.CapitalizationDate, &a.CapitalizationSourceType,
		&a.AccumulatedDepreciation, &a.AccumulatedFiscalDepreciation, &a.BookValue,
		&a.DisposedAt, &a.DisposalType, &a.DisposalProceeds, &a.DisposalGainLoss, &a.Notes, &a.Version)
	return a, err
}

// loadAsset reads an asset and enforces permission plus branch scope.
func loadAsset(ctx context.Context, q querier, actor *auth.Actor, id, perm string) (Asset, error) {
	a, err := scanAsset(q.QueryRow(ctx, assetSelect+` WHERE f.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return a, shared.NotFound("Aset tetap tidak ditemukan.")
	}
	if err != nil {
		return a, shared.Internal("Gagal membaca aset tetap.", err)
	}
	if err := auth.Authorize(actor, perm, a.BranchID); err != nil {
		return Asset{}, err
	}
	return a, nil
}

// lockAsset locks the row, then reads it in a fresh statement.
func lockAsset(ctx context.Context, tx pgx.Tx, actor *auth.Actor, id, perm string) (Asset, error) {
	var x string
	err := tx.QueryRow(ctx, `SELECT id FROM fixed_asset WHERE id = $1 FOR UPDATE`, id).Scan(&x)
	if errors.Is(err, pgx.ErrNoRows) {
		return Asset{}, shared.NotFound("Aset tetap tidak ditemukan.")
	}
	if err != nil {
		return Asset{}, shared.Internal("Gagal mengunci aset tetap.", err)
	}
	return loadAsset(ctx, tx, actor, id, perm)
}

func checkVersion(want, got int) error {
	if want != got {
		return shared.Conflict("Data aset sudah berubah. Muat ulang dan coba lagi.")
	}
	return nil
}

func dec(s string) decimal.Decimal {
	d, _ := decimal.NewFromString(s) // values come from numeric columns
	return d
}

// ListAssets returns assets in the actor's branches.
func (s *Service) ListAssets(ctx context.Context, actor *auth.Actor, f AssetFilter) ([]Asset, error) {
	if err := auth.Authorize(actor, permView, f.BranchID); err != nil {
		return nil, err
	}
	sql := assetSelect + ` WHERE f.branch_id = ANY($1)`
	args := []any{actor.BranchIDs}
	for _, c := range []struct{ col, val string }{
		{"f.branch_id", f.BranchID}, {"f.status", f.Status}, {"f.category_id", f.CategoryID},
	} {
		if c.val != "" {
			args = append(args, c.val)
			sql += fmt.Sprintf(" AND %s = $%d", c.col, len(args))
		}
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		args = append(args, "%"+q+"%")
		sql += fmt.Sprintf(" AND (f.code ILIKE $%d OR f.name ILIKE $%d)", len(args), len(args))
	}
	rows, err := s.pool.Query(ctx, sql+` ORDER BY f.code`, args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar aset.", err)
	}
	defer rows.Close()
	out := []Asset{}
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, shared.Internal("Gagal memindai aset.", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetAsset returns one asset.
func (s *Service) GetAsset(ctx context.Context, actor *auth.Actor, id string) (Asset, error) {
	return loadAsset(ctx, s.pool, actor, id, permView)
}

func checkDepartment(ctx context.Context, q querier, id string) error {
	if id == "" {
		return nil
	}
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM dimension WHERE id = $1 AND kind = 'department' AND active)`, id).Scan(&ok); err != nil {
		return shared.Internal("Gagal memeriksa departemen.", err)
	}
	if !ok {
		return shared.BadRequest("Departemen tidak ditemukan atau tidak aktif.")
	}
	return nil
}

// SaveAsset creates (id empty) or updates an asset. Once capitalized only code,
// name and notes may change; everything else moves through domain actions.
func (s *Service) SaveAsset(ctx context.Context, actor *auth.Actor, id string, in AssetInput, meta system.AuditMeta) (Asset, error) {
	var none Asset
	in.Code, in.Name, in.BranchID = strings.TrimSpace(in.Code), strings.TrimSpace(in.Name), strings.TrimSpace(in.BranchID)
	in.DepartmentID = strings.TrimSpace(in.DepartmentID)

	tx, err := s.begin(ctx)
	if err != nil {
		return none, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var prev Asset
	if id != "" {
		if prev, err = lockAsset(ctx, tx, actor, id, permCreate); err != nil {
			return none, err
		}
		if err := checkVersion(in.Version, prev.Version); err != nil {
			return none, err
		}
		if prev.Status == "disposed" {
			return none, shared.Conflict("Aset yang sudah dilepas tidak dapat diubah.")
		}
	}
	if err := auth.Authorize(actor, permCreate, in.BranchID); err != nil {
		return none, err
	}
	if in.Code == "" || in.Name == "" || in.BranchID == "" {
		return none, shared.BadRequest("Kode, nama, dan cabang wajib diisi.")
	}
	cat, err := getCategory(ctx, tx, strings.TrimSpace(in.CategoryID))
	if err != nil {
		return none, err
	}
	if !cat.Active && cat.ID != prev.CategoryID {
		return none, shared.BadRequest("Kategori aset tidak aktif.")
	}
	if err := checkDepartment(ctx, tx, in.DepartmentID); err != nil {
		return none, err
	}
	acqDate, err := parseDate(in.AcquisitionDate, "Tanggal perolehan")
	if err != nil {
		return none, err
	}
	cost, err := shared.ParseMoney(in.AcquisitionCost)
	if err != nil {
		return none, err
	}
	residual := decimal.Zero
	if strings.TrimSpace(in.ResidualValue) != "" {
		if residual, err = shared.ParseMoney(in.ResidualValue); err != nil {
			return none, err
		}
	}
	if !cost.IsPositive() || residual.IsNegative() || residual.GreaterThan(cost) {
		return none, shared.BadRequest("Nilai perolehan harus lebih dari 0 dan residu di antara 0 sampai nilai perolehan.")
	}
	life := cat.DefaultUsefulLifeMonths
	if in.UsefulLifeMonths != nil {
		life = *in.UsefulLifeMonths
	}
	if life < 0 || life > 1200 {
		return none, shared.BadRequest("Umur manfaat harus 0 sampai 1200 bulan.")
	}
	method, group, fiscalMethod := in.Method, in.FiscalGroup, in.FiscalMethod
	if method == "" {
		method = cat.DefaultMethod
	}
	if group == "" {
		group = cat.FiscalGroup
	}
	if fiscalMethod == "" {
		fiscalMethod = "straight_line"
	}
	if !validMethod(method) || !validMethod(fiscalMethod) || !validFiscalGroup(group) {
		return none, shared.BadRequest("Metode atau kelompok fiskal tidak valid.")
	}
	if fiscalMethod == "declining_balance" && strings.HasPrefix(group, "bangunan_") {
		return none, shared.BadRequest("Bangunan hanya dapat disusutkan fiskal dengan garis lurus.")
	}

	action := "fixed_asset_create"
	var before any
	if id == "" {
		id = shared.NewID("fa")
		_, err = tx.Exec(ctx, `
			INSERT INTO fixed_asset (id, code, name, category_id, branch_id, department_id, location, custodian_name,
				acquisition_date, acquisition_cost, residual_value, useful_life_months, method, fiscal_group, fiscal_method, notes, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::numeric,$11::numeric,$12,$13,$14,$15,$16,$17)`,
			id, in.Code, in.Name, cat.ID, in.BranchID, nilIfEmpty(in.DepartmentID), strings.TrimSpace(in.Location),
			strings.TrimSpace(in.CustodianName), acqDate, shared.FormatMoney(cost), shared.FormatMoney(residual),
			life, method, group, fiscalMethod, in.Notes, actor.ID)
	} else {
		action, before = "fixed_asset_update", prev
		if prev.Status != "draft" && (cat.ID != prev.CategoryID || in.BranchID != prev.BranchID ||
			in.DepartmentID != prev.DepartmentID || strings.TrimSpace(in.Location) != prev.Location ||
			strings.TrimSpace(in.CustodianName) != prev.CustodianName || in.AcquisitionDate != prev.AcquisitionDate ||
			!cost.Equal(dec(prev.AcquisitionCost)) || !residual.Equal(dec(prev.ResidualValue)) ||
			life != prev.UsefulLifeMonths || method != prev.Method || group != prev.FiscalGroup || fiscalMethod != prev.FiscalMethod) {
			return none, shared.Conflict("Aset sudah dikapitalisasi: hanya kode, nama, dan catatan yang dapat diubah. Gunakan transfer untuk memindahkan.")
		}
		_, err = tx.Exec(ctx, `
			UPDATE fixed_asset SET code=$2, name=$3, category_id=$4, branch_id=$5, department_id=$6, location=$7, custodian_name=$8,
				acquisition_date=$9, acquisition_cost=$10::numeric, residual_value=$11::numeric, useful_life_months=$12,
				method=$13, fiscal_group=$14, fiscal_method=$15, notes=$16, version=version+1, updated_at=now()
			WHERE id=$1`,
			id, in.Code, in.Name, cat.ID, in.BranchID, nilIfEmpty(in.DepartmentID), strings.TrimSpace(in.Location),
			strings.TrimSpace(in.CustodianName), acqDate, shared.FormatMoney(cost), shared.FormatMoney(residual),
			life, method, group, fiscalMethod, in.Notes)
	}
	if isUniqueViolation(err) {
		return none, shared.Conflict("Kode aset sudah dipakai.")
	}
	if err != nil {
		return none, shared.Internal("Gagal menyimpan aset tetap.", err)
	}
	out, err := loadAsset(ctx, tx, actor, id, permCreate)
	if err != nil {
		return none, err
	}
	if err := system.WriteAuditTx(ctx, tx, actor, action, "fixed_asset", &id, &out.BranchID, before, out, "Simpan aset tetap", meta); err != nil {
		return none, shared.Internal("Gagal mencatat audit.", err)
	}
	return out, commit(ctx, tx)
}
