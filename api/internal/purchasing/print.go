package purchasing

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/workflow/printtpl"
)

type printLine struct {
	No          int
	Description string
	Qty         string
	Unit        string
	Price       string
	Total       string
}

type printDoc struct {
	DocType         string
	Title           string
	Number          string
	DocDate         string
	PostingDate     string
	Party           string
	PartyAddress    string
	PartyContact    string
	ShippingAddress string
	BillingAddress  string
	PaymentTerm     string
	PaymentSchedule []POPaymentScheduleLine
	Warehouse       string
	TermsText       string
	Branch          string
	Status          string
	Notes           string
	Lines           []printLine
	Totals          [][2]string
	SignLabel       string
}

// PrintPurchaseOrder renders a purchase order as printable HTML (DOC-02, DOC-10).
func (s *Service) PrintPurchaseOrder(ctx context.Context, actor *auth.Actor, id string) (string, error) {
	po, err := s.GetPurchaseOrder(ctx, actor, id)
	if err != nil {
		return "", err
	}
	if err := auth.Authorize(actor, "purchase_orders:view", po.BranchID); err != nil {
		return "", err
	}
	hideCost := actor.ShouldHideCostForBranch("purchase_orders:view", po.BranchID)
	lines := []printLine{}
	for i, l := range po.Lines {
		desc := strings.TrimSpace(l.ItemName)
		if d := strings.TrimSpace(deref(l.Description)); d != "" && !strings.EqualFold(d, desc) {
			if desc == "" {
				desc = d
			} else {
				desc = desc + " - " + d
			}
		}
		price, lineTotal := l.UnitPrice, l.LineTotal
		if hideCost {
			price, lineTotal = "", ""
		}
		lines = append(lines, printLine{No: i + 1, Description: desc, Qty: l.Qty, Unit: l.UOMName, Price: price, Total: lineTotal})
	}
	vendorAddr := strings.TrimSpace(deref(po.VendorAddressSnapshot))
	var payTermName string
	if vendorAddr == "" {
		if err := s.pool.QueryRow(ctx, `
			SELECT COALESCE(address, '') || CASE WHEN COALESCE(city, '') <> '' THEN ', ' || city ELSE '' END
			FROM party_address WHERE party_id = $1
			ORDER BY is_default DESC, (address_type = 'billing') DESC, created_at ASC LIMIT 1
		`, po.VendorID).Scan(&vendorAddr); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", shared.Internal("Gagal membaca alamat pemasok untuk cetak.", err)
		}
	}
	if po.PaymentTermID != nil && *po.PaymentTermID != "" {
		if err := s.pool.QueryRow(ctx, `SELECT COALESCE(name, '') FROM payment_term WHERE id = $1`, *po.PaymentTermID).Scan(&payTermName); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", shared.Internal("Gagal membaca termin pembayaran untuk cetak.", err)
		}
	}
	totals := [][2]string{}
	if !hideCost {
		totals = [][2]string{{"Subtotal", po.Subtotal}, {"Diskon", po.DiscountTotal}}
		if mustDec(po.HeaderDiscountAmount).IsPositive() {
			totals = append(totals, [2]string{"Diskon Total", po.HeaderDiscountAmount})
		}
		totals = append(totals, [2]string{"Pajak", po.TaxTotal}, [2]string{"Biaya", po.ChargesTotal})
		if !mustDec(po.RoundingAdjustment).IsZero() {
			totals = append(totals, [2]string{"Pembulatan", po.RoundingAdjustment})
		}
		totals = append(totals, [2]string{"Total", po.GrandTotal})
	}
	var paySched []POPaymentScheduleLine
	if !hideCost {
		paySched = po.PaymentSchedule
	}
	d := printDoc{Title: "PESANAN PEMBELIAN", Number: deref(po.Number), DocDate: po.DocDate, PostingDate: po.PostingDate,
		Party: po.VendorName, PartyAddress: vendorAddr, PartyContact: deref(po.VendorContactSnapshot),
		ShippingAddress: deref(po.ShippingAddressSnapshot), BillingAddress: deref(po.BillingAddressSnapshot),
		PaymentTerm: payTermName, PaymentSchedule: paySched, Warehouse: po.WarehouseName,
		TermsText: deref(po.TermsText), Status: po.Status, Notes: deref(po.Notes), Lines: lines, SignLabel: "Disetujui oleh",
		Totals: totals}
	_ = s.bumpPrintCount(ctx, "purchase_order", id)
	d.DocType = "purchase_order"
	return s.renderPrintHTML(ctx, po.BranchID, d)
}

