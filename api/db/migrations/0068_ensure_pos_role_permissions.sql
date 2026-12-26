-- +goose Up
-- C-07: pastikan peran sistem memiliki izin modul pos sesuai matriks PRD §2.
INSERT INTO role_permission (id, role_id, resource, action)
SELECT v.id, v.role_id, 'pos', v.action
FROM (VALUES
    ('perm-kasir-pos-view',              'role-kasir',             'view'),
    ('perm-kasir-pos-create',            'role-kasir',             'create'),
    ('perm-kasir-pos-post',              'role-kasir',             'post'),
    ('perm-finance-pos-view',            'role-finance',           'view'),
    ('perm-finance-pos-approve',         'role-finance',           'approve'),
    ('perm-pemilik-pos-view',            'role-pemilik',           'view'),
    ('perm-akuntan-pos-view',            'role-akuntan',           'view'),
    ('perm-manajer_penjualan-pos-view',  'role-manajer_penjualan', 'view'),
    ('perm-admin_sistem-pos-view',       'role-admin_sistem',      'view'),
    ('perm-auditor-pos-view',            'role-auditor',           'view')
) AS v(id, role_id, action)
WHERE EXISTS (SELECT 1 FROM role WHERE id = v.role_id)
ON CONFLICT (role_id, resource, action) DO NOTHING;

-- +goose Down
SELECT 1;
