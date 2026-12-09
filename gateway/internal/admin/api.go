package admin

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/connectors"
	"github.com/vincenttisseront/uniflot/gateway/internal/httputil"
	"github.com/vincenttisseront/uniflot/gateway/internal/mcp"
	"github.com/vincenttisseront/uniflot/gateway/internal/metrics"
	"github.com/vincenttisseront/uniflot/gateway/internal/oidc"
	"github.com/vincenttisseront/uniflot/gateway/internal/quota"
	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
	"github.com/vincenttisseront/uniflot/gateway/internal/webhooks"
)

type API struct {
	Store        *store.Store
	Fleet        *router.Fleet
	Auth         *auth.Auth
	Controller   connectors.Controller
	Ops          *connectors.OpTracker
	DrainTimeout time.Duration
	EnvLabel     string
	SyncNow      func() error
	Proxy        *router.Proxy
	WarmPool     *router.WarmPool
	Metrics      *metrics.Registry // lot 15 TTFT / tokens/s
	PublicBase   string            // public gateway base URL for MCP client addresses
	OIDC         *oidc.Client
	Limiter      *quota.Limiter
	SoftQuota    *auth.SoftQuotaHolder // lot 14 soft RPM
	Webhooks     *webhooks.Dispatcher  // lot 17 fleet event webhooks
	Heatmap      *router.LoadHeatmap   // lot 22 topology load heatmap
	OnKeys       func()
	OnFleetEvent func(store.AuditEvent) // optional hook (tests / dual sinks)
}

func (a *API) Mount(mux *http.ServeMux) {
	ops := []store.Role{store.RoleAdmin, store.RoleOperator}
	adminOnly := []store.Role{store.RoleAdmin}
	anyUser := []store.Role{store.RoleAdmin, store.RoleOperator, store.RoleChat}

	mux.HandleFunc("/api/admin/login", a.handleLogin)
	mux.HandleFunc("/api/admin/me", a.Auth.RequireSession(a.handleMe))
	mux.HandleFunc("/api/admin/overview", a.Auth.RequireRoles(a.handleOverview, ops...))
	mux.HandleFunc("/api/admin/fleet", a.Auth.RequireRoles(a.handleFleet, ops...))
	mux.HandleFunc("/api/admin/host-onboarding", a.Auth.RequireRoles(a.handleHostOnboarding, ops...))
	mux.HandleFunc("/api/admin/hosts/", a.Auth.RequireRoles(a.handleHostRoutes, ops...))
	mux.HandleFunc("/api/admin/sync", a.Auth.RequireRoles(a.handleSync, ops...))
	mux.HandleFunc("/api/admin/models", a.Auth.RequireRoles(a.handleModels, ops...))
	mux.HandleFunc("/api/admin/models/", a.Auth.RequireRoles(a.handleModelRoutes, ops...))
	mux.HandleFunc("/api/admin/trace", a.Auth.RequireRoles(a.handleTrace, ops...))
	mux.HandleFunc("/api/admin/profiles", a.Auth.RequireRoles(a.handleProfiles, ops...))
	mux.HandleFunc("/api/admin/profiles/", a.Auth.RequireRoles(a.handleProfileRoutes, ops...))
	mux.HandleFunc("/api/admin/routing", a.Auth.RequireRoles(a.handleRouting, ops...))
	mux.HandleFunc("/api/admin/mcp", a.Auth.RequireRoles(a.handleMCPList, ops...))
	mux.HandleFunc("/api/admin/mcp/", a.Auth.RequireRoles(a.handleMCPDetail, ops...))
	mux.HandleFunc("/api/admin/chat/models", a.Auth.RequireRoles(a.handleChatModels, anyUser...))
	mux.HandleFunc("/api/admin/chat/completions", a.Auth.RequireRoles(a.handleChatCompletions, anyUser...))
	a.mountLot4(mux)
	a.mountLot6(mux, ops, anyUser)
	a.mountLot7(mux, ops)
	a.mountLot12(mux, ops)
	a.mountLot13(mux, ops)
	a.mountLot14(mux, ops)
	a.mountLot15(mux, ops)
	a.mountLot17(mux, ops)
	a.mountLot20(mux, adminOnly)
	a.mountLot23(mux, ops)
}

func (a *API) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
		return
	}
	token, sess, errMsg, ok := a.Auth.LoginLocal(r.Context(), body.Username, body.Password)
	if !ok {
		msg := errMsg
		if msg == "" {
			msg = "identifiants incorrects"
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
		return
	}
	_, _ = a.Store.AddAuditEvent(r.Context(), store.AuditEvent{
		Actor: sess.User, Role: string(sess.Role), Action: "login_local", Result: "ok", Detail: "via=" + sess.Via,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     "uniflot_session",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int((12 * time.Hour).Seconds()),
	})
	writeJSON(w, map[string]any{
		"token":       token,
		"user":        sess.User,
		"role":        sess.Role,
		"via":         sess.Via,
		"environment": a.EnvLabel,
		"home":        homeForRole(sess.Role),
	})
}

func homeForRole(role store.Role) string {
	if role == store.RoleChat {
		return "/chat"
	}
	return "/vue-ensemble"
}

func (a *API) handleMe(w http.ResponseWriter, r *http.Request) {
	role := store.Role(r.Header.Get("X-Uniflot-Role"))
	writeJSON(w, map[string]any{
		"user":        r.Header.Get("X-Uniflot-User"),
		"role":        role,
		"via":         r.Header.Get("X-Uniflot-Auth-Via"),
		"environment": a.EnvLabel,
		"home":        homeForRole(role),
		"nav":         navForRole(role),
	})
}

func navForRole(role store.Role) []string {
	switch role {
	case store.RoleChat:
		return []string{"chat"}
	case store.RoleOperator:
		return []string{"vue-ensemble", "activite", "flotte", "modeles", "profils", "mcp", "applications-lecture", "audit", "chat"}
	default:
		return []string{"vue-ensemble", "activite", "flotte", "modeles", "profils", "mcp", "applications", "audit", "chat", "backup"}
	}
}

func (a *API) handleOverview(w http.ResponseWriter, r *http.Request) {
	hosts, _ := a.Store.ListHosts(r.Context())
	services, err := a.Store.ListServices(r.Context())
	if err != nil {
		http.Error(w, `{"error":"inventaire indisponible"}`, http.StatusInternalServerError)
		return
	}
	active := a.Fleet.AllActive()
	capacity := 0
	occupied := 0
	var incidents []map[string]any
	for _, svc := range services {
		if svc.Kind == "mcp" {
			continue // capacité LLM uniquement
		}
		capacity += svc.Capacity
		occupied += a.Fleet.ActiveCount(svc.ID)
		if svc.Health == store.HealthAuthRefused {
			incidents = append(incidents, map[string]any{
				"title":      "Authentification amont refusée",
				"service":    svc.Name,
				"host_id":    svc.HostID,
				"service_id": svc.ID,
				"detail":     svc.LastProbeDetail,
				"kind":       "auth_refused",
			})
		}
		if svc.Health == store.HealthUnhealthy {
			title := "Service inaccessible"
			kind := "unhealthy"
			if strings.Contains(strings.ToLower(svc.LastProbeDetail), "connection refused") ||
				strings.Contains(strings.ToLower(svc.LastProbeDetail), "no such host") ||
				strings.Contains(strings.ToLower(svc.LastProbeDetail), "i/o timeout") {
				title = "Hôte ou service arrêté / injoignable"
				kind = "host_down"
			}
			incidents = append(incidents, map[string]any{
				"title":      title,
				"service":    svc.Name,
				"host_id":    svc.HostID,
				"service_id": svc.ID,
				"detail":     svc.LastProbeDetail,
				"kind":       kind,
			})
		}
		if svc.Health == store.HealthRateLimited {
			incidents = append(incidents, map[string]any{
				"title":      "Limitation amont (429)",
				"service":    svc.Name,
				"host_id":    svc.HostID,
				"service_id": svc.ID,
				"detail":     svc.LastProbeDetail,
				"kind":       "rate_limited",
			})
		}
		if svc.SuspendedUntil != nil && time.Now().Before(*svc.SuspendedUntil) {
			incidents = append(incidents, map[string]any{
				"title":      "Suspension temporaire du trafic",
				"service":    svc.Name,
				"host_id":    svc.HostID,
				"service_id": svc.ID,
				"detail":     "jusqu’à " + svc.SuspendedUntil.Format(time.RFC3339),
				"kind":       "suspended",
			})
		}
		adm := a.Fleet.Admission(svc.ID)
		if svc.DesiredState == store.DesiredMaintenance || adm == store.AdmissionDraining || adm == store.AdmissionClosed {
			title := "Maintenance / hors trafic"
			kind := "maintenance"
			detail := desiredLabel(svc.DesiredState) + " · " + admissionLabel(adm)
			if adm == store.AdmissionDraining {
				title = "Drainage en cours"
				kind = "draining"
			} else if adm == store.AdmissionClosed && svc.DesiredState == store.DesiredMaintenance {
				title = "Nœud retiré du trafic (maintenance)"
			}
			incidents = append(incidents, map[string]any{
				"title":      title,
				"service":    svc.Name,
				"host_id":    svc.HostID,
				"service_id": svc.ID,
				"detail":     detail,
				"kind":       kind,
			})
		}
	}
	settings, _ := a.Store.GetFleetSettings(r.Context())
	writeJSON(w, map[string]any{
		"environment":                a.EnvLabel,
		"refreshed_at":               time.Now().UTC(),
		"incidents":                  incidents,
		"capacity_used":              occupied,
		"capacity_total":             capacity,
		"active_requests":            len(active),
		"queue_depth":                a.Fleet.QueueDepth(),
		"gpu":                        fleetGPUSummary(hosts),
		"routing_policy":             settings.RoutingPolicy,
		"sticky_enabled":             settings.StickyEnabled,
		"sticky_ttl_seconds":         settings.StickyTTLSeconds,
		"warm_pool_enabled":          settings.WarmPoolEnabled,
		"warm_pool_size":             settings.WarmPoolSize,
		"context_mode":               settings.ContextMode,
		"context_max_tokens":         settings.ContextMaxTokens,
		"stream_coalesce_ms":         settings.StreamCoalesceMs,
		"stream_write_timeout_ms":    settings.StreamWriteTimeoutMs,
		"embed_batch_max":            settings.EmbedBatchMax,
		"embed_batch_concurrency":    settings.EmbedBatchConcurrency,
		"response_cache_enabled":     settings.ResponseCacheEnabled,
		"response_cache_ttl_seconds": settings.ResponseCacheTTLSeconds,
		"soft_limits_enabled":        settings.SoftLimitsEnabled,
		"priority_queue_enabled":     settings.PriorityQueueEnabled,
		"metrics_enabled":            settings.MetricsEnabled,
		"metrics_sample_size":        settings.MetricsSampleSize,
		"inventory_ttl_seconds":      settings.InventoryTTLSeconds,
	})
}