func (s *Service) PrintGoodsReceipt(ctx context.Context, actor *auth.Actor, id string) (string, error) {
	g, err := s.GetGoodsReceipt(ctx, actor, id)
	if err != nil {
		return "", err
	}
	if err := auth.Authorize(actor, "goods_receipts:view", g.BranchID); err != nil {
		return "", err
	}
	lines := []printLine{}
	for i, l := range g.Lines {
		lines = append(lines, printLine{No: i + 1, Description: strings.TrimSpace(l.ItemName + " " + deref(l.Description)), Qty: l.QtyReceived, Unit: l.UOMName, Price: l.UnitCost, Total: l.LineValue})
	}
	d := printDoc{Title: "PENERIMAAN BARANG", Number: deref(g.Number), DocDate: g.DocDate, PostingDate: g.PostingDate, Party: g.VendorName,
		Status: g.Status, Notes: deref(g.Notes), Lines: lines, SignLabel: "Diterima oleh"}
	_ = s.bumpPrintCount(ctx, "goods_receipt", id)
	d.DocType = "goods_receipt"
	return s.renderPrintHTML(ctx, g.BranchID, d)
}

func (s *Service) PrintVendorBill(ctx context.Context, actor *auth.Actor, id string) (string, error) {
	b, err := s.GetVendorBill(ctx, actor, id)
	if err != nil {
		return "", err
	}
	if err := auth.Authorize(actor, "invoices_payments:view", b.BranchID); err != nil {
		return "", err
	}
	lines := []printLine{}
	for i, l := range b.Lines {
		desc := strings.TrimSpace(l.ItemName)
		if d := strings.TrimSpace(l.Description); d != "" && !strings.EqualFold(d, desc) {
			if desc == "" {
				desc = d
			} else {
				desc = desc + " - " + d
			}
		}
		unit := s.lookupUOMName(ctx, deref(l.UOMID))
		lines = append(lines, printLine{No: i + 1, Description: desc, Qty: l.Qty, Unit: unit, Price: l.UnitPrice, Total: l.LineTotal})
	}
	d := printDoc{Title: "TAGIHAN PEMASOK", Number: deref(b.Number), DocDate: b.DocDate, PostingDate: b.PostingDate, Party: b.VendorName,
		Status: b.Status, Notes: deref(b.Notes), Lines: lines, SignLabel: "Disetujui oleh",
		Totals: [][2]string{{"Subtotal", b.Subtotal}, {"Diskon", b.DiscountTotal}, {"Pajak", b.TaxTotal}, {"Biaya", b.ChargesTotal}, {"Total", b.GrandTotal}, {"Potongan PPh", b.WithholdingAmount}, {"Jumlah dibayar", b.AmountPayable}}}
	_ = s.bumpPrintCount(ctx, "vendor_bill", id)
	d.DocType = "vendor_bill"
	return s.renderPrintHTML(ctx, b.BranchID, d)
}

func (s *Service) PrintPayment(ctx context.Context, actor *auth.Actor, id string) (string, error) {
	p, err := s.GetPayment(ctx, actor, id)
	if err != nil {
		return "", err
	}
	if err := auth.Authorize(actor, "invoices_payments:view", p.BranchID); err != nil {
		return "", err
	}
	title := "BUKTI PEMBAYARAN"
	if p.Kind == "advance" {
		title = "BUKTI UANG MUKA PEMASOK"
	}
	lines := []printLine{}
	for i, a := range p.Allocations {
		if a.Status != "aktif" {
			continue
		}
		desc := "Uang muka/kelebihan bayar"
		if a.BillNumber != "" {
			desc = "Pelunasan tagihan " + a.BillNumber
		}
		lines = append(lines, printLine{No: i + 1, Description: desc, Qty: "", Unit: "", Price: a.Amount, Total: a.Amount})
	}
	d := printDoc{Title: title, Number: deref(p.Number), DocDate: p.DocDate, PostingDate: p.PostingDate, Party: p.VendorName,
		Status: p.Status, Notes: deref(p.Notes), Lines: lines, SignLabel: "Dibayar oleh",
		Totals: [][2]string{{"Jumlah", p.Amount}, {"Potongan PPh", p.PPhAmount}, {"Biaya bank", p.FeeAmount}, {"Dibayar dari kas/bank", p.BankAmount}}}
	_ = s.bumpPrintCount(ctx, "payment", id)
	d.DocType = "payment"
	return s.renderPrintHTML(ctx, p.BranchID, d)
}

