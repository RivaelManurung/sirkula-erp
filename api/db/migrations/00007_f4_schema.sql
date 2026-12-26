-- +goose Up
-- +goose StatementBegin

-- =========================================================================
-- F4 — Siap Dipakai: Kas Kecil, Rekonsiliasi Bank, Batch Pembayaran,
-- Tutup Buku, Pajak/Coretax, Approval Berjenjang, Notifikasi, Tugas,
-- Stok Minimum, Komentar & Tampilan Tersimpan.
-- =========================================================================

-- 1. Kas kecil & beban / reimbursement (FIN-09)
CREATE TABLE IF NOT EXISTS petty_cash_fund (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    bank_account_id text NOT NULL REFERENCES bank_account(id) ON DELETE RESTRICT,
    imprest_amount numeric(20,2) NOT NULL DEFAULT 0.00 CHECK (imprest_amount >= 0),
    custodian_id text REFERENCES app_user(id) ON DELETE SET NULL,
    active boolean NOT NULL DEFAULT true,
    created_by text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS petty_cash_fund_branch_idx ON petty_cash_fund(branch_id);

CREATE TABLE IF NOT EXISTS expense_claim (
    id text PRIMARY KEY,
    number text UNIQUE,
    kind text NOT NULL,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    fund_id text REFERENCES petty_cash_fund(id) ON DELETE RESTRICT,
    bank_account_id text REFERENCES bank_account(id) ON DELETE RESTRICT,
    claimant_id text REFERENCES app_user(id) ON DELETE SET NULL,
    doc_date date NOT NULL,
    posting_date date NOT NULL,
    total_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    tax_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    grand_total numeric(20,2) NOT NULL DEFAULT 0.00,
    book_balance numeric(20,2),
    counted_amount numeric(20,2),
    variance_amount numeric(20,2),
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE SET NULL,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    notes text,
    cancel_reason text,
    created_by text NOT NULL,
    posted_by text,
    posted_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT expense_claim_kind_chk CHECK (kind IN ('expense', 'petty_cash_replenishment', 'petty_cash_count', 'reimbursement')),
    CONSTRAINT expense_claim_status_chk CHECK (status IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled'))
);
CREATE INDEX IF NOT EXISTS expense_claim_branch_idx ON expense_claim(branch_id, posting_date);

CREATE TABLE IF NOT EXISTS expense_claim_line (
    id text PRIMARY KEY,
    claim_id text NOT NULL REFERENCES expense_claim(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    expense_account_id text NOT NULL REFERENCES account(id) ON DELETE RESTRICT,
    description text NOT NULL,
    amount numeric(20,2) NOT NULL CHECK (amount >= 0),
    tax_code_id text REFERENCES tax_code(id) ON DELETE RESTRICT,
    tax_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    department_id text REFERENCES dimension(id) ON DELETE RESTRICT,
    project_id text REFERENCES dimension(id) ON DELETE RESTRICT,
    UNIQUE (claim_id, line_no)
);

-- 2. Rekonsiliasi bank (FIN-10)
CREATE TABLE IF NOT EXISTS bank_statement (
    id text PRIMARY KEY,
    bank_account_id text NOT NULL REFERENCES bank_account(id) ON DELETE RESTRICT,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    period_start date NOT NULL,
    period_end date NOT NULL,
    opening_balance numeric(20,2) NOT NULL DEFAULT 0.00,
    closing_balance numeric(20,2) NOT NULL DEFAULT 0.00,
    file_name text,
    content_hash text NOT NULL UNIQUE,
    status text NOT NULL DEFAULT 'draft',
    finalized_by text,
    finalized_at timestamptz,
    finalize_reason text,
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT bank_statement_status_chk CHECK (status IN ('draft', 'reconciling', 'finalized'))
);
CREATE INDEX IF NOT EXISTS bank_statement_acct_idx ON bank_statement(bank_account_id, period_end);

CREATE TABLE IF NOT EXISTS bank_statement_line (
    id text PRIMARY KEY,
    statement_id text NOT NULL REFERENCES bank_statement(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    tx_date date NOT NULL,
    description text NOT NULL DEFAULT '',
    reference text,
    debit numeric(20,2) NOT NULL DEFAULT 0.00 CHECK (debit >= 0),
    credit numeric(20,2) NOT NULL DEFAULT 0.00 CHECK (credit >= 0),
    signed_amount numeric(20,2) NOT NULL,
    running_balance numeric(20,2),
    line_hash text NOT NULL,
    matched_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    match_status text NOT NULL DEFAULT 'unmatched',
    UNIQUE (statement_id, line_no),
    CONSTRAINT bank_statement_line_status_chk CHECK (match_status IN ('unmatched', 'partial', 'matched'))
);
CREATE INDEX IF NOT EXISTS bank_statement_line_stmt_idx ON bank_statement_line(statement_id);

CREATE TABLE IF NOT EXISTS bank_reconciliation_match (
    id text PRIMARY KEY,
    statement_id text NOT NULL REFERENCES bank_statement(id) ON DELETE CASCADE,
    statement_line_id text NOT NULL REFERENCES bank_statement_line(id) ON DELETE CASCADE,
    journal_line_id text NOT NULL REFERENCES journal_line(id) ON DELETE RESTRICT,
    matched_amount numeric(20,2) NOT NULL CHECK (matched_amount > 0),
    matched_by text NOT NULL,
    matched_at timestamptz NOT NULL DEFAULT now(),
    unmatched_by text,
    unmatched_at timestamptz,
    unmatch_reason text,
    active boolean NOT NULL DEFAULT true
);
CREATE INDEX IF NOT EXISTS bank_rec_match_stmt_idx ON bank_reconciliation_match(statement_line_id) WHERE active = true;
CREATE INDEX IF NOT EXISTS bank_rec_match_jl_idx ON bank_reconciliation_match(journal_line_id) WHERE active = true;

-- 3. Batch pembayaran pemasok (FIN-26)
CREATE TABLE IF NOT EXISTS payment_batch (
    id text PRIMARY KEY,
    number text UNIQUE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    bank_account_id text NOT NULL REFERENCES bank_account(id) ON DELETE RESTRICT,
    payment_date date NOT NULL,
    total_amount numeric(20,2) NOT NULL DEFAULT 0.00,
    status text NOT NULL DEFAULT 'draft',
    version integer NOT NULL DEFAULT 1,
    notes text,
    reject_reason text,
    cancel_reason text,
    created_by text NOT NULL,
    approved_by text,
    approved_at timestamptz,
    generated_by text,
    generated_at timestamptz,
    cancelled_by text,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT payment_batch_status_chk CHECK (status IN ('draft', 'pending_approval', 'approved', 'generated', 'cancelled'))
);

CREATE TABLE IF NOT EXISTS payment_batch_item (
    id text PRIMARY KEY,
    batch_id text NOT NULL REFERENCES payment_batch(id) ON DELETE CASCADE,
    bill_id text NOT NULL REFERENCES vendor_bill(id) ON DELETE RESTRICT,
    vendor_id text NOT NULL REFERENCES party(id) ON DELETE RESTRICT,
    amount numeric(20,2) NOT NULL CHECK (amount > 0),
    generated_payment_id text REFERENCES payment(id) ON DELETE SET NULL,
    UNIQUE (batch_id, bill_id)
);

-- 4. Tutup tahun buku (FIN-13)
CREATE TABLE IF NOT EXISTS fiscal_year_closing (
    id text PRIMARY KEY,
    fiscal_year_id text NOT NULL REFERENCES fiscal_year(id) ON DELETE RESTRICT,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    closing_date date NOT NULL,
    net_income numeric(20,2) NOT NULL DEFAULT 0.00,
    journal_entry_id text REFERENCES journal_entry(id) ON DELETE SET NULL,
    reversal_journal_entry_id text REFERENCES journal_entry(id) ON DELETE SET NULL,
    status text NOT NULL DEFAULT 'closed',
    closed_by text NOT NULL,
    closed_at timestamptz NOT NULL DEFAULT now(),
    reopened_by text,
    reopened_at timestamptz,
    reopen_reason text,
    CONSTRAINT fiscal_year_closing_status_chk CHECK (status IN ('closed', 'reopened'))
);
CREATE UNIQUE INDEX IF NOT EXISTS fiscal_year_closing_active_uq ON fiscal_year_closing(fiscal_year_id, branch_id) WHERE status = 'closed';

-- 5. Pajak: e-Faktur, Kunci Masa PPN, Pencocokan Masukan & Hari Libur (TAX-05–TAX-10, TAX-13)
ALTER TABLE sales_invoice
    ADD COLUMN IF NOT EXISTS efaktur_status text NOT NULL DEFAULT 'belum',
    ADD COLUMN IF NOT EXISTS efaktur_number text,
    ADD COLUMN IF NOT EXISTS tax_transaction_code text DEFAULT '04',
    ADD COLUMN IF NOT EXISTS efaktur_exported_at timestamptz,
    ADD COLUMN IF NOT EXISTS efaktur_approved_at timestamptz,
    ADD COLUMN IF NOT EXISTS efaktur_replacement_of text,
    ADD COLUMN IF NOT EXISTS efaktur_reason text,
    ADD COLUMN IF NOT EXISTS stamp_duty_required boolean NOT NULL DEFAULT false;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'sales_invoice_efaktur_status_chk'
    ) THEN
        ALTER TABLE sales_invoice
            ADD CONSTRAINT sales_invoice_efaktur_status_chk
            CHECK (efaktur_status IN ('belum', 'diekspor', 'disetujui_djp', 'pengganti', 'batal'));
    END IF;
END $$;

CREATE TABLE IF NOT EXISTS ppn_tax_period (
    period text PRIMARY KEY, -- YYYY-MM
    status text NOT NULL DEFAULT 'open',
    output_vat numeric(20,2) NOT NULL DEFAULT 0.00,
    input_vat numeric(20,2) NOT NULL DEFAULT 0.00,
    net_vat numeric(20,2) NOT NULL DEFAULT 0.00,
    notes text,
    locked_by text,
    locked_at timestamptz,
    reopened_by text,
    reopened_at timestamptz,
    reopen_reason text,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ppn_tax_period_status_chk CHECK (status IN ('open', 'locked'))
);

CREATE TABLE IF NOT EXISTS input_vat_match (
    id text PRIMARY KEY,
    period text NOT NULL,
    vendor_bill_id text REFERENCES vendor_bill(id) ON DELETE SET NULL,
    vendor_npwp text,
    invoice_number text NOT NULL,
    invoice_date date,
    erp_dpp numeric(20,2) NOT NULL DEFAULT 0.00,
    erp_vat numeric(20,2) NOT NULL DEFAULT 0.00,
    coretax_dpp numeric(20,2) NOT NULL DEFAULT 0.00,
    coretax_vat numeric(20,2) NOT NULL DEFAULT 0.00,
    match_status text NOT NULL,
    notes text,
    updated_by text,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT input_vat_match_status_chk CHECK (match_status IN ('cocok', 'beda', 'hanya_erp', 'hanya_coretax'))
);
CREATE INDEX IF NOT EXISTS input_vat_match_period_idx ON input_vat_match(period, match_status);

CREATE TABLE IF NOT EXISTS tax_holiday (
    id text PRIMARY KEY,
    holiday_date date NOT NULL UNIQUE,
    name text NOT NULL,
    created_by text,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- 6. Approval berjenjang & pemicu kondisi (APR-03, APR-04)
ALTER TABLE approval_rule
    ADD COLUMN IF NOT EXISTS level integer NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS trigger_kind text NOT NULL DEFAULT 'amount',
    ADD COLUMN IF NOT EXISTS threshold_value numeric(20,4);

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint WHERE conname = 'approval_rule_trigger_kind_chk'
    ) THEN
        ALTER TABLE approval_rule
            ADD CONSTRAINT approval_rule_trigger_kind_chk
            CHECK (trigger_kind IN ('amount', 'discount_percent', 'credit_limit', 'match_variance', 'stock_count_variance', 'manual'));
    END IF;
END $$;

ALTER TABLE approval_request
    ADD COLUMN IF NOT EXISTS current_level integer NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS max_level integer NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS trigger_kind text NOT NULL DEFAULT 'amount';

CREATE TABLE IF NOT EXISTS approval_step (
    id text PRIMARY KEY,
    request_id text NOT NULL REFERENCES approval_request(id) ON DELETE CASCADE,
    level integer NOT NULL,
    rule_id text REFERENCES approval_rule(id) ON DELETE SET NULL,
    role_id text NOT NULL REFERENCES role(id) ON DELETE RESTRICT,
    status text NOT NULL DEFAULT 'menunggu',
    decided_by text,
    decided_at timestamptz,
    reason text,
    UNIQUE (request_id, level),
    CONSTRAINT approval_step_status_chk CHECK (status IN ('menunggu', 'disetujui', 'ditolak', 'dikembalikan'))
);

-- 7. Notifikasi in-app (ADM-14)
CREATE TABLE IF NOT EXISTS app_notification (
    id text PRIMARY KEY,
    user_id text NOT NULL REFERENCES app_user(id) ON DELETE CASCADE,
    branch_id text REFERENCES branch(id) ON DELETE SET NULL,
    kind text NOT NULL,
    title text NOT NULL,
    body text NOT NULL DEFAULT '',
    entity text,
    entity_id text,
    dedup_key text,
    read_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS app_notification_user_idx ON app_notification(user_id, read_at, created_at DESC);
CREATE UNIQUE INDEX IF NOT EXISTS app_notification_dedup_uq ON app_notification(user_id, dedup_key) WHERE dedup_key IS NOT NULL;

-- 8. Penugasan dokumen (ADM-28)
CREATE TABLE IF NOT EXISTS doc_assignment (
    id text PRIMARY KEY,
    entity text NOT NULL,
    entity_id text NOT NULL,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    assignee_id text NOT NULL REFERENCES app_user(id) ON DELETE RESTRICT,
    assigned_by text NOT NULL REFERENCES app_user(id) ON DELETE RESTRICT,
    due_date date,
    status text NOT NULL DEFAULT 'open',
    notes text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT doc_assignment_status_chk CHECK (status IN ('open', 'in_progress', 'done', 'cancelled'))
);
CREATE INDEX IF NOT EXISTS doc_assignment_assignee_idx ON doc_assignment(assignee_id, status);
CREATE INDEX IF NOT EXISTS doc_assignment_entity_idx ON doc_assignment(entity, entity_id);

-- 9. Stok minimum (INV-08)
ALTER TABLE item
    ADD COLUMN IF NOT EXISTS min_stock_qty numeric(20,6) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS reorder_qty numeric(20,6) NOT NULL DEFAULT 0;

-- 10. Komentar dokumen (DOC-04)
CREATE TABLE IF NOT EXISTS doc_comment (
    id text PRIMARY KEY,
    entity text NOT NULL,
    entity_id text NOT NULL,
    branch_id text REFERENCES branch(id) ON DELETE SET NULL,
    author_id text NOT NULL REFERENCES app_user(id) ON DELETE RESTRICT,
    body text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS doc_comment_entity_idx ON doc_comment(entity, entity_id, created_at);

-- 11. Tampilan tersimpan (RPT-06)
CREATE TABLE IF NOT EXISTS saved_view (
    id text PRIMARY KEY,
    entity text NOT NULL,
    name text NOT NULL,
    owner_id text NOT NULL REFERENCES app_user(id) ON DELETE CASCADE,
    filters jsonb NOT NULL DEFAULT '{}'::jsonb,
    columns jsonb NOT NULL DEFAULT '[]'::jsonb,
    sort_by text,
    sort_dir text NOT NULL DEFAULT 'asc',
    is_shared boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT saved_view_sort_dir_chk CHECK (sort_dir IN ('asc', 'desc'))
);
CREATE INDEX IF NOT EXISTS saved_view_entity_idx ON saved_view(entity, owner_id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS saved_view;
DROP TABLE IF EXISTS doc_comment;
DROP TABLE IF EXISTS doc_assignment;
DROP TABLE IF EXISTS app_notification;
DROP TABLE IF EXISTS approval_step;
DROP TABLE IF EXISTS tax_holiday;
DROP TABLE IF EXISTS input_vat_match;
DROP TABLE IF EXISTS ppn_tax_period;
DROP TABLE IF EXISTS fiscal_year_closing;
DROP TABLE IF EXISTS payment_batch_item;
DROP TABLE IF EXISTS payment_batch;
DROP TABLE IF EXISTS bank_reconciliation_match;
DROP TABLE IF EXISTS bank_statement_line;
DROP TABLE IF EXISTS bank_statement;
DROP TABLE IF EXISTS expense_claim_line;
DROP TABLE IF EXISTS expense_claim;
DROP TABLE IF EXISTS petty_cash_fund;
-- +goose StatementEnd
