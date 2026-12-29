package pos

import (
	"bytes"
	"context"
	"encoding/json"
	"html/template"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/workflow/printtpl"
)

// denominations adalah pecahan rupiah yang dapat dihitung, dari yang terbesar.
var denominations = []int64{100000, 50000, 20000, 10000, 5000, 2000, 1000, 500, 200, 100}

// cashCountJSON memastikan rincian pecahan sama dengan total yang dilaporkan.
func cashCountJSON(counts map[string]int, total decimal.Decimal) (*string, error) {
	if len(counts) == 0 {
		return nil, nil
	}
	sum := decimal.Zero
	valid := 0
	for _, value := range denominations {
		n, ok := counts[strconv.FormatInt(value, 10)]
		if !ok {
			continue
		}
		if n < 0 || n > 1000000 {
			return nil, shared.BadRequest("Jumlah lembar pecahan tidak valid.")
		}
		valid++
		sum = sum.Add(decimal.NewFromInt(value).Mul(decimal.NewFromInt(int64(n))))
	}
	if valid != len(counts) {
		return nil, shared.BadRequest("Pecahan uang tidak dikenal.")
	}
	if !sum.Equal(total) {
		return nil, shared.BadRequest("Rincian pecahan tidak sama dengan total uang fisik.")
	}
	raw, err := json.Marshal(counts)
	if err != nil {
		return nil, shared.Internal("Gagal menyimpan rincian pecahan.", err)
	}
	out := string(raw)
	return &out, nil
}

type reportRow struct {
	Label, Value string
	Strong       bool
}

type reportSale struct {
	Number, Time, Kind, Status, Methods, Total string
}

type reportDenomination struct {
	Value, Total string
	Count        int
}

type sessionReport struct {
	Company, CompanyDetail, Branch              string
	Number, Status, Warehouse, Account, Cashier string
	OpenedAt, ClosedAt, ClosedBy, PrintedAt     string
	PrintedBy, Notes                            string
	Open                                        bool
	Cash, Transactions, NonCash, Movements      []reportRow
	Denominations                               []reportDenomination
	Sales                                       []reportSale
}

