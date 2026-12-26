package f7payroll

// Hitungan PPh 21 (HR-09): TER (PP 58/2023) untuk masa selain terakhir, Pasal 17 untuk masa
// pajak terakhir (PMK 168/2023). PPh dibulatkan ke bawah ke rupiah penuh, sama dengan contoh
// gross-up PMK 168/2023 Lampiran I.4.

import (
	"regexp"
	"strconv"

	"github.com/shopspring/decimal"

	"sirkula/api/internal/shared"
)

var hundred = decimal.NewFromInt(100)

var ptkpCode = regexp.MustCompile(`^(TK|K)/([0-3])$`)

// rateFor memilih tarif persen menurut tabel.
func rateFor(table []Bracket, amount decimal.Decimal) (decimal.Decimal, bool) {
	for _, b := range table {
		if b.UpTo == "" || amount.LessThanOrEqual(dec(b.UpTo)) {
			return dec(b.Rate), true
		}
	}
	return decimal.Zero, false
}

// MonthlyTER menghitung PPh 21 satu masa: bruto x tarif efektif kategori PTKP.
func MonthlyTER(c TERConfig, ptkp string, gross decimal.Decimal) (tax, rate decimal.Decimal, category string, err error) {
	category = c.Category[ptkp]
	if category == "" {
		return tax, rate, "", shared.Conflict("Status PTKP \"" + ptkp + "\" tidak ada di tabel tarif efektif.")
	}
	rate, ok := rateFor(c.Monthly[category], gross)
	if !ok {
		return tax, rate, category, shared.Conflict("Tabel tarif efektif kategori " + category + " belum lengkap; hitungan ditolak.")
	}
	return gross.Mul(rate).Div(hundred).Floor(), rate, category, nil
}

// PTKP menghitung penghasilan tidak kena pajak setahun.
func PTKP(c PPhConfig, status string) (decimal.Decimal, error) {
	m := ptkpCode.FindStringSubmatch(status)
	if m == nil {
		return decimal.Zero, shared.Conflict("Status PTKP \"" + status + "\" tidak dapat dipakai; isi TK/0–TK/3 atau K/0–K/3 di data karyawan.")
	}
	n, _ := strconv.Atoi(m[2])
	if n > c.MaxDependents {
		n = c.MaxDependents
	}
	out := c.PTKPSelf.Add(c.PTKPDependent.Mul(decimal.NewFromInt(int64(n))))
	if m[1] == "K" {
		out = out.Add(c.PTKPMarried)
	}
	return out, nil
}

// Progressive menerapkan lapisan Pasal 17 atas penghasilan kena pajak.
func Progressive(brackets []Bracket, taxable decimal.Decimal) decimal.Decimal {
	tax, prev := decimal.Zero, decimal.Zero
	for _, b := range brackets {
		upper := taxable
		if b.UpTo != "" && dec(b.UpTo).LessThan(taxable) {
			upper = dec(b.UpTo)
		}
		if upper.GreaterThan(prev) {
			tax = tax.Add(upper.Sub(prev).Mul(dec(b.Rate)).Div(hundred))
		}
		if b.UpTo == "" || !dec(b.UpTo).LessThan(taxable) {
			break
		}
		prev = dec(b.UpTo)
	}
	return tax.Floor()
}

// Annual adalah rincian hitungan setahun (masa pajak terakhir dan bukti potong).
type Annual struct {
	Gross        decimal.Decimal `json:"gross"`
	Occupational decimal.Decimal `json:"occupationalExpense"`
	Pension      decimal.Decimal `json:"pension"`
	Net          decimal.Decimal `json:"netIncome"`
	PTKP         decimal.Decimal `json:"ptkp"`
	Taxable      decimal.Decimal `json:"taxableIncome"`
	Tax          decimal.Decimal `json:"tax"`
}

