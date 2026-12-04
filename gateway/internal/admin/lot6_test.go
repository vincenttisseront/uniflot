package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestFleetActionLabels(t *testing.T) {
	if fleetActionLabel(FleetActionDrain) != "Drainage" {
		t.Fatalf("drain label")
	}
	if !isFleetAction("fleet_failover") {
		t.Fatalf("expected fleet action")
	}
	if isFleetAction("login_local") {
		t.Fatalf("login is not fleet")
	}
	if chatOpsBannerHint(0) != "" {
		t.Fatalf("empty hint")
	}
	if chatOpsBannerHint(1) == "" || chatOpsBannerHint(2) == "" {
		t.Fatalf("expected hints")
	}
}

func TestRecordFleetEventHook(t *testing.T) {
	var got []store.AuditEvent
	var mu sync.Mutex
	api := &API{
		OnFleetEvent: func(ev store.AuditEvent) {
			mu.Lock()
			got = append(got, ev)
			mu.Unlock()
		},
	}
	api.recordFleetEvent(context.Background(), store.AuditEvent{
		Action: FleetActionDrain, TargetID: "svc-a", Result: "draining",
	})
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0].Action != FleetActionDrain {
		t.Fatalf("hook not called: %#v", got)
	}
}

func TestHandleFleetEventsRequiresStore(t *testing.T) {
	a := &API{Auth: &auth.Auth{Secret: []byte("test-secret-at-least-32-bytes!!")}}
	req := httptest.NewRequest(http.MethodGet, "/api/admin/fleet/events", nil)
	rr := httptest.NewRecorder()
	a.handleFleetEvents(rr, req)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("want 503 got %d", rr.Code)
	}
}

func TestChatOpsBannerJSONShape(t *testing.T) {
	hint := chatOpsBannerHint(1)
	b, _ := json.Marshal(map[string]any{"banner_hint": hint})
	if len(b) < 10 {
		t.Fatal("marshal")
	}
}
