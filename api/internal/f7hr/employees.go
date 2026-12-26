package f7hr

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// D-04: hanya izinkan TK/0..3 dan K/0..3 agar selaras dengan tabel TER PPh 21 payroll.
var ptkpPattern = regexp.MustCompile(`^(TK|K)/[0-3]$`)
var digitsPattern = regexp.MustCompile(`^[0-9]{15,16}$`)

type Department struct {
	ID         string `json:"id"`
	Code       string `json:"code"`
	Name       string `json:"name"`
	ParentID   string `json:"parentId"`
	ParentName string `json:"parentName"`
	Active     bool   `json:"active"`
}

type DepartmentInput struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	ParentID string `json:"parentId"`
	Active   *bool  `json:"active"`
}

func (s *Service) ListDepartments(ctx context.Context, actor *auth.Actor) ([]Department, error) {
	if err := access(actor, ""); err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, func(r pgx.Rows, d *Department) error {
		return r.Scan(&d.ID, &d.Code, &d.Name, &d.ParentID, &d.ParentName, &d.Active)
	}, `SELECT d.id, d.code, d.name, COALESCE(d.parent_id,''), COALESCE(p.name,''), d.active
		FROM hr_department d LEFT JOIN hr_department p ON p.id = d.parent_id ORDER BY d.code`)
}

