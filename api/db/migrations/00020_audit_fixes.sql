-- +goose Up
-- +goose StatementBegin

-- A-06 (KEPUTUSAN #1): berikan izin inventory:cancel ke peran kepala gudang (role-gudang) dan pemilik (role-pemilik).
INSERT INTO role_permission (id, role_id, resource, action)
SELECT 'rp-role-gudang-inventory-cancel', 'role-gudang', 'inventory', 'cancel'
WHERE EXISTS (SELECT 1 FROM role WHERE id = 'role-gudang')
ON CONFLICT (role_id, resource, action) DO NOTHING;

INSERT INTO role_permission (id, role_id, resource, action)
SELECT 'rp-role-pemilik-inventory-cancel', 'role-pemilik', 'inventory', 'cancel'
WHERE EXISTS (SELECT 1 FROM role WHERE id = 'role-pemilik')
ON CONFLICT (role_id, resource, action) DO NOTHING;

-- A-07: cabut izin inventory:post dari manajer_penjualan.
DELETE FROM role_permission
WHERE role_id = 'role-manajer_penjualan' AND resource = 'inventory' AND action = 'post';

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

-- B-25: akun khusus Selisih Harga Pembelian dan pemetaan purchase_variance.
INSERT INTO account (id, code, name, root_type, account_type, is_group, currency, active, frozen)
SELECT 'acc-51110', '5-1110', 'Selisih Harga Pembelian', 'expense', 'expense', false, 'IDR', true, false
WHERE NOT EXISTS (SELECT 1 FROM account WHERE code = '5-1110');

INSERT INTO account_mapping (id, scope_type, scope_key, mapping_key, account_id)
SELECT 'am-purchase-variance', 'transaction', 'default', 'purchase_variance', a.id
FROM account a WHERE a.code = '5-1110'
ON CONFLICT (scope_type, scope_key, mapping_key) DO NOTHING;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_item_sku_lower_uniq;
DROP INDEX IF EXISTS idx_party_code_lower_uniq;
-- +goose StatementEnd
