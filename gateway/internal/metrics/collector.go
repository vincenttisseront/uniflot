// Package metrics provides per-API-key TTFT and tokens/s reservoirs with
// Prometheus text and lightweight OTel JSON export (lot 15 / innovation #9).
package metrics

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

const defaultSampleSize = 512

// Observation is one completed inference sample for a client key.
type Observation struct {
	KeyID        string
	KeyLabel     string
	PublicModel  string
	TTFTMs       float64
	TokensPerSec float64
	Streaming    bool
}

// KeySnapshot holds p50/p95 summaries for one key.
type KeySnapshot struct {
	KeyID            string  `json:"key_id"`
	KeyLabel         string  `json:"key_label"`
	Samples          int     `json:"samples"`
	TTFTMsP50        float64 `json:"ttft_ms_p50"`
	TTFTMsP95        float64 `json:"ttft_ms_p95"`
	TokensPerSecP50  float64 `json:"tokens_per_sec_p50"`
	TokensPerSecP95  float64 `json:"tokens_per_sec_p95"`
	TTFTSamples      int     `json:"ttft_samples"`
	TokensPerSecN    int     `json:"tokens_per_sec_samples"`
}

// Registry is an in-process sliding reservoir of TTFT / tokens-per-second samples.
type Registry struct {
	mu         sync.RWMutex
	enabled    bool
	sampleSize int
	keys       map[string]*keySeries
}

type keySeries struct {
	keyID    string
	keyLabel string
	ttft     []float64
	tps      []float64
	ttftIdx  int
	tpsIdx   int
	ttftFull bool
	tpsFull  bool
}

// New creates a metrics registry (enabled by default).
func New(sampleSize int) *Registry {
	if sampleSize <= 0 {
		sampleSize = defaultSampleSize
	}
	return &Registry{
		enabled:    true,
		sampleSize: sampleSize,
		keys:       map[string]*keySeries{},
	}
}

func (r *Registry) SetEnabled(on bool) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.enabled = on
	r.mu.Unlock()
}

func (r *Registry) Enabled() bool {
	if r == nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.enabled
}

func (r *Registry) SetSampleSize(n int) {
	if r == nil {
		return
	}
	if n <= 0 {
		n = defaultSampleSize
	}
	r.mu.Lock()
	r.sampleSize = n
	r.mu.Unlock()
}

// Observe records one sample. No-op when disabled or key empty.
func (r *Registry) Observe(o Observation) {
	if r == nil || o.KeyID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.enabled {
		return
	}
	s := r.keys[o.KeyID]
	if s == nil {
		s = &keySeries{
			keyID:    o.KeyID,
			keyLabel: o.KeyLabel,
			ttft:     make([]float64, r.sampleSize),
			tps:      make([]float64, r.sampleSize),
		}
		r.keys[o.KeyID] = s
	}
	if o.KeyLabel != "" {
		s.keyLabel = o.KeyLabel
	}
	if o.TTFTMs > 0 {
		s.ttft[s.ttftIdx] = o.TTFTMs
		s.ttftIdx = (s.ttftIdx + 1) % len(s.ttft)
		if s.ttftIdx == 0 {
			s.ttftFull = true
		}
	}
	if o.TokensPerSec > 0 {
		s.tps[s.tpsIdx] = o.TokensPerSec
		s.tpsIdx = (s.tpsIdx + 1) % len(s.tps)
		if s.tpsIdx == 0 {
			s.tpsFull = true
		}
	}
}

// Snapshot returns per-key p50/p95 for admin JSON.
func (r *Registry) Snapshot() []KeySnapshot {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]KeySnapshot, 0, len(r.keys))
	for _, s := range r.keys {
		ttft := s.ttftValues()
		tps := s.tpsValues()
		out = append(out, KeySnapshot{
			KeyID:           s.keyID,
			KeyLabel:        s.keyLabel,
			Samples:         max(len(ttft), len(tps)),
			TTFTMsP50:       percentile(ttft, 0.50),
			TTFTMsP95:       percentile(ttft, 0.95),
			TokensPerSecP50: percentile(tps, 0.50),
			TokensPerSecP95: percentile(tps, 0.95),
			TTFTSamples:     len(ttft),
			TokensPerSecN:   len(tps),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].KeyID < out[j].KeyID
	})
	return out
}

func (s *keySeries) ttftValues() []float64 {
	n := s.ttftIdx
	if s.ttftFull {
		n = len(s.ttft)
	}
	return append([]float64(nil), s.ttft[:n]...)
}

func (s *keySeries) tpsValues() []float64 {
	n := s.tpsIdx
	if s.tpsFull {
		n = len(s.tps)
	}
	return append([]float64(nil), s.tps[:n]...)
}

