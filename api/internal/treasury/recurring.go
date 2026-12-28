package treasury

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// RecurringJournalLine describes a template line stored in recurring_journal_template.lines jsonb.
type RecurringJournalLine struct {
	AccountID    string `json:"accountId"`
	BranchID     string `json:"branchId,omitempty"`
	PartyID      string `json:"partyId,omitempty"`
	DepartmentID string `json:"departmentId,omitempty"`
	ProjectID    string `json:"projectId,omitempty"`
	Debit        string `json:"debit"`
	Credit       string `json:"credit"`
	Memo         string `json:"memo,omitempty"`
}

// RecurringTemplate represents a row in recurring_journal_template (FIN-15).
type RecurringTemplate struct {
	ID          string                 `json:"id"`
	Code        string                 `json:"code"`
	Name        string                 `json:"name"`
	Kind        string                 `json:"kind"`
	BranchID    string                 `json:"branchId"`
	BranchName  string                 `json:"branchName"`
	TotalAmount string                 `json:"totalAmount"`
	Frequency   string                 `json:"frequency"`
	NextRunDate string                 `json:"nextRunDate"`
	EndDate     *string                `json:"endDate"`
	Description string                 `json:"description"`
	Lines       []RecurringJournalLine `json:"lines"`
	Active      bool                   `json:"active"`
	CreatedBy   string                 `json:"createdBy"`
	CreatedAt   time.Time              `json:"createdAt"`
	UpdatedAt   time.Time              `json:"updatedAt"`
}

// CreateRecurringTemplateInput creates a recurring journal / accrual template.
type CreateRecurringTemplateInput struct {
	Code        string                 `json:"code"`
	Name        string                 `json:"name"`
	Kind        string                 `json:"kind"`
	BranchID    string                 `json:"branchId"`
	Frequency   string                 `json:"frequency"`
	NextRunDate string                 `json:"nextRunDate"`
	EndDate     string                 `json:"endDate,omitempty"`
	Description string                 `json:"description,omitempty"`
	Lines       []RecurringJournalLine `json:"lines"`
	Active      *bool                  `json:"active,omitempty"`
}

// UpdateRecurringTemplateInput updates a recurring journal / accrual template.
type UpdateRecurringTemplateInput struct {
	Name        *string                `json:"name,omitempty"`
	Kind        *string                `json:"kind,omitempty"`
	Frequency   *string                `json:"frequency,omitempty"`
	NextRunDate *string                `json:"nextRunDate,omitempty"`
	EndDate     *string                `json:"endDate,omitempty"`
	Description *string                `json:"description,omitempty"`
	Lines       []RecurringJournalLine `json:"lines,omitempty"`
	Active      *bool                  `json:"active,omitempty"`
}

// RecurringJournalRun adalah satu draft jurnal hasil template per periode.
type RecurringJournalRun struct {
	ID           string    `json:"id"`
	TemplateID   string    `json:"templateId"`
	TemplateName string    `json:"templateName"`
	Period       string    `json:"period"`
	RunDate      string    `json:"runDate"`
	DraftID      string    `json:"draftId"`
	CreatedBy    string    `json:"createdBy"`
	CreatedAt    time.Time `json:"createdAt"`
}