func (a *API) handleFleet(w http.ResponseWriter, r *http.Request) {
	hosts, err := a.Store.ListHosts(r.Context())
	if err != nil {
		http.Error(w, `{"error":"inventaire indisponible"}`, http.StatusInternalServerError)
		return
	}
	services, err := a.Store.ListServices(r.Context())
	if err != nil {
		http.Error(w, `{"error":"inventaire indisponible"}`, http.StatusInternalServerError)
		return
	}
	models, err := a.Store.ListModels(r.Context())
	if err != nil {
		http.Error(w, `{"error":"inventaire indisponible"}`, http.StatusInternalServerError)
		return
	}
	modelsBySvc := map[string][]string{}
	for _, m := range models {
		modelsBySvc[m.ServiceID] = append(modelsBySvc[m.ServiceID], m.PublicName)
	}
	hostByID := map[string]store.Host{}
	for _, h := range hosts {
		hostByID[h.ID] = h
	}

	type hostRow struct {
		ID                 string            `json:"id"`
		Name               string            `json:"name"`
		AgentConfigured    bool              `json:"agent_configured"`
		AgentReachable     bool              `json:"agent_reachable"`
		AgentStatusLabel   string            `json:"agent_status_label"`
		AgentBaseURL       string            `json:"agent_base_url,omitempty"`
		AgentVersion       string            `json:"agent_version,omitempty"`
		DeclaredCapacity   int               `json:"declared_capacity"`
		HeartbeatAt        *time.Time        `json:"heartbeat_at,omitempty"`
		InventoryUpdatedAt *time.Time        `json:"inventory_updated_at,omitempty"`
		CPU                string            `json:"cpu"`
		GPU                string            `json:"gpu"`
		Driver             string            `json:"driver"`
		VRAMMB             int               `json:"vram_mb"`
		VRAMFreeMB         int               `json:"vram_free_mb"`
		LastError          string            `json:"last_error,omitempty"`
		Fingerprint        string            `json:"fingerprint,omitempty"`
		HealthScore        int               `json:"health_score"`
		Quarantined        bool              `json:"quarantined"`
		QuarantineReason   string            `json:"quarantine_reason,omitempty"`
		GPUVendor          string            `json:"gpu_vendor,omitempty"`
		SuggestedCapacity  int               `json:"suggested_capacity,omitempty"`
		Labels             map[string]string `json:"labels,omitempty"`
	}
	type serviceRow struct {
		HostName       string               `json:"host_name"`
		HostID         string               `json:"host_id"`
		ServiceID      string               `json:"service_id"`
		ServiceName    string               `json:"service_name"`
		Kind           string               `json:"kind"`
		Health         store.HealthStatus   `json:"health"`
		HealthLabel    string               `json:"health_label"`
		DesiredState   store.DesiredState   `json:"desired_state"`
		Admission      store.AdmissionState `json:"admission"`
		AdmissionLabel string               `json:"admission_label"`
		Active         int                  `json:"active"`
		Capacity       int                  `json:"capacity"`
		Models         []string             `json:"models"`
		LastProbeAt     *time.Time           `json:"last_probe_at,omitempty"`
		LastProbeDetail string               `json:"last_probe_detail,omitempty"`
		SuspendedUntil  *time.Time           `json:"suspended_until,omitempty"`
		GPU             string               `json:"gpu"`
		HostAgent       map[string]any       `json:"host_agent"`
		NodeState       string               `json:"node_state"`
		NodeStateLabel  string               `json:"node_state_label"`
		VRAMMB          int                  `json:"vram_mb"`
		VRAMFreeMB      int                  `json:"vram_free_mb"`
		VRAMUsedRatio   float64              `json:"vram_used_ratio"`
		StickySessions  int                  `json:"sticky_sessions"`
		IsCanary        bool                 `json:"is_canary"`
	}
	rows := make([]serviceRow, 0, len(services))
	hostRows := make([]hostRow, 0, len(hosts))
	for _, host := range hosts {
		labels := map[string]string{}
		_ = json.Unmarshal([]byte(nonEmptyJSON(host.LabelsJSON, "{}")), &labels)
		hostRows = append(hostRows, hostRow{
			ID:                 host.ID,
			Name:               host.Name,
			AgentConfigured:    host.AgentBaseURL != "" && host.AgentToken != "",
			AgentReachable:     hostAgentReachable(host),
			AgentStatusLabel:   hostAgentStatusLabel(host),
			AgentBaseURL:       host.AgentBaseURL,
			AgentVersion:       host.AgentVersion,
			DeclaredCapacity:   host.AgentDeclaredCapacity,
			HeartbeatAt:        host.AgentHeartbeatAt,
			InventoryUpdatedAt: host.InventoryUpdatedAt,
			CPU:                hostCPU(host),
			GPU:                hostGPU(host),
			Driver:             host.GPUDriver,
			VRAMMB:             host.GPUVRAMMB,
			VRAMFreeMB:         host.GPUVRAMFreeMB,
			LastError:          hostDisplayError(host),
			Fingerprint:        host.Fingerprint,
			HealthScore:        host.HealthScore,
			Quarantined:        host.Quarantined,
			QuarantineReason:   host.QuarantineReason,
			GPUVendor:          host.GPUVendor,
			SuggestedCapacity:  host.SuggestedCapacity,
			Labels:             labels,
		})
	}
	canaryTargets := a.listCanaryTargets(r.Context())
	stickyBySvc := stickyCounts(a)
	topoNodes := make([]topologyNode, 0, len(services))
	for _, svc := range services {
		hostName := ""
		hostID := ""
		host := store.Host{}
		if svc.HostID != nil {
			if h, ok := hostByID[*svc.HostID]; ok {
				hostName = h.Name
				hostID = h.ID
				host = h
			}
		}
		adm := a.Fleet.Admission(svc.ID)
		active := a.Fleet.ActiveCount(svc.ID)
		cap := svc.Capacity
		if cap < 1 {
			cap = 1
		}
		load := float64(active) / float64(cap)
		isCanary := canaryTargets[svc.ID]
		state := SemanticNodeState(svc.Health, adm, svc.DesiredState, isCanary)
		stickyN := stickyBySvc[svc.ID]
		models := modelsBySvc[svc.ID]
		if models == nil {
			models = []string{}
		}
		rows = append(rows, serviceRow{
			HostName:       hostName,
			HostID:         hostID,
			ServiceID:      svc.ID,
			ServiceName:    svc.Name,
			Kind:           svc.Kind,
			Health:         svc.Health,
			HealthLabel:    healthLabel(svc.Health),
			DesiredState:   svc.DesiredState,
			Admission:      adm,
			AdmissionLabel: admissionLabel(adm),
			Active:         active,
			Capacity:       svc.Capacity,
			Models:          models,
			LastProbeAt:     svc.LastProbeAt,
			LastProbeDetail: svc.LastProbeDetail,
			SuspendedUntil:  svc.SuspendedUntil,
			GPU:             hostGPU(host),
			HostAgent:       hostAgentView(host),
			NodeState:       state,
			NodeStateLabel:  nodeStateLabel(state),
			VRAMMB:          host.GPUVRAMMB,
			VRAMFreeMB:      host.GPUVRAMFreeMB,
			VRAMUsedRatio:   vramUsedRatio(host.GPUVRAMMB, host.GPUVRAMFreeMB),
			StickySessions:  stickyN,
			IsCanary:        isCanary,
		})
		// Topology focuses on LLM nodes (skip MCP-only services without capacity seats).
		if svc.Kind == "mcp" {
			continue
		}
		label := hostName
		if label == "" {
			label = svc.Name
		}
		topoNodes = append(topoNodes, topologyNode{
			ServiceID:      svc.ID,
			HostName:       hostName,
			ServiceName:    svc.Name,
			Label:          label,
			State:          state,
			StateLabel:     nodeStateLabel(state),
			Active:         active,
			Capacity:       svc.Capacity,
			Load:           load,
			Models:         models,
			VRAMMB:         host.GPUVRAMMB,
			VRAMFreeMB:     host.GPUVRAMFreeMB,
			VRAMUsedRatio:  vramUsedRatio(host.GPUVRAMMB, host.GPUVRAMFreeMB),
			StickySessions: stickyN,
			IsCanary:       isCanary,
		})
	}
	sort.Slice(topoNodes, func(i, j int) bool {
		if topoNodes[i].HostName == topoNodes[j].HostName {
			return topoNodes[i].ServiceName < topoNodes[j].ServiceName
		}
		return topoNodes[i].HostName < topoNodes[j].HostName
	})
	a.sampleHeatmap(topoNodes)
	writeJSON(w, map[string]any{
		"environment":   a.EnvLabel,
		"refreshed_at":  time.Now().UTC(),
		"services":      rows,
		"hosts":         hostRows,
		"onboarding_ui": "/flotte/onboarding",
		"topology": map[string]any{
			"nodes":  topoNodes,
			"links":  buildTopologyLinks(topoNodes),
			"legend": legendPayload(),
		},
		"load_heatmap": a.heatmapPayload(),
	})
}

