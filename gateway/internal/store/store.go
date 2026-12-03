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
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(migrationsPath, e.Name()))
		if err != nil {
			return err
		}
		if _, err := s.pool.Exec(ctx, string(b)); err != nil {
			return fmt.Errorf("migration %s: %w", e.Name(), err)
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
	err := s.pool.QueryRow(ctx, `
		INSERT INTO services (
			id, host_id, name, kind, base_url, auth_header_name, auth_header_type,
			upstream_token, capacity, desired_state, health, last_probe_at, last_probe_detail
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		ON CONFLICT (host_id, name) DO UPDATE SET
			base_url = EXCLUDED.base_url,
			auth_header_name = EXCLUDED.auth_header_name,
			auth_header_type = EXCLUDED.auth_header_type,
			upstream_token = EXCLUDED.upstream_token,
			capacity = EXCLUDED.capacity
		RETURNING id, host_id, name, kind, base_url, auth_header_name, auth_header_type,
			upstream_token, capacity, desired_state, health, last_probe_at, last_probe_detail, created_at
	`, svc.ID, svc.HostID, svc.Name, svc.Kind, svc.BaseURL, svc.AuthHeaderName, svc.AuthHeaderType,
		svc.UpstreamToken, svc.Capacity, svc.DesiredState, svc.Health, svc.LastProbeAt, svc.LastProbeDetail,
	).Scan(
		&svc.ID, &svc.HostID, &svc.Name, &svc.Kind, &svc.BaseURL, &svc.AuthHeaderName, &svc.AuthHeaderType,
		&svc.UpstreamToken, &svc.Capacity, &svc.DesiredState, &svc.Health, &svc.LastProbeAt, &svc.LastProbeDetail, &svc.CreatedAt,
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
			upstream_token, capacity, desired_state, health, last_probe_at, last_probe_detail, created_at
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
			upstream_token, capacity, desired_state, health, last_probe_at, last_probe_detail, created_at
		FROM services WHERE id = $1`, id)
	return scanService(row)
}

func (s *Store) GetServiceByHostAndName(ctx context.Context, hostName, serviceName string) (Service, Host, error) {
	var svc Service
	var host Host
	err := s.pool.QueryRow(ctx, `
		SELECT s.id, s.host_id, s.name, s.kind, s.base_url, s.auth_header_name, s.auth_header_type,
			s.upstream_token, s.capacity, s.desired_state, s.health, s.last_probe_at, s.last_probe_detail, s.created_at,
			h.id, h.name, h.created_at
		FROM services s
		JOIN hosts h ON h.id = s.host_id
		WHERE h.name = $1 AND s.name = $2
	`, hostName, serviceName).Scan(
		&svc.ID, &svc.HostID, &svc.Name, &svc.Kind, &svc.BaseURL, &svc.AuthHeaderName, &svc.AuthHeaderType,
		&svc.UpstreamToken, &svc.Capacity, &svc.DesiredState, &svc.Health, &svc.LastProbeAt, &svc.LastProbeDetail, &svc.CreatedAt,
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
		if _, err := tx.Exec(ctx, `
			INSERT INTO model_replicas (id, service_id, public_name, upstream_name, digest, last_seen_at)
			VALUES ($1,$2,$3,$4,$5,$6)
		`, m.ID, serviceID, m.PublicName, m.UpstreamName, m.Digest, m.LastSeenAt); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) ListModels(ctx context.Context) ([]ModelReplica, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, service_id, public_name, upstream_name, digest, last_seen_at
		FROM model_replicas ORDER BY public_name, service_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ModelReplica
	for rows.Next() {
		var m ModelReplica
		if err := rows.Scan(&m.ID, &m.ServiceID, &m.PublicName, &m.UpstreamName, &m.Digest, &m.LastSeenAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) ListModelsForService(ctx context.Context, serviceID string) ([]ModelReplica, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, service_id, public_name, upstream_name, digest, last_seen_at
		FROM model_replicas WHERE service_id = $1 ORDER BY public_name`, serviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ModelReplica
	for rows.Next() {
		var m ModelReplica
		if err := rows.Scan(&m.ID, &m.ServiceID, &m.PublicName, &m.UpstreamName, &m.Digest, &m.LastSeenAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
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
		&svc.UpstreamToken, &svc.Capacity, &svc.DesiredState, &svc.Health, &svc.LastProbeAt, &svc.LastProbeDetail, &svc.CreatedAt,
	)
	return svc, err
}
