package logistics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

var periodRe = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)

// Settlement adalah laporan pencairan marketplace (SAL-20).
type Settlement struct {
	ID              string           `json:"id"`
	Number          string           `json:"number"`
	BranchID        string           `json:"branchId"`
	BranchName      string           `json:"branchName"`
	CustomerID      string           `json:"customerId"`
	CustomerName    string           `json:"customerName"`
	Platform        string           `json:"platform"`
	Period          string           `json:"period"`
	PayoutDate      string           `json:"payoutDate"`
	BankAccountID   string           `json:"bankAccountId"`
	BankAccountName string           `json:"bankAccountName"`
	GrossAmount     string           `json:"grossAmount"`
	FeeAmount       string           `json:"feeAmount"`
	ShippingAmount  string           `json:"shippingAmount"`
	TaxAmount       string           `json:"taxAmount"`
	Pph22Amount     string           `json:"pph22Amount"`
	Pph22BaseAmount string           `json:"pph22BaseAmount"`
	NetPayout       string           `json:"netPayout"`
	Status          string           `json:"status"`
	JournalNumber   string           `json:"journalNumber"`
	Notes           string           `json:"notes"`
	Version         int              `json:"version"`
	Lines           []SettlementLine `json:"lines,omitempty"`
}

// SettlementLine merujuk nomor faktur penjualan pada orderRef.
type SettlementLine struct {
	OrderRef       string `json:"orderRef"`
	OrderDate      string `json:"orderDate"`
	GrossAmount    string `json:"grossAmount"`
	FeeAmount      string `json:"feeAmount"`
	ShippingAmount string `json:"shippingAmount"`
	TaxAmount      string `json:"taxAmount"`
	Pph22Amount    string `json:"pph22Amount"`
	NetAmount      string `json:"netAmount"`
}

// SettlementInput adalah masukan impor/input settlement.
type SettlementInput struct {
	BranchID        string           `json:"branchId"`
	CustomerID      string           `json:"customerId"`
	Platform        string           `json:"platform"`
	Period          string           `json:"period"`
	PayoutDate      string           `json:"payoutDate"`
	BankAccountID   string           `json:"bankAccountId"`
	GrossAmount     string           `json:"grossAmount"`
	FeeAmount       string           `json:"feeAmount"`
	ShippingAmount  string           `json:"shippingAmount"`
	TaxAmount       string           `json:"taxAmount"`
	Pph22Amount     string           `json:"pph22Amount"`
	Pph22BaseAmount string           `json:"pph22BaseAmount"`
	NetPayout       string           `json:"netPayout"`
	Notes           string           `json:"notes"`
	Lines           []SettlementLine `json:"lines"`
}

const settlementSelect = `
	SELECT m.id, COALESCE(m.number,''), m.branch_id, b.name, COALESCE(m.customer_id,''), COALESCE(p.name,''),
	       m.platform, m.period, m.payout_date::text, m.bank_account_id, ba.name,
	       m.gross_amount::text, m.fee_amount::text, m.shipping_amount::text, m.tax_amount::text, m.pph22_amount::text,
	       m.pph22_base_amount::text, m.net_payout::text, m.status, COALESCE(je.number,''), m.notes, m.version
	FROM marketplace_settlement m
	JOIN branch b ON b.id = m.branch_id
	JOIN bank_account ba ON ba.id = m.bank_account_id
	LEFT JOIN party p ON p.id = m.customer_id
	LEFT JOIN journal_entry je ON je.id = m.journal_id`

func scanSettlement(row pgx.Row) (Settlement, error) {
	var m Settlement
	err := row.Scan(&m.ID, &m.Number, &m.BranchID, &m.BranchName, &m.CustomerID, &m.CustomerName,
		&m.Platform, &m.Period, &m.PayoutDate, &m.BankAccountID, &m.BankAccountName,
		&m.GrossAmount, &m.FeeAmount, &m.ShippingAmount, &m.TaxAmount, &m.Pph22Amount,
		&m.Pph22BaseAmount, &m.NetPayout, &m.Status, &m.JournalNumber, &m.Notes, &m.Version)
	return m, err
}

