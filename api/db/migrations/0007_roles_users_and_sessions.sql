-- +goose Up

CREATE TABLE IF NOT EXISTS role (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    description text,
    is_system boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS role_permission (
    id text PRIMARY KEY,
    role_id text NOT NULL REFERENCES role(id) ON DELETE CASCADE,
    resource text NOT NULL,
    action text NOT NULL,
    UNIQUE (role_id, resource, action)
);

CREATE INDEX IF NOT EXISTS role_permission_role_idx ON role_permission(role_id);

CREATE TABLE IF NOT EXISTS app_user (
    id text PRIMARY KEY,
    name text NOT NULL,
    email text NOT NULL UNIQUE,
    password_hash text NOT NULL,
    active boolean NOT NULL DEFAULT true,
    failed_login_attempts integer NOT NULL DEFAULT 0,
    locked_until timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS user_role (
    user_id text NOT NULL REFERENCES app_user(id) ON DELETE CASCADE,
    role_id text NOT NULL REFERENCES role(id) ON DELETE CASCADE,
    assigned_by text,
    assigned_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, role_id)
);

CREATE TABLE IF NOT EXISTS user_branch (
    user_id text NOT NULL REFERENCES app_user(id) ON DELETE CASCADE,
    branch_id text NOT NULL REFERENCES branch(id) ON DELETE CASCADE,
    assigned_by text,
    assigned_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, branch_id)
);

CREATE TABLE IF NOT EXISTS session (
    id text PRIMARY KEY,
    user_id text NOT NULL REFERENCES app_user(id) ON DELETE CASCADE,
    token_hash text NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    ip_address text,
    user_agent text,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS session_user_id_idx ON session(user_id);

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

-- +goose Down
SELECT 1;
