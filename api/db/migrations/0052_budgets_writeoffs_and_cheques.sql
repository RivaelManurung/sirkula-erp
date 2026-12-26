-- +goose Up

CREATE TABLE IF NOT EXISTS budget (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    fiscal_year_id text NOT NULL REFERENCES fiscal_year(id),
    branch_id text REFERENCES branch(id),
    account_id text NOT NULL REFERENCES account(id),
    department_id text REFERENCES dimension(id),
    project_id text REFERENCES dimension(id),
    control_mode text NOT NULL DEFAULT 'warn' CHECK (control_mode IN ('warn', 'block')),
    annual_amount numeric(20,2) NOT NULL CHECK (annual_amount >= 0),
    monthly_amounts jsonb NOT NULL DEFAULT '{}'::jsonb,
    notes text NOT NULL DEFAULT '',
    active boolean NOT NULL DEFAULT true,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS bad_debt_writeoff (
    id text PRIMARY KEY,
    number text,
    branch_id text NOT NULL REFERENCES branch(id),
    customer_id text NOT NULL REFERENCES party(id),
    sales_invoice_id text NOT NULL,
    posting_date date NOT NULL,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    expense_account_id text NOT NULL REFERENCES account(id),
    reason text NOT NULL,
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'approved', 'posted', 'cancelled')),
    approved_by text,
    approved_at timestamptz,
    journal_id text REFERENCES journal_entry(id),
    cancel_reason text,
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS post_dated_cheque (
    id text PRIMARY KEY,
    number text NOT NULL,
    branch_id text NOT NULL REFERENCES branch(id),
    direction text NOT NULL CHECK (direction IN ('incoming', 'outgoing')),
    party_id text NOT NULL REFERENCES party(id),
    bank_account_id text REFERENCES bank_account(id),
    bank_name text NOT NULL DEFAULT '',
    cheque_date date NOT NULL,
    due_date date NOT NULL,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    status text NOT NULL DEFAULT 'received' CHECK (status IN ('received', 'deposited', 'cleared', 'bounced')),
    deposited_at date,
    cleared_at date,
    bounced_at date,
    bounce_reason text,
    journal_id text REFERENCES journal_entry(id),
    notes text NOT NULL DEFAULT '',
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
SELECT 1;
