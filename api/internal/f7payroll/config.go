package f7payroll

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Bracket: nilai sampai dengan UpTo (kosong = seterusnya) memakai tarif Rate persen.
type Bracket struct {
	UpTo string `json:"upTo"`
	Rate string `json:"rate"`
}

type TERConfig struct {
	Monthly             map[string][]Bracket `json:"monthly"`
	Category            map[string]string    `json:"category"`
	Daily               []Bracket            `json:"daily"`
	DailyAboveBaseShare string               `json:"dailyAboveBaseShare"`
}

type PPhConfig struct {
	PTKPSelf               decimal.Decimal `json:"ptkpSelf"`
	PTKPMarried            decimal.Decimal `json:"ptkpMarried"`
	PTKPDependent          decimal.Decimal `json:"ptkpDependent"`
	MaxDependents          int             `json:"maxDependents"`
	Brackets               []Bracket       `json:"brackets"`
	OccupationalRate       decimal.Decimal `json:"occupationalRate"`
	OccupationalMonthlyMax decimal.Decimal `json:"occupationalMonthlyMax"`
	OccupationalAnnualMax  decimal.Decimal `json:"occupationalAnnualMax"`
	TaxableIncomeRounding  decimal.Decimal `json:"taxableIncomeRounding"`
	LastMonth              int             `json:"lastMonth"`
}

type shareRate struct {
	Employer decimal.Decimal `json:"employer"`
	Employee decimal.Decimal `json:"employee"`
	Cap      string          `json:"cap"`
	Floor    string          `json:"floor"`
}

type BPJSConfig struct {
	Health shareRate `json:"health"`
	JHT    struct {
		Employer decimal.Decimal `json:"employer"`
		Employee decimal.Decimal `json:"employee"`
	} `json:"jht"`
	JP struct {
		Employer decimal.Decimal `json:"employer"`
		Employee decimal.Decimal `json:"employee"`
		Cap      string          `json:"cap"`
	} `json:"jp"`
	JKK map[string]decimal.Decimal `json:"jkk"`
	JKM decimal.Decimal            `json:"jkm"`
}

type THRConfig struct {
	MinMonths       int             `json:"minMonths"`
	FullMonths      int             `json:"fullMonths"`
	PayDaysBefore   int             `json:"payDaysBefore"`
	LatePenaltyRate decimal.Decimal `json:"latePenaltyRate"`
}

type YearStep struct {
	FromYears int `json:"fromYears"`
	Months    int `json:"months"`
}

type SeveranceConfig struct {
	Severance         []YearStep                 `json:"severance"`
	Service           []YearStep                 `json:"service"`
	ReasonMultipliers map[string]decimal.Decimal `json:"reasonMultipliers"`
}

// Config adalah satu versi aturan payroll.
type Config struct {
	ID            string          `json:"id"`
	Code          string          `json:"code"`
	EffectiveFrom string          `json:"effectiveFrom"`
	Basis         string          `json:"basis"`
	Params        json.RawMessage `json:"params"`
	Verified      bool            `json:"verified"`
}

var configNames = map[string]string{"pph21": "PPh 21 (PTKP dan Pasal 17)", "ter": "Tabel tarif efektif PPh 21",
	"bpjs": "BPJS", "thr": "THR", "severance": "Pesangon"}

// loadConfig membaca versi yang berlaku pada tanggal on. Tidak ada versi berlaku berarti
// hitungan ditolak; angka tidak pernah ditebak.
func loadConfig(ctx context.Context, q querier, code string, on time.Time, out any) error {
	var raw []byte
	err := q.QueryRow(ctx, `SELECT params FROM payroll_config WHERE code=$1 AND effective_from <= $2::date
		ORDER BY effective_from DESC LIMIT 1`, code, iso(on)).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return shared.Conflict("Aturan " + configNames[code] + " yang berlaku pada " + iso(on) + " belum dikonfigurasi; hitungan ditolak.")
	}
	if err != nil {
		return shared.Internal("Gagal membaca aturan payroll.", err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return shared.Internal("Aturan payroll rusak.", err)
	}
	return nil
}

