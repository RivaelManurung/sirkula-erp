-- +goose Up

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

-- +goose Down
SELECT 1;
