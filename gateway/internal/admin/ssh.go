package admin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/vincenttisseront/uniflot/gateway/internal/connectors"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

var sshWSUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin: func(r *http.Request) bool {
		return true // console may be on another origin behind Traefik; tighten later
	},
}

func (a *API) hostSSHEndpoint(host store.Host) connectors.SSHEndpoint {
	return connectors.SSHEndpoint{
		Host:       host.SSHHost,
		Port:       host.SSHPort,
		User:       host.SSHUser,
		AuthMode:   host.SSHAuthMode,
		Password:   host.SSHPassword,
		PrivateKey: host.SSHPrivateKey,
	}
}

func (a *API) handleHostSSHConfig(w http.ResponseWriter, r *http.Request, hostName string) {
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil {
		http.Error(w, `{"error":"hôte introuvable"}`, http.StatusNotFound)
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, map[string]any{
			"host":             host.Name,
			"management_mode":  host.ManagementMode,
			"ssh_host":         host.SSHHost,
			"ssh_port":         host.SSHPort,
			"ssh_user":         host.SSHUser,
			"ssh_auth_mode":    host.SSHAuthMode,
			"ssh_configured":   host.SSHConfigured,
			"ssh_has_password": host.SSHPassword != "",
			"ssh_has_key":      host.SSHPrivateKey != "",
			"ssh_last_error":   host.SSHLastError,
			"ssh_last_ok_at":   host.SSHLastOKAt,
		})
		return
	}
	if r.Method != http.MethodPut && r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		ManagementMode string `json:"management_mode"`
		SSHHost        string `json:"ssh_host"`
		SSHPort        int    `json:"ssh_port"`
		SSHUser        string `json:"ssh_user"`
		SSHAuthMode    string `json:"ssh_auth_mode"`
		SSHPassword    string `json:"ssh_password"`
		SSHPrivateKey  string `json:"ssh_private_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
		return
	}
	mode := strings.TrimSpace(body.ManagementMode)
	if mode == "" {
		mode = "ssh"
	}
	auth := strings.TrimSpace(body.SSHAuthMode)
	if auth == "" {
		auth = host.SSHAuthMode
	}
	sshHost := strings.TrimSpace(body.SSHHost)
	if sshHost == "" {
		sshHost = host.SSHHost
	}
	user := strings.TrimSpace(body.SSHUser)
	if user == "" {
		user = host.SSHUser
	}
	port := body.SSHPort
	if port <= 0 {
		port = host.SSHPort
	}
	if err := a.Store.UpdateHostSSH(r.Context(), host.ID, mode, sshHost, user, auth, body.SSHPassword, body.SSHPrivateKey, port); err != nil {
		http.Error(w, `{"error":"échec enregistrement SSH"}`, http.StatusInternalServerError)
		return
	}
	host, _ = a.Store.GetHostByName(r.Context(), hostName)
	writeJSON(w, map[string]any{
		"ok":              true,
		"management_mode": host.ManagementMode,
		"ssh_configured":  host.SSHConfigured,
		"ssh_host":        host.SSHHost,
		"ssh_port":        host.SSHPort,
		"ssh_user":        host.SSHUser,
		"ssh_auth_mode":   host.SSHAuthMode,
	})
}

func (a *API) handleHostSSHTest(w http.ResponseWriter, r *http.Request, hostName string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil {
		http.Error(w, `{"error":"hôte introuvable"}`, http.StatusNotFound)
		return
	}
	ep := a.hostSSHEndpoint(host)
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	res, err := connectors.SSHTest(ctx, ep)
	if err != nil {
		_ = a.Store.UpdateHostSSHStatus(r.Context(), host.ID, err.Error(), false)
		writeJSON(w, res)
		return
	}
	_ = a.Store.UpdateHostSSHStatus(r.Context(), host.ID, "", true)
	writeJSON(w, res)
}

func (a *API) handleHostSSHExec(w http.ResponseWriter, r *http.Request, hostName string) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil {
		http.Error(w, `{"error":"hôte introuvable"}`, http.StatusNotFound)
		return
	}
	var body struct {
		Command string `json:"command"` // allowlisted key
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
		return
	}
	script, ok := connectors.AllowlistedSSHCommands[strings.TrimSpace(body.Command)]
	if !ok {
		http.Error(w, `{"error":"commande non autorisée (allow-list)"}`, http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	out, err := connectors.SSHRun(ctx, a.hostSSHEndpoint(host), script)
	resp := map[string]any{
		"command": body.Command,
		"output":  out,
		"ok":      err == nil,
	}
	if err != nil {
		resp["error"] = err.Error()
		_ = a.Store.UpdateHostSSHStatus(r.Context(), host.ID, err.Error(), false)
	} else {
		_ = a.Store.UpdateHostSSHStatus(r.Context(), host.ID, "", true)
		cmd := strings.TrimSpace(body.Command)
		if cmd == "inventory" || cmd == "discover" {
			disc := connectors.ParseDiscovery(out, host.SSHHost)
			resp["inventory"] = disc.Inventory
			resp["discovery"] = disc
			enrolled, _ := a.applySSHDiscovery(r.Context(), host, disc, true)
			resp["enrolled_services"] = enrolled
		}
	}
	writeJSON(w, resp)
}

func (a *API) applySSHInventory(ctx context.Context, host store.Host, inv map[string]any) {
	// Legacy path kept for ParseInventory-only callers.
	disc := connectors.ParseDiscovery("", host.SSHHost)
	disc.Inventory = inv
	if v := str(inv["cpu_model"]); v != "" {
		disc.Hardware.CPUModel = v
	}
	if v := str(inv["gpu_summary"]); v != "" {
		disc.Hardware.GPUSummary = v
	}
	if v := str(inv["gpu_driver"]); v != "" {
		disc.Hardware.GPUDriver = v
	}
	if cores := str(inv["cpu_cores"]); cores != "" {
		if n, err := strconv.Atoi(cores); err == nil {
			disc.Hardware.CPUCores = n
		}
	}
	disc.Fingerprint = "ssh:" + host.Name + ":" + str(inv["hostname"])
	disc.SuggestedCapacity = 1
	_, _ = a.applySSHDiscovery(ctx, host, disc, false)
}

// applySSHDiscovery persists hardware/fingerprint/observed services and optionally enrolls them in the fleet.
func (a *API) applySSHDiscovery(ctx context.Context, host store.Host, disc connectors.SSHDiscovery, enrollServices bool) ([]map[string]any, error) {
	now := time.Now().UTC()
	profile, _ := json.Marshal(disc.HardwareProfile)
	observed, _ := json.Marshal(map[string]any{
		"discovered_services": disc.DiscoveredServices,
		"agent_version":       "ssh",
		"declared_capacity":   disc.SuggestedCapacity,
		"suggested_capacity":  disc.SuggestedCapacity,
		"gpu_vendor":          disc.HardwareProfile.Vendor,
		"models":              disc.Models,
		"ollama_version":      disc.OllamaVersion,
		"management_mode":     "ssh",
	})
	score := 40
	if disc.Hardware.CPUModel != "" || disc.Hardware.CPUCores > 0 {
		score += 10
	}
	if disc.Hardware.GPUVRAMMBTotal > 0 || disc.HardwareProfile.Vendor == "cpu" || disc.HardwareProfile.Vendor == "apple" {
		score += 20
	}
	if len(disc.DiscoveredServices) > 0 {
		score += 15
	}
	score += 15 // fresh SSH discovery heartbeat
	if host.Quarantined {
		score = minInt(score, 25)
	}
	if score > 100 {
		score = 100
	}
	snap := store.HostAgentSnapshot{
		Version:            "ssh",
		DeclaredCapacity:   disc.SuggestedCapacity,
		HeartbeatAt:        &now,
		InventoryUpdatedAt: &now,
		CPUModel:           disc.Hardware.CPUModel,
		CPUCores:           disc.Hardware.CPUCores,
		GPUSummary:         disc.Hardware.GPUSummary,
		GPUDriver:          disc.Hardware.GPUDriver,
		GPUVRAMMB:          disc.Hardware.GPUVRAMMBTotal,
		GPUVRAMFreeMB:      disc.Hardware.GPUVRAMMBFree,
		Fingerprint:        disc.Fingerprint,
		GPUVendor:          disc.HardwareProfile.Vendor,
		GPUProfileJSON:     string(profile),
		SuggestedCapacity:  disc.SuggestedCapacity,
		ObservedConfigJSON: string(observed),
		HealthScore:        score,
	}
	if err := a.Store.UpdateHostAgentSnapshot(ctx, host.ID, snap); err != nil {
		return nil, err
	}

	var enrolled []map[string]any
	if !enrollServices {
		return enrolled, nil
	}
	cap := disc.SuggestedCapacity
	if cap <= 0 {
		cap = 1
	}
	for _, svc := range disc.DiscoveredServices {
		if strings.TrimSpace(svc.BaseURL) == "" || strings.TrimSpace(svc.Name) == "" {
			continue
		}
		group, err := a.Store.UpsertCapacityGroup(ctx, host.Name+"-"+svc.Name, cap)
		if err != nil {
			continue
		}
		hid := host.ID
		saved, err := a.Store.UpsertService(ctx, store.Service{
			HostID:          &hid,
			Name:            svc.Name,
			Kind:            svc.Kind,
			BaseURL:         svc.BaseURL,
			Capacity:        cap,
			CapacityGroupID: &group.ID,
			Weight:          1,
			Priority:        100,
			DesiredState:    store.DesiredAdmitting,
			AgentServiceName: svc.Name,
		})
		if err != nil {
			enrolled = append(enrolled, map[string]any{"name": svc.Name, "ok": false, "error": err.Error()})
			continue
		}
		enrolled = append(enrolled, map[string]any{
			"name":     saved.Name,
			"id":       saved.ID,
			"kind":     saved.Kind,
			"base_url": saved.BaseURL,
			"ok":       true,
		})
	}
	return enrolled, nil
}

func ptrTime(t time.Time) *time.Time { return &t }

func (a *API) handleHostSSHWS(w http.ResponseWriter, r *http.Request, hostName string) {
	// Browser WebSocket cannot set Authorization — accept ?token=
	if tok := strings.TrimSpace(r.URL.Query().Get("token")); tok != "" && r.Header.Get("Authorization") == "" {
		r.Header.Set("Authorization", "Bearer "+tok)
	}
	sess, ok := a.Auth.SessionFromRequest(r)
	if !ok || (sess.Role != store.RoleAdmin && sess.Role != store.RoleOperator) {
		http.Error(w, `{"error":"non autorisé"}`, http.StatusUnauthorized)
		return
	}
	host, err := a.Store.GetHostByName(r.Context(), hostName)
	if err != nil || !host.SSHConfigured {
		http.Error(w, `{"error":"SSH non configuré"}`, http.StatusBadRequest)
		return
	}
	conn, err := sshWSUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	client, err := connectors.DialSSH(ctx, a.hostSSHEndpoint(host))
	if err != nil {
		_ = conn.WriteMessage(websocket.TextMessage, []byte("SSH dial error: "+err.Error()+"\r\n"))
		return
	}
	defer client.Close()

	session, stdin, stdout, stderr, err := connectors.SSHSessionPipes(client)
	if err != nil {
		_ = conn.WriteMessage(websocket.TextMessage, []byte("SSH session error: "+err.Error()+"\r\n"))
		return
	}
	defer session.Close()

	_ = a.Store.UpdateHostSSHStatus(r.Context(), host.ID, "", true)

	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := stdout.Read(buf)
			if n > 0 {
				_ = conn.WriteMessage(websocket.BinaryMessage, buf[:n])
			}
			if err != nil {
				cancel()
				return
			}
		}
	}()
	go func() {
		buf := make([]byte, 1024)
		for {
			n, err := stderr.Read(buf)
			if n > 0 {
				_ = conn.WriteMessage(websocket.BinaryMessage, buf[:n])
			}
			if err != nil {
				return
			}
		}
	}()

	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			cancel()
			break
		}
		// JSON resize: {"type":"resize","cols":N,"rows":M}
		if len(data) > 0 && data[0] == '{' {
			var msg struct {
				Type string `json:"type"`
				Cols int    `json:"cols"`
				Rows int    `json:"rows"`
			}
			if json.Unmarshal(data, &msg) == nil && msg.Type == "resize" && msg.Cols > 0 && msg.Rows > 0 {
				_ = session.WindowChange(msg.Rows, msg.Cols)
				continue
			}
		}
		if _, err := stdin.Write(data); err != nil {
			break
		}
	}
	_ = session.Close()
	_, _ = io.Copy(io.Discard, stdout)
}

// handleSSHOnboard creates/updates a host for SSH management and runs full discovery
// (hardware, fingerprint, local LLM services, models) then auto-enrolls discovered services.
func (a *API) handleSSHOnboard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		HostName       string            `json:"host_name"`
		SSHHost        string            `json:"ssh_host"`
		SSHPort        int               `json:"ssh_port"`
		SSHUser        string            `json:"ssh_user"`
		SSHAuthMode    string            `json:"ssh_auth_mode"`
		SSHPassword    string            `json:"ssh_password"`
		SSHPrivateKey  string            `json:"ssh_private_key"`
		Labels         map[string]string `json:"labels"`
		RunInventory   *bool             `json:"run_inventory"`   // deprecated alias
		RunDiscovery   *bool             `json:"run_discovery"`   // default true
		EnrollServices *bool             `json:"enroll_services"` // default true
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(body.HostName)
	if name == "" {
		name = strings.TrimSpace(body.SSHHost)
	}
	if name == "" || strings.TrimSpace(body.SSHHost) == "" || strings.TrimSpace(body.SSHUser) == "" {
		http.Error(w, `{"error":"host_name, ssh_host et ssh_user requis"}`, http.StatusBadRequest)
		return
	}
	runDiscovery := true
	if body.RunDiscovery != nil {
		runDiscovery = *body.RunDiscovery
	} else if body.RunInventory != nil {
		runDiscovery = *body.RunInventory
	}
	enrollServices := true
	if body.EnrollServices != nil {
		enrollServices = *body.EnrollServices
	}

	host, _, err := a.Store.EnsureHost(r.Context(), name)
	if err != nil {
		http.Error(w, `{"error":"création hôte impossible"}`, http.StatusInternalServerError)
		return
	}
	if err := a.Store.UpdateHostSSH(r.Context(), host.ID, "ssh", body.SSHHost, body.SSHUser, body.SSHAuthMode, body.SSHPassword, body.SSHPrivateKey, body.SSHPort); err != nil {
		http.Error(w, `{"error":"échec config SSH"}`, http.StatusInternalServerError)
		return
	}
	if body.Labels != nil {
		b, _ := json.Marshal(body.Labels)
		_ = a.Store.UpdateHostLabels(r.Context(), host.ID, string(b))
	}
	host, _ = a.Store.GetHostByName(r.Context(), name)
	out := map[string]any{
		"ok":              true,
		"host":            host.Name,
		"management_mode": "ssh",
		"ssh_configured":  host.SSHConfigured,
		"note":            "Hôte en mode SSH — découverte auto (inventaire, services, modèles) sans uniflot-host-agent.",
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	test, err := connectors.SSHTest(ctx, a.hostSSHEndpoint(host))
	out["test"] = test
	if err != nil {
		_ = a.Store.UpdateHostSSHStatus(r.Context(), host.ID, err.Error(), false)
		out["ok"] = false
		writeJSON(w, out)
		return
	}
	_ = a.Store.UpdateHostSSHStatus(r.Context(), host.ID, "", true)

	if runDiscovery {
		disc, discErr := connectors.SSHDiscover(ctx, a.hostSSHEndpoint(host), host.SSHHost)
		out["discovery"] = disc
		out["inventory"] = disc.Inventory
		out["discovered_services"] = disc.DiscoveredServices
		out["hardware"] = disc.Hardware
		out["hardware_profile"] = disc.HardwareProfile
		out["suggested_capacity"] = disc.SuggestedCapacity
		out["fingerprint"] = disc.Fingerprint
		out["models"] = disc.Models
		out["detections"] = disc.Detections
		if discErr != nil {
			out["discovery_error"] = discErr.Error()
			// Still apply whatever was parsed from partial output.
		}
		enrolled, applyErr := a.applySSHDiscovery(r.Context(), host, disc, enrollServices)
		if applyErr != nil {
			out["apply_error"] = applyErr.Error()
		}
		out["enrolled_services"] = enrolled
		if len(enrolled) > 0 && a.SyncNow != nil {
			_ = a.SyncNow()
			out["sync_triggered"] = true
		}
		if disc.Hostname != "" && strings.TrimSpace(body.HostName) == "" {
			out["suggested_name"] = disc.Hostname
		}
		out["note"] = "SSH OK — découverte terminée ; services détectés enregistrés dans la flotte (base_url = IP hôte)."
	}
	writeJSON(w, out)
}
