package sales

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/purchasing"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/workflow/printtpl"
)

type salesPrintLine struct {
	No          int
	Description string
	Qty         string
	Unit        string
	Price       string
	Total       string
}

type salesPrintDoc struct {
	ID          string
	PartyID     string
	DocType     string
	Title       string
	Number      string
	DocDate     string
	PostingDate string
	Party       string
	Status      string
	Notes       string
	HidePrices  bool
	Lines       []salesPrintLine
	Totals      [][2]string
	SignLabel   string
}

func (s *Service) bumpSalesPrintCount(ctx context.Context, table, id string) {
	_, _ = s.pool.Exec(ctx, `UPDATE `+table+` SET print_count = print_count + 1 WHERE id = $1`, id)
}

func (s *Service) renderSalesPrintHTML(ctx context.Context, branchID string, d salesPrintDoc) (string, error) {
	// Tanggal jatuh tempo/berlaku, termin, dan syarat diambil dari tabel dokumennya.
	var due, terms, term string
	dueLabel := ""
	query := map[string]struct{ label, table, column string }{
		"quotation":     {"Berlaku sampai", "quotation", "valid_until"},
		"sales_order":   {"Tanggal kirim", "sales_order", "delivery_date"},
		"sales_invoice": {"Jatuh tempo", "sales_invoice", "due_date"},
	}
	if meta, ok := query[d.DocType]; ok && d.ID != "" {
		dueLabel = meta.label
		if err := s.pool.QueryRow(ctx, `SELECT COALESCE(t.`+meta.column+`::text,''), COALESCE(t.terms_snapshot,''), COALESCE(p.name,'')
			FROM `+meta.table+` t LEFT JOIN payment_term p ON p.id = t.payment_term_id WHERE t.id = $1`, d.ID).Scan(&due, &terms, &term); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", shared.Internal("Gagal membaca data dokumen untuk cetak.", err)
		}
	}
	lines := make([]printtpl.Line, len(d.Lines))
	for i, l := range d.Lines {
		lines[i] = printtpl.Line(l)
	}
	doc := printtpl.Document{
		DocType: d.DocType, ID: d.ID, Title: d.Title, Number: d.Number, Status: d.Status, BranchID: branchID,
		PartyID: d.PartyID, PartyName: d.Party, PartyLabel: "Kepada",
		Meta:  []printtpl.Field{{Label: "Tanggal", Value: printtpl.Date(d.DocDate)}, {Label: dueLabel, Value: printtpl.Date(due)}, {Label: "Termin bayar", Value: term}},
		Lines: lines, HidePrices: d.HidePrices, Totals: d.Totals, Notes: d.Notes, Terms: terms,
		Signers: []string{"Dibuat oleh", d.SignLabel},
	}
	switch d.DocType {
	case "quotation", "sales_order", "sales_invoice":
		doc.ShowBank = true
		for _, t := range d.Totals {
			if t[0] == "Pajak" && strings.Trim(t[1], "0.") != "" {
				doc.TaxInLines = true
			}
		}
	case "delivery_note":
		doc.Signers = []string{"Disiapkan oleh", "Pengirim", "Diterima oleh"}
	}
	if len(d.Totals) > 0 {
		doc.Words = purchasing.TerbilangRupiah(d.Totals[len(d.Totals)-1][1])
	}
	return printtpl.Render(ctx, s.pool, doc), nil
}