func (s *Service) PrintPurchaseReturn(ctx context.Context, actor *auth.Actor, id string) (string, error) {
	r, err := s.GetPurchaseReturn(ctx, actor, id)
	if err != nil {
		return "", err
	}
	if err := auth.Authorize(actor, "invoices_payments:view", r.BranchID); err != nil {
		return "", err
	}
	lines := []printLine{}
	total := "0.00"
	for i, l := range r.Lines {
		lines = append(lines, printLine{No: i + 1, Description: l.ItemName, Qty: l.Qty, Unit: s.lookupUOMName(ctx, l.UOMID), Price: l.UnitCost, Total: l.TotalAmount})
		total = shared.FormatMoney(mustDec(total).Add(mustDec(l.TotalAmount)).Add(mustDec(l.GrniAmount)))
	}
	d := printDoc{Title: "RETUR PEMBELIAN", Number: deref(r.Number), DocDate: r.DocDate, PostingDate: r.PostingDate, Party: r.VendorName,
		Status: r.Status, Notes: r.Reason, Lines: lines, SignLabel: "Disetujui oleh", Totals: [][2]string{{"Nilai retur", total}}}
	_ = s.bumpPrintCount(ctx, "purchase_return", id)
	d.DocType = "purchase_return"
	return s.renderPrintHTML(ctx, r.BranchID, d)
}

func (s *Service) PrintDebitNote(ctx context.Context, actor *auth.Actor, id string) (string, error) {
	d, err := s.GetDebitNote(ctx, actor, id)
	if err != nil {
		return "", err
	}
	if err := auth.Authorize(actor, "invoices_payments:view", d.BranchID); err != nil {
		return "", err
	}
	title := "NOTA DEBIT"
	if d.Direction == "credit" {
		title = "NOTA KREDIT"
	}
	lines := []printLine{}
	for i, l := range d.Lines {
		lines = append(lines, printLine{No: i + 1, Description: l.Description, Qty: l.Qty, Unit: "", Price: l.UnitPrice, Total: l.LineTotal})
	}
	pd := printDoc{Title: title, Number: deref(d.Number), DocDate: d.DocDate, PostingDate: d.PostingDate, Party: d.VendorName,
		Status: d.Status, Notes: d.Reason, Lines: lines, SignLabel: "Disetujui oleh",
		Totals: [][2]string{{"Subtotal", d.Subtotal}, {"Pajak", d.TaxTotal}, {"Total", d.GrandTotal}}}
	_ = s.bumpPrintCount(ctx, "debit_note", id)
	pd.DocType = "debit_note"
	return s.renderPrintHTML(ctx, d.BranchID, pd)
}

func (s *Service) bumpPrintCount(ctx context.Context, table, id string) error {
	_, err := s.pool.Exec(ctx, `UPDATE `+table+` SET print_count = print_count + 1 WHERE id = $1`, id)
	return err
}

