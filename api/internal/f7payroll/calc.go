package f7payroll

// Penyusunan baris payroll: gaji (prorata dan cuti tidak dibayar penuh), lembur, BPJS (HR-10),
// PPh 21 (HR-09), THR (HR-11), dan cicilan kasbon (HR-13).

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/f7hr"
	"sirkula/api/internal/shared"
)

// Item adalah satu baris pada slip.
type Item struct {
	Code   string `json:"code"`
	Name   string `json:"name"`
	Type   string `json:"type"` // earning | deduction | employer
	Amount string `json:"amount"`
}

type line struct {
	employeeID                                         string
	earnings, allowance, taxable, pension, tax         decimal.Decimal
	bpjsEmployee, bpjsEmployer, otherDed, loan, netPay decimal.Decimal
	lastPeriod                                         bool
	items                                              []Item
	detail                                             TaxResult
	stamp                                              string
}

func (l *line) add(code, name, kind string, amount decimal.Decimal) {
	if !amount.IsZero() {
		l.items = append(l.items, Item{Code: code, Name: name, Type: kind, Amount: fm(amount)})
	}
}

type runInfo struct {
	id, number, branchID, runType, period, status, holidayID, exitID, createdBy string
	calculatedBy, journalID                                                     string
	postingDate                                                                 time.Time
	version                                                                     int
}

type salaryRow struct {
	Component
	amount decimal.Decimal
}

func salariesAt(ctx context.Context, q querier, employeeID string, on time.Time) ([]salaryRow, error) {
	rows, err := collect(ctx, q, func(r pgx.Rows, v *salaryRow) error {
		var amount string
		c := &v.Component
		if err := r.Scan(&c.ID, &c.Code, &c.Name, &c.Kind, &c.IsBase, &c.Fixed, &c.Taxable, &c.BPJSHealth, &c.BPJSEmployment,
			&c.OvertimeBase, &c.THRBase, &c.Active, &amount); err != nil {
			return err
		}
		v.amount = dec(amount)
		return nil
	}, `SELECT DISTINCT ON (c.code) c.id, c.code, c.name, c.kind, c.is_base, c.fixed, c.taxable, c.bpjs_health, c.bpjs_employment,
		c.overtime_base, c.thr_base, c.active, s.amount::text
		FROM payroll_salary s JOIN payroll_component c ON c.id=s.component_id
		WHERE s.employee_id=$1 AND s.effective_from <= $2::date ORDER BY c.code, s.effective_from DESC`, employeeID, iso(on))
	if err != nil {
		return nil, err
	}
	out := rows[:0]
	for _, r := range rows {
		if r.amount.IsPositive() {
			out = append(out, r)
		}
	}
	return out, nil
}

// history adalah penghasilan dan pajak yang sudah diposting pada tahun pajak yang sama.
type history struct {
	monthGross, monthTax, monthPension decimal.Decimal
	yearGross, yearPension, yearTax    decimal.Decimal
	monthLast, regularThisMonth        bool
	regularMonths                      map[int]bool
	openingThrough                     int
}

func (h history) stamp() string {
	return strings.Join([]string{fm(h.monthGross), fm(h.monthTax), fm(h.monthPension), fm(h.yearGross), fm(h.yearPension), fm(h.yearTax)}, "|")
}

