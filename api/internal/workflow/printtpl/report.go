package printtpl

// Laporan cetak (A4) berbentuk tabel. Angka desimal dan tanggal ISO pada sel
// diformat di sini sehingga setiap laporan tampil sama.

import (
	"regexp"
	"strings"
	"time"

	"sirkula/api/internal/shared"
)

var (
	decimalCell = regexp.MustCompile(`^-?\d+\.\d+$`)
	dateCell    = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	noteAmount  = regexp.MustCompile(`-?\d+\.\d{2}\b`)
	textDate    = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}\b`)
	noteBool    = strings.NewReplacer(": true", ": Ya", ": false", ": Tidak")
)

// Kode basis data yang tidak boleh tampil apa adanya.
var cellCodes = map[string]string{
	"asset": "Aset", "liability": "Kewajiban", "equity": "Ekuitas", "revenue": "Pendapatan", "expense": "Beban", "cogs": "HPP",
	"sales_invoice": "Faktur penjualan", "customer_receipt": "Penerimaan", "credit_note": "Nota kredit", "debit_note": "Nota debit",
	"sales_return": "Retur penjualan", "pos_sale": "Penjualan kasir", "opening_balance": "Saldo awal", "write_off": "Penghapusan piutang",
	"draft": "Draf", "finalized": "Final", "matched": "Cocok", "partial": "Sebagian", "unmatched": "Belum cocok",
}

// Cell memformat satu sel laporan.
func Cell(value string) string {
	switch {
	case decimalCell.MatchString(value):
		if i := strings.IndexByte(value, '.'); len(value)-i-1 == 2 {
			return Money(value)
		}
		return Qty(value)
	case dateCell.MatchString(value):
		return Date(value)
	}
	if label, ok := cellCodes[value]; ok {
		return label
	}
	return value
}

const reportCSS = `.report h3{margin:14px 0 2px;font-size:15px}.report .sub{color:#4b5563;margin-bottom:10px}
.report table{width:100%;border-collapse:collapse;font-size:11px}.report tfoot td{border-top:2px solid #16181d;border-bottom:1px solid #16181d;font-weight:700}
.notes{margin-top:12px;color:#4b5563;font-size:11px}`

// Report menyusun laporan tabel mandiri tanpa skrip. total boleh nil.
func Report(company, title, subtitle string, headers []string, rows [][]string, total, notes []string) []byte {
	// Kolom rata kanan bila seluruh isinya angka desimal.
	numeric := make([]bool, len(headers))
	for i := range headers {
		seen := false
		ok := true
		for _, row := range rows {
			if i < len(row) && row[i] != "" {
				seen = true
				ok = ok && decimalCell.MatchString(row[i])
			}
		}
		numeric[i] = seen && ok
	}
	wide := len(headers) > 6
	var b strings.Builder
	w := b.WriteString
	class := func(i int) string {
		if i < len(numeric) && numeric[i] {
			return ` class="num"`
		}
		return ""
	}
	w(`<!DOCTYPE html><html lang="id"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>` + esc(title) + `</title><style>` + documentCSS + reportCSS)
	if wide {
		w(`@page{size:A4 landscape}.sheet{width:297mm;min-height:210mm}@media print{.sheet{width:auto;min-height:180mm}}`)
	}
	w(`</style></head><body><p class="hint">Cetak atau simpan sebagai PDF dengan Ctrl+P (Mac: ⌘P).</p><main class="sheet body report">`)
	w(`<header class="head"><div class="org"><h1>` + esc(company) + `</h1></div><div class="doc"><h2>` + esc(strings.ToUpper(title)) + `</h2></div></header>`)
	if subtitle != "" {
		w(`<div class="sub" style="margin-top:10px">` + esc(textDate.ReplaceAllStringFunc(subtitle, Date)) + `</div>`)
	}
	w(`<table class="lines"><thead><tr>`)
	for i, h := range headers {
		w(`<th` + class(i) + `>` + esc(h) + `</th>`)
	}
	w(`</tr></thead><tbody>`)
	for _, row := range rows {
		w(`<tr>`)
		for i, cell := range row {
			w(`<td` + class(i) + `>` + esc(Cell(cell)) + `</td>`)
		}
		w(`</tr>`)
	}
	w(`</tbody>`)
	if len(total) > 0 {
		w(`<tfoot><tr>`)
		for i, cell := range total {
			w(`<td` + class(i) + `>` + esc(Cell(cell)) + `</td>`)
		}
		w(`</tr></tfoot>`)
	}
	w(`</table>`)
	if len(notes) > 0 {
		w(`<div class="notes">`)
		for _, n := range notes {
			w(`<div>` + esc(textDate.ReplaceAllStringFunc(noteBool.Replace(noteAmount.ReplaceAllStringFunc(n, Money)), Date)) + `</div>`)
		}
		w(`</div>`)
	}
	w(`<div style="height:16px"></div><footer class="foot"><span>` + esc(company) + `</span><span>Dicetak: ` + esc(shared.FormatWIB(time.Now())) + `</span></footer></main></body></html>`)
	return []byte(b.String())
}
