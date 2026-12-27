package assets

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

var periodRe = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)

// plan describes one asset's depreciation in one book.
type plan struct {
	cost, residual decimal.Decimal
	life           int             // months
	declining      bool            //
	annualRate     decimal.Decimal // percent per year; unused for commercial straight line
	startMonth     int             // 1..12, month of acquisition
}

// accumulated returns total depreciation after the first n months of the plan.
//
// Rules: depreciation starts in the acquisition month with a full month. Straight line
// spreads (cost - residual) over the life (or cost × annualRate / 12 when a rate is
// given). Declining balance applies the annual rate to the book value at the start of
// each calendar year, one twelfth per month. The last month of the life absorbs the
// remainder, and book value never drops below the residual.
func (p plan) accumulated(n int) decimal.Decimal {
	base := p.cost.Sub(p.residual)
	total := decimal.Zero
	yearStart := p.cost
	for i := 0; i < n && i < p.life; i++ {
		if i > 0 && (p.startMonth-1+i)%12 == 0 {
			yearStart = p.cost.Sub(total)
		}
		var month decimal.Decimal
		switch {
		case p.declining:
			month = shared.RoundMoney(yearStart.Mul(p.annualRate).Div(decimal.NewFromInt(1200)))
		case p.annualRate.IsPositive():
			month = shared.RoundMoney(p.cost.Mul(p.annualRate).Div(decimal.NewFromInt(1200)))
		default:
			month = shared.RoundMoney(base.Div(decimal.NewFromInt(int64(p.life))))
		}
		if left := base.Sub(total); i == p.life-1 || month.GreaterThan(left) {
			month = left
		}
		total = total.Add(month)
	}
	return total
}

type fiscalRate struct {
	Years  int    `json:"years"`
	SLRate string `json:"slRate"`
	DBRate string `json:"dbRate"`
}

type fiscalConfig struct {
	rates                      map[string]fiscalRate
	verified                   bool
	effectiveFrom, basis, note string
}

// loadFiscalConfig reads the PMK 72/2023 parameters in force on the given date.
func loadFiscalConfig(ctx context.Context, q querier, on string) (fiscalConfig, error) {
	var c fiscalConfig
	var raw []byte
	err := q.QueryRow(ctx, `
		SELECT value, verified, effective_from::text, COALESCE(legal_basis, ''), COALESCE(note, '')
		FROM app_config
		WHERE category = 'assets' AND key = 'fiscal.depreciation.groups' AND effective_from <= $1::date
		ORDER BY effective_from DESC LIMIT 1`, on).Scan(&raw, &c.verified, &c.effectiveFrom, &c.basis, &c.note)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, shared.Conflict("Konfigurasi kelompok penyusutan fiskal belum berlaku pada " + on + ".")
	}
	if err != nil {
		return c, shared.Internal("Gagal membaca konfigurasi fiskal.", err)
	}
	if err := json.Unmarshal(raw, &c.rates); err != nil {
		return c, shared.Internal("Konfigurasi fiskal rusak.", err)
	}
	return c, nil
}

// FiscalGroup is one effective-dated fiscal group parameter (AST-04).
type FiscalGroup struct {
	FiscalGroup      string `json:"fiscalGroup"`
	UsefulLifeYears  int    `json:"usefulLifeYears"`
	StraightLineRate string `json:"straightLineRate"`
	DecliningRate    string `json:"decliningRate"`
	Verified         bool   `json:"verified"`
	EffectiveFrom    string `json:"effectiveFrom"`
	LegalBasis       string `json:"legalBasis"`
	Note             string `json:"note"`
}

// FiscalGroups returns the parameters in force today and whether they are verified.
func (s *Service) FiscalGroups(ctx context.Context, actor *auth.Actor) ([]FiscalGroup, bool, error) {
	if err := auth.Authorize(actor, permView, ""); err != nil {
		return nil, false, err
	}
	c, err := loadFiscalConfig(ctx, s.pool, shared.TodayDate(shared.DefaultTimezone))
	if err != nil {
		return nil, false, err
	}
	out := []FiscalGroup{}
	for _, g := range fiscalGroupOrder {
		if r, ok := c.rates[g]; ok {
			out = append(out, FiscalGroup{g, r.Years, r.SLRate, r.DBRate, c.verified, c.effectiveFrom, c.basis, c.note})
		}
	}
	return out, c.verified, nil
}

// RunInput is the depreciation run payload (AST-03, AST-04).
type RunInput struct {
	BranchID    string `json:"branchId"`
	Period      string `json:"period"`
	PostingDate string `json:"postingDate"`
	Book        string `json:"book"`
}