func validateRecurringLines(defaultBranchID string, lines []RecurringJournalLine) ([]accounting.JournalLineInput, error) {
	if len(lines) < 2 {
		return nil, shared.BadRequest("Template jurnal berulang harus memiliki minimal 2 baris.")
	}
	parsed := make([]accounting.JournalLineInput, 0, len(lines))
	for i, l := range lines {
		accID := strings.TrimSpace(l.AccountID)
		if accID == "" {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: akun wajib diisi.", i+1))
		}
		bID := strings.TrimSpace(l.BranchID)
		if bID == "" {
			bID = defaultBranchID
		}
		if bID != defaultBranchID {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: cabang baris harus sama dengan cabang template.", i+1))
		}
		debitStr := strings.TrimSpace(l.Debit)
		if debitStr == "" {
			debitStr = "0.00"
		}
		creditStr := strings.TrimSpace(l.Credit)
		if creditStr == "" {
			creditStr = "0.00"
		}
		debit, err := shared.ParseMoney(debitStr)
		if err != nil {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d debit tidak valid: %s", i+1, err.Error()))
		}
		credit, err := shared.ParseMoney(creditStr)
		if err != nil {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d kredit tidak valid: %s", i+1, err.Error()))
		}
		parsed = append(parsed, accounting.JournalLineInput{
			AccountID:    accID,
			BranchID:     bID,
			PartyID:      strings.TrimSpace(l.PartyID),
			DepartmentID: strings.TrimSpace(l.DepartmentID),
			ProjectID:    strings.TrimSpace(l.ProjectID),
			Debit:        debit,
			Credit:       credit,
			Memo:         strings.TrimSpace(l.Memo),
		})
	}
	if err := accounting.ValidateJournalBalance(parsed); err != nil {
		return nil, err
	}
	return parsed, nil
}

// advanceRecurringDate maju sesuai frekuensi tanpa meluber ke bulan berikutnya (31 Jan -> 28 Feb).
func advanceRecurringDate(dateStr, frequency string) (string, error) {
	t, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		return "", shared.BadRequest("Format tanggal tidak valid (gunakan YYYY-MM-DD).")
	}
	months := map[string]int{"monthly": 1, "quarterly": 3, "yearly": 12}[frequency]
	if months == 0 {
		return "", shared.BadRequest("Frekuensi tidak valid (monthly, quarterly, yearly).")
	}
	first := time.Date(t.Year(), t.Month()+time.Month(months), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	day := t.Day()
	if day > last || t.AddDate(0, 0, 1).Day() == 1 {
		day = last
	}
	return time.Date(first.Year(), first.Month(), day, 0, 0, 0, 0, time.UTC).Format("2006-01-02"), nil
}

