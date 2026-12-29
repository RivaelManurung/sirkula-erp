package tax

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/shared"
)

// UnificationSlip combines PPh payment deductions and tax_withholding_slip rows (TAX-08).
type UnificationSlip struct {
	Source          string `json:"source"`
	ID              string `json:"id"`
	BranchID        string `json:"branchId"`
	DocDate         string `json:"docDate"`
	ReferenceNumber string `json:"referenceNumber"`
	PartyID         string `json:"partyId"`
	PartyName       string `json:"partyName"`
	PartyNPWP       string `json:"partyNpwp"`
	WithholdingCode string `json:"withholdingCode"`
	WithholdingName string `json:"withholdingName"`
	RatePercent     string `json:"ratePercent"`
	BaseAmount      string `json:"baseAmount"`
	TaxAmount       string `json:"taxAmount"`
	Notes           string `json:"notes"`
}

// TaxHoliday represents a national/tax holiday entry (TAX-09).
type TaxHoliday struct {
	ID          string    `json:"id"`
	HolidayDate string    `json:"holidayDate"`
	Name        string    `json:"name"`
	CreatedBy   string    `json:"createdBy"`
	CreatedAt   time.Time `json:"createdAt"`
}

// TaxCalendarDueDate represents a single tax obligation due date (TAX-09).
type TaxCalendarDueDate struct {
	Code            string `json:"code"`
	Label           string `json:"label"`
	OriginalDueDate string `json:"originalDueDate"`
	DueDate         string `json:"dueDate"`
	Adjusted        bool   `json:"adjusted"`
}

// TaxCalendarResponse holds monthly tax due dates with holiday/weekend rollover (TAX-09).
type TaxCalendarResponse struct {
	Year     int                  `json:"year"`
	Month    int                  `json:"month"`
	Verified bool                 `json:"verified"`
	Note     string               `json:"note"`
	Holidays []TaxHoliday         `json:"holidays"`
	DueDates []TaxCalendarDueDate `json:"dueDates"`
}

// StampDutyCheckResult represents the result of checking stamp duty threshold (TAX-10).
type StampDutyCheckResult struct {
	Required        bool   `json:"required"`
	DocType         string `json:"docType"`
	Amount          string `json:"amount"`
	ThresholdAmount string `json:"thresholdAmount"`
	DutyAmount      string `json:"dutyAmount"`
	Verified        bool   `json:"verified"`
	Note            string `json:"note"`
}

type calendarDueConfig struct {
	PphDepositDay           int  `json:"pphDepositDay"`
	PphReportDay            int  `json:"pphReportDay"`
	EfakturUploadDay        int  `json:"efakturUploadDay"`
	PpnReportEndOfNextMonth bool `json:"ppnReportEndOfNextMonth"`
}

type stampDutyConfig struct {
	ThresholdAmount string `json:"thresholdAmount"`
	DutyAmount      string `json:"dutyAmount"`
}

