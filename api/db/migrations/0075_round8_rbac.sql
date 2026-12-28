-- +goose Up

-- Putaran 8: RBAC fleksibel & mudah dibaca.
-- Perubahan bersifat aditif: TIDAK menambah atau mengurangi izin siapa pun.
ALTER TABLE role_permission
    ADD COLUMN IF NOT EXISTS permission_key text,
    ADD COLUMN IF NOT EXISTS constraints jsonb NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN IF NOT EXISTS created_at timestamptz NOT NULL DEFAULT now(),
    ADD COLUMN IF NOT EXISTS updated_at timestamptz NOT NULL DEFAULT now();

-- Backfill permission_key dari kolom lama resource:action tanpa mengubah hak akses.
UPDATE role_permission
SET permission_key = resource || ':' || action
WHERE permission_key IS NULL OR permission_key = '';

ALTER TABLE role_permission
    ALTER COLUMN permission_key SET NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS role_permission_role_key_uidx
    ON role_permission (role_id, permission_key);

CREATE INDEX IF NOT EXISTS role_permission_key_idx
    ON role_permission (permission_key);

-- Jaga sinkronisasi permission_key bila ada insert/update lama yang hanya mengisi resource & action.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION role_permission_sync_key()
RETURNS trigger AS $$
BEGIN
    IF NEW.permission_key IS NULL OR NEW.permission_key = '' THEN
        NEW.permission_key := NEW.resource || ':' || NEW.action;
    END IF;
    IF TG_OP = 'UPDATE' THEN
        NEW.updated_at := now();
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

DROP TRIGGER IF EXISTS trg_role_permission_sync_key ON role_permission;
CREATE TRIGGER trg_role_permission_sync_key
    BEFORE INSERT OR UPDATE ON role_permission
    FOR EACH ROW
    EXECUTE FUNCTION role_permission_sync_key();

-- +goose Down
DROP TRIGGER IF EXISTS trg_role_permission_sync_key ON role_permission;
DROP FUNCTION IF EXISTS role_permission_sync_key();
DROP INDEX IF EXISTS role_permission_key_idx;
DROP INDEX IF EXISTS role_permission_role_key_uidx;
ALTER TABLE role_permission
    DROP COLUMN IF EXISTS updated_at,
    DROP COLUMN IF EXISTS created_at,
    DROP COLUMN IF EXISTS constraints,
    DROP COLUMN IF EXISTS permission_key;
