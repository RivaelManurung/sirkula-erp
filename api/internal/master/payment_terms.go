package master

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// PaymentTerm represents a payment term master record (MD-07).
type PaymentTerm struct {
	ID        string            `json:"id"`
	Code      string            `json:"code"`
	Name      string            `json:"name"`
	Active    bool              `json:"active"`
	Lines     []PaymentTermLine `json:"lines"`
	CreatedAt time.Time         `json:"createdAt"`
	UpdatedAt time.Time         `json:"updatedAt"`
}

// PaymentTermLine represents one installment rule inside a PaymentTerm.
type PaymentTermLine struct {
	ID             string `json:"id"`
	PaymentTermID  string `json:"paymentTermId"`
	LineNo         int    `json:"lineNo"`
	PortionPercent string `json:"portionPercent"`
	Days           int    `json:"days"`
	Base           string `json:"base"`
}

// PaymentScheduleLine represents a generated due-date schedule entry for an invoice.
type PaymentScheduleLine struct {
	LineNo         int    `json:"lineNo"`
	PortionPercent string `json:"portionPercent"`
	DueDate        string `json:"dueDate"`
	Amount         string `json:"amount"`
}

type PaymentTermLineInput struct {
	PortionPercent string `json:"portionPercent"`
	Days           int    `json:"days"`
	Base           string `json:"base"`
}

type CreatePaymentTermInput struct {
	Code   string                 `json:"code"`
	Name   string                 `json:"name"`
	Active *bool                  `json:"active"`
	Lines  []PaymentTermLineInput `json:"lines"`
}

type UpdatePaymentTermInput struct {
	Name   *string                `json:"name"`
	Active *bool                  `json:"active"`
	Lines  []PaymentTermLineInput `json:"lines"`
}

type normalizedPaymentTermLine struct {
	LineNo  int
	Portion decimal.Decimal
	Days    int
	Base    string
}

// ValidatePaymentTermLines checks that installment portions are positive and sum to exactly 100.00.
func ValidatePaymentTermLines(lines []PaymentTermLineInput) ([]normalizedPaymentTermLine, error) {
	if len(lines) == 0 {
		return nil, shared.BadRequest("Minimal 1 baris termin pembayaran wajib diisi.")
	}
	sum := decimal.Zero
	out := make([]normalizedPaymentTermLine, 0, len(lines))
	for i, l := range lines {
		p, err := shared.ParseRate(l.PortionPercent)
		if err != nil {
			return nil, shared.BadRequest("Format porsi termin pembayaran tidak valid: " + l.PortionPercent)
		}
		if !p.IsPositive() || p.GreaterThan(decimal.NewFromInt(100)) {
			return nil, shared.BadRequest("Porsi setiap baris termin harus > 0 dan <= 100.")
		}
		if l.Days < 0 {
			return nil, shared.BadRequest("Jumlah hari termin tidak boleh negatif.")
		}
		base := strings.TrimSpace(l.Base)
		if base == "" {
			base = "invoice_date"
		}
		if base != "invoice_date" && base != "end_of_month" {
			return nil, shared.BadRequest("Base termin harus 'invoice_date' atau 'end_of_month'.")
		}
		sum = sum.Add(p)
		out = append(out, normalizedPaymentTermLine{
			LineNo:  i + 1,
			Portion: p,
			Days:    l.Days,
			Base:    base,
		})
	}
	if !sum.Equal(decimal.NewFromInt(100)) {
		return nil, shared.BadRequest("Total porsi termin pembayaran harus tepat 100.00% (saat ini " + sum.StringFixed(2) + "%).")
	}
	return out, nil
}

// BuildPaymentSchedule calculates installment due dates and amounts using exact decimal math.
// The final line absorbs any rounding remainder so the sum equals totalAmount exactly.
func BuildPaymentSchedule(lines []PaymentTermLine, invoiceDate time.Time, totalAmount decimal.Decimal) ([]PaymentScheduleLine, error) {
	if len(lines) == 0 {
		return nil, shared.BadRequest("Termin pembayaran tidak memiliki baris jadwal.")
	}
	totalRounded := shared.RoundMoney(totalAmount)
	hundred := decimal.NewFromInt(100)
	allocated := decimal.Zero
	out := make([]PaymentScheduleLine, 0, len(lines))

	for i, l := range lines {
		p, err := decimal.NewFromString(l.PortionPercent)
		if err != nil {
			return nil, shared.Internal("Format porsi termin tidak valid.", err)
		}
		baseDate := invoiceDate
		if l.Base == "end_of_month" {
			firstOfNext := time.Date(invoiceDate.Year(), invoiceDate.Month()+1, 1, 0, 0, 0, 0, time.UTC)
			baseDate = firstOfNext.AddDate(0, 0, -1)
		}
		due := baseDate.AddDate(0, 0, l.Days)

		var amt decimal.Decimal
		if i == len(lines)-1 {
			amt = totalRounded.Sub(allocated)
		} else {
			amt = shared.RoundMoney(totalRounded.Mul(p).Div(hundred))
			allocated = allocated.Add(amt)
		}
		out = append(out, PaymentScheduleLine{
			LineNo:         l.LineNo,
			PortionPercent: p.StringFixed(4),
			DueDate:        due.Format("2006-01-02"),
			Amount:         shared.FormatMoney(amt),
		})
	}
	return out, nil
}

