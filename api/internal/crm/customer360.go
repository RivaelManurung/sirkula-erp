package crm

import (
	"context"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

// CustomerDocument adalah satu baris riwayat dokumen.
type CustomerDocument struct {
	ID        string `json:"id"`
	DocType   string `json:"docType"`
	DocNumber string `json:"docNumber"`
	DocDate   string `json:"docDate"`
	Amount    string `json:"amount"` // kosong bila dokumen tidak bernilai uang
	Status    string `json:"status"`
}

// CustomerInvoice adalah tagihan dengan sisa piutang.
type CustomerInvoice struct {
	ID          string `json:"id"`
	DocNumber   string `json:"docNumber"`
	DocDate     string `json:"docDate"`
	DueDate     string `json:"dueDate"`
	GrandTotal  string `json:"grandTotal"`
	Outstanding string `json:"outstanding"`
	Status      string `json:"status"`
}

// Communication adalah pengingat tagihan, janji bayar, atau email.
type Communication struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"` // reminder | promise | email
	Date    string `json:"date"`
	Subject string `json:"subject"`
}

// CustomerContact adalah narahubung pelanggan.
type CustomerContact struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Phone string `json:"phone"`
	Email string `json:"email"`
}

// Customer360 adalah riwayat lengkap satu pelanggan (CRM-04).
type Customer360 struct {
	ID             string             `json:"id"`
	Code           string             `json:"code"`
	Name           string             `json:"name"`
	Contacts       []CustomerContact  `json:"contacts"`
	Outstanding    string             `json:"outstanding"`
	Documents      []CustomerDocument `json:"documents"`
	Invoices       []CustomerInvoice  `json:"invoices"`
	Opportunities  []Opportunity      `json:"opportunities"`
	Activities     []Activity         `json:"activities"`
	Communications []Communication    `json:"communications"`
}

