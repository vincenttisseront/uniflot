package admin

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

const FleetActionCacheVIP = "fleet_cache_vip"

func fleetActionLabelLot14(action string) string {
	switch action {
	case FleetActionCacheVIP:
		return "Cache / files VIP"
	default:
		return ""
	}
}

func (a *API) mountLot14(mux *http.ServeMux, ops []store.Role) {
	mux.HandleFunc("/api/admin/cache-vip", a.Auth.RequireRoles(a.handleCacheVIP, ops...))
}

func (a *API) handleCacheVIP(w http.ResponseWriter, r *http.Request) {
	if a.Store == nil {
		http.Error(w, `{"error":"cache/VIP indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	switch r.Method {
	case http.MethodGet:
		settings, err := a.Store.GetFleetSettings(r.Context())
		if err != nil {
			http.Error(w, `{"error":"réglages indisponibles"}`, http.StatusInternalServerError)
			return
		}
		writeJSON(w, a.cacheVIPView(settings))
	case http.MethodPut, http.MethodPost:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
			return
		}
		var patch struct {
			ResponseCacheEnabled    *bool `json:"response_cache_enabled"`
			ResponseCacheTTLSeconds *int  `json:"response_cache_ttl_seconds"`
			ResponseCacheMaxEntries *int  `json:"response_cache_max_entries"`
			SoftLimitsEnabled       *bool `json:"soft_limits_enabled"`
			SoftRPMWaitMs           *int  `json:"soft_rpm_wait_ms"`
			PriorityQueueEnabled    *bool `json:"priority_queue_enabled"`
			QueueWaitVIPMs          *int  `json:"queue_wait_vip_ms"`
			QueueWaitBatchMs        *int  `json:"queue_wait_batch_ms"`
			QueueWaitMs             *int  `json:"queue_wait_ms"`
			QueueMax                *int  `json:"queue_max"`
		}
		if err := json.Unmarshal(body, &patch); err != nil {
			http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
			return
		}
		cur, _ := a.Store.GetFleetSettings(r.Context())
		if patch.ResponseCacheEnabled != nil {
			cur.ResponseCacheEnabled = *patch.ResponseCacheEnabled
		}
		if patch.ResponseCacheTTLSeconds != nil && *patch.ResponseCacheTTLSeconds > 0 {
			cur.ResponseCacheTTLSeconds = *patch.ResponseCacheTTLSeconds
		}
		if patch.ResponseCacheMaxEntries != nil && *patch.ResponseCacheMaxEntries > 0 {
			cur.ResponseCacheMaxEntries = *patch.ResponseCacheMaxEntries
		}
		if patch.SoftLimitsEnabled != nil {
			cur.SoftLimitsEnabled = *patch.SoftLimitsEnabled
		}
		if patch.SoftRPMWaitMs != nil && *patch.SoftRPMWaitMs >= 0 {
			cur.SoftRPMWaitMs = *patch.SoftRPMWaitMs
		}
		if patch.PriorityQueueEnabled != nil {
			cur.PriorityQueueEnabled = *patch.PriorityQueueEnabled
		}
		if patch.QueueWaitVIPMs != nil && *patch.QueueWaitVIPMs >= 0 {
			cur.QueueWaitVIPMs = *patch.QueueWaitVIPMs
		}
		if patch.QueueWaitBatchMs != nil && *patch.QueueWaitBatchMs >= 0 {
			cur.QueueWaitBatchMs = *patch.QueueWaitBatchMs
		}
		if patch.QueueWaitMs != nil && *patch.QueueWaitMs >= 0 {
			cur.QueueWaitMs = *patch.QueueWaitMs
		}
		if patch.QueueMax != nil && *patch.QueueMax >= 0 {
			cur.QueueMax = *patch.QueueMax
		}
		updated, err := a.Store.UpdateFleetSettings(r.Context(), cur)
		if err != nil {
			http.Error(w, `{"error":"échec mise à jour"}`, http.StatusInternalServerError)
			return
		}
		a.applyLot14Settings(updated)
		a.recordFleetEvent(r.Context(), store.AuditEvent{
			Actor:      r.Header.Get("X-Uniflot-User"),
			Role:       r.Header.Get("X-Uniflot-Role"),
			Action:     FleetActionCacheVIP,
			TargetType: "fleet_settings",
			TargetID:   "default",
			Result:     "updated",
			Detail: "cache=" + strconv.FormatBool(updated.ResponseCacheEnabled) +
				" soft=" + strconv.FormatBool(updated.SoftLimitsEnabled) +
				" prio_q=" + strconv.FormatBool(updated.PriorityQueueEnabled),
		})
		writeJSON(w, a.cacheVIPView(updated))
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *API) cacheVIPView(settings store.FleetSettings) map[string]any {
	cacheEntries := 0
	if a.Proxy != nil && a.Proxy.Cache != nil {
		cacheEntries = a.Proxy.Cache.Len()
	}
	vipQ, batchQ := 0, 0
	if a.Fleet != nil {
		vipQ, batchQ = a.Fleet.QueueDepthByClass()
	}
	return map[string]any{
		"response_cache_enabled":     settings.ResponseCacheEnabled,
		"response_cache_ttl_seconds": settings.ResponseCacheTTLSeconds,
		"response_cache_max_entries": settings.ResponseCacheMaxEntries,
		"response_cache_entries":     cacheEntries,
		"soft_limits_enabled":        settings.SoftLimitsEnabled,
		"soft_rpm_wait_ms":           settings.SoftRPMWaitMs,
		"priority_queue_enabled":     settings.PriorityQueueEnabled,
		"queue_wait_ms":              settings.QueueWaitMs,
		"queue_wait_vip_ms":          settings.QueueWaitVIPMs,
		"queue_wait_batch_ms":        settings.QueueWaitBatchMs,
		"queue_max":                  settings.QueueMax,
		"queue_vip":                  vipQ,
		"queue_batch":                batchQ,
	}
}

func (a *API) applyLot14Settings(fs store.FleetSettings) {
	if a.Proxy != nil {
		a.Proxy.SetCachePolicy(router.CachePolicy{
			Enabled:    fs.ResponseCacheEnabled,
			TTLSeconds: fs.ResponseCacheTTLSeconds,
			MaxEntries: fs.ResponseCacheMaxEntries,
		})
	}
	if a.Fleet != nil {
		a.Fleet.SetOptions(router.FleetOptions{
			Policy:               fs.RoutingPolicy,
			QueueWait:            time.Duration(fs.QueueWaitMs) * time.Millisecond,
			QueueMax:             fs.QueueMax,
			PriorityQueueEnabled: fs.PriorityQueueEnabled,
			QueueWaitVIP:         time.Duration(fs.QueueWaitVIPMs) * time.Millisecond,
			QueueWaitBatch:       time.Duration(fs.QueueWaitBatchMs) * time.Millisecond,
		})
	}
	if a.SoftQuota != nil {
		wait := time.Duration(fs.SoftRPMWaitMs) * time.Millisecond
		if wait <= 0 {
			wait = 60 * time.Second
		}
		a.SoftQuota.Set(auth.SoftQuotaPolicy{
			Enabled: fs.SoftLimitsEnabled,
			MaxWait: wait,
		})
	}
}
