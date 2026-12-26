-- +goose Up

-- 2. Rekening bank kontak (MD-16, APR-08) & pengaturan pemasok (PUR-16, PUR-18)
CREATE TABLE IF NOT EXISTS party_bank_account (
    id text PRIMARY KEY,
    party_id text NOT NULL REFERENCES party(id) ON DELETE CASCADE,
    bank_name text NOT NULL,
    bank_code text,
    account_number text NOT NULL,
    account_holder text NOT NULL,
    branch_name text,
    is_default boolean NOT NULL DEFAULT false,
    active boolean NOT NULL DEFAULT true,
    version integer NOT NULL DEFAULT 1,
    created_by text,
    updated_by text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS party_bank_account_party_idx ON party_bank_account(party_id);

CREATE TABLE IF NOT EXISTS supplier_setting (
    party_id text PRIMARY KEY REFERENCES party(id) ON DELETE CASCADE,
    require_po boolean NOT NULL DEFAULT true,
    require_receipt boolean NOT NULL DEFAULT true,
    match_tolerance numeric(20,2) NOT NULL DEFAULT 0.00 CHECK (match_tolerance >= 0),
    block_type text NOT NULL DEFAULT 'none',
    block_reason text,
    block_until date,
    updated_by text,
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT supplier_setting_block_chk CHECK (block_type IN ('none', 'bills', 'payments', 'all'))
);

-- 3. Template syarat & ketentuan (DOC-09)
CREATE TABLE IF NOT EXISTS terms_template (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    content text NOT NULL,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
SELECT 1;
