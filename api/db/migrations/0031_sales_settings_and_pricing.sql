-- +goose Up

CREATE TABLE IF NOT EXISTS sales_setting (
    id text PRIMARY KEY DEFAULT 'default',
    require_so_before_invoice boolean NOT NULL DEFAULT true,
    require_delivery_before_invoice boolean NOT NULL DEFAULT true,
    default_credit_limit numeric(20,2) NOT NULL DEFAULT 0.00 CHECK (default_credit_limit >= 0),
    overdue_days_block integer NOT NULL DEFAULT 0 CHECK (overdue_days_block >= 0),
    below_cost_policy text NOT NULL DEFAULT 'warn' CHECK (below_cost_policy IN ('allow', 'warn', 'block')),
    price_change_policy text NOT NULL DEFAULT 'warn' CHECK (price_change_policy IN ('allow', 'warn', 'block')),
    role_discount_limits jsonb NOT NULL DEFAULT '{}'::jsonb,
    updated_by text,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS customer_setting (
    party_id text PRIMARY KEY REFERENCES party(id) ON DELETE CASCADE,
    require_so boolean,
    require_delivery boolean,
    credit_limit_override numeric(20,2) CHECK (credit_limit_override IS NULL OR credit_limit_override >= 0),
    overdue_days_block integer CHECK (overdue_days_block IS NULL OR overdue_days_block >= 0),
    min_shelf_life_days integer CHECK (min_shelf_life_days IS NULL OR min_shelf_life_days >= 0),
    frozen boolean NOT NULL DEFAULT false,
    frozen_reason text,
    salesperson_id text REFERENCES app_user(id) ON DELETE SET NULL,
    updated_by text,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS price_list (
    id text PRIMARY KEY,
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    party_id text REFERENCES party(id) ON DELETE RESTRICT,
    party_group_id text REFERENCES party_group(id) ON DELETE RESTRICT,
    currency text NOT NULL DEFAULT 'IDR',
    effective_from date NOT NULL,
    effective_to date,
    priority integer NOT NULL DEFAULT 100,
    active boolean NOT NULL DEFAULT true,
    created_by text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT price_list_dates_chk CHECK (effective_to IS NULL OR effective_to >= effective_from)
);

CREATE TABLE IF NOT EXISTS price_list_item (
    id text PRIMARY KEY,
    price_list_id text NOT NULL REFERENCES price_list(id) ON DELETE CASCADE,
    item_id text NOT NULL REFERENCES item(id) ON DELETE RESTRICT,
    uom_id text NOT NULL REFERENCES uom(id) ON DELETE RESTRICT,
    min_qty numeric(20,6) NOT NULL DEFAULT 1.000000 CHECK (min_qty > 0),
    unit_price numeric(20,6) NOT NULL CHECK (unit_price >= 0),
    UNIQUE (price_list_id, item_id, uom_id, min_qty)
);

CREATE INDEX IF NOT EXISTS price_list_item_lookup_idx ON price_list_item(item_id, uom_id);

-- +goose Down
SELECT 1;
