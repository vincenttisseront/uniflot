package store

import (
	"context"
	"strings"

	"github.com/google/uuid"
)

func (s *Store) ListWarmPins(ctx context.Context) ([]WarmPin, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, service_id, upstream_name, pinned_by, created_at
		FROM warm_pins ORDER BY service_id, upstream_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WarmPin
	for rows.Next() {
		var p WarmPin
		if err := rows.Scan(&p.ID, &p.ServiceID, &p.UpstreamName, &p.PinnedBy, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) ListWarmPinsForService(ctx context.Context, serviceID string) ([]WarmPin, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, service_id, upstream_name, pinned_by, created_at
		FROM warm_pins WHERE service_id = $1 ORDER BY upstream_name`, serviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WarmPin
	for rows.Next() {
		var p WarmPin
		if err := rows.Scan(&p.ID, &p.ServiceID, &p.UpstreamName, &p.PinnedBy, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) UpsertWarmPin(ctx context.Context, serviceID, upstreamName, pinnedBy string) (WarmPin, error) {
	serviceID = strings.TrimSpace(serviceID)
	upstreamName = strings.TrimSpace(upstreamName)
	var p WarmPin
	err := s.pool.QueryRow(ctx, `
		INSERT INTO warm_pins (id, service_id, upstream_name, pinned_by, created_at)
		VALUES ($1, $2, $3, $4, NOW())
		ON CONFLICT (service_id, upstream_name) DO UPDATE SET
			pinned_by = EXCLUDED.pinned_by
		RETURNING id, service_id, upstream_name, pinned_by, created_at
	`, uuid.NewString(), serviceID, upstreamName, strings.TrimSpace(pinnedBy)).Scan(
		&p.ID, &p.ServiceID, &p.UpstreamName, &p.PinnedBy, &p.CreatedAt,
	)
	return p, err
}

func (s *Store) DeleteWarmPin(ctx context.Context, serviceID, upstreamName string) error {
	_, err := s.pool.Exec(ctx, `
		DELETE FROM warm_pins WHERE service_id = $1 AND upstream_name = $2
	`, strings.TrimSpace(serviceID), strings.TrimSpace(upstreamName))
	return err
}

func (s *Store) DeleteWarmPinByID(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM warm_pins WHERE id = $1`, strings.TrimSpace(id))
	return err
}

// WarmDesiredModels picks pinned models first, then fills up to size from available upstream names.
func WarmDesiredModels(pins []WarmPin, available []string, size int) []string {
	if size <= 0 {
		size = 2
	}
	seen := map[string]struct{}{}
	var out []string
	for _, p := range pins {
		name := strings.TrimSpace(p.UpstreamName)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
		if len(out) >= size {
			return out
		}
	}
	for _, name := range available {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
		if len(out) >= size {
			break
		}
	}
	return out
}
