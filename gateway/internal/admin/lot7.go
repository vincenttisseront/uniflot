package admin

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

const (
	FleetActionShadow = "fleet_shadow"
	FleetActionCanary = "fleet_canary"
)

func fleetActionLabelLot7(action string) string {
	switch action {
	case FleetActionShadow:
		return "Shadow traffic"
	case FleetActionCanary:
		return "Canary modèle"
	default:
		return ""
	}
}

func (a *API) mountLot7(mux *http.ServeMux, ops []store.Role) {
	mux.HandleFunc("/api/admin/shadow", a.Auth.RequireRoles(a.handleShadow, ops...))
	mux.HandleFunc("/api/admin/shadow/", a.Auth.RequireRoles(a.handleShadowRoutes, ops...))
	mux.HandleFunc("/api/admin/canary", a.Auth.RequireRoles(a.handleCanary, ops...))
	mux.HandleFunc("/api/admin/canary/", a.Auth.RequireRoles(a.handleCanaryRoutes, ops...))
}

func (a *API) handleShadow(w http.ResponseWriter, r *http.Request) {
	if a.Store == nil {
		http.Error(w, `{"error":"shadow indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	switch r.Method {
	case http.MethodGet:
		routes, err := a.Store.ListShadowRoutes(r.Context())
		if err != nil {
			http.Error(w, `{"error":"shadow indisponible"}`, http.StatusInternalServerError)
			return
		}
		metrics, _ := a.Store.ShadowMetrics(r.Context(), "")
		outcomes, _ := a.Store.ListShadowOutcomes(r.Context(), "", 30)
		writeJSON(w, map[string]any{
			"environment":  a.EnvLabel,
			"refreshed_at": time.Now().UTC(),
			"routes":       routes,
			"metrics":      metrics,
			"outcomes":     outcomes,
			"privacy":      "Pas de prompts ni de réponses — statut/latence uniquement.",
		})
	case http.MethodPut, http.MethodPost:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
			return
		}
		var payload store.ShadowRoute
		if err := json.Unmarshal(body, &payload); err != nil || strings.TrimSpace(payload.PublicModel) == "" || payload.CandidateServiceID == "" {
			http.Error(w, `{"error":"public_model et candidate_service_id requis"}`, http.StatusBadRequest)
			return
		}
		if payload.Percent < 0 || payload.Percent > 100 {
			http.Error(w, `{"error":"percent entre 0 et 100"}`, http.StatusBadRequest)
			return
		}
		if _, err := a.Store.GetService(r.Context(), payload.CandidateServiceID); err != nil {
			http.Error(w, `{"error":"service candidat inconnu"}`, http.StatusBadRequest)
			return
		}
		updated, err := a.Store.UpsertShadowRoute(r.Context(), payload)
		if err != nil {
			http.Error(w, `{"error":"échec enregistrement"}`, http.StatusInternalServerError)
			return
		}
		a.recordFleetEvent(r.Context(), store.AuditEvent{
			Actor:      r.Header.Get("X-Uniflot-User"),
			Role:       r.Header.Get("X-Uniflot-Role"),
			Action:     FleetActionShadow,
			TargetType: "shadow_route",
			TargetID:   updated.PublicModel,
			Result:     enabledResult(updated.Enabled),
			Detail:     "percent=" + strconv.Itoa(updated.Percent) + " candidate=" + updated.CandidateServiceID,
		})
		writeJSON(w, updated)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *API) handleShadowRoutes(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/admin/shadow/")
	path = strings.Trim(path, "/")
	if path == "metrics" {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		model := r.URL.Query().Get("model")
		metrics, err := a.Store.ShadowMetrics(r.Context(), model)
		if err != nil {
			http.Error(w, `{"error":"métriques indisponibles"}`, http.StatusInternalServerError)
			return
		}
		writeJSON(w, metrics)
		return
	}
	if r.Method == http.MethodDelete && path != "" {
		if err := a.Store.DeleteShadowRoute(r.Context(), path); err != nil {
			http.Error(w, `{"error":"échec suppression"}`, http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.NotFound(w, r)
}

func (a *API) handleCanary(w http.ResponseWriter, r *http.Request) {
	if a.Store == nil {
		http.Error(w, `{"error":"canary indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	switch r.Method {
	case http.MethodGet:
		routes, err := a.Store.ListCanaryRoutes(r.Context())
		if err != nil {
			http.Error(w, `{"error":"canary indisponible"}`, http.StatusInternalServerError)
			return
		}
		metrics, _ := a.Store.CanaryMetrics(r.Context(), "")
		outcomes, _ := a.Store.ListCanaryOutcomes(r.Context(), "", 30)
		perf, _ := a.Store.CanaryPerfMetrics(r.Context(), "")
		writeJSON(w, map[string]any{
			"environment":  a.EnvLabel,
			"refreshed_at": time.Now().UTC(),
			"routes":       routes,
			"metrics":      metrics,
			"outcomes":     outcomes,
			"perf":         perf,
			"privacy":      "Pas de prompts ni de réponses — statut/latence uniquement.",
		})
	case http.MethodPut, http.MethodPost:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
			return
		}
		var payload store.CanaryRoute
		if err := json.Unmarshal(body, &payload); err != nil || strings.TrimSpace(payload.PublicModel) == "" || payload.CanaryServiceID == "" || strings.TrimSpace(payload.CanaryUpstreamName) == "" {
			http.Error(w, `{"error":"public_model, canary_service_id et canary_upstream_name requis"}`, http.StatusBadRequest)
			return
		}
		if payload.Percent < 0 || payload.Percent > 100 {
			http.Error(w, `{"error":"percent entre 0 et 100"}`, http.StatusBadRequest)
			return
		}
		if payload.DualPathPercent < 0 || payload.DualPathPercent > 100 {
			http.Error(w, `{"error":"dual_path_percent entre 0 et 100"}`, http.StatusBadRequest)
			return
		}
		if _, err := a.Store.GetService(r.Context(), payload.CanaryServiceID); err != nil {
			http.Error(w, `{"error":"service canary inconnu"}`, http.StatusBadRequest)
			return
		}
		updated, err := a.Store.UpsertCanaryRoute(r.Context(), payload)
		if err != nil {
			http.Error(w, `{"error":"échec enregistrement"}`, http.StatusInternalServerError)
			return
		}
		action := FleetActionCanary
		if updated.DualPathEnabled {
			action = FleetActionCanaryPerf
		}
		a.recordFleetEvent(r.Context(), store.AuditEvent{
			Actor:      r.Header.Get("X-Uniflot-User"),
			Role:       r.Header.Get("X-Uniflot-Role"),
			Action:     action,
			TargetType: "canary_route",
			TargetID:   updated.PublicModel,
			Result:     enabledResult(updated.Enabled || updated.DualPathEnabled),
			Detail: "percent=" + strconv.Itoa(updated.Percent) +
				" dual_path=" + strconv.FormatBool(updated.DualPathEnabled) +
				" dual_pct=" + strconv.Itoa(updated.DualPathPercent) +
				" service=" + updated.CanaryServiceID + " upstream=" + updated.CanaryUpstreamName,
		})
		writeJSON(w, updated)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *API) handleCanaryRoutes(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/admin/canary/")
	path = strings.Trim(path, "/")
	if path == "metrics" {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		model := r.URL.Query().Get("model")
		metrics, err := a.Store.CanaryMetrics(r.Context(), model)
		if err != nil {
			http.Error(w, `{"error":"métriques indisponibles"}`, http.StatusInternalServerError)
			return
		}
		writeJSON(w, metrics)
		return
	}
	if path == "perf" {
		a.handleCanaryPerf(w, r)
		return
	}
	if r.Method == http.MethodDelete && path != "" {
		if err := a.Store.DeleteCanaryRoute(r.Context(), path); err != nil {
			http.Error(w, `{"error":"échec suppression"}`, http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.NotFound(w, r)
}

func enabledResult(enabled bool) string {
	if enabled {
		return "enabled"
	}
	return "disabled"
}
