package f7hr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"sirkula/api/internal/auth"
	"sirkula/api/internal/shared"
	"sirkula/api/internal/system"
)

// Tier: jam ke-(batas sebelumnya+1) sampai UpTo memakai Multiplier.
type Tier struct {
	UpTo       int             `json:"upTo"`
	Multiplier decimal.Decimal `json:"multiplier"`
}

type OvertimeParams struct {
	WorkdayMaxPerDay   decimal.Decimal `json:"workdayMaxPerDay"`
	WorkdayMaxPerWeek  decimal.Decimal `json:"workdayMaxPerWeek"`
	HourlyDivisor      decimal.Decimal `json:"hourlyDivisor"`
	MinBaseShare       decimal.Decimal `json:"minBaseShare"`
	Workday            []Tier          `json:"workday"`
	HolidayFiveDay     []Tier          `json:"holidayFiveDay"`
	HolidaySixDay      []Tier          `json:"holidaySixDay"`
	HolidaySixDayShort []Tier          `json:"holidaySixDayShort"`
}

type PKWTParams struct {
	InitialMaxMonths          int `json:"initialMaxMonths"`
	MaxExtensions             int `json:"maxExtensions"`
	ExtensionMaxMonths        int `json:"extensionMaxMonths"`
	NoticeDays                int `json:"noticeDays"`
	RegisterWorkingDays       int `json:"registerWorkingDays"`
	CompensationDivisorMonths int `json:"compensationDivisorMonths"`
}

type PayTier struct {
	Months  int             `json:"months"` // 0 = seterusnya
	Percent decimal.Decimal `json:"percent"`
}

type LeaveType struct {
	Label           string    `json:"label"`
	Unit            string    `json:"unit"` // workdays | calendar_days
	Ledger          bool      `json:"ledger,omitempty"`
	Health          bool      `json:"health,omitempty"`
	GrantDays       int       `json:"grantDays,omitempty"`
	AfterMonths     int       `json:"afterMonths,omitempty"`
	EveryYears      int       `json:"everyYears,omitempty"`
	MaxDays         int       `json:"maxDays,omitempty"`
	ExtraDays       int       `json:"extraDays,omitempty"` // hanya dengan keterangan
	MaxDaysPerMonth int       `json:"maxDaysPerMonth,omitempty"`
	MaxMonths       int       `json:"maxMonths,omitempty"`
	ExtraMonths     int       `json:"extraMonths,omitempty"` // hanya dengan keterangan
	MaxExtraDays    int       `json:"maxExtraDays,omitempty"`
	PayTiers        []PayTier `json:"payTiers,omitempty"`
}

type LeaveParams struct {
	Types map[string]LeaveType `json:"types"`
}

type WorkingTimeParams struct {
	HoursPerDaySixDayWeek  decimal.Decimal `json:"hoursPerDaySixDayWeek"`
	HoursPerDayFiveDayWeek decimal.Decimal `json:"hoursPerDayFiveDayWeek"`
	HoursPerWeek           decimal.Decimal `json:"hoursPerWeek"`
}

// Parameter adalah satu versi aturan ketenagakerjaan.
type Parameter struct {
	ID            string          `json:"id"`
	Code          string          `json:"code"`
	EffectiveFrom string          `json:"effectiveFrom"`
	Params        json.RawMessage `json:"params"`
	Basis         string          `json:"basis"`
	Verified      bool            `json:"verified"`
}

// LoadParams membaca versi yang berlaku pada tanggal on ke out. Sebelum versi pertama, versi pertama
// dipakai (aturan transisi belum diverifikasi, PRD Lampiran A V-27).
func LoadParams(ctx context.Context, q Querier, code string, on time.Time, out any) error {
	var raw []byte
	err := q.QueryRow(ctx, `SELECT params FROM hr_labor_param WHERE code = $1
		ORDER BY (effective_from <= $2::date) DESC,
			CASE WHEN effective_from <= $2::date THEN effective_from END DESC, effective_from LIMIT 1`, code, iso(on)).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return shared.Conflict("Parameter ketenagakerjaan " + code + " belum dikonfigurasi.")
	}
	if err != nil {
		return shared.Internal("Gagal membaca parameter.", err)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return shared.Internal("Parameter ketenagakerjaan rusak.", err)
	}
	return nil
}