func loadHistory(ctx context.Context, q querier, employeeID, runID string, period time.Time) (history, error) {
	h := history{regularMonths: map[int]bool{}}
	year, month := period.Year(), int(period.Month())
	var opGross, opPension, opTax string
	err := q.QueryRow(ctx, `SELECT through_month, gross::text, pension::text, tax::text FROM payroll_opening WHERE employee_id=$1 AND tax_year=$2`,
		employeeID, year).Scan(&h.openingThrough, &opGross, &opPension, &opTax)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return h, dbErr(err)
	}
	if h.openingThrough > 0 {
		if h.openingThrough >= month {
			return h, shared.Conflict("Saldo awal pajak karyawan sudah mencakup masa ini.")
		}
		h.yearGross, h.yearPension, h.yearTax = dec(opGross), dec(opPension), dec(opTax)
	}
	rows, err := q.Query(ctx, `SELECT r.period, r.run_type, l.taxable_gross::text, l.pension_deductible::text, l.tax::text, l.last_period
		FROM payroll_line l JOIN payroll_run r ON r.id=l.run_id
		WHERE l.employee_id=$1 AND r.id<>$2 AND r.status IN ('posted','paid') AND left(r.period,4)=$3`,
		employeeID, runID, period.Format("2006"))
	if err != nil {
		return h, dbErr(err)
	}
	defer rows.Close()
	current := period.Format("2006-01")
	for rows.Next() {
		var p, runType, g, pn, t string
		var last bool
		if err := rows.Scan(&p, &runType, &g, &pn, &t, &last); err != nil {
			return h, dbErr(err)
		}
		switch {
		case p > current:
			return h, shared.Conflict("Sudah ada payroll diposting untuk masa setelah " + current + "; batalkan (reversal) dulu.")
		case p == current:
			h.monthGross, h.monthPension, h.monthTax = h.monthGross.Add(dec(g)), h.monthPension.Add(dec(pn)), h.monthTax.Add(dec(t))
			h.monthLast = h.monthLast || last
			h.regularThisMonth = h.regularThisMonth || runType == "regular"
		default:
			h.yearGross, h.yearPension, h.yearTax = h.yearGross.Add(dec(g)), h.yearPension.Add(dec(pn)), h.yearTax.Add(dec(t))
			if runType == "regular" {
				t, _, err := parsePeriod(p)
				if err != nil {
					return h, err
				}
				h.regularMonths[int(t.Month())] = true
			}
		}
	}
	return h, dbErr(rows.Err())
}

type calc struct {
	ctx        context.Context
	q          querier
	run        runInfo
	start, end time.Time
	pph        PPhConfig
	ter        TERConfig
}

func (s *Service) newCalc(ctx context.Context, tx pgx.Tx, run runInfo) (*calc, error) {
	c := &calc{ctx: ctx, q: tx, run: run}
	var err error
	if c.start, c.end, err = parsePeriod(run.period); err != nil {
		return nil, err
	}
	if err := loadConfig(ctx, tx, "pph21", c.end, &c.pph); err != nil {
		return nil, err
	}
	return c, loadConfig(ctx, tx, "ter", c.end, &c.ter)
}

// startMonth: bulan pertama karyawan bekerja di tahun pajak masa ini.
func (c *calc) startMonth(e f7hr.PayrollEmployee) int {
	if e.JoinDate.Year() == c.start.Year() {
		return int(e.JoinDate.Month())
	}
	return 1
}

func (c *calc) leaving(e f7hr.PayrollEmployee) bool {
	return e.EndDate != nil && !e.EndDate.After(c.end)
}

