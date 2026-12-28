package crm

import (
	"context"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Target adalah target penjualan seorang sales per periode (CRM-07) beserta realisasinya.
type Target struct {
	ID                 string `json:"id"`
	BranchID           string `json:"branchId"`
	BranchName         string `json:"branchName"`
	UserID             string `json:"userId"`
	UserName           string `json:"userName"`
	PeriodStart        string `json:"periodStart"`
	PeriodEnd          string `json:"periodEnd"`
	TargetAmount       string `json:"targetAmount"`
	CommissionPercent  string `json:"commissionPercent"`
	PaidBaseAmount     string `json:"paidBaseAmount"`
	CommissionAmount   string `json:"commissionAmount"`
	AchievementPercent string `json:"achievementPercent"`
	Version            int    `json:"version"`
}

// TargetInput membuat atau mengubah target.
type TargetInput struct {
	BranchID          string `json:"branchId"`
	UserID            string `json:"userId"`
	PeriodStart       string `json:"periodStart"`
	PeriodEnd         string `json:"periodEnd"`
	TargetAmount      string `json:"targetAmount"`
	CommissionPercent string `json:"commissionPercent"`
	Version           int    `json:"version"`
}

// CommissionInvoice adalah faktur lunas yang menjadi dasar komisi.
type CommissionInvoice struct {
	ID           string `json:"id"`
	DocNumber    string `json:"docNumber"`
	CustomerName string `json:"customerName"`
	PaidDate     string `json:"paidDate"`
	BaseAmount   string `json:"baseAmount"`
}

// paidInvoicesSQL: faktur terposting yang sisa piutangnya nol dan tanpa penghapusan piutang,
// dengan tanggal lunas (entri open item terakhir) di dalam periode. Dasar = nilai di luar pajak
// setelah nota kredit/debit.
// $1 sales, $2 cabang, $3 awal periode, $4 akhir periode.
const paidInvoicesSQL = `
	SELECT si.id, COALESCE(si.doc_number, ''), p.name, x.paid_date::text,
	       GREATEST(si.grand_total - si.tax_total - COALESCE((
	           SELECT sum(CASE WHEN cn.direction = 'debit' THEN -1 ELSE 1 END * (cn.grand_total - cn.tax_total))
	           FROM credit_note cn WHERE cn.sales_invoice_id = si.id AND cn.status = 'posted'), 0), 0)::numeric(20,2) AS base
	FROM sales_invoice si
	JOIN party p ON p.id = si.customer_id
	JOIN LATERAL (
	    SELECT sum(o.amount) AS outstanding, max(o.posting_date) AS paid_date,
	           COALESCE(sum(o.amount) FILTER (WHERE o.source_type LIKE 'bad_debt_writeoff%'), 0) AS written_off
	    FROM open_item_entry o
	    WHERE o.kind = 'receivable' AND o.target_type = 'sales_invoice' AND o.target_id = si.id
	) x ON true
	WHERE si.status = 'posted' AND si.salesperson_id = $1 AND si.branch_id = $2
	  AND x.outstanding = 0 AND x.written_off = 0
	  AND x.paid_date BETWEEN $3::date AND $4::date
	ORDER BY x.paid_date, si.doc_number`

// seesAllTargets: manajer (approve) atau akuntansi; selain itu hanya target sendiri.
func seesAllTargets(actor *auth.Actor, branchID string) bool {
	return !ownerScopedFor(actor, branchID) && actor.HasAnyPermission("sales_orders:approve", "accounting:view")
}

func paidInvoices(ctx context.Context, q querier, t *Target) ([]CommissionInvoice, error) {
	rows, err := q.Query(ctx, paidInvoicesSQL, t.UserID, t.BranchID, t.PeriodStart, t.PeriodEnd)
	if err != nil {
		return nil, shared.Internal("Gagal membaca faktur lunas.", err)
	}
	return collect(rows, func(r pgx.Rows, v *CommissionInvoice) error {
		return r.Scan(&v.ID, &v.DocNumber, &v.CustomerName, &v.PaidDate, &v.BaseAmount)
	})
}

func compute(t *Target, invoices []CommissionInvoice) {
	base := dec("0")
	for _, v := range invoices {
		base = base.Add(dec(v.BaseAmount))
	}
	t.PaidBaseAmount = base.StringFixed(2)
	t.CommissionAmount = shared.RoundMoney(base.Mul(dec(t.CommissionPercent)).Shift(-2)).StringFixed(2)
	t.AchievementPercent = "0.00"
	if target := dec(t.TargetAmount); target.IsPositive() {
		t.AchievementPercent = base.Shift(2).DivRound(target, 2).StringFixed(2)
	}
}

const targetSelect = `SELECT t.id, t.branch_id, b.name, t.user_id, u.name, t.period_start::text, t.period_end::text,
	t.target_amount::text, t.commission_percent::text, t.version
	FROM crm_sales_target t JOIN branch b ON b.id = t.branch_id JOIN app_user u ON u.id = t.user_id`

func scanTarget(r pgx.Row, t *Target) error {
	return r.Scan(&t.ID, &t.BranchID, &t.BranchName, &t.UserID, &t.UserName, &t.PeriodStart, &t.PeriodEnd,
		&t.TargetAmount, &t.CommissionPercent, &t.Version)
}

// ListTargets mengembalikan target dengan komisi dari faktur lunas.
func (s *Service) ListTargets(ctx context.Context, actor *auth.Actor, branchID string) ([]Target, error) {
	if err := need(actor, "sales_orders:view"); err != nil {
		return nil, err
	}
	f, err := scope(actor, branchID, "t.branch_id", "")
	if err != nil {
		return nil, err
	}
	if !actor.HasAnyPermission("sales_orders:approve", "accounting:view") || ownerScoped(actor) {
		f.add("t.user_id = ?", actor.ID)
	} else if actor.RequiresOwnerScope("sales_orders:view") {
		f.addOwnerScope(actor, "t.branch_id", "t.user_id")
	}
	rows, err := s.pool.Query(ctx, targetSelect+` WHERE `+f.sql()+` ORDER BY t.period_start DESC, u.name`, f.args...)
	if err != nil {
		return nil, shared.Internal("Gagal membaca target.", err)
	}
	out, err := collect(rows, func(r pgx.Rows, t *Target) error { return scanTarget(r, t) })
	if err != nil {
		return nil, err
	}
	for i := range out {
		invoices, err := paidInvoices(ctx, s.pool, &out[i])
		if err != nil {
			return nil, err
		}
		compute(&out[i], invoices)
	}
	return out, nil
}

// TargetInvoices mengembalikan rincian faktur lunas satu target.
func (s *Service) TargetInvoices(ctx context.Context, actor *auth.Actor, id string) ([]CommissionInvoice, error) {
	if err := need(actor, "sales_orders:view"); err != nil {
		return nil, err
	}
	var t Target
	if err := scanTarget(s.pool.QueryRow(ctx, targetSelect+` WHERE t.id = $1`, id), &t); err != nil {
		return nil, loadErr(err, "Target")
	}
	if !actor.HasBranchFor("sales_orders:view", t.BranchID) || (!seesAllTargets(actor, t.BranchID) && t.UserID != actor.ID) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke target ini.")
	}
	return paidInvoices(ctx, s.pool, &t)
}

