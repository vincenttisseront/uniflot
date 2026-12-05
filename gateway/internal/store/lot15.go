package store

import (
	"context"
	"math"
	"sort"
	"strings"

	"github.com/google/uuid"
)

func (s *Store) AddCanaryPerfOutcome(ctx context.Context, o CanaryPerfOutcome) (CanaryPerfOutcome, error) {
	if o.ID == "" {
		o.ID = uuid.NewString()
	}
	o.GapMs = o.CanaryLatencyMs - o.BaselineLatencyMs
	err := s.pool.QueryRow(ctx, `
		INSERT INTO canary_perf_outcomes (
			id, public_model, baseline_service_id, canary_service_id, canary_upstream_name, correlation_id,
			baseline_status, canary_status, baseline_latency_ms, canary_latency_ms, gap_ms, canary_error, detail
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		RETURNING id, created_at, public_model, baseline_service_id, canary_service_id, canary_upstream_name, correlation_id,
			baseline_status, canary_status, baseline_latency_ms, canary_latency_ms, gap_ms, canary_error, detail
	`, o.ID, o.PublicModel, o.BaselineServiceID, o.CanaryServiceID, o.CanaryUpstreamName, o.CorrelationID,
		o.BaselineStatus, o.CanaryStatus, o.BaselineLatencyMs, o.CanaryLatencyMs, o.GapMs, o.CanaryError, o.Detail,
	).Scan(
		&o.ID, &o.CreatedAt, &o.PublicModel, &o.BaselineServiceID, &o.CanaryServiceID, &o.CanaryUpstreamName, &o.CorrelationID,
		&o.BaselineStatus, &o.CanaryStatus, &o.BaselineLatencyMs, &o.CanaryLatencyMs, &o.GapMs, &o.CanaryError, &o.Detail,
	)
	return o, err
}

func (s *Store) ListCanaryPerfOutcomes(ctx context.Context, publicModel string, limit int) ([]CanaryPerfOutcome, error) {
	if limit <= 0 {
		limit = 50
	}
	q := `
		SELECT id, created_at, public_model, baseline_service_id, canary_service_id, canary_upstream_name, correlation_id,
			baseline_status, canary_status, baseline_latency_ms, canary_latency_ms, gap_ms, canary_error, detail
		FROM canary_perf_outcomes`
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
	var out []CanaryPerfOutcome
	for rows.Next() {
		var o CanaryPerfOutcome
		if err := rows.Scan(
			&o.ID, &o.CreatedAt, &o.PublicModel, &o.BaselineServiceID, &o.CanaryServiceID, &o.CanaryUpstreamName, &o.CorrelationID,
			&o.BaselineStatus, &o.CanaryStatus, &o.BaselineLatencyMs, &o.CanaryLatencyMs, &o.GapMs, &o.CanaryError, &o.Detail,
		); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// CanaryPerfMetrics returns latency gap stats used before promoting canary traffic.
func (s *Store) CanaryPerfMetrics(ctx context.Context, publicModel string) (map[string]any, error) {
	q := `
		SELECT baseline_latency_ms, canary_latency_ms, gap_ms,
			CASE WHEN canary_error <> '' OR canary_status = 0 OR canary_status >= 400 THEN 1 ELSE 0 END AS err
		FROM canary_perf_outcomes`
	args := []any{}
	if publicModel != "" {
		q += ` WHERE public_model = $1`
		args = append(args, publicModel)
	}
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var gaps, base, canary []float64
	errors := 0
	for rows.Next() {
		var b, c, g, e int
		if err := rows.Scan(&b, &c, &g, &e); err != nil {
			return nil, err
		}
		base = append(base, float64(b))
		canary = append(canary, float64(c))
		gaps = append(gaps, float64(g))
		errors += e
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	total := len(gaps)
	rec := "insufficient_samples"
	gapP95 := percentileFloat(gaps, 0.95)
	if total >= 5 {
		if errors > 0 && float64(errors)/float64(total) > 0.05 {
			rec = "hold_high_errors"
		} else if gapP95 <= 50 {
			rec = "ready_to_promote"
		} else if gapP95 <= 200 {
			rec = "promote_with_caution"
		} else {
			rec = "hold_latency_regression"
		}
	}
	return map[string]any{
		"total":               total,
		"errors":              errors,
		"error_rate":          rate(errors, total),
		"gap_ms_p50":          percentileFloat(gaps, 0.50),
		"gap_ms_p95":          gapP95,
		"baseline_ms_p50":     percentileFloat(base, 0.50),
		"baseline_ms_p95":     percentileFloat(base, 0.95),
		"canary_ms_p50":       percentileFloat(canary, 0.50),
		"canary_ms_p95":       percentileFloat(canary, 0.95),
		"avg_gap_ms":          avgFloat(gaps),
		"recommendation":      rec,
		"privacy":             "Pas de prompts — latences A/B uniquement.",
	}, nil
}

func percentileFloat(vals []float64, p float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]float64(nil), vals...)
	sort.Float64s(cp)
	if p <= 0 {
		return cp[0]
	}
	if p >= 1 {
		return cp[len(cp)-1]
	}
	idx := int(math.Ceil(p*float64(len(cp)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return cp[idx]
}

func avgFloat(vals []float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	var sum float64
	for _, v := range vals {
		sum += v
	}
	return sum / float64(len(vals))
}

// NormalizeCanaryDualPath clamps dual-path fields (shared by store upsert + admin).
func NormalizeCanaryDualPath(r *CanaryRoute) {
	if r == nil {
		return
	}
	r.DualPathPercent = clampPercent(r.DualPathPercent)
	if r.DualPathPercent == 0 && r.DualPathEnabled {
		r.DualPathPercent = 100
	}
	r.CanaryUpstreamName = strings.TrimSpace(r.CanaryUpstreamName)
}
