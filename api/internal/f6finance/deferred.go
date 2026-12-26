package f6finance

import (
	"context"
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

// DeferredSchedule represents a row in deferred_schedule (FIN-27).
type DeferredSchedule struct {
	ID                string    `json:"id"`
	Code              string    `json:"code"`
	Name              string    `json:"name"`
	Kind              string    `json:"kind"` // revenue | expense
	SourceType        string    `json:"sourceType"`
	SourceID          string    `json:"sourceId"`
	BranchID          string    `json:"branchId"`
	BranchName        string    `json:"branchName"`
	TotalAmount       string    `json:"totalAmount"`
	RecognizedAmount  string    `json:"recognizedAmount"`
	RemainingAmount   string    `json:"remainingAmount"`
	StartDate         string    `json:"startDate"`
	EndDate           string    `json:"endDate"`
	TotalPeriods      int       `json:"totalPeriods"`
	DeferredAccountID string    `json:"deferredAccountId"`
	TargetAccountID   string    `json:"targetAccountId"`
	Status            string    `json:"status"`
	Notes             string    `json:"notes"`
	CreatedBy         string    `json:"createdBy"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

// CreateDeferredScheduleInput creates a deferred revenue/expense schedule.
type CreateDeferredScheduleInput struct {
	Code              string `json:"code"`
	Name              string `json:"name"`
	Kind              string `json:"kind"` // revenue | expense
	SourceType        string `json:"sourceType,omitempty"`
	SourceID          string `json:"sourceId,omitempty"`
	BranchID          string `json:"branchId"`
	TotalAmount       string `json:"totalAmount"`
	StartDate         string `json:"startDate"`
	EndDate           string `json:"endDate"`
	TotalPeriods      int    `json:"totalPeriods"`
	DeferredAccountID string `json:"deferredAccountId"`
	TargetAccountID   string `json:"targetAccountId"`
	Notes             string `json:"notes,omitempty"`
}

// DeferredScheduleRun adalah satu draft jurnal pengakuan per periode.
type DeferredScheduleRun struct {
	ID           string    `json:"id"`
	ScheduleID   string    `json:"scheduleId"`
	ScheduleName string    `json:"scheduleName"`
	Period       string    `json:"period"`
	PostingDate  string    `json:"postingDate"`
	Amount       string    `json:"amount"`
	DraftID      string    `json:"draftId"`
	CreatedBy    string    `json:"createdBy"`
	CreatedAt    time.Time `json:"createdAt"`
}

// ComputeDeferredPortion menghitung pengakuan periode ke-index (1-based): selisih antara porsi
// kumulatif garis lurus dan yang sudah diakui. Periode terlewat ikut terkejar dan periode
// terakhir mengambil sisa persis sehingga total pengakuan == total.
func ComputeDeferredPortion(total, recognized decimal.Decimal, periods, index int) decimal.Decimal {
	if periods <= 0 || index <= 0 {
		return decimal.Zero
	}
	target := total
	if index < periods {
		target = shared.RoundMoney(total.Mul(decimal.NewFromInt(int64(index))).Div(decimal.NewFromInt(int64(periods))))
	}
	if portion := target.Sub(recognized); portion.IsPositive() {
		return portion
	}
	return decimal.Zero
}

// monthIndex menghitung jarak bulan kalender dari tanggal mulai ke periode, 1-based.
func monthIndex(startDate, periodStart string) int {
	a, _ := time.Parse("2006-01-02", startDate)
	b, _ := time.Parse("2006-01-02", periodStart)
	return (b.Year()-a.Year())*12 + int(b.Month()) - int(a.Month()) + 1
}

func scanDeferredSchedule(row pgx.Row) (*DeferredSchedule, error) {
	var d DeferredSchedule
	err := row.Scan(
		&d.ID, &d.Code, &d.Name, &d.Kind, &d.SourceType, &d.SourceID,
		&d.BranchID, &d.BranchName, &d.TotalAmount, &d.RecognizedAmount,
		&d.StartDate, &d.EndDate, &d.TotalPeriods,
		&d.DeferredAccountID, &d.TargetAccountID, &d.Status, &d.Notes,
		&d.CreatedBy, &d.CreatedAt, &d.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	d.RemainingAmount = shared.FormatMoney(dec(d.TotalAmount).Sub(dec(d.RecognizedAmount)))
	return &d, nil
}

const deferredSelect = `
	SELECT d.id, d.code, d.name, d.kind, d.source_type, d.source_id, d.branch_id, b.name,
	       d.total_amount::text,
	       COALESCE((
	           SELECT SUM(r.amount)
	           FROM deferred_schedule_run r
	           JOIN journal_draft jd ON jd.id = r.draft_id
	           WHERE r.schedule_id = d.id AND jd.status = 'posted'
	       ), 0.00)::numeric(20,2)::text,
	       d.start_date::text, d.end_date::text, d.total_periods,
	       d.deferred_account_id, d.target_account_id,
	       CASE WHEN d.status = 'active' AND COALESCE((
	           SELECT SUM(r.amount)
	           FROM deferred_schedule_run r
	           JOIN journal_draft jd ON jd.id = r.draft_id
	           WHERE r.schedule_id = d.id AND jd.status = 'posted'
	       ), 0) >= d.total_amount THEN 'completed' ELSE d.status END,
	       d.notes, d.created_by, d.created_at, d.updated_at
	FROM deferred_schedule d JOIN branch b ON b.id = d.branch_id`

// ListDeferredSchedules mendaftar jadwal pada cabang pengguna (FIN-27).
func (s *Service) ListDeferredSchedules(ctx context.Context, actor *auth.Actor, branchID, kind, status string) ([]DeferredSchedule, error) {
	if err := auth.AuthorizeAny(actor, viewAccounting, branchID); err != nil {
		return nil, err
	}
	var w where
	w.add("d.branch_id = ANY(?)", actor.BranchIDs)
	w.eq("d.branch_id", branchID)
	w.eq("d.kind", kind)
	w.eq("d.status", status)
	return collect(ctx, s.pool, scanDeferredSchedule, deferredSelect+w.sql()+" ORDER BY d.start_date DESC, d.code", w.args...)
}

// GetDeferredSchedule membaca satu jadwal (FIN-27).
func (s *Service) GetDeferredSchedule(ctx context.Context, actor *auth.Actor, id string) (*DeferredSchedule, error) {
	if err := auth.AuthorizeAny(actor, viewAccounting, ""); err != nil {
		return nil, err
	}
	d, err := one(ctx, s.pool, scanDeferredSchedule, "Jadwal tangguhan tidak ditemukan.", deferredSelect+" WHERE d.id = $1", id)
	if err != nil {
		return nil, err
	}
	if !actor.HasBranch(d.BranchID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke cabang jadwal ini.")
	}
	return d, nil
}

// CreateDeferredSchedule membuat jadwal; jumlah periode = bulan kalender dari mulai s.d. akhir (FIN-27).
func (s *Service) CreateDeferredSchedule(ctx context.Context, actor *auth.Actor, in CreateDeferredScheduleInput, meta system.AuditMeta) (*DeferredSchedule, error) {
	in.BranchID = strings.TrimSpace(in.BranchID)
	if err := auth.Authorize(actor, "accounting:create", in.BranchID); err != nil {
		return nil, err
	}
	in.Code = strings.TrimSpace(in.Code)
	if in.Code == "" {
		in.Code = strings.ToUpper(shared.NewID("dt"))
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Kind = strings.TrimSpace(in.Kind)
	in.StartDate = strings.TrimSpace(in.StartDate)
	in.EndDate = strings.TrimSpace(in.EndDate)
	in.DeferredAccountID = strings.TrimSpace(in.DeferredAccountID)
	in.TargetAccountID = strings.TrimSpace(in.TargetAccountID)

	if in.Name == "" || in.BranchID == "" || in.DeferredAccountID == "" || in.TargetAccountID == "" {
		return nil, shared.BadRequest("Nama, cabang, akun tangguhan, dan akun tujuan wajib diisi.")
	}
	if in.Kind != "revenue" && in.Kind != "expense" {
		return nil, shared.BadRequest("Jenis jadwal harus revenue atau expense.")
	}
	if !validDate(in.StartDate) || !validDate(in.EndDate) || in.EndDate < in.StartDate {
		return nil, shared.BadRequest("Rentang tanggal tidak valid.")
	}
	periods := monthIndex(in.StartDate, in.EndDate)
	if in.TotalPeriods != 0 && in.TotalPeriods != periods {
		return nil, shared.BadRequest(fmt.Sprintf("Jumlah periode harus %d sesuai rentang tanggal.", periods))
	}
	total, err := positiveMoney(in.TotalAmount, "Total nilai")
	if err != nil {
		return nil, err
	}
	if in.DeferredAccountID == in.TargetAccountID {
		return nil, shared.BadRequest("Akun tangguhan dan akun tujuan harus berbeda.")
	}
	if err := manualAccount(ctx, s.pool, in.DeferredAccountID, "Akun tangguhan"); err != nil {
		return nil, err
	}
	if err := manualAccount(ctx, s.pool, in.TargetAccountID, "Akun tujuan"); err != nil {
		return nil, err
	}

	id := shared.NewID("def")
	var d *DeferredSchedule
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO deferred_schedule (
				id, code, name, kind, source_type, source_id, branch_id, total_amount, start_date, end_date,
				total_periods, deferred_account_id, target_account_id, status, notes, created_by
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9::date, $10::date, $11, $12, $13, 'active', $14, $15)
		`, id, in.Code, in.Name, in.Kind, strings.TrimSpace(in.SourceType), strings.TrimSpace(in.SourceID), in.BranchID,
			shared.FormatMoney(total), in.StartDate, in.EndDate, periods, in.DeferredAccountID, in.TargetAccountID,
			strings.TrimSpace(in.Notes), actor.ID); err != nil {
			return writeError(err, "Kode jadwal tangguhan sudah ada.", "Gagal membuat jadwal tangguhan.")
		}
		var err error
		if d, err = one(ctx, tx, scanDeferredSchedule, "Jadwal tidak ditemukan.", deferredSelect+" WHERE d.id = $1", id); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "deferred_schedule_create", "deferred_schedule", id, &d.BranchID, nil, d, "Buat jadwal tangguhan", meta)
	})
	if err != nil {
		return nil, err
	}
	return d, nil
}

