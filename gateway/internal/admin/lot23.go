package admin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/connectors"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func (a *API) mountLot23(mux *http.ServeMux, ops []store.Role) {
	// Paths outside /api/admin/hosts/ tree (trailing-slash mux would otherwise swallow them).
	mux.HandleFunc("/api/admin/host-discover", a.Auth.RequireRoles(a.handleHostsNetworkDiscover, ops...))
	mux.HandleFunc("/api/admin/host-resolve-identity", a.Auth.RequireRoles(a.handleResolveHostIdentity, ops...))
	mux.HandleFunc("/api/admin/host-probe", a.Auth.RequireRoles(a.handleHostProbe, ops...))
	mux.HandleFunc("/api/admin/host-ssh-onboard", a.Auth.RequireRoles(a.handleSSHOnboard, ops...))
	mux.HandleFunc("/api/admin/hosts-bulk", a.Auth.RequireRoles(a.handleHostsBulkByLabel, ops...))
}

func (a *API) handleLot23HostRoute(w http.ResponseWriter, r *http.Request, hostName string, parts []string) bool {
	if len(parts) == 1 && r.Method == http.MethodGet {
		a.handleHostDetail(w, r, hostName)
		return true
	}
	if len(parts) == 1 && (r.Method == http.MethodPatch || r.Method == http.MethodPut) {
		a.handleHostPatch(w, r, hostName)
		return true
	}
	if len(parts) < 2 {
		return false
	}
	switch parts[1] {
	case "discover-services":
		if r.Method == http.MethodPost || r.Method == http.MethodGet {
			a.handleHostDiscoverServices(w, r, hostName)
			return true
		}
	case "models":
		if len(parts) == 2 && r.Method == http.MethodGet {
			a.handleHostModels(w, r, hostName)
			return true
		}
		if len(parts) == 3 && parts[2] == "pull" && r.Method == http.MethodPost {
			a.handleHostModelPull(w, r, hostName)
			return true
		}
		if len(parts) == 3 && parts[2] == "delete" && r.Method == http.MethodPost {
			a.handleHostModelDelete(w, r, hostName)
			return true
		}
	case "drift-remediate":
		if r.Method == http.MethodPost {
			a.handleHostDriftRemediate(w, r, hostName)
			return true
		}
	case "gpu-telemetry":
		if r.Method == http.MethodGet {
			a.handleHostGPUTelemetry(w, r, hostName)
			return true
		}
	case "update-status":
		if r.Method == http.MethodGet {
			a.handleHostUpdateStatus(w, r, hostName)
			return true
		}
	case "health":
		if r.Method == http.MethodGet {
			a.handleHostHealth(w, r, hostName)
			return true
		}
	case "drift":
		if r.Method == http.MethodGet {
			a.handleHostDrift(w, r, hostName)
			return true
		}
		if r.Method == http.MethodPost {
			a.handleHostDriftRefresh(w, r, hostName)
			return true
		}
	case "quarantine":
		if r.Method == http.MethodPost {
			a.handleHostQuarantine(w, r, hostName)
			return true
		}
	case "ssh":
		if len(parts) == 2 {
			a.handleHostSSHConfig(w, r, hostName)
			return true
		}
		if len(parts) >= 3 {
			switch parts[2] {
			case "test":
				a.handleHostSSHTest(w, r, hostName)
				return true
			case "exec":
				a.handleHostSSHExec(w, r, hostName)
				return true
			case "ws":
				a.handleHostSSHWS(w, r, hostName)
				return true
			}
		}
	case "ssh-bootstrap":
		if r.Method == http.MethodPost {
			a.handleHostSSHBootstrap(w, r, hostName)
			return true
		}
	case "tls-enroll":
		if r.Method == http.MethodPost {
			a.handleHostTLSEnroll(w, r, hostName)
			return true
		}
	case "warm-pins":
		if r.Method == http.MethodGet {
			a.handleHostWarmPinSuggestions(w, r, hostName)
			return true
		}
	}
	return false
}

func (a *API) hostEndpoint(host store.Host) connectors.HostAgentEndpoint {
	return connectors.HostAgentEndpoint{
		BaseURL:       host.AgentBaseURL,
		Token:         host.AgentToken,
		TLSSkipVerify: host.AgentTLSSkipVerify,
	}
}

func (a *API) hostAgentCtrl() (*connectors.HostAgentController, bool) {
	ha, ok := a.Controller.(*connectors.HostAgentController)
	return ha, ok
}

