package treasury

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/accounting"
	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Currency adalah master mata uang (FIN-17).
type Currency struct {
	Code          string `json:"code"`
	Name          string `json:"name"`
	Symbol        string `json:"symbol"`
	DecimalPlaces int    `json:"decimalPlaces"`
	Active        bool   `json:"active"`
}

// CurrencyInput menambah mata uang.
type CurrencyInput struct {
	Code          string `json:"code"`
	Name          string `json:"name"`
	Symbol        string `json:"symbol"`
	DecimalPlaces *int   `json:"decimalPlaces,omitempty"`
}

// ExchangeRate: 1 unit mata uang asing = Rate rupiah pada RateDate.
type ExchangeRate struct {
	ID           string `json:"id"`
	CurrencyCode string `json:"currencyCode"`
	RateDate     string `json:"rateDate"`
	Rate         string `json:"rate"`
	Source       string `json:"source"`
	Note         string `json:"note"`
}

var currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

var rateRe = regexp.MustCompile(`^\d{1,12}(\.\d{1,8})?$`)

func parseRate(raw, label string) (decimal.Decimal, error) {
	raw = strings.TrimSpace(raw)
	if rateRe.MatchString(raw) {
		if d := dec(raw); d.IsPositive() {
			return d, nil
		}
	}
	return decimal.Zero, shared.BadRequest(label + " harus angka lebih dari 0 (maks. 8 desimal).")
}

func foreignCode(raw string) (string, error) {
	code := strings.ToUpper(strings.TrimSpace(raw))
	if !currencyRe.MatchString(code) || code == "IDR" {
		return "", shared.BadRequest("Pilih mata uang asing (kode 3 huruf, bukan IDR).")
	}
	return code, nil
}

func scanCurrency(row pgx.Row) (*Currency, error) {
	var c Currency
	err := row.Scan(&c.Code, &c.Name, &c.Symbol, &c.DecimalPlaces, &c.Active)
	return &c, err
}

func scanRate(row pgx.Row) (*ExchangeRate, error) {
	var r ExchangeRate
	err := row.Scan(&r.ID, &r.CurrencyCode, &r.RateDate, &r.Rate, &r.Source, &r.Note)
	return &r, err
}

const rateSelect = `SELECT id, currency_code, rate_date::text, rate::text, source, note FROM exchange_rate`

// ListCurrencies mendaftar mata uang.
func (s *Service) ListCurrencies(ctx context.Context, actor *auth.Actor) ([]Currency, error) {
	if err := auth.AuthorizeAny(actor, viewAccounting, ""); err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, scanCurrency, `SELECT code, name, symbol, decimal_places, active FROM currency ORDER BY code`)
}

