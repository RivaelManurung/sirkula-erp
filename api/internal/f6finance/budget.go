package f6finance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Budget represents a row in budget (FIN-16).
type Budget struct {
	ID             string            `json:"id"`
	Code           string            `json:"code"`
	Name           string            `json:"name"`
	FiscalYearID   string            `json:"fiscalYearId"`
	BranchID       *string           `json:"branchId"`
	FiscalYearName string            `json:"fiscalYearName"`
	BranchName     string            `json:"branchName"`
	AccountCode    string            `json:"accountCode"`
	AccountName    string            `json:"accountName"`
	DepartmentName string            `json:"departmentName"`
	ProjectName    string            `json:"projectName"`
	AccountID      string            `json:"accountId"`
	DepartmentID   *string           `json:"departmentId"`
	ProjectID      *string           `json:"projectId"`
	ControlMode    string            `json:"controlMode"`
	AnnualAmount   string            `json:"annualAmount"`
	MonthlyAmounts map[string]string `json:"monthlyAmounts"`
	Notes          string            `json:"notes"`
	Active         bool              `json:"active"`
	CreatedBy      string            `json:"createdBy"`
	CreatedAt      time.Time         `json:"createdAt"`
	UpdatedAt      time.Time         `json:"updatedAt"`
}

// CreateBudgetInput creates a budget row.
type CreateBudgetInput struct {
	Code           string            `json:"code"`
	Name           string            `json:"name"`
	FiscalYearID   string            `json:"fiscalYearId"`
	BranchID       string            `json:"branchId,omitempty"`
	AccountID      string            `json:"accountId"`
	DepartmentID   string            `json:"departmentId,omitempty"`
	ProjectID      string            `json:"projectId,omitempty"`
	ControlMode    string            `json:"controlMode,omitempty"`
	AnnualAmount   string            `json:"annualAmount"`
	MonthlyAmounts map[string]string `json:"monthlyAmounts,omitempty"`
	Notes          string            `json:"notes,omitempty"`
	Active         *bool             `json:"active,omitempty"`
}

// UpdateBudgetInput updates an existing budget row.
type UpdateBudgetInput struct {
	Name           *string           `json:"name,omitempty"`
	ControlMode    *string           `json:"controlMode,omitempty"`
	AnnualAmount   *string           `json:"annualAmount,omitempty"`
	MonthlyAmounts map[string]string `json:"monthlyAmounts,omitempty"`
	Notes          *string           `json:"notes,omitempty"`
	Active         *bool             `json:"active,omitempty"`
}

// BudgetVsActualRow reports budget vs actual posted journal sums (FIN-16).
type BudgetVsActualRow struct {
	BudgetID           string  `json:"budgetId"`
	Code               string  `json:"code"`
	Name               string  `json:"name"`
	FiscalYearID       string  `json:"fiscalYearId"`
	FiscalYearName     string  `json:"fiscalYearName"`
	BranchID           *string `json:"branchId"`
	BranchName         string  `json:"branchName"`
	DepartmentName     string  `json:"departmentName"`
	ProjectName        string  `json:"projectName"`
	AccountID          string  `json:"accountId"`
	AccountCode        string  `json:"accountCode"`
	AccountName        string  `json:"accountName"`
	DepartmentID       *string `json:"departmentId"`
	ProjectID          *string `json:"projectId"`
	ControlMode        string  `json:"controlMode"`
	BudgetAmount       string  `json:"budgetAmount"`
	ActualAmount       string  `json:"actualAmount"`
	Variance           string  `json:"variance"`
	UtilizationPercent string  `json:"utilizationPercent"`
	Status             string  `json:"status"` // ok | warn | block
}

func scanBudget(row pgx.Row) (*Budget, error) {
	var b Budget
	var monthlyRaw []byte
	err := row.Scan(
		&b.ID, &b.Code, &b.Name, &b.FiscalYearID, &b.BranchID,
		&b.AccountID, &b.DepartmentID, &b.ProjectID, &b.ControlMode,
		&b.AnnualAmount, &monthlyRaw, &b.Notes, &b.Active,
		&b.CreatedBy, &b.CreatedAt, &b.UpdatedAt,
		&b.FiscalYearName, &b.BranchName, &b.AccountCode, &b.AccountName, &b.DepartmentName, &b.ProjectName,
	)
	if err != nil {
		return nil, err
	}
	b.MonthlyAmounts = map[string]string{}
	if len(monthlyRaw) > 0 {
		if err := json.Unmarshal(monthlyRaw, &b.MonthlyAmounts); err != nil {
			return nil, shared.Internal("Gagal membaca alokasi bulanan anggaran.", err)
		}
	}
	return &b, nil
}