// SaveTarget membuat (id kosong) atau mengubah target. Periode satu sales tidak boleh tumpang tindih.
func (s *Service) SaveTarget(ctx context.Context, actor *auth.Actor, id string, in TargetInput, meta system.AuditMeta) (*Target, error) {
	if err := need(actor, "sales_orders:approve"); err != nil {
		return nil, err
	}
	start, err := optDate(in.PeriodStart, "Awal periode")
	if err != nil {
		return nil, err
	}
	end, err := optDate(in.PeriodEnd, "Akhir periode")
	if err != nil {
		return nil, err
	}
	if start == nil || end == nil || *end < *start {
		return nil, shared.BadRequest("Periode wajib diisi dan akhir tidak boleh sebelum awal.")
	}
	amount, err := money(in.TargetAmount, "Target")
	if err != nil {
		return nil, err
	}
	rate, err := percent(in.CommissionPercent, "Persen komisi")
	if err != nil {
		return nil, err
	}
	var out Target
	err = s.tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('crm_sales_target'))`); err != nil {
			return shared.Internal("Gagal mengunci target.", err)
		}
		var before *Target
		branch, userID := in.BranchID, in.UserID
		if id != "" {
			var t Target
			if err := scanTarget(tx.QueryRow(ctx, targetSelect+` WHERE t.id = $1 FOR UPDATE OF t`, id), &t); err != nil {
				return loadErr(err, "Target")
			}
			if err := versionOK(in.Version, t.Version); err != nil {
				return err
			}
			before, branch, userID = &t, t.BranchID, t.UserID
		}
		if !actor.HasBranch(branch) {
			return shared.Forbidden("Anda tidak memiliki akses ke cabang ini.")
		}
		if userID == "" {
			return shared.BadRequest("Sales wajib dipilih.")
		}
		if _, err := resolveOwner(ctx, tx, actor, userID, branch); err != nil {
			return err
		}
		var overlap bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM crm_sales_target WHERE id <> $1 AND user_id = $2 AND branch_id = $3
			AND period_start <= $5::date AND period_end >= $4::date)`, id, userID, branch, *start, *end).Scan(&overlap); err != nil {
			return shared.Internal("Gagal memeriksa periode.", err)
		}
		if overlap {
			return shared.Conflict("Periode tumpang tindih dengan target lain untuk sales ini.")
		}
		action, rowID := "crm_target_update", id
		if before == nil {
			action, rowID = "crm_target_create", shared.NewID("crt")
			_, err = tx.Exec(ctx, `INSERT INTO crm_sales_target (id, branch_id, user_id, period_start, period_end, target_amount,
				commission_percent, created_by) VALUES ($1,$2,$3,$4::date,$5::date,$6::numeric,$7::numeric,$8)`,
				rowID, branch, userID, *start, *end, amount.StringFixed(2), rate.StringFixed(4), actor.ID)
		} else {
			_, err = tx.Exec(ctx, `UPDATE crm_sales_target SET period_start=$2::date, period_end=$3::date, target_amount=$4::numeric,
				commission_percent=$5::numeric, version=version+1, updated_at=now() WHERE id=$1`,
				rowID, *start, *end, amount.StringFixed(2), rate.StringFixed(4))
		}
		if err != nil {
			return shared.Internal("Gagal menyimpan target.", err)
		}
		if err := scanTarget(tx.QueryRow(ctx, targetSelect+` WHERE t.id = $1`, rowID), &out); err != nil {
			return loadErr(err, "Target")
		}
		invoices, err := paidInvoices(ctx, tx, &out)
		if err != nil {
			return err
		}
		compute(&out, invoices)
		return audit(ctx, tx, actor, action, "crm_sales_target", rowID, branch, before, out, meta)
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}