func dashIfEmpty(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

func (s *Service) PrintQuotation(ctx context.Context, actor *auth.Actor, id string) (string, error) {
	if err := requirePerm(actor, "sales_orders", "view"); err != nil {
		return "", err
	}
	var branchID, docNum, docDate, status, party, partyID, notes, sub, disc, tax, grand string
	err := s.pool.QueryRow(ctx, `
		SELECT q.branch_id, COALESCE(q.doc_number,''), q.doc_date::text, q.status, COALESCE(p.name,''), q.customer_id,
		       COALESCE(q.notes,''), q.subtotal::text, q.discount_total::text, q.tax_total::text, q.grand_total::text
		FROM quotation q LEFT JOIN party p ON p.id = q.customer_id WHERE q.id = $1
	`, id).Scan(&branchID, &docNum, &docDate, &status, &party, &partyID, &notes, &sub, &disc, &tax, &grand)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", shared.NotFound("Penawaran tidak ditemukan.")
	}
	if err := requireBranch(actor, branchID); err != nil {
		return "", err
	}
	rows, _ := s.pool.Query(ctx, `
		SELECT l.line_no, COALESCE(i.name,''), l.qty::text, COALESCE(u.name,''), l.unit_price::text, l.line_total::text
		FROM quotation_line l LEFT JOIN item i ON i.id = l.item_id LEFT JOIN uom u ON u.id = l.uom_id
		WHERE l.quotation_id = $1 ORDER BY l.line_no ASC
	`, id)
	defer rows.Close()
	lines := []salesPrintLine{}
	for rows.Next() {
		var l salesPrintLine
		if err := rows.Scan(&l.No, &l.Description, &l.Qty, &l.Unit, &l.Price, &l.Total); err == nil {
			lines = append(lines, l)
		}
	}
	s.bumpSalesPrintCount(ctx, "quotation", id)
	return s.renderSalesPrintHTML(ctx, branchID, salesPrintDoc{
		DocType: "quotation", ID: id, PartyID: partyID,
		Title: "PENAWARAN PENJUALAN", Number: docNum, DocDate: docDate, Party: party, Status: status, Notes: notes,
		Lines: lines, SignLabel: "Hormat kami",
		Totals: [][2]string{{"Subtotal", sub}, {"Diskon", disc}, {"Pajak", tax}, {"Total", grand}},
	})
}

func (s *Service) PrintSalesOrder(ctx context.Context, actor *auth.Actor, id string) (string, error) {
	return s.printSalesOrderTitled(ctx, actor, id, "PESANAN PENJUALAN")
}

// PrintSalesOrderProforma renders a proforma invoice without posting any journal (SAL-28).
func (s *Service) PrintSalesOrderProforma(ctx context.Context, actor *auth.Actor, id string) (string, error) {
	return s.printSalesOrderTitled(ctx, actor, id, "PROFORMA INVOICE")
}

func (s *Service) printSalesOrderTitled(ctx context.Context, actor *auth.Actor, id, title string) (string, error) {
	if err := requirePerm(actor, "sales_orders", "view"); err != nil {
		return "", err
	}
	var branchID, docNum, docDate, postDate, status, party, partyID, notes, sub, disc, tax, grand string
	var ownerID *string
	err := s.pool.QueryRow(ctx, `
		SELECT so.branch_id, COALESCE(so.doc_number,''), so.doc_date::text, COALESCE(so.posting_date::text,''),
		       so.status, COALESCE(p.name,''), so.customer_id, COALESCE(so.notes,''),
		       so.subtotal::text, so.discount_total::text, so.tax_total::text, so.grand_total::text,
		       so.owner_id
		FROM sales_order so LEFT JOIN party p ON p.id = so.customer_id WHERE so.id = $1
	`, id).Scan(&branchID, &docNum, &docDate, &postDate, &status, &party, &partyID, &notes, &sub, &disc, &tax, &grand, &ownerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", shared.NotFound("Pesanan penjualan tidak ditemukan.")
	}
	if err := requireBranch(actor, branchID); err != nil {
		return "", err
	}
	if err := requireOwnerIfScoped(actor, ptrStr(ownerID)); err != nil {
		return "", err
	}
	rows, _ := s.pool.Query(ctx, `
		SELECT l.line_no, COALESCE(i.name,''), l.qty::text, COALESCE(u.name,''), l.unit_price::text, l.line_total::text
		FROM sales_order_line l LEFT JOIN item i ON i.id = l.item_id LEFT JOIN uom u ON u.id = l.uom_id
		WHERE l.sales_order_id = $1 ORDER BY l.line_no ASC
	`, id)
	defer rows.Close()
	lines := []salesPrintLine{}
	for rows.Next() {
		var l salesPrintLine
		if err := rows.Scan(&l.No, &l.Description, &l.Qty, &l.Unit, &l.Price, &l.Total); err == nil {
			lines = append(lines, l)
		}
	}
	s.bumpSalesPrintCount(ctx, "sales_order", id)
	return s.renderSalesPrintHTML(ctx, branchID, salesPrintDoc{
		DocType: "sales_order", ID: id, PartyID: partyID, Title: title, Number: docNum, DocDate: docDate, PostingDate: postDate, Party: party, Status: status, Notes: notes,
		Lines: lines, SignLabel: "Disetujui oleh",
		Totals: [][2]string{{"Subtotal", sub}, {"Diskon", disc}, {"Pajak", tax}, {"Total", grand}},
	})
}

