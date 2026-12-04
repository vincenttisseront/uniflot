package connectors

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

type fixedResolver struct {
	ep HostAgentEndpoint
}

func (f fixedResolver) ResolveAgent(context.Context, string) (HostAgentEndpoint, error) {
	if f.ep.BaseURL == "" {
		return HostAgentEndpoint{}, ErrNotConfigured
	}
	return f.ep, nil
}

// minimalFakeAgent mimics uniflot-host-agent restricted API for CI without GPU/systemd.
func minimalFakeAgent() *httptest.Server {
	var mu sync.Mutex
	state := "stopped"
	ops := map[string]string{}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/services/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer lab-token-16chars" {
			http.Error(w, `{"error":"non autorisé"}`, http.StatusUnauthorized)
			return
		}
		path := r.URL.Path
		switch {
		case r.Method == http.MethodGet && path == "/v1/services/ollama":
			mu.Lock()
			st := state
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "ollama", "state": st})
		case r.Method == http.MethodPost:
			action := ""
			switch {
			case path == "/v1/services/ollama/start":
				action = "start"
			case path == "/v1/services/ollama/stop":
				action = "stop"
			case path == "/v1/services/ollama/restart":
				action = "restart"
			default:
				http.NotFound(w, r)
				return
			}
			id := "op-" + action
			mu.Lock()
			ops[id] = "accepted"
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"operation_id": id, "phase": "accepted"})
			go func() {
				time.Sleep(30 * time.Millisecond)
				mu.Lock()
				defer mu.Unlock()
				switch action {
				case "start", "restart":
					state = "running"
				case "stop":
					state = "stopped"
				}
				ops[id] = "succeeded"
			}()
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("/v1/agent", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer lab-token-16chars" {
			http.Error(w, `{"error":"non autorisé"}`, http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"name":              "ubuntu-a",
			"version":           "1.2.3-test",
			"heartbeat_at":      time.Now().UTC(),
			"declared_capacity": 2,
			"hardware": map[string]any{
				"cpu_model":         "AMD EPYC",
				"cpu_cores":         8,
				"gpu_summary":       "RTX 4090",
				"gpu_driver":        "555.42",
				"gpu_vram_mb_total": 24576,
				"gpus": []map[string]any{{
					"name":    "RTX 4090",
					"driver":  "555.42",
					"vram_mb": 24576,
				}},
			},
		})
	})
	mux.HandleFunc("/v1/operations/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer lab-token-16chars" {
			http.Error(w, `{"error":"non autorisé"}`, http.StatusUnauthorized)
			return
		}
		id := r.URL.Path[len("/v1/operations/"):]
		mu.Lock()
		ph := ops[id]
		mu.Unlock()
		if ph == "" {
			http.Error(w, `{"error":"introuvable"}`, http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": id, "phase": ph})
	})
	return httptest.NewServer(mux)
}

func TestHostAgentControllerIntegration(t *testing.T) {
	ts := minimalFakeAgent()
	t.Cleanup(ts.Close)

	ctrl := NewHostAgentController(fixedResolver{ep: HostAgentEndpoint{
		BaseURL:      ts.URL,
		Token:        "lab-token-16chars",
		AgentService: "ollama",
	}})

	if !ctrl.Capabilities(context.Background(), "svc-1").Restart {
		t.Fatal("expected caps")
	}
	info, err := ctrl.ReadAgentInfo(context.Background(), HostAgentEndpoint{BaseURL: ts.URL, Token: "lab-token-16chars"})
	if err != nil {
		t.Fatalf("agent info: %v", err)
	}
	if info.Version != "1.2.3-test" || info.DeclaredCapacity != 2 {
		t.Fatalf("unexpected agent info: %#v", info)
	}

	opID, err := ctrl.Start(context.Background(), "svc-1")
	if err != nil || opID == "" {
		t.Fatalf("start: %v %q", err, opID)
	}
	deadline := time.Now().Add(2 * time.Second)
	var phase Phase
	for time.Now().Before(deadline) {
		op, err := ctrl.RefreshAgentOperation(context.Background(), opID)
		if err != nil {
			t.Fatal(err)
		}
		phase = op.Phase
		if phase == PhaseCompleted || phase == PhaseFailed {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if phase != PhaseCompleted {
		t.Fatalf("phase=%s", phase)
	}
	st, err := ctrl.Status(context.Background(), "svc-1")
	if err != nil || st != "running" {
		t.Fatalf("status %v %q", err, st)
	}

	opID, err = ctrl.Restart(context.Background(), "svc-1")
	if err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		op, _ := ctrl.RefreshAgentOperation(context.Background(), opID)
		phase = op.Phase
		if phase == PhaseCompleted || phase == PhaseFailed {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if phase != PhaseCompleted {
		t.Fatalf("restart phase=%s", phase)
	}
	_, err = ctrl.Stop(context.Background(), "svc-1")
	if err != nil {
		t.Fatal(err)
	}
}

func TestHostAgentNotConfigured(t *testing.T) {
	ctrl := NewHostAgentController(fixedResolver{})
	if caps := ctrl.Capabilities(context.Background(), "x"); caps.Start {
		t.Fatal("expected empty caps")
	}
	if _, err := ctrl.Stop(context.Background(), "x"); err != ErrNotConfigured {
		t.Fatalf("got %v", err)
	}
}

func TestHostAgentTLSSkipRefusedWithoutAllow(t *testing.T) {
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"state":"running"}`))
	}))
	t.Cleanup(ts.Close)

	ctrl := NewHostAgentController(fixedResolver{ep: HostAgentEndpoint{
		BaseURL:       ts.URL,
		Token:         "lab-token-16chars",
		AgentService:  "ollama",
		TLSSkipVerify: true,
	}})
	// Production posture: skip-verify must not apply without AllowInsecureTLS.
	if _, err := ctrl.Status(context.Background(), "svc-1"); err == nil {
		t.Fatal("expected TLS skip refused")
	}

	ctrl.AllowInsecureTLS = true
	st, err := ctrl.Status(context.Background(), "svc-1")
	if err != nil || st != "running" {
		t.Fatalf("status with allow: %v %q", err, st)
	}
}