func (a *API) handleResolveHostIdentity(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		AgentBaseURL string `json:"agent_base_url"`
		HostName     string `json:"host_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
		return
	}
	writeJSON(w, resolveHostIdentity(body.AgentBaseURL, body.HostName))
}

// handleHostProbe runs detection before enroll: identity + /healthz + optional /v1/agent inventory.
func (a *API) handleHostProbe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		AgentBaseURL string `json:"agent_base_url"`
		AgentToken   string `json:"agent_token"`
		TLSSkip      bool   `json:"agent_tls_skip_verify"`
		HostName     string `json:"host_name"`
		CIDR         string `json:"cidr"`
		Port         int    `json:"port"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
		return
	}
	out := map[string]any{
		"ok":                  false,
		"healthz_ok":          false,
		"agent_ok":            false,
		"identity":            resolveHostIdentity(body.AgentBaseURL, body.HostName),
		"discovered_services": []any{},
		"detections":          []string{},
		"network":             []any{},
		"note":                "",
	}
	detections := []string{}
	id := out["identity"].(map[string]any)
	if sug, _ := id["suggested_name"].(string); sug != "" {
		detections = append(detections, "identité → "+sug)
	}

	ha, ok := a.hostAgentCtrl()
	if !ok {
		http.Error(w, `{"error":"connecteur host-agent indisponible"}`, http.StatusServiceUnavailable)
		return
	}

	// Optional CIDR scan first — pick first healthy non-enrolled hit into agent_base_url.
	if cidr := strings.TrimSpace(body.CIDR); cidr != "" {
		if body.Port <= 0 {
			body.Port = 9100
		}
		expanded, err := expandCIDRHosts(cidr, body.Port, 64)
		if err != nil {
			http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		known := map[string]bool{}
		if hosts, err := a.Store.ListHosts(r.Context()); err == nil {
			for _, h := range hosts {
				known[strings.TrimRight(h.AgentBaseURL, "/")] = true
			}
		}
		type hit struct {
			URL      string `json:"url"`
			OK       bool   `json:"ok"`
			Enrolled bool   `json:"enrolled"`
			Error    string `json:"error,omitempty"`
		}
		var network []hit
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		for _, t := range expanded {
			item := hit{URL: t, Enrolled: known[strings.TrimRight(t, "/")]}
			if err := ha.ProbeHealthz(ctx, t, body.TLSSkip); err != nil {
				item.Error = err.Error()
			} else {
				item.OK = true
				if body.AgentBaseURL == "" && !item.Enrolled {
					body.AgentBaseURL = t
				}
			}
			network = append(network, item)
		}
		out["network"] = network
		detections = append(detections, fmt.Sprintf("scan CIDR %s → %d cibles", cidr, len(network)))
		out["identity"] = resolveHostIdentity(body.AgentBaseURL, body.HostName)
	}

	url := strings.TrimSpace(body.AgentBaseURL)
	if url == "" {
		out["detections"] = detections
		out["note"] = "Saisir une URL agent ou un CIDR pour lancer la détection."
		writeJSON(w, out)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	if err := ha.ProbeHealthz(ctx, url, body.TLSSkip); err != nil {
		out["error"] = err.Error()
		out["note"] = "Agent injoignable — générez le bootstrap puis relancez la détection après install."
		out["detections"] = detections
		writeJSON(w, out)
		return
	}
	out["healthz_ok"] = true
	detections = append(detections, "healthz OK")

	token := strings.TrimSpace(body.AgentToken)
	if token == "" {
		out["detections"] = detections
		out["note"] = "Agent joignable. Fournissez le jeton (ou générez le bootstrap) pour inventaire GPU / services / fingerprint."
		out["ok"] = true
		writeJSON(w, out)
		return
	}

	info, err := ha.ReadAgentInfo(ctx, connectors.HostAgentEndpoint{
		BaseURL: url, Token: token, TLSSkipVerify: body.TLSSkip,
	})
	if err != nil {
		out["error"] = err.Error()
		out["note"] = "healthz OK mais /v1/agent refusé (jeton ou TLS)."
		out["detections"] = detections
		out["ok"] = true
		writeJSON(w, out)
		return
	}
	out["agent_ok"] = true
	out["ok"] = true
	out["agent_version"] = info.Version
	out["fingerprint"] = info.Fingerprint
	out["hardware"] = info.Hardware
	out["hardware_profile"] = info.HardwareProfile
	out["declared_capacity"] = info.DeclaredCapacity
	out["suggested_capacity"] = info.SuggestedCapacity
	out["discovered_services"] = info.DiscoveredServices
	out["heartbeat_at"] = info.HeartbeatAt
	detections = append(detections, "fingerprint", "profil "+info.HardwareProfile.Vendor)
	if info.SuggestedCapacity > 0 {
		detections = append(detections, fmt.Sprintf("capacité suggérée %d", info.SuggestedCapacity))
	}
	if len(info.DiscoveredServices) > 0 {
		detections = append(detections, fmt.Sprintf("%d service(s) local(aux)", len(info.DiscoveredServices)))
	} else {
		detections = append(detections, "aucun service LLM détecté (ports/units connus)")
	}
	if info.Fingerprint != "" {
		if other, err := a.Store.GetHostByFingerprint(r.Context(), info.Fingerprint); err == nil {
			out["re_enroll_of"] = other.Name
			detections = append(detections, "ré-enroll de "+other.Name)
		}
	}
	out["detections"] = detections
	out["autofill"] = map[string]any{
		"host_name":         id["host_name"],
		"suggested_name":    id["suggested_name"],
		"agent_base_url":    url,
		"service_name":      firstDiscoveredName(info.DiscoveredServices, "ollama"),
		"systemd_unit":      firstDiscoveredUnit(info.DiscoveredServices, "ollama.service"),
		"declared_capacity": maxInt(info.SuggestedCapacity, maxInt(info.DeclaredCapacity, 1)),
		"gpu_vendor":        info.HardwareProfile.Vendor,
	}
	out["note"] = "Détection complète — valeurs préremplies, ajustables avant bootstrap."
	writeJSON(w, out)
}

func firstDiscoveredName(services []connectors.DiscoveredService, fallback string) string {
	if len(services) == 0 {
		return fallback
	}
	return services[0].Name
}

func firstDiscoveredUnit(services []connectors.DiscoveredService, fallback string) string {
	if len(services) == 0 {
		return fallback
	}
	if services[0].SystemdUnit != "" {
		return services[0].SystemdUnit
	}
	return fallback
}

func resolveHostIdentity(agentURL, explicitName string) map[string]any {
	explicitName = strings.TrimSpace(explicitName)
	out := map[string]any{
		"host_name":      explicitName,
		"suggested_name": "",
		"is_ip":          false,
		"hostname_hint":  "",
		"editable":       true,
	}
	u, err := url.Parse(strings.TrimSpace(agentURL))
	if err != nil || u.Hostname() == "" {
		if explicitName == "" {
			out["suggested_name"] = "host-nouveau"
		}
		return out
	}
	hostPart := u.Hostname()
	ip := net.ParseIP(hostPart)
	out["is_ip"] = ip != nil
	out["hostname_hint"] = hostPart
	if explicitName != "" {
		out["host_name"] = explicitName
		out["suggested_name"] = explicitName
		return out
	}
	if ip != nil {
		// Reverse DNS best-effort
		names, _ := net.LookupAddr(hostPart)
		if len(names) > 0 {
			name := strings.TrimSuffix(names[0], ".")
			if i := strings.Index(name, "."); i > 0 {
				name = name[:i]
			}
			out["suggested_name"] = sanitizeHostName(name)
			out["host_name"] = out["suggested_name"]
			return out
		}
		sug := "host-" + strings.ReplaceAll(hostPart, ".", "-")
		out["suggested_name"] = sug
		out["host_name"] = sug
		return out
	}
	name := hostPart
	if i := strings.Index(name, "."); i > 0 {
		name = name[:i]
	}
	out["suggested_name"] = sanitizeHostName(name)
	out["host_name"] = out["suggested_name"]
	return out
}

func sanitizeHostName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		} else if r == '_' || r == '.' {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "host-nouveau"
	}
	return out
}

