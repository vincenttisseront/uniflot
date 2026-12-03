-- Lot 4: identities, key lifecycle/quotas, audit, refusal diagnostics.

CREATE TABLE IF NOT EXISTS local_users (
    id TEXT PRIMARY KEY,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    emergency BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE client_keys ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'active';
ALTER TABLE client_keys ADD COLUMN IF NOT EXISTS rpm_limit INT NOT NULL DEFAULT 0;
ALTER TABLE client_keys ADD COLUMN IF NOT EXISTS allowed_groups TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE client_keys ADD COLUMN IF NOT EXISTS fingerprint TEXT NOT NULL DEFAULT '';
ALTER TABLE client_keys ADD COLUMN IF NOT EXISTS suspended_at TIMESTAMPTZ;
ALTER TABLE client_keys ADD COLUMN IF NOT EXISTS revoked_at TIMESTAMPTZ;
ALTER TABLE client_keys ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW();

-- scope values: fleet | group | models
-- status values: active | suspended | revoked

CREATE TABLE IF NOT EXISTS audit_events (
    id TEXT PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    actor TEXT NOT NULL,
    role TEXT NOT NULL DEFAULT '',
    action TEXT NOT NULL,
    target_type TEXT NOT NULL DEFAULT '',
    target_id TEXT NOT NULL DEFAULT '',
    result TEXT NOT NULL,
    detail TEXT NOT NULL DEFAULT '',
    correlation_id TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_audit_events_created ON audit_events(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_events_action ON audit_events(action, created_at DESC);

CREATE TABLE IF NOT EXISTS refusal_events (
    id TEXT PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    kind TEXT NOT NULL,
    reason TEXT NOT NULL,
    key_id TEXT NOT NULL DEFAULT '',
    key_label TEXT NOT NULL DEFAULT '',
    public_model TEXT NOT NULL DEFAULT '',
    service_id TEXT NOT NULL DEFAULT '',
    host_name TEXT NOT NULL DEFAULT '',
    http_status INT NOT NULL DEFAULT 429,
    correlation_id TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_refusal_events_created ON refusal_events(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_refusal_events_kind ON refusal_events(kind, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_refusal_events_key ON refusal_events(key_id, created_at DESC);