// finish menghitung PPh 21, cicilan kasbon, dan nilai bersih.
func (c *calc) finish(e f7hr.PayrollEmployee, l *line) error {
	who := "Karyawan " + e.EmployeeNumber
	h, err := loadHistory(c.ctx, c.q, e.ID, c.run.id, c.start)
	if err != nil {
		return prefix(err, who)
	}
	l.stamp = h.stamp()
	month := int(c.start.Month())
	l.lastPeriod = h.monthLast || (c.run.runType != "thr" && (month == c.pph.LastMonth || c.leaving(e)))
	if l.lastPeriod {
		for m := c.startMonth(e); m < month; m++ {
			if !h.regularMonths[m] && m > h.openingThrough {
				return shared.Conflict(who + ": payroll bulan " + time.Month(m).String() + " belum diposting dan tidak ada saldo awal pajak; PPh 21 masa terakhir tidak bisa dihitung.")
			}
		}
	}
	var method string
	if err := c.q.QueryRow(c.ctx, `SELECT COALESCE((SELECT tax_method FROM payroll_profile WHERE employee_id=$1),'gross')`, e.ID).Scan(&method); err != nil {
		return dbErr(err)
	}
	res, err := ComputeTax(c.pph, c.ter, TaxInput{
		PTKP: e.PtkpStatus, CompanyPay: method != "gross", LastPeriod: l.lastPeriod, Months: month - c.startMonth(e) + 1,
		Gross: l.taxable, Pension: l.pension, MonthGross: h.monthGross, MonthTax: h.monthTax,
		YearGross: h.yearGross, YearPens: h.yearPension.Add(h.monthPension), YearTax: h.yearTax,
	})
	if err != nil {
		return prefix(err, who)
	}
	l.detail, l.tax, l.allowance = res, res.Tax, res.Allowance
	l.taxable = l.taxable.Add(res.Allowance)
	label := "Tunjangan PPh 21"
	if method == "net" {
		label = "PPh 21 ditanggung perusahaan"
	}
	l.add("PPH21-ALW", label, "earning", res.Allowance)
	l.add("PPH21", "PPh 21", "deduction", res.Tax)
	l.netPay = l.earnings.Add(l.allowance).Sub(l.bpjsEmployee).Sub(l.otherDed).Sub(l.tax)

	if c.run.runType != "thr" {
		outstanding, err := loanBalances(c.ctx, c.q, e.ID, c.run.period)
		if err != nil {
			return err
		}
		for _, loan := range outstanding {
			want := decimal.Min(loan.installment, loan.outstanding)
			if c.run.runType == "final" || c.leaving(e) {
				want = loan.outstanding
			}
			want = decimal.Min(want, decimal.Max(l.netPay.Sub(l.loan), decimal.Zero))
			l.loan = l.loan.Add(want)
		}
		l.add("KASBON", "Cicilan kasbon", "deduction", l.loan)
		l.netPay = l.netPay.Sub(l.loan)
	}
	if l.netPay.IsNegative() {
		return shared.Conflict(who + ": potongan melebihi penghasilan.")
	}
	return nil
}

func prefix(err error, who string) error {
	if app := shared.AsAppError(err); app != nil {
		return shared.Conflict(who + ": " + app.Message)
	}
	return err
}

func isWorkDay(d time.Time, perWeek int, holidays map[string]bool) bool {
	if d.Weekday() == time.Sunday || (perWeek == 5 && d.Weekday() == time.Saturday) {
		return false
	}
	return !holidays[iso(d)]
}

// prorate mengembalikan hari dibayar dan hari penuh. whole berarti dibayar penuh.
func prorate(method string, e f7hr.PayrollEmployee, start, end time.Time, leaves []f7hr.ApprovedLeaveRow,
	params f7hr.LeaveParams, holidays map[string]bool) (paid, total decimal.Decimal, whole bool, err error) {
	from, to := start, end
	if e.JoinDate.After(from) {
		from = e.JoinDate
	}
	if e.EndDate != nil && e.EndDate.Before(to) {
		to = *e.EndDate
	}
	counts := func(d time.Time) bool { return method == "calendar_days" || isWorkDay(d, e.WorkDaysPerWeek, holidays) }
	shortfall, partialLeave := decimal.Zero, false
	for _, lv := range leaves {
		if lv.EmployeeID != e.ID {
			continue
		}
		for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
			if d.Before(lv.StartDate) || d.After(lv.EndDate) {
				continue
			}
			index := (d.Year()-lv.StartDate.Year())*12 + int(d.Month()) - int(lv.StartDate.Month()) + 1
			if d.Day() < lv.StartDate.Day() {
				index--
			}
			pct := f7hr.PayPercent(params, lv.LeaveType, index)
			if pct.LessThan(hundred) {
				partialLeave = true
				if method != "" && counts(d) {
					shortfall = shortfall.Add(hundred.Sub(pct).Div(hundred))
				}
			}
		}
	}
	if from.Equal(start) && to.Equal(end) && !partialLeave {
		return paid, total, true, nil
	}
	if method == "" {
		return paid, total, false, shared.Conflict("Karyawan " + e.EmployeeNumber + " perlu prorata (masuk/keluar di tengah bulan atau cuti tidak dibayar penuh), tetapi metode prorata cabang belum diatur.")
	}
	in, all := 0, 0
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		if !counts(d) {
			continue
		}
		all++
		if !d.Before(from) && !d.After(to) {
			in++
		}
	}
	paid = decimal.Max(decimal.NewFromInt(int64(in)).Sub(shortfall), decimal.Zero)
	return paid, decimal.NewFromInt(int64(all)), false, nil
}