// GetCustomer360 mengumpulkan data pelanggan, dibatasi cabang, pemilik, dan izin per jenis dokumen.
func (s *Service) GetCustomer360(ctx context.Context, actor *auth.Actor, partyID string) (*Customer360, error) {
	if err := need(actor, "contacts:view"); err != nil {
		return nil, err
	}
	out := &Customer360{Outstanding: "0.00", Documents: []CustomerDocument{}, Invoices: []CustomerInvoice{},
		Opportunities: []Opportunity{}, Activities: []Activity{}, Communications: []Communication{}}
	var partyBranch string
	if err := s.pool.QueryRow(ctx, `SELECT id, code, name, COALESCE(branch_id, '') FROM party WHERE id = $1 AND is_customer`, partyID).
		Scan(&out.ID, &out.Code, &out.Name, &partyBranch); err != nil {
		return nil, loadErr(err, "Pelanggan")
	}
	if partyBranch != "" && !actor.HasBranch(partyBranch) {
		return nil, shared.Forbidden("Anda tidak memiliki akses ke pelanggan cabang lain.")
	}
	rows, err := s.pool.Query(ctx, `SELECT id, name, COALESCE(phone, ''), COALESCE(email, '') FROM party_contact WHERE party_id = $1 ORDER BY is_primary DESC, name`, partyID)
	if err != nil {
		return nil, shared.Internal("Gagal membaca narahubung.", err)
	}
	if out.Contacts, err = collect(rows, func(r pgx.Rows, c *CustomerContact) error { return r.Scan(&c.ID, &c.Name, &c.Phone, &c.Email) }); err != nil {
		return nil, err
	}

	branches := append([]string{}, actor.BranchIDs...)
	owner := "" // kosong = semua pemilik
	if ownerScoped(actor) {
		owner = actor.ID
	}

	// Nama tabel dan kolom berikut konstanta di kode, bukan input pengguna.
	for _, src := range []struct{ perm, docType, table, amount, owner string }{
		{"sales_orders:view", "quotation", "quotation", "grand_total::text", "owner_id"},
		{"sales_orders:view", "sales_order", "sales_order", "grand_total::text", "owner_id"},
		{"deliveries:view", "delivery_note", "delivery_note", "''", "owner_id"},
		{"invoices_payments:view", "sales_invoice", "sales_invoice", "grand_total::text", "owner_id"},
		{"invoices_payments:view", "customer_receipt", "customer_receipt", "amount::text", "created_by"},
		{"deliveries:view", "sales_return", "sales_return", "''", "created_by"},
		{"invoices_payments:view", "credit_note", "credit_note", "grand_total::text", "created_by"},
	} {
		if !actor.HasPermission(src.perm) {
			continue
		}
		// Dokumen turunan tanpa pemilik (penerimaan, retur, nota kredit) tetap terlihat oleh
		// sales bila pelanggannya milik sales tersebut.
		docOwner := owner
		if actor.RequiresOwnerScope(src.perm) {
			docOwner = actor.ID
		}
		ownerCond := "($3 = '' OR d." + src.owner + " = $3"
		if src.owner == "created_by" {
			ownerCond += " OR EXISTS (SELECT 1 FROM party p WHERE p.id = d.customer_id AND p.owner_id = $3)"
		}
		ownerCond += ")"
		rows, err := s.pool.Query(ctx, `SELECT d.id, COALESCE(d.doc_number, ''), d.doc_date::text, `+src.amount+`, d.status
			FROM `+src.table+` d WHERE d.customer_id = $1 AND d.branch_id = ANY($2) AND `+ownerCond+`
			ORDER BY d.doc_date DESC LIMIT 200`, partyID, actor.AllowedBranchIDs(src.perm), docOwner)
		if err != nil {
			return nil, shared.Internal("Gagal membaca riwayat dokumen.", err)
		}
		docs, err := collect(rows, func(r pgx.Rows, d *CustomerDocument) error {
			d.DocType = src.docType
			return r.Scan(&d.ID, &d.DocNumber, &d.DocDate, &d.Amount, &d.Status)
		})
		if err != nil {
			return nil, err
		}
		out.Documents = append(out.Documents, docs...)
	}

	if actor.HasPermission("invoices_payments:view") {
		rows, err := s.pool.Query(ctx, `SELECT si.id, COALESCE(si.doc_number, ''), si.doc_date::text, COALESCE(si.due_date::text, ''),
			si.grand_total::text, COALESCE((SELECT sum(o.amount) FROM open_item_entry o WHERE o.kind = 'receivable'
				AND o.target_type = 'sales_invoice' AND o.target_id = si.id), 0)::numeric(20,2)::text, si.status
			FROM sales_invoice si WHERE si.customer_id = $1 AND si.branch_id = ANY($2) AND si.status = 'posted'
			AND ($3 = '' OR si.owner_id = $3) ORDER BY si.doc_date DESC`, partyID, branches, owner)
		if err != nil {
			return nil, shared.Internal("Gagal membaca tagihan.", err)
		}
		if out.Invoices, err = collect(rows, func(r pgx.Rows, v *CustomerInvoice) error {
			return r.Scan(&v.ID, &v.DocNumber, &v.DocDate, &v.DueDate, &v.GrandTotal, &v.Outstanding, &v.Status)
		}); err != nil {
			return nil, err
		}
		total := dec("0")
		for _, v := range out.Invoices {
			total = total.Add(dec(v.Outstanding))
		}
		out.Outstanding = total.StringFixed(2)

		rows, err = s.pool.Query(ctx, `
			SELECT r.id, 'reminder', to_char(r.sent_at, 'YYYY-MM-DD'), 'Pengingat tahap ' || r.stage || ' untuk ' || COALESCE(si.doc_number, 'faktur')
			FROM ar_collection_reminder r JOIN sales_invoice si ON si.id = r.invoice_id
			WHERE r.customer_id = $1 AND r.branch_id = ANY($2) AND ($3 = '' OR si.owner_id = $3)
			UNION ALL
			SELECT r.id, 'promise', r.promised_date::text, 'Janji bayar ' || COALESCE(si.doc_number, 'faktur')
			FROM ar_payment_promise r JOIN sales_invoice si ON si.id = r.invoice_id
			WHERE r.customer_id = $1 AND r.branch_id = ANY($2) AND ($3 = '' OR si.owner_id = $3)
			UNION ALL
			SELECT e.id, 'email', to_char(e.created_at, 'YYYY-MM-DD'), e.subject
			FROM email_outbox e JOIN sales_invoice si ON si.id = e.entity_id
			WHERE si.customer_id = $1 AND si.branch_id = ANY($2) AND ($3 = '' OR si.owner_id = $3)
			ORDER BY 3 DESC`, partyID, branches, owner)
		if err != nil {
			return nil, shared.Internal("Gagal membaca komunikasi.", err)
		}
		if out.Communications, err = collect(rows, func(r pgx.Rows, c *Communication) error { return r.Scan(&c.ID, &c.Kind, &c.Date, &c.Subject) }); err != nil {
			return nil, err
		}
	}

	if actor.HasPermission("sales_orders:view") {
		branches := actor.AllowedBranchIDs("sales_orders:view")
		if actor.RequiresOwnerScope("sales_orders:view") {
			owner = actor.ID
		}
		rows, err := s.pool.Query(ctx, oppSelect+` WHERE o.party_id = $1 AND o.branch_id = ANY($2) AND ($3 = '' OR o.owner_id = $3) ORDER BY o.created_at DESC`, partyID, branches, owner)
		if err != nil {
			return nil, shared.Internal("Gagal membaca peluang.", err)
		}
		if out.Opportunities, err = collect(rows, func(r pgx.Rows, o *Opportunity) error { return scanOpp(r, o) }); err != nil {
			return nil, err
		}
		rows, err = s.pool.Query(ctx, activitySelect+` WHERE a.party_id = $1 AND a.branch_id = ANY($2) AND ($3 = '' OR a.owner_id = $3) ORDER BY a.created_at DESC`, partyID, branches, owner)
		if err != nil {
			return nil, shared.Internal("Gagal membaca aktivitas.", err)
		}
		if out.Activities, err = collect(rows, func(r pgx.Rows, a *Activity) error { return scanActivity(r, a) }); err != nil {
			return nil, err
		}
	}
	return out, nil
}
