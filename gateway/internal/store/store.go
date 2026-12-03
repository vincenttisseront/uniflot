package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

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
	id := uuid.NewString()
	var h Host
	err := s.pool.QueryRow(ctx, `
		INSERT INTO hosts (id, name) VALUES ($1, $2)
		ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name
		RETURNING id, name, created_at
	`, id, name).Scan(&h.ID, &h.Name, &h.CreatedAt)
	return h, err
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
			suspended_until, consecutive_failures, mcp_protocol_version
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)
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
			mcp_protocol_version = COALESCE(NULLIF(EXCLUDED.mcp_protocol_version, ''), services.mcp_protocol_version)
		RETURNING id, host_id, name, kind, base_url, auth_header_name, auth_header_type,
			upstream_token, capacity, capacity_group_id, weight, priority,
			desired_state, health, last_probe_at, last_probe_detail,
			suspended_until, consecutive_failures, mcp_protocol_version, created_at
	`, svc.ID, svc.HostID, svc.Name, svc.Kind, svc.BaseURL, svc.AuthHeaderName, svc.AuthHeaderType,
		svc.UpstreamToken, svc.Capacity, svc.CapacityGroupID, svc.Weight, svc.Priority,
		svc.DesiredState, svc.Health, svc.LastProbeAt, svc.LastProbeDetail,
		svc.SuspendedUntil, svc.ConsecutiveFailures, svc.MCPProtocolVersion,
	).Scan(
		&svc.ID, &svc.HostID, &svc.Name, &svc.Kind, &svc.BaseURL, &svc.AuthHeaderName, &svc.AuthHeaderType,
		&svc.UpstreamToken, &svc.Capacity, &svc.CapacityGroupID, &svc.Weight, &svc.Priority,
		&svc.DesiredState, &svc.Health, &svc.LastProbeAt, &svc.LastProbeDetail,
		&svc.SuspendedUntil, &svc.ConsecutiveFailures, &svc.MCPProtocolVersion, &svc.CreatedAt,
	)
	return svc, err
}

func (s *Store) ListHosts(ctx context.Context) ([]Host, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, name, created_at FROM hosts ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Host
	for rows.Next() {
		var h Host
		if err := rows.Scan(&h.ID, &h.Name, &h.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Store) ListServices(ctx context.Context) ([]Service, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, host_id, name, kind, base_url, auth_header_name, auth_header_type,
			upstream_token, capacity, capacity_group_id, weight, priority,
			desired_state, health, last_probe_at, last_probe_detail,
			suspended_until, consecutive_failures, mcp_protocol_version, created_at
		FROM services ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanServices(rows)
}

func (s *Store) GetService(ctx context.Context, id string) (Service, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT id, host_id, name, kind, base_url, auth_header_name, auth_header_type,
			upstream_token, capacity, capacity_group_id, weight, priority,
			desired_state, health, last_probe_at, last_probe_detail,
			suspended_until, consecutive_failures, mcp_protocol_version, created_at
		FROM services WHERE id = $1`, id)
	return scanService(row)
}

func (s *Store) ListMCPServices(ctx context.Context) ([]Service, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, host_id, name, kind, base_url, auth_header_name, auth_header_type,
			upstream_token, capacity, capacity_group_id, weight, priority,
			desired_state, health, last_probe_at, last_probe_detail,
			suspended_until, consecutive_failures, mcp_protocol_version, created_at
		FROM services WHERE kind = 'mcp' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanServices(rows)
}

