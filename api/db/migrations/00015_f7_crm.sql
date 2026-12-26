-- +goose Up
-- F7 CRM: CRM-01..05, CRM-07, CRM-08.
CREATE TABLE IF NOT EXISTS crm_stage (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    sort_order integer NOT NULL DEFAULT 0,
    probability numeric(5,2) NOT NULL DEFAULT 0 CHECK (probability >= 0 AND probability <= 100),
    kind text NOT NULL DEFAULT 'open' CHECK (kind IN ('open', 'won', 'lost')),
    active boolean NOT NULL DEFAULT true,
    version integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Tahap awal; nama, urutan, dan probabilitas bisa diubah pengguna.
INSERT INTO crm_stage (id, code, name, sort_order, probability, kind) VALUES
    ('crmstg-prospect', 'prospect', 'Prospek', 10, 10, 'open'),
    ('crmstg-qualified', 'qualified', 'Kualifikasi', 20, 25, 'open'),
    ('crmstg-quotation', 'quotation', 'Penawaran', 30, 50, 'open'),
    ('crmstg-negotiation', 'negotiation', 'Negosiasi', 40, 75, 'open'),
    ('crmstg-won', 'won', 'Menang', 90, 100, 'won'),
    ('crmstg-lost', 'lost', 'Kalah', 100, 0, 'lost')
ON CONFLICT DO NOTHING;

CREATE TABLE IF NOT EXISTS crm_lead (
    id text PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    name text NOT NULL,
    company_name text NOT NULL DEFAULT '',
    phone text NOT NULL DEFAULT '',
    email text NOT NULL DEFAULT '',
    npwp text NOT NULL DEFAULT '',
    name_key text NOT NULL,
    phone_key text NOT NULL DEFAULT '',
    email_key text NOT NULL DEFAULT '',
    npwp_key text NOT NULL DEFAULT '',
    source text NOT NULL DEFAULT '',
    owner_id text NOT NULL REFERENCES app_user(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'contacted', 'qualified', 'disqualified', 'converted')),
    disqualify_reason text NOT NULL DEFAULT '',
    notes text NOT NULL DEFAULT '',
    party_id text REFERENCES party(id) ON DELETE RESTRICT,
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS crm_lead_branch_idx ON crm_lead(branch_id, status);

CREATE TABLE IF NOT EXISTS crm_opportunity (
    id text PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    title text NOT NULL,
    lead_id text REFERENCES crm_lead(id) ON DELETE RESTRICT,
    party_id text REFERENCES party(id) ON DELETE RESTRICT,
    stage_id text NOT NULL REFERENCES crm_stage(id) ON DELETE RESTRICT,
    value numeric(20,2) NOT NULL DEFAULT 0 CHECK (value >= 0),
    probability numeric(5,2) NOT NULL DEFAULT 0 CHECK (probability >= 0 AND probability <= 100),
    expected_close_date date,
    owner_id text NOT NULL REFERENCES app_user(id) ON DELETE RESTRICT,
    loss_reason text NOT NULL DEFAULT '',
    closed_at timestamptz,
    quotation_id text REFERENCES quotation(id) ON DELETE SET NULL,
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT crm_opp_subject_chk CHECK (lead_id IS NOT NULL OR party_id IS NOT NULL)
);
CREATE INDEX IF NOT EXISTS crm_opportunity_branch_idx ON crm_opportunity(branch_id, stage_id);

CREATE TABLE IF NOT EXISTS crm_activity (
    id text PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    type text NOT NULL CHECK (type IN ('call', 'visit', 'task', 'message')),
    subject text NOT NULL,
    notes text NOT NULL DEFAULT '',
    due_date date,
    remind_date date,
    done_at timestamptz,
    lead_id text REFERENCES crm_lead(id) ON DELETE RESTRICT,
    opportunity_id text REFERENCES crm_opportunity(id) ON DELETE RESTRICT,
    party_id text REFERENCES party(id) ON DELETE RESTRICT,
    owner_id text NOT NULL REFERENCES app_user(id) ON DELETE RESTRICT,
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS crm_activity_branch_idx ON crm_activity(branch_id, due_date);

CREATE TABLE IF NOT EXISTS crm_sales_target (
    id text PRIMARY KEY,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    user_id text NOT NULL REFERENCES app_user(id) ON DELETE RESTRICT,
    period_start date NOT NULL,
    period_end date NOT NULL,
    target_amount numeric(20,2) NOT NULL CHECK (target_amount >= 0),
    commission_percent numeric(7,4) NOT NULL CHECK (commission_percent >= 0 AND commission_percent <= 100),
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT crm_target_period_chk CHECK (period_end >= period_start)
);
CREATE INDEX IF NOT EXISTS crm_sales_target_user_idx ON crm_sales_target(user_id, branch_id);

-- +goose Down
DROP TABLE IF EXISTS crm_sales_target;
DROP TABLE IF EXISTS crm_activity;
DROP TABLE IF EXISTS crm_opportunity;
DROP TABLE IF EXISTS crm_lead;
DROP TABLE IF EXISTS crm_stage;
