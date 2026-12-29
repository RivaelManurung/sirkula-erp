package printtpl

// Tata letak dokumen cetak (A4) untuk dokumen penjualan dan pembelian.
// Semua nilai datang sebagai teks desimal; pemformatan dilakukan tanpa float.

import (
	"context"
	"html"
	"strconv"
	"strings"
	"time"

	"sirkula/api/internal/shared"
	"sirkula/api/internal/signing"
)

// Field adalah pasangan label dan isi pada blok informasi.
type Field struct{ Label, Value string }

// Section adalah tabel tambahan setelah total, misalnya jadwal bayar.
type Section struct {
	Title string
	Head  []string
	Rows  [][]string
}

// Document adalah isi satu dokumen cetak. Uang, jumlah, dan tanggal masih mentah.
type Document struct {
	DocType, ID, Title, Number, Status, Currency string
	BranchID, PartyID, PartyName, PartyLabel     string
	PartyAddress, PartyContact                   string
	Meta, Info                                   []Field
	Lines                                        []Line
	HidePrices, TaxInLines, ShowBank             bool
	Totals                                       [][2]string
	Words                                        string
	Schedule                                     *Section
	Notes, Terms                                 string
	Signers                                      []string
}

// Signer adalah satu kotak tanda tangan.
type Signer struct{ Label, Name string }

// ParseSigners membaca isian "Jabatan | Nama", satu kotak per baris.
func ParseSigners(text string) []Signer {
	var out []Signer
	for _, line := range strings.Split(text, "\n") {
		label, name, _ := strings.Cut(line, "|")
		if label = strings.TrimSpace(label); label != "" {
			out = append(out, Signer{label, strings.TrimSpace(name)})
		}
	}
	return out
}

// Tabel asal tiap jenis dokumen, untuk mencari nama pembuat dan pemosting.
var docTables = map[string]string{
	"quotation": "quotation", "sales_order": "sales_order", "delivery_note": "delivery_note", "sales_invoice": "sales_invoice",
	"customer_receipt": "customer_receipt", "sales_return": "sales_return", "credit_note": "credit_note",
	"purchase_order": "purchase_order", "goods_receipt": "goods_receipt", "vendor_bill": "vendor_bill", "payment": "payment",
	"purchase_return": "purchase_return", "debit_note": "debit_note",
}

type company struct {
	Name, LegalName, NPWP, Address, Phone, Email string
	Branch, BranchAddress, BranchPhone           string
}

// Money memformat teks desimal menjadi gaya Indonesia dengan minimal dua desimal.
func Money(value string) string { return number(value, 2) }

// Qty memformat jumlah tanpa nol ekor.
func Qty(value string) string { return number(value, 0) }

func number(value string, minDecimals int) string {
	s := strings.TrimSpace(value)
	if s == "" {
		return ""
	}
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
	}
	whole, frac, _ := strings.Cut(s, ".")
	frac = strings.TrimRight(frac, "0")
	for len(frac) < minDecimals {
		frac += "0"
	}
	var grouped []string
	for len(whole) > 3 {
		grouped = append([]string{whole[len(whole)-3:]}, grouped...)
		whole = whole[:len(whole)-3]
	}
	out := strings.Join(append([]string{whole}, grouped...), ".")
	if frac != "" {
		out += "," + frac
	}
	if strings.Trim(out, "0.,") == "" {
		sign = ""
	}
	return sign + out
}

// Date mengubah tanggal ISO menjadi "28 Jan 2026"; teks kosong tetap kosong.
func Date(value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	return shared.FormatDateID(value)
}

func isZero(value string) bool { return strings.Trim(strings.TrimSpace(value), "-0.") == "" }

func esc(s string) string { return html.EscapeString(s) }

