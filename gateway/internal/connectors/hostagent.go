package connectors

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// HostAgentEndpoint describes how the gateway reaches one Ubuntu host agent.
type HostAgentEndpoint struct {
	BaseURL       string
	Token         string
	TLSSkipVerify bool   // lab/demo only; ignored unless AllowInsecureTLS is set on the controller
	CACertPEM     string // optional PEM CA for this endpoint (appended to system roots)
	AgentService  string // name declared in agent allow-list (defaults to gateway service name)
}

// HostAgentResolver maps a gateway service id to its host agent endpoint.
type HostAgentResolver interface {
	ResolveAgent(ctx context.Context, serviceID string) (HostAgentEndpoint, error)
}

// HostAgentController talks to uniflot-host-agent over a channel independent of Ollama.
type HostAgentController struct {
	Resolver HostAgentResolver
	Client   *http.Client

	// AllowInsecureTLS enables per-endpoint TLSSkipVerify (demo/lab only).
	// Without this flag, skip-verify requests are refused so production keeps certificate verification.
	AllowInsecureTLS bool
	// CACertPEM is an optional global CA PEM (e.g. from HOST_AGENT_CA_FILE) used when the endpoint has none.
	CACertPEM string

	mu  sync.Mutex
	ops map[string]*RemoteOperation
}

type AgentGPU struct {
	Name   string `json:"name"`
	Driver string `json:"driver"`
	VRAMMB int    `json:"vram_mb"`
}

type AgentHardware struct {
	CPUModel       string     `json:"cpu_model"`
	CPUCores       int        `json:"cpu_cores"`
	GPUSummary     string     `json:"gpu_summary"`
	GPUDriver      string     `json:"gpu_driver"`
	GPUVRAMMBTotal int        `json:"gpu_vram_mb_total"`
	GPUVRAMMBFree  int        `json:"gpu_vram_mb_free"`
	GPUs           []AgentGPU `json:"gpus"`
}

type AgentHardwareProfile struct {
	Vendor   string `json:"vendor"`
	CUDAArch string `json:"cuda_arch,omitempty"`
	MIG      bool   `json:"mig,omitempty"`
	GPUCount int    `json:"gpu_count"`
	Summary  string `json:"summary"`
	Driver   string `json:"driver,omitempty"`
}

type DiscoveredService struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Port        int    `json:"port,omitempty"`
	SystemdUnit string `json:"systemd_unit,omitempty"`
	BaseURL     string `json:"base_url,omitempty"`
	State       string `json:"state,omitempty"`
	Source      string `json:"source"`
}

type AgentInfo struct {
	Name               string               `json:"name"`
	Version            string               `json:"version"`
	HeartbeatAt        time.Time            `json:"heartbeat_at"`
	DeclaredCapacity   int                  `json:"declared_capacity"`
	SuggestedCapacity  int                  `json:"suggested_capacity"`
	Fingerprint        string               `json:"fingerprint"`
	Hardware           AgentHardware        `json:"hardware"`
	HardwareProfile    AgentHardwareProfile `json:"hardware_profile"`
	DiscoveredServices []DiscoveredService  `json:"discovered_services"`
}

func NewHostAgentController(r HostAgentResolver) *HostAgentController {
	return &HostAgentController{
		Resolver: r,
		Client:   &http.Client{Timeout: 30 * time.Second},
		ops:      map[string]*RemoteOperation{},
	}
}

// LoadCACertFile reads a PEM file into CACertPEM; empty path is a no-op.
func (h *HostAgentController) LoadCACertFile(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("host agent CA file: %w", err)
	}
	h.CACertPEM = string(b)
	return nil
}

func (h *HostAgentController) Capabilities(ctx context.Context, serviceID string) Capabilities {
	ep, err := h.Resolver.ResolveAgent(ctx, serviceID)
	if err != nil || strings.TrimSpace(ep.BaseURL) == "" {
		return Capabilities{}
	}
	return Capabilities{Start: true, Stop: true, Restart: true, Status: true}
}

