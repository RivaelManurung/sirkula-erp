-- +goose Up
-- F7 payroll (HR-07..HR-13, HR-15, HR-16). Tarif, lapisan, dan plafon bertanggal efektif, verified=false.

CREATE TABLE IF NOT EXISTS payroll_config (
    id text PRIMARY KEY,
    code text NOT NULL CHECK (code IN ('pph21', 'ter', 'bpjs', 'thr', 'severance')),
    effective_from date NOT NULL,
    basis text NOT NULL,
    params jsonb NOT NULL,
    verified boolean NOT NULL DEFAULT false,
    created_by text,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (code, effective_from)
);

CREATE TABLE IF NOT EXISTS payroll_branch_setting (
    branch_id text PRIMARY KEY REFERENCES branch(id) ON DELETE RESTRICT,
    jkk_risk_class text NOT NULL DEFAULT '' CHECK (jkk_risk_class IN ('', 'very_low', 'low', 'medium', 'high', 'very_high')),
    proration_method text NOT NULL DEFAULT '' CHECK (proration_method IN ('', 'working_days', 'calendar_days')),
    updated_by text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS payroll_component (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('earning', 'deduction', 'pension')),
    is_base boolean NOT NULL DEFAULT false,
    fixed boolean NOT NULL DEFAULT false,
    taxable boolean NOT NULL DEFAULT false,
    bpjs_health boolean NOT NULL DEFAULT false,
    bpjs_employment boolean NOT NULL DEFAULT false,
    overtime_base boolean NOT NULL DEFAULT false,
    thr_base boolean NOT NULL DEFAULT false,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- Nilai gaji bertanggal efektif; append-only, nilai 0 mengakhiri komponen.
CREATE TABLE IF NOT EXISTS payroll_salary (
    id text PRIMARY KEY,
    employee_id text NOT NULL REFERENCES hr_employee(id) ON DELETE RESTRICT,
    component_id text NOT NULL REFERENCES payroll_component(id) ON DELETE RESTRICT,
    effective_from date NOT NULL,
    amount numeric(20,2) NOT NULL CHECK (amount >= 0),
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (employee_id, component_id, effective_from)
);

CREATE TABLE IF NOT EXISTS payroll_profile (
    employee_id text PRIMARY KEY REFERENCES hr_employee(id) ON DELETE RESTRICT,
    tax_method text NOT NULL DEFAULT 'gross' CHECK (tax_method IN ('gross', 'gross_up', 'net')),
    bpjs_health boolean NOT NULL DEFAULT false,
    bpjs_jht boolean NOT NULL DEFAULT false,
    bpjs_jp boolean NOT NULL DEFAULT false,
    bpjs_jkk boolean NOT NULL DEFAULT false,
    bpjs_jkm boolean NOT NULL DEFAULT false,
    updated_by text NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Penghasilan tahun berjalan sebelum payroll dijalankan di sistem ini.
CREATE TABLE IF NOT EXISTS payroll_opening (
    employee_id text NOT NULL REFERENCES hr_employee(id) ON DELETE RESTRICT,
    tax_year integer NOT NULL,
    through_month integer NOT NULL CHECK (through_month BETWEEN 1 AND 11),
    gross numeric(20,2) NOT NULL CHECK (gross >= 0),
    pension numeric(20,2) NOT NULL CHECK (pension >= 0),
    tax numeric(20,2) NOT NULL CHECK (tax >= 0),
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (employee_id, tax_year)
);

CREATE TABLE IF NOT EXISTS payroll_thr_holiday (
    id text PRIMARY KEY,
    name text NOT NULL,
    holiday_date date NOT NULL,
    religions text[] NOT NULL,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (name, holiday_date)
);

CREATE TABLE IF NOT EXISTS payroll_run (
    id text PRIMARY KEY,
    number text NOT NULL UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    run_type text NOT NULL CHECK (run_type IN ('regular', 'thr', 'final')),
    period text NOT NULL CHECK (period ~ '^[0-9]{4}-(0[1-9]|1[0-2])$'),
    posting_date date NOT NULL,
    thr_holiday_id text REFERENCES payroll_thr_holiday(id) ON DELETE RESTRICT,
    exit_id text,
    status text NOT NULL DEFAULT 'draft'
        CHECK (status IN ('draft', 'calculated', 'approved', 'locked', 'posted', 'paid', 'reversed', 'cancelled')),
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    calculated_by text,
    approved_by text,
    approved_at timestamptz,
    locked_by text,
    posted_by text,
    posted_at timestamptz,
    paid_by text,
    paid_date date,
    journal_entry_id text,
    payment_journal_id text,
    reversal_journal_id text,
    reverse_reason text NOT NULL DEFAULT ''
);
CREATE UNIQUE INDEX IF NOT EXISTS payroll_run_regular_uidx ON payroll_run(branch_id, period)
    WHERE run_type = 'regular' AND status NOT IN ('cancelled', 'reversed');
CREATE UNIQUE INDEX IF NOT EXISTS payroll_run_thr_uidx ON payroll_run(branch_id, thr_holiday_id)
    WHERE run_type = 'thr' AND status NOT IN ('cancelled', 'reversed');
CREATE UNIQUE INDEX IF NOT EXISTS payroll_run_final_uidx ON payroll_run(exit_id)
    WHERE run_type = 'final' AND status NOT IN ('cancelled', 'reversed');

CREATE TABLE IF NOT EXISTS payroll_adjustment (
    id text PRIMARY KEY,
    run_id text NOT NULL REFERENCES payroll_run(id) ON DELETE RESTRICT,
    employee_id text NOT NULL REFERENCES hr_employee(id) ON DELETE RESTRICT,
    component_id text NOT NULL REFERENCES payroll_component(id) ON DELETE RESTRICT,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (run_id, employee_id, component_id)
);

CREATE TABLE IF NOT EXISTS payroll_line (
    id text PRIMARY KEY,
    run_id text NOT NULL REFERENCES payroll_run(id) ON DELETE RESTRICT,
    employee_id text NOT NULL REFERENCES hr_employee(id) ON DELETE RESTRICT,
    earnings numeric(20,2) NOT NULL,
    tax_allowance numeric(20,2) NOT NULL,
    taxable_gross numeric(20,2) NOT NULL,
    pension_deductible numeric(20,2) NOT NULL,
    tax numeric(20,2) NOT NULL,
    bpjs_employee numeric(20,2) NOT NULL,
    bpjs_employer numeric(20,2) NOT NULL,
    other_deductions numeric(20,2) NOT NULL,
    loan_deduction numeric(20,2) NOT NULL,
    net numeric(20,2) NOT NULL CHECK (net >= 0),
    last_period boolean NOT NULL,
    items jsonb NOT NULL,
    tax_detail jsonb NOT NULL,
    basis_stamp text NOT NULL,
    UNIQUE (run_id, employee_id)
);

CREATE TABLE IF NOT EXISTS payroll_loan (
    id text PRIMARY KEY,
    number text NOT NULL UNIQUE,
    employee_id text NOT NULL REFERENCES hr_employee(id) ON DELETE RESTRICT,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    installment numeric(20,2) NOT NULL CHECK (installment > 0),
    start_period text NOT NULL,
    status text NOT NULL DEFAULT 'requested' CHECK (status IN ('requested', 'approved', 'rejected', 'cancelled')),
    cash_transaction_id text REFERENCES cash_transaction(id) ON DELETE RESTRICT,
    requested_by text NOT NULL,
    requested_at timestamptz NOT NULL DEFAULT now(),
    decided_by text,
    decided_at timestamptz
);

CREATE TABLE IF NOT EXISTS payroll_loan_repayment (
    id text PRIMARY KEY,
    loan_id text NOT NULL REFERENCES payroll_loan(id) ON DELETE RESTRICT,
    run_id text NOT NULL REFERENCES payroll_run(id) ON DELETE RESTRICT,
    employee_id text NOT NULL REFERENCES hr_employee(id) ON DELETE RESTRICT,
    amount numeric(20,2) NOT NULL CHECK (amount <> 0),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS payroll_exit (
    id text PRIMARY KEY,
    employee_id text NOT NULL UNIQUE REFERENCES hr_employee(id) ON DELETE RESTRICT,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    exit_type text NOT NULL CHECK (exit_type IN ('resign', 'phk', 'retire', 'contract_end')),
    exit_date date NOT NULL,
    reason text NOT NULL,
    handover_note text NOT NULL DEFAULT '',
    handover_done_by text,
    handover_done_at timestamptz,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS payroll_severance_accrual (
    id text PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    period text NOT NULL,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    journal_entry_id text NOT NULL,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (branch_id, period)
);

-- Baris payroll hanya berubah selama run masih draft/hitung; riwayat lain append-only.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION f7payroll_guard_line() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE s text;
BEGIN
    SELECT status INTO s FROM payroll_run WHERE id = CASE WHEN TG_OP = 'DELETE' THEN OLD.run_id ELSE NEW.run_id END;
    IF s NOT IN ('draft', 'calculated') THEN
        RAISE EXCEPTION 'payroll sudah disetujui' USING ERRCODE = '23514';
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION f7payroll_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '% bersifat append-only', TG_TABLE_NAME USING ERRCODE = '23514';
END $$;
-- +goose StatementEnd
DROP TRIGGER IF EXISTS payroll_line_guard ON payroll_line;
CREATE TRIGGER payroll_line_guard BEFORE INSERT OR UPDATE OR DELETE ON payroll_line FOR EACH ROW EXECUTE FUNCTION f7payroll_guard_line();
DROP TRIGGER IF EXISTS payroll_salary_append_only ON payroll_salary;
CREATE TRIGGER payroll_salary_append_only BEFORE UPDATE OR DELETE ON payroll_salary FOR EACH ROW EXECUTE FUNCTION f7payroll_append_only();
DROP TRIGGER IF EXISTS payroll_loan_repayment_append_only ON payroll_loan_repayment;
CREATE TRIGGER payroll_loan_repayment_append_only BEFORE UPDATE OR DELETE ON payroll_loan_repayment FOR EACH ROW EXECUTE FUNCTION f7payroll_append_only();

INSERT INTO payroll_config (id, code, effective_from, basis, params) VALUES
('pyc-ter-2024-01-01','ter',DATE '2024-01-01','PP 58/2023 Lampiran A-D (salinan jdih.kemenkeu.go.id/download/e47c3fc4-a912-4bf1-bcad-335fee3f71f8/2023pp058.pdf); tarif harian >Rp2,5 juta: PMK 168/2023 Ps. 12, 16','{"monthly":{"A":[{"upTo":"5400000","rate":"0"},{"upTo":"5650000","rate":"0.25"},{"upTo":"5950000","rate":"0.5"},{"upTo":"6300000","rate":"0.75"},{"upTo":"6750000","rate":"1"},{"upTo":"7500000","rate":"1.25"},{"upTo":"8550000","rate":"1.5"},{"upTo":"9650000","rate":"1.75"},{"upTo":"10050000","rate":"2"},{"upTo":"10350000","rate":"2.25"},{"upTo":"10700000","rate":"2.5"},{"upTo":"11050000","rate":"3"},{"upTo":"11600000","rate":"3.5"},{"upTo":"12500000","rate":"4"},{"upTo":"13750000","rate":"5"},{"upTo":"15100000","rate":"6"},{"upTo":"16950000","rate":"7"},{"upTo":"19750000","rate":"8"},{"upTo":"24150000","rate":"9"},{"upTo":"26450000","rate":"10"},{"upTo":"28000000","rate":"11"},{"upTo":"30050000","rate":"12"},{"upTo":"32400000","rate":"13"},{"upTo":"35400000","rate":"14"},{"upTo":"39100000","rate":"15"},{"upTo":"43850000","rate":"16"},{"upTo":"47800000","rate":"17"},{"upTo":"51400000","rate":"18"},{"upTo":"56300000","rate":"19"},{"upTo":"62200000","rate":"20"},{"upTo":"68600000","rate":"21"},{"upTo":"77500000","rate":"22"},{"upTo":"89000000","rate":"23"},{"upTo":"103000000","rate":"24"},{"upTo":"125000000","rate":"25"},{"upTo":"157000000","rate":"26"},{"upTo":"206000000","rate":"27"},{"upTo":"337000000","rate":"28"},{"upTo":"454000000","rate":"29"},{"upTo":"550000000","rate":"30"},{"upTo":"695000000","rate":"31"},{"upTo":"910000000","rate":"32"},{"upTo":"1400000000","rate":"33"},{"upTo":"","rate":"34"}],"B":[{"upTo":"6200000","rate":"0"},{"upTo":"6500000","rate":"0.25"},{"upTo":"6850000","rate":"0.5"},{"upTo":"7300000","rate":"0.75"},{"upTo":"9200000","rate":"1"},{"upTo":"10750000","rate":"1.5"},{"upTo":"11250000","rate":"2"},{"upTo":"11600000","rate":"2.5"},{"upTo":"12600000","rate":"3"},{"upTo":"13600000","rate":"4"},{"upTo":"14950000","rate":"5"},{"upTo":"16400000","rate":"6"},{"upTo":"18450000","rate":"7"},{"upTo":"21850000","rate":"8"},{"upTo":"26000000","rate":"9"},{"upTo":"27700000","rate":"10"},{"upTo":"29350000","rate":"11"},{"upTo":"31450000","rate":"12"},{"upTo":"33950000","rate":"13"},{"upTo":"37100000","rate":"14"},{"upTo":"41100000","rate":"15"},{"upTo":"45800000","rate":"16"},{"upTo":"49500000","rate":"17"},{"upTo":"53800000","rate":"18"},{"upTo":"58500000","rate":"19"},{"upTo":"64000000","rate":"20"},{"upTo":"71000000","rate":"21"},{"upTo":"80000000","rate":"22"},{"upTo":"93000000","rate":"23"},{"upTo":"109000000","rate":"24"},{"upTo":"129000000","rate":"25"},{"upTo":"163000000","rate":"26"},{"upTo":"211000000","rate":"27"},{"upTo":"374000000","rate":"28"},{"upTo":"459000000","rate":"29"},{"upTo":"555000000","rate":"30"},{"upTo":"704000000","rate":"31"},{"upTo":"957000000","rate":"32"},{"upTo":"1405000000","rate":"33"},{"upTo":"","rate":"34"}],"C":[{"upTo":"6600000","rate":"0"},{"upTo":"6950000","rate":"0.25"},{"upTo":"7350000","rate":"0.5"},{"upTo":"7800000","rate":"0.75"},{"upTo":"8850000","rate":"1"},{"upTo":"9800000","rate":"1.25"},{"upTo":"10950000","rate":"1.5"},{"upTo":"11200000","rate":"1.75"},{"upTo":"12050000","rate":"2"},{"upTo":"12950000","rate":"3"},{"upTo":"14150000","rate":"4"},{"upTo":"15550000","rate":"5"},{"upTo":"17050000","rate":"6"},{"upTo":"19500000","rate":"7"},{"upTo":"22700000","rate":"8"},{"upTo":"26600000","rate":"9"},{"upTo":"28100000","rate":"10"},{"upTo":"30100000","rate":"11"},{"upTo":"32600000","rate":"12"},{"upTo":"35400000","rate":"13"},{"upTo":"38900000","rate":"14"},{"upTo":"43000000","rate":"15"},{"upTo":"47400000","rate":"16"},{"upTo":"51200000","rate":"17"},{"upTo":"55800000","rate":"18"},{"upTo":"60400000","rate":"19"},{"upTo":"66700000","rate":"20"},{"upTo":"74500000","rate":"21"},{"upTo":"83200000","rate":"22"},{"upTo":"95600000","rate":"23"},{"upTo":"110000000","rate":"24"},{"upTo":"134000000","rate":"25"},{"upTo":"169000000","rate":"26"},{"upTo":"221000000","rate":"27"},{"upTo":"390000000","rate":"28"},{"upTo":"463000000","rate":"29"},{"upTo":"561000000","rate":"30"},{"upTo":"709000000","rate":"31"},{"upTo":"965000000","rate":"32"},{"upTo":"1419000000","rate":"33"},{"upTo":"","rate":"34"}]},"category":{"TK/0":"A","TK/1":"A","K/0":"A","TK/2":"B","TK/3":"B","K/1":"B","K/2":"B","K/3":"C"},"daily":[{"upTo":"450000","rate":"0"},{"upTo":"2500000","rate":"0.5"}],"dailyAboveBaseShare":"50"}'),
('pyc-pph21-2024-01-01','pph21',DATE '2024-01-01','UU 7/2021 Ps. 7 (PTKP) dan Ps. 17 (peraturan.bpk.go.id/Download/178620/UU%20Nomor%207%20Tahun%202021.pdf); PMK 168/2023 Ps. 8, 10, 15 (jdih.kemenkeu.go.id)','{"ptkpSelf":"54000000","ptkpMarried":"4500000","ptkpDependent":"4500000","maxDependents":3,"brackets":[{"upTo":"60000000","rate":"5"},{"upTo":"250000000","rate":"15"},{"upTo":"500000000","rate":"25"},{"upTo":"5000000000","rate":"30"},{"upTo":"","rate":"35"}],"occupationalRate":"5","occupationalMonthlyMax":"500000","occupationalAnnualMax":"6000000","taxableIncomeRounding":"1000","lastMonth":12}'),
('pyc-bpjs-2024-01-01','bpjs',DATE '2024-01-01','PRD 6.4: Perpres 64/2020 dan 59/2024, PP 44-46/2015, PP 6/2025. Plafon JP sebelum Maret 2026 tidak ada di PRD (kosong). JKK = total dibayar pemberi kerja termasuk rekomposisi JKP 0,14% (tafsiran, perlu konsultan)','{"health":{"employer":"4","employee":"1","cap":"12000000","floor":""},"jht":{"employer":"3.7","employee":"2"},"jp":{"employer":"2","employee":"1","cap":""},"jkk":{"very_low":"0.24","low":"0.54","medium":"0.89","high":"1.27","very_high":"1.74"},"jkm":"0.3"}'),
('pyc-bpjs-2026-03-01','bpjs',DATE '2026-03-01','PRD 6.4: idem; plafon JP Rp11.086.300 sejak Maret 2026 (akun resmi BPJSTK, PRD V-30)','{"health":{"employer":"4","employee":"1","cap":"12000000","floor":""},"jht":{"employer":"3.7","employee":"2"},"jp":{"employer":"2","employee":"1","cap":"11086300"},"jkk":{"very_low":"0.24","low":"0.54","medium":"0.89","high":"1.27","very_high":"1.74"},"jkm":"0.3"}'),
('pyc-thr-2024-01-01','thr',DATE '2024-01-01','PRD 6.4: Permenaker 6/2016','{"minMonths":1,"fullMonths":12,"payDaysBefore":7,"latePenaltyRate":"5"}'),
('pyc-severance-2026-10-28','severance',DATE '2026-10-28','PRD 6.4: UU 27/2026. Pengali per alasan PHK belum diekstrak (PRD V-28)','{"severance":[{"fromYears":0,"months":1},{"fromYears":1,"months":2},{"fromYears":2,"months":3},{"fromYears":3,"months":4},{"fromYears":4,"months":5},{"fromYears":5,"months":6},{"fromYears":6,"months":7},{"fromYears":7,"months":8},{"fromYears":8,"months":9}],"service":[{"fromYears":3,"months":2},{"fromYears":6,"months":3},{"fromYears":9,"months":4},{"fromYears":12,"months":5},{"fromYears":15,"months":6},{"fromYears":18,"months":7},{"fromYears":21,"months":8},{"fromYears":24,"months":10}],"reasonMultipliers":{}}')
ON CONFLICT (code, effective_from) DO NOTHING;

-- +goose Down
DROP TABLE IF EXISTS payroll_severance_accrual, payroll_exit, payroll_loan_repayment, payroll_loan, payroll_line,
    payroll_adjustment, payroll_run, payroll_thr_holiday, payroll_opening, payroll_profile, payroll_salary,
    payroll_component, payroll_branch_setting, payroll_config;
DROP FUNCTION IF EXISTS f7payroll_guard_line();
DROP FUNCTION IF EXISTS f7payroll_append_only();
