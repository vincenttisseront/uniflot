-- Lot 10: fine-grained key governance + OIDC groups to role mappings.

ALTER TABLE client_keys ADD COLUMN IF NOT EXISTS allowed_tools TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE client_keys ADD COLUMN IF NOT EXISTS allowed_cidrs TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE client_keys ADD COLUMN IF NOT EXISTS allowed_windows TEXT[] NOT NULL DEFAULT '{}';

CREATE TABLE IF NOT EXISTS oidc_role_mappings (
    id TEXT PRIMARY KEY,
    group_name TEXT NOT NULL UNIQUE,
    role TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_oidc_role_mappings_role ON oidc_role_mappings(role, group_name);