const budgetNames = `
	JOIN fiscal_year fy ON fy.id = b.fiscal_year_id
	JOIN account a ON a.id = b.account_id
	LEFT JOIN branch br ON br.id = b.branch_id
	LEFT JOIN dimension dp ON dp.id = b.department_id
	LEFT JOIN dimension pj ON pj.id = b.project_id`

const budgetSelect = `
	SELECT b.id, b.code, b.name, b.fiscal_year_id, b.branch_id, b.account_id, b.department_id, b.project_id,
	       b.control_mode, b.annual_amount::text, b.monthly_amounts, b.notes, b.active, b.created_by, b.created_at, b.updated_at,
	       fy.name, COALESCE(br.name, 'Semua cabang'), a.code, a.name, COALESCE(dp.name, ''), COALESCE(pj.name, '')
	FROM budget b` + budgetNames

// BudgetFilter menyaring daftar anggaran dan realisasi.
type BudgetFilter struct {
	FiscalYearID, BranchID, AccountID, DepartmentID, ProjectID string
}

func (f BudgetFilter) where(actor *auth.Actor) where {
	var w where
	w.add("(b.branch_id IS NULL OR b.branch_id = ANY(?))", actor.BranchIDs)
	w.eq("b.fiscal_year_id", f.FiscalYearID)
	w.eq("b.branch_id", f.BranchID)
	w.eq("b.account_id", f.AccountID)
	w.eq("b.department_id", f.DepartmentID)
	w.eq("b.project_id", f.ProjectID)
	return w
}

// ListBudgets mendaftar anggaran yang terlihat oleh pengguna (FIN-16).
func (s *Service) ListBudgets(ctx context.Context, actor *auth.Actor, f BudgetFilter) ([]Budget, error) {
	if err := auth.AuthorizeAny(actor, viewAccounting, f.BranchID); err != nil {
		return nil, err
	}
	w := f.where(actor)
	return collect(ctx, s.pool, scanBudget, budgetSelect+w.sql()+" ORDER BY a.code, b.code", w.args...)
}

// GetBudget membaca satu anggaran (FIN-16).
func (s *Service) GetBudget(ctx context.Context, actor *auth.Actor, id string) (*Budget, error) {
	if err := auth.AuthorizeAny(actor, viewAccounting, ""); err != nil {
		return nil, err
	}
	b, err := one(ctx, s.pool, scanBudget, "Anggaran tidak ditemukan.", budgetSelect+" WHERE b.id = $1", id)
	if err != nil {
		return nil, err
	}
	if b.BranchID != nil && !actor.HasBranch(*b.BranchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang anggaran ini.")
	}
	return b, nil
}

// parseMonthly memeriksa alokasi bulanan berkunci YYYY-MM.
func parseMonthly(in map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for k, v := range in {
		if _, _, err := periodBounds(k); err != nil || len(k) != 7 {
			return nil, shared.BadRequest("Kunci anggaran bulanan harus berformat YYYY-MM.")
		}
		amt, err := shared.ParseMoney(v)
		if err != nil || amt.IsNegative() {
			return nil, shared.BadRequest(fmt.Sprintf("Nilai anggaran bulan %s tidak valid.", k))
		}
		out[k] = shared.FormatMoney(amt)
	}
	return out, nil
}

func checkControlMode(mode, rootType string) error {
	if mode != "warn" && mode != "block" {
		return shared.BadRequest("Mode kontrol anggaran harus warn atau block.")
	}
	if mode == "block" && rootType != "expense" && rootType != "asset" {
		return shared.BadRequest("Mode blokir hanya untuk akun beban atau aset.")
	}
	return nil
}

