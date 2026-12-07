-- Capability profiles: logical names (auto, rapide, …) map to public model replicas
-- with absolute guarantee flags for routing.

CREATE TABLE IF NOT EXISTS service_profiles (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    enabled BOOLEAN NOT NULL DEFAULT true,
    require_json_schema BOOLEAN NOT NULL DEFAULT false,
    local_only BOOLEAN NOT NULL DEFAULT false,
    max_context_tokens INT NOT NULL DEFAULT 0,
    fallback_policy TEXT NOT NULL DEFAULT 'compatible_only',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS service_profile_members (
    profile_id TEXT NOT NULL REFERENCES service_profiles(id) ON DELETE CASCADE,
    public_model TEXT NOT NULL,
    weight INT NOT NULL DEFAULT 100,
    PRIMARY KEY (profile_id, public_model)
);

CREATE INDEX IF NOT EXISTS idx_service_profile_members_model
    ON service_profile_members (public_model);

-- Seed: empty members means "all non-stale catalogue models" for profile auto
-- until operators configure an explicit member set (see ResolveProfileModels).
INSERT INTO service_profiles (id, name, description, enabled)
VALUES (
    'auto',
    'auto',
    'Default capability profile. Empty members → all non-stale models.',
    true
)
ON CONFLICT (name) DO NOTHING;
