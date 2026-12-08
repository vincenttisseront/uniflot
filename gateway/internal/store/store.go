package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// FingerprintKey returns a short non-reversible display fingerprint (never the secret).
func FingerprintKey(keyValue string) string {
	sum := sha256.Sum256([]byte(keyValue))
	return hex.EncodeToString(sum[:])[:12]
}

type Store struct {
	pool *pgxpool.Pool
}

func Connect(ctx context.Context, databaseURL string) (*Store, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{pool: pool}, nil
}

func (s *Store) Close() {
	s.pool.Close()
}

func (s *Store) Migrate(ctx context.Context, migrationsPath string) error {
	entries, err := os.ReadDir(migrationsPath)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		names = append(names, e.Name())
	}
	// Lexicographic order: 001_, 002_, …
	for _, name := range names {
		b, err := os.ReadFile(filepath.Join(migrationsPath, name))
		if err != nil {
			return err
		}
		if _, err := s.pool.Exec(ctx, string(b)); err != nil {
			return fmt.Errorf("migration %s: %w", name, err)
		}
	}
	return nil
}

func (s *Store) UpsertHost(ctx context.Context, name string) (Host, error) {
	h, _, err := s.EnsureHost(ctx, name)
	return h, err
}

// EnsureHost inserts a host by name or returns the existing one. created is true on first insert.
func (s *Store) EnsureHost(ctx context.Context, name string) (Host, bool, error) {
	id := uuid.NewString()
	h, err := scanHost(s.pool.QueryRow(ctx, `
		INSERT INTO hosts (id, name) VALUES ($1, $2)
		ON CONFLICT (name) DO NOTHING
		RETURNING `+hostSelectColumns+`
	`, id, name))
	if err == nil {
		return h, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Host{}, false, err
	}
	existing, err := s.GetHostByName(ctx, name)
	return existing, false, err
}

// UpdateHostAgent configures the local host-agent connector for an Ubuntu host.
func (s *Store) UpdateHostAgent(ctx context.Context, hostID, baseURL, token string, tlsSkipVerify bool) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE hosts SET agent_base_url = $2, agent_token = $3, agent_tls_skip_verify = $4 WHERE id = $1
	`, hostID, baseURL, token, tlsSkipVerify)
	return err
}

// UpdateHostSSH configures SSH management credentials for a host.
func (s *Store) UpdateHostSSH(ctx context.Context, hostID, mode, sshHost, user, authMode, password, privateKey string, port int) error {
	if mode == "" {
		mode = "ssh"
	}
	if port <= 0 {
		port = 22
	}
	if authMode == "" {
		authMode = "password"
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE hosts SET
			management_mode = $2,
			ssh_host = $3,
			ssh_port = $4,
			ssh_user = $5,
			ssh_auth_mode = $6,
			ssh_password = CASE WHEN $7 <> '' THEN $7 ELSE ssh_password END,
			ssh_private_key = CASE WHEN $8 <> '' THEN $8 ELSE ssh_private_key END,
			agent_last_error = CASE WHEN $2 = 'ssh' THEN '' ELSE agent_last_error END
		WHERE id = $1
	`, hostID, mode, sshHost, port, user, authMode, password, privateKey)
	return err
}

// UpdateHostSSHStatus records last SSH probe outcome.
func (s *Store) UpdateHostSSHStatus(ctx context.Context, hostID, lastError string, ok bool) error {
	if ok {
		_, err := s.pool.Exec(ctx, `
			UPDATE hosts SET ssh_last_error = '', ssh_last_ok_at = NOW() WHERE id = $1
		`, hostID)
		return err
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE hosts SET ssh_last_error = $2 WHERE id = $1
	`, hostID, lastError)
	return err
}

// ClearHostAgentLastError drops a stale agent probe error (e.g. after switching to SSH management).
func (s *Store) ClearHostAgentLastError(ctx context.Context, hostID string) error {
	_, err := s.pool.Exec(ctx, `UPDATE hosts SET agent_last_error = '' WHERE id = $1`, hostID)
	return err
}

func (s *Store) UpdateHostAgentSnapshot(ctx context.Context, hostID string, snap HostAgentSnapshot) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE hosts SET
			agent_version = $2,
			agent_declared_capacity = $3,
			agent_heartbeat_at = $4,
			agent_last_error = $5,
			cpu_model = $6,
			cpu_cores = $7,
			gpu_summary = $8,
			gpu_driver = $9,
			gpu_vram_mb = $10,
			gpu_vram_free_mb = $11,
			inventory_updated_at = $12,
			fingerprint = COALESCE(NULLIF($13, ''), fingerprint),
			gpu_vendor = COALESCE(NULLIF($14, ''), gpu_vendor),
			gpu_profile_json = CASE WHEN $15 <> '' AND $15 <> '{}' THEN $15 ELSE gpu_profile_json END,
			suggested_capacity = CASE WHEN $16 > 0 THEN $16 ELSE suggested_capacity END,
			observed_config_json = CASE WHEN $17 <> '' AND $17 <> '{}' THEN $17 ELSE observed_config_json END,
			drift_json = CASE WHEN $18 <> '' THEN $18 ELSE drift_json END,
			health_score = CASE WHEN $19 > 0 THEN $19 ELSE health_score END
		WHERE id = $1
	`, hostID, snap.Version, snap.DeclaredCapacity, snap.HeartbeatAt, snap.LastError,
		snap.CPUModel, snap.CPUCores, snap.GPUSummary, snap.GPUDriver, snap.GPUVRAMMB, snap.GPUVRAMFreeMB, snap.InventoryUpdatedAt,
		snap.Fingerprint, snap.GPUVendor, snap.GPUProfileJSON, snap.SuggestedCapacity,
		snap.ObservedConfigJSON, snap.DriftJSON, snap.HealthScore)
	return err
}