func (a *API) handleHostRoutes(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/admin/hosts/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 2 && parts[1] == "agent" {
		a.handleHostAgentConfig(w, r, parts[0])
		return
	}
	if len(parts) == 3 && parts[1] == "agent" && parts[2] == "test" {
		a.handleHostAgentTest(w, r, parts[0])
		return
	}
	if a.handleLot23HostRoute(w, r, parts[0], parts) {
		return
	}
	if len(parts) < 3 || parts[1] != "services" {
		http.NotFound(w, r)
		return
	}
	hostName := parts[0]
	serviceName := parts[2]
	action := ""
	if len(parts) >= 4 {
		action = parts[3]
	}

	svc, host, err := a.Store.GetServiceByHostAndName(r.Context(), hostName, serviceName)
	if err != nil {
		http.Error(w, `{"error":"service introuvable"}`, http.StatusNotFound)
		return
	}

	switch {
	case action == "" && r.Method == http.MethodGet:
		a.writeServiceDetail(w, r, host, svc)
	case action == "drain" && r.Method == http.MethodPost:
		a.handleDrain(w, r, svc)
	case action == "admit" && r.Method == http.MethodPost:
		a.handleAdmit(w, r, svc)
	case action == "token" && r.Method == http.MethodPost:
		a.handleUpdateToken(w, r, svc)
	case action == "tls" && r.Method == http.MethodPost:
		a.handleUpdateUpstreamTLS(w, r, svc)
	case action == "stop" && r.Method == http.MethodPost:
		a.handleRemote(w, r, svc, "stop")
	case action == "restart" && r.Method == http.MethodPost:
		a.handleRemote(w, r, svc, "restart")
	case action == "start" && r.Method == http.MethodPost:
		a.handleRemote(w, r, svc, "start")
	case action == "remote-status" && r.Method == http.MethodGet:
		a.handleRemoteStatus(w, r, svc)
	case action == "operations" && len(parts) >= 5 && r.Method == http.MethodGet:
		a.handleRemoteOperation(w, r, parts[4])
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *API) writeServiceDetail(w http.ResponseWriter, r *http.Request, host store.Host, svc store.Service) {
	models, _ := a.Store.ListModelsForService(r.Context(), svc.ID)
	ops, _ := a.Store.ListOperations(r.Context(), svc.ID, 20)
	adm := a.Fleet.Admission(svc.ID)
	caps := a.Controller.Capabilities(r.Context(), svc.ID)
	modelRows := make([]map[string]any, 0, len(models))
	for _, m := range models {
		stale := m.StaleAfter != nil && time.Now().After(*m.StaleAfter)
		modelRows = append(modelRows, map[string]any{
			"public_name":   m.PublicName,
			"upstream_name": m.UpstreamName,
			"digest":        m.Digest,
			"engine":        m.Engine,
			"last_seen_at":  m.LastSeenAt,
			"stale":         stale,
		})
	}
	writeJSON(w, map[string]any{
		"host":               host,
		"service":            publicService(svc),
		"health_label":       healthLabel(svc.Health),
		"desired_label":      desiredLabel(svc.DesiredState),
		"admission":          adm,
		"admission_label":    admissionLabel(adm),
		"active_requests":    a.Fleet.ActiveRequests(svc.ID),
		"active":             a.Fleet.ActiveCount(svc.ID),
		"capacity":           svc.Capacity,
		"models":             modelNames(models),
		"model_details":      modelRows,
		"routable_now":       adm == store.AdmissionAdmitting && svc.Health == store.HealthHealthy && (svc.SuspendedUntil == nil || time.Now().After(*svc.SuspendedUntil)),
		"operations":         ops,
		"remote_control":     caps,
		"remote_control_msg": remoteControlMsg(caps, host),
		"remote_configured":  caps.Start || caps.Stop || caps.Restart || caps.Status,
		"agent_base_url":     host.AgentBaseURL,
		"host_agent":         hostAgentView(host),
		"cpu":                hostCPU(host),
		"gpu":                hostGPU(host),
		"environment":        a.EnvLabel,
		"diagnostic":         diagnosticView(svc),
	})
}

func remoteControlMsg(caps connectors.Capabilities, host store.Host) string {
	if caps.Start || caps.Stop || caps.Restart || caps.Status {
		if host.AgentBaseURL != "" {
			return "Agent local configuré (" + host.AgentBaseURL + ")"
		}
		return "Connecteur de pilotage actif"
	}
	return "Pilotage distant non configuré"
}

func diagnosticView(svc store.Service) map[string]any {
	label := healthLabel(svc.Health)
	kind := string(svc.Health)
	switch svc.Health {
	case store.HealthAuthRefused:
		label = "Authentification amont refusée"
		kind = "auth_refused"
	case store.HealthUnhealthy:
		label = "Hôte ou service injoignable"
		kind = "host_down"
	case store.HealthRateLimited:
		label = "Limitation amont (429)"
		kind = "rate_limited"
	case store.HealthHealthy:
		label = "Sain"
		kind = "healthy"
	}
	return map[string]any{
		"kind":             kind,
		"label":            label,
		"detail":           svc.LastProbeDetail,
		"last_probe_at":    svc.LastProbeAt,
		"suspended_until":  svc.SuspendedUntil,
		"consecutive_fail": svc.ConsecutiveFailures,
	}
}

func modelNames(models []store.ModelReplica) []string {
	out := make([]string, 0, len(models))
	for _, m := range models {
		out = append(out, m.PublicName)
	}
	return out
}

func (a *API) handleDrain(w http.ResponseWriter, r *http.Request, svc store.Service) {
	if !auth.CanOperateFleet(store.Role(r.Header.Get("X-Uniflot-Role"))) {
		http.Error(w, `{"error":"accès refusé pour ce rôle"}`, http.StatusForbidden)
		return
	}
	operator := r.Header.Get("X-Uniflot-User")
	if err := a.Store.SetDesiredState(r.Context(), svc.ID, store.DesiredMaintenance); err != nil {
		http.Error(w, `{"error":"échec mise à jour"}`, http.StatusInternalServerError)
		return
	}
	adm := a.Fleet.Drain(svc.ID)
	op, _ := a.Store.AddOperation(r.Context(), store.Operation{
		ServiceID: svc.ID,
		Action:    "Retirer du trafic",
		Operator:  operator,
		Result:    "accepté → " + string(adm),
		Detail:    admissionLabel(adm),
	})
	hostName := a.resolveHostName(r.Context(), svc)
	a.recordFleetEvent(r.Context(), store.AuditEvent{
		Actor:      operator,
		Role:       r.Header.Get("X-Uniflot-Role"),
		Action:     FleetActionDrain,
		TargetType: "service",
		TargetID:   svc.ID,
		Result:     string(adm),
		Detail:     "host=" + hostName + " service=" + svc.Name + " · " + admissionLabel(adm),
	})
	writeJSON(w, map[string]any{
		"ok":              true,
		"admission":       adm,
		"admission_label": admissionLabel(adm),
		"operation":       op,
		"steps": []string{
			"Commande acceptée",
			"Plus d’admission de nouvelles requêtes",
			"Attente de la fin des flux en cours",
		},
	})
}

func (a *API) handleAdmit(w http.ResponseWriter, r *http.Request, svc store.Service) {
	operator := r.Header.Get("X-Uniflot-User")
	fresh, err := a.Store.GetService(r.Context(), svc.ID)
	if err != nil {
		http.Error(w, `{"error":"service introuvable"}`, http.StatusNotFound)
		return
	}
	if fresh.Health != store.HealthHealthy {
		http.Error(w, `{"error":"santé insuffisante pour remettre en rotation"}`, http.StatusConflict)
		return
	}
	if a.Fleet.ActiveCount(svc.ID) > 0 && a.Fleet.Admission(svc.ID) == store.AdmissionDraining {
		http.Error(w, `{"error":"drainage encore en cours"}`, http.StatusConflict)
		return
	}
	_ = fresh // health already checked
	_ = a.Store.SetDesiredState(r.Context(), svc.ID, store.DesiredAdmitting)
	a.Fleet.Admit(svc.ID)
	op, _ := a.Store.AddOperation(r.Context(), store.Operation{
		ServiceID: svc.ID,
		Action:    "Remettre en rotation",
		Operator:  operator,
		Result:    "accepté → admitting",
	})
	hostName := a.resolveHostName(r.Context(), svc)
	a.recordFleetEvent(r.Context(), store.AuditEvent{
		Actor:      operator,
		Role:       r.Header.Get("X-Uniflot-Role"),
		Action:     FleetActionAdmit,
		TargetType: "service",
		TargetID:   svc.ID,
		Result:     "admitting",
		Detail:     "host=" + hostName + " service=" + svc.Name,
	})
	writeJSON(w, map[string]any{"ok": true, "operation": op})
}

func (a *API) handleUpdateToken(w http.ResponseWriter, r *http.Request, svc store.Service) {
	operator := r.Header.Get("X-Uniflot-User")
	var body struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Token == "" {
		http.Error(w, `{"error":"jeton requis"}`, http.StatusBadRequest)
		return
	}
	if err := a.Store.UpdateUpstreamToken(r.Context(), svc.ID, body.Token); err != nil {
		http.Error(w, `{"error":"échec mise à jour jeton"}`, http.StatusInternalServerError)
		return
	}
	op, _ := a.Store.AddOperation(r.Context(), store.Operation{
		ServiceID: svc.ID,
		Action:    "Renouveler jeton amont",
		Operator:  operator,
		Result:    "jeton mis à jour (service non redémarré)",
		Detail:    "La maintenance manuelle éventuelle reste prioritaire",
	})
	if a.SyncNow != nil {
		_ = a.SyncNow()
	}
	writeJSON(w, map[string]any{
		"ok":        true,
		"operation": op,
		"note":      "Le jeton a été mis à jour sans redémarrer le service ni lever une maintenance.",
	})
}

func (a *API) handleUpdateUpstreamTLS(w http.ResponseWriter, r *http.Request, svc store.Service) {
	operator := r.Header.Get("X-Uniflot-User")
	var body struct {
		TLSSkipVerify bool `json:"tls_skip_verify"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"corps invalide"}`, http.StatusBadRequest)
		return
	}
	if body.TLSSkipVerify && !httputil.AllowInsecureUpstreamTLS {
		http.Error(w, `{"error":"TLS skip verify refusé (DEMO_MODE ou ALLOW_INSECURE_UPSTREAM_TLS=true requis)"}`, http.StatusBadRequest)
		return
	}
	if err := a.Store.UpdateUpstreamTLSSkip(r.Context(), svc.ID, body.TLSSkipVerify); err != nil {
		http.Error(w, `{"error":"échec mise à jour TLS"}`, http.StatusInternalServerError)
		return
	}
	label := "désactivé"
	if body.TLSSkipVerify {
		label = "activé (équivalent curl -k)"
	}
	op, _ := a.Store.AddOperation(r.Context(), store.Operation{
		ServiceID: svc.ID,
		Action:    "TLS skip verify amont",
		Operator:  operator,
		Result:    label,
		Detail:    "certificats auto-signés Ollama/MCP — lab uniquement",
	})
	if a.SyncNow != nil {
		_ = a.SyncNow()
	}
	writeJSON(w, map[string]any{
		"ok":              true,
		"tls_skip_verify": body.TLSSkipVerify,
		"operation":       op,
		"note":            "Sondes et inférence utiliseront ce réglage immédiatement.",
	})
}

