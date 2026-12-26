package f7hr

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

type Contract struct {
	ID               string `json:"id"`
	EmployeeID       string `json:"employeeId"`
	EmployeeName     string `json:"employeeName"`
	BranchName       string `json:"branchName"`
	ContractNumber   string `json:"contractNumber"`
	ContractType     string `json:"contractType"`
	StartDate        string `json:"startDate"`
	EndDate          string `json:"endDate"`
	ProbationEndDate string `json:"probationEndDate"`
	RegisteredAt     string `json:"registeredAt"`
	EndedAt          string `json:"endedAt"`
	ExtensionCount   int    `json:"extensionCount"`
	// Turunan untuk pengingat (PKWT).
	DaysLeft         *int   `json:"daysLeft"`
	NotifyBy         string `json:"notifyBy"`
	RegisterDeadline string `json:"registerDeadline"`
}

type ContractInput struct {
	EmployeeID       string `json:"employeeId"`
	ContractNumber   string `json:"contractNumber"`
	ContractType     string `json:"contractType"`
	StartDate        string `json:"startDate"`
	EndDate          string `json:"endDate"`
	ProbationEndDate string `json:"probationEndDate"`
}

// maxEnd adalah tanggal akhir terjauh (inklusif) untuk kontrak sepanjang months bulan.
func maxEnd(start time.Time, months int) time.Time { return addMonths(start, months).AddDate(0, 0, -1) }

// addMonths menambah bulan tanpa meluber ke bulan berikutnya (31 Jan + 1 bulan = 1 Mar tidak terjadi).
func addMonths(t time.Time, months int) time.Time {
	out := t.AddDate(0, months, 0)
	if out.Day() != t.Day() {
		out = out.AddDate(0, 0, -out.Day()+1) // tanggal 1 bulan sesudah target
	}
	return out
}

func holidaySet(ctx context.Context, q Querier, from, to time.Time) (map[string]bool, error) {
	list, err := collect(ctx, q, func(r pgx.Rows, v *string) error { return r.Scan(v) },
		`SELECT holiday_date::text FROM hr_holiday WHERE holiday_date BETWEEN $1 AND $2`, iso(from), iso(to))
	out := map[string]bool{}
	for _, d := range list {
		out[d] = true
	}
	return out, err
}

func isRestDay(d time.Time, workDays int) bool {
	return d.Weekday() == time.Sunday || (workDays == 5 && d.Weekday() == time.Saturday)
}