const documentCSS = `@page{size:A4;margin:14mm 14mm 16mm}
*{box-sizing:border-box}
body{margin:0;background:#eceef1;color:#16181d;font:12px/1.5 Inter,-apple-system,"Segoe UI",Helvetica,Arial,sans-serif;font-variant-numeric:tabular-nums;-webkit-print-color-adjust:exact;print-color-adjust:exact}
.sheet{position:relative;width:210mm;min-height:297mm;margin:20px auto;padding:16mm 15mm;background:#fff;box-shadow:0 8px 30px rgba(15,23,42,.14);display:flex;flex-direction:column;overflow:hidden}
.hint{text-align:center;color:#6b7280;margin:14px 0 -8px}
.head{display:flex;justify-content:space-between;gap:24px;padding-bottom:14px;border-bottom:2px solid #16181d}
.org{max-width:58%}.org h1{margin:0 0 4px;font-size:17px;letter-spacing:-.01em}.org div{color:#4b5563;font-size:11px}
.doc{text-align:right}.doc h2{margin:0;font-size:19px;letter-spacing:.06em}.doc .no{font-size:13px;font-weight:600;margin-top:2px}
.tag{display:inline-block;margin-top:6px;padding:1px 8px;border:1px solid #b91c1c;border-radius:3px;color:#b91c1c;font-size:10px;font-weight:700;letter-spacing:.08em}
.parties{display:flex;justify-content:space-between;gap:32px;margin:16px 0 14px}
.label{color:#6b7280;font-size:10px;font-weight:600;letter-spacing:.08em;text-transform:uppercase;margin-bottom:3px}
.to{max-width:55%}.to strong{display:block;font-size:13px}.to div{color:#4b5563}
.meta{border-collapse:collapse;min-width:220px;align-self:flex-start}.meta td{padding:1px 0;vertical-align:top}.meta td:first-child{color:#6b7280;padding-right:18px}.meta td:last-child{text-align:right;font-weight:500}
.tpl-head{margin-bottom:12px}
table.lines,.body table:not([class]){width:100%;border-collapse:collapse}
.body th{background:#f3f4f6;font-size:10px;font-weight:600;letter-spacing:.06em;text-transform:uppercase;color:#4b5563;text-align:left;padding:7px 8px;border-bottom:1px solid #d1d5db}
.body td{padding:7px 8px;border-bottom:1px solid #e5e7eb;vertical-align:top}
.body th.num,.body td.num{text-align:right;white-space:nowrap}
.body th:first-child,.body td:first-child{padding-left:8px}
thead{display:table-header-group}tr{break-inside:avoid}
.summary{display:flex;justify-content:space-between;gap:28px;margin-top:14px;break-inside:avoid}
.left{flex:1;min-width:0}.block{margin-bottom:11px}.pre{white-space:pre-line}
.words{padding:8px 10px;background:#f9fafb;border-left:3px solid #16181d;font-style:italic}
.totals{width:80mm;border-collapse:collapse;align-self:flex-start}.body .totals td{border:0;padding:3px 8px}.totals td:first-child{color:#4b5563}.totals td:last-child{text-align:right;white-space:nowrap}
.body .totals tr.grand td{border-top:2px solid #16181d;border-bottom:1px solid #16181d;padding:7px 8px;font-size:14px;font-weight:700;color:#16181d}
.sched{margin-top:16px;break-inside:avoid}
.signs{display:flex;justify-content:space-between;gap:24px;margin-top:34px;break-inside:avoid}.sign{width:52mm;text-align:center}
.sign .space{height:64px;border-bottom:1px solid #16181d;margin-bottom:5px}.sign small{display:block;color:#6b7280}.sign .qr{width:26mm;height:26mm;margin:4px auto;display:block;image-rendering:pixelated}
.foot{margin-top:auto;padding-top:10px;border-top:1px solid #e5e7eb;display:flex;justify-content:space-between;color:#9ca3af;font-size:10px}
.wm{position:absolute;top:45%;left:0;right:0;text-align:center;font-size:96px;font-weight:800;letter-spacing:10px;color:rgba(185,28,28,.09);transform:rotate(-24deg);pointer-events:none}
@media print{body{background:#fff}.sheet{width:auto;min-height:265mm;margin:0;padding:0;box-shadow:none;overflow:visible}.hint{display:none}}`

