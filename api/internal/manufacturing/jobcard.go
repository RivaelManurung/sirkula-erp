package manufacturing

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// --- Job Card (MFG-11) ---

type JobCard struct {
	ID                  string    `json:"id"`
	DocNo               string    `json:"docNo"`
	BranchID            string    `json:"branchId"`
	WorkOrderID         string    `json:"workOrderId"`
	WorkOrderNo         string    `json:"workOrderNo"`
	OperationID         string    `json:"operationId"`
	Sequence            int       `json:"sequence"`
	WorkCenterID        string    `json:"workCenterId"`
	WorkCenterCode      string    `json:"workCenterCode"`
	OperationName       string    `json:"operationName"`
	EmployeeName        string    `json:"employeeName"`
	OperationQty        string    `json:"operationQty"`
	CompletedQty        string    `json:"completedQty"`
	ScrapQty            string    `json:"scrapQty"`
	PendingQty          string    `json:"pendingQty"`
	Hours               string    `json:"hours"`
	LaborRatePerHour    string    `json:"laborRatePerHour"`
	OverheadRatePerHour string    `json:"overheadRatePerHour"`
	LaborCost           string    `json:"laborCost"`
	OverheadCost        string    `json:"overheadCost"`
	PostingDate         string    `json:"postingDate"`
	Status              string    `json:"status"`
	Notes               string    `json:"notes"`
	JournalEntryID      *string   `json:"journalEntryId"`
	Version             int       `json:"version"`
	CreatedAt           time.Time `json:"createdAt"`
	UpdatedAt           time.Time `json:"updatedAt"`
}

type JobCardInput struct {
	WorkOrderID  string `json:"workOrderId"`
	OperationID  string `json:"operationId"`
	EmployeeName string `json:"employeeName"`
	Hours        string `json:"hours"`
	CompletedQty string `json:"completedQty"`
	ScrapQty     string `json:"scrapQty"`
	PendingQty   string `json:"pendingQty"`
	PostingDate  string `json:"postingDate"`
	Notes        string `json:"notes"`
}

type JobCardResult struct {
	JobCard   JobCard   `json:"data"`
	WorkOrder WorkOrder `json:"workOrder"`
}