func (s *Service) ListParameters(ctx context.Context, actor *auth.Actor) ([]Parameter, error) {
	if err := access(actor, ""); err != nil {
		return nil, err
	}
	return collect(ctx, s.pool, func(r pgx.Rows, p *Parameter) error {
		return r.Scan(&p.ID, &p.Code, &p.EffectiveFrom, &p.Params, &p.Basis, &p.Verified)
	}, `SELECT id, code, effective_from::text, params, basis, verified FROM hr_labor_param ORDER BY code, effective_from DESC`)
}

type ParameterInput struct {
	Code          string          `json:"code"`
	EffectiveFrom string          `json:"effectiveFrom"`
	Params        json.RawMessage `json:"params"`
	Basis         string          `json:"basis"`
}

// AddParameter menambah versi aturan baru; versi lama tidak diubah.
func (s *Service) AddParameter(ctx context.Context, actor *auth.Actor, in ParameterInput, meta system.AuditMeta) (map[string]string, error) {
	if err := access(actor, "", PermApprove); err != nil {
		return nil, err
	}
	var target any
	switch in.Code {
	case "working_time":
		target = &WorkingTimeParams{}
	case "overtime":
		target = &OvertimeParams{}
	case "pkwt":
		target = &PKWTParams{}
	case "leave":
		target = &LeaveParams{}
	default:
		return nil, shared.BadRequest("Kode parameter tidak dikenal.")
	}
	dec := json.NewDecoder(bytes.NewReader(in.Params))
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return nil, shared.BadRequest("Isi parameter tidak sesuai bentuk aturan " + in.Code + ".")
	}
	if !validParams(target) {
		return nil, shared.BadRequest("Isi parameter belum lengkap.")
	}
	eff, err := parseDate(in.EffectiveFrom, "Berlaku sejak")
	if err != nil {
		return nil, err
	}
	if nilIfEmpty(in.Basis) == nil {
		return nil, shared.BadRequest("Dasar aturan wajib diisi.")
	}
	id := shared.NewID("hrp")
	err = s.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO hr_labor_param (id, code, effective_from, params, basis, created_by) VALUES ($1,$2,$3,$4,$5,$6)`,
			id, in.Code, iso(eff), []byte(in.Params), in.Basis, actor.ID); err != nil {
			return err
		}
		return audit(ctx, tx, actor, "hr_param.create", "hr_labor_param", id, "", in, in.Basis, meta)
	})
	return map[string]string{"id": id}, err
}

func validParams(v any) bool {
	switch p := v.(type) {
	case *WorkingTimeParams:
		return p.HoursPerDayFiveDayWeek.IsPositive() && p.HoursPerDaySixDayWeek.IsPositive() && p.HoursPerWeek.IsPositive()
	case *OvertimeParams:
		for _, tiers := range [][]Tier{p.Workday, p.HolidayFiveDay, p.HolidaySixDay, p.HolidaySixDayShort} {
			prev := 0
			for _, t := range tiers {
				if t.UpTo <= prev || !t.Multiplier.IsPositive() {
					return false
				}
				prev = t.UpTo
			}
			if prev == 0 {
				return false
			}
		}
		return p.WorkdayMaxPerDay.IsPositive() && p.WorkdayMaxPerWeek.IsPositive() && p.HourlyDivisor.IsPositive() && !p.MinBaseShare.IsNegative()
	case *PKWTParams:
		return p.InitialMaxMonths > 0 && p.MaxExtensions >= 0 && p.ExtensionMaxMonths > 0 && p.CompensationDivisorMonths > 0
	case *LeaveParams:
		for _, t := range p.Types {
			if t.Label == "" || (t.Unit != "workdays" && t.Unit != "calendar_days") {
				return false
			}
		}
		return len(p.Types) > 0
	}
	return false
}
