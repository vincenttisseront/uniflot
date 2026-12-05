package admin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

const (
	FleetActionWarmPool = "fleet_warm_pool"
)

func fleetActionLabelLot12(action string) string {
	switch action {
	case FleetActionWarmPool:
		return "Warm pool"
	default:
		return ""
	}
}

func (a *API) mountLot12(mux *http.ServeMux, ops []store.Role) {
	mux.HandleFunc("/api/admin/warm-pool", a.Auth.RequireRoles(a.handleWarmPool, ops...))
	mux.HandleFunc("/api/admin/warm-pool/", a.Auth.RequireRoles(a.handleWarmPoolRoutes, ops...))
}

func (a *API) handleWarmPool(w http.ResponseWriter, r *http.Request) {
	if a.Store == nil {
		http.Error(w, `{"error":"warm pool indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	switch r.Method {
	case http.MethodGet:
		settings, err := a.Store.GetFleetSettings(r.Context())
		if err != nil {
			http.Error(w, `{"error":"réglages indisponibles"}`, http.StatusInternalServerError)
			return
		}
		pins, err := a.Store.ListWarmPins(r.Context())
		if err != nil {
			http.Error(w, `{"error":"pins indisponibles"}`, http.StatusInternalServerError)
			return
		}
		var last any
		if a.WarmPool != nil {
			last = a.WarmPool.LastReport()
		}
		writeJSON(w, map[string]any{
			"environment":           a.EnvLabel,
			"refreshed_at":          time.Now().UTC(),
			"warm_pool_enabled":     settings.WarmPoolEnabled,
			"warm_pool_size":        settings.WarmPoolSize,
			"warm_keep_alive":       settings.WarmKeepAlive,
			"context_mode":          settings.ContextMode,
			"context_max_tokens":    settings.ContextMaxTokens,
			"pins":                  pins,
			"last_reconcile":        last,
		})
	case http.MethodPut, http.MethodPost:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
			return
		}
		var patch struct {
			WarmPoolEnabled  *bool   `json:"warm_pool_enabled"`
			WarmPoolSize     *int    `json:"warm_pool_size"`
			WarmKeepAlive    *string `json:"warm_keep_alive"`
			ContextMode      *string `json:"context_mode"`
			ContextMaxTokens *int    `json:"context_max_tokens"`
			Reconcile        bool    `json:"reconcile"`
		}
		if err := json.Unmarshal(body, &patch); err != nil {
			http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
			return
		}
		cur, _ := a.Store.GetFleetSettings(r.Context())
		if patch.WarmPoolEnabled != nil {
			cur.WarmPoolEnabled = *patch.WarmPoolEnabled
		}
		if patch.WarmPoolSize != nil && *patch.WarmPoolSize > 0 {
			cur.WarmPoolSize = *patch.WarmPoolSize
		}
		if patch.WarmKeepAlive != nil && strings.TrimSpace(*patch.WarmKeepAlive) != "" {
			cur.WarmKeepAlive = strings.TrimSpace(*patch.WarmKeepAlive)
		}
		if patch.ContextMode != nil {
			mode := store.ContextMode(strings.TrimSpace(*patch.ContextMode))
			switch mode {
			case store.ContextOff, store.ContextSliding, store.ContextSummary:
				cur.ContextMode = mode
			default:
				http.Error(w, `{"error":"context_mode invalide (off|sliding|summary)"}`, http.StatusBadRequest)
				return
			}
		}
		if patch.ContextMaxTokens != nil && *patch.ContextMaxTokens > 0 {
			cur.ContextMaxTokens = *patch.ContextMaxTokens
		}
		updated, err := a.Store.UpdateFleetSettings(r.Context(), cur)
		if err != nil {
			http.Error(w, `{"error":"échec mise à jour"}`, http.StatusInternalServerError)
			return
		}
		a.applyContextSettings(updated)
		a.recordFleetEvent(r.Context(), store.AuditEvent{
			Actor:      r.Header.Get("X-Uniflot-User"),
			Role:       r.Header.Get("X-Uniflot-Role"),
			Action:     FleetActionWarmPool,
			TargetType: "fleet_settings",
			TargetID:   "default",
			Result:     enabledResult(updated.WarmPoolEnabled),
			Detail:     "size=" + strconv.Itoa(updated.WarmPoolSize) + " keep_alive=" + updated.WarmKeepAlive + " context=" + string(updated.ContextMode),
		})
		var reconcile any
		if patch.Reconcile && a.WarmPool != nil {
			reconcile = a.WarmPool.Reconcile(r.Context())
		}
		writeJSON(w, map[string]any{
			"settings":  updated,
			"reconcile": reconcile,
		})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *API) handleWarmPoolRoutes(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/admin/warm-pool/"), "/")
	switch {
	case path == "pin" && (r.Method == http.MethodPost || r.Method == http.MethodPut):
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
			return
		}
		var payload struct {
			ServiceID    string `json:"service_id"`
			UpstreamName string `json:"upstream_name"`
		}
		if err := json.Unmarshal(body, &payload); err != nil || strings.TrimSpace(payload.ServiceID) == "" || strings.TrimSpace(payload.UpstreamName) == "" {
			http.Error(w, `{"error":"service_id et upstream_name requis"}`, http.StatusBadRequest)
			return
		}
		if _, err := a.Store.GetService(r.Context(), payload.ServiceID); err != nil {
			http.Error(w, `{"error":"service inconnu"}`, http.StatusBadRequest)
			return
		}
		pin, err := a.Store.UpsertWarmPin(r.Context(), payload.ServiceID, payload.UpstreamName, r.Header.Get("X-Uniflot-User"))
		if err != nil {
			http.Error(w, `{"error":"échec pin"}`, http.StatusInternalServerError)
			return
		}
		a.recordFleetEvent(r.Context(), store.AuditEvent{
			Actor:      r.Header.Get("X-Uniflot-User"),
			Role:       r.Header.Get("X-Uniflot-Role"),
			Action:     FleetActionWarmPool,
			TargetType: "warm_pin",
			TargetID:   pin.ID,
			Result:     "pinned",
			Detail:     "service=" + pin.ServiceID + " model=" + pin.UpstreamName,
		})
		if a.WarmPool != nil {
			go a.WarmPool.Reconcile(context.Background())
		}
		writeJSON(w, pin)
	case path == "unpin" && (r.Method == http.MethodPost || r.Method == http.MethodDelete):
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
			return
		}
		var payload struct {
			ServiceID    string `json:"service_id"`
			UpstreamName string `json:"upstream_name"`
			ID           string `json:"id"`
		}
		_ = json.Unmarshal(body, &payload)
		if payload.ID != "" {
			if err := a.Store.DeleteWarmPinByID(r.Context(), payload.ID); err != nil {
				http.Error(w, `{"error":"échec unpin"}`, http.StatusInternalServerError)
				return
			}
		} else if payload.ServiceID != "" && payload.UpstreamName != "" {
			if err := a.Store.DeleteWarmPin(r.Context(), payload.ServiceID, payload.UpstreamName); err != nil {
				http.Error(w, `{"error":"échec unpin"}`, http.StatusInternalServerError)
				return
			}
		} else {
			http.Error(w, `{"error":"id ou service_id+upstream_name requis"}`, http.StatusBadRequest)
			return
		}
		a.recordFleetEvent(r.Context(), store.AuditEvent{
			Actor:      r.Header.Get("X-Uniflot-User"),
			Role:       r.Header.Get("X-Uniflot-Role"),
			Action:     FleetActionWarmPool,
			TargetType: "warm_pin",
			TargetID:   payload.ID,
			Result:     "unpinned",
			Detail:     "service=" + payload.ServiceID + " model=" + payload.UpstreamName,
		})
		w.WriteHeader(http.StatusNoContent)
	case path == "reconcile" && r.Method == http.MethodPost:
		if a.WarmPool == nil {
			http.Error(w, `{"error":"warm pool indisponible"}`, http.StatusServiceUnavailable)
			return
		}
		report := a.WarmPool.Reconcile(r.Context())
		writeJSON(w, report)
	default:
		http.NotFound(w, r)
	}
}

func (a *API) applyContextSettings(fs store.FleetSettings) {
	if a.Proxy != nil {
		a.Proxy.SetContextPolicy(fs.ContextMode, fs.ContextMaxTokens)
	}
}
