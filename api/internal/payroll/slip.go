package payroll

// Slip gaji dan data bukti potong (HR-12): hanya milik sendiri atau pengelola payroll.
// Cetakan HTML; PDF lewat cetak peramban.

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

type SlipSummary struct {
	ID      string `json:"id"`
	Number  string `json:"number"`
	Period  string `json:"period"`
	RunType string `json:"runType"`
	Net     string `json:"net"`
	Status  string `json:"status"`
}

type Slip struct {
	SlipSummary
	EmployeeNumber string `json:"employeeNumber"`
	EmployeeName   string `json:"employeeName"`
	BranchName     string `json:"branchName"`
	TaxableGross   string `json:"taxableGross"`
	Items          []Item `json:"items"`
}

// ownEmployee mengembalikan data karyawan milik akun actor.
func (s *Service) ownEmployee(ctx context.Context, actor *auth.Actor) (string, error) {
	if actor == nil || !actor.Active {
		return "", shared.Forbidden("Akun tidak aktif.")
	}
	var id string
	err := s.pool.QueryRow(ctx, `SELECT id FROM hr_employee WHERE user_id=$1`, actor.ID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", shared.NotFound("Akun Anda belum terhubung ke data karyawan.")
	}
	return id, dbErr(err)
}

const summaryCols = `l.id, r.number, r.period, r.run_type, l.net::text, r.status`

func scanSummary(rows pgx.Rows, v *SlipSummary) error {
	return rows.Scan(&v.ID, &v.Number, &v.Period, &v.RunType, &v.Net, &v.Status)
}

func (s *Service) MySlips(ctx context.Context, actor *auth.Actor) ([]SlipSummary, error) {
	employee, err := s.ownEmployee(ctx, actor)
	if err != nil {
		var appErr *shared.AppError
		if errors.As(err, &appErr) && appErr.Code == shared.CodeNotFound {
			return []SlipSummary{}, nil
		}
		return nil, err
	}
	return collect(ctx, s.pool, scanSummary, `SELECT `+summaryCols+` FROM payroll_line l JOIN payroll_run r ON r.id=l.run_id
		WHERE l.employee_id=$1 AND r.status IN ('posted','paid') ORDER BY r.period DESC, r.number DESC`, employee)
}

// GetSlip: pemilik (setelah posting) atau pengelola payroll cabang run. Selain itu 404.
func (s *Service) GetSlip(ctx context.Context, actor *auth.Actor, lineID string) (*Slip, error) {
	if actor == nil || !actor.Active {
		return nil, shared.Forbidden("Akun tidak aktif.")
	}
	var v Slip
	var owner, branch string
	var items []Item
	err := s.pool.QueryRow(ctx, `SELECT `+summaryCols+`, e.employee_number, e.full_name, b.name, l.taxable_gross::text, l.items,
		COALESCE(e.user_id,''), r.branch_id FROM payroll_line l JOIN payroll_run r ON r.id=l.run_id
		JOIN hr_employee e ON e.id=l.employee_id JOIN branch b ON b.id=r.branch_id WHERE l.id=$1`, lineID).
		Scan(&v.ID, &v.Number, &v.Period, &v.RunType, &v.Net, &v.Status, &v.EmployeeNumber, &v.EmployeeName, &v.BranchName,
			&v.TaxableGross, &items, &owner, &branch)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Slip tidak ditemukan.")
	}
	if err != nil {
		return nil, dbErr(err)
	}
	mine := owner == actor.ID && (v.Status == "posted" || v.Status == "paid")
	if !mine && manage(actor, branch) != nil {
		return nil, shared.NotFound("Slip tidak ditemukan.")
	}
	v.Items = items
	return &v, nil
}

// TaxSlip adalah data bukti potong setahun. Bukan format resmi 1721-A1/Coretax.
type TaxSlip struct {
	Year           int    `json:"year"`
	EmployeeNumber string `json:"employeeNumber"`
	EmployeeName   string `json:"employeeName"`
	PtkpStatus     string `json:"ptkpStatus"`
	Final          bool   `json:"final"`
	Gross          string `json:"gross"`
	Occupational   string `json:"occupationalExpense"`
	Pension        string `json:"pension"`
	Net            string `json:"netIncome"`
	PTKP           string `json:"ptkp"`
	Taxable        string `json:"taxableIncome"`
	AnnualTax      string `json:"annualTax"`
	Withheld       string `json:"taxWithheld"`
}

