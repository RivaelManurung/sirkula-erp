package signing

import (
	"context"
	"encoding/base64"
	"html"
	"regexp"
	"strings"

	"rsc.io/qr"

	"sirkula/api/internal/shared"
)

func qrDataURI(text string) (string, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(code.PNG()), nil
}

// QR mengembalikan kode QR halaman verifikasi sebuah tanda tangan.
func QR(g Signature) string {
	image, err := qrDataURI(g.URL)
	if err != nil {
		return ""
	}
	return image
}

var tokenPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

var states = map[string][2]string{
	"valid":     {"Berlaku", "Isi dokumen sama dengan saat ditandatangani."},
	"changed":   {"Dokumen berubah", "Isi dokumen berbeda dengan saat ditandatangani. Jangan dianggap berlaku."},
	"cancelled": {"Dibatalkan", "Dokumen ini sudah dibatalkan."},
	"tampered":  {"Tidak sah", "Catatan tanda tangan tidak cocok. Hubungi perusahaan penerbit."},
}

// VerifyPage menyusun halaman publik: hanya fakta yang perlu untuk mencocokkan
// dokumen, tanpa rincian barang, data pihak lain, atau id basis data.
func (s *Service) VerifyPage(ctx context.Context, token string) (string, bool) {
	page := func(title, body string) string {
		return `<!DOCTYPE html><html lang="id"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex"><title>` + title +
			`</title><style>body{font:15px/1.5 system-ui,sans-serif;margin:0;background:#f4f4f5;color:#171717}main{max-width:420px;margin:32px auto;background:#fff;border-radius:12px;padding:24px}h1{font-size:20px;margin:0 0 4px}.valid h1{color:#17653c}.changed h1,.cancelled h1,.tampered h1,.missing h1{color:#a32430}dl{display:grid;grid-template-columns:auto 1fr;gap:6px 16px;margin:16px 0 0;border-top:1px solid #e7e7e7;padding-top:16px}dt{color:#636363}dd{margin:0;text-align:right;font-weight:600}p{margin:0;color:#636363}</style></head><body>` + body + `</body></html>`
	}
	missing := page("Tidak ditemukan", `<main class="missing"><h1>Tidak ditemukan</h1><p>Kode ini tidak cocok dengan tanda tangan mana pun.</p></main>`)
	if !s.Enabled() || !tokenPattern.MatchString(token) {
		return missing, false
	}
	g, err := scanSignature(s.pool.QueryRow(ctx, `SELECT `+signatureCols+` FROM document_signature WHERE token = $1`, token))
	if err != nil {
		return missing, false
	}
	doc, err := read(ctx, s.pool, g.docType, g.entity)
	if err != nil {
		return missing, false
	}
	var company string
	_ = s.pool.QueryRow(ctx, `SELECT COALESCE(NULLIF(legal_name,''), name) FROM company LIMIT 1`).Scan(&company)
	state := s.state(g, doc)
	var rows strings.Builder
	row := func(label, value string) {
		rows.WriteString("<dt>" + label + "</dt><dd>" + html.EscapeString(value) + "</dd>")
	}
	row("Perusahaan", company)
	row("Dokumen", kinds[g.docType].Label)
	row("Nomor", g.number)
	// Total hanya ditampilkan bila masih sama dengan yang ditandatangani.
	if state == "valid" {
		row("Total", doc.currency+" "+groupDigits(doc.total))
	}
	row("Ditandatangani", g.Name)
	if g.Title != "" {
		row("Jabatan", g.Title)
	}
	row("Waktu", shared.FormatWIB(g.At))
	return page("Verifikasi "+html.EscapeString(g.number), `<main class="`+state+`"><h1>`+states[state][0]+`</h1><p>`+states[state][1]+`</p><dl>`+rows.String()+`</dl></main>`), true
}

// groupDigits mengubah "1028304.00" menjadi "1.028.304,00".
func groupDigits(value string) string {
	whole, frac, _ := strings.Cut(value, ".")
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 && r != '-' && whole[i-1] != '-' {
			b.WriteByte('.')
		}
		b.WriteRune(r)
	}
	if len(frac) >= 2 {
		return b.String() + "," + frac[:2]
	}
	return b.String() + ",00"
}
