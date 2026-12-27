-- +goose Up

-- =============================================================================
-- Putaran 5: PO-31, PO-34, PO-35, PO-36, PO-37, PO-38 (V-33)
-- =============================================================================

-- PO-31: tautan ke penawaran pemasok (RFQ quote)
ALTER TABLE purchase_order
    ADD COLUMN IF NOT EXISTS source_rfq_quote_id text REFERENCES rfq_quote(id) ON DELETE SET NULL;

ALTER TABLE purchase_order_line
    ADD COLUMN IF NOT EXISTS source_quote_line_id text REFERENCES rfq_quote_line(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS purchase_order_source_quote_idx ON purchase_order(source_rfq_quote_id)
    WHERE source_rfq_quote_id IS NOT NULL;

-- PO-34: snapshot alamat dan kontak pemasok, alamat kirim dan tagih
ALTER TABLE purchase_order
    ADD COLUMN IF NOT EXISTS vendor_address_id text,
    ADD COLUMN IF NOT EXISTS vendor_address_snapshot text,
    ADD COLUMN IF NOT EXISTS vendor_contact_id text,
    ADD COLUMN IF NOT EXISTS vendor_contact_snapshot text,
    ADD COLUMN IF NOT EXISTS shipping_address_id text,
    ADD COLUMN IF NOT EXISTS shipping_address_snapshot text,
    ADD COLUMN IF NOT EXISTS billing_address_id text,
    ADD COLUMN IF NOT EXISTS billing_address_snapshot text;

-- PO-35: jadwal bayar dari termin
CREATE TABLE IF NOT EXISTS purchase_order_payment_schedule (
    id text PRIMARY KEY,
    po_id text NOT NULL REFERENCES purchase_order(id) ON DELETE CASCADE,
    line_no integer NOT NULL,
    due_date date NOT NULL,
    portion_percent numeric(7,4) NOT NULL CHECK (portion_percent > 0 AND portion_percent <= 100),
    amount numeric(20,2) NOT NULL CHECK (amount >= 0),
    description text,
    UNIQUE (po_id, line_no)
);

CREATE INDEX IF NOT EXISTS po_payment_schedule_po_idx ON purchase_order_payment_schedule(po_id);

-- PO-36: tahan dan lepas PO dengan alasan
ALTER TABLE purchase_order
    ADD COLUMN IF NOT EXISTS on_hold boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS hold_reason text,
    ADD COLUMN IF NOT EXISTS held_by text,
    ADD COLUMN IF NOT EXISTS held_at timestamptz,
    ADD COLUMN IF NOT EXISTS released_by text,
    ADD COLUMN IF NOT EXISTS released_at timestamptz,
    ADD COLUMN IF NOT EXISTS release_reason text;

-- PO-37: diskon total (header) dan pembulatan, alokasi ke baris
ALTER TABLE purchase_order
    ADD COLUMN IF NOT EXISTS header_discount_percent numeric(7,4) NOT NULL DEFAULT 0.0000
        CHECK (header_discount_percent >= 0 AND header_discount_percent <= 100),
    ADD COLUMN IF NOT EXISTS header_discount_amount numeric(20,2) NOT NULL DEFAULT 0.00
        CHECK (header_discount_amount >= 0),
    ADD COLUMN IF NOT EXISTS rounding_adjustment numeric(20,2) NOT NULL DEFAULT 0.00;

ALTER TABLE purchase_order_line
    ADD COLUMN IF NOT EXISTS allocated_header_discount numeric(20,2) NOT NULL DEFAULT 0.00
        CHECK (allocated_header_discount >= 0);

-- PO-38 / V-33: konfigurasi perlakuan kurs PPN valas (belum diverifikasi akuntan)
INSERT INTO system_setting (key, value, description)
VALUES (
    'fx_vat_rate_basis',
    '{"mode":"transaction_rate","verified":false,"note":"Perlakuan kurs untuk PPN valas belum diverifikasi akuntan (PRD V-33)."}'::jsonb,
    'Dasar kurs PPN untuk transaksi mata uang asing (PRD V-33)'
)
ON CONFLICT (key) DO NOTHING;

-- +goose Down
SELECT 1;
