package f7payroll

// Komponen gaji (HR-07), nilai gaji bertanggal efektif, dan pengaturan per karyawan/cabang.

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Jenis komponen: earning (penghasilan), deduction (potongan), pension (iuran pensiun/hari tua
// dibayar karyawan di luar BPJS; pengurang PPh 21).
type Component struct {
	ID             string `json:"id"`
	Code           string `json:"code"`
	Name           string `json:"name"`
	Kind           string `json:"kind"`
	IsBase         bool   `json:"isBase"`
	Fixed          bool   `json:"fixed"`
	Taxable        bool   `json:"taxable"`
	BPJSHealth     bool   `json:"bpjsHealth"`
	BPJSEmployment bool   `json:"bpjsEmployment"`
	OvertimeBase   bool   `json:"overtimeBase"`
	THRBase        bool   `json:"thrBase"`
	Active         bool   `json:"active"`
}

const componentCols = `id, code, name, kind, is_base, fixed, taxable, bpjs_health, bpjs_employment, overtime_base, thr_base, active`

func scanComponent(r pgx.Rows, c *Component) error {
	return r.Scan(&c.ID, &c.Code, &c.Name, &c.Kind, &c.IsBase, &c.Fixed, &c.Taxable, &c.BPJSHealth, &c.BPJSEmployment, &c.OvertimeBase, &c.THRBase, &c.Active)
}

func (s *Service) ListComponents(ctx context.Context, actor *auth.Actor) ([]Component, error) {
	if err := manage(actor, ""); err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, scanComponent, `SELECT `+componentCols+` FROM payroll_component ORDER BY code`)
}

func (s *Service) SaveComponent(ctx context.Context, actor *auth.Actor, id string, in Component, meta system.AuditMeta) (map[string]string, error) {
	if err := manage(actor, "", PermCreate); err != nil {
		return nil, err
	}
	in.Code, in.Name = strings.TrimSpace(in.Code), strings.TrimSpace(in.Name)
	if in.Code == "" || in.Name == "" {
		return nil, shared.BadRequest("Kode dan nama komponen wajib diisi.")
	}
	if in.Kind != "earning" && in.Kind != "deduction" && in.Kind != "pension" {
		return nil, shared.BadRequest("Jenis komponen tidak dikenal.")
	}
	if in.Kind != "earning" && (in.IsBase || in.Taxable || in.BPJSHealth || in.BPJSEmployment || in.OvertimeBase || in.THRBase) {
		return nil, shared.BadRequest("Penanda pajak, BPJS, lembur, dan THR hanya untuk komponen penghasilan.")
	}
	if in.IsBase && !in.Fixed {
		return nil, shared.BadRequest("Gaji pokok harus komponen tetap.")
	}
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		action := "payroll_component.update"
		if id == "" {
			id, action = shared.NewID("pcm"), "payroll_component.create"
			if _, err := tx.Exec(ctx, `INSERT INTO payroll_component (`+componentCols+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
				id, in.Code, in.Name, in.Kind, in.IsBase, in.Fixed, in.Taxable, in.BPJSHealth, in.BPJSEmployment, in.OvertimeBase, in.THRBase, true); err != nil {
				return err
			}
		} else {
			// Jenis tidak bisa diubah supaya riwayat tetap bermakna.
			tag, err := tx.Exec(ctx, `UPDATE payroll_component SET code=$2, name=$3, is_base=$4, fixed=$5, taxable=$6, bpjs_health=$7,
				bpjs_employment=$8, overtime_base=$9, thr_base=$10, active=$11 WHERE id=$1 AND kind=$12`,
				id, in.Code, in.Name, in.IsBase, in.Fixed, in.Taxable, in.BPJSHealth, in.BPJSEmployment, in.OvertimeBase, in.THRBase, in.Active, in.Kind)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return shared.Conflict("Komponen tidak ditemukan atau jenisnya diubah.")
			}
		}
		return audit(ctx, tx, actor, action, "payroll_component", id, "", map[string]any{"code": in.Code}, "", meta)
	})
	return map[string]string{"id": id}, err
}

// employeeBranch memastikan actor boleh mengelola karyawan ini dan mengembalikan cabangnya.
func (s *Service) employeeBranch(ctx context.Context, q querier, actor *auth.Actor, employeeID string, perms ...string) (string, error) {
	var branch string
	err := q.QueryRow(ctx, `SELECT branch_id FROM hr_employee WHERE id=$1`, employeeID).Scan(&branch)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", shared.NotFound("Karyawan tidak ditemukan.")
	}
	if err != nil {
		return "", dbErr(err)
	}
	return branch, manage(actor, branch, perms...)
}

// EmployeeSetup adalah ringkasan pengaturan payroll per karyawan.
type EmployeeSetup struct {
	ID             string `json:"id"`
	EmployeeNumber string `json:"employeeNumber"`
	EmployeeName   string `json:"employeeName"`
	BranchID       string `json:"branchId"`
	BranchName     string `json:"branchName"`
	PtkpStatus     string `json:"ptkpStatus"`
	TaxMethod      string `json:"taxMethod"`
	BPJSHealth     bool   `json:"bpjsHealth"`
	BPJSJHT        bool   `json:"bpjsJht"`
	BPJSJP         bool   `json:"bpjsJp"`
	BPJSJKK        bool   `json:"bpjsJkk"`
	BPJSJKM        bool   `json:"bpjsJkm"`
	FixedSalary    string `json:"fixedSalary"`
}