func loadJobCardsByWO(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, woID string) ([]JobCard, error) {
	rows, err := q.Query(ctx, `
		SELECT jc.id, jc.doc_no, jc.branch_id, jc.work_order_id, COALESCE(wo.doc_no,''),
		       jc.operation_id, op.sequence, jc.work_center_id, wc.code, op.operation_name,
		       jc.employee_name, jc.operation_qty::text, jc.completed_qty::text, jc.scrap_qty::text,
		       jc.pending_qty::text, jc.hours::text, jc.labor_rate_per_hour::text, jc.overhead_rate_per_hour::text,
		       jc.labor_cost::text, jc.overhead_cost::text, jc.posting_date::text, jc.status,
		       jc.notes, jc.journal_entry_id, jc.version, jc.created_at, jc.updated_at
		FROM mfg_job_card jc
		JOIN mfg_work_order wo ON wo.id = jc.work_order_id
		JOIN mfg_wo_operation op ON op.id = jc.operation_id
		JOIN mfg_work_center wc ON wc.id = jc.work_center_id
		WHERE jc.work_order_id = $1
		ORDER BY jc.created_at ASC
	`, woID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []JobCard{}
	for rows.Next() {
		var jc JobCard
		if err := rows.Scan(
			&jc.ID, &jc.DocNo, &jc.BranchID, &jc.WorkOrderID, &jc.WorkOrderNo,
			&jc.OperationID, &jc.Sequence, &jc.WorkCenterID, &jc.WorkCenterCode, &jc.OperationName,
			&jc.EmployeeName, &jc.OperationQty, &jc.CompletedQty, &jc.ScrapQty,
			&jc.PendingQty, &jc.Hours, &jc.LaborRatePerHour, &jc.OverheadRatePerHour,
			&jc.LaborCost, &jc.OverheadCost, &jc.PostingDate, &jc.Status,
			&jc.Notes, &jc.JournalEntryID, &jc.Version, &jc.CreatedAt, &jc.UpdatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, jc)
	}
	return out, rows.Err()
}

func (s *Service) ListJobCards(ctx context.Context, actor *auth.Actor, branchID, woID, wcID, status string, limit, offset int) ([]JobCard, int, error) {
	if err := auth.Authorize(actor, "production:view", branchID); err != nil {
		return nil, 0, err
	}
	limit, offset = normalizePaging(limit, offset)
	where := []string{"1=1"}
	args := []any{}
	idx := 1
	if branchID != "" {
		where = append(where, "jc.branch_id = $"+itoa(idx))
		args = append(args, branchID)
		idx++
	} else {
		where = append(where, "jc.branch_id = ANY($"+itoa(idx)+")")
		args = append(args, actor.BranchIDs)
		idx++
	}
	if woID != "" {
		where = append(where, "jc.work_order_id = $"+itoa(idx))
		args = append(args, woID)
		idx++
	}
	if wcID != "" {
		where = append(where, "jc.work_center_id = $"+itoa(idx))
		args = append(args, wcID)
		idx++
	}
	if status != "" {
		where = append(where, "jc.status = $"+itoa(idx))
		args = append(args, status)
		idx++
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM mfg_job_card jc WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := s.pool.Query(ctx, `
		SELECT jc.id, jc.doc_no, jc.branch_id, jc.work_order_id, COALESCE(wo.doc_no,''),
		       jc.operation_id, op.sequence, jc.work_center_id, wc.code, op.operation_name,
		       jc.employee_name, jc.operation_qty::text, jc.completed_qty::text, jc.scrap_qty::text,
		       jc.pending_qty::text, jc.hours::text, jc.labor_rate_per_hour::text, jc.overhead_rate_per_hour::text,
		       jc.labor_cost::text, jc.overhead_cost::text, jc.posting_date::text, jc.status,
		       jc.notes, jc.journal_entry_id, jc.version, jc.created_at, jc.updated_at
		FROM mfg_job_card jc
		JOIN mfg_work_order wo ON wo.id = jc.work_order_id
		JOIN mfg_wo_operation op ON op.id = jc.operation_id
		JOIN mfg_work_center wc ON wc.id = jc.work_center_id
		WHERE `+cond+` ORDER BY jc.created_at DESC LIMIT $`+itoa(idx)+` OFFSET $`+itoa(idx+1), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []JobCard{}
	for rows.Next() {
		var jc JobCard
		if err := rows.Scan(
			&jc.ID, &jc.DocNo, &jc.BranchID, &jc.WorkOrderID, &jc.WorkOrderNo,
			&jc.OperationID, &jc.Sequence, &jc.WorkCenterID, &jc.WorkCenterCode, &jc.OperationName,
			&jc.EmployeeName, &jc.OperationQty, &jc.CompletedQty, &jc.ScrapQty,
			&jc.PendingQty, &jc.Hours, &jc.LaborRatePerHour, &jc.OverheadRatePerHour,
			&jc.LaborCost, &jc.OverheadCost, &jc.PostingDate, &jc.Status,
			&jc.Notes, &jc.JournalEntryID, &jc.Version, &jc.CreatedAt, &jc.UpdatedAt,
		); err != nil {
			return nil, 0, err
		}
		out = append(out, jc)
	}
	return out, total, rows.Err()
}

func (s *Service) GetJobCard(ctx context.Context, actor *auth.Actor, id string) (*JobCard, error) {
	var jc JobCard
	err := s.pool.QueryRow(ctx, `
		SELECT jc.id, jc.doc_no, jc.branch_id, jc.work_order_id, COALESCE(wo.doc_no,''),
		       jc.operation_id, op.sequence, jc.work_center_id, wc.code, op.operation_name,
		       jc.employee_name, jc.operation_qty::text, jc.completed_qty::text, jc.scrap_qty::text,
		       jc.pending_qty::text, jc.hours::text, jc.labor_rate_per_hour::text, jc.overhead_rate_per_hour::text,
		       jc.labor_cost::text, jc.overhead_cost::text, jc.posting_date::text, jc.status,
		       jc.notes, jc.journal_entry_id, jc.version, jc.created_at, jc.updated_at
		FROM mfg_job_card jc
		JOIN mfg_work_order wo ON wo.id = jc.work_order_id
		JOIN mfg_wo_operation op ON op.id = jc.operation_id
		JOIN mfg_work_center wc ON wc.id = jc.work_center_id
		WHERE jc.id = $1
	`, id).Scan(
		&jc.ID, &jc.DocNo, &jc.BranchID, &jc.WorkOrderID, &jc.WorkOrderNo,
		&jc.OperationID, &jc.Sequence, &jc.WorkCenterID, &jc.WorkCenterCode, &jc.OperationName,
		&jc.EmployeeName, &jc.OperationQty, &jc.CompletedQty, &jc.ScrapQty,
		&jc.PendingQty, &jc.Hours, &jc.LaborRatePerHour, &jc.OverheadRatePerHour,
		&jc.LaborCost, &jc.OverheadCost, &jc.PostingDate, &jc.Status,
		&jc.Notes, &jc.JournalEntryID, &jc.Version, &jc.CreatedAt, &jc.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Job card tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "production:view", jc.BranchID); err != nil {
		return nil, err
	}
	return &jc, nil
}

func (s *Service) CreateJobCard(ctx context.Context, actor *auth.Actor, in JobCardInput, idempotencyKey string, meta system.AuditMeta) (*JobCardResult, error) {
	hours, err := parseNonNegDec(in.Hours, "hours")
	if err != nil {
		return nil, err
	}
	compQty, err := parseNonNegDec(in.CompletedQty, "completedQty")
	if err != nil {
		return nil, err
	}
	scrapQty, err := parseNonNegDec(in.ScrapQty, "scrapQty")
	if err != nil {
		return nil, err
	}
	pendQty, err := parseNonNegDec(in.PendingQty, "pendingQty")
	if err != nil {
		return nil, err
	}

	// D-13: minimal satu nilai > 0 dan jam <= 24 per kartu kerja.
	if !hours.IsPositive() && !compQty.IsPositive() && !scrapQty.IsPositive() && !pendQty.IsPositive() {
		return nil, shared.BadRequest("Isi minimal satu nilai lebih dari 0 (jam, jumlah selesai, scrap, atau tertunda).")
	}
	if hours.GreaterThan(decimal.NewFromInt(24)) {
		return nil, shared.BadRequest("Jam kerja per kartu kerja tidak boleh melebihi 24 jam.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var woBranch, woStatus, woPlannedStr string
	var woDocNo *string
	err = tx.QueryRow(ctx, `SELECT branch_id, status, planned_qty::text, doc_no FROM mfg_work_order WHERE id = $1 FOR UPDATE`, in.WorkOrderID).
		Scan(&woBranch, &woStatus, &woPlannedStr, &woDocNo)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Work order tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "production:post", woBranch); err != nil {
		return nil, err
	}
	reqHash := hashRequest("job_card", in.WorkOrderID, in.OperationID, in.Hours, in.CompletedQty, in.ScrapQty, in.PendingQty)
	if cached, claimed, err := ClaimIdempotencyTx(ctx, tx, idempotencyKey, "job_card_create", actor.ID, reqHash); err != nil {
		return nil, err
	} else if !claimed && cached != nil {
		var res JobCardResult
		if err := json.Unmarshal(cached, &res); err == nil {
			return &res, nil
		}
	}
	if woStatus != "released" && woStatus != "in_progress" && woStatus != "partial" && woStatus != "completed" {
		return nil, shared.Conflict("Job card hanya bisa dicatat untuk work order yang sudah dirilis.")
	}

	var opSeq int
	var wcID, opName, lrStr, orStr, prevCompStr, prevScrapStr, prevPendStr string
	err = tx.QueryRow(ctx, `
		SELECT sequence, work_center_id, operation_name, labor_rate_per_hour::text, overhead_rate_per_hour::text,
		       completed_qty::text, scrap_qty::text, pending_qty::text
		FROM mfg_wo_operation WHERE id = $1 AND work_order_id = $2 FOR UPDATE
	`, in.OperationID, in.WorkOrderID).Scan(&opSeq, &wcID, &opName, &lrStr, &orStr, &prevCompStr, &prevScrapStr, &prevPendStr)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Operasi work order tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}

	opQty, _ := decimal.NewFromString(woPlannedStr)
	prevComp, _ := decimal.NewFromString(prevCompStr)
	prevScrap, _ := decimal.NewFromString(prevScrapStr)
	_ = prevPendStr
	// D-09: qty tertunda bukan konsumsi permanen; batasi selesai + scrap kumulatif saja.
	newTotal := prevComp.Add(prevScrap).Add(compQty).Add(scrapQty)
	if newTotal.GreaterThan(opQty) {
		return nil, shared.BadRequest("Total jumlah selesai + scrap tidak boleh melebihi jumlah operasi.")
	}

	laborRate, _ := decimal.NewFromString(lrStr)
	overheadRate, _ := decimal.NewFromString(orStr)
	laborCost := hours.Mul(laborRate).Round(2)
	overheadCost := hours.Mul(overheadRate).Round(2)
	totalCost := laborCost.Add(overheadCost).Round(2)

	pDate := defaultDate(in.PostingDate)
	docNo, err := accounting.NextDocNumberTx(ctx, tx, "JC", woBranch, pDate, "JC")
	if err != nil {
		return nil, err
	}
	jcID := shared.NewID("jc")

	var jeIDPtr *string
	if totalCost.IsPositive() {
		wipAccID, err := ResolveProdAccountTx(ctx, tx, "wip_account")
		if err != nil {
			return nil, err
		}
		labAccID, err := ResolveProdAccountTx(ctx, tx, "labor_applied_account")
		if err != nil {
			return nil, err
		}
		ovhAccID, err := ResolveProdAccountTx(ctx, tx, "overhead_applied_account")
		if err != nil {
			return nil, err
		}
		lines := []accounting.JournalLineInput{
			{AccountID: wipAccID, BranchID: woBranch, Debit: totalCost, Credit: decimal.Zero, Memo: "WIP Job Card " + docNo},
		}
		if laborCost.IsPositive() {
			lines = append(lines, accounting.JournalLineInput{AccountID: labAccID, BranchID: woBranch, Debit: decimal.Zero, Credit: laborCost, Memo: "Upah dibebankan " + docNo})
		}
		if overheadCost.IsPositive() {
			lines = append(lines, accounting.JournalLineInput{AccountID: ovhAccID, BranchID: woBranch, Debit: decimal.Zero, Credit: overheadCost, Memo: "Overhead dibebankan " + docNo})
		}
		jid, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
			DocType:       "JC",
			DefaultPrefix: "JC",
			BranchID:      woBranch,
			PostingDate:   pDate,
			SourceType:    "mfg_job_card",
			SourceID:      jcID,
			Purpose:       "post",
			Memo:          "Biaya job card " + docNo,
			Lines:         lines,
		}, meta)
		if err != nil {
			return nil, err
		}
		jeIDPtr = &jid
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO mfg_job_card (
			id, doc_no, branch_id, work_order_id, operation_id, work_center_id,
			employee_name, operation_qty, completed_qty, scrap_qty, pending_qty,
			hours, labor_rate_per_hour, overhead_rate_per_hour, labor_cost, overhead_cost,
			journal_entry_id, posting_date, status, notes, created_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,'completed',$19,$20)
	`, jcID, docNo, woBranch, in.WorkOrderID, in.OperationID, wcID,
		strings.TrimSpace(in.EmployeeName), fmtQty(opQty), fmtQty(compQty), fmtQty(scrapQty), fmtQty(pendQty),
		fmtQty(hours), fmtMoney(laborRate), fmtMoney(overheadRate), fmtMoney(laborCost), fmtMoney(overheadCost),
		jeIDPtr, pDate, strings.TrimSpace(in.Notes), actor.ID); err != nil {
		return nil, err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE mfg_wo_operation
		SET actual_hours = actual_hours + $2,
		    completed_qty = completed_qty + $3,
		    scrap_qty = scrap_qty + $4,
		    pending_qty = pending_qty + $5
		WHERE id = $1
	`, in.OperationID, fmtQty(hours), fmtQty(compQty), fmtQty(scrapQty), fmtQty(pendQty)); err != nil {
		return nil, err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE mfg_work_order
		SET actual_labor_cost = actual_labor_cost + $2,
		    actual_overhead_cost = actual_overhead_cost + $3,
		    actual_total_cost = actual_total_cost + $4,
		    wip_balance = wip_balance + $4,
		    status = CASE WHEN status = 'released' THEN 'in_progress' ELSE status END,
		    version = version + 1, updated_at = now()
		WHERE id = $1
	`, in.WorkOrderID, fmtMoney(laborCost), fmtMoney(overheadCost), fmtMoney(totalCost)); err != nil {
		return nil, err
	}

	var wcCode string
	_ = tx.QueryRow(ctx, `SELECT code FROM mfg_work_center WHERE id = $1`, wcID).Scan(&wcCode)
	woNo := ""
	if woDocNo != nil {
		woNo = *woDocNo
	}
	jc := JobCard{
		ID: jcID, DocNo: docNo, BranchID: woBranch, WorkOrderID: in.WorkOrderID, WorkOrderNo: woNo,
		OperationID: in.OperationID, Sequence: opSeq, WorkCenterID: wcID, WorkCenterCode: wcCode,
		OperationName: opName, EmployeeName: strings.TrimSpace(in.EmployeeName),
		OperationQty: fmtQty(opQty), CompletedQty: fmtQty(compQty), ScrapQty: fmtQty(scrapQty),
		PendingQty: fmtQty(pendQty), Hours: fmtQty(hours), LaborRatePerHour: fmtMoney(laborRate),
		OverheadRatePerHour: fmtMoney(overheadRate), LaborCost: fmtMoney(laborCost),
		OverheadCost: fmtMoney(overheadCost), PostingDate: pDate, Status: "completed",
		Notes: strings.TrimSpace(in.Notes), JournalEntryID: jeIDPtr, Version: 1,
	}
	wo, err := scanWOHeader(tx.QueryRow(ctx, `SELECT `+woSelectCols+` FROM mfg_work_order w JOIN item i ON i.id = w.item_id WHERE w.id = $1`, in.WorkOrderID))
	if err != nil {
		return nil, err
	}
	if err := loadWODetailsTx(ctx, tx, &wo); err != nil {
		return nil, err
	}
	res := &JobCardResult{JobCard: jc, WorkOrder: wo}
	if err := CompleteIdempotencyTx(ctx, tx, idempotencyKey, 201, res); err != nil {
		return nil, err
	}
	if err := auditTx(ctx, tx, actor.ID, actor.Email, woBranch, "create", "mfg_job_card", jcID, nil, jc, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return res, nil
}

func (s *Service) CancelJobCard(ctx context.Context, actor *auth.Actor, id, reason, idempotencyKey string, meta system.AuditMeta) (*JobCard, error) {
	if strings.TrimSpace(reason) == "" {
		return nil, shared.BadRequest("Alasan pembatalan wajib diisi.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var jc JobCard
	err = tx.QueryRow(ctx, `
		SELECT id, doc_no, branch_id, work_order_id, operation_id, work_center_id,
		       completed_qty::text, scrap_qty::text, pending_qty::text, hours::text,
		       labor_cost::text, overhead_cost::text, journal_entry_id, posting_date::text, status
		FROM mfg_job_card WHERE id = $1 FOR UPDATE
	`, id).Scan(&jc.ID, &jc.DocNo, &jc.BranchID, &jc.WorkOrderID, &jc.OperationID, &jc.WorkCenterID,
		&jc.CompletedQty, &jc.ScrapQty, &jc.PendingQty, &jc.Hours,
		&jc.LaborCost, &jc.OverheadCost, &jc.JournalEntryID, &jc.PostingDate, &jc.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Job card tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(actor, "production:cancel", jc.BranchID); err != nil {
		return nil, err
	}
	if jc.Status == "cancelled" {
		return nil, shared.Conflict("Job card sudah dibatalkan.")
	}
	if err := lockOpenWorkOrderTx(ctx, tx, jc.WorkOrderID); err != nil {
		return nil, err
	}
	laborCost, _ := decimal.NewFromString(jc.LaborCost)
	overheadCost, _ := decimal.NewFromString(jc.OverheadCost)
	totalCost := laborCost.Add(overheadCost).Round(2)
	hours, _ := decimal.NewFromString(jc.Hours)
	compQty, _ := decimal.NewFromString(jc.CompletedQty)
	scrapQty, _ := decimal.NewFromString(jc.ScrapQty)
	pendQty, _ := decimal.NewFromString(jc.PendingQty)

	var revJEID *string
	if totalCost.IsPositive() {
		wipAccID, err := ResolveProdAccountTx(ctx, tx, "wip_account")
		if err != nil {
			return nil, err
		}
		labAccID, err := ResolveProdAccountTx(ctx, tx, "labor_applied_account")
		if err != nil {
			return nil, err
		}
		ovhAccID, err := ResolveProdAccountTx(ctx, tx, "overhead_applied_account")
		if err != nil {
			return nil, err
		}
		lines := []accounting.JournalLineInput{
			{AccountID: wipAccID, BranchID: jc.BranchID, Debit: decimal.Zero, Credit: totalCost, Memo: "Balik WIP " + jc.DocNo},
		}
		if laborCost.IsPositive() {
			lines = append(lines, accounting.JournalLineInput{AccountID: labAccID, BranchID: jc.BranchID, Debit: laborCost, Credit: decimal.Zero, Memo: "Balik upah " + jc.DocNo})
		}
		if overheadCost.IsPositive() {
			lines = append(lines, accounting.JournalLineInput{AccountID: ovhAccID, BranchID: jc.BranchID, Debit: overheadCost, Credit: decimal.Zero, Memo: "Balik overhead " + jc.DocNo})
		}
		reversesID := ""
		if jc.JournalEntryID != nil {
			reversesID = *jc.JournalEntryID
		}
		jid, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
			DocType:       "JC",
			DefaultPrefix: "JC",
			BranchID:      jc.BranchID,
			PostingDate:   defaultDate(""),
			SourceType:    "mfg_job_card_cancel",
			SourceID:      jc.ID,
			Purpose:       "reverse",
			ReversesID:    reversesID,
			Memo:          "Batal job card " + jc.DocNo + ": " + reason,
			Lines:         lines,
		}, meta)
		if err != nil {
			return nil, err
		}
		revJEID = &jid
	}

	if _, err := tx.Exec(ctx, `UPDATE mfg_job_card SET status = 'cancelled', cancel_reason = $2, cancelled_at = now(), reversal_journal_entry_id = $3, version = version + 1, updated_at = now() WHERE id = $1`, jc.ID, reason, revJEID); err != nil {
		return nil, err
	}
	_, _ = tx.Exec(ctx, `
		UPDATE mfg_wo_operation
		SET actual_hours = GREATEST(actual_hours - $2, 0),
		    completed_qty = GREATEST(completed_qty - $3, 0),
		    scrap_qty = GREATEST(scrap_qty - $4, 0),
		    pending_qty = GREATEST(pending_qty - $5, 0)
		WHERE id = $1
	`, jc.OperationID, fmtQty(hours), fmtQty(compQty), fmtQty(scrapQty), fmtQty(pendQty))
	_, _ = tx.Exec(ctx, `
		UPDATE mfg_work_order
		SET actual_labor_cost = actual_labor_cost - $2,
		    actual_overhead_cost = actual_overhead_cost - $3,
		    actual_total_cost = actual_total_cost - $4,
		    wip_balance = wip_balance - $4,
		    version = version + 1, updated_at = now()
		WHERE id = $1
	`, jc.WorkOrderID, fmtMoney(laborCost), fmtMoney(overheadCost), fmtMoney(totalCost))
	if err := auditTx(ctx, tx, actor.ID, actor.Email, jc.BranchID, "cancel", "mfg_job_card", jc.ID, jc, map[string]any{"status": "cancelled", "reason": reason}, reason, meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.GetJobCard(ctx, actor, id)
}

// --- WIP Summary (MFG-05) ---

type WIPSummaryRow struct {
	WorkOrderID       string `json:"workOrderId"`
	DocNo             string `json:"docNo"`
	ItemSKU           string `json:"itemSku"`
	Status            string `json:"status"`
	ActualTotalCost   string `json:"actualTotalCost"`
	FinishedGoodsCost string `json:"finishedGoodsCost"`
	WipBalance        string `json:"wipBalance"`
}

type WIPSummary struct {
	OpenWorkOrders     []WIPSummaryRow `json:"openWorkOrders"`
	TotalWipWorkOrders string          `json:"totalWipWorkOrders"`
	WipAccountBalance  string          `json:"wipAccountBalance"`
	Balanced           bool            `json:"balanced"`
}

func (s *Service) GetWIPSummary(ctx context.Context, actor *auth.Actor, branchID string) (*WIPSummary, error) {
	if err := auth.Authorize(actor, "production:view", branchID); err != nil {
		return nil, err
	}
	where := "w.status IN ('released', 'in_progress', 'partial', 'completed')"
	args := []any{}
	if branchID != "" {
		where += " AND w.branch_id = $1"
		args = append(args, branchID)
	} else {
		where += " AND w.branch_id = ANY($1)"
		args = append(args, actor.BranchIDs)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT w.id, COALESCE(w.doc_no,''), i.sku, w.status,
		       w.actual_total_cost::text, w.finished_goods_cost::text, w.wip_balance::text
		FROM mfg_work_order w JOIN item i ON i.id = w.item_id
		WHERE `+where+` ORDER BY w.created_at ASC
	`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []WIPSummaryRow{}
	totalWO := decimal.Zero
	for rows.Next() {
		var r WIPSummaryRow
		if err := rows.Scan(&r.WorkOrderID, &r.DocNo, &r.ItemSKU, &r.Status, &r.ActualTotalCost, &r.FinishedGoodsCost, &r.WipBalance); err != nil {
			return nil, err
		}
		wb, _ := decimal.NewFromString(r.WipBalance)
		totalWO = totalWO.Add(wb)
		list = append(list, r)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	wipAccID, err := ResolveProdAccountTx(ctx, tx, "wip_account")
	if err != nil {
		return nil, err
	}
	var wipAccBal decimal.Decimal
	q := `SELECT COALESCE(SUM(debit - credit), 0) FROM journal_line WHERE account_id = $1`
	if branchID != "" {
		_ = tx.QueryRow(ctx, q+` AND branch_id = $2`, wipAccID, branchID).Scan(&wipAccBal)
	} else {
		_ = tx.QueryRow(ctx, q+` AND branch_id = ANY($2)`, wipAccID, actor.BranchIDs).Scan(&wipAccBal)
	}
	return &WIPSummary{
		OpenWorkOrders:     list,
		TotalWipWorkOrders: fmtMoney(totalWO),
		WipAccountBalance:  fmtMoney(wipAccBal),
		Balanced:           totalWO.Equal(wipAccBal),
	}, nil
}

// --- Batch Traceability (AC-F8-08) ---

type TraceBatchInfo struct {
	ID            string `json:"id"`
	ItemID        string `json:"itemId"`
	ItemSKU       string `json:"itemSku"`
	BatchNo       string `json:"batchNo"`
	QualityStatus string `json:"qualityStatus"`
}

type TraceLink struct {
	WorkOrderID  string `json:"workOrderId"`
	WorkOrderNo  string `json:"workOrderNo"`
	ItemID       string `json:"itemId"`
	ItemSKU      string `json:"itemSku"`
	BatchID      string `json:"batchId"`
	BatchNo      string `json:"batchNo"`
	Qty          string `json:"qty"`
	AllocatedQty string `json:"allocatedQty"`
}

type TraceSubcontractMovement struct {
	ID                 string `json:"id"`
	SubcontractOrderID string `json:"subcontractOrderId"`
	MovementType       string `json:"movementType"`
	PostingDate        string `json:"postingDate"`
	ItemID             string `json:"itemId"`
	Qty                string `json:"qty"`
	BaseQty            string `json:"baseQty"`
	BatchNo            string `json:"batchNo,omitempty"`
	Reason             string `json:"reason,omitempty"`
}

type TraceabilityResult struct {
	Batch                TraceBatchInfo             `json:"batch"`
	Inputs               []TraceLink                `json:"inputs"`
	Outputs              []TraceLink                `json:"outputs"`
	SubcontractMovements []TraceSubcontractMovement `json:"subcontractMovements,omitempty"`
}

func (s *Service) TraceBatch(ctx context.Context, actor *auth.Actor, batchID, batchNo, itemID string) (*TraceabilityResult, error) {
	if err := auth.Authorize(actor, "production:view", ""); err != nil {
		if err2 := auth.Authorize(actor, "inventory:view", ""); err2 != nil {
			return nil, err
		}
	}
	var b TraceBatchInfo
	var err error
	if batchID != "" {
		err = s.pool.QueryRow(ctx, `
			SELECT b.id, b.item_id, i.sku, b.batch_no, b.quality_status
			FROM batch b JOIN item i ON i.id = b.item_id WHERE b.id = $1
		`, batchID).Scan(&b.ID, &b.ItemID, &b.ItemSKU, &b.BatchNo, &b.QualityStatus)
	} else if batchNo != "" {
		if itemID != "" {
			err = s.pool.QueryRow(ctx, `
				SELECT b.id, b.item_id, i.sku, b.batch_no, b.quality_status
				FROM batch b JOIN item i ON i.id = b.item_id WHERE b.batch_no = $1 AND b.item_id = $2
			`, batchNo, itemID).Scan(&b.ID, &b.ItemID, &b.ItemSKU, &b.BatchNo, &b.QualityStatus)
		} else {
			err = s.pool.QueryRow(ctx, `
				SELECT b.id, b.item_id, i.sku, b.batch_no, b.quality_status
				FROM batch b JOIN item i ON i.id = b.item_id WHERE b.batch_no = $1 ORDER BY b.created_at DESC LIMIT 1
			`, batchNo).Scan(&b.ID, &b.ItemID, &b.ItemSKU, &b.BatchNo, &b.QualityStatus)
		}
	} else {
		return nil, shared.BadRequest("Batch atau nomor batch wajib diisi.")
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Batch tidak ditemukan.")
	}
	if err != nil {
		return nil, err
	}

	// Backward: inputs consumed to produce this output batch
	inRows, err := s.pool.Query(ctx, `
		SELECT DISTINCT l.work_order_id, COALESCE(w.doc_no,''), l.input_item_id, i.sku, l.input_batch_id, ib.batch_no, l.qty::text
		FROM mfg_batch_link l
		JOIN mfg_work_order w ON w.id = l.work_order_id
		JOIN item i ON i.id = l.input_item_id
		JOIN batch ib ON ib.id = l.input_batch_id
		WHERE l.output_batch_id = $1 AND l.active = true AND w.branch_id = ANY($2)
	`, b.ID, actor.BranchIDs)
	if err != nil {
		return nil, err
	}
	inputs := []TraceLink{}
	for inRows.Next() {
		var tl TraceLink
		if err := inRows.Scan(&tl.WorkOrderID, &tl.WorkOrderNo, &tl.ItemID, &tl.ItemSKU, &tl.BatchID, &tl.BatchNo, &tl.Qty); err != nil {
			inRows.Close()
			return nil, err
		}
		tl.AllocatedQty = tl.Qty
		inputs = append(inputs, tl)
	}
	inRows.Close()

	// Forward: output batches produced using this input batch
	outRows, err := s.pool.Query(ctx, `
		SELECT DISTINCT l.work_order_id, COALESCE(w.doc_no,''), l.output_item_id, i.sku, l.output_batch_id, ob.batch_no, l.qty::text
		FROM mfg_batch_link l
		JOIN mfg_work_order w ON w.id = l.work_order_id
		JOIN item i ON i.id = l.output_item_id
		JOIN batch ob ON ob.id = l.output_batch_id
		WHERE l.input_batch_id = $1 AND l.output_batch_id IS NOT NULL AND l.active = true AND w.branch_id = ANY($2)
	`, b.ID, actor.BranchIDs)
	if err != nil {
		return nil, err
	}
	outputs := []TraceLink{}
	for outRows.Next() {
		var tl TraceLink
		if err := outRows.Scan(&tl.WorkOrderID, &tl.WorkOrderNo, &tl.ItemID, &tl.ItemSKU, &tl.BatchID, &tl.BatchNo, &tl.Qty); err != nil {
			outRows.Close()
			return nil, err
		}
		tl.AllocatedQty = tl.Qty
		outputs = append(outputs, tl)
	}
	outRows.Close()

	// D-20: Tautan pergerakan subkontrak berdasarkan batch_no & item_id
	subMovs := []TraceSubcontractMovement{}
	if b.BatchNo != "" {
		mRows, err := s.pool.Query(ctx, `
			SELECT id, subcontract_order_id, movement_type, posting_date::text, item_id, qty::text, base_qty::text, COALESCE(batch_no, ''), reason
			FROM mfg_subcontract_movement
			WHERE item_id = $1 AND batch_no = $2 AND branch_id = ANY($3)
			ORDER BY created_at ASC
		`, b.ItemID, b.BatchNo, actor.BranchIDs)
		if err == nil {
			for mRows.Next() {
				var sm TraceSubcontractMovement
				if serr := mRows.Scan(&sm.ID, &sm.SubcontractOrderID, &sm.MovementType, &sm.PostingDate, &sm.ItemID, &sm.Qty, &sm.BaseQty, &sm.BatchNo, &sm.Reason); serr == nil {
					subMovs = append(subMovs, sm)
				}
			}
			mRows.Close()
		}
	}

	return &TraceabilityResult{
		Batch:                b,
		Inputs:               inputs,
		Outputs:              outputs,
		SubcontractMovements: subMovs,
	}, nil
}