// ListUnificationSlips lists PPh unification withholding slips for a YYYY-MM period (TAX-08).
func (s *Service) ListUnificationSlips(ctx context.Context, period, branchID string, allowedBranchIDs []string) ([]UnificationSlip, error) {
	start, end, _, err := parsePeriod(period)
	if err != nil {
		return nil, err
	}
	br := strings.TrimSpace(branchID)

	slips := make([]UnificationSlip, 0)

	// 1. payment_deduction (type='pph') on posted vendor payments
	payWhere := `p.status = 'posted' AND pd.deduction_type = 'pph' AND p.posting_date >= $1 AND p.posting_date < $2`
	payArgs := []any{start, end}
	branches := append([]string{}, allowedBranchIDs...)
	if br != "" {
		branches = []string{br}
	}
	payWhere += ` AND p.branch_id = ANY($3)`
	payArgs = append(payArgs, branches)
	payQuery := fmt.Sprintf(`
		SELECT
			pd.id,
			p.branch_id,
			to_char(p.posting_date, 'YYYY-MM-DD'),
			COALESCE(p.number, p.id),
			p.vendor_id,
			COALESCE(pr.name, ''),
			COALESCE(pr.npwp, ''),
			COALESCE(wt.code, ''),
			COALESCE(wt.name, ''),
			COALESCE(wt.rate_percent, 0)::numeric(10,4)::text,
			CASE WHEN COALESCE(wt.rate_percent, 0) > 0 THEN round((pd.amount * 100) / wt.rate_percent, 2) ELSE 0 END::numeric(20,2)::text,
			pd.amount::numeric(20,2)::text,
			COALESCE(pd.description, '')
		FROM payment_deduction pd
		JOIN payment p ON p.id = pd.payment_id
		LEFT JOIN party pr ON pr.id = p.vendor_id
		LEFT JOIN withholding_tax wt ON wt.id = pd.withholding_type_id
		WHERE %s
		ORDER BY p.posting_date ASC, p.number ASC, pd.line_no ASC
	`, payWhere)

	payRows, err := s.pool.Query(ctx, payQuery, payArgs...)
	if err != nil {
		return nil, shared.Internal("gagal memuat potongan PPh pembayaran pemasok", err)
	}
	for payRows.Next() {
		var u UnificationSlip
		u.Source = "payment_deduction"
		if err := payRows.Scan(
			&u.ID, &u.BranchID, &u.DocDate, &u.ReferenceNumber,
			&u.PartyID, &u.PartyName, &u.PartyNPWP,
			&u.WithholdingCode, &u.WithholdingName, &u.RatePercent,
			&u.BaseAmount, &u.TaxAmount, &u.Notes,
		); err != nil {
			payRows.Close()
			return nil, shared.Internal("gagal membaca baris potongan PPh", err)
		}
		slips = append(slips, u)
	}
	payRows.Close()
	if err := payRows.Err(); err != nil {
		return nil, shared.Internal("gagal menyelesaikan query potongan PPh", err)
	}

	// 2. tax_withholding_slip rows (received from customers)
	slipWhere := `s.slip_date >= $1 AND s.slip_date < $2`
	slipArgs := []any{start, end}
	slipWhere += ` AND s.branch_id = ANY($3)`
	slipArgs = append(slipArgs, branches)
	slipQuery := fmt.Sprintf(`
		SELECT
			s.id,
			s.branch_id,
			to_char(s.slip_date, 'YYYY-MM-DD'),
			s.slip_number,
			s.party_id,
			COALESCE(pr.name, ''),
			COALESCE(pr.npwp, ''),
			COALESCE(wt.code, ''),
			COALESCE(wt.name, ''),
			COALESCE(wt.rate_percent, 0)::numeric(10,4)::text,
			s.base_amount::numeric(20,2)::text,
			s.tax_amount::numeric(20,2)::text,
			COALESCE(s.notes, '')
		FROM tax_withholding_slip s
		LEFT JOIN party pr ON pr.id = s.party_id
		LEFT JOIN withholding_tax wt ON wt.id = s.withholding_type_id
		WHERE %s
		ORDER BY s.slip_date ASC, s.slip_number ASC
	`, slipWhere)

	slipRows, err := s.pool.Query(ctx, slipQuery, slipArgs...)
	if err != nil {
		return nil, shared.Internal("gagal memuat bukti potong PPh", err)
	}
	for slipRows.Next() {
		var u UnificationSlip
		u.Source = "tax_withholding_slip"
		if err := slipRows.Scan(
			&u.ID, &u.BranchID, &u.DocDate, &u.ReferenceNumber,
			&u.PartyID, &u.PartyName, &u.PartyNPWP,
			&u.WithholdingCode, &u.WithholdingName, &u.RatePercent,
			&u.BaseAmount, &u.TaxAmount, &u.Notes,
		); err != nil {
			slipRows.Close()
			return nil, shared.Internal("gagal membaca baris bukti potong PPh", err)
		}
		slips = append(slips, u)
	}
	slipRows.Close()
	if err := slipRows.Err(); err != nil {
		return nil, shared.Internal("gagal menyelesaikan query bukti potong PPh", err)
	}

	return slips, nil
}

// ExportUnificationCSV exports unification PPh slips as a formula-injection-safe CSV (TAX-08).
func (s *Service) ExportUnificationCSV(ctx context.Context, period, branchID string, allowedBranchIDs []string) ([]byte, error) {
	slips, err := s.ListUnificationSlips(ctx, period, branchID, allowedBranchIDs)
	if err != nil {
		return nil, err
	}
	return buildUnificationCSV(slips)
}

