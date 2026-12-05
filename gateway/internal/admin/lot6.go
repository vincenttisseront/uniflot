package admin

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

const (
	FleetActionDrain        = "fleet_drain"
	FleetActionAdmit        = "fleet_admit"
	FleetActionFailover     = "fleet_failover"
	FleetActionEnroll       = "fleet_enroll"
	FleetActionError        = "fleet_error"
	FleetActionAgentOnline  = "fleet_agent_online"
	FleetActionAgentOffline = "fleet_agent_offline"
)

func fleetActionLabel(action string) string {
	if label := fleetActionLabelLot7(action); label != "" {
		return label
	}
	if label := fleetActionLabelLot12(action); label != "" {
		return label
	}
	if label := fleetActionLabelLot13(action); label != "" {
		return label
	}
	if label := fleetActionLabelLot14(action); label != "" {
		return label
	}
	if label := fleetActionLabelLot15(action); label != "" {
		return label
	}
	if label := fleetActionLabelLot17(action); label != "" {
		return label
	}
	switch action {
	case FleetActionDrain:
		return "Drainage"
	case FleetActionAdmit:
		return "Remise en rotation"
	case FleetActionFailover:
		return "Bascule"
	case "fleet_sticky_failover":
		return "Sticky remappé"
	case FleetActionEnroll:
		return "Enrôlement"
	case FleetActionError:
		return "Erreur flotte"
	case FleetActionAgentOnline:
		return "Agent hôte joignable"
	case FleetActionAgentOffline:
		return "Agent hôte indisponible"
	case "host_quarantine":
		return "Quarantaine hôte"
	case "host_model_pull":
		return "Pull modèle hôte"
	case "host_model_delete":
		return "Delete modèle hôte"
	case "hosts_bulk":
		return "Action bulk labels"
	default:
		return action
	}
}

func isFleetAction(action string) bool {
	return strings.HasPrefix(action, "fleet_")
}

func chatOpsBannerHint(maintenanceCount int) string {
	switch {
	case maintenanceCount <= 0:
		return ""
	case maintenanceCount == 1:
		return "Un nœud est en maintenance ou hors trafic."
	default:
		return "Plusieurs nœuds sont en maintenance ou hors trafic."
	}
}

func (a *API) mountLot6(mux *http.ServeMux, ops, anyUser []store.Role) {
	mux.HandleFunc("/api/admin/fleet/events", a.Auth.RequireRoles(a.handleFleetEvents, ops...))
	mux.HandleFunc("/api/admin/chat/ops", a.Auth.RequireRoles(a.handleChatOps, anyUser...))
}

func (a *API) recordFleetEvent(ctx context.Context, ev store.AuditEvent) {
	if ev.Action == "" {
		return
	}
	a.recordAudit(ctx, ev)
	if a.OnFleetEvent != nil {
		a.OnFleetEvent(ev)
	}
}

// handleFleetEvents returns the ops timeline (drain, failover, enroll, errors).
func (a *API) handleFleetEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if a.Store == nil {
		http.Error(w, `{"error":"timeline indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}
	events, err := a.Store.ListAuditEventsFiltered(r.Context(), store.AuditFilter{Limit: limit, FleetOnly: true})
	if err != nil {
		http.Error(w, `{"error":"timeline indisponible"}`, http.StatusInternalServerError)
		return
	}
	type row struct {
		store.AuditEvent
		ActionLabel string `json:"action_label"`
	}
	out := make([]row, 0, len(events))
	for _, e := range events {
		out = append(out, row{AuditEvent: e, ActionLabel: fleetActionLabel(e.Action)})
	}
	writeJSON(w, map[string]any{
		"environment":  a.EnvLabel,
		"refreshed_at": time.Now().UTC(),
		"events":       out,
		"privacy":      "Pas de jetons amont, pas de prompts, pas de réponses.",
	})
}

// handleChatOps exposes a chat-safe snapshot: node list + drain/maintenance for the banner.
func (a *API) handleChatOps(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if a.Store == nil || a.Fleet == nil {
		http.Error(w, `{"error":"ops indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	hosts, err := a.Store.ListHosts(r.Context())
	if err != nil {
		http.Error(w, `{"error":"ops indisponible"}`, http.StatusInternalServerError)
		return
	}
	services, err := a.Store.ListServices(r.Context())
	if err != nil {
		http.Error(w, `{"error":"ops indisponible"}`, http.StatusInternalServerError)
		return
	}
	hostByID := map[string]store.Host{}
	for _, h := range hosts {
		hostByID[h.ID] = h
	}
	type svcRow struct {
		ServiceID      string               `json:"service_id"`
		ServiceName    string               `json:"service_name"`
		HostName       string               `json:"host_name"`
		Admission      store.AdmissionState `json:"admission"`
		AdmissionLabel string               `json:"admission_label"`
		DesiredState   store.DesiredState   `json:"desired_state"`
		DesiredLabel   string               `json:"desired_label"`
		Health         store.HealthStatus   `json:"health"`
		Maintenance    bool                 `json:"maintenance"`
		Draining       bool                 `json:"draining"`
	}
	rows := make([]svcRow, 0, len(services))
	var maintenance []svcRow
	for _, svc := range services {
		if svc.Kind == "mcp" {
			continue
		}
		hostName := ""
		if svc.HostID != nil {
			if h, ok := hostByID[*svc.HostID]; ok {
				hostName = h.Name
			}
		}
		adm := a.Fleet.Admission(svc.ID)
		row := svcRow{
			ServiceID:      svc.ID,
			ServiceName:    svc.Name,
			HostName:       hostName,
			Admission:      adm,
			AdmissionLabel: admissionLabel(adm),
			DesiredState:   svc.DesiredState,
			DesiredLabel:   desiredLabel(svc.DesiredState),
			Health:         svc.Health,
			Maintenance:    svc.DesiredState == store.DesiredMaintenance,
			Draining:       adm == store.AdmissionDraining || adm == store.AdmissionClosed,
		}
		rows = append(rows, row)
		if row.Maintenance || row.Draining {
			maintenance = append(maintenance, row)
		}
	}
	writeJSON(w, map[string]any{
		"environment":  a.EnvLabel,
		"refreshed_at": time.Now().UTC(),
		"services":     rows,
		"maintenance":  maintenance,
		"banner_hint":  chatOpsBannerHint(len(maintenance)),
	})
}

// resolveHostName looks up the host display name for a service (best-effort).
func (a *API) resolveHostName(ctx context.Context, svc store.Service) string {
	if a.Store == nil || svc.HostID == nil {
		return ""
	}
	hosts, err := a.Store.ListHosts(ctx)
	if err != nil {
		return ""
	}
	for _, h := range hosts {
		if h.ID == *svc.HostID {
			return h.Name
		}
	}
	return ""
}
