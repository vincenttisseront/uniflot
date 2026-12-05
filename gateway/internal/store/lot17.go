package store

import (
	"context"
	"strings"

	"github.com/google/uuid"
)

func (s *Store) ListWebhookEndpoints(ctx context.Context) ([]WebhookEndpoint, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, created_at, updated_at, label, url, secret, events, enabled,
			last_status, last_error, last_delivered_at
		FROM webhook_endpoints
		ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WebhookEndpoint
	for rows.Next() {
		ep, err := scanWebhookEndpoint(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ep)
	}
	return out, rows.Err()
}

func (s *Store) GetWebhookEndpoint(ctx context.Context, id string) (WebhookEndpoint, error) {
	row := s.pool.QueryRow(ctx, `
		SELECT id, created_at, updated_at, label, url, secret, events, enabled,
			last_status, last_error, last_delivered_at
		FROM webhook_endpoints WHERE id = $1`, strings.TrimSpace(id))
	return scanWebhookEndpoint(row)
}

func (s *Store) CreateWebhookEndpoint(ctx context.Context, ep WebhookEndpoint) (WebhookEndpoint, error) {
	if ep.ID == "" {
		ep.ID = uuid.NewString()
	}
	if ep.Events == nil {
		ep.Events = []string{}
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO webhook_endpoints (id, label, url, secret, events, enabled)
		VALUES ($1,$2,$3,$4,$5,$6)
		RETURNING id, created_at, updated_at, label, url, secret, events, enabled,
			last_status, last_error, last_delivered_at
	`, ep.ID, ep.Label, ep.URL, ep.Secret, ep.Events, ep.Enabled).Scan(
		&ep.ID, &ep.CreatedAt, &ep.UpdatedAt, &ep.Label, &ep.URL, &ep.Secret, &ep.Events,
		&ep.Enabled, &ep.LastStatus, &ep.LastError, &ep.LastDeliveredAt,
	)
	return ep, err
}

func (s *Store) UpdateWebhookEndpoint(ctx context.Context, ep WebhookEndpoint) (WebhookEndpoint, error) {
	if ep.Events == nil {
		ep.Events = []string{}
	}
	err := s.pool.QueryRow(ctx, `
		UPDATE webhook_endpoints SET
			label = $2, url = $3, secret = $4, events = $5, enabled = $6, updated_at = NOW()
		WHERE id = $1
		RETURNING id, created_at, updated_at, label, url, secret, events, enabled,
			last_status, last_error, last_delivered_at
	`, ep.ID, ep.Label, ep.URL, ep.Secret, ep.Events, ep.Enabled).Scan(
		&ep.ID, &ep.CreatedAt, &ep.UpdatedAt, &ep.Label, &ep.URL, &ep.Secret, &ep.Events,
		&ep.Enabled, &ep.LastStatus, &ep.LastError, &ep.LastDeliveredAt,
	)
	return ep, err
}

func (s *Store) DeleteWebhookEndpoint(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM webhook_endpoints WHERE id = $1`, strings.TrimSpace(id))
	return err
}

func (s *Store) RecordWebhookDelivery(ctx context.Context, d WebhookDelivery) (WebhookDelivery, error) {
	if d.ID == "" {
		d.ID = uuid.NewString()
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO webhook_deliveries (id, endpoint_id, event_id, event_type, http_status, success, error, duration_ms)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		RETURNING id, created_at, endpoint_id, event_id, event_type, http_status, success, error, duration_ms
	`, d.ID, d.EndpointID, d.EventID, d.EventType, d.HTTPStatus, d.Success, d.Error, d.DurationMs).Scan(
		&d.ID, &d.CreatedAt, &d.EndpointID, &d.EventID, &d.EventType, &d.HTTPStatus, &d.Success, &d.Error, &d.DurationMs,
	)
	return d, err
}

func (s *Store) TouchWebhookEndpoint(ctx context.Context, id string, status int, errMsg string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE webhook_endpoints SET
			last_status = $2,
			last_error = $3,
			last_delivered_at = NOW(),
			updated_at = NOW()
		WHERE id = $1`, strings.TrimSpace(id), status, errMsg)
	return err
}

func (s *Store) ListWebhookDeliveries(ctx context.Context, endpointID string, limit int) ([]WebhookDelivery, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, created_at, endpoint_id, event_id, event_type, http_status, success, error, duration_ms
		FROM webhook_deliveries
		WHERE ($1 = '' OR endpoint_id = $1)
		ORDER BY created_at DESC
		LIMIT $2`, strings.TrimSpace(endpointID), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WebhookDelivery
	for rows.Next() {
		var d WebhookDelivery
		if err := rows.Scan(
			&d.ID, &d.CreatedAt, &d.EndpointID, &d.EventID, &d.EventType,
			&d.HTTPStatus, &d.Success, &d.Error, &d.DurationMs,
		); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

type webhookScanner interface {
	Scan(dest ...any) error
}

func scanWebhookEndpoint(row webhookScanner) (WebhookEndpoint, error) {
	var ep WebhookEndpoint
	err := row.Scan(
		&ep.ID, &ep.CreatedAt, &ep.UpdatedAt, &ep.Label, &ep.URL, &ep.Secret, &ep.Events,
		&ep.Enabled, &ep.LastStatus, &ep.LastError, &ep.LastDeliveredAt,
	)
	if ep.Events == nil {
		ep.Events = []string{}
	}
	return ep, err
}

// HasWebhookSecret reports whether a secret is stored (for JSON views).
func (ep WebhookEndpoint) HasSecret() bool {
	return strings.TrimSpace(ep.Secret) != ""
}
