package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/vincenttisseront/uniflot/host-agent/internal/api"
	"github.com/vincenttisseront/uniflot/host-agent/internal/config"
)

func TestAgentRestrictsUndeclaredAndLifecycle(t *testing.T) {
	dir := t.TempDir()
	pid := filepath.Join(dir, "svc.pid")
	cfg := config.Config{
		Listen: "127.0.0.1:0",
		Token:  "test-token-16chars",
		Services: []config.ServiceSpec{{
			Name:     "demo",
			Backend:  "process",
			PidFile:  pid,
			StartCmd: []string{"sleep", "60"},
		}},
	}
	if err := (&cfg).Validate(); err != nil {
		t.Fatal(err)
	}
	srv, err := api.New(cfg, "test-version")
	if err != nil {
		t.Fatal(err)
	}
	h := srv.Handler()

	// unauthorized
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/v1/services", nil))
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("want 401 got %d", rr.Code)
	}

	// undeclared service
	req := httptest.NewRequest(http.MethodGet, "/v1/services/unknown", nil)
	req.Header.Set("Authorization", "Bearer test-token-16chars")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("undeclared want 404 got %d", rr.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/v1/services/demo/start", nil)
	req.Header.Set("Authorization", "Bearer test-token-16chars")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("start %d %s", rr.Code, rr.Body.String())
	}
	var startBody struct {
		OperationID string `json:"operation_id"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &startBody)
	if startBody.OperationID == "" {
		t.Fatal("missing operation_id")
	}

	deadline := time.Now().Add(3 * time.Second)
	var phase string
	for time.Now().Before(deadline) {
		req = httptest.NewRequest(http.MethodGet, "/v1/operations/"+startBody.OperationID, nil)
		req.Header.Set("Authorization", "Bearer test-token-16chars")
		rr = httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		var op struct {
			Phase string `json:"phase"`
		}
		_ = json.Unmarshal(rr.Body.Bytes(), &op)
		phase = op.Phase
		if phase == "succeeded" || phase == "failed" {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if phase != "succeeded" {
		t.Fatalf("op phase %s", phase)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/services/demo", nil)
	req.Header.Set("Authorization", "Bearer test-token-16chars")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	var st struct {
		State string `json:"state"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &st)
	if st.State != "running" {
		t.Fatalf("state=%s", st.State)
	}

	req = httptest.NewRequest(http.MethodPost, "/v1/services/demo/stop", nil)
	req.Header.Set("Authorization", "Bearer test-token-16chars")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("stop %d", rr.Code)
	}

	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		req = httptest.NewRequest(http.MethodGet, "/v1/services/demo", nil)
		req.Header.Set("Authorization", "Bearer test-token-16chars")
		rr = httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		_ = json.Unmarshal(rr.Body.Bytes(), &st)
		if st.State == "stopped" {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if st.State != "stopped" {
		t.Fatalf("after stop state=%s", st.State)
	}

	// healthz without auth
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rr.Code != 200 {
		t.Fatalf("healthz %d", rr.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/agent", nil)
	req.Header.Set("Authorization", "Bearer test-token-16chars")
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != 200 {
		t.Fatalf("agent %d %s", rr.Code, rr.Body.String())
	}
	var agent struct {
		Version          string `json:"version"`
		DeclaredCapacity int    `json:"declared_capacity"`
		Hardware         struct {
			CPUCores int `json:"cpu_cores"`
		} `json:"hardware"`
	}
	_ = json.Unmarshal(rr.Body.Bytes(), &agent)
	if agent.Version != "test-version" {
		t.Fatalf("version=%q", agent.Version)
	}
	if agent.DeclaredCapacity != 1 {
		t.Fatalf("declared_capacity=%d", agent.DeclaredCapacity)
	}
	if agent.Hardware.CPUCores <= 0 {
		t.Fatalf("cpu_cores=%d", agent.Hardware.CPUCores)
	}
}