// CreateCurrency menambah mata uang.
func (s *Service) CreateCurrency(ctx context.Context, actor *auth.Actor, in CurrencyInput, meta system.AuditMeta) (*Currency, error) {
	if err := auth.Authorize(actor, "accounting:create", ""); err != nil {
		return nil, err
	}
	code := strings.ToUpper(strings.TrimSpace(in.Code))
	c := &Currency{Code: code, Name: strings.TrimSpace(in.Name), Symbol: strings.TrimSpace(in.Symbol), DecimalPlaces: 2, Active: true}
	if in.DecimalPlaces != nil {
		c.DecimalPlaces = *in.DecimalPlaces
	}
	if !currencyRe.MatchString(code) || c.Name == "" || c.DecimalPlaces < 0 || c.DecimalPlaces > 2 {
		return nil, shared.BadRequest("Kode 3 huruf, nama, dan desimal 0-2 wajib valid.")
	}
	err := s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO currency (code, name, symbol, decimal_places) VALUES ($1, $2, $3, $4)`,
			c.Code, c.Name, c.Symbol, c.DecimalPlaces); err != nil {
			return writeError(err, "Kode mata uang sudah ada.", "Gagal menambah mata uang.")
		}
		return audit(ctx, tx, actor, "currency_create", "currency", c.Code, nil, nil, c, "Tambah mata uang", meta)
	})
	if err != nil {
		return nil, err
	}
	return c, nil
}

// ListRates mendaftar kurs, terbaru dulu.
func (s *Service) ListRates(ctx context.Context, actor *auth.Actor, currency string) ([]ExchangeRate, error) {
	if err := auth.AuthorizeAny(actor, viewAccounting, ""); err != nil {
		return nil, err
	}
	var w where
	w.eq("currency_code", strings.ToUpper(currency))
	return collect(ctx, s.pool, scanRate, rateSelect+w.sql()+" ORDER BY rate_date DESC, currency_code, created_at DESC LIMIT 1000", w.args...)
}

// LatestRate mengembalikan kurs berlaku terakhir pada atau sebelum date.
func (s *Service) LatestRate(ctx context.Context, actor *auth.Actor, currency, date string) (*ExchangeRate, error) {
	if err := auth.AuthorizeAny(actor, viewAccounting, ""); err != nil {
		return nil, err
	}
	if date == "" {
		date = shared.TodayDate(shared.DefaultTimezone)
	}
	if !validDate(date) {
		return nil, shared.BadRequest("Tanggal tidak valid.")
	}
	return latestRate(ctx, s.pool, strings.ToUpper(strings.TrimSpace(currency)), date)
}

func latestRate(ctx context.Context, q querier, currency, date string) (*ExchangeRate, error) {
	return one(ctx, q, scanRate, "Kurs "+currency+" sampai tanggal "+date+" belum diisi.",
		rateSelect+" WHERE currency_code = $1 AND rate_date <= $2::date ORDER BY rate_date DESC, created_at DESC LIMIT 1", currency, date)
}

// CreateRate mencatat kurs bertanggal.
func (s *Service) CreateRate(ctx context.Context, actor *auth.Actor, in ExchangeRate, meta system.AuditMeta) (*ExchangeRate, error) {
	if err := auth.Authorize(actor, "accounting:create", ""); err != nil {
		return nil, err
	}
	code, err := foreignCode(in.CurrencyCode)
	if err != nil {
		return nil, err
	}
	rate, err := parseRate(in.Rate, "Kurs")
	if err != nil {
		return nil, err
	}
	if !validDate(in.RateDate) {
		return nil, shared.BadRequest("Tanggal kurs tidak valid.")
	}
	source := strings.TrimSpace(in.Source)
	if source == "" {
		source = "manual"
	}
	out := &ExchangeRate{ID: shared.NewID("fxr"), CurrencyCode: code, RateDate: in.RateDate, Rate: rate.StringFixed(8), Source: source, Note: strings.TrimSpace(in.Note)}
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO exchange_rate (id, currency_code, rate_date, rate, source, note, created_by) VALUES ($1, $2, $3::date, $4::numeric, $5, $6, $7)`,
			out.ID, code, out.RateDate, out.Rate, source, out.Note, actor.ID); err != nil {
			return writeError(err, "Kurs untuk tanggal dan sumber ini sudah ada.", "Gagal menyimpan kurs.")
		}
		return audit(ctx, tx, actor, "exchange_rate_create", "exchange_rate", out.ID, nil, nil, out, "Catat kurs", meta)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// FXItem menunjuk satu saldo valas: akun kas/bank, atau dokumen piutang/utang tertentu.
type FXItem struct {
	AccountID      string `json:"accountId"`
	PartyID        string `json:"partyId,omitempty"`
	TargetType     string `json:"targetType,omitempty"`
	TargetID       string `json:"targetId,omitempty"`
	AmountCurrency string `json:"amountCurrency"`
}

type fxPosition struct {
	accountType string
	liability   bool
	control     bool
	booked      decimal.Decimal // debit - kredit dalam IDR
}

