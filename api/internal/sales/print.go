package sales

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strings"
	"time"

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
	var companyName, companyAddr, branchName string
	if err := s.pool.QueryRow(ctx, `SELECT name, COALESCE(address, '') FROM company LIMIT 1`).Scan(&companyName, &companyAddr); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", shared.Internal("Gagal membaca data perusahaan untuk cetak.", err)
	}
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(name, '') FROM branch WHERE id = $1`, branchID).Scan(&branchName); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", shared.Internal("Gagal membaca data cabang untuk cetak.", err)
	}
	status := strings.ToLower(d.Status)
	watermark := ""
	statusLabel := ""
	switch status {
	case "draft", "pending_approval", "approved":
		watermark = `<div class="wm">DRAF</div>`
		statusLabel = "DRAF - belum diposting"
	case "cancelled":
		watermark = `<div class="wm">DIBATALKAN</div>`
		statusLabel = "DIBATALKAN"
	case "posted":
		statusLabel = "Diposting"
	default:
		statusLabel = d.Status
	}

	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="id"><head><meta charset="utf-8"><title>` + html.EscapeString(d.Title+" "+d.Number) + `</title>`)
	b.WriteString(`<style>body{font-family:Inter,Arial,Helvetica,sans-serif;font-size:12px;color:#111;margin:24px;position:relative}
.wm{position:fixed;top:40%;left:10%;font-size:96px;color:rgba(200,0,0,.15);transform:rotate(-24deg);font-weight:bold;letter-spacing:8px}
h1{font-size:16px;margin:0 0 4px}.head{display:flex;justify-content:space-between;border-bottom:2px solid #333;padding-bottom:8px;margin-bottom:12px}
table{width:100%;border-collapse:collapse;margin-top:10px}th,td{border:1px solid #999;padding:4px 6px;text-align:left}
td.num,th.num{text-align:right}.meta td{border:none;padding:2px 6px}.tot td{border:none;padding:2px 6px;font-weight:bold}
.sign{margin-top:40px;display:flex;justify-content:space-between}.sign div{width:200px;text-align:center;border-top:1px solid #333;padding-top:4px}
.note{margin-top:10px;font-style:italic}</style></head><body>`)
	b.WriteString(watermark)
	b.WriteString(`<div class="head"><div><h1>` + html.EscapeString(companyName) + `</h1><div>` + html.EscapeString(companyAddr) + `</div><div>Cabang: ` + html.EscapeString(branchName) + `</div></div>`)
	b.WriteString(`<div><h1>` + html.EscapeString(d.Title) + `</h1><div>No: ` + html.EscapeString(dashIfEmpty(d.Number)) + `</div><div>Status: ` + html.EscapeString(statusLabel) + `</div></div></div>`)
	tpl := printtpl.Load(ctx, s.pool, d.DocType)
	b.WriteString(tpl.Header())
	b.WriteString(`<table class="meta"><tr><td>Tanggal dokumen</td><td>` + html.EscapeString(d.DocDate) + `</td><td>Tanggal posting</td><td>` + html.EscapeString(dashIfEmpty(d.PostingDate)) + `</td></tr>`)
	b.WriteString(`<tr><td>Pelanggan</td><td>` + html.EscapeString(d.Party) + `</td><td colspan="2"></td></tr></table>`)

	tplLines := make([]printtpl.Line, len(d.Lines))
	for i, l := range d.Lines {
		tplLines[i] = printtpl.Line(l)
	}
	table := tpl.LineTable(d.HidePrices, tplLines)
	if d.HidePrices {
		if table == "" {
			b.WriteString(`<table><thead><tr><th>No</th><th>Uraian</th><th class="num">Jumlah</th><th>Satuan</th></tr></thead><tbody>`)
			for _, l := range d.Lines {
				fmt.Fprintf(&b, `<tr><td>%d</td><td>%s</td><td class="num">%s</td><td>%s</td></tr>`,
					l.No, html.EscapeString(l.Description), html.EscapeString(l.Qty), html.EscapeString(l.Unit))
			}
			b.WriteString(`</tbody></table>`)
		}
		b.WriteString(table)
	} else {
		if table == "" {
			b.WriteString(`<table><thead><tr><th>No</th><th>Uraian</th><th class="num">Jumlah</th><th>Satuan</th><th class="num">Harga</th><th class="num">Total</th></tr></thead><tbody>`)
			for _, l := range d.Lines {
				fmt.Fprintf(&b, `<tr><td>%d</td><td>%s</td><td class="num">%s</td><td>%s</td><td class="num">%s</td><td class="num">%s</td></tr>`,
					l.No, html.EscapeString(l.Description), html.EscapeString(l.Qty), html.EscapeString(l.Unit), html.EscapeString(l.Price), html.EscapeString(l.Total))
			}
			b.WriteString(`</tbody></table>`)
		}
		b.WriteString(table)
		if len(d.Totals) > 0 {
			b.WriteString(`<table class="tot">`)
			for _, t := range d.Totals {
				fmt.Fprintf(&b, `<tr><td style="text-align:right;width:80%%">%s</td><td class="num" style="width:20%%">%s</td></tr>`, html.EscapeString(t[0]), html.EscapeString(t[1]))
			}
			b.WriteString(`</table>`)
			last := d.Totals[len(d.Totals)-1]
			b.WriteString(`<div class="note">Terbilang: ` + html.EscapeString(purchasing.TerbilangRupiah(last[1])) + `</div>`)
		}
	}
	if strings.TrimSpace(d.Notes) != "" {
		b.WriteString(`<div class="note">Catatan: ` + html.EscapeString(d.Notes) + `</div>`)
	}
	b.WriteString(tpl.Footer())
	b.WriteString(`<div class="sign"><div>Dibuat oleh</div><div>` + html.EscapeString(d.SignLabel) + `</div></div>`)
	b.WriteString(`<div class="note">Dicetak: ` + shared.FormatWIB(time.Now()) + `</div>`)
	b.WriteString(`</body></html>`)
	return b.String(), nil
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
	var branchID, docNum, docDate, status, party, notes, sub, disc, tax, grand string
	err := s.pool.QueryRow(ctx, `
		SELECT q.branch_id, COALESCE(q.doc_number,''), q.doc_date::text, q.status, COALESCE(p.name,''),
		       COALESCE(q.notes,''), q.subtotal::text, q.discount_total::text, q.tax_total::text, q.grand_total::text
		FROM quotation q LEFT JOIN party p ON p.id = q.customer_id WHERE q.id = $1
	`, id).Scan(&branchID, &docNum, &docDate, &status, &party, &notes, &sub, &disc, &tax, &grand)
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
		DocType: "quotation",
		Title:   "PENAWARAN PENJUALAN", Number: docNum, DocDate: docDate, Party: party, Status: status, Notes: notes,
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
	var branchID, docNum, docDate, postDate, status, party, notes, sub, disc, tax, grand string
	var ownerID *string
	err := s.pool.QueryRow(ctx, `
		SELECT so.branch_id, COALESCE(so.doc_number,''), so.doc_date::text, COALESCE(so.posting_date::text,''),
		       so.status, COALESCE(p.name,''), COALESCE(so.notes,''),
		       so.subtotal::text, so.discount_total::text, so.tax_total::text, so.grand_total::text,
		       so.owner_id
		FROM sales_order so LEFT JOIN party p ON p.id = so.customer_id WHERE so.id = $1
	`, id).Scan(&branchID, &docNum, &docDate, &postDate, &status, &party, &notes, &sub, &disc, &tax, &grand, &ownerID)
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
		DocType: "sales_order", Title: title, Number: docNum, DocDate: docDate, PostingDate: postDate, Party: party, Status: status, Notes: notes,
		Lines: lines, SignLabel: "Disetujui oleh",
		Totals: [][2]string{{"Subtotal", sub}, {"Diskon", disc}, {"Pajak", tax}, {"Total", grand}},
	})
}

