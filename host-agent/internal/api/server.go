package api

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/host-agent/internal/auth"
	"github.com/vincenttisseront/uniflot/host-agent/internal/backend"
	"github.com/vincenttisseront/uniflot/host-agent/internal/config"
	"github.com/vincenttisseront/uniflot/host-agent/internal/ops"
)

type Server struct {
	cfg     config.Config
	version string
	ops     *ops.Registry
	ctrls   map[string]backend.Controller
	mux     http.Handler
	httpSrv *http.Server
}

func New(cfg config.Config, version string) (*Server, error) {
	ctrls := make(map[string]backend.Controller, len(cfg.Services))
	for _, spec := range cfg.Services {
		c, err := backend.New(spec)
		if err != nil {
			return nil, err
		}
		ctrls[spec.Name] = c
	}
	if strings.TrimSpace(version) == "" {
		version = "dev"
	}
	s := &Server{cfg: cfg, version: version, ops: ops.NewRegistry(), ctrls: ctrls}
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	protected := auth.Bearer(cfg.Token, http.HandlerFunc(s.route))
	mux.Handle("/v1/", protected)
	s.mux = mux
	s.httpSrv = &http.Server{
		Addr:              cfg.Listen,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	return s, nil
}

// Handler exposes the HTTP mux for tests (httptest) without binding a port.
func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) ListenAndServe() error {
	if s.cfg.TLS.CertFile != "" && s.cfg.TLS.KeyFile != "" {
		tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
		if s.cfg.TLS.ClientCA != "" {
			pem, err := os.ReadFile(s.cfg.TLS.ClientCA)
			if err != nil {
				return err
			}
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(pem) {
				return errInvalidCA
			}
			tlsCfg.ClientCAs = pool
			tlsCfg.ClientAuth = tls.RequireAndVerifyClientCert
		}
		s.httpSrv.TLSConfig = tlsCfg
		log.Printf("uniflot-host-agent listening https %s (mTLS client_ca=%v)", s.cfg.Listen, s.cfg.TLS.ClientCA != "")
		return s.httpSrv.ListenAndServeTLS(s.cfg.TLS.CertFile, s.cfg.TLS.KeyFile)
	}
	log.Printf("uniflot-host-agent listening http %s (%d services)", s.cfg.Listen, len(s.ctrls))
	return s.httpSrv.ListenAndServe()
}

func (s *Server) Shutdown(ctx context.Context) error {
	return s.httpSrv.Shutdown(ctx)
}

var errInvalidCA = &caError{}

type caError struct{}

func (*caError) Error() string { return "client_ca invalide" }

func (s *Server) route(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/v1")
	path = strings.Trim(path, "/")
	parts := strings.Split(path, "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	switch {
	case parts[0] == "agent" && len(parts) == 1 && r.Method == http.MethodGet:
		s.getAgent(w, r)
	case parts[0] == "discover" && len(parts) == 2 && parts[1] == "services" && r.Method == http.MethodGet:
		s.getDiscoverServices(w, r)
	case parts[0] == "models" && len(parts) == 1 && r.Method == http.MethodGet:
		s.getModels(w, r)
	case parts[0] == "models" && len(parts) == 2 && parts[1] == "pull" && r.Method == http.MethodPost:
		s.postModelPull(w, r)
	case parts[0] == "models" && len(parts) == 2 && parts[1] == "delete" && r.Method == http.MethodPost:
		s.postModelDelete(w, r)
	case parts[0] == "gpu" && len(parts) == 2 && parts[1] == "telemetry" && r.Method == http.MethodGet:
		s.getGPUTelemetry(w, r)
	case parts[0] == "update" && len(parts) == 2 && parts[1] == "status" && r.Method == http.MethodGet:
		writeJSON(w, updateStatus(s.version))
	case parts[0] == "services" && len(parts) == 1 && r.Method == http.MethodGet:
		s.listServices(w, r)
	case parts[0] == "services" && len(parts) == 2 && r.Method == http.MethodGet:
		s.getService(w, r, parts[1])
	case parts[0] == "services" && len(parts) == 3 && parts[2] == "start" && r.Method == http.MethodPost:
		s.act(w, r, parts[1], "start")
	case parts[0] == "services" && len(parts) == 3 && parts[2] == "stop" && r.Method == http.MethodPost:
		s.act(w, r, parts[1], "stop")
	case parts[0] == "services" && len(parts) == 3 && parts[2] == "restart" && r.Method == http.MethodPost:
		s.act(w, r, parts[1], "restart")
	case parts[0] == "operations" && len(parts) == 2 && r.Method == http.MethodGet:
		s.getOp(w, r, parts[1])
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) getAgent(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	inv := detectInventory(r.Context())
	profile := buildHardwareProfile(inv)
	suggested := suggestCapacity(inv)
	writeJSON(w, map[string]any{
		"name":                hostName(),
		"version":             s.version,
		"heartbeat_at":        now,
		"declared_capacity":   s.cfg.DeclaredCapacity,
		"suggested_capacity":  suggested,
		"fingerprint":         machineFingerprint(),
		"hardware":            inv,
		"hardware_profile":    profile,
		"services":            s.serviceRows(r.Context()),
		"discovered_services": discoverLocalServices(r.Context()),
	})
}

func (s *Server) getDiscoverServices(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"services": discoverLocalServices(r.Context()),
		"note":     "Découverte locale allow-listée (ports/units connus) — pas de scan arbitraire.",
	})
}

func (s *Server) getModels(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"models": listLocalModels(r.Context()),
		"engine": "ollama",
	})
}