type profile struct{ health, jht, jp, jkk, jkm bool }

// applyBPJS menambah iuran; iuran JKK, JKM, dan Kesehatan dari pemberi kerja adalah objek PPh 21,
// iuran JHT dan JP pekerja pengurang penghasilan (PMK 168/2023 Ps. 5 dan 10).
func (c *calc) applyBPJS(l *line, p profile, rows []salaryRow, risk string) error {
	if !p.health && !p.jht && !p.jp && !p.jkk && !p.jkm {
		return nil
	}
	var cfg BPJSConfig
	if err := loadConfig(c.ctx, c.q, "bpjs", c.end, &cfg); err != nil {
		return err
	}
	health, employment := decimal.Zero, decimal.Zero
	for _, r := range rows {
		if r.Kind != "earning" {
			continue
		}
		if r.BPJSHealth {
			health = health.Add(r.amount)
		}
		if r.BPJSEmployment {
			employment = employment.Add(r.amount)
		}
	}
	part := func(base, rate decimal.Decimal) decimal.Decimal {
		return shared.RoundMoney(base.Mul(rate).Div(hundred))
	}
	employer := func(code, name string, v decimal.Decimal, taxable bool) {
		l.bpjsEmployer = l.bpjsEmployer.Add(v)
		if taxable {
			l.taxable = l.taxable.Add(v)
		}
		l.add(code, name, "employer", v)
	}
	employee := func(code, name string, v decimal.Decimal, deductible bool) {
		l.bpjsEmployee = l.bpjsEmployee.Add(v)
		if deductible {
			l.pension = l.pension.Add(v)
		}
		l.add(code, name, "deduction", v)
	}
	if p.health && health.IsPositive() {
		if cfg.Health.Floor != "" {
			health = decimal.Max(health, dec(cfg.Health.Floor))
		}
		if cfg.Health.Cap == "" {
			return shared.Conflict("Plafon upah BPJS Kesehatan belum diisi; hitungan ditolak.")
		}
		health = decimal.Min(health, dec(cfg.Health.Cap))
		employer("BPJSKES-P", "BPJS Kesehatan (perusahaan)", part(health, cfg.Health.Employer), true)
		employee("BPJSKES", "BPJS Kesehatan", part(health, cfg.Health.Employee), false)
	}
	if employment.IsPositive() {
		if p.jht {
			employer("JHT-P", "JHT (perusahaan)", part(employment, cfg.JHT.Employer), false)
			employee("JHT", "JHT", part(employment, cfg.JHT.Employee), true)
		}
		if p.jp {
			if cfg.JP.Cap == "" {
				return shared.Conflict("Plafon upah Jaminan Pensiun untuk masa ini belum diisi; hitungan ditolak.")
			}
			base := decimal.Min(employment, dec(cfg.JP.Cap))
			employer("JP-P", "Jaminan Pensiun (perusahaan)", part(base, cfg.JP.Employer), false)
			employee("JP", "Jaminan Pensiun", part(base, cfg.JP.Employee), true)
		}
		if p.jkk {
			rate, ok := cfg.JKK[risk]
			if !ok {
				return shared.Conflict("Tingkat risiko JKK cabang belum diatur.")
			}
			employer("JKK", "Jaminan Kecelakaan Kerja", part(employment, rate), true)
		}
		if p.jkm {
			employer("JKM", "Jaminan Kematian", part(employment, cfg.JKM), true)
		}
	}
	return nil
}