func (a *API) recordOp(ctx context.Context, op store.Operation) {
	if a.Store == nil {
		return
	}
	_, _ = a.Store.AddOperation(ctx, op)
}

func (a *API) recordAudit(ctx context.Context, ev store.AuditEvent) {
	if a.Store == nil {
		return
	}
	_, _ = a.Store.AddAuditEvent(ctx, ev)
}

func (a *API) handleRemote(w http.ResponseWriter, r *http.Request, svc store.Service, action string) {
	operator := r.Header.Get("X-Uniflot-User")
	role := store.Role(r.Header.Get("X-Uniflot-Role"))
	if !auth.CanRemoteControl(role) {
		a.recordOp(r.Context(), store.Operation{
			ServiceID: svc.ID,
			Action:    action,
			Operator:  operator,
			Result:    "refusé",
			Detail:    "rôle utilisateur chat — pilotage interdit",
		})
		a.recordAudit(r.Context(), store.AuditEvent{
			Actor: operator, Role: string(role), Action: "remote_" + action,
			TargetType: "service", TargetID: svc.ID, Result: "refusé",
			Detail: "utilisateur du chat ne peut pas arrêter/piloter",
		})
		http.Error(w, `{"error":"arrêt et pilotage refusés pour un utilisateur du chat"}`, http.StatusForbidden)
		return
	}

	caps := a.Controller.Capabilities(r.Context(), svc.ID)
	configured := caps.Start || caps.Stop || caps.Restart
	if !configured {
		a.recordOp(r.Context(), store.Operation{
			ServiceID: svc.ID,
			Action:    action,
			Operator:  operator,
			Result:    "refusé",
			Detail:    "Pilotage distant non configuré",
		})
		http.Error(w, `{"error":"Pilotage distant non configuré"}`, http.StatusNotImplemented)
		return
	}

	var body struct {
		SkipDrain bool `json:"skip_drain"`
		Confirm   bool `json:"confirm"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if !body.Confirm && action != "start" {
		http.Error(w, `{"error":"confirmation requise (confirm=true)"}`, http.StatusBadRequest)
		return
	}

	tracker := a.Ops
	if tracker == nil {
		tracker = connectors.NewOpTracker()
		a.Ops = tracker
	}
	op := tracker.Begin(svc.ID, action)
	steps := []string{"Commande acceptée"}

	// Before stop/restart: drain and wait for in-flight streams. Never force on timeout.
	if action == "stop" || action == "restart" {
		if !body.SkipDrain {
			if a.Store != nil {
				_ = a.Store.SetDesiredState(r.Context(), svc.ID, store.DesiredMaintenance)
			}
			adm := a.Fleet.Drain(svc.ID)
			tracker.Update(op.ID, connectors.PhaseDraining, "drainage "+string(adm))
			steps = append(steps, "Drainage demandé ("+string(adm)+")")
			timeout := a.DrainTimeout
			if timeout <= 0 {
				timeout = 2 * time.Minute
			}
			waitCtx, cancel := context.WithTimeout(r.Context(), timeout)
			err := a.Fleet.WaitUntilIdle(waitCtx, svc.ID)
			cancel()
			if err != nil {
				tracker.Update(op.ID, connectors.PhaseTimedOut, "délai de drainage dépassé — arrêt non forcé")
				a.recordOp(r.Context(), store.Operation{
					ServiceID: svc.ID, Action: action, Operator: operator,
					Result: "timeout drainage", Detail: "arrêt non forcé",
				})
				a.recordAudit(r.Context(), store.AuditEvent{
					Actor: operator, Role: string(role), Action: "remote_" + action,
					TargetType: "service", TargetID: svc.ID, Result: "timeout",
					Detail: "drainage non terminé — pas d’arrêt forcé", CorrelationID: op.ID,
				})
				writeJSON(w, map[string]any{
					"ok":           false,
					"operation_id": op.ID,
					"phase":        connectors.PhaseTimedOut,
					"error":        "délai de drainage dépassé — arrêt non forcé",
					"steps":        append(steps, "Timeout — commande agent non envoyée"),
					"note":         "Commande acceptée ≠ service arrêté. Aucun arrêt forcé.",
				})
				return
			}
			steps = append(steps, "Flux en cours terminés")
		}
	}

	var (
		agentOp string
		err     error
	)
	switch action {
	case "stop":
		agentOp, err = a.Controller.Stop(r.Context(), svc.ID)
	case "start":
		agentOp, err = a.Controller.Start(r.Context(), svc.ID)
	case "restart":
		agentOp, err = a.Controller.Restart(r.Context(), svc.ID)
	}
	if errors.Is(err, connectors.ErrNotConfigured) {
		tracker.Update(op.ID, connectors.PhaseFailed, "Pilotage distant non configuré")
		http.Error(w, `{"error":"Pilotage distant non configuré"}`, http.StatusNotImplemented)
		return
	}
	if err != nil {
		tracker.Update(op.ID, connectors.PhaseFailed, err.Error())
		a.recordOp(r.Context(), store.Operation{
			ServiceID: svc.ID, Action: action, Operator: operator,
			Result: "échec", Detail: err.Error(),
		})
		http.Error(w, `{"error":"échec pilotage"}`, http.StatusBadGateway)
		return
	}
	tracker.SetAgentOp(op.ID, agentOp)
	tracker.Update(op.ID, connectors.PhaseCommandAccepted, "commande agent acceptée")
	steps = append(steps, "Commande agent acceptée (≠ redémarré ≠ prêt au trafic)")

	// Best-effort poll until agent reports completion (bounded).
	if ha, ok := a.Controller.(*connectors.HostAgentController); ok && agentOp != "" {
		pollCtx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		for {
			ref, err := ha.RefreshAgentOperation(pollCtx, agentOp)
			if err == nil && (ref.Phase == connectors.PhaseCompleted || ref.Phase == connectors.PhaseFailed) {
				tracker.Update(op.ID, ref.Phase, ref.Detail)
				if ref.Phase == connectors.PhaseCompleted {
					steps = append(steps, "Agent: opération terminée sur l’hôte")
					steps = append(steps, "Pas encore prêt au trafic — vérifier santé puis Remettre en rotation")
				} else {
					steps = append(steps, "Agent: échec — "+ref.Detail)
				}
				break
			}
			if pollCtx.Err() != nil {
				steps = append(steps, "Suivi agent encore en cours (phase command_accepted)")
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
	} else {
		tracker.Update(op.ID, connectors.PhaseCompleted, "connecteur local/simu terminé")
		steps = append(steps, "Opération connecteur terminée")
		steps = append(steps, "Pas encore prêt au trafic — vérifier santé puis Remettre en rotation")
	}

	final, _ := tracker.Get(op.ID)
	a.recordOp(r.Context(), store.Operation{
		ServiceID: svc.ID, Action: action, Operator: operator,
		Result: string(final.Phase), Detail: final.Detail,
	})
	a.recordAudit(r.Context(), store.AuditEvent{
		Actor: operator, Role: string(role), Action: "remote_" + action,
		TargetType: "service", TargetID: svc.ID, Result: string(final.Phase),
		Detail: final.Detail, CorrelationID: op.ID,
	})

	// Trigger a health/sync probe so readiness can be observed separately.
	if a.SyncNow != nil {
		_ = a.SyncNow()
	}

	writeJSON(w, map[string]any{
		"ok":           final.Phase == connectors.PhaseCompleted || final.Phase == connectors.PhaseCommandAccepted,
		"operation_id": op.ID,
		"phase":        final.Phase,
		"detail":       final.Detail,
		"steps":        steps,
		"note":         "Commande acceptée ≠ service redémarré ≠ prêt à reprendre du trafic",
	})
}

func (a *API) handleHostAgentConfig(w http.ResponseWriter, r *http.Request, hostName string) {
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil {
		http.Error(w, `{"error":"hôte introuvable"}`, http.StatusNotFound)
		return
	}
	operator := r.Header.Get("X-Uniflot-User")
	role := store.Role(r.Header.Get("X-Uniflot-Role"))
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, map[string]any{
			"host":                  host.Name,
			"agent_base_url":        host.AgentBaseURL,
			"agent_configured":      host.AgentBaseURL != "" && host.AgentToken != "",
			"agent_tls_skip_verify": host.AgentTLSSkipVerify,
			"token_set":             host.AgentToken != "",
			"agent":                 hostAgentView(host),
		})
	case http.MethodPut, http.MethodPost:
		if role != store.RoleAdmin {
			http.Error(w, `{"error":"administrateur requis"}`, http.StatusForbidden)
			return
		}
		var body struct {
			BaseURL       string `json:"agent_base_url"`
			Token         string `json:"agent_token"`
			TLSSkipVerify bool   `json:"agent_tls_skip_verify"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
			return
		}
		token := body.Token
		if token == "" {
			token = host.AgentToken
		}
		if err := a.Store.UpdateHostAgent(r.Context(), host.ID, body.BaseURL, token, body.TLSSkipVerify); err != nil {
			http.Error(w, `{"error":"échec enregistrement"}`, http.StatusInternalServerError)
			return
		}
		_, _ = a.Store.AddAuditEvent(r.Context(), store.AuditEvent{
			Actor: operator, Role: string(role), Action: "configure_host_agent",
			TargetType: "host", TargetID: host.ID, Result: "ok",
			Detail: body.BaseURL,
		})
		writeJSON(w, map[string]any{"ok": true})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *API) handleHostAgentTest(w http.ResponseWriter, r *http.Request, hostName string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil {
		http.Error(w, `{"error":"hôte introuvable"}`, http.StatusNotFound)
		return
	}
	ha, ok := a.Controller.(*connectors.HostAgentController)
	if !ok {
		http.Error(w, `{"error":"connecteur host-agent indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	info, err := ha.ReadAgentInfo(r.Context(), connectors.HostAgentEndpoint{
		BaseURL:       host.AgentBaseURL,
		Token:         host.AgentToken,
		TLSSkipVerify: host.AgentTLSSkipVerify,
	})
	if err != nil {
		http.Error(w, `{"error":"test de connectivité échoué"}`, http.StatusBadGateway)
		return
	}
	snap := a.applyAgentSnapshot(r.Context(), host, info)
	_ = a.Store.UpdateHostAgentSnapshot(r.Context(), host.ID, snap)
	// Fingerprint collision / re-enroll: keep name, surface match.
	if info.Fingerprint != "" {
		if other, err := a.Store.GetHostByFingerprint(r.Context(), info.Fingerprint); err == nil && other.ID != host.ID {
			a.recordAudit(r.Context(), store.AuditEvent{
				Actor: r.Header.Get("X-Uniflot-User"), Role: r.Header.Get("X-Uniflot-Role"),
				Action: FleetActionEnroll, TargetType: "host", TargetID: host.ID,
				Result: "fingerprint_collision", Detail: "other=" + other.Name,
			})
		}
	}
	a.recordAudit(r.Context(), store.AuditEvent{
		Actor:      r.Header.Get("X-Uniflot-User"),
		Role:       r.Header.Get("X-Uniflot-Role"),
		Action:     FleetActionEnroll,
		TargetType: "host",
		TargetID:   host.ID,
		Result:     "connectivity_ok",
		Detail:     "host=" + host.Name + " version=" + info.Version,
	})
	writeJSON(w, map[string]any{
		"ok":                  true,
		"host":                host.Name,
		"agent_version":       info.Version,
		"declared_capacity":   info.DeclaredCapacity,
		"suggested_capacity":  info.SuggestedCapacity,
		"fingerprint":         info.Fingerprint,
		"hardware":            info.Hardware,
		"hardware_profile":    info.HardwareProfile,
		"discovered_services": info.DiscoveredServices,
		"health_score":        snap.HealthScore,
		"heartbeat_at":        info.HeartbeatAt,
		"note":                "Connectivité validée — inventaire + découverte services + score santé mis à jour.",
	})
}

func (a *API) handleHostOnboarding(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if store.Role(r.Header.Get("X-Uniflot-Role")) != store.RoleAdmin {
		http.Error(w, `{"error":"administrateur requis"}`, http.StatusForbidden)
		return
	}
	var body struct {
		HostName         string `json:"host_name"`
		AgentBaseURL     string `json:"agent_base_url"`
		AgentToken       string `json:"agent_token"`
		AgentTLSSkip     bool   `json:"agent_tls_skip_verify"`
		ServiceName      string `json:"service_name"`
		SystemdUnit      string `json:"systemd_unit"`
		DeclaredCapacity int    `json:"declared_capacity"`
		SSHTarget        string `json:"ssh_target"`
		Labels           map[string]string `json:"labels"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
		return
	}
	identity := resolveHostIdentity(body.AgentBaseURL, body.HostName)
	if name, _ := identity["host_name"].(string); name != "" {
		body.HostName = name
	}
	body.HostName = strings.TrimSpace(body.HostName)
	if body.HostName == "" {
		http.Error(w, `{"error":"nom d’hôte requis (ou URL agent pour déduction)"}`, http.StatusBadRequest)
		return
	}
	if body.ServiceName == "" {
		body.ServiceName = "ollama"
	}
	if body.SystemdUnit == "" {
		body.SystemdUnit = "ollama.service"
	}
	if body.DeclaredCapacity <= 0 {
		body.DeclaredCapacity = 1
	}
	host, _, err := a.Store.EnsureHost(r.Context(), body.HostName)
	if err != nil {
		http.Error(w, `{"error":"création hôte impossible"}`, http.StatusInternalServerError)
		return
	}
	token := strings.TrimSpace(body.AgentToken)
	if token == "" {
		token = randomToken()
	}
	if body.AgentBaseURL != "" {
		if err := a.Store.UpdateHostAgent(r.Context(), host.ID, body.AgentBaseURL, token, body.AgentTLSSkip); err != nil {
			http.Error(w, `{"error":"échec enregistrement"}`, http.StatusInternalServerError)
			return
		}
	}
	if body.Labels != nil {
		b, _ := json.Marshal(body.Labels)
		_ = a.Store.UpdateHostLabels(r.Context(), host.ID, string(b))
	}
	configPath := "/etc/uniflot/host-agent.yaml"
	oneLiner := hostInstallOneLiner(body.HostName, token, body.ServiceName, body.SystemdUnit, body.DeclaredCapacity)
	sshTarget := strings.TrimSpace(body.SSHTarget)
	sshCommand := ""
	if sshTarget != "" {
		sshCommand = fmt.Sprintf("ssh -o StrictHostKeyChecking=accept-new %s 'bash -s' <<'UNIFLOT_EOF'\n%s\nUNIFLOT_EOF", sshTarget, oneLiner)
	}
	writeJSON(w, map[string]any{
		"host":                   body.HostName,
		"identity":               identity,
		"agent_base_url":         body.AgentBaseURL,
		"agent_token":            token,
		"config_path":            configPath,
		"systemd_unit_path":      "/etc/systemd/system/uniflot-host-agent.service",
		"install_one_liner":      oneLiner,
		"ssh_bootstrap":          sshCommand,
		"connectivity_test_curl": connectivityCurl(body.AgentBaseURL, token, body.AgentTLSSkip),
		"save_note":              "La configuration agent est enregistrée côté console ; le test de connectivité reste à lancer après installation.",
		"real_host_gap":          "La recette UNI-8 sur un vrai hôte Ubuntu reste bloquée séparément : ce wizard couvre le bootstrap, l’inventaire et la validation de connectivité.",
		"next_steps": []string{
			"Exécuter le one-liner (écrit config + unité systemd + installe le binaire si absent, puis démarre le service)",
			"Sans Go sur l’hôte : préposer le binaire via UNIFLOT_HOST_AGENT_BIN=/chemin/uniflot-host-agent",
			"Vérifier curl http://127.0.0.1:9100/healthz sur l’hôte (port agent ≠ Ollama)",
			"Revenir dans la console puis lancer “Tester la connectivité” (détecte services + fingerprint + GPU)",
		},
	})
}

func (a *API) handleRemoteStatus(w http.ResponseWriter, r *http.Request, svc store.Service) {
	st, err := a.Controller.Status(r.Context(), svc.ID)
	if errors.Is(err, connectors.ErrNotConfigured) {
		http.Error(w, `{"error":"Pilotage distant non configuré"}`, http.StatusNotImplemented)
		return
	}
	if err != nil {
		http.Error(w, `{"error":"statut agent indisponible"}`, http.StatusBadGateway)
		return
	}
	writeJSON(w, map[string]any{
		"service_id":     svc.ID,
		"agent_state":    st,
		"gateway_health": svc.Health,
		"admission":      a.Fleet.Admission(svc.ID),
		"note":           "État agent ≠ santé passerelle ≠ admission trafic",
	})
}

func (a *API) handleRemoteOperation(w http.ResponseWriter, r *http.Request, opID string) {
	if a.Ops == nil {
		http.Error(w, `{"error":"opération introuvable"}`, http.StatusNotFound)
		return
	}
	op, ok := a.Ops.Get(opID)
	if !ok {
		http.Error(w, `{"error":"opération introuvable"}`, http.StatusNotFound)
		return
	}
	if ha, ok := a.Controller.(*connectors.HostAgentController); ok && op.AgentOpID != "" {
		if ref, err := ha.RefreshAgentOperation(r.Context(), op.AgentOpID); err == nil {
			if ref.Phase == connectors.PhaseCompleted || ref.Phase == connectors.PhaseFailed {
				a.Ops.Update(op.ID, ref.Phase, ref.Detail)
				op, _ = a.Ops.Get(op.ID)
			}
		}
	}
	writeJSON(w, op)
}

func (a *API) handleSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if a.SyncNow == nil {
		http.Error(w, `{"error":"sync indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	if err := a.SyncNow(); err != nil {
		http.Error(w, `{"error":"sync échouée"}`, http.StatusBadGateway)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (a *API) handleModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	replicas, err := a.Store.ListModels(r.Context())
	if err != nil {
		http.Error(w, `{"error":"inventaire indisponible"}`, http.StatusInternalServerError)
		return
	}
	services, _ := a.Store.ListServices(r.Context())
	hosts, _ := a.Store.ListHosts(r.Context())
	hostByID := map[string]string{}
	for _, h := range hosts {
		hostByID[h.ID] = h.Name
	}
	svcMeta := map[string]map[string]any{}
	for _, svc := range services {
		hostName := ""
		if svc.HostID != nil {
			hostName = hostByID[*svc.HostID]
		}
		svcMeta[svc.ID] = map[string]any{
			"service_id":   svc.ID,
			"service_name": svc.Name,
			"host_name":    hostName,
			"health":       svc.Health,
			"health_label": healthLabel(svc.Health),
			"admission":    a.Fleet.Admission(svc.ID),
			"active":       a.Fleet.ActiveCount(svc.ID),
			"capacity":     svc.Capacity,
			"load_ratio":   float64(a.Fleet.ActiveCount(svc.ID)) / float64(maxInt(svc.Capacity, 1)),
		}
	}
	fed := router.Federate(replicas, router.FederateOptions{Now: time.Now().UTC()})
	settings, _ := a.Store.GetFleetSettings(r.Context())
	overrides, _ := a.Store.ListModelOverrides(r.Context())
	overrideMap := map[string]store.RoutingPolicy{}
	for _, o := range overrides {
		overrideMap[o.PublicName] = o.RoutingPolicy
	}

	type replicaView struct {
		ServiceID    string  `json:"service_id"`
		ServiceName  string  `json:"service_name"`
		HostName     string  `json:"host_name"`
		UpstreamName string  `json:"upstream_name"`
		Digest       string  `json:"digest"`
		Active       int     `json:"active"`
		Capacity     int     `json:"capacity"`
		LoadRatio    float64 `json:"load_ratio"`
		HealthLabel  string  `json:"health_label"`
		Admission    string  `json:"admission"`
		Exclusion    string  `json:"exclusion,omitempty"`
		Stale        bool    `json:"stale"`
	}
	type modelView struct {
		PublicName     string        `json:"public_name"`
		Engine         string        `json:"engine"`
		Digest         string        `json:"digest"`
		IdentityKey    string        `json:"identity_key"`
		Policy         string        `json:"policy"`
		PolicyOverride bool          `json:"policy_override"`
		Replicas       []replicaView `json:"replicas"`
		LastSeenAt     time.Time     `json:"last_seen_at"`
	}
	out := make([]modelView, 0, len(fed))
	for _, m := range fed {
		policy := string(settings.RoutingPolicy)
		overridden := false
		if p, ok := overrideMap[m.PublicName]; ok {
			policy = string(p)
			overridden = true
		}
		reps := make([]replicaView, 0, len(m.Replicas))
		for _, rep := range m.Replicas {
			meta := svcMeta[rep.ServiceID]
			exclusion := ""
			adm, _ := meta["admission"].(store.AdmissionState)
			if adm != store.AdmissionAdmitting {
				exclusion = "hors admission"
			}
			hl, _ := meta["health_label"].(string)
			if hl != "Sain" {
				if exclusion != "" {
					exclusion += " · "
				}
				exclusion += hl
			}
			if rep.Stale {
				if exclusion != "" {
					exclusion += " · "
				}
				exclusion += "inventaire périmé"
			}
			reps = append(reps, replicaView{
				ServiceID:    rep.ServiceID,
				ServiceName:  str(meta["service_name"]),
				HostName:     str(meta["host_name"]),
				UpstreamName: rep.UpstreamName,
				Digest:       rep.Digest,
				Active:       intOr(meta["active"]),
				Capacity:     intOr(meta["capacity"]),
				LoadRatio:    floatOr(meta["load_ratio"]),
				HealthLabel:  hl,
				Admission:    string(adm),
				Exclusion:    exclusion,
				Stale:        rep.Stale,
			})
		}
		out = append(out, modelView{
			PublicName:     m.PublicName,
			Engine:         m.Engine,
			Digest:         m.Digest,
			IdentityKey:    m.Identity,
			Policy:         policy,
			PolicyOverride: overridden,
			Replicas:       reps,
			LastSeenAt:     m.LastSeenAt,
		})
	}
	writeJSON(w, map[string]any{
		"environment":                a.EnvLabel,
		"refreshed_at":               time.Now().UTC(),
		"global_policy":              settings.RoutingPolicy,
		"inventory_ttl_seconds":      settings.InventoryTTLSeconds,
		"inventory_ttl_note":         "En cas d’échec de synchronisation partiel, le dernier inventaire connu est conservé pendant ce TTL (secondes), sans vider les autres serveurs.",
		"sticky_enabled":             settings.StickyEnabled,
		"sticky_ttl_seconds":         settings.StickyTTLSeconds,
		"warm_pool_enabled":          settings.WarmPoolEnabled,
		"warm_pool_size":             settings.WarmPoolSize,
		"warm_keep_alive":            settings.WarmKeepAlive,
		"context_mode":               settings.ContextMode,
		"context_max_tokens":         settings.ContextMaxTokens,
		"stream_coalesce_ms":         settings.StreamCoalesceMs,
		"stream_coalesce_max_bytes":  settings.StreamCoalesceMaxBytes,
		"stream_write_timeout_ms":    settings.StreamWriteTimeoutMs,
		"embed_batch_max":            settings.EmbedBatchMax,
		"embed_batch_concurrency":    settings.EmbedBatchConcurrency,
		"response_cache_enabled":     settings.ResponseCacheEnabled,
		"response_cache_ttl_seconds": settings.ResponseCacheTTLSeconds,
		"response_cache_max_entries": settings.ResponseCacheMaxEntries,
		"soft_limits_enabled":        settings.SoftLimitsEnabled,
		"soft_rpm_wait_ms":           settings.SoftRPMWaitMs,
		"priority_queue_enabled":     settings.PriorityQueueEnabled,
		"queue_wait_vip_ms":          settings.QueueWaitVIPMs,
		"queue_wait_batch_ms":        settings.QueueWaitBatchMs,
		"metrics_enabled":            settings.MetricsEnabled,
		"metrics_sample_size":        settings.MetricsSampleSize,
		"models":                     out,
		"overrides":                  overrides,
	})
}

func (a *API) handleModelRoutes(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/api/admin/models/")
	name = strings.Trim(name, "/")
	if name == "" {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(name, "/override") {
		public := strings.TrimSuffix(name, "/override")
		public = strings.Trim(public, "/")
		switch r.Method {
		case http.MethodPut, http.MethodPost:
			var body struct {
				Policy string `json:"policy"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
				return
			}
			o, err := a.Store.UpsertModelOverride(r.Context(), public, store.RoutingPolicy(body.Policy))
			if err != nil {
				http.Error(w, `{"error":"échec"}`, http.StatusInternalServerError)
				return
			}
			writeJSON(w, o)
		case http.MethodDelete:
			if err := a.Store.DeleteModelOverride(r.Context(), public); err != nil {
				http.Error(w, `{"error":"échec"}`, http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}
	http.NotFound(w, r)
}

func (a *API) handleRouting(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		settings, err := a.Store.GetFleetSettings(r.Context())
		if err != nil {
			http.Error(w, `{"error":"réglages indisponibles"}`, http.StatusInternalServerError)
			return
		}
		overrides, _ := a.Store.ListModelOverrides(r.Context())
		writeJSON(w, map[string]any{
			"settings":  settings,
			"overrides": overrides,
			"policies":  []string{"min_load", "priority", "weighted", "vram_load"},
		})
	case http.MethodPut, http.MethodPost:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
			return
		}
		var patch struct {
			RoutingPolicy           string  `json:"routing_policy"`
			InventoryTTLSeconds     int     `json:"inventory_ttl_seconds"`
			QueueWaitMs             int     `json:"queue_wait_ms"`
			QueueMax                int     `json:"queue_max"`
			StickyEnabled           *bool   `json:"sticky_enabled"`
			StickyTTLSeconds        *int    `json:"sticky_ttl_seconds"`
			WarmPoolEnabled         *bool   `json:"warm_pool_enabled"`
			WarmPoolSize            *int    `json:"warm_pool_size"`
			WarmKeepAlive           *string `json:"warm_keep_alive"`
			ContextMode             *string `json:"context_mode"`
			ContextMaxTokens        *int    `json:"context_max_tokens"`
			StreamCoalesceMs        *int    `json:"stream_coalesce_ms"`
			StreamCoalesceMaxBytes  *int    `json:"stream_coalesce_max_bytes"`
			StreamWriteTimeoutMs    *int    `json:"stream_write_timeout_ms"`
			EmbedBatchMax           *int    `json:"embed_batch_max"`
			EmbedBatchConcurrency   *int    `json:"embed_batch_concurrency"`
			ResponseCacheEnabled    *bool   `json:"response_cache_enabled"`
			ResponseCacheTTLSeconds *int    `json:"response_cache_ttl_seconds"`
			ResponseCacheMaxEntries *int    `json:"response_cache_max_entries"`
			SoftLimitsEnabled       *bool   `json:"soft_limits_enabled"`
			SoftRPMWaitMs           *int    `json:"soft_rpm_wait_ms"`
			PriorityQueueEnabled    *bool   `json:"priority_queue_enabled"`
			QueueWaitVIPMs          *int    `json:"queue_wait_vip_ms"`
			QueueWaitBatchMs        *int    `json:"queue_wait_batch_ms"`
		}
		if err := json.Unmarshal(body, &patch); err != nil {
			http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
			return
		}
		cur, _ := a.Store.GetFleetSettings(r.Context())
		if patch.RoutingPolicy != "" {
			cur.RoutingPolicy = store.RoutingPolicy(patch.RoutingPolicy)
		}
		if patch.InventoryTTLSeconds > 0 {
			cur.InventoryTTLSeconds = patch.InventoryTTLSeconds
		}
		if patch.QueueWaitMs >= 0 {
			cur.QueueWaitMs = patch.QueueWaitMs
		}
		if patch.QueueMax >= 0 {
			cur.QueueMax = patch.QueueMax
		}
		if patch.StickyEnabled != nil {
			cur.StickyEnabled = *patch.StickyEnabled
		}
		if patch.StickyTTLSeconds != nil && *patch.StickyTTLSeconds > 0 {
			cur.StickyTTLSeconds = *patch.StickyTTLSeconds
		}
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
		updated, err := a.Store.UpdateFleetSettings(r.Context(), cur)
		if err != nil {
			http.Error(w, `{"error":"échec mise à jour"}`, http.StatusInternalServerError)
			return
		}
		a.Fleet.SetOptions(router.FleetOptions{
			Policy:               updated.RoutingPolicy,
			QueueWait:            time.Duration(updated.QueueWaitMs) * time.Millisecond,
			QueueMax:             updated.QueueMax,
			PriorityQueueEnabled: updated.PriorityQueueEnabled,
			QueueWaitVIP:         time.Duration(updated.QueueWaitVIPMs) * time.Millisecond,
			QueueWaitBatch:       time.Duration(updated.QueueWaitBatchMs) * time.Millisecond,
		})
		if a.Proxy != nil && a.Proxy.Selector != nil && a.Proxy.Selector.Sticky != nil {
			a.Proxy.Selector.Sticky.Configure(updated.StickyEnabled, time.Duration(updated.StickyTTLSeconds)*time.Second)
		}
		a.applyContextSettings(updated)
		a.applyLot13Settings(updated)
		a.applyLot14Settings(updated)
		writeJSON(w, updated)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *API) handleMCPList(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	services, err := a.Store.ListMCPServices(r.Context())
	if err != nil {
		http.Error(w, `{"error":"inventaire indisponible"}`, http.StatusInternalServerError)
		return
	}
	base := strings.TrimRight(a.PublicBase, "/")
	if base == "" {
		base = "http://localhost:8080"
	}
	client := &http.Client{Timeout: 8 * time.Second}
	type toolView struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		ReadOnly    bool   `json:"read_only"`
	}
	type row struct {
		ServiceID       string     `json:"service_id"`
		Name            string     `json:"name"`
		ClientURL       string     `json:"client_url"`
		FleetURL        string     `json:"fleet_url"`
		ProtocolVersion string     `json:"protocol_version"`
		Health          string     `json:"health"`
		HealthLabel     string     `json:"health_label"`
		Reachable       bool       `json:"reachable"`
		BreakerOpen     bool       `json:"breaker_open"`
		ConsecutiveFail int        `json:"consecutive_failures"`
		SuspendedUntil  *time.Time `json:"suspended_until,omitempty"`
		CallAuthorized  bool       `json:"call_authorized_note"`
		Tools           []toolView `json:"tools"`
		ToolsNote       string     `json:"tools_note"`
		LastProbeAt     *time.Time `json:"last_probe_at,omitempty"`
		LastProbeDetail string     `json:"last_probe_detail"`
	}
	out := make([]row, 0, len(services))
	refresh := r.URL.Query().Get("refresh") == "1"
	for _, svc := range services {
		ver := svc.MCPProtocolVersion
		if ver == "" {
			ver = mcp.ProtocolVersion
		}
		tools := []toolView{}
		toolsNote := "Ouvrir ou rafraîchir n’exécute aucun outil (tools/call)."
		if refresh {
			// tools/list only — never tools/call on refresh.
			pver, listed, err := mcp.ListTools(r.Context(), client, svc)
			if err != nil {
				toolsNote = "Liste des outils indisponible : " + err.Error()
			} else {
				if pver != "" {
					ver = pver
					_ = a.Store.UpdateMCPProtocolVersion(r.Context(), svc.ID, ver)
				}
				for _, t := range listed {
					name, _ := t["name"].(string)
					desc, _ := t["description"].(string)
					ro := false
					if ann, ok := t["annotations"].(map[string]any); ok {
						ro, _ = ann["readOnlyHint"].(bool)
					}
					tools = append(tools, toolView{Name: name, Description: desc, ReadOnly: ro})
				}
			}
		}
		out = append(out, row{
			ServiceID:       svc.ID,
			Name:            svc.Name,
			ClientURL:       base + "/mcp/" + svc.Name,
			FleetURL:        base + "/mcp",
			ProtocolVersion: ver,
			Health:          string(svc.Health),
			HealthLabel:     healthLabel(svc.Health),
			Reachable:       svc.Health == store.HealthHealthy,
			BreakerOpen:     svc.SuspendedUntil != nil && time.Now().Before(*svc.SuspendedUntil),
			ConsecutiveFail: svc.ConsecutiveFailures,
			SuspendedUntil:  svc.SuspendedUntil,
			CallAuthorized:  true, // admin view: rights are on client keys, not operator session
			Tools:           tools,
			ToolsNote:       toolsNote,
			LastProbeAt:     svc.LastProbeAt,
			LastProbeDetail: svc.LastProbeDetail,
		})
	}
	writeJSON(w, map[string]any{
		"environment":      a.EnvLabel,
		"refreshed_at":     time.Now().UTC(),
		"fleet_url":        base + "/mcp",
		"protocol_tested":  mcp.ProtocolVersion,
		"protocol_note":    "Streamable HTTP — révision explicitement testée avec le serveur MCP démo.",
		"acl_note":         "Une même URL flotte agrège les tools autorisés pour la clé cliente appelante ; les URLs par service restent disponibles pour le diagnostic.",
		"services":         out,
		"tools_on_refresh": "tools/list uniquement ; aucun tools/call",
	})
}

