package collections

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

// OverdueInvoice represents a posted sales invoice past its due date with
// outstanding receivable balance and latest collection reminder / promise (SAL-19).
type OverdueInvoice struct {
	ID                    string     `json:"id"`
	DocNumber             string     `json:"docNumber"`
	BranchID              string     `json:"branchId"`
	BranchName            string     `json:"branchName"`
	CustomerID            string     `json:"customerId"`
	CustomerName          string     `json:"customerName"`
	DocDate               string     `json:"docDate"`
	DueDate               string     `json:"dueDate"`
	DaysOverdue           int        `json:"daysOverdue"`
	GrandTotal            string     `json:"grandTotal"`
	PaidAmount            string     `json:"paidAmount"`
	OutstandingAmount     string     `json:"outstandingAmount"`
	LatestReminderID      *string    `json:"latestReminderId"`
	LatestReminderStage   *int       `json:"latestReminderStage"`
	LatestReminderChannel *string    `json:"latestReminderChannel"`
	LatestReminderAt      *time.Time `json:"latestReminderAt"`
	LatestPromiseID       *string    `json:"latestPromiseId"`
	LatestPromiseDate     *string    `json:"latestPromiseDate"`
	LatestPromiseAmount   *string    `json:"latestPromiseAmount"`
	LatestPromiseStatus   *string    `json:"latestPromiseStatus"`
}

// CollectionReminder represents a logged AR collection reminder (SAL-19).
type CollectionReminder struct {
	ID            string    `json:"id"`
	BranchID      string    `json:"branchId"`
	InvoiceID     string    `json:"invoiceId"`
	InvoiceNumber string    `json:"invoiceNumber"`
	CustomerID    string    `json:"customerId"`
	CustomerName  string    `json:"customerName"`
	Stage         int       `json:"stage"`
	Channel       string    `json:"channel"`
	Notes         *string   `json:"notes"`
	SentAt        time.Time `json:"sentAt"`
	CreatedBy     string    `json:"createdBy"`
}

// CreateReminderInput is the payload for logging a collection reminder.
type CreateReminderInput struct {
	BranchID   string `json:"branchId"`
	InvoiceID  string `json:"invoiceId"`
	CustomerID string `json:"customerId"`
	Stage      int    `json:"stage"`
	Channel    string `json:"channel"`
	Notes      string `json:"notes"`
}

