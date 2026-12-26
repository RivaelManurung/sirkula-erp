package logistics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
)

const (
	umkmKey  = "tax.pph_final_umkm"
	pph22Key = "tax.pph22_marketplace"
)

type taxConfig struct {
	value      []byte
	verified   bool
	legalBasis string
}

// configAt membaca konfigurasi pajak yang berlaku pada tanggal tertentu; nil bila belum ada.
func configAt(ctx context.Context, q querier, key, date string) (*taxConfig, error) {
	var c taxConfig
	err := q.QueryRow(ctx, `
		SELECT value, verified, COALESCE(legal_basis,'') FROM app_config
		WHERE category='tax' AND key=$1 AND effective_from <= $2::date
		ORDER BY effective_from DESC LIMIT 1`, key, date).Scan(&c.value, &c.verified, &c.legalBasis)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, shared.Internal("Gagal membaca konfigurasi pajak.", err)
	}
	return &c, nil
}

// UmkmRow adalah rekap satu bulan.
type UmkmRow struct {
	Month      string `json:"month"`
	Turnover   string `json:"turnover"`
	Cumulative string `json:"cumulative"`
	Rate       string `json:"rate"`
	TaxAmount  string `json:"taxAmount"`
}

// UmkmSummary adalah rekap PPh final UMKM setahun (TAX-11).
type UmkmSummary struct {
	Year          string    `json:"year"`
	Rows          []UmkmRow `json:"rows"`
	TotalTurnover string    `json:"totalTurnover"`
	TotalTax      string    `json:"totalTax"`
	Threshold     string    `json:"threshold"`
	Remaining     string    `json:"remaining"`
	Exceeded      bool      `json:"exceeded"`
	Verified      bool      `json:"verified"`
	LegalBasis    string    `json:"legalBasis"`
	PartialScope  bool      `json:"partialScope"`
}

// UmkmSummary menghitung omzet dari akun pendapatan usaha di buku besar, per bulan.
func (s *Service) UmkmSummary(ctx context.Context, actor *auth.Actor, year, branchID string) (*UmkmSummary, error) {
	y, err := strconv.Atoi(year)
	if err != nil || y < 2000 || y > 2100 {
		return nil, shared.BadRequest("Tahun pajak tidak valid.")
	}
	branches, err := scopeBranches(actor, branchID)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT to_char(je.posting_date, 'YYYY-MM'), sum(jl.credit - jl.debit)::text
		FROM journal_line jl
		JOIN journal_entry je ON je.id = jl.entry_id
		JOIN account a ON a.id = jl.account_id
		WHERE a.root_type='income' AND a.account_type='revenue' AND NOT je.is_closing AND NOT je.is_opening
		  AND jl.branch_id = ANY($1) AND je.posting_date >= make_date($2,1,1) AND je.posting_date <= make_date($2,12,31)
		GROUP BY 1`, branches, y)
	if err != nil {
		return nil, shared.Internal("Gagal membaca omzet.", err)
	}
	defer rows.Close()
	turnover := map[string]decimal.Decimal{}
	for rows.Next() {
		var month, total string
		if err := rows.Scan(&month, &total); err != nil {
			return nil, shared.Internal("Gagal membaca omzet.", err)
		}
		d, err := decimal.NewFromString(total)
		if err != nil {
			return nil, shared.Internal("Gagal membaca omzet.", err)
		}
		turnover[month] = d
	}
	if err := rows.Err(); err != nil {
		return nil, shared.Internal("Gagal membaca omzet.", err)
	}

	out := &UmkmSummary{Year: year, Rows: []UmkmRow{}, Verified: true}
	var total, totalTax, threshold decimal.Decimal
	var hasThreshold bool
	for m := 1; m <= 12; m++ {
		month := fmt.Sprintf("%04d-%02d", y, m)
		last := time.Date(y, time.Month(m)+1, 0, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
		cfg, err := configAt(ctx, s.pool, umkmKey, last)
		if err != nil {
			return nil, err
		}
		var v struct {
			RatePercent     string `json:"ratePercent"`
			ThresholdAmount string `json:"thresholdAmount"`
		}
		if cfg != nil {
			if err := json.Unmarshal(cfg.value, &v); err != nil {
				return nil, shared.Conflict("Konfigurasi PPh final UMKM tidak valid.")
			}
		}
		amount, ok := turnover[month]
		if cfg == nil {
			if ok {
				out.Verified = false
			}
		} else {
			out.Verified = out.Verified && cfg.verified
			out.LegalBasis = cfg.legalBasis
			if th, err := decimal.NewFromString(v.ThresholdAmount); err == nil {
				threshold, hasThreshold = th, true
			}
		}
		if !ok {
			continue
		}
		total = total.Add(amount)
		row := UmkmRow{Month: month, Turnover: amount.StringFixed(2), Cumulative: total.StringFixed(2)}
		if cfg != nil {
			rate, err := decimal.NewFromString(v.RatePercent)
			if err != nil {
				return nil, shared.Conflict("Tarif PPh final UMKM tidak valid.")
			}
			// Omzet bulanan negatif (retur lebih besar) tidak menghasilkan pajak negatif.
			t := shared.RoundMoney(decimal.Max(amount, decimal.Zero).Mul(rate).Shift(-2))
			row.Rate, row.TaxAmount = v.RatePercent, t.StringFixed(2)
			totalTax = totalTax.Add(t)
		}
		out.Rows = append(out.Rows, row)
	}
	out.TotalTurnover, out.TotalTax = total.StringFixed(2), totalTax.StringFixed(2)
	if hasThreshold {
		out.Threshold = threshold.StringFixed(2)
		out.Remaining = decimal.Max(threshold.Sub(total), decimal.Zero).StringFixed(2)
		out.Exceeded = total.GreaterThan(threshold)
	} else {
		out.Verified = false
	}
	var all int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM branch`).Scan(&all); err != nil {
		return nil, shared.Internal("Gagal membaca cabang.", err)
	}
	out.PartialScope = len(branches) < all
	return out, nil
}

