package admin

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
	"github.com/vincenttisseront/uniflot/gateway/internal/webhooks"
)

const FleetActionWebhooks = "fleet_webhooks"

func fleetActionLabelLot17(action string) string {
	switch action {
	case FleetActionWebhooks:
		return "Webhooks flotte"
	default:
		return ""
	}
}

func (a *API) mountLot17(mux *http.ServeMux, ops []store.Role) {
	mux.HandleFunc("/api/admin/webhooks", a.Auth.RequireRoles(a.handleWebhooks, ops...))
	mux.HandleFunc("/api/admin/webhooks/", a.Auth.RequireRoles(a.handleWebhookRoutes, ops...))
	mux.HandleFunc("/api/admin/ide-presets", a.Auth.RequireRoles(a.handleIDEPresets, ops...))
}

func (a *API) handleWebhooks(w http.ResponseWriter, r *http.Request) {
	if a.Store == nil {
		http.Error(w, `{"error":"webhooks indisponibles"}`, http.StatusServiceUnavailable)
		return
	}
	switch r.Method {
	case http.MethodGet:
		eps, err := a.Store.ListWebhookEndpoints(r.Context())
		if err != nil {
			http.Error(w, `{"error":"webhooks indisponibles"}`, http.StatusInternalServerError)
			return
		}
		views := make([]any, 0, len(eps))
		for _, ep := range eps {
			views = append(views, webhookView(ep))
		}
		writeJSON(w, map[string]any{
			"environment":  a.EnvLabel,
			"refreshed_at": time.Now().UTC(),
			"events":       webhooks.KnownEvents,
			"endpoints":    views,
			"privacy":      "Secrets HMAC non renvoyés ; pas de prompts dans les payloads.",
		})
	case http.MethodPost:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
			return
		}
		var req struct {
			Label   string   `json:"label"`
			URL     string   `json:"url"`
			Secret  string   `json:"secret"`
			Events  []string `json:"events"`
			Enabled *bool    `json:"enabled"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
			return
		}
		if err := validateWebhookURL(req.URL); err != nil {
			http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		events, err := normalizeWebhookEvents(req.Events)
		if err != nil {
			http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		enabled := true
		if req.Enabled != nil {
			enabled = *req.Enabled
		}
		ep, err := a.Store.CreateWebhookEndpoint(r.Context(), store.WebhookEndpoint{
			Label:   strings.TrimSpace(req.Label),
			URL:     strings.TrimSpace(req.URL),
			Secret:  req.Secret,
			Events:  events,
			Enabled: enabled,
		})
		if err != nil {
			http.Error(w, `{"error":"échec création"}`, http.StatusInternalServerError)
			return
		}
		a.recordFleetEvent(r.Context(), store.AuditEvent{
			Actor:      r.Header.Get("X-Uniflot-User"),
			Role:       r.Header.Get("X-Uniflot-Role"),
			Action:     FleetActionWebhooks,
			TargetType: "webhook",
			TargetID:   ep.ID,
			Result:     "created",
			Detail:     "url=" + ep.URL,
		})
		writeJSON(w, webhookView(ep))
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *API) handleWebhookRoutes(w http.ResponseWriter, r *http.Request) {
	if a.Store == nil {
		http.Error(w, `{"error":"webhooks indisponibles"}`, http.StatusServiceUnavailable)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/admin/webhooks/")
	path = strings.Trim(path, "/")
	if path == "" {
		a.handleWebhooks(w, r)
		return
	}
	parts := strings.Split(path, "/")
	id := parts[0]
	ep, err := a.Store.GetWebhookEndpoint(r.Context(), id)
	if err != nil {
		http.Error(w, `{"error":"webhook introuvable"}`, http.StatusNotFound)
		return
	}
	if len(parts) == 1 {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, webhookView(ep))
		case http.MethodPut, http.MethodPatch:
			a.updateWebhook(w, r, ep)
		case http.MethodDelete:
			if err := a.Store.DeleteWebhookEndpoint(r.Context(), ep.ID); err != nil {
				http.Error(w, `{"error":"échec suppression"}`, http.StatusInternalServerError)
				return
			}
			a.recordFleetEvent(r.Context(), store.AuditEvent{
				Actor:      r.Header.Get("X-Uniflot-User"),
				Role:       r.Header.Get("X-Uniflot-Role"),
				Action:     FleetActionWebhooks,
				TargetType: "webhook",
				TargetID:   ep.ID,
				Result:     "deleted",
				Detail:     "url=" + ep.URL,
			})
			writeJSON(w, map[string]any{"ok": true})
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}
	switch parts[1] {
	case "test":
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if a.Webhooks == nil {
			http.Error(w, `{"error":"dispatcher indisponible"}`, http.StatusServiceUnavailable)
			return
		}
		var body struct {
			Event string `json:"event"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		del, err := a.Webhooks.DeliverTest(r.Context(), ep, body.Event)
		writeJSON(w, map[string]any{
			"ok":       err == nil && del.Success,
			"delivery": del,
			"error":    errString(err),
		})
	case "deliveries":
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		dels, err := a.Store.ListWebhookDeliveries(r.Context(), ep.ID, 50)
		if err != nil {
			http.Error(w, `{"error":"historique indisponible"}`, http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{"deliveries": dels})
	default:
		http.Error(w, `{"error":"route inconnue"}`, http.StatusNotFound)
	}
}

func (a *API) updateWebhook(w http.ResponseWriter, r *http.Request, cur store.WebhookEndpoint) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
		return
	}
	var patch struct {
		Label   *string  `json:"label"`
		URL     *string  `json:"url"`
		Secret  *string  `json:"secret"`
		Events  []string `json:"events"`
		Enabled *bool    `json:"enabled"`
	}
	if err := json.Unmarshal(body, &patch); err != nil {
		http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
		return
	}
	if patch.Label != nil {
		cur.Label = strings.TrimSpace(*patch.Label)
	}
	if patch.URL != nil {
		if err := validateWebhookURL(*patch.URL); err != nil {
			http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		cur.URL = strings.TrimSpace(*patch.URL)
	}
	if patch.Secret != nil {
		cur.Secret = *patch.Secret
	}
	if patch.Events != nil {
		events, err := normalizeWebhookEvents(patch.Events)
		if err != nil {
			http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		cur.Events = events
	}
	if patch.Enabled != nil {
		cur.Enabled = *patch.Enabled
	}
	updated, err := a.Store.UpdateWebhookEndpoint(r.Context(), cur)
	if err != nil {
		http.Error(w, `{"error":"échec mise à jour"}`, http.StatusInternalServerError)
		return
	}
	a.recordFleetEvent(r.Context(), store.AuditEvent{
		Actor:      r.Header.Get("X-Uniflot-User"),
		Role:       r.Header.Get("X-Uniflot-Role"),
		Action:     FleetActionWebhooks,
		TargetType: "webhook",
		TargetID:   updated.ID,
		Result:     "updated",
		Detail:     "url=" + updated.URL,
	})
	writeJSON(w, webhookView(updated))
}

func (a *API) handleIDEPresets(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	base := strings.TrimRight(a.PublicBase, "/")
	if base == "" {
		base = "http://localhost:8080"
	}
	writeJSON(w, map[string]any{
		"environment":     a.EnvLabel,
		"refreshed_at":    time.Now().UTC(),
		"openai_base_url": base + "/v1",
		"one_liner":       "OPENAI_BASE_URL=" + base + "/v1",
		"docs":            "docs/ide-presets.md",
		"presets": []map[string]any{
			{
				"id":          "cursor",
				"name":        "Cursor",
				"file":        "presets/cursor.json",
				"description": "OpenAI Compatible — base URL Uniflot /v1",
			},
			{
				"id":          "continue",
				"name":        "Continue",
				"file":        "presets/continue.json",
				"description": "provider openai + apiBase Uniflot",
			},
			{
				"id":          "open-webui",
				"name":        "Open WebUI",
				"file":        "presets/open-webui.env",
				"description": "OPENAI_API_BASE_URL vers Uniflot",
			},
		},
	})
}

func webhookView(ep store.WebhookEndpoint) map[string]any {
	return map[string]any{
		"id":                ep.ID,
		"created_at":        ep.CreatedAt,
		"updated_at":        ep.UpdatedAt,
		"label":             ep.Label,
		"url":               ep.URL,
		"has_secret":        ep.HasSecret(),
		"events":            ep.Events,
		"enabled":           ep.Enabled,
		"last_status":       ep.LastStatus,
		"last_error":        ep.LastError,
		"last_delivered_at": ep.LastDeliveredAt,
	}
}

func validateWebhookURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return errWebhook("url requise")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return errWebhook("url invalide")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errWebhook("url doit être http(s)")
	}
	return nil
}

func normalizeWebhookEvents(events []string) ([]string, error) {
	if events == nil {
		return []string{}, nil
	}
	out := make([]string, 0, len(events))
	seen := map[string]bool{}
	for _, e := range events {
		e = strings.TrimSpace(e)
		if e == "" || e == "*" {
			continue
		}
		if !webhooks.IsKnownEvent(e) {
			return nil, errWebhook("événement inconnu: " + e)
		}
		if !seen[e] {
			seen[e] = true
			out = append(out, e)
		}
	}
	return out, nil
}

type webhookError string

func (e webhookError) Error() string { return string(e) }

func errWebhook(msg string) error { return webhookError(msg) }

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