// fxPositionTx membaca nilai buku IDR suatu saldo valas sampai tanggal asOf.
func fxPositionTx(ctx context.Context, tx pgx.Tx, branchID, asOf string, it FXItem) (fxPosition, error) {
	var p fxPosition
	a, err := postableAccount(ctx, tx, it.AccountID, "Akun")
	if err != nil {
		return p, err
	}
	p.accountType = a.AccountType
	p.liability = a.RootType == "liability"
	switch a.AccountType {
	case "cash", "bank":
		var sum string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(jl.debit - jl.credit), 0)::text FROM journal_line jl JOIN journal_entry je ON je.id = jl.entry_id
			WHERE jl.account_id = $1 AND jl.branch_id = $2 AND je.posting_date <= $3::date`, it.AccountID, branchID, asOf).Scan(&sum); err != nil {
			return p, shared.Internal("Gagal membaca saldo akun.", err)
		}
		p.booked = dec(sum)
	case "receivable", "payable":
		p.control = true
		if it.PartyID == "" || it.TargetType == "" || it.TargetID == "" {
			return p, shared.BadRequest("Saldo piutang/utang wajib menunjuk pihak dan dokumennya.")
		}
		var sum string
		var rows int
		if err := tx.QueryRow(ctx, `SELECT COALESCE(sum(amount), 0)::text, count(*) FROM open_item_entry
			WHERE kind = $1 AND account_id = $2 AND branch_id = $3 AND party_id = $4 AND target_type = $5 AND target_id = $6 AND posting_date <= $7::date`,
			a.AccountType, it.AccountID, branchID, it.PartyID, it.TargetType, it.TargetID, asOf).Scan(&sum, &rows); err != nil {
			return p, shared.Internal("Gagal membaca open item.", err)
		}
		if rows == 0 {
			return p, shared.BadRequest("Dokumen piutang/utang tidak ditemukan pada akun dan cabang ini.")
		}
		p.booked = dec(sum)
		if p.liability {
			p.booked = p.booked.Neg()
		}
	default:
		return p, shared.BadRequest("Hanya akun kas, bank, piutang, atau utang yang dapat memakai kurs.")
	}
	return p, nil
}

// fxOpenItemTx menjaga open item tetap sama dengan buku besar (INV-T07) saat nilai IDR disesuaikan.
func fxOpenItemTx(ctx context.Context, tx pgx.Tx, actor *auth.Actor, p fxPosition, it FXItem, branchID, currency, rate, postingDate, sourceType, sourceID, journalID string, adj decimal.Decimal) error {
	if !p.control {
		return nil
	}
	amount := adj
	if p.liability {
		amount = adj.Neg()
	}
	total := p.booked
	if p.liability {
		total = total.Neg()
	}
	if total.Add(amount).IsNegative() {
		return shared.Conflict("Penyesuaian kurs melebihi sisa dokumen.")
	}
	// amount_currency = 0: hanya nilai rupiah yang berubah.
	if _, err := tx.Exec(ctx, `
		INSERT INTO open_item_entry (id, kind, party_id, account_id, branch_id, source_type, source_id, target_type, target_id,
			currency, exchange_rate, amount_currency, amount, posting_date, journal_entry_id, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11::numeric, 0, $12::numeric, $13::date, $14, $15)
	`, shared.NewID("oi"), p.accountType, it.PartyID, it.AccountID, branchID, sourceType, sourceID, it.TargetType, it.TargetID,
		currency, rate, shared.FormatMoney(amount), postingDate, journalID, actor.ID); err != nil {
		return shared.Internal("Gagal menyimpan open item kurs.", err)
	}
	return nil
}

func fxLine(accountID, branchID, partyID, currency, rate, memo string, adj decimal.Decimal) accounting.JournalLineInput {
	l := accounting.JournalLineInput{AccountID: accountID, BranchID: branchID, PartyID: partyID,
		Currency: currency, ExchangeRate: rate, AmountCurrency: "0.00", Memo: memo}
	if adj.IsPositive() {
		l.Debit = adj
	} else {
		l.Credit = adj.Neg()
	}
	return l
}

func (s *Service) gainLossAccount(ctx context.Context, override string) (string, error) {
	id := strings.TrimSpace(override)
	if id == "" {
		id = mappedAccount(ctx, s.pool, "fx", "fx_gain_loss")
	}
	a, err := postableAccount(ctx, s.pool, id, "Akun selisih kurs")
	if err != nil {
		return "", err
	}
	if a.RootType != "income" && a.RootType != "expense" {
		return "", shared.BadRequest("Akun selisih kurs harus akun pendapatan atau beban.")
	}
	return id, nil
}

// RealizedDiffInput: saldo valas yang dilunasi pada kurs berbeda dari kurs pencatatan.
type RealizedDiffInput struct {
	FXItem
	BranchID          string `json:"branchId"`
	PostingDate       string `json:"postingDate"`
	CurrencyCode      string `json:"currencyCode"`
	OriginalRate      string `json:"originalRate"`
	SettlementRate    string `json:"settlementRate"`
	Reference         string `json:"reference"`
	GainLossAccountID string `json:"gainLossAccountId,omitempty"`
}

// RealizedDiffResult adalah selisih terealisasi. GainAmount negatif berarti rugi.
type RealizedDiffResult struct {
	Reference  string  `json:"reference"`
	Adjustment string  `json:"adjustment"`
	GainAmount string  `json:"gainAmount"`
	JournalID  *string `json:"journalId"`
}

// RealizedDiff menyesuaikan nilai IDR saldo ke kurs pelunasan, idempoten per cabang+referensi (FIN-17).
func (s *Service) RealizedDiff(ctx context.Context, actor *auth.Actor, in RealizedDiffInput, meta system.AuditMeta) (*RealizedDiffResult, error) {
	in.BranchID = strings.TrimSpace(in.BranchID)
	if err := auth.Authorize(actor, "accounting:post", in.BranchID); err != nil {
		return nil, err
	}
	in.Reference = strings.TrimSpace(in.Reference)
	if in.BranchID == "" || in.Reference == "" || !validDate(in.PostingDate) {
		return nil, shared.BadRequest("Cabang, tanggal, dan referensi pelunasan wajib diisi.")
	}
	currency, err := foreignCode(in.CurrencyCode)
	if err != nil {
		return nil, err
	}
	amount, err := positiveMoney(in.AmountCurrency, "Nilai valas")
	if err != nil {
		return nil, err
	}
	original, err := parseRate(in.OriginalRate, "Kurs pencatatan")
	if err != nil {
		return nil, err
	}
	settlement, err := parseRate(in.SettlementRate, "Kurs pelunasan")
	if err != nil {
		return nil, err
	}
	gl, err := s.gainLossAccount(ctx, in.GainLossAccountID)
	if err != nil {
		return nil, err
	}
	diff := shared.RoundMoney(amount.Mul(settlement)).Sub(shared.RoundMoney(amount.Mul(original)))
	res := &RealizedDiffResult{Reference: in.Reference, Adjustment: "0.00", GainAmount: "0.00"}
	sourceID := in.BranchID + ":" + in.Reference

	err = s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "fx_realized:"+sourceID); err != nil {
			return shared.Internal("Gagal mengunci referensi.", err)
		}
		pos, err := fxPositionTx(ctx, tx, in.BranchID, in.PostingDate, in.FXItem)
		if err != nil {
			return err
		}
		adj := diff
		if pos.liability {
			adj = diff.Neg()
		}
		var jeID, debit, credit string
		err = tx.QueryRow(ctx, `SELECT e.id, sum(l.debit)::text, sum(l.credit)::text FROM journal_entry e JOIN journal_line l ON l.entry_id = e.id
			WHERE e.source_type = 'fx_realized' AND e.source_id = $1 AND l.account_id = $2 GROUP BY e.id`, sourceID, in.AccountID).Scan(&jeID, &debit, &credit)
		if err == nil {
			posted := dec(debit).Sub(dec(credit))
			if !posted.Equal(adj) {
				return shared.Conflict("Referensi pelunasan ini sudah dipakai dengan nilai berbeda.")
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return shared.Internal("Gagal memeriksa referensi.", err)
		} else if adj.IsZero() {
			return nil
		} else {
			memo := fmt.Sprintf("Selisih kurs terealisasi %s %s", currency, in.Reference)
			jeID, _, err = accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
				DocType: "JE", DefaultPrefix: "JE", BranchID: in.BranchID, PostingDate: in.PostingDate,
				SourceType: "fx_realized", SourceID: sourceID, Purpose: "post", Memo: memo,
				Lines: []accounting.JournalLineInput{
					fxLine(in.AccountID, in.BranchID, in.PartyID, currency, settlement.StringFixed(8), memo, adj),
					fxLine(gl, in.BranchID, "", "IDR", "1", memo, adj.Neg()),
				},
			}, meta)
			if err != nil {
				return err
			}
			if err := fxOpenItemTx(ctx, tx, actor, pos, in.FXItem, in.BranchID, currency, settlement.StringFixed(8), in.PostingDate, "fx_realized", sourceID, jeID, adj); err != nil {
				return err
			}
		}
		res.JournalID = &jeID
		res.Adjustment = shared.FormatMoney(diff)
		res.GainAmount = shared.FormatMoney(adj) // debit akun moneter = laba
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// RevaluationDetail adalah perhitungan per saldo.
type RevaluationDetail struct {
	FXItem
	AccountCode string `json:"accountCode"`
	AccountName string `json:"accountName"`
	BookedIDR   string `json:"bookedAmount"`
	RevaluedIDR string `json:"revaluedAmount"`
	Difference  string `json:"difference"` // positif = laba
}

// Revaluation adalah satu revaluasi per cabang, periode, dan mata uang (FIN-18).
type Revaluation struct {
	ID           string              `json:"id"`
	BranchID     string              `json:"branchId"`
	BranchName   string              `json:"branchName"`
	Period       string              `json:"period"`
	PostingDate  string              `json:"postingDate"`
	CurrencyCode string              `json:"currencyCode"`
	ClosingRate  string              `json:"closingRate"`
	TotalFxDiff  string              `json:"totalFxDiff"`
	Details      []RevaluationDetail `json:"details"`
	JournalID    *string             `json:"journalId"`
	CreatedAt    time.Time           `json:"createdAt"`
	Existing     bool                `json:"alreadyRun"`
}

// RevaluationInput. Saldo valas diisi pengguna: modul lain belum mencatat mata uang asing di ledger.
type RevaluationInput struct {
	BranchID          string   `json:"branchId"`
	Period            string   `json:"period"`
	CurrencyCode      string   `json:"currencyCode"`
	ClosingRate       string   `json:"closingRate,omitempty"`
	GainLossAccountID string   `json:"gainLossAccountId,omitempty"`
	Balances          []FXItem `json:"balances"`
}

const revaluationSelect = `
	SELECT r.id, r.branch_id, b.name, r.period, r.posting_date::text, r.currency_code, r.closing_rate::text,
	       r.total_fx_diff::text, r.details, r.journal_id, r.created_at
	FROM fx_revaluation r JOIN branch b ON b.id = r.branch_id`

func scanRevaluation(row pgx.Row) (*Revaluation, error) {
	var r Revaluation
	var raw []byte
	if err := row.Scan(&r.ID, &r.BranchID, &r.BranchName, &r.Period, &r.PostingDate, &r.CurrencyCode, &r.ClosingRate,
		&r.TotalFxDiff, &raw, &r.JournalID, &r.CreatedAt); err != nil {
		return nil, err
	}
	return &r, json.Unmarshal(raw, &r.Details)
}

// ListRevaluations mendaftar revaluasi pada cabang pengguna.
func (s *Service) ListRevaluations(ctx context.Context, actor *auth.Actor, branchID string) ([]Revaluation, error) {
	if err := auth.AuthorizeAny(actor, viewAccounting, branchID); err != nil {
		return nil, err
	}
	var w where
	w.add("r.branch_id = ANY(?)", actor.BranchIDs)
	w.eq("r.branch_id", branchID)
	return collect(ctx, s.pool, scanRevaluation, revaluationSelect+w.sql()+" ORDER BY r.period DESC, r.currency_code", w.args...)
}

// RunRevaluation memposting selisih kurs belum terealisasi pada akhir periode, sekali per cabang-periode-mata uang.
func (s *Service) RunRevaluation(ctx context.Context, actor *auth.Actor, in RevaluationInput, meta system.AuditMeta) (*Revaluation, error) {
	in.BranchID = strings.TrimSpace(in.BranchID)
	if err := auth.Authorize(actor, "accounting:post", in.BranchID); err != nil {
		return nil, err
	}
	if in.BranchID == "" {
		return nil, shared.BadRequest("Cabang wajib dipilih.")
	}
	_, end, err := periodBounds(in.Period)
	if err != nil {
		return nil, err
	}
	currency, err := foreignCode(in.CurrencyCode)
	if err != nil {
		return nil, err
	}

	var out *Revaluation
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		key := "fx_reval:" + in.BranchID + ":" + in.Period + ":" + currency
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, key); err != nil {
			return shared.Internal("Gagal mengunci revaluasi.", err)
		}
		existing, err := scanRevaluation(tx.QueryRow(ctx, revaluationSelect+" WHERE r.branch_id = $1 AND r.period = $2 AND r.currency_code = $3",
			in.BranchID, in.Period, currency))
		if err == nil {
			existing.Existing = true
			out = existing
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return shared.Internal("Gagal memeriksa revaluasi.", err)
		}
		if len(in.Balances) == 0 {
			return shared.BadRequest("Isi minimal satu saldo valas.")
		}
		rateText := strings.TrimSpace(in.ClosingRate)
		if rateText == "" {
			latest, err := latestRate(ctx, tx, currency, end)
			if err != nil {
				return err
			}
			rateText = latest.Rate
		}
		rate, err := parseRate(rateText, "Kurs penutup")
		if err != nil {
			return err
		}
		gl, err := s.gainLossAccount(ctx, in.GainLossAccountID)
		if err != nil {
			return err
		}

		id := shared.NewID("fxv")
		total := decimal.Zero
		details := []RevaluationDetail{}
		lines := []accounting.JournalLineInput{}
		type pending struct {
			pos fxPosition
			it  FXItem
			adj decimal.Decimal
		}
		openItems := []pending{}
		seen := map[string]bool{}
		memo := fmt.Sprintf("Revaluasi kurs %s %s", currency, in.Period)
		for _, it := range in.Balances {
			k := it.AccountID + "|" + it.TargetType + "|" + it.TargetID
			if seen[k] {
				return shared.BadRequest("Saldo yang sama diisi dua kali.")
			}
			seen[k] = true
			fx, err := shared.ParseMoney(it.AmountCurrency)
			if err != nil || fx.IsNegative() {
				return shared.BadRequest("Saldo valas harus angka 0 atau lebih (maks. 2 desimal).")
			}
			pos, err := fxPositionTx(ctx, tx, in.BranchID, end, it)
			if err != nil {
				return err
			}
			value := shared.RoundMoney(fx.Mul(rate))
			if pos.liability {
				value = value.Neg()
			}
			adj := value.Sub(pos.booked) // debit(+)/kredit(-) pada akun moneter; debit = laba
			d := RevaluationDetail{FXItem: it, BookedIDR: shared.FormatMoney(pos.booked.Abs()),
				RevaluedIDR: shared.FormatMoney(value.Abs()), Difference: shared.FormatMoney(adj)}
			if err := tx.QueryRow(ctx, `SELECT code, name FROM account WHERE id = $1`, it.AccountID).Scan(&d.AccountCode, &d.AccountName); err != nil {
				return shared.Internal("Gagal membaca akun.", err)
			}
			details = append(details, d)
			if adj.IsZero() {
				continue
			}
			total = total.Add(adj)
			lines = append(lines,
				fxLine(it.AccountID, in.BranchID, it.PartyID, currency, rate.StringFixed(8), memo, adj),
				fxLine(gl, in.BranchID, "", "IDR", "1", memo, adj.Neg()))
			openItems = append(openItems, pending{pos, it, adj})
		}

		var jeID *string
		if len(lines) > 0 {
			entry, _, err := accounting.PostJournalTx(ctx, tx, actor, accounting.PostJournalInput{
				DocType: "JE", DefaultPrefix: "JE", BranchID: in.BranchID, PostingDate: end,
				SourceType: "fx_revaluation", SourceID: id, Purpose: "post", Memo: memo, Lines: lines,
			}, meta)
			if err != nil {
				return err
			}
			jeID = &entry
			for _, p := range openItems {
				if err := fxOpenItemTx(ctx, tx, actor, p.pos, p.it, in.BranchID, currency, rate.StringFixed(8), end, "fx_revaluation", id, entry, p.adj); err != nil {
					return err
				}
			}
		} else if _, err := system.RequireOpenPeriodTx(ctx, tx, end); err != nil {
			return err
		}
		raw, err := json.Marshal(details)
		if err != nil {
			return shared.Internal("Gagal menyusun rincian.", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO fx_revaluation (id, branch_id, period, posting_date, currency_code, closing_rate, total_fx_diff, details, journal_id, created_by)
			VALUES ($1, $2, $3, $4::date, $5, $6::numeric, $7::numeric, $8::jsonb, $9, $10)
		`, id, in.BranchID, in.Period, end, currency, rate.StringFixed(8), shared.FormatMoney(total), raw, jeID, actor.ID); err != nil {
			return writeError(err, "Revaluasi periode ini sudah ada.", "Gagal menyimpan revaluasi.")
		}
		if out, err = one(ctx, tx, scanRevaluation, "Revaluasi tidak ditemukan.", revaluationSelect+" WHERE r.id = $1", id); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "fx_revaluation_post", "fx_revaluation", id, &in.BranchID, nil, out, memo, meta)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