func (c *calc) adjustments(l *line, employeeID string) error {
	rows, err := c.q.Query(c.ctx, `SELECT m.code, m.name, m.kind, m.taxable, a.amount::text FROM payroll_adjustment a
		JOIN payroll_component m ON m.id=a.component_id WHERE a.run_id=$1 AND a.employee_id=$2 ORDER BY m.code`, c.run.id, employeeID)
	if err != nil {
		return dbErr(err)
	}
	defer rows.Close()
	for rows.Next() {
		var code, name, kind, amount string
		var taxable bool
		if err := rows.Scan(&code, &name, &kind, &taxable, &amount); err != nil {
			return dbErr(err)
		}
		c.apply(l, code, name, kind, taxable, dec(amount))
	}
	return dbErr(rows.Err())
}

func (c *calc) apply(l *line, code, name, kind string, taxable bool, v decimal.Decimal) {
	switch kind {
	case "earning":
		l.earnings = l.earnings.Add(v)
		if taxable {
			l.taxable = l.taxable.Add(v)
		}
		l.add(code, name, "earning", v)
	case "pension":
		l.otherDed, l.pension = l.otherDed.Add(v), l.pension.Add(v)
		l.add(code, name, "deduction", v)
	default:
		l.otherDed = l.otherDed.Add(v)
		l.add(code, name, "deduction", v)
	}
}

