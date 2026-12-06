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
		if body.Command == "inventory" {
			inv := connectors.ParseInventory(out)
			resp["inventory"] = inv
			a.applySSHInventory(r.Context(), host, inv)
		}
	}
	writeJSON(w, resp)
}

func (a *API) applySSHInventory(ctx context.Context, host store.Host, inv map[string]any) {
	snap := store.HostAgentSnapshot{
		Version:            "ssh",
		HeartbeatAt:        ptrTime(time.Now().UTC()),
		InventoryUpdatedAt: ptrTime(time.Now().UTC()),
		CPUModel:           str(inv["cpu_model"]),
		GPUSummary:         str(inv["gpu_summary"]),
		GPUDriver:          str(inv["gpu_driver"]),
		Fingerprint:        "ssh:" + host.Name + ":" + str(inv["hostname"]),
		HealthScore:        70,
	}
	if cores := str(inv["cpu_cores"]); cores != "" {
		if n, err := strconv.Atoi(cores); err == nil {
			snap.CPUCores = n
		}
	}
	if str(inv["ollama"]) == "active" {
		snap.HealthScore = 90
	}
	_ = a.Store.UpdateHostAgentSnapshot(ctx, host.ID, snap)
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

// handleSSHOnboard creates/updates a host for SSH management and optionally runs inventory.
func (a *API) handleSSHOnboard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		HostName      string            `json:"host_name"`
		SSHHost       string            `json:"ssh_host"`
		SSHPort       int               `json:"ssh_port"`
		SSHUser       string            `json:"ssh_user"`
		SSHAuthMode   string            `json:"ssh_auth_mode"`
		SSHPassword   string            `json:"ssh_password"`
		SSHPrivateKey string            `json:"ssh_private_key"`
		Labels        map[string]string `json:"labels"`
		RunInventory  bool              `json:"run_inventory"`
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
		"note":            "Hôte en mode SSH — plus besoin de uniflot-host-agent pour le pilotage.",
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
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
	if body.RunInventory {
		raw, invErr := connectors.SSHRun(ctx, a.hostSSHEndpoint(host), connectors.InventoryScript)
		inv := connectors.ParseInventory(raw)
		out["inventory"] = inv
		if invErr == nil {
			a.applySSHInventory(r.Context(), host, inv)
		} else {
			out["inventory_error"] = invErr.Error()
		}
	}
	writeJSON(w, out)
}