// ListContracts; endingWithin (hari) menyaring PKWT aktif yang akan berakhir.
func (s *Service) ListContracts(ctx context.Context, actor *auth.Actor, branchID, employeeID, endingWithin string) ([]Contract, error) {
	branches, err := scope(actor, branchID)
	if err != nil {
		return nil, err
	}
	within := -1
	if endingWithin != "" {
		if within, err = strconv.Atoi(endingWithin); err != nil || within < 0 {
			return nil, shared.BadRequest("Jumlah hari tidak valid.")
		}
	}
	list, err := collect(ctx, s.pool, func(r pgx.Rows, c *Contract) error {
		return r.Scan(&c.ID, &c.EmployeeID, &c.EmployeeName, &c.BranchName, &c.ContractNumber, &c.ContractType, &c.StartDate, &c.EndDate,
			&c.ProbationEndDate, &c.RegisteredAt, &c.EndedAt, &c.ExtensionCount)
	}, `SELECT c.id, c.employee_id, e.full_name, b.name, c.contract_number, c.contract_type, c.start_date::text, COALESCE(c.end_date::text,''),
			COALESCE(c.probation_end_date::text,''), COALESCE(c.registered_at::text,''), COALESCE(c.ended_at::text,''),
			(SELECT count(*) FROM hr_contract_extension x WHERE x.contract_id = c.id)
		FROM hr_contract c JOIN hr_employee e ON e.id = c.employee_id JOIN branch b ON b.id = e.branch_id
		WHERE e.branch_id = ANY($1) AND ($2 = '' OR c.employee_id = $2) ORDER BY c.start_date DESC, c.contract_number`, branches, employeeID)
	if err != nil {
		return nil, err
	}
	out := []Contract{}
	for _, c := range list {
		if c.ContractType == "pkwt" {
			start, _ := time.Parse(dateLayout, c.StartDate)
			end, _ := time.Parse(dateLayout, c.EndDate)
			var p PKWTParams
			if err := LoadParams(ctx, s.pool, "pkwt", start, &p); err != nil {
				return nil, err
			}
			if c.EndedAt == "" {
				left := int(end.Sub(today()).Hours() / 24)
				c.DaysLeft = &left
				c.NotifyBy = iso(end.AddDate(0, 0, -p.NoticeDays))
			}
			if c.RegisteredAt == "" {
				holidays, err := holidaySet(ctx, s.pool, start, start.AddDate(0, 0, 60))
				if err != nil {
					return nil, err
				}
				d := start
				for n := 0; n < p.RegisterWorkingDays; {
					d = d.AddDate(0, 0, 1)
					if !isRestDay(d, 5) && !holidays[iso(d)] {
						n++
					}
				}
				c.RegisterDeadline = iso(d)
			}
		}
		if within >= 0 && (c.DaysLeft == nil || *c.DaysLeft < 0 || *c.DaysLeft > within) {
			continue
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *Service) CreateContract(ctx context.Context, actor *auth.Actor, in ContractInput, meta system.AuditMeta) (map[string]string, error) {
	if err := access(actor, "", PermCreate); err != nil {
		return nil, err
	}
	in.ContractNumber = strings.TrimSpace(in.ContractNumber)
	if in.ContractNumber == "" || (in.ContractType != "pkwt" && in.ContractType != "pkwtt") {
		return nil, shared.BadRequest("Nomor dan jenis kontrak wajib diisi.")
	}
	start, err := parseDate(in.StartDate, "Tanggal mulai")
	if err != nil {
		return nil, err
	}
	var end, probation *string
	if in.ContractType == "pkwt" {
		if in.ProbationEndDate != "" {
			return nil, shared.BadRequest("PKWT tidak boleh memakai masa percobaan.")
		}
		e, err := parseDate(in.EndDate, "Tanggal berakhir")
		if err != nil {
			return nil, err
		}
		var p PKWTParams
		if err := LoadParams(ctx, s.pool, "pkwt", start, &p); err != nil {
			return nil, err
		}
		if e.Before(start) || e.After(maxEnd(start, p.InitialMaxMonths)) {
			return nil, shared.BadRequest(fmt.Sprintf("PKWT paling lama %d bulan.", p.InitialMaxMonths))
		}
		v := iso(e)
		end = &v
	} else {
		if in.EndDate != "" {
			return nil, shared.BadRequest("PKWTT tidak memiliki tanggal berakhir.")
		}
		if in.ProbationEndDate != "" {
			t, err := parseDate(in.ProbationEndDate, "Akhir masa percobaan")
			if err != nil {
				return nil, err
			}
			if t.Before(start) {
				return nil, shared.BadRequest("Akhir masa percobaan tidak boleh sebelum tanggal mulai.")
			}
			v := iso(t)
			probation = &v
		}
	}
	id := shared.NewID("ctc")
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		emp, err := s.employeeFor(ctx, tx, actor, in.EmployeeID, true)
		if err != nil {
			return err
		}
		var overlap, contiguous bool
		if err := tx.QueryRow(ctx, `SELECT
			EXISTS (SELECT 1 FROM hr_contract WHERE employee_id=$1 AND start_date <= COALESCE($3::date,'infinity') AND COALESCE(ended_at, end_date, 'infinity') >= $2::date),
			EXISTS (SELECT 1 FROM hr_contract WHERE employee_id=$1 AND contract_type='pkwt' AND COALESCE(ended_at, end_date) = $2::date - 1)`,
			emp.ID, iso(start), end).Scan(&overlap, &contiguous); err != nil {
			return err
		}
		if overlap {
			return shared.Conflict("Karyawan sudah punya kontrak pada rentang tanggal ini.")
		}
		if contiguous && in.ContractType == "pkwt" {
			return shared.Conflict("PKWT yang menyambung harus dicatat sebagai perpanjangan.")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO hr_contract (id, employee_id, branch_id, contract_number, contract_type, start_date, end_date, probation_end_date, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id, emp.ID, emp.BranchID, in.ContractNumber, in.ContractType, iso(start), end, probation, actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "hr_contract.create", "hr_contract", id, emp.BranchID, in, "", meta)
	})
	return map[string]string{"id": id}, err
}

type lockedContract struct {
	branchID, kind, employeeID string
	start                      time.Time
	end, endedAt               *time.Time
}

func (s *Service) lockContract(ctx context.Context, tx pgx.Tx, actor *auth.Actor, id string) (*lockedContract, error) {
	var c lockedContract
	if err := tx.QueryRow(ctx, `SELECT employee_id, contract_type, start_date, end_date, ended_at FROM hr_contract WHERE id=$1 FOR UPDATE`, id).
		Scan(&c.employeeID, &c.kind, &c.start, &c.end, &c.endedAt); err != nil {
		return nil, err
	}
	emp, err := s.employeeFor(ctx, tx, actor, c.employeeID, false)
	if err != nil {
		return nil, err
	}
	c.branchID = emp.BranchID
	return &c, nil
}

type ExtensionInput struct {
	EndDate string `json:"endDate"`
}

// ExtendContract memperpanjang PKWT mulai sehari setelah berakhir (AC-30).
func (s *Service) ExtendContract(ctx context.Context, actor *auth.Actor, id string, in ExtensionInput, meta system.AuditMeta) (map[string]any, error) {
	if err := access(actor, "", PermCreate); err != nil {
		return nil, err
	}
	end, err := parseDate(in.EndDate, "Tanggal berakhir baru")
	if err != nil {
		return nil, err
	}
	var seq int
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		c, err := s.lockContract(ctx, tx, actor, id)
		if err != nil {
			return err
		}
		if c.kind != "pkwt" {
			return shared.Conflict("Hanya PKWT yang dapat diperpanjang.")
		}
		if c.endedAt != nil {
			return shared.Conflict("Kontrak sudah diakhiri.")
		}
		start := c.end.AddDate(0, 0, 1)
		var p PKWTParams
		if err := LoadParams(ctx, tx, "pkwt", start, &p); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*)+1 FROM hr_contract_extension WHERE contract_id=$1`, id).Scan(&seq); err != nil {
			return err
		}
		if seq > p.MaxExtensions {
			return shared.Conflict(fmt.Sprintf("PKWT hanya boleh diperpanjang %d kali.", p.MaxExtensions))
		}
		if end.Before(start) || end.After(maxEnd(start, p.ExtensionMaxMonths)) {
			return shared.BadRequest(fmt.Sprintf("Tiap perpanjangan paling lama %d bulan.", p.ExtensionMaxMonths))
		}
		if _, err := tx.Exec(ctx, `INSERT INTO hr_contract_extension (id, contract_id, seq, start_date, end_date, created_by) VALUES ($1,$2,$3,$4,$5,$6)`,
			shared.NewID("ext"), id, seq, iso(start), iso(end), actor.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE hr_contract SET end_date=$2 WHERE id=$1`, id, iso(end)); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "hr_contract.extend", "hr_contract", id, c.branchID, map[string]any{"seq": seq, "endDate": iso(end)}, "", meta)
	})
	return map[string]any{"id": id, "extensionCount": seq, "endDate": iso(end)}, err
}