func (s *Server) postModelPull(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Name) == "" {
		http.Error(w, `{"error":"name requis"}`, http.StatusBadRequest)
		return
	}
	op := s.ops.Create("ollama", "pull:"+body.Name)
	writeJSON(w, map[string]any{
		"operation_id": op.ID,
		"phase":        op.Phase,
		"model":        body.Name,
		"note":         "pull accepté — suivi via /v1/operations/{id}",
	})
	go func() {
		s.ops.Update(op.ID, ops.PhaseRunning, "ollama pull "+body.Name)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "ollama", "pull", body.Name)
		out, err := cmd.CombinedOutput()
		if err != nil {
			s.ops.Update(op.ID, ops.PhaseFailed, strings.TrimSpace(string(out))+" "+err.Error())
			return
		}
		s.ops.Update(op.ID, ops.PhaseSucceeded, "pulled "+body.Name)
	}()
}

func (s *Server) postModelDelete(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Name) == "" {
		http.Error(w, `{"error":"name requis"}`, http.StatusBadRequest)
		return
	}
	op := s.ops.Create("ollama", "delete:"+body.Name)
	writeJSON(w, map[string]any{
		"operation_id": op.ID,
		"phase":        op.Phase,
		"model":        body.Name,
		"note":         "delete accepté — suivi via /v1/operations/{id}",
	})
	go func() {
		s.ops.Update(op.ID, ops.PhaseRunning, "ollama rm "+body.Name)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "ollama", "rm", body.Name)
		out, err := cmd.CombinedOutput()
		if err != nil {
			s.ops.Update(op.ID, ops.PhaseFailed, strings.TrimSpace(string(out))+" "+err.Error())
			return
		}
		s.ops.Update(op.ID, ops.PhaseSucceeded, "deleted "+body.Name)
	}()
}

func (s *Server) getGPUTelemetry(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, readGPUTelemetry(r.Context()))
}

func (s *Server) serviceRows(ctx context.Context) []map[string]any {
	out := make([]map[string]any, 0, len(s.cfg.Services))
	for _, spec := range s.cfg.Services {
		c := s.ctrls[spec.Name]
		st, detail, _ := c.Status(ctx)
		out = append(out, map[string]any{
			"name":    spec.Name,
			"backend": spec.Backend,
			"state":   st,
			"detail":  detail,
		})
	}
	return out
}

func hostName() string {
	name, err := os.Hostname()
	if err != nil || strings.TrimSpace(name) == "" {
		return "unknown-host"
	}
	return name
}

func (s *Server) listServices(w http.ResponseWriter, r *http.Request) {
	type row struct {
		Name         string `json:"name"`
		State        string `json:"state"`
		Detail       string `json:"detail,omitempty"`
		Capabilities struct {
			Start   bool `json:"start"`
			Stop    bool `json:"stop"`
			Restart bool `json:"restart"`
			Status  bool `json:"status"`
		} `json:"capabilities"`
	}
	out := make([]row, 0, len(s.cfg.Services))
	for _, spec := range s.cfg.Services {
		c := s.ctrls[spec.Name]
		st, detail, _ := c.Status(r.Context())
		var item row
		item.Name = spec.Name
		item.State = string(st)
		item.Detail = detail
		item.Capabilities.Start = true
		item.Capabilities.Stop = true
		item.Capabilities.Restart = true
		item.Capabilities.Status = true
		out = append(out, item)
	}
	writeJSON(w, map[string]any{"services": out})
}

func (s *Server) getService(w http.ResponseWriter, r *http.Request, name string) {
	c, ok := s.ctrls[name]
	if !ok {
		http.Error(w, `{"error":"service non déclaré"}`, http.StatusNotFound)
		return
	}
	st, detail, _ := c.Status(r.Context())
	writeJSON(w, map[string]any{
		"name":   name,
		"state":  st,
		"detail": detail,
		"capabilities": map[string]bool{
			"start": true, "stop": true, "restart": true, "status": true,
		},
	})
}

func (s *Server) act(w http.ResponseWriter, r *http.Request, name, action string) {
	c, ok := s.ctrls[name]
	if !ok {
		http.Error(w, `{"error":"service non déclaré"}`, http.StatusNotFound)
		return
	}
	op := s.ops.Create(name, action)
	writeJSON(w, map[string]any{
		"operation_id": op.ID,
		"phase":        op.Phase,
		"note":         "commande acceptée — distinct de service redémarré / prêt au trafic",
	})
	go s.runOp(op.ID, c, action)
}

func (s *Server) runOp(id string, c backend.Controller, action string) {
	s.ops.Update(id, ops.PhaseRunning, "")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	var err error
	switch action {
	case "start":
		err = c.Start(ctx)
	case "stop":
		err = c.Stop(ctx)
	case "restart":
		err = c.Restart(ctx)
	default:
		err = errUnknownAction
	}
	if err != nil {
		s.ops.Update(id, ops.PhaseFailed, err.Error())
		return
	}
	st, detail, _ := c.Status(context.Background())
	s.ops.Update(id, ops.PhaseSucceeded, string(st)+": "+detail)
}

var errUnknownAction = &actionError{}

type actionError struct{}

func (*actionError) Error() string { return "action inconnue" }

func (s *Server) getOp(w http.ResponseWriter, r *http.Request, id string) {
	op, ok := s.ops.Get(id)
	if !ok {
		http.Error(w, `{"error":"opération introuvable"}`, http.StatusNotFound)
		return
	}
	writeJSON(w, op)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(v)
}