func (s *Service) ListPaymentTerms(ctx context.Context, actor *auth.Actor) ([]PaymentTerm, error) {
	if err := auth.AuthorizeAny(actor, []string{"accounting:view", "contacts:view", "sales_orders:view", "purchase_orders:view", "invoices_payments:view", "admin_settings:view"}, ""); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, code, name, active, created_at, updated_at
		FROM payment_term
		ORDER BY code ASC
	`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca termin pembayaran.", err)
	}
	defer rows.Close()

	out := []PaymentTerm{}
	index := map[string]int{}
	for rows.Next() {
		var pt PaymentTerm
		if err := rows.Scan(&pt.ID, &pt.Code, &pt.Name, &pt.Active, &pt.CreatedAt, &pt.UpdatedAt); err != nil {
			return nil, shared.Internal("Gagal memindai termin pembayaran.", err)
		}
		pt.Lines = []PaymentTermLine{}
		index[pt.ID] = len(out)
		out = append(out, pt)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca daftar termin pembayaran.", err)
	}
	if len(out) == 0 {
		return out, nil
	}

	lRows, err := s.pool.Query(ctx, `
		SELECT id, payment_term_id, line_no, portion_percent::text, days, base
		FROM payment_term_line
		ORDER BY payment_term_id ASC, line_no ASC
	`)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris termin pembayaran.", err)
	}
	defer lRows.Close()

	for lRows.Next() {
		var l PaymentTermLine
		if err := lRows.Scan(&l.ID, &l.PaymentTermID, &l.LineNo, &l.PortionPercent, &l.Days, &l.Base); err != nil {
			return nil, shared.Internal("Gagal memindai baris termin pembayaran.", err)
		}
		if idx, ok := index[l.PaymentTermID]; ok {
			out[idx].Lines = append(out[idx].Lines, l)
		}
	}
	return out, nil
}

func (s *Service) CreatePaymentTerm(ctx context.Context, actor *auth.Actor, in CreatePaymentTermInput, meta system.AuditMeta) (*PaymentTerm, error) {
	if err := auth.AuthorizeAny(actor, []string{"accounting:create", "admin_settings:create"}, ""); err != nil {
		return nil, err
	}
	code := strings.TrimSpace(in.Code)
	name := strings.TrimSpace(in.Name)
	if code == "" || name == "" {
		return nil, shared.BadRequest("Kode dan nama termin pembayaran wajib diisi.")
	}
	normLines, err := ValidatePaymentTermLines(in.Lines)
	if err != nil {
		return nil, err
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

	var pt PaymentTerm
	err = tx.QueryRow(ctx, `
		INSERT INTO payment_term (id, code, name, active)
		VALUES ($1, $2, $3, $4)
		RETURNING id, code, name, active, created_at, updated_at
	`, shared.NewID("ptm"), code, name, active).Scan(&pt.ID, &pt.Code, &pt.Name, &pt.Active, &pt.CreatedAt, &pt.UpdatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return nil, shared.Conflict("Kode termin pembayaran sudah digunakan.")
		}
		return nil, shared.Internal("Gagal membuat termin pembayaran.", err)
	}

	pt.Lines = make([]PaymentTermLine, 0, len(normLines))
	for _, nl := range normLines {
		var l PaymentTermLine
		err = tx.QueryRow(ctx, `
			INSERT INTO payment_term_line (id, payment_term_id, line_no, portion_percent, days, base)
			VALUES ($1, $2, $3, $4::numeric, $5, $6)
			RETURNING id, payment_term_id, line_no, portion_percent::text, days, base
		`, shared.NewID("ptl"), pt.ID, nl.LineNo, nl.Portion.StringFixed(4), nl.Days, nl.Base).Scan(
			&l.ID, &l.PaymentTermID, &l.LineNo, &l.PortionPercent, &l.Days, &l.Base,
		)
		if err != nil {
			return nil, shared.Internal("Gagal menyimpan baris termin pembayaran.", err)
		}
		pt.Lines = append(pt.Lines, l)
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "payment_term_create", "payment_term", &pt.ID, nil, nil, pt, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log termin pembayaran.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan termin pembayaran.", err)
	}
	return &pt, nil
}

func (s *Service) UpdatePaymentTerm(ctx context.Context, actor *auth.Actor, id string, in UpdatePaymentTermInput, meta system.AuditMeta) (*PaymentTerm, error) {
	if err := auth.AuthorizeAny(actor, []string{"accounting:create", "admin_settings:create"}, ""); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, shared.BadRequest("ID termin pembayaran wajib diisi.")
	}

	var normLines []normalizedPaymentTermLine
	replaceLines := in.Lines != nil
	if replaceLines {
		var err error
		normLines, err = ValidatePaymentTermLines(in.Lines)
		if err != nil {
			return nil, err
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var before PaymentTerm
	err = tx.QueryRow(ctx, `
		SELECT id, code, name, active, created_at, updated_at
		FROM payment_term
		WHERE id = $1
		FOR UPDATE
	`, id).Scan(&before.ID, &before.Code, &before.Name, &before.Active, &before.CreatedAt, &before.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Termin pembayaran tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca termin pembayaran.", err)
	}

	name := before.Name
	if in.Name != nil {
		v := strings.TrimSpace(*in.Name)
		if v == "" {
			return nil, shared.BadRequest("Nama termin pembayaran tidak boleh kosong.")
		}
		name = v
	}
	active := before.Active
	if in.Active != nil {
		active = *in.Active
	}

	var after PaymentTerm
	err = tx.QueryRow(ctx, `
		UPDATE payment_term
		SET name = $2, active = $3, updated_at = now()
		WHERE id = $1
		RETURNING id, code, name, active, created_at, updated_at
	`, id, name, active).Scan(&after.ID, &after.Code, &after.Name, &after.Active, &after.CreatedAt, &after.UpdatedAt)
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui termin pembayaran.", err)
	}

	if replaceLines {
		if _, err := tx.Exec(ctx, `DELETE FROM payment_term_line WHERE payment_term_id = $1`, id); err != nil {
			return nil, shared.Internal("Gagal menghapus baris termin lama.", err)
		}
		after.Lines = make([]PaymentTermLine, 0, len(normLines))
		for _, nl := range normLines {
			var l PaymentTermLine
			err = tx.QueryRow(ctx, `
				INSERT INTO payment_term_line (id, payment_term_id, line_no, portion_percent, days, base)
				VALUES ($1, $2, $3, $4::numeric, $5, $6)
				RETURNING id, payment_term_id, line_no, portion_percent::text, days, base
			`, shared.NewID("ptl"), id, nl.LineNo, nl.Portion.StringFixed(4), nl.Days, nl.Base).Scan(
				&l.ID, &l.PaymentTermID, &l.LineNo, &l.PortionPercent, &l.Days, &l.Base,
			)
			if err != nil {
				return nil, shared.Internal("Gagal menyimpan baris termin baru.", err)
			}
			after.Lines = append(after.Lines, l)
		}
	} else {
		rows, err := tx.Query(ctx, `
			SELECT id, payment_term_id, line_no, portion_percent::text, days, base
			FROM payment_term_line
			WHERE payment_term_id = $1
			ORDER BY line_no ASC
		`, id)
		if err != nil {
			return nil, shared.Internal("Gagal membaca baris termin pembayaran.", err)
		}
		after.Lines = []PaymentTermLine{}
		for rows.Next() {
			var l PaymentTermLine
			if err := rows.Scan(&l.ID, &l.PaymentTermID, &l.LineNo, &l.PortionPercent, &l.Days, &l.Base); err != nil {
				rows.Close()
				return nil, shared.Internal("Gagal memindai baris termin pembayaran.", err)
			}
			after.Lines = append(after.Lines, l)
		}
		rows.Close()
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "payment_term_update", "payment_term", &after.ID, nil, before, after, "", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log termin pembayaran.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan termin pembayaran.", err)
	}
	return &after, nil
}

func (s *Service) GenerateSchedule(ctx context.Context, actor *auth.Actor, termID string, invoiceDate string, totalAmount string) ([]PaymentScheduleLine, error) {
	if err := auth.AuthorizeAny(actor, []string{"accounting:view", "contacts:view", "sales_orders:view", "purchase_orders:view", "invoices_payments:view"}, ""); err != nil {
		return nil, err
	}
	invT, err := parseISODate(invoiceDate, "tanggal faktur")
	if err != nil {
		return nil, err
	}
	amtDec, err := shared.ParseMoney(totalAmount)
	if err != nil {
		return nil, err
	}
	if amtDec.IsNegative() {
		return nil, shared.BadRequest("Nilai faktur tidak boleh negatif.")
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id, payment_term_id, line_no, portion_percent::text, days, base
		FROM payment_term_line
		WHERE payment_term_id = $1
		ORDER BY line_no ASC
	`, strings.TrimSpace(termID))
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris termin pembayaran.", err)
	}
	defer rows.Close()

	lines := []PaymentTermLine{}
	for rows.Next() {
		var l PaymentTermLine
		if err := rows.Scan(&l.ID, &l.PaymentTermID, &l.LineNo, &l.PortionPercent, &l.Days, &l.Base); err != nil {
			return nil, shared.Internal("Gagal memindai baris termin pembayaran.", err)
		}
		lines = append(lines, l)
	}
	if len(lines) == 0 {
		return nil, shared.NotFound("Termin pembayaran tidak ditemukan atau tidak memiliki baris.")
	}
	return BuildPaymentSchedule(lines, invT, amtDec)
}