type ContractActionInput struct {
	Date   string `json:"date"`
	Reason string `json:"reason"`
}

// MarkContract mencatat tanggal pencatatan ("register") atau pengakhiran ("end").
func (s *Service) MarkContract(ctx context.Context, actor *auth.Actor, id, action string, in ContractActionInput, meta system.AuditMeta) (map[string]string, error) {
	perm := PermCreate
	if action == "end" {
		perm = PermCancel
	}
	if err := access(actor, "", perm); err != nil {
		return nil, err
	}
	d, err := parseDate(in.Date, "Tanggal")
	if err != nil {
		return nil, err
	}
	if action == "end" && strings.TrimSpace(in.Reason) == "" {
		return nil, shared.BadRequest("Alasan pengakhiran wajib diisi.")
	}
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		c, err := s.lockContract(ctx, tx, actor, id)
		if err != nil {
			return err
		}
		if action == "register" {
			_, err = tx.Exec(ctx, `UPDATE hr_contract SET registered_at=$2 WHERE id=$1`, id, iso(d))
		} else {
			if c.endedAt != nil {
				return shared.Conflict("Kontrak sudah diakhiri.")
			}
			if d.Before(c.start) || (c.end != nil && d.After(*c.end)) {
				return shared.BadRequest("Tanggal pengakhiran di luar masa kontrak.")
			}
			_, err = tx.Exec(ctx, `UPDATE hr_contract SET ended_at=$2, end_reason=$3 WHERE id=$1`, id, iso(d), in.Reason)
		}
		if err != nil {
			return err
		}
		return audit(ctx, tx, actor, "hr_contract."+action, "hr_contract", id, c.branchID, map[string]any{"date": iso(d)}, in.Reason, meta)
	})
	return map[string]string{"id": id}, err
}

// fullMonths menghitung bulan penuh dari start sampai end (inklusif).
func fullMonths(start, end time.Time) int {
	n := 0
	for !addMonths(start, n+1).After(end.AddDate(0, 0, 1)) {
		n++
	}
	return n
}

// PKWTCompensation = bulan masa kerja / divisor × upah sebulan, dibulatkan ke 2 desimal.
func PKWTCompensation(p PKWTParams, months int, monthlyWage decimal.Decimal) decimal.Decimal {
	return shared.RoundMoney(monthlyWage.Mul(decimal.NewFromInt(int64(months))).Div(decimal.NewFromInt(int64(p.CompensationDivisorMonths))))
}

type CompensationInput struct {
	MonthlyWage string `json:"monthlyWage"`
}

// Compensation memperkirakan uang kompensasi PKWT; upah tidak disimpan.
func (s *Service) Compensation(ctx context.Context, actor *auth.Actor, id string, in CompensationInput) (map[string]any, error) {
	if err := access(actor, "", PermCreate, PermApprove); err != nil {
		return nil, err
	}
	wage, err := shared.ParseMoney(in.MonthlyWage)
	if err != nil || !wage.IsPositive() {
		return nil, shared.BadRequest("Upah sebulan tidak valid.")
	}
	var out map[string]any
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		c, err := s.lockContract(ctx, tx, actor, id)
		if err != nil {
			return err
		}
		if c.kind != "pkwt" {
			return shared.Conflict("Kompensasi hanya untuk PKWT.")
		}
		end := *c.end
		if c.endedAt != nil {
			end = *c.endedAt
		}
		var p PKWTParams
		if err := LoadParams(ctx, tx, "pkwt", end, &p); err != nil {
			return err
		}
		months := fullMonths(c.start, end)
		out = map[string]any{"months": months, "amount": shared.FormatMoney(PKWTCompensation(p, months, wage)), "verified": false}
		return nil
	})
	return out, err
}
