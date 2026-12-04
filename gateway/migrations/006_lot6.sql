-- Lot 6: fleet event timeline (innovations 44–45).
-- Events reuse audit_events with stable fleet_* actions:
--   fleet_drain | fleet_admit | fleet_failover | fleet_enroll | fleet_error
-- Partial index speeds the Activité timeline feed.

CREATE INDEX IF NOT EXISTS idx_audit_events_fleet
    ON audit_events (created_at DESC)
    WHERE action LIKE 'fleet_%';