// PrintDeliveryNote renders a delivery note WITHOUT any prices or totals (DOC-02, SAL-06).
func (s *Service) PrintDeliveryNote(ctx context.Context, actor *auth.Actor, id string) (string, error) {
	if err := requirePerm(actor, "delivery_notes", "view"); err != nil {
		return "", err
	}
	var branchID, docNum, docDate, postDate, status, party, partyID, notes string
	err := s.pool.QueryRow(ctx, `
		SELECT dn.branch_id, COALESCE(dn.doc_number,''), dn.doc_date::text, dn.posting_date::text,
		       dn.status, COALESCE(p.name,''), dn.customer_id, COALESCE(dn.notes,'')
		FROM delivery_note dn LEFT JOIN party p ON p.id = dn.customer_id WHERE dn.id = $1
	`, id).Scan(&branchID, &docNum, &docDate, &postDate, &status, &party, &partyID, &notes)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", shared.NotFound("Surat jalan tidak ditemukan.")
	}
	if err := requireBranch(actor, branchID); err != nil {
		return "", err
	}
	rows, _ := s.pool.Query(ctx, `
		SELECT l.line_no, COALESCE(i.name,''), l.qty::text, COALESCE(u.name,'')
		FROM delivery_note_line l LEFT JOIN item i ON i.id = l.item_id LEFT JOIN uom u ON u.id = l.uom_id
		WHERE l.delivery_note_id = $1 ORDER BY l.line_no ASC
	`, id)
	defer rows.Close()
	lines := []salesPrintLine{}
	for rows.Next() {
		var l salesPrintLine
		if err := rows.Scan(&l.No, &l.Description, &l.Qty, &l.Unit); err == nil {
			lines = append(lines, l)
		}
	}
	s.bumpSalesPrintCount(ctx, "delivery_note", id)
	return s.renderSalesPrintHTML(ctx, branchID, salesPrintDoc{
		DocType: "delivery_note", ID: id, PartyID: partyID, Title: "SURAT JALAN", Number: docNum, DocDate: docDate, PostingDate: postDate,
		Party: party, Status: status, Notes: notes, HidePrices: true,
		Lines: lines, SignLabel: "Diterima oleh",
	})
}

func (s *Service) PrintSalesInvoice(ctx context.Context, actor *auth.Actor, id string) (string, error) {
	inv, err := s.GetSalesInvoice(ctx, actor, id)
	if err != nil {
		return "", err
	}
	lines := []salesPrintLine{}
	for _, l := range inv.Lines {
		lines = append(lines, salesPrintLine{No: l.LineNo, Description: l.ItemName, Qty: l.Qty, Unit: l.UomName, Price: l.UnitPrice, Total: l.LineTotal})
	}
	s.bumpSalesPrintCount(ctx, "sales_invoice", id)
	return s.renderSalesPrintHTML(ctx, inv.BranchID, salesPrintDoc{
		DocType: "sales_invoice", ID: inv.ID, PartyID: inv.CustomerID, Title: "FAKTUR PENJUALAN", Number: ptrStr(inv.DocNumber), DocDate: inv.DocDate, PostingDate: inv.PostingDate,
		Party: inv.CustomerName, Status: inv.Status, Notes: ptrStr(inv.Notes), Lines: lines, SignLabel: "Hormat kami",
		Totals: [][2]string{
			{"Subtotal", inv.Subtotal},
			{"Diskon", inv.DiscountTotal},
			{"Pajak", inv.TaxTotal},
			{"Total", inv.GrandTotal},
			{"Potongan PPh", inv.WithholdingAmount},
			{"Jumlah Piutang", inv.AmountReceivable},
		},
	})
}

func (s *Service) PrintCustomerReceipt(ctx context.Context, actor *auth.Actor, id string) (string, error) {
	r, err := s.GetCustomerReceipt(ctx, actor, id)
	if err != nil {
		return "", err
	}
	title := "BUKTI PENERIMAAN PELANGGAN"
	if r.Kind == "advance" {
		title = "BUKTI UANG MUKA PELANGGAN"
	}
	lines := []salesPrintLine{}
	for i, a := range r.Allocations {
		if a.Status != "aktif" {
			continue
		}
		lines = append(lines, salesPrintLine{No: i + 1, Description: "Pelunasan faktur " + dashIfEmpty(a.InvoiceNumber), Price: a.Amount, Total: a.Amount})
	}
	s.bumpSalesPrintCount(ctx, "customer_receipt", id)
	return s.renderSalesPrintHTML(ctx, r.BranchID, salesPrintDoc{
		DocType: "customer_receipt", ID: r.ID, PartyID: r.CustomerID, Title: title, Number: ptrStr(r.DocNumber), DocDate: r.DocDate, PostingDate: r.PostingDate,
		Party: r.CustomerName, Status: r.Status, Notes: ptrStr(r.Notes), Lines: lines, SignLabel: "Diterima oleh",
		Totals: [][2]string{{"Jumlah", r.Amount}, {"Potongan", r.DeductionTotal}, {"Diterima di kas/bank", r.BankAmount}},
	})
}

