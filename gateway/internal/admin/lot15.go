package admin

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

const (
	FleetActionMetrics    = "fleet_metrics"
	FleetActionCanaryPerf = "fleet_canary_perf"
)

func fleetActionLabelLot15(action string) string {
	switch action {
	case FleetActionMetrics:
		return "Métriques perf"
	case FleetActionCanaryPerf:
		return "Canary dual-path"
	default:
		return ""
	}
}

func (a *API) mountLot15(mux *http.ServeMux, ops []store.Role) {
	mux.HandleFunc("/api/admin/perf-metrics", a.Auth.RequireRoles(a.handlePerfMetrics, ops...))
	mux.HandleFunc("/api/admin/canary/perf", a.Auth.RequireRoles(a.handleCanaryPerf, ops...))
}

func (a *API) handlePerfMetrics(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		settings, err := a.Store.GetFleetSettings(r.Context())
		if err != nil {
			http.Error(w, `{"error":"réglages indisponibles"}`, http.StatusInternalServerError)
			return
		}
		keys := []any{}
		if a.Metrics != nil {
			for _, s := range a.Metrics.Snapshot() {
				keys = append(keys, s)
			}
		}
		writeJSON(w, map[string]any{
			"metrics_enabled":     settings.MetricsEnabled,
			"metrics_sample_size": settings.MetricsSampleSize,
			"keys":                keys,
			"prometheus_path":     "/metrics",
			"otel_path":           "/v1/metrics",
			"privacy":             "Agrégats p50/p95 par clé — pas de prompts.",
			"refreshed_at":        time.Now().UTC(),
		})
	case http.MethodPut, http.MethodPost:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
			return
		}
		var patch struct {
			MetricsEnabled    *bool `json:"metrics_enabled"`
			MetricsSampleSize *int  `json:"metrics_sample_size"`
		}
		if err := json.Unmarshal(body, &patch); err != nil {
			http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
			return
		}
		cur, _ := a.Store.GetFleetSettings(r.Context())
		if patch.MetricsEnabled != nil {
			cur.MetricsEnabled = *patch.MetricsEnabled
		}
		if patch.MetricsSampleSize != nil && *patch.MetricsSampleSize > 0 {
			cur.MetricsSampleSize = *patch.MetricsSampleSize
		}
		updated, err := a.Store.UpdateFleetSettings(r.Context(), cur)
		if err != nil {
			http.Error(w, `{"error":"échec mise à jour"}`, http.StatusInternalServerError)
			return
		}
		a.applyLot15Settings(updated)
		a.recordFleetEvent(r.Context(), store.AuditEvent{
			Actor:      r.Header.Get("X-Uniflot-User"),
			Role:       r.Header.Get("X-Uniflot-Role"),
			Action:     FleetActionMetrics,
			TargetType: "fleet_settings",
			TargetID:   "default",
			Result:     "updated",
			Detail: "enabled=" + strconv.FormatBool(updated.MetricsEnabled) +
				" sample_size=" + strconv.Itoa(updated.MetricsSampleSize),
		})
		keys := []any{}
		if a.Metrics != nil {
			for _, s := range a.Metrics.Snapshot() {
				keys = append(keys, s)
			}
		}
		writeJSON(w, map[string]any{
			"metrics_enabled":     updated.MetricsEnabled,
			"metrics_sample_size": updated.MetricsSampleSize,
			"keys":                keys,
			"prometheus_path":     "/metrics",
			"otel_path":           "/v1/metrics",
		})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *API) handleCanaryPerf(w http.ResponseWriter, r *http.Request) {
	if a.Store == nil {
		http.Error(w, `{"error":"canary perf indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	model := r.URL.Query().Get("model")
	metrics, err := a.Store.CanaryPerfMetrics(r.Context(), model)
	if err != nil {
		http.Error(w, `{"error":"métriques indisponibles"}`, http.StatusInternalServerError)
		return
	}
	outcomes, _ := a.Store.ListCanaryPerfOutcomes(r.Context(), model, 30)
	writeJSON(w, map[string]any{
		"environment":  a.EnvLabel,
		"refreshed_at": time.Now().UTC(),
		"model":        model,
		"metrics":      metrics,
		"outcomes":     outcomes,
	})
}

func (a *API) applyLot15Settings(fs store.FleetSettings) {
	if a.Metrics != nil {
		a.Metrics.SetEnabled(fs.MetricsEnabled)
		a.Metrics.SetSampleSize(fs.MetricsSampleSize)
	}
}