func (h *HostAgentController) Start(ctx context.Context, serviceID string) (string, error) {
	return h.act(ctx, serviceID, "start")
}

func (h *HostAgentController) Stop(ctx context.Context, serviceID string) (string, error) {
	return h.act(ctx, serviceID, "stop")
}

func (h *HostAgentController) Restart(ctx context.Context, serviceID string) (string, error) {
	return h.act(ctx, serviceID, "restart")
}

func (h *HostAgentController) Status(ctx context.Context, serviceID string) (string, error) {
	ep, err := h.Resolver.ResolveAgent(ctx, serviceID)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(ep.BaseURL) == "" {
		return "", ErrNotConfigured
	}
	name := ep.AgentService
	var body struct {
		State string `json:"state"`
	}
	if err := h.doJSON(ctx, ep, http.MethodGet, "/v1/services/"+name, nil, &body); err != nil {
		return "", err
	}
	return body.State, nil
}

func (h *HostAgentController) GetOperation(_ context.Context, opID string) (RemoteOperation, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	op, ok := h.ops[opID]
	if !ok {
		return RemoteOperation{}, ErrUnknownService
	}
	cp := *op
	return cp, nil
}

func (h *HostAgentController) ReadAgentInfo(ctx context.Context, ep HostAgentEndpoint) (AgentInfo, error) {
	if strings.TrimSpace(ep.BaseURL) == "" || strings.TrimSpace(ep.Token) == "" {
		return AgentInfo{}, ErrNotConfigured
	}
	var body AgentInfo
	if err := h.doJSON(ctx, ep, http.MethodGet, "/v1/agent", nil, &body); err != nil {
		return AgentInfo{}, err
	}
	return body, nil
}

func (h *HostAgentController) DiscoverServices(ctx context.Context, ep HostAgentEndpoint) ([]DiscoveredService, error) {
	var body struct {
		Services []DiscoveredService `json:"services"`
	}
	if err := h.doJSON(ctx, ep, http.MethodGet, "/v1/discover/services", nil, &body); err != nil {
		return nil, err
	}
	return body.Services, nil
}

func (h *HostAgentController) ListModels(ctx context.Context, ep HostAgentEndpoint) (any, error) {
	var body any
	if err := h.doJSON(ctx, ep, http.MethodGet, "/v1/models", nil, &body); err != nil {
		return nil, err
	}
	return body, nil
}

func (h *HostAgentController) PullModel(ctx context.Context, ep HostAgentEndpoint, name string) (any, error) {
	var body any
	if err := h.doJSON(ctx, ep, http.MethodPost, "/v1/models/pull", map[string]any{"name": name}, &body); err != nil {
		return nil, err
	}
	return body, nil
}

func (h *HostAgentController) DeleteModel(ctx context.Context, ep HostAgentEndpoint, name string) (any, error) {
	var body any
	if err := h.doJSON(ctx, ep, http.MethodPost, "/v1/models/delete", map[string]any{"name": name}, &body); err != nil {
		return nil, err
	}
	return body, nil
}

func (h *HostAgentController) GPUTelemetry(ctx context.Context, ep HostAgentEndpoint) (any, error) {
	var body any
	if err := h.doJSON(ctx, ep, http.MethodGet, "/v1/gpu/telemetry", nil, &body); err != nil {
		return nil, err
	}
	return body, nil
}

func (h *HostAgentController) UpdateStatus(ctx context.Context, ep HostAgentEndpoint) (any, error) {
	var body any
	if err := h.doJSON(ctx, ep, http.MethodGet, "/v1/update/status", nil, &body); err != nil {
		return nil, err
	}
	return body, nil
}

func (h *HostAgentController) ProbeHealthz(ctx context.Context, baseURL string, tlsSkip bool) error {
	ep := HostAgentEndpoint{BaseURL: baseURL, TLSSkipVerify: tlsSkip}
	client, err := h.httpClientFor(ep)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(baseURL, "/")+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz status %d", resp.StatusCode)
	}
	return nil
}