// PaymentPromise represents a customer payment promise against a sales invoice (SAL-19).
type PaymentPromise struct {
	ID             string    `json:"id"`
	BranchID       string    `json:"branchId"`
	InvoiceID      string    `json:"invoiceId"`
	InvoiceNumber  string    `json:"invoiceNumber"`
	CustomerID     string    `json:"customerId"`
	CustomerName   string    `json:"customerName"`
	PromisedDate   string    `json:"promisedDate"`
	PromisedAmount string    `json:"promisedAmount"`
	Status         string    `json:"status"`
	Notes          *string   `json:"notes"`
	CreatedBy      string    `json:"createdBy"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// CreatePromiseInput is the payload for creating a payment promise.
type CreatePromiseInput struct {
	BranchID       string `json:"branchId"`
	InvoiceID      string `json:"invoiceId"`
	CustomerID     string `json:"customerId"`
	PromisedDate   string `json:"promisedDate"`
	PromisedAmount string `json:"promisedAmount"`
	Notes          string `json:"notes"`
}

// UpdatePromiseInput is the payload for updating an existing payment promise.
type UpdatePromiseInput struct {
	PromisedDate   *string `json:"promisedDate"`
	PromisedAmount *string `json:"promisedAmount"`
	Status         *string `json:"status"`
	Notes          *string `json:"notes"`
}

// ListOverdueInvoices lists posted sales invoices past due_date with positive
// outstanding balance, filtered by branch access, optional customerID, and minDays.
func (s *Service) ListOverdueInvoices(ctx context.Context, actor *auth.Actor, branchID, customerID string, minDays int) ([]OverdueInvoice, error) {
	branchIDs, err := s.resolveBranchScope(ctx, actor, branchID)
	if err != nil {
		return nil, err
	}
	if len(branchIDs) == 0 {
		return []OverdueInvoice{}, nil
	}
	if minDays < 0 {
		minDays = 0
	}
	customerID = strings.TrimSpace(customerID)

	rows, err := s.pool.Query(ctx, `
		SELECT
			si.id,
			COALESCE(si.doc_number, ''),
			si.branch_id,
			COALESCE(b.name, ''),
			si.customer_id,
			COALESCE(p.name, ''),
			si.doc_date::text,
			si.due_date::text,
			(`+shared.TodaySQL+` - si.due_date)::int AS days_overdue,
			si.grand_total::text,
			COALESCE((
				SELECT SUM(o.amount)
				FROM open_item_entry o
				WHERE o.kind = 'receivable'
				  AND o.target_type = 'sales_invoice'
				  AND o.target_id = si.id
			), 0)::text AS outstanding_amount,
			rem.id,
			rem.stage,
			rem.channel,
			rem.sent_at,
			prm.id,
			prm.promised_date::text,
			prm.promised_amount::text,
			prm.status
		FROM sales_invoice si
		LEFT JOIN branch b ON b.id = si.branch_id
		LEFT JOIN party p ON p.id = si.customer_id
		LEFT JOIN LATERAL (
			SELECT r.id, r.stage, r.channel, r.sent_at
			FROM ar_collection_reminder r
			WHERE r.invoice_id = si.id
			ORDER BY r.sent_at DESC, r.id DESC
			LIMIT 1
		) rem ON true
		LEFT JOIN LATERAL (
			SELECT pr.id, pr.promised_date, pr.promised_amount, pr.status
			FROM ar_payment_promise pr
			WHERE pr.invoice_id = si.id AND pr.status = 'open'
			ORDER BY pr.promised_date DESC, pr.created_at DESC
			LIMIT 1
		) prm ON true
		WHERE si.status = 'posted'
		  AND si.due_date IS NOT NULL
		  AND si.due_date < `+shared.TodaySQL+`
		  AND si.branch_id = ANY($1)
		  AND ($2 = '' OR si.customer_id = $2)
		  AND (`+shared.TodaySQL+` - si.due_date)::int >= $3
		ORDER BY days_overdue DESC, si.due_date ASC, si.doc_number ASC
	`, branchIDs, customerID, minDays)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar faktur jatuh tempo.", err)
	}
	defer rows.Close()

	result := []OverdueInvoice{}
	for rows.Next() {
		var item OverdueInvoice
		var grandStr, outStr string
		if err := rows.Scan(
			&item.ID, &item.DocNumber, &item.BranchID, &item.BranchName,
			&item.CustomerID, &item.CustomerName, &item.DocDate, &item.DueDate,
			&item.DaysOverdue, &grandStr, &outStr,
			&item.LatestReminderID, &item.LatestReminderStage, &item.LatestReminderChannel, &item.LatestReminderAt,
			&item.LatestPromiseID, &item.LatestPromiseDate, &item.LatestPromiseAmount, &item.LatestPromiseStatus,
		); err != nil {
			return nil, shared.Internal("Gagal memindai faktur jatuh tempo.", err)
		}

		grandDec, err := decimal.NewFromString(grandStr)
		if err != nil {
			return nil, shared.Internal("Nilai total faktur tidak valid.", err)
		}
		outDec, err := decimal.NewFromString(outStr)
		if err != nil {
			return nil, shared.Internal("Nilai saldo piutang tidak valid.", err)
		}
		if !outDec.IsPositive() {
			continue
		}
		paidDec := grandDec.Sub(outDec)
		if paidDec.IsNegative() {
			paidDec = decimal.Zero
		}
		item.GrandTotal = shared.FormatMoney(grandDec)
		item.OutstandingAmount = shared.FormatMoney(outDec)
		item.PaidAmount = shared.FormatMoney(paidDec)

		if item.LatestPromiseAmount != nil {
			if pd, perr := decimal.NewFromString(*item.LatestPromiseAmount); perr == nil {
				s := shared.FormatMoney(pd)
				item.LatestPromiseAmount = &s
			}
		}

		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca daftar faktur jatuh tempo.", err)
	}
	return result, nil
}

// ListReminders returns collection reminders scoped to the actor's branches.
func (s *Service) ListReminders(ctx context.Context, actor *auth.Actor, branchID, invoiceID, customerID string) ([]CollectionReminder, error) {
	branchIDs, err := s.resolveBranchScope(ctx, actor, branchID)
	if err != nil {
		return nil, err
	}
	if len(branchIDs) == 0 {
		return []CollectionReminder{}, nil
	}
	invoiceID = strings.TrimSpace(invoiceID)
	customerID = strings.TrimSpace(customerID)

	rows, err := s.pool.Query(ctx, `
		SELECT
			r.id, r.branch_id, r.invoice_id, COALESCE(si.doc_number, ''),
			r.customer_id, COALESCE(p.name, ''), r.stage, r.channel, r.notes,
			r.sent_at, r.created_by
		FROM ar_collection_reminder r
		LEFT JOIN sales_invoice si ON si.id = r.invoice_id
		LEFT JOIN party p ON p.id = r.customer_id
		WHERE r.branch_id = ANY($1)
		  AND ($2 = '' OR r.invoice_id = $2)
		  AND ($3 = '' OR r.customer_id = $3)
		ORDER BY r.sent_at DESC, r.id DESC
	`, branchIDs, invoiceID, customerID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca riwayat pengingat penagihan.", err)
	}
	defer rows.Close()

	items := []CollectionReminder{}
	for rows.Next() {
		var r CollectionReminder
		if err := rows.Scan(
			&r.ID, &r.BranchID, &r.InvoiceID, &r.InvoiceNumber,
			&r.CustomerID, &r.CustomerName, &r.Stage, &r.Channel, &r.Notes,
			&r.SentAt, &r.CreatedBy,
		); err != nil {
			return nil, shared.Internal("Gagal memindai pengingat penagihan.", err)
		}
		items = append(items, r)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca riwayat pengingat penagihan.", err)
	}
	return items, nil
}

// CreateReminder logs a staged collection reminder (1|2|3) via channel (manual|email|whatsapp).
func (s *Service) CreateReminder(ctx context.Context, actor *auth.Actor, input CreateReminderInput, meta system.AuditMeta) (*CollectionReminder, error) {
	if err := requireActor(actor); err != nil {
		return nil, err
	}
	invoiceID := strings.TrimSpace(input.InvoiceID)
	if invoiceID == "" {
		return nil, shared.BadRequest("Faktur wajib dipilih.")
	}
	stage := input.Stage
	if stage < 1 || stage > 3 {
		return nil, shared.BadRequest("stage harus bernilai 1, 2, atau 3.")
	}
	channel := strings.ToLower(strings.TrimSpace(input.Channel))
	if channel == "" {
		channel = "manual"
	}
	switch channel {
	case "manual", "email", "whatsapp":
	default:
		return nil, shared.BadRequest("channel harus manual, email, atau whatsapp.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)

	var invBranchID, invCustomerID, invNumber string
	err = tx.QueryRow(ctx, `
		SELECT branch_id, customer_id, COALESCE(doc_number, '')
		FROM sales_invoice
		WHERE id = $1
	`, invoiceID).Scan(&invBranchID, &invCustomerID, &invNumber)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Faktur penjualan tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal memeriksa faktur penjualan.", err)
	}

	if err := checkBranchAccess(actor, invBranchID); err != nil {
		return nil, err
	}
	if reqBranch := strings.TrimSpace(input.BranchID); reqBranch != "" && reqBranch != invBranchID {
		return nil, shared.BadRequest("Cabang tidak sesuai dengan cabang faktur.")
	}
	if reqCust := strings.TrimSpace(input.CustomerID); reqCust != "" && reqCust != invCustomerID {
		return nil, shared.BadRequest("Pelanggan tidak sesuai dengan pelanggan faktur.")
	}

	id := shared.NewID("rem")
	var out CollectionReminder
	err = tx.QueryRow(ctx, `
		INSERT INTO ar_collection_reminder (id, branch_id, invoice_id, customer_id, stage, channel, notes, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, branch_id, invoice_id, customer_id, stage, channel, notes, sent_at, created_by
	`, id, invBranchID, invoiceID, invCustomerID, stage, channel, strPtr(input.Notes), actor.ID).Scan(
		&out.ID, &out.BranchID, &out.InvoiceID, &out.CustomerID,
		&out.Stage, &out.Channel, &out.Notes, &out.SentAt, &out.CreatedBy,
	)
	if err != nil {
		return nil, shared.Internal("Gagal menyimpan pengingat penagihan.", err)
	}
	out.InvoiceNumber = invNumber
	_ = tx.QueryRow(ctx, `SELECT COALESCE(name, '') FROM party WHERE id = $1`, invCustomerID).Scan(&out.CustomerName)

	if err := system.WriteAuditTx(ctx, tx, actor, "create", "ar_collection_reminder", &out.ID, &out.BranchID, nil, out, input.Notes, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log pengingat penagihan.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan pengingat penagihan.", err)
	}
	return &out, nil
}

// ListPromises returns payment promises scoped to the actor's branches.
func (s *Service) ListPromises(ctx context.Context, actor *auth.Actor, branchID, invoiceID, customerID, status string) ([]PaymentPromise, error) {
	branchIDs, err := s.resolveBranchScope(ctx, actor, branchID)
	if err != nil {
		return nil, err
	}
	if len(branchIDs) == 0 {
		return []PaymentPromise{}, nil
	}
	invoiceID = strings.TrimSpace(invoiceID)
	customerID = strings.TrimSpace(customerID)
	status = strings.ToLower(strings.TrimSpace(status))
	if status != "" && status != "open" && status != "kept" && status != "broken" {
		return nil, shared.BadRequest("status janji bayar harus open, kept, atau broken.")
	}

	rows, err := s.pool.Query(ctx, `
		SELECT
			pr.id, pr.branch_id, pr.invoice_id, COALESCE(si.doc_number, ''),
			pr.customer_id, COALESCE(p.name, ''), pr.promised_date::text,
			pr.promised_amount::text, pr.status, pr.notes,
			pr.created_by, pr.created_at, pr.updated_at
		FROM ar_payment_promise pr
		LEFT JOIN sales_invoice si ON si.id = pr.invoice_id
		LEFT JOIN party p ON p.id = pr.customer_id
		WHERE pr.branch_id = ANY($1)
		  AND ($2 = '' OR pr.invoice_id = $2)
		  AND ($3 = '' OR pr.customer_id = $3)
		  AND ($4 = '' OR pr.status = $4)
		ORDER BY pr.promised_date ASC, pr.created_at DESC
	`, branchIDs, invoiceID, customerID, status)
	if err != nil {
		return nil, shared.Internal("Gagal membaca daftar janji bayar.", err)
	}
	defer rows.Close()

	items := []PaymentPromise{}
	for rows.Next() {
		var pr PaymentPromise
		var amtStr string
		if err := rows.Scan(
			&pr.ID, &pr.BranchID, &pr.InvoiceID, &pr.InvoiceNumber,
			&pr.CustomerID, &pr.CustomerName, &pr.PromisedDate,
			&amtStr, &pr.Status, &pr.Notes,
			&pr.CreatedBy, &pr.CreatedAt, &pr.UpdatedAt,
		); err != nil {
			return nil, shared.Internal("Gagal memindai janji bayar.", err)
		}
		if amtDec, perr := decimal.NewFromString(amtStr); perr == nil {
			pr.PromisedAmount = shared.FormatMoney(amtDec)
		} else {
			pr.PromisedAmount = amtStr
		}
		items = append(items, pr)
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca daftar janji bayar.", err)
	}
	return items, nil
}

// CreatePromise records a new open payment promise against a sales invoice.
func (s *Service) CreatePromise(ctx context.Context, actor *auth.Actor, input CreatePromiseInput, meta system.AuditMeta) (*PaymentPromise, error) {
	if err := requireActor(actor); err != nil {
		return nil, err
	}
	invoiceID := strings.TrimSpace(input.InvoiceID)
	if invoiceID == "" {
		return nil, shared.BadRequest("Faktur wajib dipilih.")
	}
	promisedDate, err := parseDate(input.PromisedDate)
	if err != nil {
		return nil, err
	}
	amount, err := shared.ParseMoney(input.PromisedAmount)
	if err != nil {
		return nil, err
	}
	if !amount.IsPositive() {
		return nil, shared.BadRequest("Nominal janji bayar harus lebih dari 0.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)

	var invBranchID, invCustomerID, invNumber string
	err = tx.QueryRow(ctx, `
		SELECT branch_id, customer_id, COALESCE(doc_number, '')
		FROM sales_invoice
		WHERE id = $1
	`, invoiceID).Scan(&invBranchID, &invCustomerID, &invNumber)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Faktur penjualan tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal memeriksa faktur penjualan.", err)
	}
	if err := checkBranchAccess(actor, invBranchID); err != nil {
		return nil, err
	}
	if reqBranch := strings.TrimSpace(input.BranchID); reqBranch != "" && reqBranch != invBranchID {
		return nil, shared.BadRequest("Cabang tidak sesuai dengan cabang faktur.")
	}
	if reqCust := strings.TrimSpace(input.CustomerID); reqCust != "" && reqCust != invCustomerID {
		return nil, shared.BadRequest("Pelanggan tidak sesuai dengan pelanggan faktur.")
	}

	id := shared.NewID("prm")
	var out PaymentPromise
	var amtStr string
	err = tx.QueryRow(ctx, `
		INSERT INTO ar_payment_promise (
			id, branch_id, invoice_id, customer_id, promised_date, promised_amount, status, notes, created_by
		) VALUES ($1, $2, $3, $4, $5::date, $6::numeric, 'open', $7, $8)
		RETURNING id, branch_id, invoice_id, customer_id, promised_date::text, promised_amount::text, status, notes, created_by, created_at, updated_at
	`, id, invBranchID, invoiceID, invCustomerID, promisedDate.Format("2006-01-02"), shared.FormatMoney(amount), strPtr(input.Notes), actor.ID).Scan(
		&out.ID, &out.BranchID, &out.InvoiceID, &out.CustomerID,
		&out.PromisedDate, &amtStr, &out.Status, &out.Notes,
		&out.CreatedBy, &out.CreatedAt, &out.UpdatedAt,
	)
	if err != nil {
		return nil, shared.Internal("Gagal menyimpan janji bayar.", err)
	}
	out.PromisedAmount = shared.FormatMoney(amount)
	out.InvoiceNumber = invNumber
	_ = tx.QueryRow(ctx, `SELECT COALESCE(name, '') FROM party WHERE id = $1`, invCustomerID).Scan(&out.CustomerName)

	if err := system.WriteAuditTx(ctx, tx, actor, "create", "ar_payment_promise", &out.ID, &out.BranchID, nil, out, input.Notes, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log janji bayar.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan janji bayar.", err)
	}
	return &out, nil
}

// UpdatePromise updates a payment promise status (open|kept|broken), date, amount, or notes.
func (s *Service) UpdatePromise(ctx context.Context, actor *auth.Actor, id string, input UpdatePromiseInput, meta system.AuditMeta) (*PaymentPromise, error) {
	if err := requireActor(actor); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, shared.BadRequest("ID janji bayar wajib diisi.")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer tx.Rollback(ctx)

	var before PaymentPromise
	var amtStr string
	err = tx.QueryRow(ctx, `
		SELECT
			pr.id, pr.branch_id, pr.invoice_id, COALESCE(si.doc_number, ''),
			pr.customer_id, COALESCE(p.name, ''), pr.promised_date::text,
			pr.promised_amount::text, pr.status, pr.notes,
			pr.created_by, pr.created_at, pr.updated_at
		FROM ar_payment_promise pr
		LEFT JOIN sales_invoice si ON si.id = pr.invoice_id
		LEFT JOIN party p ON p.id = pr.customer_id
		WHERE pr.id = $1
		FOR UPDATE OF pr
	`, id).Scan(
		&before.ID, &before.BranchID, &before.InvoiceID, &before.InvoiceNumber,
		&before.CustomerID, &before.CustomerName, &before.PromisedDate,
		&amtStr, &before.Status, &before.Notes,
		&before.CreatedBy, &before.CreatedAt, &before.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.NotFound("Janji bayar tidak ditemukan.")
		}
		return nil, shared.Internal("Gagal membaca janji bayar.", err)
	}
	if amtDec, perr := decimal.NewFromString(amtStr); perr == nil {
		before.PromisedAmount = shared.FormatMoney(amtDec)
	} else {
		before.PromisedAmount = amtStr
	}

	if err := checkBranchAccess(actor, before.BranchID); err != nil {
		return nil, err
	}

	newDate := before.PromisedDate
	if input.PromisedDate != nil {
		parsed, err := parseDate(*input.PromisedDate)
		if err != nil {
			return nil, err
		}
		newDate = parsed.Format("2006-01-02")
	}

	newAmount := before.PromisedAmount
	if input.PromisedAmount != nil {
		dec, err := shared.ParseMoney(*input.PromisedAmount)
		if err != nil {
			return nil, err
		}
		if !dec.IsPositive() {
			return nil, shared.BadRequest("Nominal janji bayar harus lebih dari 0.")
		}
		newAmount = shared.FormatMoney(dec)
	}

	newStatus := before.Status
	if input.Status != nil {
		st := strings.ToLower(strings.TrimSpace(*input.Status))
		switch st {
		case "open", "kept", "broken":
			newStatus = st
		default:
			return nil, shared.BadRequest("status janji bayar harus open, kept, atau broken.")
		}
	}

	newNotes := before.Notes
	if input.Notes != nil {
		newNotes = strPtr(*input.Notes)
	}

	var after PaymentPromise
	var afterAmtStr string
	err = tx.QueryRow(ctx, `
		UPDATE ar_payment_promise
		SET promised_date = $2::date,
		    promised_amount = $3::numeric,
		    status = $4,
		    notes = $5,
		    updated_at = now()
		WHERE id = $1
		RETURNING id, branch_id, invoice_id, customer_id, promised_date::text, promised_amount::text, status, notes, created_by, created_at, updated_at
	`, id, newDate, newAmount, newStatus, newNotes).Scan(
		&after.ID, &after.BranchID, &after.InvoiceID, &after.CustomerID,
		&after.PromisedDate, &afterAmtStr, &after.Status, &after.Notes,
		&after.CreatedBy, &after.CreatedAt, &after.UpdatedAt,
	)
	if err != nil {
		return nil, shared.Internal("Gagal memperbarui janji bayar.", err)
	}
	after.PromisedAmount = newAmount
	after.InvoiceNumber = before.InvoiceNumber
	after.CustomerName = before.CustomerName

	reason := ""
	if newNotes != nil {
		reason = *newNotes
	}
	if err := system.WriteAuditTx(ctx, tx, actor, "update", "ar_payment_promise", &after.ID, &after.BranchID, before, after, reason, meta); err != nil {
		return nil, shared.Internal("Gagal mencatat audit log janji bayar.", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan perubahan janji bayar.", err)
	}
	return &after, nil
}