var sessionReportTemplate = template.Must(template.New("session").Parse(`<!DOCTYPE html>
<html lang="id"><head><meta charset="utf-8"><title>Laporan Penutupan Sesi Kasir {{.Number}}</title>
<style>
@page{size:A4;margin:14mm}
body{font-family:Arial,Helvetica,sans-serif;font-size:11px;color:#111;margin:0 auto;max-width:182mm;padding:8px}
h1{font-size:15px;margin:0;letter-spacing:.04em}
h2{font-size:11px;text-transform:uppercase;letter-spacing:.06em;margin:16px 0 6px;border-bottom:1px solid #111;padding-bottom:3px}
header{display:flex;justify-content:space-between;gap:16px;border-bottom:2px solid #111;padding-bottom:8px}
header strong{font-size:14px}
header div:last-child{text-align:right}
small{color:#555}
.meta{display:grid;grid-template-columns:1fr 1fr;column-gap:24px;margin-top:10px}
.meta div{display:flex;gap:8px;padding:1px 0}
.meta span{width:96px;color:#555;flex:none}
.cols{display:grid;grid-template-columns:1fr 1fr;column-gap:24px;align-items:start}
table{width:100%;border-collapse:collapse;font-variant-numeric:tabular-nums}
th,td{padding:3px 4px;border-bottom:1px solid #ddd;text-align:left;vertical-align:top}
th{border-bottom:1px solid #111;font-size:10px;text-transform:uppercase}
.r{text-align:right;white-space:nowrap}
.strong td{font-weight:bold;border-bottom:1px solid #111}
.draft{border:1px solid #111;padding:5px 8px;margin-top:10px;font-weight:bold;text-align:center}
.signs{display:grid;grid-template-columns:repeat(3,1fr);gap:24px;margin-top:28px;text-align:center;break-inside:avoid}
.signs .line{margin-top:56px;border-top:1px solid #111;padding-top:3px}
footer{margin-top:18px;border-top:1px solid #ddd;padding-top:4px;color:#555;font-size:9px}
tr{break-inside:avoid}
</style></head><body>
<header>
  <div><strong>{{.Company}}</strong><br><small>{{.CompanyDetail}}</small></div>
  <div><h1>LAPORAN PENUTUPAN SESI KASIR</h1><small>Nomor {{.Number}}</small></div>
</header>
{{if .Open}}<p class="draft">LAPORAN SEMENTARA: SESI BELUM DITUTUP</p>{{end}}
<section class="meta">
  <div><span>Cabang</span>{{.Branch}}</div><div><span>Status</span>{{.Status}}</div>
  <div><span>Gudang</span>{{.Warehouse}}</div><div><span>Waktu buka</span>{{.OpenedAt}}</div>
  <div><span>Kasir</span>{{.Cashier}}</div><div><span>Waktu tutup</span>{{.ClosedAt}}</div>
  <div><span>Akun kas</span>{{.Account}}</div><div><span>Ditutup oleh</span>{{.ClosedBy}}</div>
</section>
<div class="cols">
  <section><h2>Rekonsiliasi Kas</h2><table>{{range .Cash}}<tr{{if .Strong}} class="strong"{{end}}><td>{{.Label}}</td><td class="r">{{.Value}}</td></tr>{{end}}</table></section>
  <section><h2>Ringkasan Transaksi</h2><table>{{range .Transactions}}<tr><td>{{.Label}}</td><td class="r">{{.Value}}</td></tr>{{end}}{{range .NonCash}}<tr><td>{{.Label}}</td><td class="r">{{.Value}}</td></tr>{{end}}</table></section>
</div>
<div class="cols">
  <section><h2>Rincian Uang Fisik</h2>
    {{if .Denominations}}<table><tr><th>Pecahan</th><th class="r">Lembar/keping</th><th class="r">Jumlah</th></tr>{{range .Denominations}}<tr><td>{{.Value}}</td><td class="r">{{.Count}}</td><td class="r">{{.Total}}</td></tr>{{end}}</table>
    {{else}}<p><small>Rincian pecahan tidak dicatat.</small></p>{{end}}
  </section>
  <section><h2>Mutasi Kas</h2>
    {{if .Movements}}<table>{{range .Movements}}<tr><td>{{.Label}}</td><td class="r">{{.Value}}</td></tr>{{end}}</table>{{else}}<p><small>Tidak ada mutasi kas.</small></p>{{end}}
  </section>
</div>
<h2>Daftar Struk</h2>
{{if .Sales}}<table><tr><th>Nomor</th><th>Waktu</th><th>Jenis</th><th>Metode</th><th>Status</th><th class="r">Total</th></tr>
{{range .Sales}}<tr><td>{{.Number}}</td><td>{{.Time}}</td><td>{{.Kind}}</td><td>{{.Methods}}</td><td>{{.Status}}</td><td class="r">{{.Total}}</td></tr>{{end}}</table>
{{else}}<p><small>Belum ada transaksi.</small></p>{{end}}
<h2>Keterangan</h2><p>{{.Notes}}</p>
<section class="signs">
  <div>Dibuat oleh,<div class="line">{{.Cashier}}<br><small>Kasir</small></div></div>
  <div>Diperiksa oleh,<div class="line">&nbsp;<br><small>Supervisor</small></div></div>
  <div>Disetujui oleh,<div class="line">&nbsp;<br><small>Keuangan</small></div></div>
</section>
<footer>Dicetak {{.PrintedAt}} oleh {{.PrintedBy}}. Nilai dalam Rupiah.</footer>
</body></html>`))

var reportMethods = map[string]string{"cash": "Tunai", "transfer": "Transfer", "qris": "QRIS", "edc": "Kartu (EDC)"}