// RefreshAgentOperation polls the host agent and updates the gateway operation phase.
func (h *HostAgentController) RefreshAgentOperation(ctx context.Context, opID string) (RemoteOperation, error) {
	h.mu.Lock()
	op, ok := h.ops[opID]
	if !ok {
		h.mu.Unlock()
		return RemoteOperation{}, ErrUnknownService
	}
	cp := *op
	h.mu.Unlock()

	if cp.AgentOpID == "" || cp.Phase == PhaseCompleted || cp.Phase == PhaseFailed || cp.Phase == PhaseTimedOut {
		return cp, nil
	}
	ep, err := h.Resolver.ResolveAgent(ctx, cp.ServiceID)
	if err != nil {
		return cp, err
	}
	var body struct {
		Phase  string `json:"phase"`
		Detail string `json:"detail"`
	}
	if err := h.doJSON(ctx, ep, http.MethodGet, "/v1/operations/"+cp.AgentOpID, nil, &body); err != nil {
		return cp, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	op = h.ops[opID]
	switch body.Phase {
	case "succeeded":
		op.Phase = PhaseCompleted
	case "failed":
		op.Phase = PhaseFailed
	case "accepted", "running":
		op.Phase = PhaseCommandAccepted
	}
	if body.Detail != "" {
		op.Detail = body.Detail
	}
	op.UpdatedAt = time.Now().UTC()
	return *op, nil
}

func (h *HostAgentController) act(ctx context.Context, serviceID, action string) (string, error) {
	ep, err := h.Resolver.ResolveAgent(ctx, serviceID)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(ep.BaseURL) == "" || strings.TrimSpace(ep.Token) == "" {
		return "", ErrNotConfigured
	}
	name := ep.AgentService
	now := time.Now().UTC()
	op := &RemoteOperation{
		ID:        fmt.Sprintf("gw-%s-%s-%d", action, serviceID[:min(8, len(serviceID))], now.UnixNano()),
		ServiceID: serviceID,
		Action:    action,
		Phase:     PhaseCommandAccepted,
		Detail:    "appel agent local",
		CreatedAt: now,
		UpdatedAt: now,
	}
	var resp struct {
		OperationID string `json:"operation_id"`
		Phase       string `json:"phase"`
		Note        string `json:"note"`
	}
	if err := h.doJSON(ctx, ep, http.MethodPost, "/v1/services/"+name+"/"+action, map[string]any{}, &resp); err != nil {
		return "", err
	}
	op.AgentOpID = resp.OperationID
	if resp.Note != "" {
		op.Detail = resp.Note
	}
	h.mu.Lock()
	h.ops[op.ID] = op
	h.mu.Unlock()
	return op.ID, nil
}

func (h *HostAgentController) httpClientFor(ep HostAgentEndpoint) (*http.Client, error) {
	skip := ep.TLSSkipVerify
	caPEM := strings.TrimSpace(ep.CACertPEM)
	if caPEM == "" {
		caPEM = strings.TrimSpace(h.CACertPEM)
	}
	if !skip && caPEM == "" {
		return h.Client, nil
	}

	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if caPEM != "" {
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM([]byte(caPEM)) {
			return nil, fmt.Errorf("host agent: invalid CA PEM")
		}
		tlsCfg.RootCAs = pool
	}
	if skip {
		if !h.AllowInsecureTLS {
			return nil, fmt.Errorf("host agent TLS skip verify refused (set DEMO_MODE or ALLOW_INSECURE_HOST_AGENT_TLS=true for lab only)")
		}
		// Explicit demo/lab opt-in only — never the default path.
		tlsCfg.InsecureSkipVerify = true //nolint:gosec // gated by AllowInsecureTLS
	}

	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = tlsCfg
	return &http.Client{Timeout: h.Client.Timeout, Transport: tr}, nil
}

func (h *HostAgentController) doJSON(ctx context.Context, ep HostAgentEndpoint, method, path string, in any, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	url := strings.TrimRight(ep.BaseURL, "/") + path
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+ep.Token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client, err := h.httpClientFor(ep)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode >= 300 {
		return fmt.Errorf("agent %s: %s", res.Status, strings.TrimSpace(string(b)))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(b, out)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
