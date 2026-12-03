CREATE TABLE IF NOT EXISTS hosts (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS services (
    id TEXT PRIMARY KEY,
    host_id TEXT REFERENCES hosts(id) ON DELETE SET NULL,
    name TEXT NOT NULL,
    kind TEXT NOT NULL DEFAULT 'ollama',
    base_url TEXT NOT NULL,
    auth_header_name TEXT NOT NULL DEFAULT 'Authorization',
    auth_header_type TEXT NOT NULL DEFAULT 'Bearer',
    upstream_token TEXT NOT NULL DEFAULT '',
    capacity INT NOT NULL DEFAULT 8,
    desired_state TEXT NOT NULL DEFAULT 'admitting',
    health TEXT NOT NULL DEFAULT 'unknown',
    last_probe_at TIMESTAMPTZ,
    last_probe_detail TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (host_id, name)
);

CREATE TABLE IF NOT EXISTS model_replicas (
    id TEXT PRIMARY KEY,
    service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    public_name TEXT NOT NULL,
    upstream_name TEXT NOT NULL,
    digest TEXT NOT NULL DEFAULT '',
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (service_id, public_name)
);

CREATE TABLE IF NOT EXISTS operations (
    id TEXT PRIMARY KEY,
    service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    action TEXT NOT NULL,
    operator TEXT NOT NULL,
    result TEXT NOT NULL,
    detail TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_model_replicas_public ON model_replicas(public_name);
CREATE INDEX IF NOT EXISTS idx_operations_service ON operations(service_id, created_at DESC);
