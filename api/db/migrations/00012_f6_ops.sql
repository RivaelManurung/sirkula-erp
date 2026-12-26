-- +goose Up
-- SAL-20: pelanggan marketplace (subledger piutang) dan dasar pungutan PPh 22 (TAX-12).
ALTER TABLE marketplace_settlement ADD COLUMN IF NOT EXISTS customer_id text REFERENCES party(id) ON DELETE RESTRICT;
ALTER TABLE marketplace_settlement ADD COLUMN IF NOT EXISTS pph22_base_amount numeric(20,2) NOT NULL DEFAULT 0 CHECK (pph22_base_amount >= 0);
CREATE UNIQUE INDEX IF NOT EXISTS marketplace_settlement_content_uidx ON marketplace_settlement (content_hash) WHERE content_hash IS NOT NULL;

-- Faktur yang sudah dilunasi settlement tidak boleh dibatalkan (piutang akan negatif).
-- +goose StatementBegin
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
DROP TRIGGER IF EXISTS f6ops_guard_settled_invoice_trg ON sales_invoice;
DROP FUNCTION IF EXISTS f6ops_guard_settled_invoice();
DROP INDEX IF EXISTS marketplace_settlement_content_uidx;
ALTER TABLE marketplace_settlement DROP COLUMN IF EXISTS pph22_base_amount;
ALTER TABLE marketplace_settlement DROP COLUMN IF EXISTS customer_id;
