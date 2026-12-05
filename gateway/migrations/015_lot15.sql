-- Lot 15: perf metrics (#9) + dual-path canary latency gap (#10).

ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS metrics_enabled BOOLEAN NOT NULL DEFAULT true;
ALTER TABLE fleet_settings ADD COLUMN IF NOT EXISTS metrics_sample_size INT NOT NULL DEFAULT 512;

ALTER TABLE canary_routes ADD COLUMN IF NOT EXISTS dual_path_enabled BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE canary_routes ADD COLUMN IF NOT EXISTS dual_path_percent INT NOT NULL DEFAULT 100
    CHECK (dual_path_percent >= 0 AND dual_path_percent <= 100);

CREATE TABLE IF NOT EXISTS canary_perf_outcomes (
    id TEXT PRIMARY KEY,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    public_model TEXT NOT NULL,
    baseline_service_id TEXT NOT NULL,
    canary_service_id TEXT NOT NULL,
    canary_upstream_name TEXT NOT NULL DEFAULT '',
    correlation_id TEXT NOT NULL DEFAULT '',
    baseline_status INT NOT NULL DEFAULT 0,
    canary_status INT NOT NULL DEFAULT 0,
    baseline_latency_ms INT NOT NULL DEFAULT 0,
    canary_latency_ms INT NOT NULL DEFAULT 0,
    gap_ms INT NOT NULL DEFAULT 0,
    canary_error TEXT NOT NULL DEFAULT '',
    detail TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_canary_perf_created ON canary_perf_outcomes (created_at DESC);
CREATE INDEX IF NOT EXISTS idx_canary_perf_model ON canary_perf_outcomes (public_model, created_at DESC);