func (a *API) handleMCPDetail(w http.ResponseWriter, r *http.Request) {
	name := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/admin/mcp/"), "/")
	if name == "" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	svc, err := a.Store.GetMCPServiceByName(r.Context(), name)
	if err != nil {
		http.Error(w, `{"error":"service MCP introuvable"}`, http.StatusNotFound)
		return
	}
	base := strings.TrimRight(a.PublicBase, "/")
	if base == "" {
		base = "http://localhost:8080"
	}
	client := &http.Client{Timeout: 8 * time.Second}
	ver, tools, listErr := mcp.ListTools(r.Context(), client, svc)
	if ver == "" {
		ver = svc.MCPProtocolVersion
	}
	if ver == "" {
		ver = mcp.ProtocolVersion
	}
	if listErr == nil && ver != "" {
		_ = a.Store.UpdateMCPProtocolVersion(r.Context(), svc.ID, ver)
	}
	note := "Consultation : tools/list uniquement. Aucun tools/call n’est déclenché par cet écran."
	if listErr != nil {
		note = "tools/list échoué : " + listErr.Error()
	}
	writeJSON(w, map[string]any{
		"service":          publicService(svc),
		"fleet_url":        base + "/mcp",
		"client_url":       base + "/mcp/" + svc.Name,
		"protocol_version": ver,
		"protocol_tested":  mcp.ProtocolVersion,
		"health_label":     healthLabel(svc.Health),
		"reachable":        svc.Health == store.HealthHealthy,
		"breaker_open":     svc.SuspendedUntil != nil && time.Now().Before(*svc.SuspendedUntil),
		"consecutive_fail": svc.ConsecutiveFailures,
		"suspended_until":  svc.SuspendedUntil,
		"tools":            tools,
		"tools_note":       note,
		"environment":      a.EnvLabel,
	})
}