func buildUnificationCSV(slips []UnificationSlip) ([]byte, error) {
	headers := []string{
		"source", "id", "branch_id", "doc_date", "reference_number",
		"party_id", "party_name", "party_npwp",
		"withholding_code", "withholding_name", "rate_percent",
		"base_amount", "tax_amount", "notes",
	}
	rows := make([][]string, 0, len(slips))
	for _, s := range slips {
		rows = append(rows, []string{
			s.Source, s.ID, s.BranchID, s.DocDate, s.ReferenceNumber,
			s.PartyID, s.PartyName, s.PartyNPWP,
			s.WithholdingCode, s.WithholdingName, s.RatePercent,
			s.BaseAmount, s.TaxAmount, s.Notes,
		})
	}
	return shared.BuildSafeCSV(headers, rows)
}

// ListTaxHolidays returns tax holidays for a given year (or all if year <= 0) (TAX-09).
func (s *Service) ListTaxHolidays(ctx context.Context, year int) ([]TaxHoliday, error) {
	var (
		rows pgx.Rows
		err  error
	)
	if year > 0 {
		start := time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
		end := time.Date(year+1, 1, 1, 0, 0, 0, 0, time.UTC)
		rows, err = s.pool.Query(ctx, `
			SELECT id, to_char(holiday_date, 'YYYY-MM-DD'), name, COALESCE(created_by, ''), created_at
			FROM tax_holiday
			WHERE holiday_date >= $1 AND holiday_date < $2
			ORDER BY holiday_date ASC
		`, start, end)
	} else {
		rows, err = s.pool.Query(ctx, `
			SELECT id, to_char(holiday_date, 'YYYY-MM-DD'), name, COALESCE(created_by, ''), created_at
			FROM tax_holiday
			ORDER BY holiday_date ASC
		`)
	}
	if err != nil {
		return nil, shared.Internal("gagal memuat hari libur pajak", err)
	}
	defer rows.Close()

	out := make([]TaxHoliday, 0)
	for rows.Next() {
		var h TaxHoliday
		if err := rows.Scan(&h.ID, &h.HolidayDate, &h.Name, &h.CreatedBy, &h.CreatedAt); err != nil {
			return nil, shared.Internal("gagal membaca baris hari libur pajak", err)
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("gagal menyelesaikan query hari libur pajak", err)
	}
	return out, nil
}

// CreateTaxHoliday inserts a new tax holiday date and records audit_log (TAX-09).
func (s *Service) CreateTaxHoliday(ctx context.Context, actorID, date, name string) (*TaxHoliday, error) {
	_, normDate, err := parseDate(date)
	if err != nil {
		return nil, err
	}
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		return nil, shared.BadRequest("nama hari libur wajib diisi")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("gagal memulai transaksi hari libur pajak", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	id := shared.NewID("hol")
	var out TaxHoliday
	err = tx.QueryRow(ctx, `
		INSERT INTO tax_holiday (id, holiday_date, name, created_by)
		VALUES ($1, $2::date, $3, NULLIF($4, ''))
		RETURNING id, to_char(holiday_date, 'YYYY-MM-DD'), name, COALESCE(created_by, ''), created_at
	`, id, normDate, cleanName, strings.TrimSpace(actorID)).Scan(&out.ID, &out.HolidayDate, &out.Name, &out.CreatedBy, &out.CreatedAt)
	if err != nil {
		if strings.Contains(err.Error(), "23505") || strings.Contains(err.Error(), "unique") {
			return nil, shared.Conflict(fmt.Sprintf("hari libur untuk tanggal %s sudah ada", normDate))
		}
		return nil, shared.Internal("gagal menyimpan hari libur pajak", err)
	}

	if err := writeAuditTx(ctx, tx, actorID, "tax_holiday.created", "tax_holiday", out.ID, nil, nil, out, cleanName); err != nil {
		return nil, shared.Internal("gagal menulis audit log hari libur pajak", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("gagal menyimpan hari libur pajak", err)
	}
	return &out, nil
}

// DeleteTaxHoliday deletes a tax holiday by ID and records audit_log (TAX-09).
func (s *Service) DeleteTaxHoliday(ctx context.Context, actorID, id string) error {
	cleanID := strings.TrimSpace(id)
	if cleanID == "" {
		return shared.BadRequest("id hari libur wajib diisi")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return shared.Internal("gagal memulai transaksi hapus hari libur pajak", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var prevDate, prevName string
	err = tx.QueryRow(ctx, `
		DELETE FROM tax_holiday
		WHERE id = $1
		RETURNING to_char(holiday_date, 'YYYY-MM-DD'), name
	`, cleanID).Scan(&prevDate, &prevName)
	if errors.Is(err, pgx.ErrNoRows) {
		return shared.NotFound("hari libur pajak tidak ditemukan")
	}
	if err != nil {
		return shared.Internal("gagal menghapus hari libur pajak", err)
	}

	if err := writeAuditTx(ctx, tx, actorID, "tax_holiday.deleted", "tax_holiday", cleanID, nil, map[string]any{
		"holidayDate": prevDate,
		"name":        prevName,
	}, nil, "hapus hari libur pajak"); err != nil {
		return shared.Internal("gagal menulis audit log hapus hari libur pajak", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return shared.Internal("gagal menyimpan penghapusan hari libur pajak", err)
	}
	return nil
}

// rollForwardToBusinessDay moves d forward if it falls on Saturday, Sunday, or a holiday.
func rollForwardToBusinessDay(d time.Time, holidays map[string]bool) time.Time {
	cur := time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
	for {
		wd := cur.Weekday()
		if wd == time.Saturday || wd == time.Sunday || holidays[cur.Format("2006-01-02")] {
			cur = cur.AddDate(0, 0, 1)
			continue
		}
		return cur
	}
}

func (s *Service) readAppConfigJSON(ctx context.Context, key string, refDate string) (raw []byte, verified bool, note string, found bool, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT value, verified, COALESCE(note, '')
		FROM app_config
		WHERE key = $1
		  AND effective_from <= $2::date
		  AND (effective_to IS NULL OR effective_to >= $2::date)
		ORDER BY effective_from DESC
		LIMIT 1
	`, key, refDate).Scan(&raw, &verified, &note)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, "", false, nil
	}
	if err != nil {
		return nil, false, "", false, err
	}
	return raw, verified, note, true, nil
}

// GetTaxCalendar builds the monthly tax calendar using tax.calendar_due_days from
// app_config and rolling weekend/holiday due dates forward to the next business day.
// Always returns verified: false per Lampiran A V-24 unless verified in config.
func (s *Service) GetTaxCalendar(ctx context.Context, year, month int) (*TaxCalendarResponse, error) {
	if year < 2000 || year > 2100 {
		return nil, shared.BadRequest("tahun tidak valid")
	}
	if month < 0 || month > 12 {
		return nil, shared.BadRequest("bulan harus 1-12 (atau 0 untuk seluruh tahun)")
	}

	refMonth := month
	if refMonth == 0 {
		refMonth = 1
	}
	refDate := time.Date(year, time.Month(refMonth), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")

	cfg := calendarDueConfig{
		PphDepositDay:           15,
		PphReportDay:            20,
		EfakturUploadDay:        20,
		PpnReportEndOfNextMonth: true,
	}
	note := "Jatuh tempo pajak bulanan belum diverifikasi ulang (Lampiran A V-24)."
	raw, _, cfgNote, found, err := s.readAppConfigJSON(ctx, "tax.calendar_due_days", refDate)
	if err != nil {
		return nil, shared.Internal("gagal membaca konfigurasi kalender pajak", err)
	}
	if found {
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return nil, shared.Internal("konfigurasi tax.calendar_due_days tidak valid", err)
		}
		if cfgNote != "" {
			note = cfgNote
		}
	}

	holidays, err := s.ListTaxHolidays(ctx, year)
	if err != nil {
		return nil, err
	}
	// Include January of next year for rollover across year-end.
	nextJanHolidays, err := s.ListTaxHolidays(ctx, year+1)
	if err != nil {
		return nil, err
	}
	holidaySet := make(map[string]bool, len(holidays)+len(nextJanHolidays))
	for _, h := range holidays {
		holidaySet[h.HolidayDate] = true
	}
	for _, h := range nextJanHolidays {
		holidaySet[h.HolidayDate] = true
	}

	startMonth, endMonth := month, month
	if month == 0 {
		startMonth, endMonth = 1, 12
	}

	dueDates := make([]TaxCalendarDueDate, 0)
	for m := startMonth; m <= endMonth; m++ {
		if cfg.PphDepositDay > 0 {
			orig := time.Date(year, time.Month(m), cfg.PphDepositDay, 0, 0, 0, 0, time.UTC)
			adj := rollForwardToBusinessDay(orig, holidaySet)
			dueDates = append(dueDates, TaxCalendarDueDate{
				Code:            "pph_deposit",
				Label:           "Setor PPh Bulanan",
				OriginalDueDate: orig.Format("2006-01-02"),
				DueDate:         adj.Format("2006-01-02"),
				Adjusted:        !orig.Equal(adj),
			})
		}
		if cfg.PphReportDay > 0 {
			orig := time.Date(year, time.Month(m), cfg.PphReportDay, 0, 0, 0, 0, time.UTC)
			adj := rollForwardToBusinessDay(orig, holidaySet)
			dueDates = append(dueDates, TaxCalendarDueDate{
				Code:            "pph_report",
				Label:           "Lapor SPT Masa PPh Unifikasi",
				OriginalDueDate: orig.Format("2006-01-02"),
				DueDate:         adj.Format("2006-01-02"),
				Adjusted:        !orig.Equal(adj),
			})
		}
		if cfg.EfakturUploadDay > 0 {
			orig := time.Date(year, time.Month(m), cfg.EfakturUploadDay, 0, 0, 0, 0, time.UTC)
			adj := rollForwardToBusinessDay(orig, holidaySet)
			dueDates = append(dueDates, TaxCalendarDueDate{
				Code:            "efaktur_upload",
				Label:           "Unggah e-Faktur",
				OriginalDueDate: orig.Format("2006-01-02"),
				DueDate:         adj.Format("2006-01-02"),
				Adjusted:        !orig.Equal(adj),
			})
		}
		if cfg.PpnReportEndOfNextMonth {
			// Last day of current month (representing end of following month for prior tax period).
			orig := time.Date(year, time.Month(m)+1, 0, 0, 0, 0, 0, time.UTC)
			adj := rollForwardToBusinessDay(orig, holidaySet)
			dueDates = append(dueDates, TaxCalendarDueDate{
				Code:            "ppn_report",
				Label:           "Lapor SPT Masa PPN (akhir bulan berikutnya)",
				OriginalDueDate: orig.Format("2006-01-02"),
				DueDate:         adj.Format("2006-01-02"),
				Adjusted:        !orig.Equal(adj),
			})
		}
	}

	return &TaxCalendarResponse{
		Year:     year,
		Month:    month,
		Verified: false,
		Note:     note,
		Holidays: holidays,
		DueDates: dueDates,
	}, nil
}

// CheckStampDuty evaluates whether amountStr strictly exceeds the effective-dated
// tax.stamp_duty thresholdAmount in app_config using exact decimal math (no float64).
func (s *Service) CheckStampDuty(ctx context.Context, amountStr, docType, referenceDate string) (*StampDutyCheckResult, error) {
	amount, err := shared.ParseMoney(amountStr)
	if err != nil {
		return nil, err
	}
	if amount.IsNegative() {
		return nil, shared.BadRequest("nominal dokumen tidak boleh negatif")
	}

	refDate := shared.TodayDate(shared.DefaultTimezone)
	if strings.TrimSpace(referenceDate) != "" {
		_, refDate, err = parseDate(referenceDate)
		if err != nil {
			return nil, err
		}
	}

	cfg := stampDutyConfig{
		ThresholdAmount: "5000000.00",
		DutyAmount:      "10000.00",
	}
	note := "Ambang bea meterai > Rp5.000.000; tarif Rp10.000 (UU 10/2020, belum diverifikasi konsultan pajak)."
	raw, _, cfgNote, found, err := s.readAppConfigJSON(ctx, "tax.stamp_duty", refDate)
	if err != nil {
		return nil, shared.Internal("gagal membaca konfigurasi bea meterai", err)
	}
	if found {
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return nil, shared.Internal("konfigurasi tax.stamp_duty tidak valid", err)
		}
		if cfgNote != "" {
			note = cfgNote
		}
	}

	threshold, err := decimal.NewFromString(strings.TrimSpace(cfg.ThresholdAmount))
	if err != nil {
		return nil, shared.Internal("nilai ambang batas bea meterai tidak valid", err)
	}
	duty, err := decimal.NewFromString(strings.TrimSpace(cfg.DutyAmount))
	if err != nil {
		return nil, shared.Internal("nilai nominal bea meterai tidak valid", err)
	}

	return &StampDutyCheckResult{
		Required:        amount.GreaterThan(threshold),
		DocType:         strings.TrimSpace(docType),
		Amount:          shared.FormatMoney(amount),
		ThresholdAmount: shared.FormatMoney(threshold),
		DutyAmount:      shared.FormatMoney(duty),
		Verified:        false,
		Note:            note,
	}, nil
}