func (a *API) handleHostsNetworkDiscover(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Targets []string `json:"targets"`
		CIDR    string   `json:"cidr"`
		Port    int      `json:"port"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
		return
	}
	if body.Port <= 0 {
		body.Port = 9100
	}
	targets := append([]string{}, body.Targets...)
	if cidr := strings.TrimSpace(body.CIDR); cidr != "" {
		expanded, err := expandCIDRHosts(cidr, body.Port, 64)
		if err != nil {
			http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusBadRequest)
			return
		}
		targets = append(targets, expanded...)
	}
	ha, ok := a.hostAgentCtrl()
	if !ok {
		http.Error(w, `{"error":"connecteur host-agent indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	type hit struct {
		URL    string `json:"url"`
		OK     bool   `json:"ok"`
		Error  string `json:"error,omitempty"`
		Enrolled bool `json:"enrolled"`
	}
	results := make([]hit, 0, len(targets))
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	known := map[string]bool{}
	if hosts, err := a.Store.ListHosts(ctx); err == nil {
		for _, h := range hosts {
			known[strings.TrimRight(h.AgentBaseURL, "/")] = true
		}
	}
	for _, t := range targets {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if !strings.Contains(t, "://") {
			t = "http://" + t
		}
		item := hit{URL: t, Enrolled: known[strings.TrimRight(t, "/")]}
		if err := ha.ProbeHealthz(ctx, t, false); err != nil {
			item.Error = err.Error()
		} else {
			item.OK = true
		}
		results = append(results, item)
	}
	writeJSON(w, map[string]any{
		"results": results,
		"note":    "Probe /healthz seulement (max 64 adresses CIDR). Enrôlement manuel ensuite.",
	})
}

func expandCIDRHosts(cidr string, port, maxN int) ([]string, error) {
	_, ipnet, err := net.ParseCIDR(cidr)
	if err != nil {
		return nil, fmt.Errorf("CIDR invalide")
	}
	ones, bits := ipnet.Mask.Size()
	if bits-ones > 6 { // > /26
		return nil, fmt.Errorf("CIDR trop large (max /26)")
	}
	var out []string
	for ip := ipnet.IP.Mask(ipnet.Mask); ipnet.Contains(ip); incIP(ip) {
		if ip.IsUnspecified() || ip.Equal(ipnet.IP) {
			continue
		}
		out = append(out, fmt.Sprintf("http://%s:%d", ip.String(), port))
		if len(out) >= maxN {
			break
		}
	}
	return out, nil
}

func incIP(ip net.IP) {
	for j := len(ip) - 1; j >= 0; j-- {
		ip[j]++
		if ip[j] > 0 {
			break
		}
	}
}

func (a *API) handleHostDetail(w http.ResponseWriter, r *http.Request, hostName string) {
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil {
		http.Error(w, `{"error":"hôte introuvable"}`, http.StatusNotFound)
		return
	}
	writeJSON(w, hostOpsView(host))
}

