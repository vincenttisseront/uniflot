package admin

import (
	"encoding/json"
	"errors"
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
		"token":   token,
		"user":    sess.User,
		"role":    sess.Role,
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
				"title":   "Authentification amont refusée",
				"service": svc.Name,
				"host_id": svc.HostID,
				"service_id": svc.ID,
				"detail":  svc.LastProbeDetail,
			})
		}
		if svc.Health == store.HealthUnhealthy {
			incidents = append(incidents, map[string]any{
				"title":   "Service inaccessible",
				"service": svc.Name,
				"host_id": svc.HostID,
				"service_id": svc.ID,
				"detail":  svc.LastProbeDetail,
			})
		}
	}
	writeJSON(w, map[string]any{
		"environment":     a.EnvLabel,
		"refreshed_at":    time.Now().UTC(),
		"incidents":       incidents,
		"capacity_used":   occupied,
		"capacity_total":  capacity,
		"active_requests": len(active),
		"queue_depth":     0,
		"gpu":             "non disponible",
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
	// /api/admin/hosts/{host}/services/{service}[/{action}]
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
	modelNames := make([]string, 0, len(models))
	for _, m := range models {
		modelNames = append(modelNames, m.PublicName)
	}
	writeJSON(w, map[string]any{
		"host":               host,
		"service":            publicService(svc),
		"health_label":       healthLabel(svc.Health),
		"desired_label":      desiredLabel(svc.DesiredState),
		"admission":           adm,
		"admission_label":    admissionLabel(adm),
		"active_requests":    a.Fleet.ActiveRequests(svc.ID),
		"active":             a.Fleet.ActiveCount(svc.ID),
		"capacity":           svc.Capacity,
		"models":             modelNames,
		"routable_now":       adm == store.AdmissionAdmitting && svc.Health == store.HealthHealthy,
		"operations":         ops,
		"remote_control":     caps,
		"remote_control_msg": "Pilotage distant non configuré",
		"gpu":                "non disponible",
		"environment":        a.EnvLabel,
	})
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
		"ok":         true,
		"admission":   adm,
		"admission_label": admissionLabel(adm),
		"operation":  op,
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

func publicService(svc store.Service) map[string]any {
	return map[string]any{
		"id":                svc.ID,
		"host_id":           svc.HostID,
		"name":              svc.Name,
		"kind":              svc.Kind,
		"base_url":          svc.BaseURL,
		"capacity":          svc.Capacity,
		"desired_state":     svc.DesiredState,
		"health":            svc.Health,
		"last_probe_at":     svc.LastProbeAt,
		"last_probe_detail": svc.LastProbeDetail,
		"created_at":        svc.CreatedAt,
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