func scanRecurringTemplate(row pgx.Row) (*RecurringTemplate, error) {
	var t RecurringTemplate
	var linesRaw []byte
	err := row.Scan(
		&t.ID, &t.Code, &t.Name, &t.Kind, &t.BranchID, &t.BranchName,
		&t.Frequency, &t.NextRunDate, &t.EndDate, &t.Description,
		&linesRaw, &t.Active, &t.CreatedBy, &t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if len(linesRaw) > 0 {
		if err := json.Unmarshal(linesRaw, &t.Lines); err != nil {
			return nil, shared.Internal("Gagal membaca baris template jurnal berulang.", err)
		}
	}
	if t.Lines == nil {
		t.Lines = []RecurringJournalLine{}
	}
	total := decimal.Zero
	for _, l := range t.Lines {
		total = total.Add(dec(l.Debit))
	}
	t.TotalAmount = shared.FormatMoney(total)
	return &t, nil
}

const recurringSelect = `
	SELECT t.id, t.code, t.name, t.kind, t.branch_id, b.name, t.frequency, t.next_run_date::text, t.end_date::text,
	       t.description, t.lines, t.active, t.created_by, t.created_at, t.updated_at
	FROM recurring_journal_template t JOIN branch b ON b.id = t.branch_id`

// ListRecurringTemplates mendaftar template pada cabang pengguna (FIN-15).
func (s *Service) ListRecurringTemplates(ctx context.Context, actor *auth.Actor, branchID string, activeOnly bool) ([]RecurringTemplate, error) {
	if err := auth.AuthorizeAny(actor, viewAccounting, branchID); err != nil {
		return nil, err
	}
	var w where
	w.add("t.branch_id = ANY(?)", actor.BranchIDs)
	w.eq("t.branch_id", branchID)
	if activeOnly {
		w.parts = append(w.parts, "t.active")
	}
	return collect(ctx, s.pool, scanRecurringTemplate, recurringSelect+w.sql()+" ORDER BY t.next_run_date, t.code", w.args...)
}

// GetRecurringTemplate membaca satu template (FIN-15).
func (s *Service) GetRecurringTemplate(ctx context.Context, actor *auth.Actor, id string) (*RecurringTemplate, error) {
	if err := auth.AuthorizeAny(actor, viewAccounting, ""); err != nil {
		return nil, err
	}
	t, err := one(ctx, s.pool, scanRecurringTemplate, "Template jurnal berulang tidak ditemukan.", recurringSelect+" WHERE t.id = $1", id)
	if err != nil {
		return nil, err
	}
	if !actor.HasBranch(t.BranchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang template ini.")
	}
	return t, nil
}

func checkRecurringAccounts(ctx context.Context, q querier, lines []accounting.JournalLineInput) error {
	for i, l := range lines {
		if err := manualAccount(ctx, q, l.AccountID, fmt.Sprintf("Baris %d: akun", i+1)); err != nil {
			return err
		}
	}
	return nil
}

// CreateRecurringTemplate creates a new recurring journal template (FIN-15).
func (s *Service) CreateRecurringTemplate(ctx context.Context, actor *auth.Actor, in CreateRecurringTemplateInput, meta system.AuditMeta) (*RecurringTemplate, error) {
	in.BranchID = strings.TrimSpace(in.BranchID)
	if err := auth.Authorize(actor, "accounting:create", in.BranchID); err != nil {
		return nil, err
	}
	in.Code = strings.TrimSpace(in.Code)
	in.Name = strings.TrimSpace(in.Name)
	in.Kind = strings.TrimSpace(in.Kind)
	if in.Kind == "" {
		in.Kind = "recurring"
	}
	in.Frequency = strings.TrimSpace(in.Frequency)
	in.NextRunDate = strings.TrimSpace(in.NextRunDate)
	if in.Code == "" {
		in.Code = strings.ToUpper(shared.NewID("jb"))
	}
	if in.Name == "" || in.BranchID == "" || in.NextRunDate == "" {
		return nil, shared.BadRequest("Nama, cabang, dan tanggal jalan berikutnya wajib diisi.")
	}
	if in.Kind != "recurring" && in.Kind != "accrual" {
		return nil, shared.BadRequest("Jenis template harus recurring atau accrual.")
	}
	if in.Frequency != "monthly" && in.Frequency != "quarterly" && in.Frequency != "yearly" {
		return nil, shared.BadRequest("Frekuensi harus monthly, quarterly, atau yearly.")
	}
	if !validDate(in.NextRunDate) {
		return nil, shared.BadRequest("Format tanggal jalan berikutnya tidak valid (gunakan YYYY-MM-DD).")
	}
	if strings.TrimSpace(in.EndDate) != "" && (!validDate(in.EndDate) || in.EndDate < in.NextRunDate) {
		return nil, shared.BadRequest("Tanggal akhir tidak valid atau sebelum tanggal jalan berikutnya.")
	}
	parsed, err := validateRecurringLines(in.BranchID, in.Lines)
	if err != nil {
		return nil, err
	}
	if err := checkRecurringAccounts(ctx, s.pool, parsed); err != nil {
		return nil, err
	}

	active := true
	if in.Active != nil {
		active = *in.Active
	}
	linesJSON, err := json.Marshal(in.Lines)
	if err != nil {
		return nil, shared.Internal("Gagal memproses baris template.", err)
	}

	id := shared.NewID("rjt")
	var t *RecurringTemplate
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO recurring_journal_template (
				id, code, name, kind, branch_id, frequency, next_run_date, end_date, description, lines, active, created_by
			) VALUES ($1, $2, $3, $4, $5, $6, $7::date, $8::date, $9, $10::jsonb, $11, $12)
		`, id, in.Code, in.Name, in.Kind, in.BranchID, in.Frequency, in.NextRunDate,
			emptyToNil(in.EndDate), strings.TrimSpace(in.Description), linesJSON, active, actor.ID); err != nil {
			return writeError(err, "Kode template jurnal berulang sudah ada.", "Gagal membuat template jurnal berulang.")
		}
		var err error
		if t, err = one(ctx, tx, scanRecurringTemplate, "Template tidak ditemukan.", recurringSelect+" WHERE t.id = $1", id); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "recurring_template_create", "recurring_journal_template", id, &t.BranchID, nil, t, "Buat template jurnal berulang", meta)
	})
	if err != nil {
		return nil, err
	}
	return t, nil
}

// UpdateRecurringTemplate updates an existing recurring journal template (FIN-15).
func (s *Service) UpdateRecurringTemplate(ctx context.Context, actor *auth.Actor, id string, in UpdateRecurringTemplateInput, meta system.AuditMeta) (*RecurringTemplate, error) {
	if err := auth.Authorize(actor, "accounting:create", ""); err != nil {
		return nil, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	before, err := scanRecurringTemplate(tx.QueryRow(ctx, recurringSelect+" WHERE t.id = $1 FOR UPDATE OF t", strings.TrimSpace(id)))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Template jurnal berulang tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca template jurnal berulang.", err)
	}
	if !actor.HasBranch(before.BranchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang template ini.")
	}

	name := before.Name
	if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
		name = strings.TrimSpace(*in.Name)
	}
	kind := before.Kind
	if in.Kind != nil && strings.TrimSpace(*in.Kind) != "" {
		kind = strings.TrimSpace(*in.Kind)
		if kind != "recurring" && kind != "accrual" {
			return nil, shared.BadRequest("Jenis template harus recurring atau accrual.")
		}
	}
	freq := before.Frequency
	if in.Frequency != nil && strings.TrimSpace(*in.Frequency) != "" {
		freq = strings.TrimSpace(*in.Frequency)
		if freq != "monthly" && freq != "quarterly" && freq != "yearly" {
			return nil, shared.BadRequest("Frekuensi harus monthly, quarterly, atau yearly.")
		}
	}
	nextRunDate := before.NextRunDate
	if in.NextRunDate != nil && strings.TrimSpace(*in.NextRunDate) != "" {
		nextRunDate = strings.TrimSpace(*in.NextRunDate)
		if !validDate(nextRunDate) {
			return nil, shared.BadRequest("Format tanggal jalan berikutnya tidak valid (gunakan YYYY-MM-DD).")
		}
	}
	var endDate *string = before.EndDate
	if in.EndDate != nil {
		trimmed := strings.TrimSpace(*in.EndDate)
		if trimmed == "" {
			endDate = nil
		} else {
			if !validDate(trimmed) || trimmed < nextRunDate {
				return nil, shared.BadRequest("Tanggal akhir tidak valid atau sebelum tanggal jalan berikutnya.")
			}
			endDate = &trimmed
		}
	}
	desc := before.Description
	if in.Description != nil {
		desc = strings.TrimSpace(*in.Description)
	}
	lines := before.Lines
	if in.Lines != nil {
		parsed, err := validateRecurringLines(before.BranchID, in.Lines)
		if err != nil {
			return nil, err
		}
		if err := checkRecurringAccounts(ctx, tx, parsed); err != nil {
			return nil, err
		}
		lines = in.Lines
	}
	active := before.Active
	if in.Active != nil {
		active = *in.Active
	}

	linesJSON, err := json.Marshal(lines)
	if err != nil {
		return nil, shared.Internal("Gagal memproses baris template.", err)
	}

	if endDate != nil && *endDate < nextRunDate && active {
		return nil, shared.BadRequest("Tanggal akhir sebelum jadwal berikutnya.")
	}

	if _, err := tx.Exec(ctx, `
		UPDATE recurring_journal_template
		SET name = $2, kind = $3, frequency = $4, next_run_date = $5::date, end_date = $6::date,
		    description = $7, lines = $8::jsonb, active = $9, updated_at = now()
		WHERE id = $1
	`, before.ID, name, kind, freq, nextRunDate, endDate, desc, linesJSON, active); err != nil {
		return nil, shared.Internal("Gagal memperbarui template jurnal berulang.", err)
	}
	after, err := one(ctx, tx, scanRecurringTemplate, "Template tidak ditemukan.", recurringSelect+" WHERE t.id = $1", before.ID)
	if err != nil {
		return nil, err
	}

	if err := system.WriteAuditTx(ctx, tx, actor, "recurring_template_update", "recurring_journal_template", &after.ID, &after.BranchID, before, after, "Ubah template jurnal berulang", meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal commit transaksi.", err)
	}
	return after, nil
}

// RunRecurringTemplates membuat draft jurnal untuk setiap periode yang jatuh tempo s.d. asOfDate,
// idempoten per (template, periode), lalu memajukan jadwal (FIN-15).
func (s *Service) RunRecurringTemplates(ctx context.Context, actor *auth.Actor, asOfDate, branchID string, meta system.AuditMeta) ([]RecurringJournalRun, error) {
	if err := auth.Authorize(actor, "accounting:post", branchID); err != nil {
		return nil, err
	}
	asOfDate = strings.TrimSpace(asOfDate)
	if asOfDate == "" {
		asOfDate = shared.TodayDate(shared.DefaultTimezone)
	}
	if !validDate(asOfDate) {
		return nil, shared.BadRequest("Format tanggal acuan tidak valid (gunakan YYYY-MM-DD).")
	}
	var w where
	w.add("t.next_run_date <= ?::date", asOfDate)
	w.add("t.branch_id = ANY(?)", actor.BranchIDs)
	w.eq("t.branch_id", branchID)
	w.parts = append(w.parts, "t.active")

	runs := []RecurringJournalRun{}
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		templates, err := collect(ctx, tx, scanRecurringTemplate, recurringSelect+w.sql()+" ORDER BY t.id FOR UPDATE OF t", w.args...)
		if err != nil {
			return err
		}
		for _, tmpl := range templates {
			lines, err := validateRecurringLines(tmpl.BranchID, tmpl.Lines)
			if err != nil {
				return err
			}
			next, active := tmpl.NextRunDate, true
			// Batas 60 periode per panggilan; sisanya diproses pada panggilan berikutnya.
			for i := 0; i < 60 && active && next <= asOfDate; i++ {
				if tmpl.EndDate != nil && next > *tmpl.EndDate {
					active = false
					break
				}
				period := next[:7]
				var exists bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM recurring_journal_run WHERE template_id = $1 AND period = $2)`,
					tmpl.ID, period).Scan(&exists); err != nil {
					return shared.Internal("Gagal memeriksa eksekusi template.", err)
				}
				if !exists {
					memo := fmt.Sprintf("%s (%s)", tmpl.Name, period)
					if tmpl.Description != "" {
						memo += " - " + tmpl.Description
					}
					draftID, err := createDraftTx(ctx, tx, actor, tmpl.BranchID, next, memo, lines, meta)
					if err != nil {
						return err
					}
					run := RecurringJournalRun{ID: shared.NewID("rjr"), TemplateID: tmpl.ID, TemplateName: tmpl.Name,
						Period: period, RunDate: next, DraftID: draftID, CreatedBy: actor.ID}
					if err := tx.QueryRow(ctx, `
						INSERT INTO recurring_journal_run (id, template_id, period, run_date, draft_id, created_by)
						VALUES ($1, $2, $3, $4::date, $5, $6) RETURNING created_at
					`, run.ID, tmpl.ID, period, next, draftID, actor.ID).Scan(&run.CreatedAt); err != nil {
						return writeError(err, "Periode ini sudah dijalankan.", "Gagal menyimpan log eksekusi template.")
					}
					runs = append(runs, run)
				}
				if next, err = advanceRecurringDate(next, tmpl.Frequency); err != nil {
					return err
				}
				if tmpl.EndDate != nil && next > *tmpl.EndDate {
					active = false
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE recurring_journal_template SET next_run_date = $2::date, active = $3, updated_at = now() WHERE id = $1`,
				tmpl.ID, next, active); err != nil {
				return shared.Internal("Gagal memajukan jadwal template.", err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return runs, nil
}