func hostOpsView(host store.Host) map[string]any {
	labels := map[string]string{}
	_ = json.Unmarshal([]byte(host.LabelsJSON), &labels)
	return map[string]any{
		"host":                 host.Name,
		"id":                   host.ID,
		"management_mode":      host.ManagementMode,
		"agent":                hostAgentView(host),
		"ssh": map[string]any{
			"configured":  host.SSHConfigured,
			"host":        host.SSHHost,
			"port":        host.SSHPort,
			"user":        host.SSHUser,
			"auth_mode":   host.SSHAuthMode,
			"last_error":  host.SSHLastError,
			"last_ok_at":  host.SSHLastOKAt,
			"status_label": hostAgentStatusLabel(host),
		},
		"fingerprint":          host.Fingerprint,
		"labels":               labels,
		"quarantined":          host.Quarantined,
		"quarantine_reason":    host.QuarantineReason,
		"desired_config_json":  json.RawMessage(nonEmptyJSON(host.DesiredConfigJSON, "{}")),
		"observed_config_json": json.RawMessage(nonEmptyJSON(host.ObservedConfigJSON, "{}")),
		"drift":                json.RawMessage(nonEmptyJSON(host.DriftJSON, "[]")),
		"health_score":         host.HealthScore,
		"gpu_vendor":           host.GPUVendor,
		"gpu_profile":          json.RawMessage(nonEmptyJSON(host.GPUProfileJSON, "{}")),
		"suggested_capacity":   host.SuggestedCapacity,
		"tls_fingerprint":      host.TLSFingerprint,
		"hardware": map[string]any{
			"cpu_model": host.CPUModel, "cpu_cores": host.CPUCores,
			"gpu_summary": host.GPUSummary, "gpu_driver": host.GPUDriver,
			"gpu_vram_mb": host.GPUVRAMMB, "gpu_vram_free_mb": host.GPUVRAMFreeMB,
		},
	}
}

func nonEmptyJSON(s, fallback string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return fallback
	}
	return s
}

