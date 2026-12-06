-- Lot SSH: manage hosts over SSH (alternative to uniflot-host-agent).

ALTER TABLE hosts ADD COLUMN IF NOT EXISTS management_mode TEXT NOT NULL DEFAULT 'agent';
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS ssh_host TEXT NOT NULL DEFAULT '';
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS ssh_port INT NOT NULL DEFAULT 22;
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS ssh_user TEXT NOT NULL DEFAULT '';
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS ssh_auth_mode TEXT NOT NULL DEFAULT 'password';
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS ssh_password TEXT NOT NULL DEFAULT '';
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS ssh_private_key TEXT NOT NULL DEFAULT '';
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS ssh_last_error TEXT NOT NULL DEFAULT '';
ALTER TABLE hosts ADD COLUMN IF NOT EXISTS ssh_last_ok_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_hosts_management_mode ON hosts (management_mode);
CREATE INDEX IF NOT EXISTS idx_hosts_ssh_host ON hosts (ssh_host) WHERE ssh_host <> '';