func (s *Service) PrintSalesReturn(ctx context.Context, actor *auth.Actor, id string) (string, error) {
	r, err := s.GetSalesReturn(ctx, actor, id)
	if err != nil {
		return "", err
	}
	lines := []salesPrintLine{}
	for _, l := range r.Lines {
		lines = append(lines, salesPrintLine{No: l.LineNo, Description: l.ItemName, Qty: l.Qty, Unit: l.UomName})
	}
	s.bumpSalesPrintCount(ctx, "sales_return", id)
	return s.renderSalesPrintHTML(ctx, r.BranchID, salesPrintDoc{
		DocType: "sales_return", ID: r.ID, PartyID: r.CustomerID, Title: "RETUR PENJUALAN", Number: ptrStr(r.DocNumber), DocDate: r.DocDate, PostingDate: r.PostingDate,
		Party: r.CustomerName, Status: r.Status, Notes: r.Reason, HidePrices: true, Lines: lines, SignLabel: "Disetujui oleh",
	})
}

func (s *Service) PrintCreditNote(ctx context.Context, actor *auth.Actor, id string) (string, error) {
	c, err := s.GetCreditNote(ctx, actor, id)
	if err != nil {
		return "", err
	}
	title := "NOTA KREDIT"
	if c.Direction == "debit" {
		title = "NOTA DEBIT"
	}
	lines := []salesPrintLine{}
	for _, l := range c.Lines {
		lines = append(lines, salesPrintLine{No: l.LineNo, Description: l.Description, Qty: l.Qty, Price: l.UnitPrice, Total: l.LineTotal})
	}
	s.bumpSalesPrintCount(ctx, "credit_note", id)
	return s.renderSalesPrintHTML(ctx, c.BranchID, salesPrintDoc{
		DocType: "credit_note", ID: c.ID, PartyID: c.CustomerID, Title: title, Number: ptrStr(c.DocNumber), DocDate: c.DocDate, PostingDate: c.PostingDate,
		Party: c.CustomerName, Status: c.Status, Notes: c.Reason, Lines: lines, SignLabel: "Disetujui oleh",
		Totals: [][2]string{{"Subtotal", c.Subtotal}, {"Pajak", c.TaxTotal}, {"Total", c.GrandTotal}},
	})
}

// PrintCustomerStatement renders RPT-10 customer statement as printable HTML.
func (s *Service) PrintCustomerStatement(ctx context.Context, actor *auth.Actor, customerID, from, to, branchID string) (string, error) {
	st, err := s.GetCustomerStatement(ctx, actor, customerID, from, to, branchID)
	if err != nil {
		return "", err
	}
	var companyName, branchName string
	if err := s.pool.QueryRow(ctx, `SELECT name FROM company LIMIT 1`).Scan(&companyName); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", shared.Internal("Gagal membaca data perusahaan untuk cetak.", err)
	}
	if branchID != "" {
		if err := s.pool.QueryRow(ctx, `SELECT COALESCE(name,'') FROM branch WHERE id = $1`, branchID).Scan(&branchName); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", shared.Internal("Gagal membaca data cabang untuk cetak.", err)
		}
	}
	subtitle := "Pelanggan: " + st.CustomerName + " (" + st.CustomerCode + ") · Periode " + printtpl.Date(st.From) + " s.d. " + printtpl.Date(st.To)
	if branchName != "" {
		subtitle += " · " + branchName
	}
	rows := [][]string{{"", "", "Saldo awal", "", "", st.OpeningBalance}}
	for _, l := range st.Lines {
		rows = append(rows, []string{l.Date, l.DocNumber, l.SourceType, l.Debit, l.Credit, l.RunningBalance})
	}
	return string(printtpl.Report(companyName, "Rekening Koran Pelanggan", subtitle,
		[]string{"Tanggal", "No. dokumen", "Jenis", "Debit", "Kredit", "Saldo"}, rows,
		[]string{"Total", "", "", st.TotalDebit, st.TotalCredit, st.ClosingBalance}, nil)), nil
}
