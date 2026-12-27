-- +goose Up

-- =============================================================================
-- Putaran 2: impor/ekspor (mode create/update, format csv/xlsx) & sisa temuan audit
-- =============================================================================

-- B. Impor data: mode, format file, kolom yang terbaca, ringkasan commit
ALTER TABLE import_batch
    ADD COLUMN IF NOT EXISTS mode text NOT NULL DEFAULT 'create',
    ADD COLUMN IF NOT EXISTS file_format text NOT NULL DEFAULT 'csv',
    ADD COLUMN IF NOT EXISTS columns jsonb NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN IF NOT EXISTS committed_summary jsonb NOT NULL DEFAULT '{}'::jsonb;

ALTER TABLE import_batch DROP CONSTRAINT IF EXISTS import_batch_mode_chk;
ALTER TABLE import_batch ADD CONSTRAINT import_batch_mode_chk CHECK (mode IN ('create', 'update'));

-- Izinkan impor ulang berkas yang sama jika mode berbeda (mis. create vs update)
DROP INDEX IF EXISTS idx_import_batch_committed_hash;
CREATE UNIQUE INDEX IF NOT EXISTS idx_import_batch_committed_hash
    ON import_batch (kind, mode, file_sha256)
    WHERE status = 'committed';

-- C-04: idempotensi saat membuat draf/struk POS (POST /api/pos/sales)
ALTER TABLE pos_sale
    ADD COLUMN IF NOT EXISTS idempotency_key text;

CREATE UNIQUE INDEX IF NOT EXISTS idx_pos_sale_idempotency_key
    ON pos_sale (session_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL AND idempotency_key <> '';

-- B-13: relasi nota kredit ke retur penjualan agar tidak bisa dikreditkan ganda
ALTER TABLE credit_note
    ADD COLUMN IF NOT EXISTS sales_return_id text REFERENCES sales_return(id) ON DELETE RESTRICT;

ALTER TABLE credit_note_line
    ADD COLUMN IF NOT EXISTS sales_return_line_id text REFERENCES sales_return_line(id) ON DELETE RESTRICT;

CREATE INDEX IF NOT EXISTS idx_credit_note_sales_return
    ON credit_note (sales_return_id)
    WHERE sales_return_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_credit_note_line_return_line
    ON credit_note_line (sales_return_line_id)
    WHERE sales_return_line_id IS NOT NULL;

-- D-08 & D-20: riwayat pergerakan bahan & penerimaan subkontrak (untuk return/cancel & tautan batch)
CREATE TABLE IF NOT EXISTS mfg_subcontract_movement (
    id text PRIMARY KEY,
    subcontract_order_id text NOT NULL REFERENCES mfg_subcontract_order(id) ON DELETE RESTRICT,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE RESTRICT,
    movement_type text NOT NULL CHECK (movement_type IN ('send', 'return', 'receive', 'cancel_receive')),
    posting_date date NOT NULL,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    qty numeric(20,6) NOT NULL CHECK (qty > 0),
    base_qty numeric(20,6) NOT NULL CHECK (base_qty > 0),
    unit_cost numeric(20,6) NOT NULL DEFAULT 0,
    total_cost numeric(20,2) NOT NULL DEFAULT 0,
    service_fee numeric(20,2) NOT NULL DEFAULT 0,
    batch_no text,
    serial_no text,
    stock_doc_id text,
    journal_id text REFERENCES journal_entry(id) ON DELETE RESTRICT,
    reversed_movement_id text REFERENCES mfg_subcontract_movement(id) ON DELETE RESTRICT,
    reason text NOT NULL DEFAULT '',
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_mfg_sub_mov_order ON mfg_subcontract_movement (subcontract_order_id, created_at);
CREATE INDEX IF NOT EXISTS idx_mfg_sub_mov_batch ON mfg_subcontract_movement (item_id, batch_no) WHERE batch_no IS NOT NULL AND batch_no <> '';

ALTER TABLE mfg_subcontract_material
    ADD COLUMN IF NOT EXISTS returned_qty numeric(20,6) NOT NULL DEFAULT 0.000000 CHECK (returned_qty >= 0);

-- A-13: rekening bank kontak (pelanggan/pemasok)
CREATE TABLE IF NOT EXISTS party_bank_account (
    id text PRIMARY KEY,
    party_id text NOT NULL REFERENCES party(id) ON DELETE CASCADE,
    bank_name text NOT NULL,
    account_number text NOT NULL,
    account_holder text NOT NULL,
    branch_name text,
    is_default boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_party_bank_account_party ON party_bank_account (party_id);

-- C-09: izin override harga POS/penjualan (diberikan ke pemilik & manajer penjualan)
INSERT INTO role_permission (id, role_id, resource, action)
SELECT v.id, v.role_id, v.resource, v.action
FROM (VALUES
    ('perm-pemilik-sales-override-price',             'role-pemilik',           'sales', 'override_price'),
    ('perm-manajer_penjualan-sales-override-price',   'role-manajer_penjualan', 'sales', 'override_price'),
    ('perm-pemilik-pos-override-price',               'role-pemilik',           'pos',   'override_price'),
    ('perm-manajer_penjualan-pos-override-price',     'role-manajer_penjualan', 'pos',   'override_price')
) AS v(id, role_id, resource, action)
WHERE EXISTS (SELECT 1 FROM role WHERE id = v.role_id)
ON CONFLICT (role_id, resource, action) DO NOTHING;

-- +goose Down
SELECT 1;