// TaxSlip: employeeID kosong berarti milik sendiri.
func (s *Service) TaxSlip(ctx context.Context, actor *auth.Actor, employeeID string, year int) (*TaxSlip, error) {
	if employeeID == "" {
		own, err := s.ownEmployee(ctx, actor)
		if err != nil {
			return nil, err
		}
		employeeID = own
	} else if own, err := s.ownEmployee(ctx, actor); err != nil || own != employeeID {
		if _, err := s.employeeBranch(ctx, s.pool, actor, employeeID); err != nil {
			return nil, err
		}
	}
	out := &TaxSlip{Year: year}
	var join string
	if err := s.pool.QueryRow(ctx, `SELECT employee_number, full_name, ptkp_status, join_date::text FROM hr_employee WHERE id=$1`, employeeID).
		Scan(&out.EmployeeNumber, &out.EmployeeName, &out.PtkpStatus, &join); err != nil {
		return nil, dbErr(err)
	}
	var gross, pension, tax, period string
	var last bool
	err := s.pool.QueryRow(ctx, `WITH x AS (
			SELECT l.taxable_gross AS g, l.pension_deductible AS p, l.tax AS t, r.period AS m, l.last_period AS f
			FROM payroll_line l JOIN payroll_run r ON r.id=l.run_id
			WHERE l.employee_id=$1 AND r.status IN ('posted','paid') AND left(r.period,4)=$2::int::text
			UNION ALL SELECT gross, pension, tax, '', false FROM payroll_opening WHERE employee_id=$1 AND tax_year=$2::int)
		SELECT COALESCE(sum(g),0)::text, COALESCE(sum(p),0)::text, COALESCE(sum(t),0)::text, COALESCE(max(m),''), COALESCE(bool_or(f),false) FROM x`,
		employeeID, year).Scan(&gross, &pension, &tax, &period, &last)
	if err != nil {
		return nil, dbErr(err)
	}
	if period == "" {
		return nil, shared.NotFound("Belum ada payroll diposting pada tahun " + strconv.Itoa(year) + ".")
	}
	start, end, err := parsePeriod(period)
	if err != nil {
		return nil, err
	}
	var pph PPhConfig
	if err := loadConfig(ctx, s.pool, "pph21", end, &pph); err != nil {
		return nil, err
	}
	months := int(start.Month())
	if joined, err := parseDate(join, "Tanggal masuk"); err == nil && joined.Year() == year {
		months = int(start.Month()) - int(joined.Month()) + 1
	}
	out.Final, out.Gross, out.Pension, out.Withheld = last, fm(dec(gross)), fm(dec(pension)), fm(dec(tax))
	// Rincian setahun hanya dihitung setelah masa pajak terakhir.
	if last {
		a, err := AnnualTax(pph, out.PtkpStatus, months, dec(gross), dec(pension))
		if err != nil {
			return nil, err
		}
		out.Occupational, out.Net, out.PTKP, out.Taxable, out.AnnualTax = fm(a.Occupational), fm(a.Net), fm(a.PTKP), fm(a.Taxable), fm(a.Tax)
	}
	return out, nil
}

// rupiah menulis desimal dengan pemisah Indonesia.
func rupiah(s string) string {
	d, err := decimal.NewFromString(s)
	if err != nil {
		return ""
	}
	v := d.Abs().StringFixed(2)
	whole, frac := v[:len(v)-3], v[len(v)-2:]
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "." + whole[i:]
	}
	if d.IsNegative() {
		whole = "-" + whole
	}
	return whole + "," + frac
}

func page(title string, head []string, rows [][2]string) string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="id"><head><meta charset="utf-8"><title>` + html.EscapeString(title) +
		`</title><style>body{font:14px Inter,system-ui,sans-serif;max-width:640px;margin:24px auto}table{width:100%;border-collapse:collapse}td{padding:4px 0;border-bottom:1px solid #ddd}td+td{text-align:right;font-variant-numeric:tabular-nums}</style></head><body><h1>` +
		html.EscapeString(title) + `</h1>`)
	for _, h := range head {
		b.WriteString("<p>" + html.EscapeString(h) + "</p>")
	}
	b.WriteString("<table>")
	for _, r := range rows {
		b.WriteString("<tr><td>" + html.EscapeString(r[0]) + "</td><td>" + html.EscapeString(r[1]) + "</td></tr>")
	}
	b.WriteString("</table></body></html>")
	return b.String()
}

func (v *Slip) HTML() string {
	rows := [][2]string{}
	for _, kind := range []string{"earning", "deduction", "employer"} {
		for _, it := range v.Items {
			if it.Type != kind {
				continue
			}
			label := it.Name
			amount := rupiah(it.Amount)
			switch kind {
			case "deduction":
				label = "Potongan: " + label
			case "employer":
				label = "Dibayar perusahaan: " + label
			}
			rows = append(rows, [2]string{label, amount})
		}
	}
	rows = append(rows, [2]string{"Diterima", rupiah(v.Net)})
	return page("Slip gaji "+v.Period, []string{v.Number + " · " + v.BranchName, v.EmployeeNumber + " · " + v.EmployeeName}, rows)
}

func (v *TaxSlip) HTML() string {
	rows := [][2]string{{"Penghasilan bruto", rupiah(v.Gross)}}
	if v.Final {
		rows = append(rows, [2]string{"Biaya jabatan", rupiah(v.Occupational)}, [2]string{"Iuran pensiun/JHT", rupiah(v.Pension)},
			[2]string{"Penghasilan neto", rupiah(v.Net)}, [2]string{"PTKP (" + v.PtkpStatus + ")", rupiah(v.PTKP)},
			[2]string{"Penghasilan kena pajak", rupiah(v.Taxable)}, [2]string{"PPh 21 setahun", rupiah(v.AnnualTax)})
	}
	rows = append(rows, [2]string{"PPh 21 dipotong", rupiah(v.Withheld)})
	return page(fmt.Sprintf("Data bukti potong PPh 21 %d", v.Year),
		[]string{v.EmployeeNumber + " · " + v.EmployeeName, "Ringkasan internal, bukan formulir resmi Coretax."}, rows)
}
