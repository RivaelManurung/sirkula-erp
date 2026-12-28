-- +goose Up

-- =========================================================================
-- Putaran 7: user_preference (A2), seed_marker (C8), and PPh account fix (C2)
-- =========================================================================

CREATE TABLE IF NOT EXISTS user_preference (
    user_id text PRIMARY KEY REFERENCES app_user(id) ON DELETE CASCADE,
    table_density text NOT NULL DEFAULT 'normal'
        CHECK (table_density IN ('compact', 'normal', 'comfortable')),
    hidden_dashboard_cards jsonb NOT NULL DEFAULT '[]'::jsonb,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS seed_marker (
    list_path text NOT NULL,
    marker text NOT NULL,
    doc_id text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (list_path, marker)
);

-- C2: Perbaiki pemetaan default PPh 23 / PPh 4(2) yang sebelumnya mengarah ke 2-1300 (PPN Keluaran)
-- menjadi 2-1310 (Utang Pajak), hanya bila kedua akun tersedia.
-- Jurnal yang sudah diposting tidak diubah karena ledger bersifat append-only.
UPDATE withholding_tax
SET account_id = (SELECT id FROM account WHERE code = '2-1310' LIMIT 1)
WHERE code IN ('PPH23-JASA', 'PPH42-SEWA')
  AND account_id = (SELECT id FROM account WHERE code = '2-1300' LIMIT 1)
  AND EXISTS (SELECT 1 FROM account WHERE code = '2-1310')
  AND EXISTS (SELECT 1 FROM account WHERE code = '2-1300');

-- +goose Down
DROP TABLE IF EXISTS seed_marker;
DROP TABLE IF EXISTS user_preference;
