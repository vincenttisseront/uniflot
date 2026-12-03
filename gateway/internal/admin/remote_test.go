package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/connectors"
	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestRemoteRequiresConfirmAndUsesSimulator(t *testing.T) {
	sim := connectors.NewSimulator()
	fleet := router.NewFleet()
	api := &API{
		Fleet:        fleet,
		Controller:   sim,
		Ops:          connectors.NewOpTracker(),
		DrainTimeout: 500 * time.Millisecond,
	}
	svc := store.Service{ID: "svc-sim", Name: "ollama", Health: store.HealthHealthy}

	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader([]byte(`{}`)))
	req.Header.Set("X-Uniflot-User", "admin")
	req.Header.Set("X-Uniflot-Role", string(store.RoleAdmin))
	rr := httptest.NewRecorder()
	api.handleRemote(rr, req, svc, "restart")
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("without confirm want 400 got %d %s", rr.Code, rr.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/", bytes.NewReader([]byte(`{"confirm":true,"skip_drain":true}`)))
	req.Header.Set("X-Uniflot-User", "admin")
	req.Header.Set("X-Uniflot-Role", string(store.RoleAdmin))
	rr = httptest.NewRecorder()
	api.handleRemote(rr, req, svc, "restart")
	if rr.Code != 200 {
		t.Fatalf("restart want 200 got %d %s", rr.Code, rr.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &body)
	if body["phase"] != string(connectors.PhaseCompleted) && body["phase"] != string(connectors.PhaseCommandAccepted) {
		t.Fatalf("unexpected phase %#v", body["phase"])
	}
	steps, _ := body["steps"].([]any)
	if len(steps) < 2 {
		t.Fatalf("expected steps got %#v", body["steps"])
	}
}

func TestRemoteDrainTimeoutDoesNotForce(t *testing.T) {
	sim := connectors.NewSimulator()
	fleet := router.NewFleet()
	fleet.SetGroupCapacity("g", 4)
	fleet.BindServiceGroup("svc-busy", "g")
	cands := []router.Candidate{
		{
			Service:  store.Service{ID: "svc-busy", Capacity: 2, Health: store.HealthHealthy},
			Capacity: 2,
			GroupID:  "g",
			GroupCap: 4,
		},
	}
	live, err := fleet.AcquireWait(context.Background(), "m", cands, store.PolicyMinLoad)
	if err != nil {
		t.Fatal(err)
	}
	defer fleet.Release("svc-busy", live.ID)

	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	err = fleet.WaitUntilIdle(ctx, "svc-busy")
	if err == nil {
		t.Fatal("expected timeout while request active")
	}
	st, _ := sim.Status(context.Background(), "svc-busy")
	if st == "stopped" {
		t.Fatal("must not force stop on drain timeout")
	}

	api := &API{
		Fleet:        fleet,
		Controller:   sim,
		Ops:          connectors.NewOpTracker(),
		DrainTimeout: 50 * time.Millisecond,
	}
	svc := store.Service{ID: "svc-busy", Name: "ollama"}
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader([]byte(`{"confirm":true}`)))
	req.Header.Set("X-Uniflot-User", "operateur")
	req.Header.Set("X-Uniflot-Role", string(store.RoleOperator))
	rr := httptest.NewRecorder()
	api.handleRemote(rr, req, svc, "stop")
	if rr.Code != 200 {
		t.Fatalf("timeout response want 200 body got %d %s", rr.Code, rr.Body.String())
	}
	var body map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &body)
	if body["phase"] != string(connectors.PhaseTimedOut) {
		t.Fatalf("want timed_out got %#v", body)
	}
	if body["ok"] != false {
		t.Fatal("ok should be false")
	}
	st, _ = sim.Status(context.Background(), "svc-busy")
	if st == "stopped" {
		t.Fatal("agent stop must not have been called")
	}
}

func TestChatRemoteRefused(t *testing.T) {
	api := &API{
		Controller: connectors.NewSimulator(),
		Ops:        connectors.NewOpTracker(),
		Fleet:      router.NewFleet(),
	}
	svc := store.Service{ID: "s", Name: "ollama"}
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader([]byte(`{"confirm":true}`)))
	req.Header.Set("X-Uniflot-User", "chat")
	req.Header.Set("X-Uniflot-Role", string(store.RoleChat))
	rr := httptest.NewRecorder()
	api.handleRemote(rr, req, svc, "stop")
	if rr.Code != http.StatusForbidden {
		t.Fatalf("want 403 got %d %s", rr.Code, rr.Body.String())
	}
}

func TestStubShowsNotConfigured(t *testing.T) {
	api := &API{
		Controller: connectors.StubController{},
		Ops:        connectors.NewOpTracker(),
		Fleet:      router.NewFleet(),
	}
	svc := store.Service{ID: "s", Name: "ollama"}
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader([]byte(`{"confirm":true,"skip_drain":true}`)))
	req.Header.Set("X-Uniflot-User", "admin")
	req.Header.Set("X-Uniflot-Role", string(store.RoleAdmin))
	rr := httptest.NewRecorder()
	api.handleRemote(rr, req, svc, "stop")
	if rr.Code != http.StatusNotImplemented {
		t.Fatalf("want 501 got %d %s", rr.Code, rr.Body.String())
	}
}