func (s *Service) computeRegular(c *calc) ([]line, error) {
	ctx, q, run := c.ctx, c.q, c.run
	locked, err := f7hr.PeriodFullyLocked(ctx, q, run.branchID, c.start, c.end)
	if err != nil {
		return nil, dbErr(err)
	}
	if !locked {
		return nil, shared.Conflict("Kunci periode absensi " + run.period + " untuk cabang ini sebelum menghitung payroll.")
	}
	employees, err := f7hr.PayrollEmployees(ctx, q, run.branchID, c.start, c.end)
	if err != nil {
		return nil, err
	}
	leaves, err := f7hr.ApprovedLeave(ctx, q, run.branchID, c.start, c.end)
	if err != nil {
		return nil, err
	}
	overtime, err := f7hr.ApprovedOvertime(ctx, q, run.branchID, c.start, c.end)
	if err != nil {
		return nil, err
	}
	var leaveParams f7hr.LeaveParams
	if len(leaves) > 0 {
		if err := f7hr.LoadParams(ctx, q, "leave", c.end, &leaveParams); err != nil {
			return nil, err
		}
	}
	holidays := map[string]bool{}
	dates, err := collect(ctx, q, func(r pgx.Rows, d *string) error { return r.Scan(d) },
		`SELECT holiday_date::text FROM hr_holiday WHERE kind='national' AND holiday_date BETWEEN $1 AND $2`, iso(c.start), iso(c.end))
	if err != nil {
		return nil, err
	}
	for _, d := range dates {
		holidays[d] = true
	}
	var risk, method string
	if err := q.QueryRow(ctx, `SELECT jkk_risk_class, proration_method FROM payroll_branch_setting WHERE branch_id=$1`, run.branchID).
		Scan(&risk, &method); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, dbErr(err)
	}

	out := []line{}
	for _, e := range employees {
		rows, err := salariesAt(ctx, q, e.ID, c.end)
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			return nil, shared.Conflict("Karyawan " + e.EmployeeNumber + " belum punya komponen gaji.")
		}
		var already bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM payroll_line l JOIN payroll_run r ON r.id=l.run_id
			WHERE l.employee_id=$1 AND r.id<>$2 AND r.period=$3 AND r.run_type='regular' AND r.status NOT IN ('cancelled','reversed','draft'))`,
			e.ID, run.id, run.period).Scan(&already); err != nil {
			return nil, dbErr(err)
		}
		if already {
			return nil, shared.Conflict("Karyawan " + e.EmployeeNumber + " sudah ada di payroll masa ini pada cabang lain.")
		}
		paid, total, whole, err := prorate(method, e, c.start, c.end, leaves, leaveParams, holidays)
		if err != nil {
			return nil, err
		}
		l := line{employeeID: e.ID}
		base, fixed, all := decimal.Zero, decimal.Zero, decimal.Zero
		for _, r := range rows {
			amount := r.amount
			if r.Kind == "earning" {
				all = all.Add(amount)
				if r.OvertimeBase && r.IsBase {
					base = base.Add(amount)
				} else if r.OvertimeBase {
					fixed = fixed.Add(amount)
				}
				if r.Fixed && !whole {
					amount = shared.RoundMoney(amount.Mul(paid).Div(total))
				}
			}
			c.apply(&l, r.Code, r.Name, r.Kind, r.Taxable, amount)
		}
		overtimePay := decimal.Zero
		for _, o := range overtime {
			if o.EmployeeID != e.ID {
				continue
			}
			var p f7hr.OvertimeParams
			if err := f7hr.LoadParams(ctx, q, "overtime", o.WorkDate, &p); err != nil {
				return nil, err
			}
			overtimePay = overtimePay.Add(f7hr.OvertimePay(p, o.MultiplierUnits, base, fixed, all))
		}
		c.apply(&l, "LEMBUR", "Upah lembur", "earning", true, overtimePay)
		var p profile
		if err := q.QueryRow(ctx, `SELECT bpjs_health, bpjs_jht, bpjs_jp, bpjs_jkk, bpjs_jkm FROM payroll_profile WHERE employee_id=$1`, e.ID).
			Scan(&p.health, &p.jht, &p.jp, &p.jkk, &p.jkm); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, dbErr(err)
		}
		if err := c.applyBPJS(&l, p, rows, risk); err != nil {
			return nil, prefix(err, "Karyawan "+e.EmployeeNumber)
		}
		if err := c.adjustments(&l, e.ID); err != nil {
			return nil, err
		}
		if err := c.finish(e, &l); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

// serviceMonths menghitung bulan penuh masa kerja dari from sampai dengan to.
func serviceMonths(from, to time.Time) int {
	n := 0
	for !from.AddDate(0, n+1, 0).After(to.AddDate(0, 0, 1)) {
		n++
	}
	return n
}

// THRAmount: masa kerja >= fullMonths satu bulan upah, selain itu proporsional (Permenaker 6/2016).
func THRAmount(c THRConfig, months int, wage decimal.Decimal) decimal.Decimal {
	if months < c.MinMonths {
		return decimal.Zero
	}
	if months >= c.FullMonths {
		return wage
	}
	return shared.RoundMoney(wage.Mul(decimal.NewFromInt(int64(months))).Div(decimal.NewFromInt(int64(c.FullMonths))))
}

func (s *Service) computeTHR(c *calc) ([]line, error) {
	ctx, q, run := c.ctx, c.q, c.run
	var day time.Time
	var religions []string
	if err := q.QueryRow(ctx, `SELECT holiday_date, religions FROM payroll_thr_holiday WHERE id=$1`, run.holidayID).Scan(&day, &religions); err != nil {
		return nil, dbErr(err)
	}
	var cfg THRConfig
	if err := loadConfig(ctx, q, "thr", day, &cfg); err != nil {
		return nil, err
	}
	employees, err := f7hr.PayrollEmployees(ctx, q, run.branchID, day, day)
	if err != nil {
		return nil, err
	}
	wanted := map[string]bool{}
	for _, r := range religions {
		wanted[strings.ToLower(r)] = true
	}
	out, unknown := []line{}, []string{}
	for _, e := range employees {
		sensitive, err := s.hr.SensitiveData(ctx, q, e.ID)
		if err != nil {
			return nil, err
		}
		religion := strings.ToLower(strings.TrimSpace(sensitive.Religion))
		if religion == "" {
			unknown = append(unknown, e.EmployeeNumber)
			continue
		}
		if !wanted[religion] {
			continue
		}
		rows, err := salariesAt(ctx, q, e.ID, day)
		if err != nil {
			return nil, err
		}
		wage := decimal.Zero
		for _, r := range rows {
			if r.Kind == "earning" && r.THRBase {
				wage = wage.Add(r.amount)
			}
		}
		months := serviceMonths(e.JoinDate, day)
		if months < cfg.MinMonths {
			continue
		}
		if !wage.IsPositive() {
			return nil, shared.Conflict("Karyawan " + e.EmployeeNumber + " belum punya komponen dasar THR.")
		}
		l := line{employeeID: e.ID}
		c.apply(&l, "THR", "Tunjangan Hari Raya", "earning", true, THRAmount(cfg, months, wage))
		if err := c.adjustments(&l, e.ID); err != nil {
			return nil, err
		}
		if err := c.finish(e, &l); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, shared.Conflict("Agama belum diisi untuk karyawan " + strings.Join(unknown, ", ") + "; jadwal THR tidak bisa ditentukan.")
	}
	return out, nil
}

func (s *Service) computeFinal(c *calc) ([]line, error) {
	var employeeID, number string
	var done bool
	if err := c.q.QueryRow(c.ctx, `SELECT x.employee_id, e.employee_number, x.handover_done_at IS NOT NULL FROM payroll_exit x
		JOIN hr_employee e ON e.id=x.employee_id WHERE x.id=$1`, c.run.exitID).Scan(&employeeID, &number, &done); err != nil {
		return nil, dbErr(err)
	}
	if !done {
		return nil, shared.Conflict("Serah terima aset karyawan " + number + " belum dikonfirmasi.")
	}
	employees, err := f7hr.PayrollEmployees(c.ctx, c.q, c.run.branchID, c.start, c.end)
	if err != nil {
		return nil, err
	}
	for _, e := range employees {
		if e.ID != employeeID {
			continue
		}
		l := line{employeeID: e.ID}
		if err := c.adjustments(&l, e.ID); err != nil {
			return nil, err
		}
		if err := c.finish(e, &l); err != nil {
			return nil, err
		}
		return []line{l}, nil
	}
	return nil, shared.Conflict("Karyawan tidak aktif di cabang pada masa ini.")
}

func insertLine(ctx context.Context, tx pgx.Tx, runID string, l line) error {
	if l.items == nil {
		l.items = []Item{}
	}
	items, err := json.Marshal(l.items)
	if err != nil {
		return err
	}
	detail, err := json.Marshal(l.detail)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO payroll_line (id, run_id, employee_id, earnings, tax_allowance, taxable_gross, pension_deductible, tax,
		bpjs_employee, bpjs_employer, other_deductions, loan_deduction, net, last_period, items, tax_detail, basis_stamp)
		VALUES ($1,$2,$3,$4::numeric,$5::numeric,$6::numeric,$7::numeric,$8::numeric,$9::numeric,$10::numeric,$11::numeric,$12::numeric,$13::numeric,$14,$15,$16,$17)`,
		shared.NewID("pyl"), runID, l.employeeID, fm(l.earnings), fm(l.allowance), fm(l.taxable), fm(l.pension), fm(l.tax),
		fm(l.bpjsEmployee), fm(l.bpjsEmployer), fm(l.otherDed), fm(l.loan), fm(l.netPay), l.lastPeriod, items, detail, l.stamp)
	return err
}