// handleChatModels lists chat-compatible models using the same catalogue/rights as the API (fleet for admin demo).
// Lot 24: each model exposes vision / MCP capability hints for the editorial selector.
func (a *API) handleChatModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if a.Proxy == nil {
		http.Error(w, `{"error":"chat indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	rights := router.ClientRights{Scope: store.ScopeFleet}
	models, err := a.Proxy.Selector.Catalogue(r.Context(), rights)
	if err != nil {
		http.Error(w, `{"error":"catalogue indisponible"}`, http.StatusInternalServerError)
		return
	}
	mcpAvailable := false
	if a.Store != nil {
		if mcpSvc, err := a.Store.ListMCPServices(r.Context()); err == nil && len(mcpSvc) > 0 {
			mcpAvailable = true
		}
	}
	type item struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Vision bool   `json:"vision"`
		MCP    bool   `json:"mcp"`
	}
	out := make([]item, 0, len(models))
	for _, m := range models {
		live := false
		for _, rep := range m.Replicas {
			if !rep.Stale {
				live = true
				break
			}
		}
		if !live && len(m.Replicas) > 0 {
			continue
		}
		// Chat-compatible: exclude embedding-only names by convention.
		if strings.Contains(strings.ToLower(m.PublicName), "embed") {
			continue
		}
		out = append(out, item{
			ID:     m.PublicName,
			Name:   m.PublicName,
			Vision: router.ModelSupportsVision(nil, m.PublicName),
			MCP:    mcpAvailable,
		})
	}
	writeJSON(w, map[string]any{
		"models":      out,
		"environment": a.EnvLabel,
		"persistence": "aucune — conversations non conservées côté serveur par défaut",
		"mcp_tools":   false, // console chat never auto-attaches MCP tools
		"mcp_fleet":   mcpAvailable,
	})
}

// handleChatCompletions streams chat via the same router as /v1/chat/completions (admin session → droits flotte).
func (a *API) handleChatCompletions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if a.Proxy == nil {
		http.Error(w, `{"error":"chat indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
		return
	}
	var meta map[string]any
	if err := json.Unmarshal(body, &meta); err != nil {
		http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
		return
	}
	if model, _ := meta["model"].(string); model == "" {
		http.Error(w, `{"error":"modèle requis","kind":"invalid"}`, http.StatusBadRequest)
		return
	}
	if _, ok := meta["stream"]; !ok {
		meta["stream"] = true
	}
	// Never attach MCP tools automatically.
	delete(meta, "tools")
	delete(meta, "tool_choice")
	body, _ = json.Marshal(meta)

	ctx := auth.ContextWithClientKey(r.Context(), &auth.ClientKeyInfo{
		ID:    "console-chat",
		Label: r.Header.Get("X-Uniflot-User"),
		Scope: store.ScopeFleet,
	})
	req := r.Clone(ctx)
	req.Body = io.NopCloser(bytes.NewReader(body))
	req.ContentLength = int64(len(body))
	req.Header.Set("Content-Type", "application/json")
	a.Proxy.HandleOpenAIChatCompletions(&chatErrorWriter{ResponseWriter: w}, req)
}

// chatErrorWriter rewrites OpenAI-style route errors into French messages for the web chat.
type chatErrorWriter struct {
	http.ResponseWriter
	wrote bool
}

func (c *chatErrorWriter) WriteHeader(code int) {
	if c.wrote {
		return
	}
	c.wrote = true
	switch code {
	case http.StatusTooManyRequests:
		c.ResponseWriter.Header().Set("Content-Type", "application/json")
		c.ResponseWriter.Header().Set("Retry-After", "2")
		c.ResponseWriter.WriteHeader(code)
		_, _ = c.ResponseWriter.Write([]byte(`{"error":"Capacité saturée : aucune place disponible sur la flotte. Réessayez plus tard.","kind":"capacity"}`))
		return
	case http.StatusServiceUnavailable:
		c.ResponseWriter.Header().Set("Content-Type", "application/json")
		c.ResponseWriter.WriteHeader(code)
		_, _ = c.ResponseWriter.Write([]byte(`{"error":"Modèle indisponible : aucune réplique saine n’admet le trafic.","kind":"unavailable"}`))
		return
	case http.StatusNotFound:
		c.ResponseWriter.Header().Set("Content-Type", "application/json")
		c.ResponseWriter.WriteHeader(code)
		_, _ = c.ResponseWriter.Write([]byte(`{"error":"Modèle inconnu ou non autorisé.","kind":"not_found"}`))
		return
	}
	c.ResponseWriter.WriteHeader(code)
}

func (c *chatErrorWriter) Write(b []byte) (int, error) {
	if c.wrote && (bytes.Contains(b, []byte(`"type":"server_error"`)) || bytes.Contains(b, []byte(`"type":"invalid_request_error"`))) {
		// Body already replaced in WriteHeader for known codes.
		return len(b), nil
	}
	return c.ResponseWriter.Write(b)
}

func (c *chatErrorWriter) Flush() {
	if f, ok := c.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func publicService(svc store.Service) map[string]any {
	return map[string]any{
		"id":                   svc.ID,
		"host_id":              svc.HostID,
		"name":                 svc.Name,
		"kind":                 svc.Kind,
		"base_url":             svc.BaseURL,
		"capacity":             svc.Capacity,
		"capacity_group_id":    svc.CapacityGroupID,
		"weight":               svc.Weight,
		"priority":             svc.Priority,
		"desired_state":        svc.DesiredState,
		"health":               svc.Health,
		"last_probe_at":        svc.LastProbeAt,
		"last_probe_detail":    svc.LastProbeDetail,
		"suspended_until":      svc.SuspendedUntil,
		"consecutive_failures": svc.ConsecutiveFailures,
		"mcp_protocol_version": svc.MCPProtocolVersion,
		"tls_skip_verify":      svc.TLSSkipVerify,
		"created_at":           svc.CreatedAt,
	}
}

func healthLabel(h store.HealthStatus) string {
	switch h {
	case store.HealthHealthy:
		return "Sain"
	case store.HealthUnhealthy:
		return "Inaccessible"
	case store.HealthAuthRefused:
		return "Authentification amont refusée"
	case store.HealthRateLimited:
		return "Limitation amont (429)"
	default:
		return "Inconnu"
	}
}

func admissionLabel(a store.AdmissionState) string {
	switch a {
	case store.AdmissionAdmitting:
		return "Admet le trafic"
	case store.AdmissionDraining:
		return "Drainage en cours (nouvelles refusées)"
	case store.AdmissionClosed:
		return "Hors trafic"
	default:
		return string(a)
	}
}

func desiredLabel(d store.DesiredState) string {
	switch d {
	case store.DesiredAdmitting:
		return "En rotation"
	case store.DesiredMaintenance:
		return "Hors trafic (maintenance)"
	default:
		return string(d)
	}
}

func hostAgentReachable(host store.Host) bool {
	if host.ManagementMode == "ssh" {
		return host.SSHConfigured && host.SSHLastError == "" && host.SSHLastOKAt != nil &&
			time.Since(*host.SSHLastOKAt) <= 10*time.Minute
	}
	if host.AgentBaseURL == "" || host.AgentToken == "" || host.AgentHeartbeatAt == nil {
		return false
	}
	return time.Since(*host.AgentHeartbeatAt) <= 45*time.Second && host.AgentLastError == ""
}

func hostAgentStatusLabel(host store.Host) string {
	if host.ManagementMode == "ssh" {
		switch {
		case !host.SSHConfigured:
			return "SSH non configuré"
		case host.SSHLastError != "":
			return "SSH injoignable"
		case host.SSHLastOKAt == nil:
			return "SSH en attente"
		case time.Since(*host.SSHLastOKAt) > 10*time.Minute:
			return "SSH inactif"
		default:
			return "SSH joignable"
		}
	}
	switch {
	case host.AgentBaseURL == "" || host.AgentToken == "":
		return "Non configuré"
	case host.AgentLastError != "":
		return "Injoignable"
	case host.AgentHeartbeatAt == nil:
		return "En attente"
	case time.Since(*host.AgentHeartbeatAt) > 45*time.Second:
		return "Heartbeat périmé"
	default:
		return "Joignable"
	}
}

// hostDisplayError returns the error relevant to the host's management mode.
// SSH hosts must not surface leftover agent TLS (x509) noise from agent_base_url.
func hostDisplayError(host store.Host) string {
	if host.ManagementMode == "ssh" {
		return host.SSHLastError
	}
	return host.AgentLastError
}

func hostCPU(host store.Host) string {
	if host.CPUModel == "" {
		return "CPU non remonté"
	}
	if host.CPUCores > 0 {
		return fmt.Sprintf("%s (%d cœurs)", host.CPUModel, host.CPUCores)
	}
	return host.CPUModel
}

func hostGPU(host store.Host) string {
	if host.GPUSummary != "" {
		if host.GPUVRAMMB > 0 {
			return fmt.Sprintf("%s · %d Go VRAM", host.GPUSummary, host.GPUVRAMMB/1024)
		}
		return host.GPUSummary
	}
	return "Aucun GPU détecté"
}

func hostAgentView(host store.Host) map[string]any {
	labels := map[string]string{}
	_ = json.Unmarshal([]byte(nonEmptyJSON(host.LabelsJSON, "{}")), &labels)
	return map[string]any{
		"configured":           host.AgentBaseURL != "" && host.AgentToken != "",
		"reachable":            hostAgentReachable(host),
		"status_label":         hostAgentStatusLabel(host),
		"base_url":             host.AgentBaseURL,
		"version":              host.AgentVersion,
		"declared_capacity":    host.AgentDeclaredCapacity,
		"heartbeat_at":         host.AgentHeartbeatAt,
		"inventory_updated_at": host.InventoryUpdatedAt,
		"cpu":                  hostCPU(host),
		"gpu":                  hostGPU(host),
		"gpu_driver":           host.GPUDriver,
		"gpu_vram_mb":          host.GPUVRAMMB,
		"gpu_vram_free_mb":     host.GPUVRAMFreeMB,
		"last_error":           hostDisplayError(host),
		"fingerprint":          host.Fingerprint,
		"health_score":         host.HealthScore,
		"quarantined":          host.Quarantined,
		"quarantine_reason":    host.QuarantineReason,
		"gpu_vendor":           host.GPUVendor,
		"suggested_capacity":   host.SuggestedCapacity,
		"labels":               labels,
		"tls_fingerprint":      host.TLSFingerprint,
		"management_mode":      host.ManagementMode,
	}
}

func fleetGPUSummary(hosts []store.Host) string {
	parts := make([]string, 0, len(hosts))
	for _, host := range hosts {
		if host.GPUSummary == "" {
			continue
		}
		parts = append(parts, host.Name+": "+hostGPU(host))
	}
	if len(parts) == 0 {
		return "Aucun GPU détecté"
	}
	return strings.Join(parts, " · ")
}

func connectivityCurl(baseURL, token string, tlsSkip bool) string {
	if strings.TrimSpace(baseURL) == "" {
		return "Renseigner l’URL agent avant le test de connectivité."
	}
	skip := ""
	if tlsSkip {
		skip = " -k"
	}
	return fmt.Sprintf("curl%s -H 'Authorization: Bearer %s' %s/v1/agent", skip, token, strings.TrimRight(baseURL, "/"))
}

func hostInstallOneLiner(hostName, token, serviceName, systemdUnit string, declaredCapacity int) string {
	// Writes config + systemd unit, then installs the binary if missing
	// (UNIFLOT_HOST_AGENT_BIN path, or clone+go build). Does not touch Ollama.
	return fmt.Sprintf(`UNIFLOT_AGENT_TOKEN='%s' UNIFLOT_AGENT_DECLARED_CAPACITY='%d' bash -lc 'set -euo pipefail
sudo install -d -m 0755 /etc/uniflot /usr/local/bin
cat <<EOF | sudo tee /etc/uniflot/host-agent.yaml >/dev/null
listen: "0.0.0.0:9100"
token: "%s"
declared_capacity: %d
tls:
  cert_file: ""
  key_file: ""
  client_ca: ""
services:
  - name: %s
    backend: systemd
    unit: %s
EOF
cat <<UNIFLOT_UNIT | sudo tee /etc/systemd/system/uniflot-host-agent.service >/dev/null
[Unit]
Description=Uniflot host agent (pilotage local restreint)
After=network.target

[Service]
Type=simple
EnvironmentFile=-/etc/uniflot/host-agent.env
ExecStart=/usr/local/bin/uniflot-host-agent -config /etc/uniflot/host-agent.yaml
Restart=on-failure

[Install]
WantedBy=multi-user.target
UNIFLOT_UNIT
if [ ! -x /usr/local/bin/uniflot-host-agent ]; then
  if [ -n "${UNIFLOT_HOST_AGENT_BIN:-}" ] && [ -f "${UNIFLOT_HOST_AGENT_BIN}" ]; then
    sudo install -m 0755 "${UNIFLOT_HOST_AGENT_BIN}" /usr/local/bin/uniflot-host-agent
  else
    ARCH=$(uname -m)
    case "$ARCH" in x86_64) A=amd64;; aarch64|arm64) A=arm64;; *) A="";; esac
    REL="${UNIFLOT_HOST_AGENT_RELEASE:-host-agent-v0.9.1}"
    if [ -n "$A" ] && command -v curl >/dev/null 2>&1; then
      curl -fsSL -o /tmp/uniflot-host-agent "https://github.com/vincenttisseront/uniflot/releases/download/${REL}/uniflot-host-agent-linux-${A}"
      sudo install -m 0755 /tmp/uniflot-host-agent /usr/local/bin/uniflot-host-agent
      rm -f /tmp/uniflot-host-agent
    elif command -v go >/dev/null 2>&1 && command -v git >/dev/null 2>&1; then
      TMP=$(mktemp -d)
      git clone --depth 1 https://github.com/vincenttisseront/uniflot.git "$TMP/uniflot"
      (cd "$TMP/uniflot/host-agent" && go build -o uniflot-host-agent ./cmd/uniflot-host-agent)
      sudo install -m 0755 "$TMP/uniflot/host-agent/uniflot-host-agent" /usr/local/bin/uniflot-host-agent
      rm -rf "$TMP"
    else
      echo "Binaire manquant: curl le release host-agent, ou UNIFLOT_HOST_AGENT_BIN=/chemin/binaire." >&2
      exit 1
    fi
  fi
fi
sudo systemctl daemon-reload
sudo systemctl enable --now uniflot-host-agent
sudo systemctl status --no-pager uniflot-host-agent
curl -sf http://127.0.0.1:9100/healthz && echo
' # hôte %s`, token, declaredCapacity, token, declaredCapacity, serviceName, systemdUnit, hostName)
}

func randomToken() string {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "change-me-to-a-long-random-token"
	}
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func intOr(v any) int {
	if n, ok := v.(int); ok {
		return n
	}
	return 0
}

func floatOr(v any) float64 {
	if n, ok := v.(float64); ok {
		return n
	}
	return 0
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
