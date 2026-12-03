package admin

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/connectors"
	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

type API struct {
	Store      *store.Store
	Fleet      *router.Fleet
	Auth       *auth.DemoAuth
	Controller connectors.Controller
	EnvLabel   string
	SyncNow    func() error
}

func (a *API) Mount(mux *http.ServeMux) {
	mux.HandleFunc("/api/admin/login", a.handleLogin)
	mux.HandleFunc("/api/admin/me", a.Auth.RequireAdmin(a.handleMe))
	mux.HandleFunc("/api/admin/overview", a.Auth.RequireAdmin(a.handleOverview))
	mux.HandleFunc("/api/admin/fleet", a.Auth.RequireAdmin(a.handleFleet))
	mux.HandleFunc("/api/admin/hosts/", a.Auth.RequireAdmin(a.handleHostRoutes))
	mux.HandleFunc("/api/admin/sync", a.Auth.RequireAdmin(a.handleSync))
	mux.HandleFunc("/api/admin/models", a.Auth.RequireAdmin(a.handleModels))
	mux.HandleFunc("/api/admin/models/", a.Auth.RequireAdmin(a.handleModelRoutes))
	mux.HandleFunc("/api/admin/routing", a.Auth.RequireAdmin(a.handleRouting))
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
	token, sess, ok := a.Auth.Login(body.Username, body.Password)
	if !ok {
		http.Error(w, `{"error":"identifiants incorrects"}`, http.StatusUnauthorized)
		return
	}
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
		"environment": a.EnvLabel,
	})
}

func (a *API) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"user":        r.Header.Get("X-Uniflot-User"),
		"role":        r.Header.Get("X-Uniflot-Role"),
		"environment": a.EnvLabel,
	})
}

func (a *API) handleOverview(w http.ResponseWriter, r *http.Request) {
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
	}
	settings, _ := a.Store.GetFleetSettings(r.Context())
	writeJSON(w, map[string]any{
		"environment":     a.EnvLabel,
		"refreshed_at":    time.Now().UTC(),
		"incidents":       incidents,
		"capacity_used":   occupied,
		"capacity_total":  capacity,
		"active_requests": len(active),
		"queue_depth":     a.Fleet.QueueDepth(),
		"gpu":             "non disponible",
		"routing_policy":  settings.RoutingPolicy,
		"inventory_ttl_seconds": settings.InventoryTTLSeconds,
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

	type row struct {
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
		LastProbeAt    *time.Time           `json:"last_probe_at,omitempty"`
		SuspendedUntil *time.Time           `json:"suspended_until,omitempty"`
		GPU            string               `json:"gpu"`
	}
	rows := make([]row, 0, len(services))
	for _, svc := range services {
		hostName := ""
		hostID := ""
		if svc.HostID != nil {
			if h, ok := hostByID[*svc.HostID]; ok {
				hostName = h.Name
				hostID = h.ID
			}
		}
		adm := a.Fleet.Admission(svc.ID)
		rows = append(rows, row{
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
			Active:         a.Fleet.ActiveCount(svc.ID),
			Capacity:       svc.Capacity,
			Models:         modelsBySvc[svc.ID],
			LastProbeAt:    svc.LastProbeAt,
			SuspendedUntil: svc.SuspendedUntil,
			GPU:            "non disponible",
		})
	}
	writeJSON(w, map[string]any{
		"environment":  a.EnvLabel,
		"refreshed_at": time.Now().UTC(),
		"services":     rows,
	})
}

func (a *API) handleHostRoutes(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/api/admin/hosts/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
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
	case action == "stop" && r.Method == http.MethodPost:
		a.handleRemote(w, r, svc, "stop")
	case action == "restart" && r.Method == http.MethodPost:
		a.handleRemote(w, r, svc, "restart")
	case action == "start" && r.Method == http.MethodPost:
		a.handleRemote(w, r, svc, "start")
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
		"remote_control_msg": "Pilotage distant non configuré",
		"gpu":                "non disponible",
		"environment":        a.EnvLabel,
		"diagnostic":         diagnosticView(svc),
	})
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
	writeJSON(w, map[string]any{
		"ok":              true,
		"admission":        adm,
		"admission_label":  admissionLabel(adm),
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

func (a *API) handleRemote(w http.ResponseWriter, r *http.Request, svc store.Service, action string) {
	operator := r.Header.Get("X-Uniflot-User")
	var err error
	switch action {
	case "stop":
		err = a.Controller.Stop(r.Context(), svc.ID)
	case "start":
		err = a.Controller.Start(r.Context(), svc.ID)
	case "restart":
		err = a.Controller.Restart(r.Context(), svc.ID)
	}
	if errors.Is(err, connectors.ErrNotConfigured) {
		_, _ = a.Store.AddOperation(r.Context(), store.Operation{
			ServiceID: svc.ID,
			Action:    action,
			Operator:  operator,
			Result:    "refusé",
			Detail:    "Pilotage distant non configuré",
		})
		http.Error(w, `{"error":"Pilotage distant non configuré"}`, http.StatusNotImplemented)
		return
	}
	if err != nil {
		http.Error(w, `{"error":"échec pilotage"}`, http.StatusBadGateway)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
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
		"environment":           a.EnvLabel,
		"refreshed_at":          time.Now().UTC(),
		"global_policy":         settings.RoutingPolicy,
		"inventory_ttl_seconds": settings.InventoryTTLSeconds,
		"inventory_ttl_note":    "En cas d’échec de synchronisation partiel, le dernier inventaire connu est conservé pendant ce TTL (secondes), sans vider les autres serveurs.",
		"models":                out,
		"overrides":             overrides,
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
			"policies":  []string{"min_load", "priority", "weighted"},
		})
	case http.MethodPut, http.MethodPost:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
			return
		}
		var patch struct {
			RoutingPolicy       string `json:"routing_policy"`
			InventoryTTLSeconds int    `json:"inventory_ttl_seconds"`
			QueueWaitMs         int    `json:"queue_wait_ms"`
			QueueMax            int    `json:"queue_max"`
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
		updated, err := a.Store.UpdateFleetSettings(r.Context(), cur)
		if err != nil {
			http.Error(w, `{"error":"échec mise à jour"}`, http.StatusInternalServerError)
			return
		}
		a.Fleet.SetOptions(router.FleetOptions{
			Policy:    updated.RoutingPolicy,
			QueueWait: time.Duration(updated.QueueWaitMs) * time.Millisecond,
			QueueMax:  updated.QueueMax,
		})
		writeJSON(w, updated)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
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