// Render menyusun dokumen menjadi satu halaman HTML mandiri tanpa skrip.
func Render(ctx context.Context, q querier, d Document) string {
	var c company
	// Data kop yang gagal dibaca dibiarkan kosong agar dokumen tetap tercetak.
	_ = q.QueryRow(ctx, `SELECT name, COALESCE(legal_name,''), COALESCE(npwp,''), COALESCE(address,''), COALESCE(phone,''), COALESCE(email,'') FROM company LIMIT 1`).
		Scan(&c.Name, &c.LegalName, &c.NPWP, &c.Address, &c.Phone, &c.Email)
	_ = q.QueryRow(ctx, `SELECT COALESCE(name,''), COALESCE(address,''), COALESCE(phone,'') FROM branch WHERE id = $1`, d.BranchID).
		Scan(&c.Branch, &c.BranchAddress, &c.BranchPhone)
	var npwp, address, contact string
	if d.PartyID != "" {
		_ = q.QueryRow(ctx, `SELECT COALESCE(npwp,'') FROM party WHERE id = $1`, d.PartyID).Scan(&npwp)
		_ = q.QueryRow(ctx, `SELECT concat_ws(', ', NULLIF(address,''), NULLIF(city,''), NULLIF(postal_code,'')) FROM party_address WHERE party_id = $1 ORDER BY is_default DESC, (address_type = 'billing') DESC, created_at LIMIT 1`, d.PartyID).Scan(&address)
		_ = q.QueryRow(ctx, `SELECT concat_ws(' · ', NULLIF(name,''), NULLIF(phone,'')) FROM party_contact WHERE party_id = $1 ORDER BY is_primary DESC, created_at LIMIT 1`, d.PartyID).Scan(&contact)
	}
	if d.PartyAddress != "" {
		address = d.PartyAddress
	}
	if d.PartyContact != "" {
		contact = d.PartyContact
	}
	tpl := Load(ctx, q, d.DocType)
	name := c.LegalName
	if name == "" {
		name = c.Name
	}
	var createdBy, postedBy string
	if table, ok := docTables[d.DocType]; ok && d.ID != "" {
		_ = q.QueryRow(ctx, `SELECT COALESCE(u.name,'') FROM `+table+` t LEFT JOIN app_user u ON u.id = t.created_by WHERE t.id = $1`, d.ID).Scan(&createdBy)
		_ = q.QueryRow(ctx, `SELECT COALESCE(u.name,'') FROM `+table+` t LEFT JOIN app_user u ON u.id = t.posted_by WHERE t.id = $1`, d.ID).Scan(&postedBy)
	}
	// Kolom isian yang bisa dipakai di kop, catatan kaki, dan tanda tangan template.
	total := ""
	if !d.HidePrices && len(d.Totals) > 0 {
		total = Money(d.Totals[len(d.Totals)-1][1])
	}
	date := ""
	if len(d.Meta) > 0 {
		date = d.Meta[0].Value
	}
	words := ""
	if total != "" {
		words = d.Words
	}
	fields := []string{
		"{{nomor}}", d.Number, "{{tanggal}}", date, "{{pihak}}", d.PartyName, "{{total}}", total, "{{terbilang}}", words,
		"{{cabang}}", c.Branch, "{{perusahaan}}", name, "{{dibuat_oleh}}", createdBy, "{{disetujui_oleh}}", postedBy,
	}
	fill := strings.NewReplacer(fields...)
	// Kop berupa HTML yang sudah disanitasi, jadi nilai isiannya harus di-escape.
	escaped := append([]string(nil), fields...)
	for i := 1; i < len(escaped); i += 2 {
		escaped[i] = esc(escaped[i])
	}
	rupiah := d.Currency == "" || d.Currency == "IDR"
	currency := "Rp"
	if !rupiah {
		currency = d.Currency
	}

	var b strings.Builder
	w := b.WriteString
	line := func(prefix, value string) {
		if strings.TrimSpace(value) != "" {
			w(`<div>` + esc(prefix+value) + `</div>`)
		}
	}
	w(`<!DOCTYPE html><html lang="id"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>` + esc(strings.TrimSpace(d.Title+" "+d.Number)) + `</title><style>` + documentCSS + `</style></head><body>`)
	w(`<p class="hint">Cetak atau simpan sebagai PDF dengan Ctrl+P (Mac: ⌘P).</p><main class="sheet">`)
	tag := ""
	switch strings.ToLower(d.Status) {
	case "draft", "pending_approval", "approved":
		w(`<div class="wm">DRAF</div>`)
		tag = "DRAF - belum diposting"
	case "cancelled":
		w(`<div class="wm">DIBATALKAN</div>`)
		tag = "DIBATALKAN"
	}

	w(`<header class="head"><div class="org"><h1>` + esc(name) + `</h1>`)
	line("", c.Address)
	if c.BranchAddress != "" && c.BranchAddress != c.Address {
		line(c.Branch+": ", c.BranchAddress)
	} else {
		line("", c.Branch)
	}
	phone := c.BranchPhone
	if phone == "" {
		phone = c.Phone
	}
	line("", strings.Trim(strings.Join([]string{phone, c.Email}, " · "), " ·"))
	line("NPWP ", c.NPWP)
	number := d.Number
	if number == "" {
		number = "Belum bernomor"
	}
	w(`</div><div class="doc"><h2>` + esc(d.Title) + `</h2><div class="no">` + esc(number) + `</div>`)
	if tag != "" {
		w(`<span class="tag">` + tag + `</span>`)
	}
	w(`</div></header>`)
	w(strings.NewReplacer(escaped...).Replace(tpl.Header()))

	w(`<section class="parties"><div class="to"><div class="label">` + esc(d.PartyLabel) + `</div><strong>` + esc(d.PartyName) + `</strong>`)
	line("", address)
	line("", contact)
	line("NPWP ", npwp)
	w(`</div><table class="meta">`)
	for _, f := range d.Meta {
		if f.Value != "" {
			w(`<tr><td>` + esc(f.Label) + `</td><td>` + esc(f.Value) + `</td></tr>`)
		}
	}
	w(`</table></section><section class="body">`)

	lines := make([]Line, len(d.Lines))
	for i, l := range d.Lines {
		l.Qty, l.Price, l.Total = Qty(l.Qty), Money(l.Price), Money(l.Total)
		lines[i] = l
	}
	if table := tpl.LineTable(d.HidePrices, lines); table != "" {
		w(table)
	} else {
		total := "Jumlah (" + currency + ")"
		if d.TaxInLines {
			total = "Termasuk pajak (" + currency + ")"
		}
		// Dokumen tanpa jumlah (pelunasan, pembayaran) hanya menampilkan uraian dan nilai.
		hasQty := false
		for _, l := range lines {
			hasQty = hasQty || l.Qty != ""
		}
		w(`<table class="lines"><thead><tr><th style="width:8mm">No</th><th>Uraian</th>`)
		if hasQty {
			w(`<th class="num">Jumlah</th><th>Satuan</th>`)
		}
		if !d.HidePrices {
			if hasQty {
				w(`<th class="num">Harga (` + esc(currency) + `)</th>`)
			}
			w(`<th class="num">` + esc(total) + `</th>`)
		}
		w(`</tr></thead><tbody>`)
		for _, l := range lines {
			w(`<tr><td>` + strconv.Itoa(l.No) + `</td><td>` + esc(l.Description) + `</td>`)
			if hasQty {
				w(`<td class="num">` + esc(l.Qty) + `</td><td>` + esc(l.Unit) + `</td>`)
			}
			if !d.HidePrices {
				if hasQty {
					w(`<td class="num">` + esc(l.Price) + `</td>`)
				}
				w(`<td class="num">` + esc(l.Total) + `</td>`)
			}
			w(`</tr>`)
		}
		w(`</tbody></table>`)
	}

	w(`<div class="summary"><div class="left">`)
	block := func(label, value, class string) {
		if strings.TrimSpace(value) != "" {
			w(`<div class="block"><div class="label">` + esc(label) + `</div><div class="` + class + `">` + esc(value) + `</div></div>`)
		}
	}
	if !d.HidePrices && len(d.Totals) > 0 && d.Words != "" && rupiah {
		block("Terbilang", strings.ToUpper(d.Words[:1])+d.Words[1:], "words")
	}
	for _, f := range d.Info {
		block(f.Label, f.Value, "pre")
	}
	if d.ShowBank {
		var banks string
		_ = q.QueryRow(ctx, `SELECT COALESCE(string_agg(bank_name || ' ' || account_number || ' a.n. ' || $2, E'\n' ORDER BY code), '') FROM bank_account WHERE branch_id = $1 AND active AND COALESCE(bank_name,'') <> '' AND COALESCE(account_number,'') <> ''`, d.BranchID, name).Scan(&banks)
		block("Pembayaran transfer ke", banks, "pre")
	}
	block("Catatan", d.Notes, "pre")
	block("Syarat dan ketentuan", d.Terms, "pre")
	if tpl != nil && strings.TrimSpace(tpl.FooterNotes) != "" {
		w(`<div class="block pre">` + esc(fill.Replace(tpl.FooterNotes)) + `</div>`)
	}
	w(`</div>`)
	if !d.HidePrices && len(d.Totals) > 0 {
		w(`<table class="totals">`)
		for i, t := range d.Totals {
			last := i == len(d.Totals)-1
			// Baris bernilai nol (diskon, biaya, potongan) tidak perlu ditampilkan.
			if !last && i > 0 && isZero(t[1]) {
				continue
			}
			class, value := "", Money(t[1])
			if last {
				class, value = ` class="grand"`, currency+" "+value
			}
			w(`<tr` + class + `><td>` + esc(t[0]) + `</td><td>` + esc(value) + `</td></tr>`)
		}
		w(`</table>`)
	}
	w(`</div>`)

	if s := d.Schedule; s != nil && len(s.Rows) > 0 {
		w(`<div class="sched"><div class="label">` + esc(s.Title) + `</div><table><thead><tr>`)
		for _, h := range s.Head {
			w(`<th>` + esc(h) + `</th>`)
		}
		w(`</tr></thead><tbody>`)
		for _, row := range s.Rows {
			w(`<tr>`)
			for _, cell := range row {
				w(`<td>` + esc(cell) + `</td>`)
			}
			w(`</tr>`)
		}
		w(`</tbody></table></div>`)
	}
	w(`</section><div class="signs">`)
	var signers []Signer
	if tpl != nil {
		signers = ParseSigners(tpl.Signers)
	}
	if len(signers) == 0 {
		// Nama terisi otomatis untuk pihak kita; penerima dan pemasok menulis sendiri.
		for _, label := range d.Signers {
			signer := Signer{Label: label}
			switch label {
			case "Dibuat oleh", "Disiapkan oleh":
				signer.Name = "{{dibuat_oleh}}"
			case "Hormat kami", "Disetujui oleh", "Dibayar oleh":
				signer.Name = "{{disetujui_oleh}}"
			}
			signers = append(signers, signer)
		}
	}
	// Tanda tangan elektronik yang masih sah menggantikan kotak manual terakhir.
	var signed []signing.Signature
	if list, err := signing.Current().List(ctx, q, d.DocType, d.ID); err == nil {
		for _, g := range list {
			if g.State == "valid" {
				signed = append(signed, g)
			}
		}
	}
	if len(signed) > 0 {
		// Hanya kotak penyetuju kita yang diganti; kotak penerima atau pemasok tetap.
		for i, signer := range signers {
			if signer.Label == "Hormat kami" || signer.Label == "Disetujui oleh" || strings.Contains(signer.Name, "{{disetujui_oleh}}") {
				signers = append(signers[:i:i], signers[i+1:]...)
				break
			}
		}
	}
	for _, signer := range signers {
		under := `<small>Nama jelas dan tanggal</small>`
		if who := strings.TrimSpace(fill.Replace(signer.Name)); who != "" {
			under = `<strong>` + esc(who) + `</strong>`
		}
		w(`<div class="sign"><div>` + esc(fill.Replace(signer.Label)) + `</div><div class="space"></div>` + under + `</div>`)
	}
	for _, g := range signed {
		w(`<div class="sign"><div>Disetujui secara elektronik</div><img class="qr" alt="QR verifikasi" src="` + signing.QR(g) + `"><strong>` + esc(g.Name) + `</strong><small>` + esc(shared.FormatWIB(g.At)) + `</small></div>`)
	}
	w(`</div><div style="height:16px"></div><footer class="foot"><span>` + esc(strings.TrimSpace(name+" · "+d.Number)) + `</span><span>Dicetak: ` + esc(shared.FormatWIB(time.Now())) + `</span></footer></main></body></html>`)
	return b.String()
}