func percentile(vals []float64, p float64) float64 {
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

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// WritePrometheus writes Prometheus text exposition.
func (r *Registry) WritePrometheus(w io.Writer) error {
	snaps := r.Snapshot()
	enabled := r.Enabled()
	var b strings.Builder
	b.WriteString("# HELP uniflot_metrics_enabled 1 when per-key TTFT/tokens metrics are collected\n")
	b.WriteString("# TYPE uniflot_metrics_enabled gauge\n")
	if enabled {
		b.WriteString("uniflot_metrics_enabled 1\n")
	} else {
		b.WriteString("uniflot_metrics_enabled 0\n")
	}
	b.WriteString("# HELP uniflot_ttft_milliseconds Time to first token (or end-to-end for non-stream)\n")
	b.WriteString("# TYPE uniflot_ttft_milliseconds summary\n")
	b.WriteString("# HELP uniflot_tokens_per_second Generation throughput tokens/s\n")
	b.WriteString("# TYPE uniflot_tokens_per_second summary\n")
	for _, s := range snaps {
		labels := fmt.Sprintf(`key_id="%s",key_label="%s"`, escapeLabel(s.KeyID), escapeLabel(s.KeyLabel))
		fmt.Fprintf(&b, "uniflot_ttft_milliseconds{%s,quantile=\"0.5\"} %g\n", labels, s.TTFTMsP50)
		fmt.Fprintf(&b, "uniflot_ttft_milliseconds{%s,quantile=\"0.95\"} %g\n", labels, s.TTFTMsP95)
		fmt.Fprintf(&b, "uniflot_ttft_milliseconds_count{%s} %d\n", labels, s.TTFTSamples)
		fmt.Fprintf(&b, "uniflot_tokens_per_second{%s,quantile=\"0.5\"} %g\n", labels, s.TokensPerSecP50)
		fmt.Fprintf(&b, "uniflot_tokens_per_second{%s,quantile=\"0.95\"} %g\n", labels, s.TokensPerSecP95)
		fmt.Fprintf(&b, "uniflot_tokens_per_second_count{%s} %d\n", labels, s.TokensPerSecN)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func escapeLabel(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, `"`, `\"`)
	v = strings.ReplaceAll(v, "\n", `\n`)
	return v
}

// OTelPayload is a compact OTLP-inspired JSON metrics export for tooling scrapers.
type OTelPayload struct {
	ResourceMetrics []otelResourceMetrics `json:"resourceMetrics"`
}

type otelResourceMetrics struct {
	Resource otelResource  `json:"resource"`
	Scope    []otelScope   `json:"scopeMetrics"`
}

type otelResource struct {
	Attributes []otelKV `json:"attributes"`
}

type otelScope struct {
	Scope   map[string]string `json:"scope"`
	Metrics []otelMetric      `json:"metrics"`
}

type otelMetric struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Unit        string          `json:"unit,omitempty"`
	Summary     *otelSummary    `json:"summary,omitempty"`
}

type otelSummary struct {
	DataPoints []otelSummaryDP `json:"dataPoints"`
}

type otelSummaryDP struct {
	Attributes   []otelKV          `json:"attributes"`
	Count        int               `json:"count"`
	QuantileVals []otelQuantileVal `json:"quantileValues"`
	TimeUnixNano string            `json:"timeUnixNano"`
}

type otelQuantileVal struct {
	Quantile float64 `json:"quantile"`
	Value    float64 `json:"value"`
}

type otelKV struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}

// OTelJSON builds a scrapeable OTel-style metrics document.
func (r *Registry) OTelJSON() OTelPayload {
	snaps := r.Snapshot()
	now := fmt.Sprintf("%d", time.Now().UnixNano())
	metrics := make([]otelMetric, 0, 2)
	ttftDPs := make([]otelSummaryDP, 0, len(snaps))
	tpsDPs := make([]otelSummaryDP, 0, len(snaps))
	for _, s := range snaps {
		attrs := []otelKV{
			{Key: "key_id", Value: map[string]any{"stringValue": s.KeyID}},
			{Key: "key_label", Value: map[string]any{"stringValue": s.KeyLabel}},
		}
		ttftDPs = append(ttftDPs, otelSummaryDP{
			Attributes: attrs,
			Count:      s.TTFTSamples,
			TimeUnixNano: now,
			QuantileVals: []otelQuantileVal{
				{Quantile: 0.5, Value: s.TTFTMsP50},
				{Quantile: 0.95, Value: s.TTFTMsP95},
			},
		})
		tpsDPs = append(tpsDPs, otelSummaryDP{
			Attributes: attrs,
			Count:      s.TokensPerSecN,
			TimeUnixNano: now,
			QuantileVals: []otelQuantileVal{
				{Quantile: 0.5, Value: s.TokensPerSecP50},
				{Quantile: 0.95, Value: s.TokensPerSecP95},
			},
		})
	}
	metrics = append(metrics,
		otelMetric{
			Name:        "uniflot.ttft",
			Description: "Time to first token (ms)",
			Unit:        "ms",
			Summary:     &otelSummary{DataPoints: ttftDPs},
		},
		otelMetric{
			Name:        "uniflot.tokens_per_second",
			Description: "Generation throughput",
			Unit:        "1/s",
			Summary:     &otelSummary{DataPoints: tpsDPs},
		},
	)
	return OTelPayload{
		ResourceMetrics: []otelResourceMetrics{{
			Resource: otelResource{Attributes: []otelKV{
				{Key: "service.name", Value: map[string]any{"stringValue": "uniflot-gateway"}},
			}},
			Scope: []otelScope{{
				Scope:   map[string]string{"name": "uniflot.perf", "version": "lot15"},
				Metrics: metrics,
			}},
		}},
	}
}

// HandlePrometheus serves GET /metrics (Prometheus text).
func (r *Registry) HandlePrometheus(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_ = r.WritePrometheus(w)
}

// HandleOTel serves GET /v1/metrics (OTel-inspired JSON).
func (r *Registry) HandleOTel(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(r.OTelJSON())
}
