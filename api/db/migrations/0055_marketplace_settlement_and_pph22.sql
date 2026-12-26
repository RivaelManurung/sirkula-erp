-- +goose Up

CREATE TABLE IF NOT EXISTS marketplace_settlement (
    id text PRIMARY KEY,
    number text,
    branch_id text NOT NULL REFERENCES branch(id),
    platform text NOT NULL,
    period text NOT NULL CHECK (period ~ '^\d{4}-\d{2}$'),
    payout_date date NOT NULL,
    bank_account_id text NOT NULL REFERENCES bank_account(id),
    gross_amount numeric(20,2) NOT NULL CHECK (gross_amount >= 0),
    fee_amount numeric(20,2) NOT NULL DEFAULT 0 CHECK (fee_amount >= 0),
    shipping_amount numeric(20,2) NOT NULL DEFAULT 0 CHECK (shipping_amount >= 0),
    tax_amount numeric(20,2) NOT NULL DEFAULT 0 CHECK (tax_amount >= 0),
    pph22_amount numeric(20,2) NOT NULL DEFAULT 0 CHECK (pph22_amount >= 0),
    net_payout numeric(20,2) NOT NULL,
    content_hash text,
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'reconciled')),
    journal_id text REFERENCES journal_entry(id),
    notes text NOT NULL DEFAULT '',
    version integer NOT NULL DEFAULT 1,
    created_by text NOT NULL DEFAULT 'system',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS marketplace_settlement_line (
    id text PRIMARY KEY,
    settlement_id text NOT NULL REFERENCES marketplace_settlement(id) ON DELETE CASCADE,
    order_ref text NOT NULL,
    order_date date,
    gross_amount numeric(20,2) NOT NULL DEFAULT 0,
    fee_amount numeric(20,2) NOT NULL DEFAULT 0,
    shipping_amount numeric(20,2) NOT NULL DEFAULT 0,
    tax_amount numeric(20,2) NOT NULL DEFAULT 0,
    pph22_amount numeric(20,2) NOT NULL DEFAULT 0,
    net_amount numeric(20,2) NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS pph22_withholding_record (
    id text PRIMARY KEY,
    settlement_id text NOT NULL REFERENCES marketplace_settlement(id),
    branch_id text NOT NULL REFERENCES branch(id),
    platform text NOT NULL,
    period text NOT NULL CHECK (period ~ '^\d{4}-\d{2}$'),
    base_amount numeric(20,2) NOT NULL,
    rate_percent numeric(10,4) NOT NULL,
    tax_amount numeric(20,2) NOT NULL,
    verified boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (settlement_id)
);

-- SAL-20: pelanggan marketplace (subledger piutang) dan dasar pungutan PPh 22 (TAX-12).
ALTER TABLE marketplace_settlement ADD COLUMN IF NOT EXISTS customer_id text REFERENCES party(id) ON DELETE RESTRICT;

ALTER TABLE marketplace_settlement ADD COLUMN IF NOT EXISTS pph22_base_amount numeric(20,2) NOT NULL DEFAULT 0 CHECK (pph22_base_amount >= 0);

CREATE UNIQUE INDEX IF NOT EXISTS marketplace_settlement_content_uidx ON marketplace_settlement (content_hash) WHERE content_hash IS NOT NULL;

-- +goose StatementBegin
-- Faktur yang sudah dilunasi settlement tidak boleh dibatalkan (piutang akan negatif).
CREATE OR REPLACE FUNCTION f6ops_guard_settled_invoice() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.status = 'cancelled' AND OLD.status <> 'cancelled' AND EXISTS (
        SELECT 1 FROM open_item_entry
        WHERE source_type = 'marketplace_settlement' AND target_type = 'sales_invoice' AND target_id = NEW.id
    ) THEN
        RAISE EXCEPTION 'faktur sudah dilunasi settlement marketplace' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd

DROP TRIGGER IF EXISTS f6ops_guard_settled_invoice_trg ON sales_invoice;

CREATE TRIGGER f6ops_guard_settled_invoice_trg BEFORE UPDATE OF status ON sales_invoice
    FOR EACH ROW EXECUTE FUNCTION f6ops_guard_settled_invoice();

-- +goose Down
SELECT 1;
