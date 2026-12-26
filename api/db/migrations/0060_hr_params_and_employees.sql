-- +goose Up

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION f7hr_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '% bersifat append-only', TG_TABLE_NAME USING ERRCODE = '23514';
END $$;
-- +goose StatementEnd

-- F7 SDM (HR-01..HR-06). Parameter ketenagakerjaan bertanggal efektif (PRD 6.4), verified=false.

CREATE TABLE IF NOT EXISTS hr_labor_param (
    id text PRIMARY KEY,
    code text NOT NULL CHECK (code IN ('working_time', 'overtime', 'pkwt', 'leave')),
    effective_from date NOT NULL,
    params jsonb NOT NULL,
    basis text NOT NULL DEFAULT '',
    verified boolean NOT NULL DEFAULT false,
    created_by text,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (code, effective_from)
);

CREATE TABLE IF NOT EXISTS hr_department (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    parent_id text REFERENCES hr_department(id) ON DELETE RESTRICT,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Kolom *_enc berisi AES-256-GCM; nik_hash (HMAC) hanya untuk keunikan.
CREATE TABLE IF NOT EXISTS hr_employee (
    id text PRIMARY KEY,
    employee_number text NOT NULL UNIQUE,
    full_name text NOT NULL,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    department_id text REFERENCES hr_department(id) ON DELETE RESTRICT,
    position_name text NOT NULL DEFAULT '',
    manager_id text REFERENCES hr_employee(id) ON DELETE RESTRICT,
    user_id text UNIQUE REFERENCES app_user(id) ON DELETE RESTRICT,
    join_date date NOT NULL,
    end_date date,
    active boolean NOT NULL DEFAULT true,
    ptkp_status text NOT NULL DEFAULT '',
    work_days_per_week integer NOT NULL CHECK (work_days_per_week IN (5, 6)),
    shortest_weekday integer CHECK (shortest_weekday BETWEEN 1 AND 6),
    nik_enc text NOT NULL DEFAULT '',
    nik_hash text UNIQUE,
    npwp_enc text NOT NULL DEFAULT '',
    bank_name text NOT NULL DEFAULT '',
    bank_account_enc text NOT NULL DEFAULT '',
    bank_holder_enc text NOT NULL DEFAULT '',
    religion_enc text NOT NULL DEFAULT '',
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT hr_employee_dates_chk CHECK (end_date IS NULL OR end_date >= join_date),
    CONSTRAINT hr_employee_manager_chk CHECK (manager_id IS NULL OR manager_id <> id)
);

CREATE INDEX IF NOT EXISTS hr_employee_branch_idx ON hr_employee(branch_id);

-- Riwayat mutasi/promosi (append-only).
CREATE TABLE IF NOT EXISTS hr_employment_change (
    id text PRIMARY KEY,
    employee_id text NOT NULL REFERENCES hr_employee(id) ON DELETE RESTRICT,
    change_type text NOT NULL CHECK (change_type IN ('hire', 'transfer', 'promotion', 'demotion', 'other')),
    effective_date date NOT NULL,
    from_branch_id text REFERENCES branch(id),
    to_branch_id text NOT NULL REFERENCES branch(id),
    from_department_id text REFERENCES hr_department(id),
    to_department_id text REFERENCES hr_department(id),
    from_position text NOT NULL DEFAULT '',
    to_position text NOT NULL DEFAULT '',
    reason text NOT NULL DEFAULT '',
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS hr_contract (
    id text PRIMARY KEY,
    employee_id text NOT NULL REFERENCES hr_employee(id) ON DELETE RESTRICT,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    contract_number text NOT NULL UNIQUE,
    contract_type text NOT NULL CHECK (contract_type IN ('pkwt', 'pkwtt')),
    start_date date NOT NULL,
    end_date date,
    probation_end_date date,
    registered_at date,
    ended_at date,
    end_reason text NOT NULL DEFAULT '',
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT hr_contract_end_chk CHECK ((contract_type = 'pkwt' AND end_date IS NOT NULL AND end_date >= start_date AND probation_end_date IS NULL)
        OR (contract_type = 'pkwtt' AND end_date IS NULL))
);

CREATE INDEX IF NOT EXISTS hr_contract_employee_idx ON hr_contract(employee_id);

CREATE TABLE IF NOT EXISTS hr_contract_extension (
    id text PRIMARY KEY,
    contract_id text NOT NULL REFERENCES hr_contract(id) ON DELETE RESTRICT,
    seq integer NOT NULL CHECK (seq >= 1),
    start_date date NOT NULL,
    end_date date NOT NULL CHECK (end_date >= start_date),
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (contract_id, seq)
);

DROP TRIGGER IF EXISTS hr_employment_change_append_only ON hr_employment_change;

CREATE TRIGGER hr_employment_change_append_only BEFORE UPDATE OR DELETE ON hr_employment_change FOR EACH ROW EXECUTE FUNCTION f7hr_append_only();

INSERT INTO hr_labor_param (id, code, effective_from, basis, params) VALUES
('hrp-working-time-2026', 'working_time', DATE '2026-10-28', 'UU 27/2026 Ps. 115 (PRD 6.4)',
 '{"hoursPerDaySixDayWeek":"7","hoursPerDayFiveDayWeek":"8","hoursPerWeek":"40"}'),
('hrp-overtime-2026', 'overtime', DATE '2026-10-28', 'UU 27/2026 Ps. 116, 125; PP 35/2021 Ps. 32(4) (PRD 6.4)',
 '{"workdayMaxPerDay":"4","workdayMaxPerWeek":"18","hourlyDivisor":"173","minBaseShare":"0.75",
   "workday":[{"upTo":1,"multiplier":"1.5"},{"upTo":4,"multiplier":"2"}],
   "holidayFiveDay":[{"upTo":8,"multiplier":"2"},{"upTo":9,"multiplier":"3"},{"upTo":12,"multiplier":"4"}],
   "holidaySixDay":[{"upTo":7,"multiplier":"2"},{"upTo":8,"multiplier":"3"},{"upTo":11,"multiplier":"4"}],
   "holidaySixDayShort":[{"upTo":5,"multiplier":"2"},{"upTo":6,"multiplier":"3"},{"upTo":9,"multiplier":"4"}]}'),
('hrp-pkwt-2026', 'pkwt', DATE '2026-10-28', 'UU 27/2026 Ps. 82-88; PP 35/2021 Ps. 15-16 (PRD 6.4)',
 '{"initialMaxMonths":24,"maxExtensions":2,"extensionMaxMonths":12,"noticeDays":7,"registerWorkingDays":3,"compensationDivisorMonths":12}'),
('hrp-leave-2026', 'leave', DATE '2026-10-28', 'UU 27/2026 Ps. 118, 120, 121, 123, 124, 149 (PRD 6.4)',
 '{"types":{
   "annual":{"label":"Cuti tahunan","unit":"workdays","ledger":true,"grantDays":12,"afterMonths":12},
   "long_rest":{"label":"Istirahat panjang","unit":"calendar_days","ledger":true,"grantDays":30,"everyYears":5},
   "sick":{"label":"Sakit","unit":"workdays","health":true,"payTiers":[{"months":4,"percent":"100"},{"months":4,"percent":"75"},{"months":4,"percent":"50"},{"months":0,"percent":"25"}]},
   "menstrual":{"label":"Haid","unit":"workdays","health":true,"maxDaysPerMonth":2},
   "maternity":{"label":"Melahirkan","unit":"calendar_days","health":true,"maxMonths":3,"extraMonths":3,"payTiers":[{"months":4,"percent":"100"},{"months":2,"percent":"75"}]},
   "miscarriage":{"label":"Keguguran","unit":"calendar_days","health":true,"maxMonths":1,"maxExtraDays":15},
   "paternity_birth":{"label":"Pendampingan persalinan istri","unit":"workdays","maxDays":2,"extraDays":3},
   "paternity_miscarriage":{"label":"Pendampingan keguguran istri","unit":"workdays","health":true,"maxDays":2},
   "marriage":{"label":"Izin menikah","unit":"workdays","maxDays":3},
   "child_ceremony":{"label":"Izin menikahkan/khitan/baptis anak","unit":"workdays","maxDays":2},
   "family_death":{"label":"Izin keluarga inti/mertua/menantu meninggal","unit":"workdays","maxDays":2},
   "household_death":{"label":"Izin anggota serumah meninggal","unit":"workdays","maxDays":1},
   "unpaid":{"label":"Izin tanpa upah","unit":"workdays"}
 }}')
ON CONFLICT (code, effective_from) DO NOTHING;

-- +goose Down
SELECT 1;
