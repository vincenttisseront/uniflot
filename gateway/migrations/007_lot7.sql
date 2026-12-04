-- Lot 7: shadow traffic + canary model revision (innovations 5–6).
-- Fleet timeline reuses audit_events with fleet_shadow / fleet_canary actions.

CREATE TABLE IF NOT EXISTS shadow_routes (
    id TEXT PRIMARY KEY,
    public_model TEXT NOT NULL UNIQUE,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    percent INT NOT NULL DEFAULT 0 CHECK (percent >= 0 AND percent <= 100),
    candidate_service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS canary_routes (
    id TEXT PRIMARY KEY,
    public_model TEXT NOT NULL UNIQUE,
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    percent INT NOT NULL DEFAULT 10 CHECK (percent >= 0 AND percent <= 100),
    canary_service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    canary_upstream_name TEXT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS shadow_outcomes (
    id TEXT PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    public_model TEXT NOT NULL,
    primary_service_id TEXT NOT NULL,
    shadow_service_id TEXT NOT NULL,
    correlation_id TEXT NOT NULL DEFAULT '',
    primary_status INT NOT NULL DEFAULT 0,
    shadow_status INT NOT NULL DEFAULT 0,
    primary_latency_ms INT NOT NULL DEFAULT 0,
    shadow_latency_ms INT NOT NULL DEFAULT 0,
    divergent BOOLEAN NOT NULL DEFAULT FALSE,
    shadow_error TEXT NOT NULL DEFAULT '',
    detail TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_shadow_outcomes_created ON shadow_outcomes (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_shadow_outcomes_model ON shadow_outcomes (public_model, created_at DESC);

CREATE TABLE IF NOT EXISTS canary_outcomes (
    id TEXT PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    public_model TEXT NOT NULL,
    canary BOOLEAN NOT NULL DEFAULT FALSE,
    service_id TEXT NOT NULL,
    upstream_name TEXT NOT NULL DEFAULT '',
    correlation_id TEXT NOT NULL DEFAULT '',
    http_status INT NOT NULL DEFAULT 0,
    latency_ms INT NOT NULL DEFAULT 0,
    error TEXT NOT NULL DEFAULT '',
    detail TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_canary_outcomes_created ON canary_outcomes (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_canary_outcomes_model ON canary_outcomes (public_model, created_at DESC);
