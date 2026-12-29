package purchasing

import (
	"context"
	"errors"
	"strconv"
	"strings"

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
	ID              string
	PartyID         string
	Currency        string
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
		ID: po.ID, PartyID: po.VendorID, Currency: po.Currency, Party: po.VendorName, PartyAddress: vendorAddr, PartyContact: deref(po.VendorContactSnapshot),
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
	d := printDoc{Title: "PENERIMAAN BARANG", Number: deref(g.Number), DocDate: g.DocDate, PostingDate: g.PostingDate, ID: g.ID, PartyID: g.VendorID, Party: g.VendorName,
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
	d := printDoc{Title: "TAGIHAN PEMASOK", Number: deref(b.Number), DocDate: b.DocDate, PostingDate: b.PostingDate, ID: b.ID, PartyID: b.VendorID, Party: b.VendorName,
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
	d := printDoc{Title: title, Number: deref(p.Number), DocDate: p.DocDate, PostingDate: p.PostingDate, ID: p.ID, PartyID: p.VendorID, Party: p.VendorName,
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
	d := printDoc{Title: "RETUR PEMBELIAN", Number: deref(r.Number), DocDate: r.DocDate, PostingDate: r.PostingDate, ID: r.ID, PartyID: r.VendorID, Party: r.VendorName,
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
	pd := printDoc{Title: title, Number: deref(d.Number), DocDate: d.DocDate, PostingDate: d.PostingDate, ID: d.ID, PartyID: d.VendorID, Party: d.VendorName,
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
	lines := make([]printtpl.Line, len(d.Lines))
	for i, l := range d.Lines {
		lines[i] = printtpl.Line(l)
	}
	doc := printtpl.Document{
		DocType: d.DocType, ID: d.ID, Title: d.Title, Number: d.Number, Status: d.Status, BranchID: branchID, Currency: d.Currency,
		PartyID: d.PartyID, PartyName: d.Party, PartyLabel: "Pemasok", PartyAddress: d.PartyAddress, PartyContact: d.PartyContact,
		Meta:  []printtpl.Field{{Label: "Tanggal", Value: printtpl.Date(d.DocDate)}, {Label: "Termin bayar", Value: d.PaymentTerm}, {Label: "Gudang tujuan", Value: d.Warehouse}},
		Info:  []printtpl.Field{{Label: "Alamat kirim", Value: d.ShippingAddress}, {Label: "Alamat tagih", Value: d.BillingAddress}},
		Lines: lines, Totals: d.Totals, Notes: d.Notes, Terms: d.TermsText,
		Signers: []string{"Dibuat oleh", d.SignLabel},
	}
	if d.DocType == "purchase_order" {
		doc.Signers = append(doc.Signers, "Konfirmasi pemasok")
	}
	for _, t := range d.Totals {
		if t[0] == "Pajak" && strings.Trim(t[1], "0.") != "" {
			doc.TaxInLines = true
		}
	}
	if len(d.Totals) > 0 {
		doc.Words = TerbilangRupiah(d.Totals[len(d.Totals)-1][1])
	}
	if len(d.PaymentSchedule) > 0 {
		section := &printtpl.Section{Title: "Jadwal bayar", Head: []string{"No", "Jatuh tempo", "Porsi (%)", "Nilai", "Keterangan"}}
		for _, ps := range d.PaymentSchedule {
			section.Rows = append(section.Rows, []string{strconv.Itoa(ps.LineNo), printtpl.Date(ps.DueDate), printtpl.Qty(ps.PortionPercent), printtpl.Money(ps.Amount), deref(ps.Description)})
		}
		doc.Schedule = section
	}
	return printtpl.Render(ctx, s.pool, doc), nil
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