// RecognizeDeferred membuat draft jurnal pengakuan, idempoten per (jadwal, periode) (FIN-27).
// postingDate kosong berarti akhir periode.
func (s *Service) RecognizeDeferred(ctx context.Context, actor *auth.Actor, period, branchID, postingDate string, meta system.AuditMeta) ([]DeferredScheduleRun, error) {
	if err := auth.Authorize(actor, "accounting:post", branchID); err != nil {
		return nil, err
	}
	period = strings.TrimSpace(period)
	start, end, err := periodBounds(period)
	if err != nil {
		return nil, err
	}
	if postingDate = strings.TrimSpace(postingDate); postingDate == "" {
		postingDate = end
	}
	if !validDate(postingDate) || postingDate < start || postingDate > end {
		return nil, shared.BadRequest("Tanggal jurnal harus berada di dalam periode.")
	}
	// Jadwal yang sudah berakhir tetapi belum tuntas tetap dikejar.
	var w where
	w.add("d.start_date <= ?::date", end)
	w.add("d.branch_id = ANY(?)", actor.BranchIDs)
	w.eq("d.branch_id", branchID)
	w.parts = append(w.parts, "d.status = 'active'")

	runs := []DeferredScheduleRun{}
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		schedules, err := collect(ctx, tx, scanDeferredSchedule, deferredSelect+w.sql()+" ORDER BY d.id FOR UPDATE OF d", w.args...)
		if err != nil {
			return err
		}
		for _, d := range schedules {
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM deferred_schedule_run WHERE schedule_id = $1 AND period = $2)`,
				d.ID, period).Scan(&exists); err != nil {
				return shared.Internal("Gagal memeriksa pengakuan periode.", err)
			}
			if exists {
				continue
			}
			total := dec(d.TotalAmount)
			var scheduledStr string
			if err := tx.QueryRow(ctx, `SELECT COALESCE(SUM(amount), 0)::text FROM deferred_schedule_run WHERE schedule_id = $1`, d.ID).Scan(&scheduledStr); err != nil {
				return shared.Internal("Gagal menghitung total jadwal pengakuan sebelumnya.", err)
			}
			scheduled := dec(scheduledStr)
			portion := ComputeDeferredPortion(total, scheduled, d.TotalPeriods, monthIndex(d.StartDate, start))
			if !portion.IsPositive() {
				continue
			}
			debit, credit := d.TargetAccountID, d.DeferredAccountID // beban
			if d.Kind == "revenue" {
				debit, credit = d.DeferredAccountID, d.TargetAccountID
			}
			memo := fmt.Sprintf("Pengakuan %s (%s)", d.Name, period)
			draftID, err := createDraftTx(ctx, tx, actor, d.BranchID, postingDate, memo, []accounting.JournalLineInput{
				{AccountID: debit, BranchID: d.BranchID, Debit: portion, Memo: memo},
				{AccountID: credit, BranchID: d.BranchID, Credit: portion, Memo: memo},
			}, meta)
			if err != nil {
				return err
			}
			run := DeferredScheduleRun{ID: shared.NewID("dfr"), ScheduleID: d.ID, ScheduleName: d.Name, Period: period,
				PostingDate: postingDate, Amount: shared.FormatMoney(portion), DraftID: draftID, CreatedBy: actor.ID}
			if err := tx.QueryRow(ctx, `
				INSERT INTO deferred_schedule_run (id, schedule_id, period, posting_date, amount, draft_id, created_by)
				VALUES ($1, $2, $3, $4::date, $5::numeric, $6, $7) RETURNING created_at
			`, run.ID, d.ID, period, postingDate, run.Amount, draftID, actor.ID).Scan(&run.CreatedAt); err != nil {
				return writeError(err, "Periode ini sudah diakui.", "Gagal menyimpan pengakuan.")
			}
			// C-17: recognized_amount dan status completed baru berubah saat jurnal benar-benar terposting.
			// Draft tetap tercatat di deferred_schedule_run agar tidak dijalankan ganda pada periode yang sama.
			runs = append(runs, run)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return runs, nil
}
