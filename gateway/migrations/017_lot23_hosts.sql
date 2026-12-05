-- Lot 23: host onboarding detection + centralized host ops (innovations 1–16).

ALTER TABLE hosts ADD COLUMN IF NOT EXISTS fingerprint TEXT NOT NULL DEFAULT '';
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS labels_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS quarantined BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS quarantine_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS desired_config_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS observed_config_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS drift_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS health_score INT NOT NULL DEFAULT 0;
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS gpu_vendor TEXT NOT NULL DEFAULT '';
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS gpu_profile_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS suggested_capacity INT NOT NULL DEFAULT 0;
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS tls_fingerprint TEXT NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_hosts_fingerprint_unique
  ON hosts (fingerprint) WHERE fingerprint <> '';

CREATE INDEX IF NOT EXISTS idx_hosts_quarantined ON hosts (quarantined) WHERE quarantined = true;
