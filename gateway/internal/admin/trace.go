package admin

import (
	"net/http"
	"strings"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

// TraceView is the operator path recovered from a request id.
// The upstream model name is not stored; the logical name, service and host are.
type TraceView struct {
	RequestID    string   `json:"request_id"`
	LogicalModel string   `json:"logical_model,omitempty"`
	Host         string   `json:"host,omitempty"`
	ServiceID    string   `json:"service_id,omitempty"`
	Failover     bool     `json:"failover"`
	Skipped      []string `json:"skipped,omitempty"`
	RefusalKind  string   `json:"refusal_kind,omitempty"`
	Reason       string   `json:"reason,omitempty"`
	Note         string   `json:"note"`
}

func (a *API) handleTrace(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if a.Store == nil {
		http.Error(w, `{"error":"store indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		http.Error(w, `{"error":"id requis"}`, http.StatusBadRequest)
		return
	}
	audits, err := a.Store.ListAuditEventsFiltered(r.Context(), store.AuditFilter{
		CorrelationID: id,
		Limit:         20,
	})
	if err != nil {
		http.Error(w, `{"error":"trace indisponible"}`, http.StatusInternalServerError)
		return
	}
	refusals, err := a.Store.ListRefusalEvents(r.Context(), store.RefusalFilter{
		CorrelationID: id,
		Limit:         20,
	})
	if err != nil {
		http.Error(w, `{"error":"trace indisponible"}`, http.StatusInternalServerError)
		return
	}
	var active []store.ActiveRequest
	if a.Fleet != nil {
		for _, req := range a.Fleet.AllActive() {
			if req.ID == id {
				active = append(active, req)
			}
		}
	}
	writeJSON(w, assembleTrace(id, audits, refusals, active))
}

func assembleTrace(id string, audits []store.AuditEvent, refusals []store.RefusalEvent, active []store.ActiveRequest) TraceView {
	view := TraceView{
		RequestID: id,
		Note:      "Le nom du modèle amont n’est pas journalisé. Ce chemin donne le nom logique, le service, l’hôte et la bascule.",
	}
	for _, ev := range audits {
		if ev.Action != "fleet_failover" {
			if view.LogicalModel == "" {
				if model, host := parseKVDetail(ev.Detail); model != "" || host != "" {
					view.LogicalModel = firstNonEmpty(view.LogicalModel, model)
					view.Host = firstNonEmpty(view.Host, host)
				}
			}
			if ev.TargetType == "service" && view.ServiceID == "" {
				view.ServiceID = ev.TargetID
			}
			continue
		}
		view.Failover = true
		model, host, skipped := parseFailoverDetail(ev.Detail)
		view.LogicalModel = firstNonEmpty(model, view.LogicalModel)
		view.Host = firstNonEmpty(host, view.Host)
		view.ServiceID = firstNonEmpty(ev.TargetID, view.ServiceID)
		if len(view.Skipped) == 0 {
			view.Skipped = skipped
		}
	}
	if len(refusals) > 0 {
		ev := refusals[0]
		view.RefusalKind = ev.Kind
		view.Reason = ev.Reason
		view.LogicalModel = firstNonEmpty(view.LogicalModel, ev.PublicModel)
		view.Host = firstNonEmpty(view.Host, ev.HostName)
		view.ServiceID = firstNonEmpty(view.ServiceID, ev.ServiceID)
	}
	if len(active) > 0 {
		req := active[0]
		view.LogicalModel = firstNonEmpty(view.LogicalModel, req.PublicModel)
		view.ServiceID = firstNonEmpty(view.ServiceID, req.ServiceID)
	}
	return view
}

func parseFailoverDetail(detail string) (model, host string, skipped []string) {
	model, host = parseKVDetail(detail)
	for _, part := range strings.Fields(detail) {
		if !strings.HasPrefix(part, "skipped=") {
			continue
		}
		raw := strings.TrimPrefix(part, "skipped=")
		for _, item := range strings.Split(raw, ",") {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			if i := strings.IndexByte(item, '('); i > 0 {
				item = item[:i]
			}
			skipped = append(skipped, item)
		}
	}
	return model, host, skipped
}

func parseKVDetail(detail string) (model, host string) {
	for _, part := range strings.Fields(detail) {
		switch {
		case strings.HasPrefix(part, "model="):
			model = strings.TrimPrefix(part, "model=")
		case strings.HasPrefix(part, "host="):
			host = strings.TrimPrefix(part, "host=")
		}
	}
	return model, host
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