// AnnualTax menghitung PPh 21 terutang setahun atau bagian tahun (months bulan bekerja).
func AnnualTax(c PPhConfig, status string, months int, gross, pension decimal.Decimal) (Annual, error) {
	out := Annual{Gross: gross, Pension: pension}
	ptkp, err := PTKP(c, status)
	if err != nil {
		return out, err
	}
	out.PTKP = ptkp
	out.Occupational = decimal.Min(gross.Mul(c.OccupationalRate).Div(hundred),
		c.OccupationalMonthlyMax.Mul(decimal.NewFromInt(int64(months))), c.OccupationalAnnualMax)
	out.Net = gross.Sub(out.Occupational).Sub(pension)
	taxable := out.Net.Sub(ptkp)
	if taxable.IsNegative() {
		taxable = decimal.Zero
	}
	out.Taxable = taxable.Div(c.TaxableIncomeRounding).Floor().Mul(c.TaxableIncomeRounding)
	out.Tax = Progressive(c.Brackets, out.Taxable)
	return out, nil
}

// TaxInput adalah keadaan pajak seorang karyawan untuk satu run.
type TaxInput struct {
	PTKP       string
	CompanyPay bool // gross-up atau net: PPh ditanggung perusahaan sebagai tunjangan (objek pajak)
	LastPeriod bool
	Months     int             // bulan bekerja di tahun pajak sampai masa ini
	Gross      decimal.Decimal // bruto kena pajak run ini, tanpa tunjangan pajak
	Pension    decimal.Decimal // iuran pensiun/JHT dibayar karyawan run ini
	MonthGross decimal.Decimal // run lain di masa yang sama (sudah termasuk tunjangan)
	MonthTax   decimal.Decimal
	YearGross  decimal.Decimal // masa sebelumnya di tahun yang sama
	YearPens   decimal.Decimal // termasuk run lain di masa ini
	YearTax    decimal.Decimal
}

type TaxResult struct {
	Tax       decimal.Decimal `json:"tax"` // negatif = lebih potong, dikembalikan
	Allowance decimal.Decimal `json:"allowance"`
	Method    string          `json:"method"` // ter | pasal17
	Category  string          `json:"category,omitempty"`
	Rate      string          `json:"rate,omitempty"`
	Annual    *Annual         `json:"annual,omitempty"`
}

// ComputeTax menghitung PPh 21 run ini. Untuk gross-up dicari tunjangan yang sama dengan pajaknya.
func ComputeTax(pph PPhConfig, ter TERConfig, in TaxInput) (TaxResult, error) {
	compute := func(allowance decimal.Decimal) (TaxResult, error) {
		gross := in.Gross.Add(allowance)
		if !in.LastPeriod {
			tax, rate, category, err := MonthlyTER(ter, in.PTKP, in.MonthGross.Add(gross))
			return TaxResult{Tax: tax.Sub(in.MonthTax), Method: "ter", Category: category, Rate: rate.String()}, err
		}
		annual, err := AnnualTax(pph, in.PTKP, in.Months, in.YearGross.Add(in.MonthGross).Add(gross), in.YearPens.Add(in.Pension))
		return TaxResult{Tax: annual.Tax.Sub(in.YearTax).Sub(in.MonthTax), Method: "pasal17", Annual: &annual}, err
	}
	res, err := compute(decimal.Zero)
	if err != nil || !in.CompanyPay {
		return res, err
	}
	allowance := decimal.Zero
	for i := 0; i < 200; i++ {
		next := decimal.Max(res.Tax, decimal.Zero)
		if next.Equal(allowance) {
			res.Allowance = allowance
			return res, nil
		}
		// Naik saja supaya tidak berosilasi di batas lapisan.
		allowance = decimal.Max(next, allowance)
		if res, err = compute(allowance); err != nil {
			return res, err
		}
		if res.Tax.LessThanOrEqual(allowance) {
			res.Allowance = allowance
			return res, nil
		}
	}
	return res, shared.Conflict("Gross-up tidak konvergen.")
}

// DailyTax menghitung PPh 21 pegawai tidak tetap yang dibayar harian (tidak bulanan).
func DailyTax(pph PPhConfig, ter TERConfig, daily decimal.Decimal) (decimal.Decimal, error) {
	if rate, ok := rateFor(ter.Daily, daily); ok {
		return daily.Mul(rate).Div(hundred).Floor(), nil
	}
	share := dec(ter.DailyAboveBaseShare)
	if !share.IsPositive() {
		return decimal.Zero, shared.Conflict("Aturan tarif harian belum lengkap.")
	}
	return Progressive(pph.Brackets, daily.Mul(share).Div(hundred).Floor()), nil
}