// UpdateHostVRAM sets synthetic or observed GPU memory for routing scores (demo / admin).
func (s *Store) UpdateHostVRAM(ctx context.Context, hostID string, totalMB, freeMB int) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE hosts SET gpu_vram_mb = $2, gpu_vram_free_mb = $3, inventory_updated_at = NOW() WHERE id = $1
	`, hostID, totalMB, freeMB)
	return err
}

func (s *Store) GetHostByName(ctx context.Context, name string) (Host, error) {
	return scanHost(s.pool.QueryRow(ctx, `SELECT `+hostSelectColumns+` FROM hosts WHERE name = $1`, name))
}

func (s *Store) GetHostByFingerprint(ctx context.Context, fingerprint string) (Host, error) {
	fingerprint = strings.TrimSpace(fingerprint)
	if fingerprint == "" {
		return Host{}, pgx.ErrNoRows
	}
	return scanHost(s.pool.QueryRow(ctx, `SELECT `+hostSelectColumns+` FROM hosts WHERE fingerprint = $1`, fingerprint))
}

func (s *Store) UpdateHostLabels(ctx context.Context, hostID, labelsJSON string) error {
	if labelsJSON == "" {
		labelsJSON = "{}"
	}
	_, err := s.pool.Exec(ctx, `UPDATE hosts SET labels_json = $2 WHERE id = $1`, hostID, labelsJSON)
	return err
}

func (s *Store) UpdateHostQuarantine(ctx context.Context, hostID string, quarantined bool, reason string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE hosts SET quarantined = $2, quarantine_reason = $3 WHERE id = $1
	`, hostID, quarantined, reason)
	return err
}

func (s *Store) UpdateHostDesiredConfig(ctx context.Context, hostID, desiredJSON string) error {
	if desiredJSON == "" {
		desiredJSON = "{}"
	}
	_, err := s.pool.Exec(ctx, `UPDATE hosts SET desired_config_json = $2 WHERE id = $1`, hostID, desiredJSON)
	return err
}

func (s *Store) UpdateHostTLSFingerprint(ctx context.Context, hostID, fp string) error {
	_, err := s.pool.Exec(ctx, `UPDATE hosts SET tls_fingerprint = $2 WHERE id = $1`, hostID, fp)
	return err
}

// GetHostAgentEndpoint resolves the restricted agent API for a gateway service.
func (s *Store) GetHostAgentEndpoint(ctx context.Context, serviceID string) (baseURL, token, agentService string, tlsSkip bool, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT COALESCE(h.agent_base_url, ''), COALESCE(h.agent_token, ''), COALESCE(h.agent_tls_skip_verify, false),
			COALESCE(NULLIF(s.agent_service_name, ''), s.name)
		FROM services s
		LEFT JOIN hosts h ON h.id = s.host_id
		WHERE s.id = $1
	`, serviceID).Scan(&baseURL, &token, &tlsSkip, &agentService)
	return
}

func (s *Store) UpsertCapacityGroup(ctx context.Context, name string, capacity int) (CapacityGroup, error) {
	if capacity <= 0 {
		capacity = 8
	}
	id := uuid.NewString()
	var g CapacityGroup
	err := s.pool.QueryRow(ctx, `
		INSERT INTO capacity_groups (id, name, capacity) VALUES ($1, $2, $3)
		ON CONFLICT (name) DO UPDATE SET capacity = EXCLUDED.capacity
		RETURNING id, name, capacity, created_at
	`, id, name, capacity).Scan(&g.ID, &g.Name, &g.Capacity, &g.CreatedAt)
	return g, err
}

func (s *Store) GetCapacityGroup(ctx context.Context, id string) (CapacityGroup, error) {
	var g CapacityGroup
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, capacity, created_at FROM capacity_groups WHERE id = $1
	`, id).Scan(&g.ID, &g.Name, &g.Capacity, &g.CreatedAt)
	return g, err
}