// ListSettlements mengembalikan settlement pada cabang actor.
func (s *Service) ListSettlements(ctx context.Context, actor *auth.Actor, branchID string) ([]Settlement, error) {
	branches, err := scopeBranches(actor, branchID)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, settlementSelect+` WHERE m.branch_id = ANY($1) ORDER BY m.payout_date DESC, m.created_at DESC`, branches)
	if err != nil {
		return nil, shared.Internal("Gagal membaca settlement.", err)
	}
	defer rows.Close()
	out := []Settlement{}
	for rows.Next() {
		m, err := scanSettlement(rows)
		if err != nil {
			return nil, shared.Internal("Gagal membaca settlement.", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func settlementLines(ctx context.Context, q querier, id string) ([]SettlementLine, error) {
	rows, err := q.Query(ctx, `
		SELECT order_ref, COALESCE(order_date::text,''), gross_amount::text, fee_amount::text, shipping_amount::text,
		       tax_amount::text, pph22_amount::text, net_amount::text
		FROM marketplace_settlement_line WHERE settlement_id = $1 ORDER BY id`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca baris settlement.", err)
	}
	defer rows.Close()
	out := []SettlementLine{}
	for rows.Next() {
		var l SettlementLine
		if err := rows.Scan(&l.OrderRef, &l.OrderDate, &l.GrossAmount, &l.FeeAmount, &l.ShippingAmount, &l.TaxAmount, &l.Pph22Amount, &l.NetAmount); err != nil {
			return nil, shared.Internal("Gagal membaca baris settlement.", err)
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// GetSettlement membaca satu settlement beserta barisnya.
func (s *Service) GetSettlement(ctx context.Context, actor *auth.Actor, id string) (*Settlement, error) {
	m, err := scanSettlement(s.pool.QueryRow(ctx, settlementSelect+` WHERE m.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Settlement tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca settlement.", err)
	}
	if err := requireBranch(actor, m.BranchID); err != nil {
		return nil, err
	}
	if m.Lines, err = settlementLines(ctx, s.pool, id); err != nil {
		return nil, err
	}
	return &m, nil
}

// amounts urut: bruto, fee, ongkir, pajak, PPh 22.
func parseAmounts(raw [5]string, prefix string) (out [5]decimal.Decimal, net decimal.Decimal, err error) {
	labels := [5]string{"Bruto", "Fee", "Ongkir", "Pajak", "PPh 22"}
	for i := range raw {
		if out[i], err = money(raw[i], prefix+labels[i]); err != nil {
			return out, net, err
		}
	}
	net = out[0].Sub(out[1]).Sub(out[2]).Sub(out[3]).Sub(out[4])
	return out, net, nil
}

// CreateSettlement menyimpan settlement draft setelah memastikan rumusnya seimbang.
func (s *Service) CreateSettlement(ctx context.Context, actor *auth.Actor, in SettlementInput, meta system.AuditMeta) (*Settlement, error) {
	if err := requireBranch(actor, in.BranchID); err != nil {
		return nil, err
	}
	in.Platform = strings.TrimSpace(in.Platform)
	if in.Platform == "" {
		return nil, shared.BadRequest("Platform wajib diisi.")
	}
	if !periodRe.MatchString(in.Period) {
		return nil, shared.BadRequest("Periode wajib berformat YYYY-MM.")
	}
	payout, err := parseDate(in.PayoutDate, "Tanggal dana cair")
	if err != nil {
		return nil, err
	}
	head, expected, err := parseAmounts([5]string{in.GrossAmount, in.FeeAmount, in.ShippingAmount, in.TaxAmount, in.Pph22Amount}, "")
	if err != nil {
		return nil, err
	}
	net, err := money(in.NetPayout, "Dana cair")
	if err != nil {
		return nil, err
	}
	if !head[0].IsPositive() {
		return nil, shared.BadRequest("Penjualan bruto harus lebih dari 0.")
	}
	if !net.Equal(expected) {
		return nil, shared.BadRequest(fmt.Sprintf("Dana cair tidak seimbang: bruto − fee − ongkir − pajak − PPh 22 = %s.", expected.StringFixed(2)))
	}
	base := head[0]
	if strings.TrimSpace(in.Pph22BaseAmount) != "" {
		if base, err = money(in.Pph22BaseAmount, "Dasar PPh 22"); err != nil {
			return nil, err
		}
		if base.GreaterThan(head[0]) {
			return nil, shared.BadRequest("Dasar PPh 22 tidak boleh melebihi bruto.")
		}
	}
	if len(in.Lines) == 0 {
		return nil, shared.BadRequest("Baris laporan wajib diisi untuk mencocokkan faktur penjualan.")
	}

	var sum [5]decimal.Decimal
	seen := map[string]bool{}
	for i := range in.Lines {
		l := &in.Lines[i]
		l.OrderRef = strings.TrimSpace(l.OrderRef)
		if l.OrderRef == "" || seen[l.OrderRef] {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: nomor faktur wajib diisi dan tidak boleh ganda.", i+1))
		}
		seen[l.OrderRef] = true
		if l.OrderDate != "" {
			if l.OrderDate, err = parseDate(l.OrderDate, "Tanggal pesanan"); err != nil {
				return nil, err
			}
		}
		v, lineNet, err := parseAmounts([5]string{l.GrossAmount, l.FeeAmount, l.ShippingAmount, l.TaxAmount, l.Pph22Amount}, fmt.Sprintf("Baris %d: ", i+1))
		if err != nil {
			return nil, err
		}
		if !v[0].IsPositive() {
			return nil, shared.BadRequest(fmt.Sprintf("Baris %d: bruto harus lebih dari 0.", i+1))
		}
		l.GrossAmount, l.FeeAmount, l.ShippingAmount, l.TaxAmount, l.Pph22Amount, l.NetAmount =
			v[0].StringFixed(2), v[1].StringFixed(2), v[2].StringFixed(2), v[3].StringFixed(2), v[4].StringFixed(2), lineNet.StringFixed(2)
		for j := range sum {
			sum[j] = sum[j].Add(v[j])
		}
	}
	for j := range sum {
		if !sum[j].Equal(head[j]) {
			return nil, shared.BadRequest("Jumlah baris tidak sama dengan total settlement.")
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := checkParty(ctx, tx, in.CustomerID, "is_customer", "Pelanggan marketplace"); err != nil {
		return nil, err
	}
	var bankBranch string
	var bankActive bool
	err = tx.QueryRow(ctx, `SELECT branch_id, active FROM bank_account WHERE id = $1`, in.BankAccountID).Scan(&bankBranch, &bankActive)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.BadRequest("Rekening penerima tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal memeriksa rekening.", err)
	}
	if !bankActive || bankBranch != in.BranchID {
		return nil, shared.BadRequest("Rekening penerima harus aktif dan milik cabang yang sama.")
	}

	id := shared.NewID("mps")
	number, err := accounting.NextDocNumberTx(ctx, tx, "MPS", in.BranchID, payout, "MPS")
	if err != nil {
		return nil, err
	}
	// Sidik isi laporan menolak impor ganda.
	hash := hashJSON([]any{in.BranchID, strings.ToLower(in.Platform), in.Period, payout, net.StringFixed(2), in.Lines})
	_, err = tx.Exec(ctx, `
		INSERT INTO marketplace_settlement (id, number, branch_id, customer_id, platform, period, payout_date, bank_account_id,
			gross_amount, fee_amount, shipping_amount, tax_amount, pph22_amount, pph22_base_amount, net_payout, content_hash, notes, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7::date,$8,$9::numeric,$10::numeric,$11::numeric,$12::numeric,$13::numeric,$14::numeric,$15::numeric,$16,$17,$18)`,
		id, number, in.BranchID, in.CustomerID, in.Platform, in.Period, payout, in.BankAccountID,
		head[0].StringFixed(2), head[1].StringFixed(2), head[2].StringFixed(2), head[3].StringFixed(2), head[4].StringFixed(2),
		base.StringFixed(2), net.StringFixed(2), hash, strings.TrimSpace(in.Notes), actor.ID)
	if pgCode(err) == "23505" {
		return nil, shared.Conflict("Laporan settlement yang sama sudah pernah dimasukkan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal menyimpan settlement.", err)
	}
	for i, l := range in.Lines {
		if _, err := tx.Exec(ctx, `
			INSERT INTO marketplace_settlement_line (id, settlement_id, order_ref, order_date, gross_amount, fee_amount, shipping_amount, tax_amount, pph22_amount, net_amount)
			VALUES ($1,$2,$3,$4::date,$5::numeric,$6::numeric,$7::numeric,$8::numeric,$9::numeric,$10::numeric)`,
			fmt.Sprintf("%s-l%06d", id, i+1), id, l.OrderRef, emptyToNil(l.OrderDate), l.GrossAmount, l.FeeAmount, l.ShippingAmount, l.TaxAmount, l.Pph22Amount, l.NetAmount); err != nil {
			return nil, shared.Internal("Gagal menyimpan baris settlement.", err)
		}
	}
	if err := audit(ctx, tx, actor, "marketplace_settlement_create", "marketplace_settlement", id, in.BranchID, in, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetSettlement(ctx, actor, id)
}

// settlementAccount mencari pemetaan marketplace.<key>, lalu akun cadangan bila ada.
func settlementAccount(ctx context.Context, tx pgx.Tx, key, label, fallbackSQL string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `SELECT account_id FROM account_mapping WHERE scope_type='transaction' AND scope_key='marketplace' AND mapping_key=$1`, key).Scan(&id)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", shared.Internal("Gagal membaca pemetaan akun.", err)
	}
	if id == "" && fallbackSQL != "" {
		err = tx.QueryRow(ctx, `SELECT id FROM account WHERE is_group=false AND active=true AND `+fallbackSQL+` ORDER BY code LIMIT 1`).Scan(&id)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", shared.Internal("Gagal membaca akun.", err)
		}
	}
	if id == "" {
		return "", shared.Conflict(fmt.Sprintf("Pemetaan akun %s (marketplace.%s) belum diatur.", label, key))
	}
	return id, nil
}

// ReconcileSettlement melunasi faktur, mencatat PPh 22, dan memposting jurnal dana cair
// dalam satu transaksi (SAL-20, TAX-12). Aman diulang dengan Idempotency-Key yang sama.
func (s *Service) ReconcileSettlement(ctx context.Context, actor *auth.Actor, id string, version int, idemKey string, meta system.AuditMeta) (*Settlement, error) {
	if actor == nil {
		return nil, shared.Unauthenticated("Silakan login terlebih dahulu.")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, shared.Internal("Gagal memulai transaksi.", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		branchID, customerID, platform, period, payout, bankID, status, number string
		gross, fee, ship, tax, pph, base, net                                  decimal.Decimal
		current                                                                int
	)
	err = tx.QueryRow(ctx, `
		SELECT branch_id, COALESCE(customer_id,''), platform, period, payout_date::text, bank_account_id, status, COALESCE(number,''),
		       gross_amount, fee_amount, shipping_amount, tax_amount, pph22_amount, pph22_base_amount, net_payout, version
		FROM marketplace_settlement WHERE id = $1 FOR UPDATE`, id).Scan(
		&branchID, &customerID, &platform, &period, &payout, &bankID, &status, &number,
		&gross, &fee, &ship, &tax, &pph, &base, &net, &current)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, shared.NotFound("Settlement tidak ditemukan.")
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca settlement.", err)
	}
	if err := requireBranch(actor, branchID); err != nil {
		return nil, err
	}
	claimed, err := claimKey(ctx, tx, idemKey, "marketplace_reconcile", actor.ID, hashJSON([]any{id, version}))
	if err != nil {
		return nil, err
	}
	if !claimed {
		_ = tx.Rollback(ctx)
		return s.GetSettlement(ctx, actor, id)
	}
	if status != "draft" {
		return nil, shared.Conflict("Settlement sudah direkonsiliasi.")
	}
	if version != current {
		return nil, shared.Conflict("Settlement telah diubah pengguna lain.")
	}

	lines, err := settlementLines(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	// Kunci faktur dalam urutan nomor agar tidak deadlock.
	sort.Slice(lines, func(i, j int) bool { return lines[i].OrderRef < lines[j].OrderRef })

	type target struct {
		invoiceID, accountID string
		amount               decimal.Decimal
	}
	targets := make([]target, 0, len(lines))
	credit := map[string]decimal.Decimal{}
	for _, l := range lines {
		amount, err := decimal.NewFromString(l.GrossAmount)
		if err != nil {
			return nil, shared.Internal("Nilai baris rusak.", err)
		}
		var invID, invStatus, invBranch, invCustomer string
		err = tx.QueryRow(ctx, `SELECT id, status, branch_id, customer_id FROM sales_invoice WHERE doc_number = $1 FOR UPDATE`, l.OrderRef).Scan(&invID, &invStatus, &invBranch, &invCustomer)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (invBranch != branchID || invCustomer != customerID)) {
			return nil, shared.Conflict(fmt.Sprintf("Faktur %s tidak ditemukan untuk pelanggan dan cabang ini.", l.OrderRef))
		}
		if err != nil {
			return nil, shared.Internal("Gagal memeriksa faktur.", err)
		}
		if invStatus != "posted" {
			return nil, shared.Conflict(fmt.Sprintf("Faktur %s belum diposting atau sudah dibatalkan.", l.OrderRef))
		}
		var accountID string
		var outstanding decimal.Decimal
		err = tx.QueryRow(ctx, `
			SELECT account_id, sum(amount) FROM open_item_entry
			WHERE kind='receivable' AND target_type='sales_invoice' AND target_id=$1
			GROUP BY account_id HAVING sum(amount) > 0 ORDER BY account_id LIMIT 1`, invID).Scan(&accountID, &outstanding)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, shared.Internal("Gagal membaca sisa piutang.", err)
		}
		if amount.GreaterThan(outstanding) {
			return nil, shared.Conflict(fmt.Sprintf("Faktur %s: bruto %s melebihi sisa piutang %s.", l.OrderRef, amount.StringFixed(2), outstanding.StringFixed(2)))
		}
		targets = append(targets, target{invID, accountID, amount})
		credit[accountID] = credit[accountID].Add(amount)
	}

	var jl []accounting.JournalLineInput
	debit := func(accountID string, amount decimal.Decimal, memo string) {
		jl = append(jl, accounting.JournalLineInput{AccountID: accountID, BranchID: branchID, Debit: amount, Memo: memo})
	}
	if net.IsPositive() {
		var bankAcc string
		if err := tx.QueryRow(ctx, `SELECT account_id FROM bank_account WHERE id=$1 AND active`, bankID).Scan(&bankAcc); err != nil {
			return nil, shared.Conflict("Rekening penerima tidak aktif.")
		}
		debit(bankAcc, net, "Dana cair "+platform)
	}
	for _, d := range []struct {
		amount                     decimal.Decimal
		key, label, fallback, memo string
	}{
		{fee, "fee_expense", "beban admin kanal", "", "Fee marketplace"},
		{ship, "shipping_expense", "beban ongkir", "code='5-2300'", "Ongkir marketplace"},
		{tax, "tax_expense", "pajak potongan kanal", "", "Pajak dipotong marketplace"},
		{pph, "pph22_prepaid", "PPh 22 dibayar dimuka", "account_type='tax_prepaid'", "PPh 22 marketplace"},
	} {
		if !d.amount.IsPositive() {
			continue
		}
		acc, err := settlementAccount(ctx, tx, d.key, d.label, d.fallback)
		if err != nil {
			return nil, err
		}
		debit(acc, d.amount, d.memo)
	}
	accounts := make([]string, 0, len(credit))
	for a := range credit {
		accounts = append(accounts, a)
	}
	sort.Strings(accounts)
	for _, a := range accounts {
		jl = append(jl, accounting.JournalLineInput{AccountID: a, BranchID: branchID, PartyID: customerID, Credit: credit[a], Memo: "Pelunasan piutang marketplace"})
	}

	jeID, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
		DocType: "JE", BranchID: branchID, PostingDate: payout,
		SourceType: "marketplace_settlement", SourceID: id, Purpose: "post",
		Memo: "Settlement " + platform + " " + period + " " + number, Lines: jl,
	}, meta)
	if err != nil {
		return nil, err
	}
	open := make([]accounting.OpenItemInput, 0, len(targets))
	for _, t := range targets {
		open = append(open, accounting.OpenItemInput{
			Kind: "receivable", PartyID: customerID, AccountID: t.accountID, BranchID: branchID,
			SourceType: "marketplace_settlement", SourceID: id, TargetType: "sales_invoice", TargetID: t.invoiceID,
			Currency: "IDR", Amount: t.amount.Neg(), AmountCurrency: t.amount.Neg(), PostingDate: payout, JournalEntryID: jeID,
		})
	}
	if err := accounting.PostOpenItemsTx(ctx, tx, actor, open); err != nil {
		return nil, err
	}

	if pph.IsPositive() {
		cfg, err := configAt(ctx, tx, pph22Key, payout)
		if err != nil {
			return nil, err
		}
		if cfg == nil {
			return nil, shared.Conflict("Konfigurasi tarif PPh 22 marketplace belum berlaku pada tanggal dana cair.")
		}
		var v struct {
			RatePercent string `json:"ratePercent"`
		}
		if err := json.Unmarshal(cfg.value, &v); err != nil || v.RatePercent == "" {
			return nil, shared.Conflict("Konfigurasi tarif PPh 22 marketplace tidak valid.")
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO pph22_withholding_record (id, settlement_id, branch_id, platform, period, base_amount, rate_percent, tax_amount, verified)
			VALUES ($1,$2,$3,$4,$5,$6::numeric,$7::numeric,$8::numeric,$9)`,
			shared.NewID("pph22"), id, branchID, platform, period, base.StringFixed(2), v.RatePercent, pph.StringFixed(2), cfg.verified); err != nil {
			return nil, shared.Internal("Gagal mencatat PPh 22.", err)
		}
	}

	if _, err := tx.Exec(ctx, `UPDATE marketplace_settlement SET status='reconciled', journal_id=$2, version=version+1, updated_at=now() WHERE id=$1`, id, jeID); err != nil {
		return nil, shared.Internal("Gagal memperbarui settlement.", err)
	}
	if err := audit(ctx, tx, actor, "marketplace_settlement_reconcile", "marketplace_settlement", id, branchID,
		map[string]string{"gross": gross.StringFixed(2), "netPayout": net.StringFixed(2), "journalEntryId": jeID}, "", meta); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, shared.Internal("Gagal menyimpan transaksi.", err)
	}
	return s.GetSettlement(ctx, actor, id)
}