// SessionReportHTML menyusun laporan penutupan sesi kasir siap cetak.
func (s *Service) SessionReportHTML(ctx context.Context, actor *auth.Actor, sessionID string) (string, error) {
	sess, err := s.GetSession(ctx, actor, sessionID) // memeriksa izin dan cabang
	if err != nil {
		return "", err
	}
	location := shared.LoadLocation(shared.DefaultTimezone)
	stamp := func(at time.Time) string { return at.In(location).Format("02-01-2006 15.04") + " WIB" }
	// Laporan selalu dua desimal agar kolom angka rata.
	money := func(value string) string {
		amount, err := decimal.NewFromString(value)
		if err != nil {
			return value
		}
		units, cents, _ := strings.Cut(amount.StringFixed(2), ".")
		return formatReceiptNumber(units, 0) + "," + cents
	}
	text := func(value *string) string {
		if value == nil || strings.TrimSpace(*value) == "" {
			return "-"
		}
		return *value
	}

	report := sessionReport{
		Number: text(sess.Number), Branch: sess.BranchName, Warehouse: sess.WarehouseName, Account: sess.CashAccountName,
		Cashier: sess.CashierName, OpenedAt: stamp(sess.OpenedAt), ClosedAt: "-", ClosedBy: "-", Notes: text(sess.Notes),
		Open: sess.Status == "open", Status: "Ditutup", PrintedAt: stamp(shared.NowFunc()),
	}
	if report.Open {
		report.Status = "Terbuka"
	}
	if sess.ClosedAt != nil {
		report.ClosedAt = stamp(*sess.ClosedAt)
	}

	var legalName, npwp, address, phone, closedBy, printedBy, countRaw *string
	if err := s.pool.QueryRow(ctx, `
		SELECT c.legal_name, c.npwp, c.address, c.phone,
		       (SELECT name FROM app_user WHERE id = ps.closed_by),
		       (SELECT name FROM app_user WHERE id = $2), ps.cash_count::text
		FROM company c, pos_session ps WHERE c.id = 'default' AND ps.id = $1
	`, sessionID, actor.ID).Scan(&legalName, &npwp, &address, &phone, &closedBy, &printedBy, &countRaw); err != nil {
		return "", shared.Internal("Gagal membaca kop laporan.", err)
	}
	report.Company, report.ClosedBy, report.PrintedBy = text(legalName), text(closedBy), text(printedBy)
	var detail []string
	if address != nil && *address != "" {
		detail = append(detail, *address)
	}
	if phone != nil && *phone != "" {
		detail = append(detail, "Telp. "+*phone)
	}
	if npwp != nil && *npwp != "" {
		detail = append(detail, "NPWP "+*npwp)
	}
	report.CompanyDetail = strings.Join(detail, " · ")

	// Pengurang ditulis dalam kurung, kecuali nilainya nol.
	minus := func(value string) string {
		if out := money(value); out != "0,00" {
			return "(" + out + ")"
		}
		return "0,00"
	}
	sum := sess.Summary
	report.Cash = []reportRow{
		{Label: "Modal awal", Value: money(sess.OpeningFloat)},
		{Label: "Penerimaan tunai", Value: money(sum.CashReceived)},
		{Label: "Pengembalian (kembalian)", Value: minus(sum.ChangeGiven)},
		{Label: "Retur tunai", Value: minus(sum.CashRefunds)},
		{Label: "Kas masuk", Value: money(sum.CashIn)},
		{Label: "Kas keluar", Value: minus(sum.CashOut)},
		{Label: "Saldo kas menurut sistem", Value: money(sess.ExpectedCash), Strong: true},
	}
	if sess.CountedCash != nil && sess.VarianceAmount != nil {
		label := "Selisih kas"
		if variance, err := decimal.NewFromString(*sess.VarianceAmount); err == nil && !variance.IsZero() {
			label = "Selisih lebih"
			if variance.IsNegative() {
				label = "Selisih kurang"
			}
		}
		report.Cash = append(report.Cash,
			reportRow{Label: "Saldo kas fisik", Value: money(*sess.CountedCash)},
			reportRow{Label: label, Value: money(strings.TrimPrefix(*sess.VarianceAmount, "-")), Strong: true})
	}
	report.Transactions = []reportRow{
		{Label: "Penjualan (" + strconv.Itoa(sum.SaleCount) + " struk)", Value: money(sum.SaleTotal)},
		{Label: "Termasuk potongan harga", Value: money(sum.DiscountTotal)},
		{Label: "Termasuk pajak", Value: money(sum.TaxTotal)},
		{Label: "Retur (" + strconv.Itoa(sum.ReturnCount) + " struk)", Value: money(sum.ReturnTotal)},
		{Label: "Struk dibatalkan", Value: strconv.Itoa(sum.VoidCount)},
		{Label: "Transaksi draf", Value: strconv.Itoa(sum.DraftCount)},
	}
	for _, total := range sum.NonCash {
		report.NonCash = append(report.NonCash, reportRow{Label: "Penerimaan " + label(reportMethods, total.Method), Value: money(total.Amount)})
	}
	for _, move := range sess.CashMovements {
		direction, value := "Masuk", money(move.Amount)
		if move.Direction == "out" {
			direction, value = "Keluar", "("+value+")"
		}
		report.Movements = append(report.Movements, reportRow{Label: stamp(move.CreatedAt) + " · " + direction + ": " + move.Reason, Value: value})
	}
	if countRaw != nil {
		var counts map[string]int
		if err := json.Unmarshal([]byte(*countRaw), &counts); err != nil {
			return "", shared.Internal("Rincian pecahan tidak terbaca.", err)
		}
		for _, value := range denominations {
			if n := counts[strconv.FormatInt(value, 10)]; n > 0 {
				report.Denominations = append(report.Denominations, reportDenomination{
					Value: money(strconv.FormatInt(value, 10)), Count: n, Total: money(strconv.FormatInt(value*int64(n), 10)),
				})
			}
		}
	}

	rows, err := s.pool.Query(ctx, `
		SELECT s.number, COALESCE(s.posted_at, s.created_at), s.kind, s.status, s.grand_total::text,
		       COALESCE((SELECT string_agg(DISTINCT method, ',') FROM pos_payment WHERE sale_id = s.id), '')
		FROM pos_sale s
		WHERE s.session_id = $1 AND s.number IS NOT NULL
		ORDER BY COALESCE(s.posted_at, s.created_at), s.number
	`, sessionID)
	if err != nil {
		return "", shared.Internal("Gagal membaca daftar struk.", err)
	}
	defer rows.Close()
	for rows.Next() {
		var number, kind, status, total, methods string
		var at time.Time
		if err := rows.Scan(&number, &at, &kind, &status, &total, &methods); err != nil {
			return "", shared.Internal("Gagal membaca struk.", err)
		}
		names := []string{}
		for _, method := range strings.Split(methods, ",") {
			if method != "" {
				names = append(names, label(reportMethods, method))
			}
		}
		report.Sales = append(report.Sales, reportSale{
			Number: number, Time: printtpl.Date(at.In(location).Format("2006-01-02")) + " " + at.In(location).Format("15.04"),
			Kind: label(receiptKindLabels, kind), Status: label(receiptStatusLabels, status),
			Methods: strings.Join(names, ", "), Total: money(total),
		})
	}
	if err := rows.Err(); err != nil {
		return "", shared.Internal("Gagal membaca daftar struk.", err)
	}

	var out bytes.Buffer
	if err := sessionReportTemplate.Execute(&out, report); err != nil {
		return "", shared.Internal("Gagal menyusun laporan.", err)
	}
	return out.String(), nil
}
