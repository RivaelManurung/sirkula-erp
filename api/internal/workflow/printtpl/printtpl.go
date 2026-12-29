// Package printtpl memuat template cetak (DOC-05) untuk dipakai perender dokumen.
// Paket daun: tidak bergantung pada paket domain.
package printtpl

import (
	"context"
	"encoding/json"
	"html"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	nethtml "golang.org/x/net/html"
)

// Column adalah satu kolom tabel baris pada cetakan.
type Column struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Visible bool   `json:"visible"`
}

// DefaultColumns adalah urutan dan label bawaan.
func DefaultColumns() []Column {
	return []Column{
		{"no", "No", true}, {"description", "Uraian", true}, {"qty", "Jumlah", true},
		{"unit", "Satuan", true}, {"price", "Harga", true}, {"total", "Total", true},
	}
}

// Line adalah satu baris dokumen yang sudah berupa teks.
type Line struct {
	No                                   int
	Description, Qty, Unit, Price, Total string
}

// Template adalah template aktif bawaan untuk satu jenis dokumen.
type Template struct {
	HeaderHTML  string
	Columns     []Column
	FooterNotes string
	Signers     string
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Load mengembalikan nil bila jenis dokumen tidak punya template bawaan aktif.
// Kegagalan membaca juga mengembalikan nil agar dokumen tetap bisa dicetak.
func Load(ctx context.Context, q querier, docType string) *Template {
	if docType == "" {
		return nil
	}
	var t Template
	var cols []byte
	if err := q.QueryRow(ctx, `
		SELECT header_html, columns_json, footer_notes, signers FROM print_template
		WHERE doc_type = $1 AND is_default AND active
		ORDER BY updated_at DESC, id LIMIT 1
	`, docType).Scan(&t.HeaderHTML, &cols, &t.FooterNotes, &t.Signers); err != nil {
		return nil
	}
	_ = json.Unmarshal(cols, &t.Columns)
	return &t
}

// Header mengembalikan kop tambahan yang sudah disanitasi ulang.
func (t *Template) Header() string {
	if t == nil || strings.TrimSpace(t.HeaderHTML) == "" {
		return ""
	}
	return `<div class="tpl-head" style="margin-bottom:12px">` + Sanitize(t.HeaderHTML) + `</div>`
}

// Footer mengembalikan catatan kaki sebagai teks biasa.
func (t *Template) Footer() string {
	if t == nil || strings.TrimSpace(t.FooterNotes) == "" {
		return ""
	}
	return `<div class="note" style="white-space:pre-line">` + html.EscapeString(t.FooterNotes) + `</div>`
}

// LineTable merender tabel baris menurut kolom template. Mengembalikan "" bila
// template tidak mengatur kolom, sehingga perender memakai tabel bawaannya.
// hidePrices (surat jalan, retur) tidak bisa dibatalkan oleh template.
func (t *Template) LineTable(hidePrices bool, lines []Line) string {
	if t == nil {
		return ""
	}
	cols := []Column{}
	for _, c := range t.Columns {
		if !c.Visible || (hidePrices && (c.Key == "price" || c.Key == "total")) {
			continue
		}
		cols = append(cols, c)
	}
	if len(cols) == 0 {
		return ""
	}
	numeric := func(key string) string {
		if key == "qty" || key == "price" || key == "total" {
			return ` class="num"`
		}
		return ""
	}
	var b strings.Builder
	b.WriteString(`<table><thead><tr>`)
	for _, c := range cols {
		b.WriteString(`<th` + numeric(c.Key) + `>` + html.EscapeString(c.Label) + `</th>`)
	}
	b.WriteString(`</tr></thead><tbody>`)
	for _, l := range lines {
		values := map[string]string{"no": strconv.Itoa(l.No), "description": l.Description, "qty": l.Qty, "unit": l.Unit, "price": l.Price, "total": l.Total}
		b.WriteString(`<tr>`)
		for _, c := range cols {
			b.WriteString(`<td` + numeric(c.Key) + `>` + html.EscapeString(values[c.Key]) + `</td>`)
		}
		b.WriteString(`</tr>`)
	}
	b.WriteString(`</tbody></table>`)
	return b.String()
}

var allowedTags = map[string]bool{
	"b": true, "strong": true, "i": true, "em": true, "u": true, "small": true, "br": true, "hr": true,
	"p": true, "div": true, "span": true, "h1": true, "h2": true, "h3": true, "ul": true, "ol": true, "li": true,
}

// Isi elemen ini dibuang seluruhnya, bukan hanya tagnya.
var droppedContent = map[string]bool{
	"script": true, "style": true, "iframe": true, "object": true, "template": true,
	"noscript": true, "textarea": true, "title": true, "svg": true, "math": true,
}

// Sanitize menyusun ulang HTML dari nol: hanya tag pada daftar putih, satu atribut
// (align kiri/tengah/kanan), dan seluruh teks di-escape. Tag terbuka ditutup.
func Sanitize(input string) string {
	z := nethtml.NewTokenizer(strings.NewReader(input))
	var b strings.Builder
	open := []string{}
	skip := ""
	for {
		tt := z.Next()
		if tt == nethtml.ErrorToken {
			break
		}
		tok := z.Token()
		name := tok.Data
		if skip != "" {
			if tt == nethtml.EndTagToken && name == skip {
				skip = ""
			}
			continue
		}
		switch tt {
		case nethtml.TextToken:
			b.WriteString(html.EscapeString(tok.Data))
		case nethtml.StartTagToken, nethtml.SelfClosingTagToken:
			if droppedContent[name] {
				if tt == nethtml.StartTagToken {
					skip = name
				}
				continue
			}
			if !allowedTags[name] {
				continue
			}
			b.WriteString("<" + name)
			for _, a := range tok.Attr {
				v := strings.ToLower(strings.TrimSpace(a.Val))
				if a.Key == "align" && (v == "left" || v == "center" || v == "right") {
					b.WriteString(` align="` + v + `"`)
					break
				}
			}
			b.WriteString(">")
			if name != "br" && name != "hr" {
				open = append(open, name)
			}
		case nethtml.EndTagToken:
			for i := len(open) - 1; i >= 0; i-- {
				if open[i] == name {
					for j := len(open) - 1; j >= i; j-- {
						b.WriteString("</" + open[j] + ">")
					}
					open = open[:i]
					break
				}
			}
		}
	}
	for i := len(open) - 1; i >= 0; i-- {
		b.WriteString("</" + open[i] + ">")
	}
	return b.String()
}