func validBrackets(b []Bracket, open bool) bool {
	prev := decimal.Zero
	for i, x := range b {
		rate, err := decimal.NewFromString(x.Rate)
		if err != nil || rate.IsNegative() || rate.GreaterThanOrEqual(decimal.NewFromInt(100)) {
			return false
		}
		if x.UpTo == "" {
			return open && i == len(b)-1
		}
		up, err := decimal.NewFromString(x.UpTo)
		if err != nil || !up.GreaterThan(prev) {
			return false
		}
		prev = up
	}
	return !open && len(b) > 0
}

func optionalMoney(s string) bool {
	if s == "" {
		return true
	}
	d, err := decimal.NewFromString(s)
	return err == nil && d.IsPositive()
}

func validConfig(v any) bool {
	switch c := v.(type) {
	case *TERConfig:
		for _, cat := range c.Category {
			if !validBrackets(c.Monthly[cat], true) {
				return false
			}
		}
		share, err := decimal.NewFromString(c.DailyAboveBaseShare)
		return len(c.Category) > 0 && validBrackets(c.Daily, false) && err == nil && share.IsPositive()
	case *PPhConfig:
		return c.PTKPSelf.IsPositive() && !c.PTKPMarried.IsNegative() && !c.PTKPDependent.IsNegative() && c.MaxDependents >= 0 &&
			validBrackets(c.Brackets, true) && !c.OccupationalRate.IsNegative() && c.OccupationalMonthlyMax.IsPositive() &&
			c.OccupationalAnnualMax.IsPositive() && c.TaxableIncomeRounding.IsPositive() && c.LastMonth >= 1 && c.LastMonth <= 12
	case *BPJSConfig:
		return optionalMoney(c.Health.Cap) && optionalMoney(c.Health.Floor) && optionalMoney(c.JP.Cap) && len(c.JKK) > 0 &&
			c.Health.Employer.IsPositive() && c.JHT.Employer.IsPositive() && c.JP.Employer.IsPositive() && c.JKM.IsPositive()
	case *THRConfig:
		return c.MinMonths > 0 && c.FullMonths >= c.MinMonths && c.PayDaysBefore >= 0 && !c.LatePenaltyRate.IsNegative()
	case *SeveranceConfig:
		return len(c.Severance) > 0 && len(c.Service) > 0
	}
	return false
}

func (s *Service) ListConfigs(ctx context.Context, actor *auth.Actor) ([]Config, error) {
	if err := manage(actor, ""); err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, func(r pgx.Rows, c *Config) error {
		return r.Scan(&c.ID, &c.Code, &c.EffectiveFrom, &c.Basis, &c.Params, &c.Verified)
	}, `SELECT id, code, effective_from::text, basis, params, verified FROM payroll_config ORDER BY code, effective_from DESC`)
}

type ConfigInput struct {
	Code          string          `json:"code"`
	EffectiveFrom string          `json:"effectiveFrom"`
	Basis         string          `json:"basis"`
	Params        json.RawMessage `json:"params"`
}

// AddConfig menambah versi aturan baru (selalu belum diverifikasi); versi lama tidak diubah.
func (s *Service) AddConfig(ctx context.Context, actor *auth.Actor, in ConfigInput, meta system.AuditMeta) (map[string]string, error) {
	if err := manage(actor, "", PermApprove); err != nil {
		return nil, err
	}
	targets := map[string]any{"pph21": &PPhConfig{}, "ter": &TERConfig{}, "bpjs": &BPJSConfig{}, "thr": &THRConfig{}, "severance": &SeveranceConfig{}}
	target, ok := targets[in.Code]
	if !ok {
		return nil, shared.BadRequest("Kode aturan tidak dikenal.")
	}
	d := json.NewDecoder(bytes.NewReader(in.Params))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil || !validConfig(target) {
		return nil, shared.BadRequest("Isi aturan belum lengkap atau tidak sesuai bentuknya.")
	}
	eff, err := parseDate(in.EffectiveFrom, "Berlaku sejak")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Basis) == "" {
		return nil, shared.BadRequest("Dasar aturan wajib diisi.")
	}
	id := shared.NewID("pyc")
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO payroll_config (id, code, effective_from, basis, params, created_by) VALUES ($1,$2,$3,$4,$5,$6)`,
			id, in.Code, iso(eff), in.Basis, []byte(in.Params), actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "payroll_config.create", "payroll_config", id, "", in, in.Basis, meta)
	})
	return map[string]string{"id": id}, err
}