func (s *Service) SaveDepartment(ctx context.Context, actor *auth.Actor, id string, in DepartmentInput, meta system.AuditMeta) (map[string]string, error) {
	if err := access(actor, "", PermCreate); err != nil {
		return nil, err
	}
	in.Code, in.Name = strings.TrimSpace(in.Code), strings.TrimSpace(in.Name)
	if in.Code == "" || in.Name == "" {
		return nil, shared.BadRequest("Kode dan nama departemen wajib diisi.")
	}
	active := in.Active == nil || *in.Active
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('f7hr:org', 0))`); err != nil {
			return err
		}
		action := "hr_department.update"
		if id == "" {
			id, action = shared.NewID("dep"), "hr_department.create"
			if _, err := tx.Exec(ctx, `INSERT INTO hr_department (id, code, name, parent_id, active) VALUES ($1,$2,$3,$4,$5)`,
				id, in.Code, in.Name, nilIfEmpty(in.ParentID), active); err != nil {
				return err
			}
		} else {
			if in.ParentID != "" {
				var cycle bool
				if err := tx.QueryRow(ctx, `WITH RECURSIVE up AS (
					SELECT id, parent_id FROM hr_department WHERE id = $1
					UNION SELECT d.id, d.parent_id FROM hr_department d JOIN up ON d.id = up.parent_id)
					SELECT EXISTS (SELECT 1 FROM up WHERE id = $2)`, in.ParentID, id).Scan(&cycle); err != nil {
					return err
				}
				if cycle {
					return shared.BadRequest("Induk departemen membentuk lingkaran.")
				}
			}
			tag, err := tx.Exec(ctx, `UPDATE hr_department SET code=$2, name=$3, parent_id=$4, active=$5 WHERE id=$1`,
				id, in.Code, in.Name, nilIfEmpty(in.ParentID), active)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return shared.NotFound("Departemen tidak ditemukan.")
			}
		}
		return audit(ctx, tx, actor, action, "hr_department", id, "", in, "", meta)
	})
	return map[string]string{"id": id}, err
}

// Employee adalah data karyawan tanpa data sensitif.
type Employee struct {
	ID              string `json:"id"`
	EmployeeNumber  string `json:"employeeNumber"`
	FullName        string `json:"fullName"`
	BranchID        string `json:"branchId"`
	BranchName      string `json:"branchName"`
	DepartmentID    string `json:"departmentId"`
	DepartmentName  string `json:"departmentName"`
	Position        string `json:"position"`
	ManagerID       string `json:"managerId"`
	ManagerName     string `json:"managerName"`
	JoinDate        string `json:"joinDate"`
	EndDate         string `json:"endDate"`
	Active          bool   `json:"active"`
	PtkpStatus      string `json:"ptkpStatus"`
	WorkDaysPerWeek int    `json:"workDaysPerWeek"`
	ShortestWeekday int    `json:"shortestWeekday"`
	UserEmail       string `json:"userEmail"`
	Version         int    `json:"version"`
	// Sensitive hanya diisi pada detail untuk pemegang hr_payroll:create.
	Sensitive *Sensitive `json:"sensitive,omitempty"`

	userID string
}

// Sensitive disimpan terenkripsi.
type Sensitive struct {
	NIK         string `json:"nik"`
	NPWP        string `json:"npwp"`
	BankName    string `json:"bankName"`
	BankAccount string `json:"bankAccount"`
	BankHolder  string `json:"bankHolder"`
	Religion    string `json:"religion"`
}

type EmployeeInput struct {
	EmployeeNumber  string `json:"employeeNumber"`
	FullName        string `json:"fullName"`
	BranchID        string `json:"branchId"`     // hanya saat membuat; pindah cabang lewat mutasi
	DepartmentID    string `json:"departmentId"` // hanya saat membuat
	Position        string `json:"position"`     // hanya saat membuat
	ManagerID       string `json:"managerId"`
	UserEmail       string `json:"userEmail"`
	JoinDate        string `json:"joinDate"`
	EndDate         string `json:"endDate"`
	PtkpStatus      string `json:"ptkpStatus"`
	WorkDaysPerWeek int    `json:"workDaysPerWeek"`
	ShortestWeekday int    `json:"shortestWeekday"`
	Version         int    `json:"version"`
	// Sensitive nil = tidak diubah.
	Sensitive *Sensitive `json:"sensitive"`
}

const employeeSelect = `SELECT e.id, e.employee_number, e.full_name, e.branch_id, b.name, COALESCE(e.department_id,''), COALESCE(d.name,''),
	e.position_name, COALESCE(e.manager_id,''), COALESCE(m.full_name,''), e.join_date::text, COALESCE(e.end_date::text,''), e.active,
	e.ptkp_status, e.work_days_per_week, COALESCE(e.shortest_weekday,0), COALESCE(u.email,''), e.version, COALESCE(e.user_id,'')
	FROM hr_employee e JOIN branch b ON b.id = e.branch_id LEFT JOIN hr_department d ON d.id = e.department_id
	LEFT JOIN hr_employee m ON m.id = e.manager_id LEFT JOIN app_user u ON u.id = e.user_id`

func scanEmployee(r pgx.Row, e *Employee) error {
	return r.Scan(&e.ID, &e.EmployeeNumber, &e.FullName, &e.BranchID, &e.BranchName, &e.DepartmentID, &e.DepartmentName,
		&e.Position, &e.ManagerID, &e.ManagerName, &e.JoinDate, &e.EndDate, &e.Active,
		&e.PtkpStatus, &e.WorkDaysPerWeek, &e.ShortestWeekday, &e.UserEmail, &e.Version, &e.userID)
}

// employeeFor memuat karyawan dan memeriksa akses cabang; lock mengunci barisnya.
func (s *Service) employeeFor(ctx context.Context, q Querier, actor *auth.Actor, id string, lock bool) (*Employee, error) {
	if lock {
		if _, err := q.Exec(ctx, `SELECT 1 FROM hr_employee WHERE id = $1 FOR UPDATE`, id); err != nil {
			return nil, dbErr(err)
		}
	}
	var e Employee
	err := scanEmployee(q.QueryRow(ctx, employeeSelect+` WHERE e.id = $1`, id), &e)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Karyawan tidak ditemukan.")
	}
	if err != nil {
		return nil, dbErr(err)
	}
	if !actor.HasBranch(e.BranchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang karyawan ini.")
	}
	return &e, nil
}

func (s *Service) ListEmployees(ctx context.Context, actor *auth.Actor, branchID string) ([]Employee, error) {
	branches, err := scope(actor, branchID)
	if err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, func(r pgx.Rows, e *Employee) error { return scanEmployee(r, e) },
		employeeSelect+` WHERE e.branch_id = ANY($1) ORDER BY e.employee_number`, branches)
}

func (s *Service) sensitiveOf(ctx context.Context, q Querier, employeeID string) (*Sensitive, error) {
	var out Sensitive
	var enc [5]string
	if err := q.QueryRow(ctx, `SELECT nik_enc, npwp_enc, bank_name, bank_account_enc, bank_holder_enc, religion_enc FROM hr_employee WHERE id=$1`, employeeID).
		Scan(&enc[0], &enc[1], &out.BankName, &enc[2], &enc[3], &enc[4]); err != nil {
		return nil, dbErr(err)
	}
	targets := []*string{&out.NIK, &out.NPWP, &out.BankAccount, &out.BankHolder, &out.Religion}
	for i, column := range []string{"nik", "npwp", "bank_account", "bank_holder", "religion"} {
		plain, err := s.open(enc[i], employeeID+":"+column)
		if err != nil {
			return nil, err
		}
		*targets[i] = plain
	}
	return &out, nil
}

func (s *Service) GetEmployee(ctx context.Context, actor *auth.Actor, id string) (*Employee, error) {
	if err := access(actor, ""); err != nil {
		return nil, err
	}
	e, err := s.employeeFor(ctx, s.pool, actor, id, false)
	if err != nil {
		return nil, err
	}
	if actor.HasPermission(PermCreate) {
		if e.Sensitive, err = s.sensitiveOf(ctx, s.pool, id); err != nil {
			return nil, err
		}
	}
	return e, nil
}

func (s *Service) SaveEmployee(ctx context.Context, actor *auth.Actor, id string, in EmployeeInput, meta system.AuditMeta) (*Employee, error) {
	if err := access(actor, "", PermCreate); err != nil {
		return nil, err
	}
	in.EmployeeNumber, in.FullName = strings.TrimSpace(in.EmployeeNumber), strings.TrimSpace(in.FullName)
	if in.EmployeeNumber == "" || in.FullName == "" {
		return nil, shared.BadRequest("Nomor induk dan nama karyawan wajib diisi.")
	}
	if in.WorkDaysPerWeek != 5 && in.WorkDaysPerWeek != 6 {
		return nil, shared.BadRequest("Hari kerja per minggu harus 5 atau 6.")
	}
	if in.ShortestWeekday < 0 || in.ShortestWeekday > 6 {
		return nil, shared.BadRequest("Hari kerja terpendek tidak valid.")
	}
	in.PtkpStatus = strings.ToUpper(strings.TrimSpace(in.PtkpStatus))
	if in.PtkpStatus != "" && !ptkpPattern.MatchString(in.PtkpStatus) {
		return nil, shared.BadRequest("Status PTKP tidak valid.")
	}
	join, err := parseDate(in.JoinDate, "Tanggal masuk")
	if err != nil {
		return nil, err
	}
	var end *string
	if in.EndDate != "" {
		t, err := parseDate(in.EndDate, "Tanggal keluar")
		if err != nil {
			return nil, err
		}
		if t.Before(join) {
			return nil, shared.BadRequest("Tanggal keluar tidak boleh sebelum tanggal masuk.")
		}
		v := iso(t)
		end = &v
	}
	if sens := in.Sensitive; sens != nil {
		sens.NIK, sens.NPWP = strings.TrimSpace(sens.NIK), strings.NewReplacer(".", "", "-", "", " ", "").Replace(sens.NPWP)
		if sens.NIK != "" && (len(sens.NIK) != 16 || !digitsPattern.MatchString(sens.NIK)) {
			return nil, shared.BadRequest("NIK harus 16 digit.")
		}
		if sens.NPWP != "" && !digitsPattern.MatchString(sens.NPWP) {
			return nil, shared.BadRequest("NPWP harus 15 atau 16 digit.")
		}
	}

	creating := id == ""
	if creating {
		id = shared.NewID("emp")
		if err := access(actor, in.BranchID, PermCreate); err != nil || in.BranchID == "" {
			if err == nil {
				err = shared.BadRequest("Cabang wajib dipilih.")
			}
			return nil, err
		}
	}
	var out *Employee
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('f7hr:org', 0))`); err != nil {
			return err
		}
		var current *Employee
		if !creating {
			var err error
			if current, err = s.employeeFor(ctx, tx, actor, id, true); err != nil {
				return err
			}
			if current.Version != in.Version {
				return shared.Conflict("Data sudah diubah pengguna lain. Muat ulang.")
			}
		}
		var userID *string
		if email := strings.ToLower(strings.TrimSpace(in.UserEmail)); email != "" {
			var v string
			if err := tx.QueryRow(ctx, `SELECT id FROM app_user WHERE lower(email) = $1`, email).Scan(&v); err != nil {
				return shared.BadRequest("Pengguna dengan email tersebut tidak ditemukan.")
			}
			userID = &v
		}
		if current != nil && current.userID == actor.ID && (userID == nil || *userID != actor.ID) {
			return shared.Forbidden("Anda tidak boleh melepas tautan akun dari data Anda sendiri.")
		}
		if in.ManagerID != "" {
			if _, err := s.employeeFor(ctx, tx, actor, in.ManagerID, false); err != nil {
				return err
			}
			var cycle bool
			if err := tx.QueryRow(ctx, `WITH RECURSIVE up AS (
				SELECT id, manager_id FROM hr_employee WHERE id = $1
				UNION SELECT e.id, e.manager_id FROM hr_employee e JOIN up ON e.id = up.manager_id)
				SELECT EXISTS (SELECT 1 FROM up WHERE id = $2)`, in.ManagerID, id).Scan(&cycle); err != nil {
				return err
			}
			if cycle {
				return shared.BadRequest("Atasan membentuk lingkaran.")
			}
		}
		shortest := any(nil)
		if in.ShortestWeekday > 0 {
			shortest = in.ShortestWeekday
		}
		if creating {
			if _, err := tx.Exec(ctx, `INSERT INTO hr_employee (id, employee_number, full_name, branch_id, department_id, position_name,
				manager_id, user_id, join_date, end_date, active, ptkp_status, work_days_per_week, shortest_weekday, created_by)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`,
				id, in.EmployeeNumber, in.FullName, in.BranchID, nilIfEmpty(in.DepartmentID), strings.TrimSpace(in.Position),
				nilIfEmpty(in.ManagerID), userID, iso(join), end, end == nil || *end >= iso(today()), in.PtkpStatus, in.WorkDaysPerWeek, shortest, actor.ID); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO hr_employment_change (id, employee_id, change_type, effective_date, to_branch_id, to_department_id, to_position, created_by)
				VALUES ($1,$2,'hire',$3,$4,$5,$6,$7)`, shared.NewID("hch"), id, iso(join), in.BranchID, nilIfEmpty(in.DepartmentID), strings.TrimSpace(in.Position), actor.ID); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `UPDATE hr_employee SET employee_number=$2, full_name=$3, manager_id=$4, user_id=$5, join_date=$6, end_date=$7,
			active=$8, ptkp_status=$9, work_days_per_week=$10, shortest_weekday=$11, version=version+1, updated_at=now() WHERE id=$1`,
			id, in.EmployeeNumber, in.FullName, nilIfEmpty(in.ManagerID), userID, iso(join), end, end == nil || *end >= iso(today()),
			in.PtkpStatus, in.WorkDaysPerWeek, shortest); err != nil {
			return err
		}
		if sens := in.Sensitive; sens != nil {
			enc := make([]string, 5)
			for i, f := range [][2]string{{"nik", sens.NIK}, {"npwp", sens.NPWP}, {"bank_account", strings.TrimSpace(sens.BankAccount)},
				{"bank_holder", strings.TrimSpace(sens.BankHolder)}, {"religion", strings.TrimSpace(sens.Religion)}} {
				v, err := s.seal(f[1], id+":"+f[0])
				if err != nil {
					return err
				}
				enc[i] = v
			}
			var hash *string
			if sens.NIK != "" {
				hash = s.blindIndex(sens.NIK)
			}
			if _, err := tx.Exec(ctx, `UPDATE hr_employee SET nik_enc=$2, nik_hash=$3, npwp_enc=$4, bank_name=$5, bank_account_enc=$6, bank_holder_enc=$7, religion_enc=$8 WHERE id=$1`,
				id, enc[0], hash, enc[1], strings.TrimSpace(sens.BankName), enc[2], enc[3], enc[4]); err != nil {
				return err
			}
		}
		var err error
		if out, err = s.employeeFor(ctx, tx, actor, id, false); err != nil {
			return err
		}
		action := "hr_employee.update"
		if creating {
			action = "hr_employee.create"
		}
		// Hanya penanda, bukan isi data.
		return audit(ctx, tx, actor, action, "hr_employee", id, out.BranchID,
			map[string]any{"employeeNumber": out.EmployeeNumber, "sensitiveChanged": in.Sensitive != nil}, "", meta)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

type EmploymentChange struct {
	ID                 string `json:"id"`
	ChangeType         string `json:"changeType"`
	EffectiveDate      string `json:"effectiveDate"`
	FromBranchName     string `json:"fromBranchName"`
	ToBranchName       string `json:"toBranchName"`
	FromDepartmentName string `json:"fromDepartmentName"`
	ToDepartmentName   string `json:"toDepartmentName"`
	FromPosition       string `json:"fromPosition"`
	ToPosition         string `json:"toPosition"`
	Reason             string `json:"reason"`
}

type ChangeInput struct {
	ChangeType    string `json:"changeType"`
	EffectiveDate string `json:"effectiveDate"`
	BranchID      string `json:"branchId"`
	DepartmentID  string `json:"departmentId"`
	Position      string `json:"position"`
	Reason        string `json:"reason"`
}

func (s *Service) ListChanges(ctx context.Context, actor *auth.Actor, employeeID string) ([]EmploymentChange, error) {
	if err := access(actor, ""); err != nil {
		return nil, err
	}
	if _, err := s.employeeFor(ctx, s.pool, actor, employeeID, false); err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, func(r pgx.Rows, c *EmploymentChange) error {
		return r.Scan(&c.ID, &c.ChangeType, &c.EffectiveDate, &c.FromBranchName, &c.ToBranchName, &c.FromDepartmentName, &c.ToDepartmentName, &c.FromPosition, &c.ToPosition, &c.Reason)
	}, `SELECT c.id, c.change_type, c.effective_date::text, COALESCE(fb.name,''), tb.name, COALESCE(fd.name,''), COALESCE(td.name,''), c.from_position, c.to_position, c.reason
		FROM hr_employment_change c LEFT JOIN branch fb ON fb.id = c.from_branch_id JOIN branch tb ON tb.id = c.to_branch_id
		LEFT JOIN hr_department fd ON fd.id = c.from_department_id LEFT JOIN hr_department td ON td.id = c.to_department_id
		WHERE c.employee_id = $1 ORDER BY c.effective_date DESC, c.created_at DESC`, employeeID)
}

// RecordChange mencatat mutasi/promosi dan langsung menerapkannya.
func (s *Service) RecordChange(ctx context.Context, actor *auth.Actor, employeeID string, in ChangeInput, meta system.AuditMeta) (*Employee, error) {
	if err := access(actor, "", PermCreate); err != nil {
		return nil, err
	}
	switch in.ChangeType {
	case "transfer", "promotion", "demotion", "other":
	default:
		return nil, shared.BadRequest("Jenis perubahan tidak valid.")
	}
	eff, err := parseDate(in.EffectiveDate, "Tanggal berlaku")
	if err != nil {
		return nil, err
	}
	if eff.After(today()) {
		return nil, shared.BadRequest("Tanggal berlaku tidak boleh di masa depan.")
	}
	var out *Employee
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		cur, err := s.employeeFor(ctx, tx, actor, employeeID, true)
		if err != nil {
			return err
		}
		branch, dept, position := cur.BranchID, cur.DepartmentID, cur.Position
		if in.BranchID != "" {
			branch = in.BranchID
		}
		if in.DepartmentID != "" {
			dept = in.DepartmentID
		}
		if p := strings.TrimSpace(in.Position); p != "" {
			position = p
		}
		if !actor.HasBranch(branch) {
			return shared.Forbidden("Anda tidak memiliki akses ke cabang tujuan.")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO hr_employment_change (id, employee_id, change_type, effective_date, from_branch_id, to_branch_id,
			from_department_id, to_department_id, from_position, to_position, reason, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
			shared.NewID("hch"), employeeID, in.ChangeType, iso(eff), cur.BranchID, branch, nilIfEmpty(cur.DepartmentID), nilIfEmpty(dept), cur.Position, position, in.Reason, actor.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE hr_employee SET branch_id=$2, department_id=$3, position_name=$4, version=version+1, updated_at=now() WHERE id=$1`,
			employeeID, branch, nilIfEmpty(dept), position); err != nil {
			return err
		}
		if out, err = s.employeeFor(ctx, tx, actor, employeeID, false); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "hr_employee."+in.ChangeType, "hr_employee", employeeID, branch, map[string]any{"effectiveDate": iso(eff)}, in.Reason, meta)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
