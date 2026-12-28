-- +goose Up
-- Putaran 8C: pastikan izin dari migrasi 0007 (A-06) dan 0069 (C-09) tersedia
-- pada instalasi lama yang sudah memiliki tabel role.
INSERT INTO role_permission (id, role_id, resource, action, permission_key)
SELECT v.id, v.role_id, v.resource, v.action, v.resource || ':' || v.action
FROM (VALUES
    ('rp-role-gudang-inventory-cancel',             'role-gudang',            'inventory', 'cancel'),
    ('rp-role-pemilik-inventory-cancel',            'role-pemilik',           'inventory', 'cancel'),
    ('perm-pemilik-sales-override-price',           'role-pemilik',           'sales',     'override_price'),
    ('perm-manajer_penjualan-sales-override-price', 'role-manajer_penjualan', 'sales',     'override_price'),
    ('perm-pemilik-pos-override-price',             'role-pemilik',           'pos',       'override_price'),
    ('perm-manajer_penjualan-pos-override-price',   'role-manajer_penjualan', 'pos',       'override_price')
) AS v(id, role_id, resource, action)
WHERE EXISTS (SELECT 1 FROM role WHERE id = v.role_id)
ON CONFLICT (role_id, resource, action) DO NOTHING;

-- +goose Down
SELECT 1;
