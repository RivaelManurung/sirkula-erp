-- +goose Up

CREATE TABLE IF NOT EXISTS party_group (
    id text PRIMARY KEY,
    kind text NOT NULL DEFAULT 'both',
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    parent_id text REFERENCES party_group(id) ON DELETE RESTRICT,
    default_payment_term_id text REFERENCES payment_term(id) ON DELETE SET NULL,
    default_price_list_id text,
    default_credit_limit numeric(20,2) NOT NULL DEFAULT 0.00,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT party_group_kind_chk CHECK (kind IN ('customer', 'supplier', 'both'))
);

CREATE TABLE IF NOT EXISTS territory (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    parent_id text REFERENCES territory(id) ON DELETE RESTRICT,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS party (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    is_customer boolean NOT NULL DEFAULT false,
    is_supplier boolean NOT NULL DEFAULT false,
    group_id text REFERENCES party_group(id) ON DELETE SET NULL,
    territory_id text REFERENCES territory(id) ON DELETE SET NULL,
    payment_term_id text REFERENCES payment_term(id) ON DELETE SET NULL,
    npwp text,
    nik text,
    nitku text,
    tax_category text,
    credit_limit numeric(20,2) NOT NULL DEFAULT 0.00,
    owner_id text REFERENCES app_user(id) ON DELETE SET NULL,
    branch_id text REFERENCES branch(id) ON DELETE RESTRICT,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT party_role_chk CHECK (is_customer OR is_supplier)
);

CREATE INDEX IF NOT EXISTS party_owner_idx ON party(owner_id);

CREATE INDEX IF NOT EXISTS party_group_idx ON party(group_id);

CREATE TABLE IF NOT EXISTS party_address (
    id text PRIMARY KEY,
    party_id text NOT NULL REFERENCES party(id) ON DELETE CASCADE,
    label text NOT NULL,
    address_type text NOT NULL DEFAULT 'billing',
    address text NOT NULL,
    city text,
    postal_code text,
    is_default boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT party_address_type_chk CHECK (address_type IN ('billing', 'shipping', 'tax', 'other'))
);

CREATE INDEX IF NOT EXISTS party_address_party_idx ON party_address(party_id);

CREATE TABLE IF NOT EXISTS party_contact (
    id text PRIMARY KEY,
    party_id text NOT NULL REFERENCES party(id) ON DELETE CASCADE,
    name text NOT NULL,
    role_title text,
    phone text,
    email text,
    is_primary boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS party_contact_party_idx ON party_contact(party_id);

ALTER TABLE party ADD COLUMN IF NOT EXISTS custom jsonb NOT NULL DEFAULT '{}'::jsonb;

ALTER TABLE party DROP CONSTRAINT IF EXISTS party_custom_is_object;

ALTER TABLE party ADD CONSTRAINT party_custom_is_object CHECK (jsonb_typeof(custom) = 'object');

ALTER TABLE party DROP CONSTRAINT IF EXISTS party_custom_max_size;

ALTER TABLE party ADD CONSTRAINT party_custom_max_size CHECK (pg_column_size(custom) <= 65536);

-- +goose StatementBegin
-- A-18: indeks unik case-insensitive untuk SKU barang dan kode kontak (bila tidak ada data duplikat).
-- Data lama yang sudah dobel tidak diubah otomatis; indeks dilewati sampai data dirapikan (selama itu hanya dobel yang persis sama yang ditolak).
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM item GROUP BY lower(sku) HAVING count(*) > 1) THEN
        CREATE UNIQUE INDEX IF NOT EXISTS idx_item_sku_lower_uniq ON item (lower(sku));
    ELSE
        RAISE WARNING 'SKU dobel (beda huruf besar-kecil): rapikan data lalu buat idx_item_sku_lower_uniq';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM party GROUP BY lower(code) HAVING count(*) > 1) THEN
        CREATE UNIQUE INDEX IF NOT EXISTS idx_party_code_lower_uniq ON party (lower(code));
    ELSE
        RAISE WARNING 'Kode kontak dobel: rapikan data lalu buat idx_party_code_lower_uniq';
    END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
SELECT 1;