func (s *Service) renderPrintHTML(ctx context.Context, branchID string, d printDoc) (string, error) {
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
	}
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="id"><head><meta charset="utf-8"><title>` + html.EscapeString(d.Title+" "+d.Number) + `</title>`)
	b.WriteString(`<style>body{font-family:Arial,Helvetica,sans-serif;font-size:12px;color:#111;margin:24px;position:relative}
.wm{position:fixed;top:40%;left:10%;font-size:96px;color:rgba(200,0,0,.15);transform:rotate(-24deg);font-weight:bold;letter-spacing:8px}
h1{font-size:16px;margin:0 0 4px}.head{display:flex;justify-content:space-between;border-bottom:2px solid #333;padding-bottom:8px;margin-bottom:12px}
table{width:100%;border-collapse:collapse;margin-top:10px}th,td{border:1px solid #999;padding:4px 6px;text-align:left}
td.num,th.num{text-align:right}.meta td{border:none;padding:2px 6px}.tot td{border:none;padding:2px 6px;font-weight:bold}
.sign{margin-top:40px;display:flex;justify-content:space-between}.sign div{width:200px;text-align:center;border-top:1px solid #333;padding-top:4px}
.note{margin-top:10px;font-style:italic}</style></head><body>`)
	b.WriteString(watermark)
	b.WriteString(`<div class="head"><div><h1>` + html.EscapeString(companyName) + `</h1><div>` + html.EscapeString(companyAddr) + `</div><div>Cabang: ` + html.EscapeString(branchName) + `</div></div>`)
	b.WriteString(`<div><h1>` + html.EscapeString(d.Title) + `</h1><div>No: ` + html.EscapeString(orDash(d.Number)) + `</div><div>Status: ` + html.EscapeString(statusLabel) + `</div></div></div>`)
	tpl := printtpl.Load(ctx, s.pool, d.DocType)
	b.WriteString(tpl.Header())
	b.WriteString(`<table class="meta"><tr><td>Tanggal dokumen</td><td>` + html.EscapeString(d.DocDate) + `</td><td>Tanggal posting</td><td>` + html.EscapeString(d.PostingDate) + `</td></tr>`)
	b.WriteString(`<tr><td>Pihak</td><td>` + html.EscapeString(d.Party) + `</td>`)
	if d.Warehouse != "" {
		b.WriteString(`<td>Gudang tujuan</td><td>` + html.EscapeString(d.Warehouse) + `</td>`)
	} else {
		b.WriteString(`<td colspan="2"></td>`)
	}
	b.WriteString(`</tr>`)
	if d.PartyAddress != "" || d.PaymentTerm != "" {
		b.WriteString(`<tr><td>Alamat</td><td>` + html.EscapeString(orDash(d.PartyAddress)) + `</td><td>Termin bayar</td><td>` + html.EscapeString(orDash(d.PaymentTerm)) + `</td></tr>`)
	}
	if d.PartyContact != "" {
		b.WriteString(`<tr><td>Kontak pemasok</td><td colspan="3">` + html.EscapeString(d.PartyContact) + `</td></tr>`)
	}
	if d.ShippingAddress != "" || d.BillingAddress != "" {
		b.WriteString(`<tr><td>Alamat kirim</td><td>` + html.EscapeString(orDash(d.ShippingAddress)) + `</td><td>Alamat tagih</td><td>` + html.EscapeString(orDash(d.BillingAddress)) + `</td></tr>`)
	}
	b.WriteString(`</table>`)
	tplLines := make([]printtpl.Line, len(d.Lines))
	for i, l := range d.Lines {
		tplLines[i] = printtpl.Line(l)
	}
	if table := tpl.LineTable(false, tplLines); table != "" {
		b.WriteString(table)
	} else {
		b.WriteString(`<table><thead><tr><th>No</th><th>Uraian</th><th class="num">Jumlah</th><th>Satuan</th><th class="num">Harga</th><th class="num">Total</th></tr></thead><tbody>`)
		for _, l := range d.Lines {
			fmt.Fprintf(&b, `<tr><td>%d</td><td>%s</td><td class="num">%s</td><td>%s</td><td class="num">%s</td><td class="num">%s</td></tr>`,
				l.No, html.EscapeString(l.Description), html.EscapeString(l.Qty), html.EscapeString(l.Unit), html.EscapeString(l.Price), html.EscapeString(l.Total))
		}
		b.WriteString(`</tbody></table>`)
	}
	if len(d.Totals) > 0 {
		b.WriteString(`<table class="tot">`)
		for _, t := range d.Totals {
			fmt.Fprintf(&b, `<tr><td style="text-align:right;width:80%%">%s</td><td class="num" style="width:20%%">%s</td></tr>`, html.EscapeString(t[0]), html.EscapeString(t[1]))
		}
		b.WriteString(`</table>`)
	}
	if len(d.Totals) > 0 {
		last := d.Totals[len(d.Totals)-1]
		b.WriteString(`<div class="note">Terbilang: ` + html.EscapeString(TerbilangRupiah(last[1])) + `</div>`)
	}
	if len(d.PaymentSchedule) > 0 {
		b.WriteString(`<div style="margin-top:12px"><strong>Jadwal Bayar</strong><table><thead><tr><th>No</th><th>Jatuh Tempo</th><th class="num">Porsi (%)</th><th class="num">Nilai</th><th>Keterangan</th></tr></thead><tbody>`)
		for _, ps := range d.PaymentSchedule {
			fmt.Fprintf(&b, `<tr><td>%d</td><td>%s</td><td class="num">%s</td><td class="num">%s</td><td>%s</td></tr>`,
				ps.LineNo, html.EscapeString(ps.DueDate), html.EscapeString(ps.PortionPercent), html.EscapeString(ps.Amount), html.EscapeString(orDash(deref(ps.Description))))
		}
		b.WriteString(`</tbody></table></div>`)
	}
	if d.Notes != "" {
		b.WriteString(`<div class="note">Catatan: ` + html.EscapeString(d.Notes) + `</div>`)
	}
	if d.TermsText != "" {
		b.WriteString(`<div class="note">Syarat &amp; Ketentuan: ` + html.EscapeString(d.TermsText) + `</div>`)
	}
	b.WriteString(tpl.Footer())
	b.WriteString(`<div class="sign"><div>Dibuat oleh</div><div>` + html.EscapeString(d.SignLabel) + `</div></div>`)
	b.WriteString(`<div class="note">Dicetak: ` + shared.FormatWIB(time.Now()) + `</div>`)
	b.WriteString(`</body></html>`)
	return b.String(), nil
}

func (s *Service) lookupUOMName(ctx context.Context, uomID string) string {
	uomID = strings.TrimSpace(uomID)
	if uomID == "" {
		return ""
	}
	var name string
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(NULLIF(name, ''), code) FROM uom WHERE id = $1`, uomID).Scan(&name); err == nil && name != "" {
		return name
	}
	return strings.TrimPrefix(strings.ToUpper(uomID), "UOM-")
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

var _ = errors.Is
var _ = pgx.ErrNoRows

// TerbilangRupiah converts an amount string to Indonesian words (DOC-10).
func TerbilangRupiah(amount string) string {
	s := strings.TrimSpace(amount)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	parts := strings.SplitN(s, ".", 2)
	intPart := parts[0]
	frac := "00"
	if len(parts) == 2 {
		frac = parts[1] + "00"
		frac = frac[:2]
	}
	words := strings.TrimSpace(terbilangString(intPart))
	if words == "" {
		words = "nol"
	}
	if neg {
		words = "minus " + words
	}
	if frac == "00" {
		return words + " rupiah"
	}
	return words + " rupiah " + frac + " sen"
}

var satuan = []string{"", "satu", "dua", "tiga", "empat", "lima", "enam", "tujuh", "delapan", "sembilan", "sepuluh", "sebelas"}

func terbilangString(num string) string {
	num = strings.TrimLeft(strings.TrimSpace(num), "0")
	if num == "" {
		return ""
	}
	ln := len(num)
	switch {
	case ln == 1:
		return satuan[int(num[0]-'0')]
	case ln == 2:
		v := int(num[0]-'0')*10 + int(num[1]-'0')
		if v < 12 {
			return satuan[v]
		}
		if v < 20 {
			return satuan[v-10] + " belas"
		}
		t := satuan[v/10] + " puluh"
		if r := terbilangString(num[1:]); r != "" {
			t += " " + r
		}
		return t
	case ln == 3:
		v := int(num[0] - '0')
		prefix := ""
		if v == 1 {
			prefix = "seratus"
		} else if v > 1 {
			prefix = satuan[v] + " ratus"
		}
		r := terbilangString(num[1:])
		if r != "" {
			if prefix != "" {
				return prefix + " " + r
			}
			return r
		}
		return prefix
	default:
		groups := []string{}
		for i := ln; i > 0; i -= 3 {
			start := i - 3
			if start < 0 {
				start = 0
			}
			groups = append([]string{num[start:i]}, groups...)
		}
		names := []string{"", "ribu", "juta", "miliar", "triliun"}
		var parts []string
		for i, g := range groups {
			scale := len(groups) - 1 - i
			v := strings.TrimLeft(g, "0")
			if v == "" {
				continue
			}
			if scale == 1 && v == "1" {
				parts = append(parts, "seribu")
				continue
			}
			w := terbilangString(v)
			if w != "" {
				if names[scale] != "" {
					w += " " + names[scale]
				}
				parts = append(parts, w)
			}
		}
		return strings.Join(parts, " ")
	}
}
