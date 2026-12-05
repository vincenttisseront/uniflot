package store

import (
	"context"
	"strings"

	"github.com/google/uuid"
)

func clampPercent(p int) int {
	if p < 0 {
		return 0
	}
	if p > 100 {
		return 100
	}
	return p
}

func (s *Store) ListShadowRoutes(ctx context.Context) ([]ShadowRoute, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, public_model, enabled, percent, candidate_service_id, updated_at
		FROM shadow_routes ORDER BY public_model`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ShadowRoute
	for rows.Next() {
		var r ShadowRoute
		if err := rows.Scan(&r.ID, &r.PublicModel, &r.Enabled, &r.Percent, &r.CandidateServiceID, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetShadowRoute(ctx context.Context, publicModel string) (ShadowRoute, bool, error) {
	publicModel = strings.TrimSpace(publicModel)
	var r ShadowRoute
	err := s.pool.QueryRow(ctx, `
		SELECT id, public_model, enabled, percent, candidate_service_id, updated_at
		FROM shadow_routes WHERE public_model = $1 OR public_model = $2
		ORDER BY CASE WHEN public_model = $1 THEN 0 ELSE 1 END
		LIMIT 1
	`, publicModel, baseModelName(publicModel)).Scan(
		&r.ID, &r.PublicModel, &r.Enabled, &r.Percent, &r.CandidateServiceID, &r.UpdatedAt,
	)
	if err != nil {
		return ShadowRoute{}, false, nil
	}
	return r, true, nil
}

func (s *Store) UpsertShadowRoute(ctx context.Context, r ShadowRoute) (ShadowRoute, error) {
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	r.PublicModel = strings.TrimSpace(r.PublicModel)
	r.Percent = clampPercent(r.Percent)
	err := s.pool.QueryRow(ctx, `
		INSERT INTO shadow_routes (id, public_model, enabled, percent, candidate_service_id, updated_at)
		VALUES ($1,$2,$3,$4,$5,NOW())
		ON CONFLICT (public_model) DO UPDATE SET
			enabled = EXCLUDED.enabled,
			percent = EXCLUDED.percent,
			candidate_service_id = EXCLUDED.candidate_service_id,
			updated_at = NOW()
		RETURNING id, public_model, enabled, percent, candidate_service_id, updated_at
	`, r.ID, r.PublicModel, r.Enabled, r.Percent, r.CandidateServiceID).Scan(
		&r.ID, &r.PublicModel, &r.Enabled, &r.Percent, &r.CandidateServiceID, &r.UpdatedAt,
	)
	return r, err
}

func (s *Store) DeleteShadowRoute(ctx context.Context, publicModel string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM shadow_routes WHERE public_model = $1`, strings.TrimSpace(publicModel))
	return err
}

func (s *Store) ListCanaryRoutes(ctx context.Context) ([]CanaryRoute, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, public_model, enabled, percent, canary_service_id, canary_upstream_name,
			COALESCE(dual_path_enabled, false), COALESCE(dual_path_percent, 100), updated_at
		FROM canary_routes ORDER BY public_model`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CanaryRoute
	for rows.Next() {
		var r CanaryRoute
		if err := rows.Scan(&r.ID, &r.PublicModel, &r.Enabled, &r.Percent, &r.CanaryServiceID, &r.CanaryUpstreamName,
			&r.DualPathEnabled, &r.DualPathPercent, &r.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetCanaryRoute(ctx context.Context, publicModel string) (CanaryRoute, bool, error) {
	publicModel = strings.TrimSpace(publicModel)
	var r CanaryRoute
	err := s.pool.QueryRow(ctx, `
		SELECT id, public_model, enabled, percent, canary_service_id, canary_upstream_name,
			COALESCE(dual_path_enabled, false), COALESCE(dual_path_percent, 100), updated_at
		FROM canary_routes WHERE public_model = $1 OR public_model = $2
		ORDER BY CASE WHEN public_model = $1 THEN 0 ELSE 1 END
		LIMIT 1
	`, publicModel, baseModelName(publicModel)).Scan(
		&r.ID, &r.PublicModel, &r.Enabled, &r.Percent, &r.CanaryServiceID, &r.CanaryUpstreamName,
		&r.DualPathEnabled, &r.DualPathPercent, &r.UpdatedAt,
	)
	if err != nil {
		return CanaryRoute{}, false, nil
	}
	return r, true, nil
}

func (s *Store) UpsertCanaryRoute(ctx context.Context, r CanaryRoute) (CanaryRoute, error) {
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	r.PublicModel = strings.TrimSpace(r.PublicModel)
	NormalizeCanaryDualPath(&r)
	r.Percent = clampPercent(r.Percent)
	err := s.pool.QueryRow(ctx, `
		INSERT INTO canary_routes (
			id, public_model, enabled, percent, canary_service_id, canary_upstream_name,
			dual_path_enabled, dual_path_percent, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NOW())
		ON CONFLICT (public_model) DO UPDATE SET
			enabled = EXCLUDED.enabled,
			percent = EXCLUDED.percent,
			canary_service_id = EXCLUDED.canary_service_id,
			canary_upstream_name = EXCLUDED.canary_upstream_name,
			dual_path_enabled = EXCLUDED.dual_path_enabled,
			dual_path_percent = EXCLUDED.dual_path_percent,
			updated_at = NOW()
		RETURNING id, public_model, enabled, percent, canary_service_id, canary_upstream_name,
			dual_path_enabled, dual_path_percent, updated_at
	`, r.ID, r.PublicModel, r.Enabled, r.Percent, r.CanaryServiceID, r.CanaryUpstreamName,
		r.DualPathEnabled, r.DualPathPercent,
	).Scan(
		&r.ID, &r.PublicModel, &r.Enabled, &r.Percent, &r.CanaryServiceID, &r.CanaryUpstreamName,
		&r.DualPathEnabled, &r.DualPathPercent, &r.UpdatedAt,
	)
	return r, err
}

func (s *Store) DeleteCanaryRoute(ctx context.Context, publicModel string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM canary_routes WHERE public_model = $1`, strings.TrimSpace(publicModel))
	return err
}