func (a *API) handleHostPatch(w http.ResponseWriter, r *http.Request, hostName string) {
	if store.Role(r.Header.Get("X-Uniflot-Role")) != store.RoleAdmin {
		http.Error(w, `{"error":"administrateur requis"}`, http.StatusForbidden)
		return
	}
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil {
		http.Error(w, `{"error":"hôte introuvable"}`, http.StatusNotFound)
		return
	}
	var body struct {
		Labels        map[string]string `json:"labels"`
		DesiredConfig json.RawMessage   `json:"desired_config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
		return
	}
	if body.Labels != nil {
		b, _ := json.Marshal(body.Labels)
		_ = a.Store.UpdateHostLabels(r.Context(), host.ID, string(b))
	}
	if len(body.DesiredConfig) > 0 {
		_ = a.Store.UpdateHostDesiredConfig(r.Context(), host.ID, string(body.DesiredConfig))
	}
	host, _ = a.Store.GetHostByName(r.Context(), hostName)
	writeJSON(w, hostOpsView(host))
}

func (a *API) applyAgentSnapshot(ctx context.Context, host store.Host, info connectors.AgentInfo) store.HostAgentSnapshot {
	now := time.Now().UTC()
	hb := info.HeartbeatAt
	profile, _ := json.Marshal(info.HardwareProfile)
	observed, _ := json.Marshal(map[string]any{
		"discovered_services": info.DiscoveredServices,
		"agent_version":       info.Version,
		"declared_capacity":   info.DeclaredCapacity,
		"suggested_capacity":  info.SuggestedCapacity,
		"gpu_vendor":          info.HardwareProfile.Vendor,
	})
	score := computeHealthScore(host, info, true)
	drift := computeDrift(host.DesiredConfigJSON, string(observed))
	return store.HostAgentSnapshot{
		Version:            info.Version,
		DeclaredCapacity:   info.DeclaredCapacity,
		HeartbeatAt:        &hb,
		CPUModel:           info.Hardware.CPUModel,
		CPUCores:           info.Hardware.CPUCores,
		GPUSummary:         info.Hardware.GPUSummary,
		GPUDriver:          info.Hardware.GPUDriver,
		GPUVRAMMB:          info.Hardware.GPUVRAMMBTotal,
		GPUVRAMFreeMB:      info.Hardware.GPUVRAMMBFree,
		InventoryUpdatedAt: &now,
		Fingerprint:        info.Fingerprint,
		GPUVendor:          info.HardwareProfile.Vendor,
		GPUProfileJSON:     string(profile),
		SuggestedCapacity:  info.SuggestedCapacity,
		ObservedConfigJSON: string(observed),
		DriftJSON:          drift,
		HealthScore:        score,
	}
}

func computeHealthScore(host store.Host, info connectors.AgentInfo, agentOK bool) int {
	score := 0
	if agentOK {
		score += 40
	}
	if info.Version != "" {
		score += 10
	}
	if info.Hardware.GPUVRAMMBTotal > 0 || info.HardwareProfile.Vendor == "cpu" || info.HardwareProfile.Vendor == "apple" {
		score += 20
	}
	if len(info.DiscoveredServices) > 0 {
		score += 15
	}
	if time.Since(info.HeartbeatAt) < 2*time.Minute {
		score += 15
	}
	if host.Quarantined {
		score = minInt(score, 25)
	}
	if score > 100 {
		score = 100
	}
	return score
}

func computeDrift(desiredRaw, observedRaw string) string {
	desired := map[string]any{}
	observed := map[string]any{}
	_ = json.Unmarshal([]byte(nonEmptyJSON(desiredRaw, "{}")), &desired)
	_ = json.Unmarshal([]byte(nonEmptyJSON(observedRaw, "{}")), &observed)
	var drifts []map[string]any
	for k, want := range desired {
		got, ok := observed[k]
		if !ok {
			drifts = append(drifts, map[string]any{"key": k, "desired": want, "observed": nil, "status": "missing"})
			continue
		}
		wb, _ := json.Marshal(want)
		gb, _ := json.Marshal(got)
		if string(wb) != string(gb) {
			drifts = append(drifts, map[string]any{"key": k, "desired": want, "observed": got, "status": "mismatch"})
		}
	}
	if drifts == nil {
		drifts = []map[string]any{}
	}
	b, _ := json.Marshal(drifts)
	return string(b)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func (a *API) handleHostDiscoverServices(w http.ResponseWriter, r *http.Request, hostName string) {
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil {
		http.Error(w, `{"error":"hôte introuvable"}`, http.StatusNotFound)
		return
	}
	// SSH-managed hosts: discovery runs over SSH (no agent :9100).
	if host.ManagementMode == "ssh" || (host.SSHConfigured && host.AgentBaseURL == "") {
		enroll := r.URL.Query().Get("enroll") != "false"
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		disc, err := connectors.SSHDiscover(ctx, a.hostSSHEndpoint(host), host.SSHHost)
		if err != nil && len(disc.DiscoveredServices) == 0 {
			http.Error(w, `{"error":"découverte SSH impossible"}`, http.StatusBadGateway)
			return
		}
		enrolled, _ := a.applySSHDiscovery(r.Context(), host, disc, enroll)
		_ = a.Store.UpdateHostSSHStatus(r.Context(), host.ID, "", true)
		writeJSON(w, map[string]any{
			"host":               host.Name,
			"mode":               "ssh",
			"services":           disc.DiscoveredServices,
			"discovery":          disc,
			"enrolled_services":  enrolled,
			"detections":         disc.Detections,
			"models":             disc.Models,
			"hardware":           disc.Hardware,
			"hardware_profile":   disc.HardwareProfile,
			"suggested_capacity": disc.SuggestedCapacity,
			"fingerprint":        disc.Fingerprint,
		})
		return
	}
	ha, ok := a.hostAgentCtrl()
	if !ok {
		http.Error(w, `{"error":"connecteur host-agent indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	services, err := ha.DiscoverServices(r.Context(), a.hostEndpoint(host))
	if err != nil {
		http.Error(w, `{"error":"découverte impossible"}`, http.StatusBadGateway)
		return
	}
	writeJSON(w, map[string]any{"host": host.Name, "mode": "agent", "services": services})
}

func (a *API) handleHostModels(w http.ResponseWriter, r *http.Request, hostName string) {
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil {
		http.Error(w, `{"error":"hôte introuvable"}`, http.StatusNotFound)
		return
	}
	if host.ManagementMode == "ssh" || (host.SSHConfigured && host.AgentBaseURL == "") {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		raw, err := connectors.SSHRun(ctx, a.hostSSHEndpoint(host), `curl -sf --max-time 5 http://127.0.0.1:11434/api/tags || true`)
		if err != nil && strings.TrimSpace(raw) == "" {
			http.Error(w, `{"error":"catalogue modèles indisponible"}`, http.StatusBadGateway)
			return
		}
		models := connectors.ParseDiscovery("OLLAMA_TAGS_JSON="+strings.TrimSpace(raw)+"\n", host.SSHHost).Models
		writeJSON(w, map[string]any{"models": models, "engine": "ollama", "mode": "ssh"})
		return
	}
	ha, ok := a.hostAgentCtrl()
	if !ok {
		http.Error(w, `{"error":"connecteur host-agent indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	body, err := ha.ListModels(r.Context(), a.hostEndpoint(host))
	if err != nil {
		http.Error(w, `{"error":"catalogue modèles indisponible"}`, http.StatusBadGateway)
		return
	}
	writeJSON(w, body)
}

func (a *API) handleHostModelPull(w http.ResponseWriter, r *http.Request, hostName string) {
	if store.Role(r.Header.Get("X-Uniflot-Role")) != store.RoleAdmin {
		http.Error(w, `{"error":"administrateur requis"}`, http.StatusForbidden)
		return
	}
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil {
		http.Error(w, `{"error":"hôte introuvable"}`, http.StatusNotFound)
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Name) == "" {
		http.Error(w, `{"error":"name requis"}`, http.StatusBadRequest)
		return
	}
	ha, ok := a.hostAgentCtrl()
	if !ok {
		http.Error(w, `{"error":"connecteur host-agent indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	resp, err := ha.PullModel(r.Context(), a.hostEndpoint(host), body.Name)
	if err != nil {
		http.Error(w, `{"error":"pull impossible"}`, http.StatusBadGateway)
		return
	}
	_, _ = a.Store.AddAuditEvent(r.Context(), store.AuditEvent{
		Actor: r.Header.Get("X-Uniflot-User"), Role: r.Header.Get("X-Uniflot-Role"),
		Action: "host_model_pull", TargetType: "host", TargetID: host.ID, Result: "accepted", Detail: body.Name,
	})
	writeJSON(w, resp)
}

func (a *API) handleHostModelDelete(w http.ResponseWriter, r *http.Request, hostName string) {
	if store.Role(r.Header.Get("X-Uniflot-Role")) != store.RoleAdmin {
		http.Error(w, `{"error":"administrateur requis"}`, http.StatusForbidden)
		return
	}
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil {
		http.Error(w, `{"error":"hôte introuvable"}`, http.StatusNotFound)
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Name) == "" {
		http.Error(w, `{"error":"name requis"}`, http.StatusBadRequest)
		return
	}
	ha, ok := a.hostAgentCtrl()
	if !ok {
		http.Error(w, `{"error":"connecteur host-agent indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	resp, err := ha.DeleteModel(r.Context(), a.hostEndpoint(host), body.Name)
	if err != nil {
		http.Error(w, `{"error":"delete impossible"}`, http.StatusBadGateway)
		return
	}
	_, _ = a.Store.AddAuditEvent(r.Context(), store.AuditEvent{
		Actor: r.Header.Get("X-Uniflot-User"), Role: r.Header.Get("X-Uniflot-Role"),
		Action: "host_model_delete", TargetType: "host", TargetID: host.ID, Result: "accepted", Detail: body.Name,
	})
	writeJSON(w, resp)
}

func (a *API) handleHostDriftRemediate(w http.ResponseWriter, r *http.Request, hostName string) {
	if store.Role(r.Header.Get("X-Uniflot-Role")) != store.RoleAdmin {
		http.Error(w, `{"error":"administrateur requis"}`, http.StatusForbidden)
		return
	}
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil {
		http.Error(w, `{"error":"hôte introuvable"}`, http.StatusNotFound)
		return
	}
	var body struct {
		Mode string `json:"mode"` // accept_observed | clear_desired
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	switch strings.TrimSpace(body.Mode) {
	case "clear_desired":
		_ = a.Store.UpdateHostDesiredConfig(r.Context(), host.ID, "{}")
	default:
		// accept_observed: desired := observed
		obs := nonEmptyJSON(host.ObservedConfigJSON, "{}")
		_ = a.Store.UpdateHostDesiredConfig(r.Context(), host.ID, obs)
	}
	drift := computeDrift(host.DesiredConfigJSON, host.ObservedConfigJSON)
	// Recompute after update
	host, _ = a.Store.GetHostByName(r.Context(), hostName)
	drift = computeDrift(host.DesiredConfigJSON, host.ObservedConfigJSON)
	_ = a.Store.UpdateHostAgentSnapshot(r.Context(), host.ID, store.HostAgentSnapshot{
		Version: host.AgentVersion, DeclaredCapacity: host.AgentDeclaredCapacity,
		HeartbeatAt: host.AgentHeartbeatAt, CPUModel: host.CPUModel, CPUCores: host.CPUCores,
		GPUSummary: host.GPUSummary, GPUDriver: host.GPUDriver, GPUVRAMMB: host.GPUVRAMMB,
		GPUVRAMFreeMB: host.GPUVRAMFreeMB, InventoryUpdatedAt: host.InventoryUpdatedAt,
		Fingerprint: host.Fingerprint, GPUVendor: host.GPUVendor, GPUProfileJSON: host.GPUProfileJSON,
		SuggestedCapacity: host.SuggestedCapacity, ObservedConfigJSON: host.ObservedConfigJSON,
		DriftJSON: drift, HealthScore: host.HealthScore,
	})
	host, _ = a.Store.GetHostByName(r.Context(), hostName)
	writeJSON(w, map[string]any{
		"host":   host.Name,
		"mode":   body.Mode,
		"drift":  json.RawMessage(nonEmptyJSON(host.DriftJSON, "[]")),
		"desired": json.RawMessage(nonEmptyJSON(host.DesiredConfigJSON, "{}")),
		"note":   "Remédiation drift : desired aligné sur observed (ou cleared).",
	})
}

func (a *API) handleHostsBulkByLabel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if store.Role(r.Header.Get("X-Uniflot-Role")) != store.RoleAdmin {
		http.Error(w, `{"error":"administrateur requis"}`, http.StatusForbidden)
		return
	}
	var body struct {
		Labels map[string]string `json:"labels"`
		Action string            `json:"action"` // quarantine | unquarantine | drain
		Reason string            `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Labels) == 0 {
		http.Error(w, `{"error":"labels requis"}`, http.StatusBadRequest)
		return
	}
	hosts, err := a.Store.ListHosts(r.Context())
	if err != nil {
		http.Error(w, `{"error":"inventaire indisponible"}`, http.StatusInternalServerError)
		return
	}
	matched := []string{}
	for _, h := range hosts {
		labels := map[string]string{}
		_ = json.Unmarshal([]byte(nonEmptyJSON(h.LabelsJSON, "{}")), &labels)
		ok := true
		for k, v := range body.Labels {
			if labels[k] != v {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		matched = append(matched, h.Name)
		switch body.Action {
		case "quarantine":
			_ = a.Store.UpdateHostQuarantine(r.Context(), h.ID, true, body.Reason)
		case "unquarantine":
			_ = a.Store.UpdateHostQuarantine(r.Context(), h.ID, false, "")
		case "drain":
			svcs, _ := a.Store.ListServices(r.Context())
			for _, svc := range svcs {
				if svc.HostID != nil && *svc.HostID == h.ID && a.Fleet != nil {
					a.Fleet.Drain(svc.ID)
				}
			}
		default:
			http.Error(w, `{"error":"action invalide (quarantine|unquarantine|drain)"}`, http.StatusBadRequest)
			return
		}
	}
	_, _ = a.Store.AddAuditEvent(r.Context(), store.AuditEvent{
		Actor: r.Header.Get("X-Uniflot-User"), Role: r.Header.Get("X-Uniflot-Role"),
		Action: "hosts_bulk", TargetType: "fleet", Result: body.Action,
		Detail: fmt.Sprintf("labels=%v hosts=%v", body.Labels, matched),
	})
	writeJSON(w, map[string]any{
		"action":  body.Action,
		"labels":  body.Labels,
		"matched": matched,
		"count":   len(matched),
	})
}

func (a *API) handleHostGPUTelemetry(w http.ResponseWriter, r *http.Request, hostName string) {
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil {
		http.Error(w, `{"error":"hôte introuvable"}`, http.StatusNotFound)
		return
	}
	if host.ManagementMode == "ssh" || (host.SSHConfigured && host.AgentBaseURL == "") {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		tel, err := connectors.SSHGPUTelemetryRun(ctx, a.hostSSHEndpoint(host))
		if err != nil && len(tel.GPUs) == 0 {
			http.Error(w, `{"error":"télémétrie GPU indisponible"}`, http.StatusBadGateway)
			return
		}
		writeJSON(w, tel)
		return
	}
	ha, ok := a.hostAgentCtrl()
	if !ok {
		http.Error(w, `{"error":"connecteur host-agent indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	body, err := ha.GPUTelemetry(r.Context(), a.hostEndpoint(host))
	if err != nil {
		http.Error(w, `{"error":"télémétrie GPU indisponible"}`, http.StatusBadGateway)
		return
	}
	writeJSON(w, body)
}

func (a *API) handleHostUpdateStatus(w http.ResponseWriter, r *http.Request, hostName string) {
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil {
		http.Error(w, `{"error":"hôte introuvable"}`, http.StatusNotFound)
		return
	}
	ha, ok := a.hostAgentCtrl()
	if !ok {
		http.Error(w, `{"error":"connecteur host-agent indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	body, err := ha.UpdateStatus(r.Context(), a.hostEndpoint(host))
	if err != nil {
		http.Error(w, `{"error":"statut update indisponible"}`, http.StatusBadGateway)
		return
	}
	writeJSON(w, body)
}

func (a *API) handleHostHealth(w http.ResponseWriter, r *http.Request, hostName string) {
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil {
		http.Error(w, `{"error":"hôte introuvable"}`, http.StatusNotFound)
		return
	}
	ha, ok := a.hostAgentCtrl()
	agentOK := false
	var info connectors.AgentInfo
	if ok {
		if i, err := ha.ReadAgentInfo(r.Context(), a.hostEndpoint(host)); err == nil {
			info = i
			agentOK = true
			snap := a.applyAgentSnapshot(r.Context(), host, info)
			_ = a.Store.UpdateHostAgentSnapshot(r.Context(), host.ID, snap)
			host, _ = a.Store.GetHostByName(r.Context(), hostName)
		}
	}
	writeJSON(w, map[string]any{
		"host":         host.Name,
		"health_score": host.HealthScore,
		"quarantined":  host.Quarantined,
		"components": map[string]any{
			"agent_reachable": agentOK,
			"heartbeat_fresh": agentOK && time.Since(info.HeartbeatAt) < 2*time.Minute,
			"gpu_present":     info.Hardware.GPUVRAMMBTotal > 0 || info.HardwareProfile.Vendor == "apple",
			"services_found":  len(info.DiscoveredServices),
		},
		"note": "Score composite 0–100 (agent, heartbeat, GPU/CPU, services découverts, quarantine).",
	})
}

func (a *API) handleHostDrift(w http.ResponseWriter, r *http.Request, hostName string) {
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil {
		http.Error(w, `{"error":"hôte introuvable"}`, http.StatusNotFound)
		return
	}
	writeJSON(w, map[string]any{
		"host":            host.Name,
		"desired_config":  json.RawMessage(nonEmptyJSON(host.DesiredConfigJSON, "{}")),
		"observed_config": json.RawMessage(nonEmptyJSON(host.ObservedConfigJSON, "{}")),
		"drift":           json.RawMessage(nonEmptyJSON(host.DriftJSON, "[]")),
	})
}

func (a *API) handleHostDriftRefresh(w http.ResponseWriter, r *http.Request, hostName string) {
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil {
		http.Error(w, `{"error":"hôte introuvable"}`, http.StatusNotFound)
		return
	}
	ha, ok := a.hostAgentCtrl()
	if !ok {
		http.Error(w, `{"error":"connecteur host-agent indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	info, err := ha.ReadAgentInfo(r.Context(), a.hostEndpoint(host))
	if err != nil {
		http.Error(w, `{"error":"refresh drift impossible"}`, http.StatusBadGateway)
		return
	}
	snap := a.applyAgentSnapshot(r.Context(), host, info)
	_ = a.Store.UpdateHostAgentSnapshot(r.Context(), host.ID, snap)
	host, _ = a.Store.GetHostByName(r.Context(), hostName)
	a.handleHostDrift(w, r, host.Name)
}

func (a *API) handleHostQuarantine(w http.ResponseWriter, r *http.Request, hostName string) {
	if store.Role(r.Header.Get("X-Uniflot-Role")) != store.RoleAdmin {
		http.Error(w, `{"error":"administrateur requis"}`, http.StatusForbidden)
		return
	}
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil {
		http.Error(w, `{"error":"hôte introuvable"}`, http.StatusNotFound)
		return
	}
	var body struct {
		Quarantined bool   `json:"quarantined"`
		Reason      string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
		return
	}
	_ = a.Store.UpdateHostQuarantine(r.Context(), host.ID, body.Quarantined, body.Reason)
	_, _ = a.Store.AddAuditEvent(r.Context(), store.AuditEvent{
		Actor: r.Header.Get("X-Uniflot-User"), Role: r.Header.Get("X-Uniflot-Role"),
		Action: "host_quarantine", TargetType: "host", TargetID: host.ID,
		Result: strconv.FormatBool(body.Quarantined), Detail: body.Reason,
	})
	host, _ = a.Store.GetHostByName(r.Context(), hostName)
	writeJSON(w, hostOpsView(host))
}

func (a *API) handleHostSSHBootstrap(w http.ResponseWriter, r *http.Request, hostName string) {
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil {
		http.Error(w, `{"error":"hôte introuvable"}`, http.StatusNotFound)
		return
	}
	var body struct {
		SSHTarget string `json:"ssh_target"` // user@host
		Token     string `json:"agent_token"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	token := body.Token
	if token == "" {
		token = host.AgentToken
	}
	if token == "" {
		token = randomToken()
	}
	target := strings.TrimSpace(body.SSHTarget)
	if target == "" {
		target = "ubuntu@" + host.Name
	}
	oneLiner := hostInstallOneLiner(host.Name, token, "ollama", "ollama.service", maxInt(host.SuggestedCapacity, 1))
	sshCmd := fmt.Sprintf("ssh -o StrictHostKeyChecking=accept-new %s 'bash -s' <<'UNIFLOT_EOF'\n%s\nUNIFLOT_EOF", target, oneLiner)
	writeJSON(w, map[string]any{
		"host":           host.Name,
		"ssh_target":     target,
		"ssh_command":    sshCmd,
		"agent_token":    token,
		"note":           "La gateway ne lance pas SSH elle-même (pas de shell distant). Exécutez la commande depuis un bastion autorisé.",
		"security_note":  "Allow-list bastion only — jamais de terminal libre dans la console web.",
	})
}

func (a *API) handleHostTLSEnroll(w http.ResponseWriter, r *http.Request, hostName string) {
	if store.Role(r.Header.Get("X-Uniflot-Role")) != store.RoleAdmin {
		http.Error(w, `{"error":"administrateur requis"}`, http.StatusForbidden)
		return
	}
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil {
		http.Error(w, `{"error":"hôte introuvable"}`, http.StatusNotFound)
		return
	}
	nonce := randomToken()
	sum := sha256.Sum256([]byte(host.ID + "|" + nonce))
	fp := hex.EncodeToString(sum[:12])
	_ = a.Store.UpdateHostTLSFingerprint(r.Context(), host.ID, fp)
	writeJSON(w, map[string]any{
		"host":            host.Name,
		"tls_fingerprint": fp,
		"enroll_nonce":    nonce,
		"next_steps": []string{
			"Générer une CSR agent (openssl) avec CN=" + host.Name,
			"Signer avec la CA Uniflot (HOST_AGENT_CA_FILE côté gateway)",
			"Placer cert/key dans /etc/uniflot/ et retirer agent_tls_skip_verify",
		},
		"note": "Auto-TLS enroll : empreinte enregistrée ; bascule mTLS manuelle guidée (pas de CA embarquée dans Git).",
	})
}

func (a *API) handleHostWarmPinSuggestions(w http.ResponseWriter, r *http.Request, hostName string) {
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil {
		http.Error(w, `{"error":"hôte introuvable"}`, http.StatusNotFound)
		return
	}
	ha, ok := a.hostAgentCtrl()
	var models []any
	if ok {
		if raw, err := ha.ListModels(r.Context(), a.hostEndpoint(host)); err == nil {
			if m, ok := raw.(map[string]any); ok {
				models, _ = m["models"].([]any)
			}
		}
	}
	vram := host.GPUVRAMMB
	if vram <= 0 {
		vram = host.SuggestedCapacity * 8 * 1024
	}
	budget := vram
	suggestions := []map[string]any{}
	for _, m := range models {
		row, _ := m.(map[string]any)
		name, _ := row["name"].(string)
		size := int64(0)
		switch v := row["size"].(type) {
		case float64:
			size = int64(v)
		case int64:
			size = v
		}
		sizeMB := int(size / (1024 * 1024))
		if sizeMB <= 0 {
			sizeMB = 4096
		}
		if budget >= sizeMB {
			suggestions = append(suggestions, map[string]any{
				"model": name, "approx_vram_mb": sizeMB, "action": "pin",
			})
			budget -= sizeMB
		}
		if len(suggestions) >= 5 {
			break
		}
	}
	writeJSON(w, map[string]any{
		"host":               host.Name,
		"vram_budget_mb":     vram,
		"suggested_pins":     suggestions,
		"note":               "Suggestions warm/pin selon VRAM libre/totale — appliquer via API warm-pool existante.",
		"warm_pool_endpoint": "/api/admin/warm-pool",
	})
}