// RunEntry is one depreciation posted by a run.
type RunEntry struct {
	AssetCode      string `json:"assetCode"`
	AssetName      string `json:"assetName"`
	Amount         string `json:"amount"`
	BookValueAfter string `json:"bookValueAfter"`
}

// RunResult summarises a depreciation run.
type RunResult struct {
	Period      string     `json:"period"`
	Book        string     `json:"book"`
	Processed   int        `json:"processed"`
	Skipped     int        `json:"skipped"`
	TotalAmount string     `json:"totalAmount"`
	Entries     []RunEntry `json:"entries"`
}

func monthsBetween(fromDate, period string) (int, int) {
	f, _ := time.Parse("2006-01-02", fromDate)
	p, _ := time.Parse("2006-01", period)
	return (p.Year()-f.Year())*12 + int(p.Month()) - int(f.Month()), int(f.Month())
}

// RunDepreciation depreciates every active asset of a branch up to the period (INV-T11).
//
// Each asset gets at most one entry per (period, book). Months that were never run are
// caught up in the next run; a period older than one already recorded is skipped.
func (s *Service) RunDepreciation(ctx context.Context, actor *auth.Actor, in RunInput, meta system.AuditMeta) (RunResult, error) {
	var none RunResult
	in.BranchID = strings.TrimSpace(in.BranchID)
	if err := auth.Authorize(actor, permPost, in.BranchID); err != nil {
		return none, err
	}
	if in.BranchID == "" {
		return none, shared.BadRequest("Cabang wajib dipilih.")
	}
	if !periodRe.MatchString(in.Period) {
		return none, shared.BadRequest("Periode harus berformat YYYY-MM.")
	}
	if in.Book != "commercial" && in.Book != "fiscal" {
		return none, shared.BadRequest("Buku harus commercial atau fiscal.")
	}
	if _, err := parseDate(in.PostingDate, "Tanggal posting"); err != nil {
		return none, err
	}
	if in.PostingDate[:7] != in.Period {
		return none, shared.BadRequest("Tanggal posting harus berada di dalam periode penyusutan.")
	}

	tx, err := s.begin(ctx)
	if err != nil {
		return none, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Both books respect the period lock.
	if _, err := system.RequireOpenPeriodTx(ctx, tx, in.PostingDate); err != nil {
		return none, err
	}

	// Lock first, read afterwards: a concurrent run waits here and then sees our entries.
	lockRows, err := tx.Query(ctx, `SELECT id FROM fixed_asset WHERE branch_id = $1 AND status = 'active' ORDER BY id FOR UPDATE`, in.BranchID)
	if err != nil {
		return none, shared.Internal("Gagal mengunci aset.", err)
	}
	ids, err := pgx.CollectRows(lockRows, pgx.RowTo[string])
	if err != nil {
		return none, shared.Internal("Gagal mengunci aset.", err)
	}

	var cfg fiscalConfig
	if in.Book == "fiscal" {
		if cfg, err = loadFiscalConfig(ctx, tx, in.PostingDate); err != nil {
			return none, err
		}
	}

	out := RunResult{Period: in.Period, Book: in.Book, Entries: []RunEntry{}}
	total := decimal.Zero
	for _, id := range ids {
		a, err := scanAsset(tx.QueryRow(ctx, assetSelect+` WHERE f.id = $1`, id))
		if err != nil {
			return none, shared.Internal("Gagal membaca aset.", err)
		}
		var covered bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM asset_depreciation_entry WHERE asset_id=$1 AND book=$2 AND period >= $3)`,
			id, in.Book, in.Period).Scan(&covered); err != nil {
			return none, shared.Internal("Gagal memeriksa penyusutan.", err)
		}
		elapsed, startMonth := monthsBetween(a.AcquisitionDate, in.Period)
		if covered || elapsed < 0 || a.CapitalizationDate[:7] > in.Period {
			out.Skipped++
			continue
		}
		cost := dec(a.AcquisitionCost)
		p := plan{cost: cost, startMonth: startMonth}
		accum := dec(a.AccumulatedDepreciation)
		if in.Book == "commercial" {
			p.residual, p.life = dec(a.ResidualValue), a.UsefulLifeMonths
			if a.Method == "declining_balance" && p.life > 0 {
				// Double declining: 2 / useful life in years.
				p.declining, p.annualRate = true, decimal.NewFromInt(2400).Div(decimal.NewFromInt(int64(p.life)))
			}
		} else {
			accum = dec(a.AccumulatedFiscalDepreciation)
			r, ok := cfg.rates[a.FiscalGroup]
			if !ok {
				return none, shared.Conflict("Konfigurasi fiskal tidak memuat kelompok " + a.FiscalGroup + ".")
			}
			p.life, p.declining = r.Years*12, a.FiscalMethod == "declining_balance"
			rate := r.SLRate
			if p.declining {
				rate = r.DBRate
			}
			if p.annualRate, err = decimal.NewFromString(rate); err != nil {
				return none, shared.Internal("Tarif fiskal rusak.", err)
			}
		}
		amount := p.accumulated(elapsed + 1).Sub(accum)
		if p.life == 0 || !amount.IsPositive() {
			out.Skipped++
			continue
		}
		bookValue := cost.Sub(accum).Sub(amount)
		entryID := shared.NewID("ade")
		var journalID *string
		if in.Book == "commercial" {
			cat, err := getCategory(ctx, tx, a.CategoryID)
			if err != nil {
				return none, err
			}
			memo := "Penyusutan " + in.Period + " " + a.Code + " " + a.Name
			lines := journalLines{}
			lines.add(cat.DepExpenseAccountID, a.BranchID, a.DepartmentID, memo, amount)
			lines.add(cat.AccumDepAccountID, a.BranchID, a.DepartmentID, memo, amount.Neg())
			jid, err := post(ctx, tx, actor, a.BranchID, in.PostingDate, "asset_depreciation", entryID, memo, lines, meta)
			if err != nil {
				return none, err
			}
			journalID = &jid
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO asset_depreciation_entry (id, asset_id, branch_id, period, posting_date, book, amount, book_value_after, journal_id, created_by)
			VALUES ($1,$2,$3,$4,$5::date,$6,$7::numeric,$8::numeric,$9,$10)`,
			entryID, id, a.BranchID, in.Period, in.PostingDate, in.Book,
			shared.FormatMoney(amount), shared.FormatMoney(bookValue), journalID, actor.ID); err != nil {
			return none, shared.Internal("Gagal mencatat penyusutan.", err)
		}
		column := "accum_depreciation_commercial"
		if in.Book == "fiscal" {
			column = "accum_depreciation_fiscal"
		}
		// The version moves so that a disposal or transfer form opened earlier is rejected.
		if _, err := tx.Exec(ctx, `UPDATE fixed_asset SET `+column+` = `+column+` + $2::numeric, version=version+1, updated_at=now() WHERE id=$1`,
			id, shared.FormatMoney(amount)); err != nil {
			return none, shared.Internal("Gagal memperbarui akumulasi.", err)
		}
		total = total.Add(amount)
		out.Processed++
		out.Entries = append(out.Entries, RunEntry{a.Code, a.Name, shared.FormatMoney(amount), shared.FormatMoney(bookValue)})
	}
	out.TotalAmount = shared.FormatMoney(total)
	if out.Processed > 0 {
		if err := system.WriteAuditTx(ctx, tx, actor, "asset_depreciation_run", "asset_depreciation", nil, &in.BranchID, nil,
			map[string]any{"period": in.Period, "book": in.Book, "processed": out.Processed, "totalAmount": out.TotalAmount},
			"Penyusutan "+in.Period, meta); err != nil {
			return none, shared.Internal("Gagal mencatat audit.", err)
		}
	}
	return out, commit(ctx, tx)
}

// HistoryEntry is one depreciation record of an asset.
type HistoryEntry struct {
	ID               string `json:"id"`
	Period           string `json:"period"`
	Book             string `json:"book"`
	PostingDate      string `json:"postingDate"`
	Amount           string `json:"amount"`
	AccumulatedAfter string `json:"accumulatedAfter"`
	BookValueAfter   string `json:"bookValueAfter"`
}

// History returns both books of an asset. Visibility follows the asset's current branch.
func (s *Service) History(ctx context.Context, actor *auth.Actor, id string) ([]HistoryEntry, error) {
	if _, err := loadAsset(ctx, s.pool, actor, id, permView); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT e.id, e.period, e.book, e.posting_date::text, e.amount::text,
		       (f.acquisition_cost - e.book_value_after)::text, e.book_value_after::text
		FROM asset_depreciation_entry e JOIN fixed_asset f ON f.id = e.asset_id
		WHERE e.asset_id = $1 ORDER BY e.period, e.book`, id)
	if err != nil {
		return nil, shared.Internal("Gagal membaca riwayat penyusutan.", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[HistoryEntry])
	if err != nil {
		return nil, shared.Internal("Gagal memindai riwayat penyusutan.", err)
	}
	return out, nil
}