func (s *Store) AddShadowOutcome(ctx context.Context, o ShadowOutcome) (ShadowOutcome, error) {
	if o.ID == "" {
		o.ID = uuid.NewString()
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO shadow_outcomes (
			id, public_model, primary_service_id, shadow_service_id, correlation_id,
			primary_status, shadow_status, primary_latency_ms, shadow_latency_ms,
			divergent, shadow_error, detail
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		RETURNING id, created_at, public_model, primary_service_id, shadow_service_id, correlation_id,
			primary_status, shadow_status, primary_latency_ms, shadow_latency_ms, divergent, shadow_error, detail
	`, o.ID, o.PublicModel, o.PrimaryServiceID, o.ShadowServiceID, o.CorrelationID,
		o.PrimaryStatus, o.ShadowStatus, o.PrimaryLatencyMs, o.ShadowLatencyMs,
		o.Divergent, o.ShadowError, o.Detail,
	).Scan(
		&o.ID, &o.CreatedAt, &o.PublicModel, &o.PrimaryServiceID, &o.ShadowServiceID, &o.CorrelationID,
		&o.PrimaryStatus, &o.ShadowStatus, &o.PrimaryLatencyMs, &o.ShadowLatencyMs, &o.Divergent, &o.ShadowError, &o.Detail,
	)
	return o, err
}

func (s *Store) ListShadowOutcomes(ctx context.Context, publicModel string, limit int) ([]ShadowOutcome, error) {
	if limit <= 0 {
		limit = 50
	}
	q := `
		SELECT id, created_at, public_model, primary_service_id, shadow_service_id, correlation_id,
			primary_status, shadow_status, primary_latency_ms, shadow_latency_ms, divergent, shadow_error, detail
		FROM shadow_outcomes`
	args := []any{}
	if publicModel != "" {
		q += ` WHERE public_model = $1`
		args = append(args, publicModel)
	}
	q += ` ORDER BY created_at DESC LIMIT $` + itoa(len(args)+1)
	args = append(args, limit)
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ShadowOutcome
	for rows.Next() {
		var o ShadowOutcome
		if err := rows.Scan(
			&o.ID, &o.CreatedAt, &o.PublicModel, &o.PrimaryServiceID, &o.ShadowServiceID, &o.CorrelationID,
			&o.PrimaryStatus, &o.ShadowStatus, &o.PrimaryLatencyMs, &o.ShadowLatencyMs, &o.Divergent, &o.ShadowError, &o.Detail,
		); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Store) ShadowMetrics(ctx context.Context, publicModel string) (map[string]any, error) {
	q := `
		SELECT COUNT(*),
			COALESCE(SUM(CASE WHEN divergent THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN shadow_error <> '' OR shadow_status = 0 OR shadow_status >= 400 THEN 1 ELSE 0 END), 0),
			COALESCE(AVG(shadow_latency_ms), 0),
			COALESCE(AVG(primary_latency_ms), 0)
		FROM shadow_outcomes`
	args := []any{}
	if publicModel != "" {
		q += ` WHERE public_model = $1`
		args = append(args, publicModel)
	}
	var total, divergent, errors int
	var avgShadow, avgPrimary float64
	err := s.pool.QueryRow(ctx, q, args...).Scan(&total, &divergent, &errors, &avgShadow, &avgPrimary)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"total":              total,
		"divergent":          divergent,
		"errors":             errors,
		"avg_shadow_ms":      avgShadow,
		"avg_primary_ms":     avgPrimary,
		"divergence_rate":    rate(divergent, total),
		"error_rate":         rate(errors, total),
	}, nil
}

func (s *Store) AddCanaryOutcome(ctx context.Context, o CanaryOutcome) (CanaryOutcome, error) {
	if o.ID == "" {
		o.ID = uuid.NewString()
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO canary_outcomes (
			id, public_model, canary, service_id, upstream_name, correlation_id,
			http_status, latency_ms, error, detail
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		RETURNING id, created_at, public_model, canary, service_id, upstream_name, correlation_id,
			http_status, latency_ms, error, detail
	`, o.ID, o.PublicModel, o.Canary, o.ServiceID, o.UpstreamName, o.CorrelationID,
		o.HTTPStatus, o.LatencyMs, o.Error, o.Detail,
	).Scan(
		&o.ID, &o.CreatedAt, &o.PublicModel, &o.Canary, &o.ServiceID, &o.UpstreamName, &o.CorrelationID,
		&o.HTTPStatus, &o.LatencyMs, &o.Error, &o.Detail,
	)
	return o, err
}

func (s *Store) ListCanaryOutcomes(ctx context.Context, publicModel string, limit int) ([]CanaryOutcome, error) {
	if limit <= 0 {
		limit = 50
	}
	q := `
		SELECT id, created_at, public_model, canary, service_id, upstream_name, correlation_id,
			http_status, latency_ms, error, detail
		FROM canary_outcomes`
	args := []any{}
	if publicModel != "" {
		q += ` WHERE public_model = $1`
		args = append(args, publicModel)
	}
	q += ` ORDER BY created_at DESC LIMIT $` + itoa(len(args)+1)
	args = append(args, limit)
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CanaryOutcome
	for rows.Next() {
		var o CanaryOutcome
		if err := rows.Scan(
			&o.ID, &o.CreatedAt, &o.PublicModel, &o.Canary, &o.ServiceID, &o.UpstreamName, &o.CorrelationID,
			&o.HTTPStatus, &o.LatencyMs, &o.Error, &o.Detail,
		); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Store) CanaryMetrics(ctx context.Context, publicModel string) (map[string]any, error) {
	q := `
		SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN canary THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN NOT canary THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN canary AND (error <> '' OR http_status = 0 OR http_status >= 400) THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN NOT canary AND (error <> '' OR http_status = 0 OR http_status >= 400) THEN 1 ELSE 0 END), 0),
			COALESCE(AVG(CASE WHEN canary THEN latency_ms END), 0),
			COALESCE(AVG(CASE WHEN NOT canary THEN latency_ms END), 0)
		FROM canary_outcomes`
	args := []any{}
	if publicModel != "" {
		q += ` WHERE public_model = $1`
		args = append(args, publicModel)
	}
	var total, canaryN, baselineN, canaryErr, baselineErr int
	var avgCanary, avgBaseline float64
	err := s.pool.QueryRow(ctx, q, args...).Scan(
		&total, &canaryN, &baselineN, &canaryErr, &baselineErr, &avgCanary, &avgBaseline,
	)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"total":             total,
		"canary":            canaryN,
		"baseline":          baselineN,
		"canary_errors":     canaryErr,
		"baseline_errors":   baselineErr,
		"avg_canary_ms":     avgCanary,
		"avg_baseline_ms":   avgBaseline,
		"canary_error_rate": rate(canaryErr, canaryN),
		"baseline_error_rate": rate(baselineErr, baselineN),
		"canary_share":      rate(canaryN, total),
	}, nil
}

func baseModelName(name string) string {
	name = strings.TrimSpace(strings.ToLower(name))
	if i := strings.IndexByte(name, ':'); i >= 0 {
		return name[:i]
	}
	return name
}

func rate(n, d int) float64 {
	if d <= 0 {
		return 0
	}
	return float64(n) / float64(d)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [16]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