func (s *Service) ListEmployeeSetups(ctx context.Context, actor *auth.Actor, branchID string) ([]EmployeeSetup, error) {
	branches, err := scope(actor, branchID)
	if err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, func(r pgx.Rows, e *EmployeeSetup) error {
		return r.Scan(&e.ID, &e.EmployeeNumber, &e.EmployeeName, &e.BranchID, &e.BranchName, &e.PtkpStatus, &e.TaxMethod,
			&e.BPJSHealth, &e.BPJSJHT, &e.BPJSJP, &e.BPJSJKK, &e.BPJSJKM, &e.FixedSalary)
	}, `SELECT e.id, e.employee_number, e.full_name, e.branch_id, b.name, e.ptkp_status, COALESCE(p.tax_method,'gross'),
			COALESCE(p.bpjs_health,false), COALESCE(p.bpjs_jht,false), COALESCE(p.bpjs_jp,false), COALESCE(p.bpjs_jkk,false), COALESCE(p.bpjs_jkm,false),
			COALESCE((SELECT sum(x.amount) FROM (SELECT DISTINCT ON (s.component_id) s.amount, c.fixed, c.kind FROM payroll_salary s
				JOIN payroll_component c ON c.id=s.component_id WHERE s.employee_id=e.id AND s.effective_from <= `+shared.TodaySQL+`
				ORDER BY s.component_id, s.effective_from DESC) x WHERE x.fixed AND x.kind='earning'), 0)::numeric(20,2)::text
		FROM hr_employee e JOIN branch b ON b.id=e.branch_id LEFT JOIN payroll_profile p ON p.employee_id=e.id
		WHERE e.branch_id = ANY($1) ORDER BY e.employee_number`, branches)
}

type ProfileInput struct {
	TaxMethod  string `json:"taxMethod"`
	BPJSHealth bool   `json:"bpjsHealth"`
	BPJSJHT    bool   `json:"bpjsJht"`
	BPJSJP     bool   `json:"bpjsJp"`
	BPJSJKK    bool   `json:"bpjsJkk"`
	BPJSJKM    bool   `json:"bpjsJkm"`
}

func (s *Service) SaveProfile(ctx context.Context, actor *auth.Actor, employeeID string, in ProfileInput, meta system.AuditMeta) (map[string]string, error) {
	if in.TaxMethod != "gross" && in.TaxMethod != "gross_up" && in.TaxMethod != "net" {
		return nil, shared.BadRequest("Metode PPh 21 harus gross, gross_up, atau net.")
	}
	branch, err := s.employeeBranch(ctx, s.pool, actor, employeeID, PermCreate)
	if err != nil {
		return nil, err
	}
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO payroll_profile (employee_id, tax_method, bpjs_health, bpjs_jht, bpjs_jp, bpjs_jkk, bpjs_jkm, updated_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT (employee_id) DO UPDATE SET tax_method=$2, bpjs_health=$3, bpjs_jht=$4, bpjs_jp=$5,
			bpjs_jkk=$6, bpjs_jkm=$7, updated_by=$8, updated_at=now()`,
			employeeID, in.TaxMethod, in.BPJSHealth, in.BPJSJHT, in.BPJSJP, in.BPJSJKK, in.BPJSJKM, actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "payroll_profile.update", "payroll_profile", employeeID, branch, nil, "", meta)
	})
	return map[string]string{"id": employeeID}, err
}

type Salary struct {
	ID            string `json:"id"`
	ComponentID   string `json:"componentId"`
	ComponentName string `json:"componentName"`
	Kind          string `json:"kind"`
	EffectiveFrom string `json:"effectiveFrom"`
	Amount        string `json:"amount"`
}

func (s *Service) ListSalaries(ctx context.Context, actor *auth.Actor, employeeID string) ([]Salary, error) {
	if _, err := s.employeeBranch(ctx, s.pool, actor, employeeID); err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, func(r pgx.Rows, v *Salary) error {
		return r.Scan(&v.ID, &v.ComponentID, &v.ComponentName, &v.Kind, &v.EffectiveFrom, &v.Amount)
	}, `SELECT s.id, c.id, c.name, c.kind, s.effective_from::text, s.amount::text FROM payroll_salary s
		JOIN payroll_component c ON c.id=s.component_id WHERE s.employee_id=$1 ORDER BY s.effective_from DESC, c.code`, employeeID)
}

type SalaryInput struct {
	ComponentID   string `json:"componentId"`
	EffectiveFrom string `json:"effectiveFrom"`
	Amount        string `json:"amount"`
}

func (s *Service) AddSalary(ctx context.Context, actor *auth.Actor, employeeID string, in SalaryInput, meta system.AuditMeta) (map[string]string, error) {
	branch, err := s.employeeBranch(ctx, s.pool, actor, employeeID, PermCreate)
	if err != nil {
		return nil, err
	}
	eff, err := parseDate(in.EffectiveFrom, "Berlaku sejak")
	if err != nil {
		return nil, err
	}
	amount, err := money(in.Amount, "Nilai")
	if err != nil {
		return nil, err
	}
	id := shared.NewID("pys")
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		var code string
		if err := tx.QueryRow(ctx, `SELECT code FROM payroll_component WHERE id=$1 AND active`, in.ComponentID).Scan(&code); err != nil {
			return shared.BadRequest("Komponen tidak ditemukan atau tidak aktif.")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO payroll_salary (id, employee_id, component_id, effective_from, amount, created_by) VALUES ($1,$2,$3,$4,$5::numeric,$6)`,
			id, employeeID, in.ComponentID, iso(eff), fm(amount), actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "payroll_salary.create", "payroll_salary", id, branch,
			map[string]any{"component": code, "effectiveFrom": iso(eff)}, "", meta)
	})
	return map[string]string{"id": id}, err
}