// CreateBudget creates a new budget record (FIN-16).
func (s *Service) CreateBudget(ctx context.Context, actor *auth.Actor, in CreateBudgetInput, meta system.AuditMeta) (*Budget, error) {
	if err := auth.Authorize(actor, "accounting:create", strings.TrimSpace(in.BranchID)); err != nil {
		return nil, err
	}
	in.BranchID = strings.TrimSpace(in.BranchID)
	if in.BranchID == "" {
		if err := s.requireAllBranches(ctx, actor); err != nil {
			return nil, err
		}
	}
	in.Code = strings.TrimSpace(in.Code)
	if in.Code == "" {
		in.Code = strings.ToUpper(shared.NewID("ag"))
	}
	in.Name = strings.TrimSpace(in.Name)
	in.FiscalYearID = strings.TrimSpace(in.FiscalYearID)
	in.AccountID = strings.TrimSpace(in.AccountID)
	if in.Name == "" {
		in.Name = "Anggaran"
	}
	in.ControlMode = strings.TrimSpace(in.ControlMode)
	if in.ControlMode == "" {
		in.ControlMode = "warn"
	}
	if in.FiscalYearID == "" || in.AccountID == "" {
		return nil, shared.BadRequest("Tahun buku dan akun wajib diisi.")
	}
	acc, err := postableAccount(ctx, s.pool, in.AccountID, "Akun")
	if err != nil {
		return nil, err
	}
	if err := checkControlMode(in.ControlMode, acc.RootType); err != nil {
		return nil, err
	}
	annualAmt, err := shared.ParseMoney(in.AnnualAmount)
	if err != nil || annualAmt.IsNegative() {
		return nil, shared.BadRequest("Nilai anggaran tahunan tidak boleh negatif.")
	}
	monthly, err := parseMonthly(in.MonthlyAmounts)
	if err != nil {
		return nil, err
	}
	monthlyJSON, err := json.Marshal(monthly)
	if err != nil {
		return nil, shared.Internal("Gagal memproses anggaran bulanan.", err)
	}
	active := true
	if in.Active != nil {
		active = *in.Active
	}

	id := shared.NewID("bgt")
	var b *Budget
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO budget (
				id, code, name, fiscal_year_id, branch_id, account_id, department_id, project_id,
				control_mode, annual_amount, monthly_amounts, notes, active, created_by
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::numeric, $11::jsonb, $12, $13, $14)
		`, id, in.Code, in.Name, in.FiscalYearID, emptyToNil(in.BranchID), in.AccountID,
			emptyToNil(in.DepartmentID), emptyToNil(in.ProjectID), in.ControlMode,
			shared.FormatMoney(annualAmt), monthlyJSON, strings.TrimSpace(in.Notes), active, actor.ID); err != nil {
			return writeError(err, "Kode anggaran sudah ada.", "Gagal membuat anggaran.")
		}
		var err error
		if b, err = one(ctx, tx, scanBudget, "Anggaran tidak ditemukan.", budgetSelect+" WHERE b.id = $1", id); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "budget_create", "budget", id, b.BranchID, nil, b, "Buat anggaran", meta)
	})
	if err != nil {
		return nil, err
	}
	return b, nil
}

// UpdateBudget updates an existing budget record (FIN-16).
func (s *Service) UpdateBudget(ctx context.Context, actor *auth.Actor, id string, in UpdateBudgetInput, meta system.AuditMeta) (*Budget, error) {
	if err := auth.Authorize(actor, "accounting:create", ""); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	before, err := scanBudget(tx.QueryRow(ctx, budgetSelect+" WHERE b.id = $1 FOR UPDATE OF b", strings.TrimSpace(id)))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Anggaran tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca anggaran.", err)
	}
	if before.BranchID != nil && !actor.HasBranch(*before.BranchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang anggaran ini.")
	}
	if before.BranchID == nil {
		if err := s.requireAllBranches(ctx, actor); err != nil {
			return nil, err
		}
	}

	name := before.Name
	if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
		name = strings.TrimSpace(*in.Name)
	}
	controlMode := before.ControlMode
	if in.ControlMode != nil && strings.TrimSpace(*in.ControlMode) != "" {
		controlMode = strings.TrimSpace(*in.ControlMode)
		var rootType string
		if err := tx.QueryRow(ctx, `SELECT root_type FROM account WHERE id = $1`, before.AccountID).Scan(&rootType); err != nil {
			return nil, shared.Internal("Gagal membaca akun.", err)
		}
		if err := checkControlMode(controlMode, rootType); err != nil {
			return nil, err
		}
	}
	annualAmountStr := before.AnnualAmount
	if in.AnnualAmount != nil && strings.TrimSpace(*in.AnnualAmount) != "" {
		amt, err := shared.ParseMoney(*in.AnnualAmount)
		if err != nil || amt.IsNegative() {
			return nil, shared.BadRequest("Nilai anggaran tahunan tidak boleh negatif.")
		}
		annualAmountStr = shared.FormatMoney(amt)
	}
	monthly := before.MonthlyAmounts
	if in.MonthlyAmounts != nil {
		if monthly, err = parseMonthly(in.MonthlyAmounts); err != nil {
			return nil, err
		}
	}
	monthlyJSON, err := json.Marshal(monthly)
	if err != nil {
		return nil, shared.Internal("Gagal memproses anggaran bulanan.", err)
	}
	notes := before.Notes
	if in.Notes != nil {
		notes = strings.TrimSpace(*in.Notes)
	}
	active := before.Active
	if in.Active != nil {
		active = *in.Active
	}

	if _, err := tx.Exec(ctx, `
		UPDATE budget
		SET name = $2, control_mode = $3, annual_amount = $4::numeric, monthly_amounts = $5::jsonb,
		    notes = $6, active = $7, updated_at = now()
		WHERE id = $1
	`, before.ID, name, controlMode, annualAmountStr, monthlyJSON, notes, active); err != nil {
		return nil, shared.Internal("Gagal memperbarui anggaran.", err)
	}
	after, err := one(ctx, tx, scanBudget, "Anggaran tidak ditemukan.", budgetSelect+" WHERE b.id = $1", before.ID)
	if err != nil {
		return nil, err
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "budget_update", "budget", &after.ID, after.BranchID, before, after, "Ubah anggaran", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit transaksi.", err)
	}
	return after, nil
}

// BudgetVsActual membandingkan anggaran dengan jurnal terposting (FIN-16). Realisasi dibatasi
// cabang pengguna dan tidak memasukkan saldo awal maupun jurnal penutup.
func (s *Service) BudgetVsActual(ctx context.Context, actor *auth.Actor, f BudgetFilter) ([]BudgetVsActualRow, error) {
	if err := auth.AuthorizeAny(actor, viewAccounting, f.BranchID); err != nil {
		return nil, err
	}
	w := f.where(actor)
	w.parts = append(w.parts, "b.active")
	// $1 = cabang pengguna (ditambahkan pertama oleh BudgetFilter.where).
	rows, err := s.pool.Query(ctx, `
		SELECT b.id, b.code, b.name, b.fiscal_year_id, fy.name, b.branch_id, COALESCE(br.name, 'Semua cabang'),
		       b.account_id, a.code, a.name, b.department_id, COALESCE(dp.name, ''), b.project_id, COALESCE(pj.name, ''),
		       b.control_mode, b.annual_amount::text,
		       (SELECT COALESCE(sum(CASE WHEN a.root_type IN ('income', 'liability', 'equity')
		                                 THEN jl.credit - jl.debit ELSE jl.debit - jl.credit END), 0)
		        FROM journal_line jl JOIN journal_entry je ON je.id = jl.entry_id
		        WHERE jl.account_id = b.account_id
		          AND je.posting_date BETWEEN fy.start_date AND fy.end_date
		          AND NOT je.is_closing AND NOT je.is_opening
		          AND jl.branch_id = ANY($1)
		          AND (b.branch_id IS NULL OR jl.branch_id = b.branch_id)
		          AND (b.department_id IS NULL OR jl.department_id = b.department_id)
		          AND (b.project_id IS NULL OR jl.project_id = b.project_id))::text
		FROM budget b`+budgetNames+w.sql()+" ORDER BY a.code, b.code", w.args...)
	if err != nil {
		return nil, shared.Internal("Gagal menghitung realisasi anggaran.", err)
	}
	defer rows.Close()

	out := []BudgetVsActualRow{}
	for rows.Next() {
		var r BudgetVsActualRow
		var budgetStr, actualStr string
		if err := rows.Scan(
			&r.BudgetID, &r.Code, &r.Name, &r.FiscalYearID, &r.FiscalYearName, &r.BranchID, &r.BranchName,
			&r.AccountID, &r.AccountCode, &r.AccountName, &r.DepartmentID, &r.DepartmentName, &r.ProjectID, &r.ProjectName,
			&r.ControlMode, &budgetStr, &actualStr,
		); err != nil {
			return nil, shared.Internal("Gagal membaca realisasi anggaran.", err)
		}
		budget, actual := dec(budgetStr), dec(actualStr)
		util := decimal.Zero
		if budget.IsPositive() {
			util = shared.RoundMoney(actual.Mul(decimal.NewFromInt(100)).Div(budget))
		}
		r.Status = "ok"
		if actual.GreaterThan(budget) {
			r.Status = r.ControlMode
		}
		r.BudgetAmount = shared.FormatMoney(budget)
		r.ActualAmount = shared.FormatMoney(actual)
		r.Variance = shared.FormatMoney(budget.Sub(actual))
		r.UtilizationPercent = shared.FormatMoney(util)
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca realisasi anggaran.", err)
	}
	return out, nil
}
