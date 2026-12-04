package router_test

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestOpsHeadersAndFailoverEvent(t *testing.T) {
	svcA := store.Service{
		ID: "svc-a", Name: "ollama", Kind: "ollama",
		BaseURL: "http://127.0.0.1:9", DesiredState: store.DesiredMaintenance, Health: store.HealthHealthy,
		Capacity: 4, AuthHeaderName: "Authorization", AuthHeaderType: "Bearer", UpstreamToken: "t",
	}
	svcB := store.Service{
		ID: "svc-b", Name: "ollama", Kind: "ollama",
		BaseURL: "http://127.0.0.1:9", DesiredState: store.DesiredAdmitting, Health: store.HealthHealthy,
		Capacity: 4, AuthHeaderName: "Authorization", AuthHeaderType: "Bearer", UpstreamToken: "t",
	}
	inv := router.NewMemoryInventory(
		[]store.Service{svcA, svcB},
		[]store.ModelReplica{
			{ServiceID: "svc-a", PublicName: "code:latest", UpstreamName: "code:latest"},
			{ServiceID: "svc-b", PublicName: "code:latest", UpstreamName: "code:latest"},
		},
	)
	fleet := router.NewFleet()
	fleet.EnsureService("svc-a", store.DesiredMaintenance)
	fleet.EnsureService("svc-b", store.DesiredAdmitting)
	sel := &router.Selector{Store: inv, Fleet: fleet}
	proxy := router.NewProxy(sel)

	var events []store.AuditEvent
	proxy.OnFleetEvent = func(ev store.AuditEvent) { events = append(events, ev) }
	proxy.HostNames = func(ctx context.Context, serviceID string) (string, store.DesiredState) {
		if serviceID == "svc-b" {
			return "ubuntu-b", store.DesiredAdmitting
		}
		return "ubuntu-a", store.DesiredMaintenance
	}

	rr := httptest.NewRecorder()
	proxy.WriteOpsHeaders(rr, context.Background(), svcB, "req-1")
	if rr.Header().Get("X-Uniflot-Service") != "svc-b" {
		t.Fatalf("service header")
	}
	if rr.Header().Get("X-Uniflot-Host") != "ubuntu-b" {
		t.Fatalf("host header %q", rr.Header().Get("X-Uniflot-Host"))
	}
	if rr.Header().Get("X-Uniflot-Admission") != string(store.AdmissionAdmitting) {
		t.Fatalf("admission header")
	}
	if rr.Header().Get("X-Uniflot-Desired") != string(store.DesiredAdmitting) {
		t.Fatalf("desired header")
	}

	proxy.RecordFailoverIfNeeded(context.Background(), "code", "svc-b", "req-1")
	if len(events) != 1 || events[0].Action != "fleet_failover" {
		t.Fatalf("expected failover event, got %#v", events)
	}
	if events[0].TargetID != "svc-b" {
		t.Fatalf("target %s", events[0].TargetID)
	}
}