func (s *Store) ListCapacityGroups(ctx context.Context) ([]CapacityGroup, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, name, capacity, created_at FROM capacity_groups ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CapacityGroup
	for rows.Next() {
		var g CapacityGroup
		if err := rows.Scan(&g.ID, &g.Name, &g.Capacity, &g.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

const serviceSelectColumns = `
	id, host_id, name, kind, base_url, auth_header_name, auth_header_type,
	upstream_token, capacity, capacity_group_id, weight, priority,
	desired_state, health, last_probe_at, last_probe_detail,
	suspended_until, consecutive_failures, mcp_protocol_version, created_at,
	COALESCE(tls_skip_verify, false)`

func (s *Store) UpsertService(ctx context.Context, svc Service) (Service, error) {
	if svc.ID == "" {
		svc.ID = uuid.NewString()
	}
	if svc.DesiredState == "" {
		svc.DesiredState = DesiredAdmitting
	}
	if svc.Health == "" {
		svc.Health = HealthUnknown
	}
	if svc.Kind == "" {
		svc.Kind = "ollama"
	}
	if svc.AuthHeaderName == "" {
		svc.AuthHeaderName = "Authorization"
	}
	if svc.AuthHeaderType == "" {
		svc.AuthHeaderType = "Bearer"
	}
	if svc.Capacity <= 0 {
		svc.Capacity = 8
	}
	if svc.Weight <= 0 {
		svc.Weight = 1
	}
	if svc.Priority == 0 {
		svc.Priority = 100
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO services (
			id, host_id, name, kind, base_url, auth_header_name, auth_header_type,
			upstream_token, capacity, capacity_group_id, weight, priority,
			desired_state, health, last_probe_at, last_probe_detail,
			suspended_until, consecutive_failures, mcp_protocol_version, tls_skip_verify
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)
		ON CONFLICT (host_id, name) DO UPDATE SET
			base_url = EXCLUDED.base_url,
			auth_header_name = EXCLUDED.auth_header_name,
			auth_header_type = EXCLUDED.auth_header_type,
			upstream_token = EXCLUDED.upstream_token,
			capacity = EXCLUDED.capacity,
			capacity_group_id = EXCLUDED.capacity_group_id,
			weight = EXCLUDED.weight,
			priority = EXCLUDED.priority,
			kind = EXCLUDED.kind,
			tls_skip_verify = EXCLUDED.tls_skip_verify,
			mcp_protocol_version = COALESCE(NULLIF(EXCLUDED.mcp_protocol_version, ''), services.mcp_protocol_version)
		RETURNING `+serviceSelectColumns+`
	`, svc.ID, svc.HostID, svc.Name, svc.Kind, svc.BaseURL, svc.AuthHeaderName, svc.AuthHeaderType,
		svc.UpstreamToken, svc.Capacity, svc.CapacityGroupID, svc.Weight, svc.Priority,
		svc.DesiredState, svc.Health, svc.LastProbeAt, svc.LastProbeDetail,
		svc.SuspendedUntil, svc.ConsecutiveFailures, svc.MCPProtocolVersion, svc.TLSSkipVerify,
	).Scan(
		&svc.ID, &svc.HostID, &svc.Name, &svc.Kind, &svc.BaseURL, &svc.AuthHeaderName, &svc.AuthHeaderType,
		&svc.UpstreamToken, &svc.Capacity, &svc.CapacityGroupID, &svc.Weight, &svc.Priority,
		&svc.DesiredState, &svc.Health, &svc.LastProbeAt, &svc.LastProbeDetail,
		&svc.SuspendedUntil, &svc.ConsecutiveFailures, &svc.MCPProtocolVersion, &svc.CreatedAt,
		&svc.TLSSkipVerify,
	)
	return svc, err
}

func (s *Store) ListHosts(ctx context.Context) ([]Host, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+hostSelectColumns+` FROM hosts ORDER BY name`)
	if err != nil {
		return nil, err
	}
	return scanHostRows(rows)
}

func (s *Store) ListServices(ctx context.Context) ([]Service, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+serviceSelectColumns+` FROM services ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanServices(rows)
}

func (s *Store) GetService(ctx context.Context, id string) (Service, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+serviceSelectColumns+` FROM services WHERE id = $1`, id)
	return scanService(row)
}

func (s *Store) ListMCPServices(ctx context.Context) ([]Service, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+serviceSelectColumns+` FROM services WHERE kind = 'mcp' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanServices(rows)
}

func (s *Store) GetMCPServiceByName(ctx context.Context, name string) (Service, error) {
	row := s.pool.QueryRow(ctx, `SELECT `+serviceSelectColumns+` FROM services WHERE kind = 'mcp' AND name = $1`, name)
	return scanService(row)
}

func (s *Store) UpdateMCPProtocolVersion(ctx context.Context, id, version string) error {
	_, err := s.pool.Exec(ctx, `UPDATE services SET mcp_protocol_version = $2 WHERE id = $1`, id, version)
	return err
}

func (s *Store) GetServiceByHostAndName(ctx context.Context, hostName, serviceName string) (Service, Host, error) {
	var svc Service
	err := s.pool.QueryRow(ctx, `
		SELECT s.id, s.host_id, s.name, s.kind, s.base_url, s.auth_header_name, s.auth_header_type,
			s.upstream_token, s.capacity, s.capacity_group_id, s.weight, s.priority,
			s.desired_state, s.health, s.last_probe_at, s.last_probe_detail,
			s.suspended_until, s.consecutive_failures, s.mcp_protocol_version, s.created_at,
			COALESCE(s.tls_skip_verify, false)
		FROM services s
		JOIN hosts h ON h.id = s.host_id
		WHERE h.name = $1 AND s.name = $2
	`, hostName, serviceName).Scan(
		&svc.ID, &svc.HostID, &svc.Name, &svc.Kind, &svc.BaseURL, &svc.AuthHeaderName, &svc.AuthHeaderType,
		&svc.UpstreamToken, &svc.Capacity, &svc.CapacityGroupID, &svc.Weight, &svc.Priority,
		&svc.DesiredState, &svc.Health, &svc.LastProbeAt, &svc.LastProbeDetail,
		&svc.SuspendedUntil, &svc.ConsecutiveFailures, &svc.MCPProtocolVersion, &svc.CreatedAt,
		&svc.TLSSkipVerify,
	)
	if err != nil {
		return Service{}, Host{}, err
	}
	host, err := s.GetHostByName(ctx, hostName)
	return svc, host, err
}

func (s *Store) UpdateServiceHealth(ctx context.Context, id string, health HealthStatus, detail string, at time.Time) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE services SET health = $2, last_probe_detail = $3, last_probe_at = $4 WHERE id = $1
	`, id, health, detail, at)
	return err
}

func (s *Store) UpdateServiceSuspension(ctx context.Context, id string, until *time.Time, failures int) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE services SET suspended_until = $2, consecutive_failures = $3 WHERE id = $1
	`, id, until, failures)
	return err
}

func (s *Store) UpdateUpstreamToken(ctx context.Context, id, token string) error {
	_, err := s.pool.Exec(ctx, `UPDATE services SET upstream_token = $2 WHERE id = $1`, id, token)
	return err
}

func (s *Store) UpdateUpstreamTLSSkip(ctx context.Context, id string, skip bool) error {
	_, err := s.pool.Exec(ctx, `UPDATE services SET tls_skip_verify = $2 WHERE id = $1`, id, skip)
	return err
}

func (s *Store) SetDesiredState(ctx context.Context, id string, state DesiredState) error {
	_, err := s.pool.Exec(ctx, `UPDATE services SET desired_state = $2 WHERE id = $1`, id, state)
	return err
}

func (s *Store) ReplaceModels(ctx context.Context, serviceID string, models []ModelReplica) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `DELETE FROM model_replicas WHERE service_id = $1`, serviceID); err != nil {
		return err
	}
	for _, m := range models {
		if m.ID == "" {
			m.ID = uuid.NewString()
		}
		if m.LastSeenAt.IsZero() {
			m.LastSeenAt = time.Now().UTC()
		}
		if m.Engine == "" {
			m.Engine = "ollama"
		}
		if m.IdentityKey == "" {
			m.IdentityKey = m.PublicName + "|" + m.Digest
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO model_replicas (id, service_id, public_name, upstream_name, digest, engine, identity_key, last_seen_at, stale_after)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		`, m.ID, serviceID, m.PublicName, m.UpstreamName, m.Digest, m.Engine, m.IdentityKey, m.LastSeenAt, m.StaleAfter); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) TouchModelStaleAfter(ctx context.Context, serviceID string, staleAfter time.Time) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE model_replicas SET stale_after = $2 WHERE service_id = $1
	`, serviceID, staleAfter)
	return err
}

func (s *Store) ListModels(ctx context.Context) ([]ModelReplica, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, service_id, public_name, upstream_name, digest, engine, identity_key, last_seen_at, stale_after
		FROM model_replicas ORDER BY public_name, service_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanModels(rows)
}

func (s *Store) ListModelsForService(ctx context.Context, serviceID string) ([]ModelReplica, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, service_id, public_name, upstream_name, digest, engine, identity_key, last_seen_at, stale_after
		FROM model_replicas WHERE service_id = $1 ORDER BY public_name`, serviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanModels(rows)
}