func (s *Store) GetMCPServiceByName(ctx context.Context, name string) (Service, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT id, host_id, name, kind, base_url, auth_header_name, auth_header_type,
			upstream_token, capacity, capacity_group_id, weight, priority,
			desired_state, health, last_probe_at, last_probe_detail,
			suspended_until, consecutive_failures, mcp_protocol_version, created_at
		FROM services WHERE kind = 'mcp' AND name = $1`, name)
	return scanService(row)
}

func (s *Store) UpdateMCPProtocolVersion(ctx context.Context, id, version string) error {
	_, err := s.pool.Exec(ctx, `UPDATE services SET mcp_protocol_version = $2 WHERE id = $1`, id, version)
	return err
}

func (s *Store) GetServiceByHostAndName(ctx context.Context, hostName, serviceName string) (Service, Host, error) {
	var svc Service
	var host Host
	err := s.pool.QueryRow(ctx, `
		SELECT s.id, s.host_id, s.name, s.kind, s.base_url, s.auth_header_name, s.auth_header_type,
			s.upstream_token, s.capacity, s.capacity_group_id, s.weight, s.priority,
			s.desired_state, s.health, s.last_probe_at, s.last_probe_detail,
			s.suspended_until, s.consecutive_failures, s.mcp_protocol_version, s.created_at,
			h.id, h.name, h.created_at
		FROM services s
		JOIN hosts h ON h.id = s.host_id
		WHERE h.name = $1 AND s.name = $2
	`, hostName, serviceName).Scan(
		&svc.ID, &svc.HostID, &svc.Name, &svc.Kind, &svc.BaseURL, &svc.AuthHeaderName, &svc.AuthHeaderType,
		&svc.UpstreamToken, &svc.Capacity, &svc.CapacityGroupID, &svc.Weight, &svc.Priority,
		&svc.DesiredState, &svc.Health, &svc.LastProbeAt, &svc.LastProbeDetail,
		&svc.SuspendedUntil, &svc.ConsecutiveFailures, &svc.MCPProtocolVersion, &svc.CreatedAt,
		&host.ID, &host.Name, &host.CreatedAt,
	)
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
		SELECT id, routing_policy, inventory_ttl_seconds, queue_wait_ms, queue_max, updated_at
		FROM fleet_settings WHERE id = 'default'
	`).Scan(&fs.ID, &fs.RoutingPolicy, &fs.InventoryTTLSeconds, &fs.QueueWaitMs, &fs.QueueMax, &fs.UpdatedAt)
	if err != nil {
		return FleetSettings{
			ID:                  "default",
			RoutingPolicy:       PolicyMinLoad,
			InventoryTTLSeconds: DefaultInventoryTTLSeconds,
		}, err
	}
	return fs, nil
}

func (s *Store) UpdateFleetSettings(ctx context.Context, fs FleetSettings) (FleetSettings, error) {
	if fs.RoutingPolicy == "" {
		fs.RoutingPolicy = PolicyMinLoad
	}
	if fs.InventoryTTLSeconds <= 0 {
		fs.InventoryTTLSeconds = DefaultInventoryTTLSeconds
	}
	err := s.pool.QueryRow(ctx, `
		UPDATE fleet_settings SET
			routing_policy = $1,
			inventory_ttl_seconds = $2,
			queue_wait_ms = $3,
			queue_max = $4,
			updated_at = NOW()
		WHERE id = 'default'
		RETURNING id, routing_policy, inventory_ttl_seconds, queue_wait_ms, queue_max, updated_at
	`, fs.RoutingPolicy, fs.InventoryTTLSeconds, fs.QueueWaitMs, fs.QueueMax).Scan(
		&fs.ID, &fs.RoutingPolicy, &fs.InventoryTTLSeconds, &fs.QueueWaitMs, &fs.QueueMax, &fs.UpdatedAt,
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
	if key.AllowedModels == nil {
		key.AllowedModels = []string{}
	}
	if key.AllowedServices == nil {
		key.AllowedServices = []string{}
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO client_keys (id, label, key_value, scope, allowed_models, allowed_services)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (key_value) DO UPDATE SET
			label = EXCLUDED.label,
			scope = EXCLUDED.scope,
			allowed_models = EXCLUDED.allowed_models,
			allowed_services = EXCLUDED.allowed_services
		RETURNING id, label, key_value, scope, allowed_models, allowed_services, created_at
	`, key.ID, key.Label, key.KeyValue, key.Scope, key.AllowedModels, key.AllowedServices).Scan(
		&key.ID, &key.Label, &key.KeyValue, &key.Scope, &key.AllowedModels, &key.AllowedServices, &key.CreatedAt,
	)
	return key, err
}

func (s *Store) ListClientKeys(ctx context.Context) ([]ClientKey, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, label, key_value, scope, allowed_models, allowed_services, created_at FROM client_keys ORDER BY label`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ClientKey
	for rows.Next() {
		var k ClientKey
		if err := rows.Scan(&k.ID, &k.Label, &k.KeyValue, &k.Scope, &k.AllowedModels, &k.AllowedServices, &k.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) FindClientKey(ctx context.Context, keyValue string) (ClientKey, bool, error) {
	var k ClientKey
	err := s.pool.QueryRow(ctx, `
		SELECT id, label, key_value, scope, allowed_models, allowed_services, created_at
		FROM client_keys WHERE key_value = $1
	`, keyValue).Scan(&k.ID, &k.Label, &k.KeyValue, &k.Scope, &k.AllowedModels, &k.AllowedServices, &k.CreatedAt)
	if err == pgx.ErrNoRows {
		return ClientKey{}, false, nil
	}
	if err != nil {
		return ClientKey{}, false, err
	}
	return k, true, nil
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
	)
	return svc, err
}
