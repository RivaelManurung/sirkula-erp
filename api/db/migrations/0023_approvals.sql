-- +goose Up

-- =========================================================================
-- F2 — Pembelian dan Pembayaran Keluar (APR, PUR, FIN, INV-23, DOC, TAX-03)
-- =========================================================================

-- 1. Approval (APR-01, APR-02, APR-08, BR-13)
CREATE TABLE IF NOT EXISTS approval_rule (
    id text PRIMARY KEY,
    doc_type text NOT NULL,
    branch_id text REFERENCES branch(id) ON DELETE RESTRICT,
    min_amount numeric(20,2) NOT NULL DEFAULT 0.00 CHECK (min_amount >= 0),
    role_id text NOT NULL REFERENCES role(id) ON DELETE RESTRICT,
    active boolean NOT NULL DEFAULT true,
    created_by text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS approval_rule_lookup_idx ON approval_rule(doc_type, branch_id, min_amount);

CREATE TABLE IF NOT EXISTS approval_request (
    id text PRIMARY KEY,
    doc_type text NOT NULL,
    doc_id text NOT NULL,
    doc_number text,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    amount numeric(20,2) NOT NULL DEFAULT 0.00,
    rule_id text REFERENCES approval_rule(id) ON DELETE SET NULL,
    required_role_id text NOT NULL REFERENCES role(id) ON DELETE RESTRICT,
    on_approve_status text NOT NULL DEFAULT 'approved',
    status text NOT NULL DEFAULT 'menunggu',
    requested_by text NOT NULL,
    requested_at timestamptz NOT NULL DEFAULT now(),
    decided_by text,
    decided_at timestamptz,
    reason text,
    snapshot jsonb NOT NULL DEFAULT '{}'::jsonb,
    payload jsonb NOT NULL DEFAULT '{}'::jsonb,
    version integer NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT approval_request_status_chk CHECK (status IN ('menunggu', 'disetujui', 'ditolak', 'dikembalikan', 'kedaluwarsa'))
);

CREATE INDEX IF NOT EXISTS approval_request_doc_idx ON approval_request(doc_type, doc_id);

CREATE UNIQUE INDEX IF NOT EXISTS approval_request_pending_uq ON approval_request(doc_type, doc_id) WHERE status = 'menunggu';

-- 6. Approval berjenjang & pemicu kondisi (APR-03, APR-04)
ALTER TABLE approval_rule
    ADD COLUMN IF NOT EXISTS level integer NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS trigger_kind text NOT NULL DEFAULT 'amount',
    ADD COLUMN IF NOT EXISTS threshold_value numeric(20,4);

-- +goose StatementBegin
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
-- +goose StatementEnd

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

-- +goose Down
SELECT 1;
