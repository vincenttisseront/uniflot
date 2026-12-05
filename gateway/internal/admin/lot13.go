package admin

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

const FleetActionStreamEmbed = "fleet_stream_embed"

func fleetActionLabelLot13(action string) string {
	switch action {
	case FleetActionStreamEmbed:
		return "Stream / embeddings"
	default:
		return ""
	}
}

func (a *API) mountLot13(mux *http.ServeMux, ops []store.Role) {
	mux.HandleFunc("/api/admin/stream-embed", a.Auth.RequireRoles(a.handleStreamEmbed, ops...))
}

func (a *API) handleStreamEmbed(w http.ResponseWriter, r *http.Request) {
	if a.Store == nil {
		http.Error(w, `{"error":"stream/embed indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	switch r.Method {
	case http.MethodGet:
		settings, err := a.Store.GetFleetSettings(r.Context())
		if err != nil {
			http.Error(w, `{"error":"réglages indisponibles"}`, http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{
			"stream_coalesce_ms":        settings.StreamCoalesceMs,
			"stream_coalesce_max_bytes": settings.StreamCoalesceMaxBytes,
			"stream_write_timeout_ms":   settings.StreamWriteTimeoutMs,
			"embed_batch_max":           settings.EmbedBatchMax,
			"embed_batch_concurrency":   settings.EmbedBatchConcurrency,
		})
	case http.MethodPut, http.MethodPost:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
			return
		}
		var patch struct {
			StreamCoalesceMs       *int `json:"stream_coalesce_ms"`
			StreamCoalesceMaxBytes *int `json:"stream_coalesce_max_bytes"`
			StreamWriteTimeoutMs   *int `json:"stream_write_timeout_ms"`
			EmbedBatchMax          *int `json:"embed_batch_max"`
			EmbedBatchConcurrency  *int `json:"embed_batch_concurrency"`
		}
		if err := json.Unmarshal(body, &patch); err != nil {
			http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
			return
		}
		cur, _ := a.Store.GetFleetSettings(r.Context())
		if patch.StreamCoalesceMs != nil && *patch.StreamCoalesceMs >= 0 {
			cur.StreamCoalesceMs = *patch.StreamCoalesceMs
		}
		if patch.StreamCoalesceMaxBytes != nil && *patch.StreamCoalesceMaxBytes > 0 {
			cur.StreamCoalesceMaxBytes = *patch.StreamCoalesceMaxBytes
		}
		if patch.StreamWriteTimeoutMs != nil && *patch.StreamWriteTimeoutMs >= 0 {
			cur.StreamWriteTimeoutMs = *patch.StreamWriteTimeoutMs
		}
		if patch.EmbedBatchMax != nil && *patch.EmbedBatchMax > 0 {
			cur.EmbedBatchMax = *patch.EmbedBatchMax
		}
		if patch.EmbedBatchConcurrency != nil && *patch.EmbedBatchConcurrency > 0 {
			cur.EmbedBatchConcurrency = *patch.EmbedBatchConcurrency
		}
		updated, err := a.Store.UpdateFleetSettings(r.Context(), cur)
		if err != nil {
			http.Error(w, `{"error":"échec mise à jour"}`, http.StatusInternalServerError)
			return
		}
		a.applyLot13Settings(updated)
		a.recordFleetEvent(r.Context(), store.AuditEvent{
			Actor:      r.Header.Get("X-Uniflot-User"),
			Role:       r.Header.Get("X-Uniflot-Role"),
			Action:     FleetActionStreamEmbed,
			TargetType: "fleet_settings",
			TargetID:   "default",
			Result:     "updated",
			Detail: "coalesce_ms=" + strconv.Itoa(updated.StreamCoalesceMs) +
				" write_timeout_ms=" + strconv.Itoa(updated.StreamWriteTimeoutMs) +
				" embed_batch_max=" + strconv.Itoa(updated.EmbedBatchMax),
		})
		writeJSON(w, map[string]any{
			"stream_coalesce_ms":        updated.StreamCoalesceMs,
			"stream_coalesce_max_bytes": updated.StreamCoalesceMaxBytes,
			"stream_write_timeout_ms":   updated.StreamWriteTimeoutMs,
			"embed_batch_max":           updated.EmbedBatchMax,
			"embed_batch_concurrency":   updated.EmbedBatchConcurrency,
		})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *API) applyLot13Settings(fs store.FleetSettings) {
	if a.Proxy == nil {
		return
	}
	a.Proxy.SetStreamPolicy(router.StreamPolicy{
		CoalesceMs:       fs.StreamCoalesceMs,
		CoalesceMaxBytes: fs.StreamCoalesceMaxBytes,
		WriteTimeoutMs:   fs.StreamWriteTimeoutMs,
	})
	a.Proxy.SetEmbedPolicy(router.EmbedPolicy{
		BatchMax:         fs.EmbedBatchMax,
		BatchConcurrency: fs.EmbedBatchConcurrency,
	})
}
