-- +goose Up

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

DROP TRIGGER IF EXISTS payroll_line_guard ON payroll_line;

CREATE TRIGGER payroll_line_guard BEFORE INSERT OR UPDATE OR DELETE ON payroll_line FOR EACH ROW EXECUTE FUNCTION f7payroll_guard_line();

DROP TRIGGER IF EXISTS payroll_loan_repayment_append_only ON payroll_loan_repayment;

CREATE TRIGGER payroll_loan_repayment_append_only BEFORE UPDATE OR DELETE ON payroll_loan_repayment FOR EACH ROW EXECUTE FUNCTION f7payroll_append_only();

-- +goose Down
SELECT 1;