// PrintDeliveryNote renders a delivery note WITHOUT any prices or totals (DOC-02, SAL-06).
func (s *Service) PrintDeliveryNote(ctx context.Context, actor *auth.Actor, id string) (string, error) {
	if err := requirePerm(actor, "delivery_notes", "view"); err != nil {
		return "", err
	}
	var branchID, docNum, docDate, postDate, status, party, notes string
	err := s.pool.QueryRow(ctx, `
		SELECT dn.branch_id, COALESCE(dn.doc_number,''), dn.doc_date::text, dn.posting_date::text,
		       dn.status, COALESCE(p.name,''), COALESCE(dn.notes,'')
		FROM delivery_note dn LEFT JOIN party p ON p.id = dn.customer_id WHERE dn.id = $1
	`, id).Scan(&branchID, &docNum, &docDate, &postDate, &status, &party, &notes)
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
		DocType: "delivery_note", Title: "SURAT JALAN", Number: docNum, DocDate: docDate, PostingDate: postDate,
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
		DocType: "sales_invoice", Title: "FAKTUR PENJUALAN", Number: ptrStr(inv.DocNumber), DocDate: inv.DocDate, PostingDate: inv.PostingDate,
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
		DocType: "customer_receipt", Title: title, Number: ptrStr(r.DocNumber), DocDate: r.DocDate, PostingDate: r.PostingDate,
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
		DocType: "sales_return", Title: "RETUR PENJUALAN", Number: ptrStr(r.DocNumber), DocDate: r.DocDate, PostingDate: r.PostingDate,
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
		DocType: "credit_note", Title: title, Number: ptrStr(c.DocNumber), DocDate: c.DocDate, PostingDate: c.PostingDate,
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
	var companyName, companyAddr, branchName string
	if err := s.pool.QueryRow(ctx, `SELECT name, COALESCE(address,'') FROM company LIMIT 1`).Scan(&companyName, &companyAddr); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", shared.Internal("Gagal membaca data perusahaan untuk cetak.", err)
	}
	if branchID != "" {
		if err := s.pool.QueryRow(ctx, `SELECT COALESCE(name,'') FROM branch WHERE id = $1`, branchID).Scan(&branchName); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", shared.Internal("Gagal membaca data cabang untuk cetak.", err)
		}
	}
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="id"><head><meta charset="utf-8"><title>Rekening Koran Pelanggan</title>`)
	b.WriteString(`<style>body{font-family:Inter,Arial,sans-serif;font-size:12px;color:#111;margin:24px}
table{width:100%;border-collapse:collapse;margin-top:10px}th,td{border:1px solid #999;padding:4px 6px}
td.num,th.num{text-align:right}</style></head><body>`)
	b.WriteString(`<h2>` + html.EscapeString(companyName) + `</h2><div>` + html.EscapeString(companyAddr) + `</div>`)
	if branchName != "" {
		b.WriteString(`<div>Cabang: ` + html.EscapeString(branchName) + `</div>`)
	}
	b.WriteString(`<h3>REKENING KORAN PELANGGAN</h3>`)
	b.WriteString(`<div>Pelanggan: ` + html.EscapeString(st.CustomerName) + ` (` + html.EscapeString(st.CustomerCode) + `)</div>`)
	b.WriteString(`<div>Periode: ` + html.EscapeString(st.From) + ` s.d. ` + html.EscapeString(st.To) + `</div>`)
	b.WriteString(`<div>Saldo Awal: <strong>` + html.EscapeString(st.OpeningBalance) + `</strong></div>`)
	b.WriteString(`<table><thead><tr><th>Tanggal</th><th>No Dokumen</th><th>Jenis</th><th class="num">Debit</th><th class="num">Kredit</th><th class="num">Saldo</th></tr></thead><tbody>`)
	for _, l := range st.Lines {
		fmt.Fprintf(&b, `<tr><td>%s</td><td>%s</td><td>%s</td><td class="num">%s</td><td class="num">%s</td><td class="num">%s</td></tr>`,
			html.EscapeString(l.Date), html.EscapeString(l.DocNumber), html.EscapeString(l.SourceType),
			html.EscapeString(l.Debit), html.EscapeString(l.Credit), html.EscapeString(l.RunningBalance))
	}
	b.WriteString(`</tbody></table>`)
	b.WriteString(`<div style="margin-top:8px">Total Debit: ` + html.EscapeString(st.TotalDebit) + ` | Total Kredit: ` + html.EscapeString(st.TotalCredit) + ` | Saldo Akhir: <strong>` + html.EscapeString(st.ClosingBalance) + `</strong></div>`)
	b.WriteString(`</body></html>`)
	return b.String(), nil
}