func (s *Store) AddOperation(ctx context.Context, op Operation) (Operation, error) {
	if op.ID == "" {
		op.ID = uuid.NewString()
	}
	if op.CreatedAt.IsZero() {
		op.CreatedAt = time.Now().UTC()
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO operations (id, service_id, action, operator, result, detail, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		RETURNING id, service_id, action, operator, result, detail, created_at
	`, op.ID, op.ServiceID, op.Action, op.Operator, op.Result, op.Detail, op.CreatedAt).Scan(
		&op.ID, &op.ServiceID, &op.Action, &op.Operator, &op.Result, &op.Detail, &op.CreatedAt,
	)
	return op, err
}

func (s *Store) ListOperations(ctx context.Context, serviceID string, limit int) ([]Operation, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, service_id, action, operator, result, detail, created_at
		FROM operations WHERE service_id = $1 ORDER BY created_at DESC LIMIT $2
	`, serviceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Operation
	for rows.Next() {
		var op Operation
		if err := rows.Scan(&op.ID, &op.ServiceID, &op.Action, &op.Operator, &op.Result, &op.Detail, &op.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, op)
	}
	return out, rows.Err()
}

func (s *Store) GetFleetSettings(ctx context.Context) (FleetSettings, error) {
	var fs FleetSettings
	err := s.pool.QueryRow(ctx, `
		SELECT id, routing_policy, inventory_ttl_seconds, queue_wait_ms, queue_max,
			COALESCE(sticky_enabled, true), COALESCE(sticky_ttl_seconds, 1800),
			COALESCE(warm_pool_enabled, false), COALESCE(warm_pool_size, 2), COALESCE(warm_keep_alive, '30m'),
			COALESCE(context_mode, 'off'), COALESCE(context_max_tokens, 8192),
			COALESCE(stream_coalesce_ms, 25), COALESCE(stream_coalesce_max_bytes, 4096), COALESCE(stream_write_timeout_ms, 5000),
			COALESCE(embed_batch_max, 32), COALESCE(embed_batch_concurrency, 4),
			COALESCE(response_cache_enabled, false), COALESCE(response_cache_ttl_seconds, 300), COALESCE(response_cache_max_entries, 1024),
			COALESCE(soft_limits_enabled, false), COALESCE(soft_rpm_wait_ms, 60000),
			COALESCE(priority_queue_enabled, true), COALESCE(queue_wait_vip_ms, 0), COALESCE(queue_wait_batch_ms, 0),
			COALESCE(metrics_enabled, true), COALESCE(metrics_sample_size, 512),
			updated_at
		FROM fleet_settings WHERE id = 'default'
	`).Scan(
		&fs.ID, &fs.RoutingPolicy, &fs.InventoryTTLSeconds, &fs.QueueWaitMs, &fs.QueueMax,
		&fs.StickyEnabled, &fs.StickyTTLSeconds,
		&fs.WarmPoolEnabled, &fs.WarmPoolSize, &fs.WarmKeepAlive,
		&fs.ContextMode, &fs.ContextMaxTokens,
		&fs.StreamCoalesceMs, &fs.StreamCoalesceMaxBytes, &fs.StreamWriteTimeoutMs,
		&fs.EmbedBatchMax, &fs.EmbedBatchConcurrency,
		&fs.ResponseCacheEnabled, &fs.ResponseCacheTTLSeconds, &fs.ResponseCacheMaxEntries,
		&fs.SoftLimitsEnabled, &fs.SoftRPMWaitMs,
		&fs.PriorityQueueEnabled, &fs.QueueWaitVIPMs, &fs.QueueWaitBatchMs,
		&fs.MetricsEnabled, &fs.MetricsSampleSize,
		&fs.UpdatedAt,
	)
	if err != nil {
		return DefaultFleetSettings(), err
	}
	fs = normalizeFleetSettings(fs)
	return fs, nil
}

func DefaultFleetSettings() FleetSettings {
	return FleetSettings{
		ID:                      "default",
		RoutingPolicy:           PolicyMinLoad,
		InventoryTTLSeconds:     DefaultInventoryTTLSeconds,
		StickyEnabled:           true,
		StickyTTLSeconds:        1800,
		WarmPoolEnabled:         false,
		WarmPoolSize:            2,
		WarmKeepAlive:           "30m",
		ContextMode:             ContextOff,
		ContextMaxTokens:        8192,
		StreamCoalesceMs:        25,
		StreamCoalesceMaxBytes:  4096,
		StreamWriteTimeoutMs:    5000,
		EmbedBatchMax:           32,
		EmbedBatchConcurrency:   4,
		ResponseCacheEnabled:    false,
		ResponseCacheTTLSeconds: 300,
		ResponseCacheMaxEntries: 1024,
		SoftLimitsEnabled:       false,
		SoftRPMWaitMs:           60000,
		PriorityQueueEnabled:    true,
		QueueWaitVIPMs:          0,
		QueueWaitBatchMs:        0,
		MetricsEnabled:          true,
		MetricsSampleSize:       512,
	}
}

func normalizeFleetSettings(fs FleetSettings) FleetSettings {
	if fs.RoutingPolicy == "" {
		fs.RoutingPolicy = PolicyMinLoad
	}
	if fs.InventoryTTLSeconds <= 0 {
		fs.InventoryTTLSeconds = DefaultInventoryTTLSeconds
	}
	if fs.StickyTTLSeconds <= 0 {
		fs.StickyTTLSeconds = 1800
	}
	if fs.WarmPoolSize <= 0 {
		fs.WarmPoolSize = 2
	}
	if strings.TrimSpace(fs.WarmKeepAlive) == "" {
		fs.WarmKeepAlive = "30m"
	}
	switch fs.ContextMode {
	case ContextSliding, ContextSummary, ContextOff:
	default:
		fs.ContextMode = ContextOff
	}
	if fs.ContextMaxTokens <= 0 {
		fs.ContextMaxTokens = 8192
	}
	if fs.StreamCoalesceMs < 0 {
		fs.StreamCoalesceMs = 0
	}
	if fs.StreamCoalesceMaxBytes <= 0 {
		fs.StreamCoalesceMaxBytes = 4096
	}
	if fs.StreamWriteTimeoutMs < 0 {
		fs.StreamWriteTimeoutMs = 0
	}
	if fs.EmbedBatchMax <= 0 {
		fs.EmbedBatchMax = 32
	}
	if fs.EmbedBatchConcurrency <= 0 {
		fs.EmbedBatchConcurrency = 4
	}
	if fs.ResponseCacheTTLSeconds <= 0 {
		fs.ResponseCacheTTLSeconds = 300
	}
	if fs.ResponseCacheMaxEntries <= 0 {
		fs.ResponseCacheMaxEntries = 1024
	}
	if fs.SoftRPMWaitMs < 0 {
		fs.SoftRPMWaitMs = 0
	}
	if fs.QueueWaitVIPMs < 0 {
		fs.QueueWaitVIPMs = 0
	}
	if fs.QueueWaitBatchMs < 0 {
		fs.QueueWaitBatchMs = 0
	}
	if fs.MetricsSampleSize <= 0 {
		fs.MetricsSampleSize = 512
	}
	return fs
}

func (s *Store) UpdateFleetSettings(ctx context.Context, fs FleetSettings) (FleetSettings, error) {
	fs = normalizeFleetSettings(fs)
	err := s.pool.QueryRow(ctx, `
		UPDATE fleet_settings SET
			routing_policy = $1,
			inventory_ttl_seconds = $2,
			queue_wait_ms = $3,
			queue_max = $4,
			sticky_enabled = $5,
			sticky_ttl_seconds = $6,
			warm_pool_enabled = $7,
			warm_pool_size = $8,
			warm_keep_alive = $9,
			context_mode = $10,
			context_max_tokens = $11,
			stream_coalesce_ms = $12,
			stream_coalesce_max_bytes = $13,
			stream_write_timeout_ms = $14,
			embed_batch_max = $15,
			embed_batch_concurrency = $16,
			response_cache_enabled = $17,
			response_cache_ttl_seconds = $18,
			response_cache_max_entries = $19,
			soft_limits_enabled = $20,
			soft_rpm_wait_ms = $21,
			priority_queue_enabled = $22,
			queue_wait_vip_ms = $23,
			queue_wait_batch_ms = $24,
			metrics_enabled = $25,
			metrics_sample_size = $26,
			updated_at = NOW()
		WHERE id = 'default'
		RETURNING id, routing_policy, inventory_ttl_seconds, queue_wait_ms, queue_max,
			sticky_enabled, sticky_ttl_seconds,
			warm_pool_enabled, warm_pool_size, warm_keep_alive,
			context_mode, context_max_tokens,
			stream_coalesce_ms, stream_coalesce_max_bytes, stream_write_timeout_ms,
			embed_batch_max, embed_batch_concurrency,
			response_cache_enabled, response_cache_ttl_seconds, response_cache_max_entries,
			soft_limits_enabled, soft_rpm_wait_ms,
			priority_queue_enabled, queue_wait_vip_ms, queue_wait_batch_ms,
			metrics_enabled, metrics_sample_size, updated_at
	`, fs.RoutingPolicy, fs.InventoryTTLSeconds, fs.QueueWaitMs, fs.QueueMax,
		fs.StickyEnabled, fs.StickyTTLSeconds,
		fs.WarmPoolEnabled, fs.WarmPoolSize, fs.WarmKeepAlive,
		fs.ContextMode, fs.ContextMaxTokens,
		fs.StreamCoalesceMs, fs.StreamCoalesceMaxBytes, fs.StreamWriteTimeoutMs,
		fs.EmbedBatchMax, fs.EmbedBatchConcurrency,
		fs.ResponseCacheEnabled, fs.ResponseCacheTTLSeconds, fs.ResponseCacheMaxEntries,
		fs.SoftLimitsEnabled, fs.SoftRPMWaitMs,
		fs.PriorityQueueEnabled, fs.QueueWaitVIPMs, fs.QueueWaitBatchMs,
		fs.MetricsEnabled, fs.MetricsSampleSize,
	).Scan(
		&fs.ID, &fs.RoutingPolicy, &fs.InventoryTTLSeconds, &fs.QueueWaitMs, &fs.QueueMax,
		&fs.StickyEnabled, &fs.StickyTTLSeconds,
		&fs.WarmPoolEnabled, &fs.WarmPoolSize, &fs.WarmKeepAlive,
		&fs.ContextMode, &fs.ContextMaxTokens,
		&fs.StreamCoalesceMs, &fs.StreamCoalesceMaxBytes, &fs.StreamWriteTimeoutMs,
		&fs.EmbedBatchMax, &fs.EmbedBatchConcurrency,
		&fs.ResponseCacheEnabled, &fs.ResponseCacheTTLSeconds, &fs.ResponseCacheMaxEntries,
		&fs.SoftLimitsEnabled, &fs.SoftRPMWaitMs,
		&fs.PriorityQueueEnabled, &fs.QueueWaitVIPMs, &fs.QueueWaitBatchMs,
		&fs.MetricsEnabled, &fs.MetricsSampleSize, &fs.UpdatedAt,
	)
	return fs, err
}

func (s *Store) ListModelOverrides(ctx context.Context) ([]ModelRoutingOverride, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT public_name, routing_policy, updated_at FROM model_routing_overrides ORDER BY public_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ModelRoutingOverride
	for rows.Next() {
		var o ModelRoutingOverride
		if err := rows.Scan(&o.PublicName, &o.RoutingPolicy, &o.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Store) UpsertModelOverride(ctx context.Context, publicName string, policy RoutingPolicy) (ModelRoutingOverride, error) {
	var o ModelRoutingOverride
	err := s.pool.QueryRow(ctx, `
		INSERT INTO model_routing_overrides (public_name, routing_policy, updated_at)
		VALUES ($1, $2, NOW())
		ON CONFLICT (public_name) DO UPDATE SET routing_policy = EXCLUDED.routing_policy, updated_at = NOW()
		RETURNING public_name, routing_policy, updated_at
	`, publicName, policy).Scan(&o.PublicName, &o.RoutingPolicy, &o.UpdatedAt)
	return o, err
}

func (s *Store) DeleteModelOverride(ctx context.Context, publicName string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM model_routing_overrides WHERE public_name = $1`, publicName)
	return err
}

func (s *Store) UpsertClientKey(ctx context.Context, key ClientKey) (ClientKey, error) {
	if key.ID == "" {
		key.ID = uuid.NewString()
	}
	if key.Scope == "" {
		key.Scope = ScopeFleet
	}
	if key.Status == "" {
		key.Status = KeyActive
	}
	if key.AllowedModels == nil {
		key.AllowedModels = []string{}
	}
	if key.AllowedServices == nil {
		key.AllowedServices = []string{}
	}
	if key.AllowedTools == nil {
		key.AllowedTools = []string{}
	}
	if key.AllowedGroups == nil {
		key.AllowedGroups = []string{}
	}
	if key.AllowedCIDRs == nil {
		key.AllowedCIDRs = []string{}
	}
	if key.AllowedWindows == nil {
		key.AllowedWindows = []string{}
	}
	if key.Fingerprint == "" && key.KeyValue != "" {
		key.Fingerprint = FingerprintKey(key.KeyValue)
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO client_keys (
			id, label, key_value, scope, allowed_models, allowed_services,
			allowed_tools, status, rpm_limit, allowed_groups, allowed_cidrs, allowed_windows,
			fingerprint, suspended_at, revoked_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,NOW())
		ON CONFLICT (key_value) DO UPDATE SET
			label = EXCLUDED.label,
			scope = EXCLUDED.scope,
			allowed_models = EXCLUDED.allowed_models,
			allowed_services = EXCLUDED.allowed_services,
			allowed_tools = EXCLUDED.allowed_tools,
			status = EXCLUDED.status,
			rpm_limit = EXCLUDED.rpm_limit,
			allowed_groups = EXCLUDED.allowed_groups,
			allowed_cidrs = EXCLUDED.allowed_cidrs,
			allowed_windows = EXCLUDED.allowed_windows,
			fingerprint = COALESCE(NULLIF(EXCLUDED.fingerprint, ''), client_keys.fingerprint),
			suspended_at = EXCLUDED.suspended_at,
			revoked_at = EXCLUDED.revoked_at,
			updated_at = NOW()
		RETURNING id, label, key_value, scope, allowed_models, allowed_services, allowed_tools,
			status, rpm_limit, allowed_groups, allowed_cidrs, allowed_windows, fingerprint, suspended_at,
			revoked_at, created_at, updated_at
	`, key.ID, key.Label, key.KeyValue, key.Scope, key.AllowedModels, key.AllowedServices,
		key.AllowedTools, key.Status, key.RPMLimit, key.AllowedGroups, key.AllowedCIDRs, key.AllowedWindows,
		key.Fingerprint, key.SuspendedAt, key.RevokedAt,
	).Scan(
		&key.ID, &key.Label, &key.KeyValue, &key.Scope, &key.AllowedModels, &key.AllowedServices, &key.AllowedTools,
		&key.Status, &key.RPMLimit, &key.AllowedGroups, &key.AllowedCIDRs, &key.AllowedWindows, &key.Fingerprint,
		&key.SuspendedAt, &key.RevokedAt, &key.CreatedAt, &key.UpdatedAt,
	)
	return key, err
}

func (s *Store) ListClientKeys(ctx context.Context) ([]ClientKey, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, label, key_value, scope, allowed_models, allowed_services, allowed_tools,
			status, rpm_limit, allowed_groups, allowed_cidrs, allowed_windows, fingerprint,
			suspended_at, revoked_at, created_at, updated_at
		FROM client_keys ORDER BY label`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ClientKey
	for rows.Next() {
		k, err := scanClientKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) GetClientKey(ctx context.Context, id string) (ClientKey, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT id, label, key_value, scope, allowed_models, allowed_services, allowed_tools,
			status, rpm_limit, allowed_groups, allowed_cidrs, allowed_windows, fingerprint,
			suspended_at, revoked_at, created_at, updated_at
		FROM client_keys WHERE id = $1`, id)
	return scanClientKey(row)
}

func (s *Store) FindClientKey(ctx context.Context, keyValue string) (ClientKey, bool, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT id, label, key_value, scope, allowed_models, allowed_services, allowed_tools,
			status, rpm_limit, allowed_groups, allowed_cidrs, allowed_windows, fingerprint,
			suspended_at, revoked_at, created_at, updated_at
		FROM client_keys WHERE key_value = $1
	`, keyValue)
	k, err := scanClientKey(row)
	if err == pgx.ErrNoRows {
		return ClientKey{}, false, nil
	}
	if err != nil {
		return ClientKey{}, false, err
	}
	return k, true, nil
}

func (s *Store) SetClientKeyStatus(ctx context.Context, id string, status KeyStatus) (ClientKey, error) {
	now := time.Now().UTC()
	var suspended, revoked *time.Time
	switch status {
	case KeySuspended:
		suspended = &now
	case KeyRevoked:
		revoked = &now
	case KeyActive:
		// clear suspension/revocation markers
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE client_keys SET
			status = $2,
			suspended_at = $3,
			revoked_at = $4,
			updated_at = NOW()
		WHERE id = $1
	`, id, status, suspended, revoked)
	if err != nil {
		return ClientKey{}, err
	}
	return s.GetClientKey(ctx, id)
}

func (s *Store) UpdateClientKeyMeta(ctx context.Context, id string, label string, scope KeyScope, rpm int, models, services, tools, groups, cidrs, windows []string) (ClientKey, error) {
	if models == nil {
		models = []string{}
	}
	if services == nil {
		services = []string{}
	}
	if tools == nil {
		tools = []string{}
	}
	if groups == nil {
		groups = []string{}
	}
	if cidrs == nil {
		cidrs = []string{}
	}
	if windows == nil {
		windows = []string{}
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE client_keys SET
			label = $2, scope = $3, rpm_limit = $4,
			allowed_models = $5, allowed_services = $6, allowed_tools = $7, allowed_groups = $8,
			allowed_cidrs = $9, allowed_windows = $10,
			updated_at = NOW()
		WHERE id = $1 AND status <> 'revoked'
	`, id, label, scope, rpm, models, services, tools, groups, cidrs, windows)
	if err != nil {
		return ClientKey{}, err
	}
	return s.GetClientKey(ctx, id)
}

func (s *Store) UpsertOIDCRoleMapping(ctx context.Context, m OIDCRoleMapping) (OIDCRoleMapping, error) {
	if m.ID == "" {
		m.ID = uuid.NewString()
	}
	m.GroupName = strings.TrimSpace(m.GroupName)
	err := s.pool.QueryRow(ctx, `
		INSERT INTO oidc_role_mappings (id, group_name, role, updated_at)
		VALUES ($1, $2, $3, NOW())
		ON CONFLICT (group_name) DO UPDATE SET
			role = EXCLUDED.role,
			updated_at = NOW()
		RETURNING id, group_name, role, created_at, updated_at
	`, m.ID, m.GroupName, m.Role).Scan(&m.ID, &m.GroupName, &m.Role, &m.CreatedAt, &m.UpdatedAt)
	return m, err
}

func (s *Store) ListOIDCRoleMappings(ctx context.Context) ([]OIDCRoleMapping, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, group_name, role, created_at, updated_at
		FROM oidc_role_mappings
		ORDER BY group_name
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OIDCRoleMapping
	for rows.Next() {
		var m OIDCRoleMapping
		if err := rows.Scan(&m.ID, &m.GroupName, &m.Role, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) DeleteOIDCRoleMapping(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM oidc_role_mappings WHERE id = $1`, id)
	return err
}

func (s *Store) UpsertLocalUser(ctx context.Context, u LocalUser) (LocalUser, error) {
	if u.ID == "" {
		u.ID = uuid.NewString()
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO local_users (id, username, password_hash, role, enabled, emergency)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (username) DO UPDATE SET
			password_hash = EXCLUDED.password_hash,
			role = EXCLUDED.role,
			enabled = EXCLUDED.enabled,
			emergency = EXCLUDED.emergency
		RETURNING id, username, password_hash, role, enabled, emergency, created_at
	`, u.ID, u.Username, u.PasswordHash, u.Role, u.Enabled, u.Emergency).Scan(
		&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.Enabled, &u.Emergency, &u.CreatedAt,
	)
	return u, err
}

func (s *Store) FindLocalUser(ctx context.Context, username string) (LocalUser, bool, error) {
	var u LocalUser
	err := s.pool.QueryRow(ctx, `
		SELECT id, username, password_hash, role, enabled, emergency, created_at
		FROM local_users WHERE username = $1
	`, username).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.Enabled, &u.Emergency, &u.CreatedAt)
	if err == pgx.ErrNoRows {
		return LocalUser{}, false, nil
	}
	if err != nil {
		return LocalUser{}, false, err
	}
	return u, true, nil
}

func (s *Store) ListLocalUsers(ctx context.Context) ([]LocalUser, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, username, password_hash, role, enabled, emergency, created_at
		FROM local_users ORDER BY username`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LocalUser
	for rows.Next() {
		var u LocalUser
		if err := rows.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.Enabled, &u.Emergency, &u.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// CountNonEmergencyLocalUsers counts regular local accounts (excludes break-glass emergency).
func (s *Store) CountNonEmergencyLocalUsers(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM local_users WHERE emergency = false
	`).Scan(&n)
	return n, err
}

// InsertBootstrapAdmin creates the first non-emergency local admin atomically.
// ok=false means bootstrap is no longer available (another admin already exists).
func (s *Store) InsertBootstrapAdmin(ctx context.Context, u LocalUser) (LocalUser, bool, error) {
	if u.ID == "" {
		u.ID = uuid.NewString()
	}
	u.Role = RoleAdmin
	u.Enabled = true
	u.Emergency = false
	err := s.pool.QueryRow(ctx, `
		INSERT INTO local_users (id, username, password_hash, role, enabled, emergency)
		SELECT $1, $2, $3, $4, $5, $6
		WHERE NOT EXISTS (SELECT 1 FROM local_users WHERE emergency = false)
		RETURNING id, username, password_hash, role, enabled, emergency, created_at
	`, u.ID, u.Username, u.PasswordHash, u.Role, u.Enabled, u.Emergency).Scan(
		&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.Enabled, &u.Emergency, &u.CreatedAt,
	)
	if err == pgx.ErrNoRows {
		return LocalUser{}, false, nil
	}
	if err != nil {
		return LocalUser{}, false, err
	}
	return u, true, nil
}

func (s *Store) AddAuditEvent(ctx context.Context, ev AuditEvent) (AuditEvent, error) {
	if ev.ID == "" {
		ev.ID = uuid.NewString()
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO audit_events (id, actor, role, action, target_type, target_id, result, detail, correlation_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		RETURNING id, created_at, actor, role, action, target_type, target_id, result, detail, correlation_id
	`, ev.ID, ev.Actor, ev.Role, ev.Action, ev.TargetType, ev.TargetID, ev.Result, ev.Detail, ev.CorrelationID).Scan(
		&ev.ID, &ev.CreatedAt, &ev.Actor, &ev.Role, &ev.Action, &ev.TargetType, &ev.TargetID, &ev.Result, &ev.Detail, &ev.CorrelationID,
	)
	return ev, err
}

func (s *Store) ListAuditEvents(ctx context.Context, limit int) ([]AuditEvent, error) {
	return s.ListAuditEventsFiltered(ctx, AuditFilter{Limit: limit})
}

// AuditFilter selects audit rows. When FleetOnly is true, only fleet_* actions are returned.
type AuditFilter struct {
	Limit         int
	FleetOnly     bool
	Actions       []string
	CorrelationID string
}

func (s *Store) ListAuditEventsFiltered(ctx context.Context, f AuditFilter) ([]AuditEvent, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 100
	}
	q := `
		SELECT id, created_at, actor, role, action, target_type, target_id, result, detail, correlation_id
		FROM audit_events`
	args := []any{}
	var where []string
	if f.FleetOnly {
		where = append(where, `action LIKE 'fleet_%'`)
	}
	if len(f.Actions) > 0 {
		where = append(where, fmt.Sprintf(`action = ANY($%d)`, len(args)+1))
		args = append(args, f.Actions)
	}
	if f.CorrelationID != "" {
		where = append(where, fmt.Sprintf(`correlation_id = $%d`, len(args)+1))
		args = append(args, f.CorrelationID)
	}
	if len(where) > 0 {
		q += ` WHERE ` + strings.Join(where, ` AND `)
	}
	q += fmt.Sprintf(` ORDER BY created_at DESC LIMIT $%d`, len(args)+1)
	args = append(args, limit)

	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEvent
	for rows.Next() {
		var ev AuditEvent
		if err := rows.Scan(&ev.ID, &ev.CreatedAt, &ev.Actor, &ev.Role, &ev.Action, &ev.TargetType, &ev.TargetID, &ev.Result, &ev.Detail, &ev.CorrelationID); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (s *Store) AddRefusalEvent(ctx context.Context, ev RefusalEvent) (RefusalEvent, error) {
	if ev.ID == "" {
		ev.ID = uuid.NewString()
	}
	if ev.HTTPStatus == 0 {
		ev.HTTPStatus = 429
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO refusal_events (id, kind, reason, key_id, key_label, public_model, service_id, host_name, http_status, correlation_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		RETURNING id, created_at, kind, reason, key_id, key_label, public_model, service_id, host_name, http_status, correlation_id
	`, ev.ID, ev.Kind, ev.Reason, ev.KeyID, ev.KeyLabel, ev.PublicModel, ev.ServiceID, ev.HostName, ev.HTTPStatus, ev.CorrelationID).Scan(
		&ev.ID, &ev.CreatedAt, &ev.Kind, &ev.Reason, &ev.KeyID, &ev.KeyLabel, &ev.PublicModel, &ev.ServiceID, &ev.HostName, &ev.HTTPStatus, &ev.CorrelationID,
	)
	return ev, err
}

type RefusalFilter struct {
	Kind          string
	KeyID         string
	Model         string
	Service       string
	Since         *time.Time
	Until         *time.Time
	Limit         int
	CorrelationID string
}

func (s *Store) ListRefusalEvents(ctx context.Context, f RefusalFilter) ([]RefusalEvent, error) {
	if f.Limit <= 0 {
		f.Limit = 200
	}
	q := `
		SELECT id, created_at, kind, reason, key_id, key_label, public_model, service_id, host_name, http_status, correlation_id
		FROM refusal_events WHERE 1=1`
	args := []any{}
	n := 1
	if f.Kind != "" {
		q += fmt.Sprintf(` AND kind = $%d`, n)
		args = append(args, f.Kind)
		n++
	}
	if f.KeyID != "" {
		q += fmt.Sprintf(` AND key_id = $%d`, n)
		args = append(args, f.KeyID)
		n++
	}
	if f.Model != "" {
		q += fmt.Sprintf(` AND public_model = $%d`, n)
		args = append(args, f.Model)
		n++
	}
	if f.Service != "" {
		q += fmt.Sprintf(` AND service_id = $%d`, n)
		args = append(args, f.Service)
		n++
	}
	if f.Since != nil {
		q += fmt.Sprintf(` AND created_at >= $%d`, n)
		args = append(args, *f.Since)
		n++
	}
	if f.Until != nil {
		q += fmt.Sprintf(` AND created_at <= $%d`, n)
		args = append(args, *f.Until)
		n++
	}
	if f.CorrelationID != "" {
		q += fmt.Sprintf(` AND correlation_id = $%d`, n)
		args = append(args, f.CorrelationID)
		n++
	}
	q += fmt.Sprintf(` ORDER BY created_at DESC LIMIT $%d`, n)
	args = append(args, f.Limit)
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RefusalEvent
	for rows.Next() {
		var ev RefusalEvent
		if err := rows.Scan(&ev.ID, &ev.CreatedAt, &ev.Kind, &ev.Reason, &ev.KeyID, &ev.KeyLabel, &ev.PublicModel, &ev.ServiceID, &ev.HostName, &ev.HTTPStatus, &ev.CorrelationID); err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (s *Store) AggregateRefusals(ctx context.Context, f RefusalFilter) ([]map[string]any, error) {
	q := `
		SELECT kind, COALESCE(NULLIF(key_label,''), key_id) AS app, public_model, service_id, COUNT(*)::int AS count
		FROM refusal_events WHERE 1=1`
	args := []any{}
	n := 1
	if f.Kind != "" {
		q += fmt.Sprintf(` AND kind = $%d`, n)
		args = append(args, f.Kind)
		n++
	}
	if f.KeyID != "" {
		q += fmt.Sprintf(` AND key_id = $%d`, n)
		args = append(args, f.KeyID)
		n++
	}
	if f.Model != "" {
		q += fmt.Sprintf(` AND public_model = $%d`, n)
		args = append(args, f.Model)
		n++
	}
	if f.Service != "" {
		q += fmt.Sprintf(` AND service_id = $%d`, n)
		args = append(args, f.Service)
		n++
	}
	if f.Since != nil {
		q += fmt.Sprintf(` AND created_at >= $%d`, n)
		args = append(args, *f.Since)
		n++
	}
	if f.Until != nil {
		q += fmt.Sprintf(` AND created_at <= $%d`, n)
		args = append(args, *f.Until)
		n++
	}
	q += ` GROUP BY kind, app, public_model, service_id ORDER BY count DESC`
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var kind, app, model, service string
		var count int
		if err := rows.Scan(&kind, &app, &model, &service, &count); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{
			"kind":         kind,
			"application":  app,
			"public_model": model,
			"service_id":   service,
			"count":        count,
		})
	}
	return out, rows.Err()
}

func scanClientKey(row scanner) (ClientKey, error) {
	var k ClientKey
	err := row.Scan(
		&k.ID, &k.Label, &k.KeyValue, &k.Scope, &k.AllowedModels, &k.AllowedServices, &k.AllowedTools,
		&k.Status, &k.RPMLimit, &k.AllowedGroups, &k.AllowedCIDRs, &k.AllowedWindows, &k.Fingerprint,
		&k.SuspendedAt, &k.RevokedAt, &k.CreatedAt, &k.UpdatedAt,
	)
	return k, err
}

func scanModels(rows pgx.Rows) ([]ModelReplica, error) {
	var out []ModelReplica
	for rows.Next() {
		var m ModelReplica
		if err := rows.Scan(&m.ID, &m.ServiceID, &m.PublicName, &m.UpstreamName, &m.Digest, &m.Engine, &m.IdentityKey, &m.LastSeenAt, &m.StaleAfter); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func scanServices(rows pgx.Rows) ([]Service, error) {
	var out []Service
	for rows.Next() {
		svc, err := scanService(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, svc)
	}
	return out, rows.Err()
}

type scanner interface {
	Scan(dest ...any) error
}

func scanService(row scanner) (Service, error) {
	var svc Service
	err := row.Scan(
		&svc.ID, &svc.HostID, &svc.Name, &svc.Kind, &svc.BaseURL, &svc.AuthHeaderName, &svc.AuthHeaderType,
		&svc.UpstreamToken, &svc.Capacity, &svc.CapacityGroupID, &svc.Weight, &svc.Priority,
		&svc.DesiredState, &svc.Health, &svc.LastProbeAt, &svc.LastProbeDetail,
		&svc.SuspendedUntil, &svc.ConsecutiveFailures, &svc.MCPProtocolVersion, &svc.CreatedAt,
		&svc.TLSSkipVerify,
	)
	return svc, err
}