type OpeningInput struct {
	TaxYear      int    `json:"taxYear"`
	ThroughMonth int    `json:"throughMonth"`
	Gross        string `json:"gross"`
	Pension      string `json:"pension"`
	Tax          string `json:"tax"`
}

// SaveOpening mencatat penghasilan tahun berjalan yang sudah dipotong di luar sistem.
func (s *Service) SaveOpening(ctx context.Context, actor *auth.Actor, employeeID string, in OpeningInput, meta system.AuditMeta) (map[string]string, error) {
	branch, err := s.employeeBranch(ctx, s.pool, actor, employeeID, PermCreate)
	if err != nil {
		return nil, err
	}
	gross, err := money(in.Gross, "Penghasilan bruto")
	if err != nil {
		return nil, err
	}
	pension, err := money(in.Pension, "Iuran pensiun")
	if err != nil {
		return nil, err
	}
	tax, err := money(in.Tax, "PPh 21 dipotong")
	if err != nil {
		return nil, err
	}
	if in.TaxYear < 2024 || in.ThroughMonth < 1 || in.ThroughMonth > 11 {
		return nil, shared.BadRequest("Tahun pajak atau bulan terakhir tidak valid.")
	}
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		var used bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payroll_line l JOIN payroll_run r ON r.id=l.run_id
			WHERE l.employee_id=$1 AND r.status IN ('posted','paid') AND left(r.period,4)=$2::int::text)`, employeeID, in.TaxYear).Scan(&used); err != nil {
			return err
		}
		if used {
			return shared.Conflict("Saldo awal tidak bisa diubah setelah ada payroll diposting di tahun itu.")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO payroll_opening (employee_id, tax_year, through_month, gross, pension, tax, created_by)
			VALUES ($1,$2,$3,$4::numeric,$5::numeric,$6::numeric,$7) ON CONFLICT (employee_id, tax_year)
			DO UPDATE SET through_month=$3, gross=$4::numeric, pension=$5::numeric, tax=$6::numeric, created_by=$7, created_at=now()`,
			employeeID, in.TaxYear, in.ThroughMonth, fm(gross), fm(pension), fm(tax), actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "payroll_opening.save", "payroll_opening", employeeID, branch,
			map[string]any{"taxYear": in.TaxYear, "throughMonth": in.ThroughMonth}, "", meta)
	})
	return map[string]string{"id": employeeID}, err
}

type BranchSetting struct {
	ID              string `json:"id"`
	BranchName      string `json:"branchName"`
	JKKRiskClass    string `json:"jkkRiskClass"`
	ProrationMethod string `json:"prorationMethod"`
}

func (s *Service) ListBranchSettings(ctx context.Context, actor *auth.Actor) ([]BranchSetting, error) {
	branches, err := scope(actor, "")
	if err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, func(r pgx.Rows, v *BranchSetting) error {
		return r.Scan(&v.ID, &v.BranchName, &v.JKKRiskClass, &v.ProrationMethod)
	}, `SELECT b.id, b.name, COALESCE(s.jkk_risk_class,''), COALESCE(s.proration_method,'') FROM branch b
		LEFT JOIN payroll_branch_setting s ON s.branch_id=b.id WHERE b.id = ANY($1) ORDER BY b.code`, branches)
}

func (s *Service) SaveBranchSetting(ctx context.Context, actor *auth.Actor, branchID string, in BranchSetting, meta system.AuditMeta) (map[string]string, error) {
	if err := manage(actor, branchID, PermCreate); err != nil {
		return nil, err
	}
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO payroll_branch_setting (branch_id, jkk_risk_class, proration_method, updated_by) VALUES ($1,$2,$3,$4)
			ON CONFLICT (branch_id) DO UPDATE SET jkk_risk_class=$2, proration_method=$3, updated_by=$4, updated_at=now()`,
			branchID, in.JKKRiskClass, in.ProrationMethod, actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "payroll_branch_setting.update", "payroll_branch_setting", branchID, branchID, in, "", meta)
	})
	return map[string]string{"id": branchID}, err
}