// Pph22Row adalah satu pungutan PPh 22 marketplace.
type Pph22Row struct {
	Number      string `json:"number"`
	Platform    string `json:"platform"`
	Period      string `json:"period"`
	PayoutDate  string `json:"payoutDate"`
	BranchName  string `json:"branchName"`
	GrossAmount string `json:"grossAmount"`
	BaseAmount  string `json:"baseAmount"`
	Rate        string `json:"rate"`
	Pph22Amount string `json:"pph22Amount"`
	Verified    bool   `json:"verified"`
}

// Pph22Report adalah daftar dan total pungutan (TAX-12).
type Pph22Report struct {
	Rows             []Pph22Row `json:"rows"`
	TotalBaseAmount  string     `json:"totalBaseAmount"`
	TotalPph22Amount string     `json:"totalPph22Amount"`
}

// Pph22Report mengembalikan pungutan pada periode (opsional) dan cabang actor.
func (s *Service) Pph22Report(ctx context.Context, actor *auth.Actor, period, branchID string) (*Pph22Report, error) {
	if period != "" && !periodRe.MatchString(period) {
		return nil, shared.BadRequest("Periode wajib berformat YYYY-MM.")
	}
	branches, err := scopeBranches(actor, branchID)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT COALESCE(m.number,''), r.platform, r.period, m.payout_date::text, b.name, m.gross_amount::text,
		       r.base_amount::text, r.rate_percent::text, r.tax_amount::text, r.verified
		FROM pph22_withholding_record r
		JOIN marketplace_settlement m ON m.id = r.settlement_id
		JOIN branch b ON b.id = r.branch_id
		WHERE r.branch_id = ANY($1) AND ($2 = '' OR r.period = $2)
		ORDER BY m.payout_date, r.platform`, branches, period)
	if err != nil {
		return nil, shared.Internal("Gagal membaca pungutan PPh 22.", err)
	}
	defer rows.Close()
	out := &Pph22Report{Rows: []Pph22Row{}}
	var base, tax decimal.Decimal
	for rows.Next() {
		var r Pph22Row
		if err := rows.Scan(&r.Number, &r.Platform, &r.Period, &r.PayoutDate, &r.BranchName, &r.GrossAmount, &r.BaseAmount, &r.Rate, &r.Pph22Amount, &r.Verified); err != nil {
			return nil, shared.Internal("Gagal membaca pungutan PPh 22.", err)
		}
		b, _ := decimal.NewFromString(r.BaseAmount)
		t, _ := decimal.NewFromString(r.Pph22Amount)
		base, tax = base.Add(b), tax.Add(t)
		out.Rows = append(out.Rows, r)
	}
	out.TotalBaseAmount, out.TotalPph22Amount = base.StringFixed(2), tax.StringFixed(2)
	return out, rows.Err()
}
