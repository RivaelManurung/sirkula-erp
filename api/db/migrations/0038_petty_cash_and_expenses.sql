-- +goose Up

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

-- +goose Down
SELECT 1;
