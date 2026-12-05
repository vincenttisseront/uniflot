package admin

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/oidc"
	"github.com/vincenttisseront/uniflot/gateway/internal/quota"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

// Lot4Deps wires identities / keys / audit / backup.
type Lot4Deps struct {
	OIDC    *oidc.Client
	Limiter *quota.Limiter
	OnKeys  func() // refresh key cache
}

func (a *API) mountLot4(mux *http.ServeMux) {
	ops := []store.Role{store.RoleAdmin, store.RoleOperator}
	adminOnly := []store.Role{store.RoleAdmin}
	chatOK := []store.Role{store.RoleAdmin, store.RoleOperator, store.RoleChat}

	mux.HandleFunc("/api/admin/auth/options", a.handleAuthOptions)
	mux.HandleFunc("/api/admin/auth/bootstrap", a.handleBootstrapAdmin)
	mux.HandleFunc("/api/admin/oidc/start", a.handleOIDCStart)
	mux.HandleFunc("/api/admin/oidc/callback", a.handleOIDCCallback)
	mux.HandleFunc("/api/admin/oidc/mappings", a.Auth.RequireRoles(a.handleOIDCRoleMappings, adminOnly...))
	mux.HandleFunc("/api/admin/oidc/mappings/", a.Auth.RequireRoles(a.handleOIDCRoleMappingRoutes, adminOnly...))
	mux.HandleFunc("/api/admin/logout", a.Auth.RequireSession(a.handleLogout))

	mux.HandleFunc("/api/admin/keys", a.Auth.RequireRoles(a.handleKeys, adminOnly...))
	mux.HandleFunc("/api/admin/keys/", a.Auth.RequireRoles(a.handleKeyRoutes, adminOnly...))
	mux.HandleFunc("/api/admin/keys-readonly", a.Auth.RequireRoles(a.handleKeysRead, ops...))

	mux.HandleFunc("/api/admin/activity", a.Auth.RequireRoles(a.handleActivity, ops...))
	mux.HandleFunc("/api/admin/refusals", a.Auth.RequireRoles(a.handleRefusals, ops...))
	mux.HandleFunc("/api/admin/refusals/export", a.Auth.RequireRoles(a.handleRefusalsExport, ops...))
	mux.HandleFunc("/api/admin/audit", a.Auth.RequireRoles(a.handleAudit, ops...))

	mux.HandleFunc("/api/admin/backup", a.Auth.RequireRoles(a.handleBackup, adminOnly...))
	mux.HandleFunc("/api/admin/restore", a.Auth.RequireRoles(a.handleRestore, adminOnly...))

	// Chat remains available to all authenticated roles.
	_ = chatOK
}

func (a *API) handleAuthOptions(w http.ResponseWriter, r *http.Request) {
	oidcEnabled := a.OIDC != nil && a.OIDC.Cfg.Enabled
	bootstrap := a.Auth != nil && a.Auth.NeedsBootstrapAdmin(r.Context())
	writeJSON(w, map[string]any{
		"local_enabled":      a.Auth != nil && a.Auth.LocalAuthEnabled,
		"oidc_enabled":       oidcEnabled,
		"oidc_mock":          oidcEnabled && a.OIDC.Cfg.Mock,
		"bootstrap_admin":    bootstrap,
		"oidc_mapping_note":  "Les groupes OIDC peuvent être mappés vers administrateur / operateur / utilisateur_chat dans Applications.",
		"emergency_hint":     "Si la connexion locale est désactivée, utilisez le SSO ou le compte de secours EMERGENCY_ADMIN_* configuré hors Git.",
		"bootstrap_hint":     "Aucun compte local : créez le premier administrateur (stocké en base, mot de passe haché).",
		"environment":        a.EnvLabel,
		"no_default_prod":    true,
	})
}

func (a *API) handleBootstrapAdmin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if a.Auth == nil {
		http.Error(w, `{"error":"auth indisponible"}`, http.StatusServiceUnavailable)
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
		return
	}
	token, sess, errMsg, ok := a.Auth.BootstrapFirstAdmin(r.Context(), body.Username, body.Password)
	if !ok {
		msg := errMsg
		if msg == "" {
			msg = "création administrateur impossible"
		}
		status := http.StatusBadRequest
		if strings.Contains(msg, "existe déjà") || strings.Contains(msg, "désactivée") {
			status = http.StatusConflict
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
		return
	}
	if a.Store != nil {
		_, _ = a.Store.AddAuditEvent(r.Context(), store.AuditEvent{
			Actor: sess.User, Role: string(sess.Role), Action: "bootstrap_admin", Result: "ok",
		})
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "uniflot_session",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int((12 * time.Hour).Seconds()),
	})
	writeJSON(w, map[string]any{
		"token":       token,
		"user":        sess.User,
		"role":        sess.Role,
		"via":         sess.Via,
		"environment": a.EnvLabel,
		"home":        homeForRole(sess.Role),
		"bootstrapped": true,
	})
}

func (a *API) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     "uniflot_session",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		MaxAge:   -1,
	})
	writeJSON(w, map[string]any{"ok": true})
}

func (a *API) handleOIDCStart(w http.ResponseWriter, r *http.Request) {
	if a.OIDC == nil || !a.OIDC.Cfg.Enabled {
		http.Error(w, `{"error":"SSO OpenID Connect non configuré"}`, http.StatusNotImplemented)
		return
	}
	state := randomHex(16)
	demoRole := r.URL.Query().Get("demo_role")
	url, err := a.OIDC.AuthURL(state, demoRole)
	if err != nil {
		http.Error(w, `{"error":"échec démarrage SSO"}`, http.StatusBadGateway)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "uniflot_oidc_state",
		Value:    state,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   600,
	})
	writeJSON(w, map[string]any{"authorize_url": url, "state": state})
}

func (a *API) handleOIDCCallback(w http.ResponseWriter, r *http.Request) {
	if a.OIDC == nil || !a.OIDC.Cfg.Enabled {
		http.Error(w, `{"error":"SSO non configuré"}`, http.StatusNotImplemented)
		return
	}
	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	if code == "" {
		var body struct {
			Code  string `json:"code"`
			State string `json:"state"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		code = body.Code
		state = body.State
	}
	if c, err := r.Cookie("uniflot_oidc_state"); err == nil && c.Value != "" && state != "" && c.Value != state {
		http.Error(w, `{"error":"state OIDC invalide"}`, http.StatusBadRequest)
		return
	}
	sub, email, role, err := a.OIDC.Exchange(code)
	if err != nil {
		http.Error(w, `{"error":"échange OIDC échoué"}`, http.StatusBadGateway)
		return
	}
	user := email
	if user == "" {
		user = sub
	}
	token, sess, ok := a.Auth.IssueOIDCSession(user, role)
	if !ok {
		http.Error(w, `{"error":"échec session"}`, http.StatusInternalServerError)
		return
	}
	_, _ = a.Store.AddAuditEvent(r.Context(), store.AuditEvent{
		Actor: sess.User, Role: string(sess.Role), Action: "login_oidc", Result: "ok",
	})
	http.SetCookie(w, &http.Cookie{
		Name:     "uniflot_session",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int((12 * time.Hour).Seconds()),
	})
	writeJSON(w, map[string]any{
		"token":       token,
		"user":        sess.User,
		"role":        sess.Role,
		"via":         sess.Via,
		"environment": a.EnvLabel,
	})
}

func (a *API) handleKeys(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		a.writeKeys(w, r, true)
	case http.MethodPost:
		a.createKey(w, r)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *API) handleKeysRead(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	a.writeKeys(w, r, false)
}

func (a *API) writeKeys(w http.ResponseWriter, r *http.Request, includeActions bool) {
	keys, err := a.Store.ListClientKeys(r.Context())
	if err != nil {
		http.Error(w, `{"error":"clés indisponibles"}`, http.StatusInternalServerError)
		return
	}
	out := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		out = append(out, publicKey(k, includeActions))
	}
	writeJSON(w, map[string]any{
		"keys":        out,
		"environment": a.EnvLabel,
		"note":        "La valeur secrète n’est jamais renvoyée ; seule l’empreinte est affichée.",
	})
}

func publicKey(k store.ClientKey, includeActions bool) map[string]any {
	m := map[string]any{
		"id":               k.ID,
		"label":            k.Label,
		"fingerprint":      k.Fingerprint,
		"scope":            k.Scope,
		"status":           k.Status,
		"status_label":     keyStatusLabel(k.Status),
		"rpm_limit":        k.RPMLimit,
		"allowed_models":   k.AllowedModels,
		"allowed_services": k.AllowedServices,
		"allowed_tools":    k.AllowedTools,
		"allowed_groups":   k.AllowedGroups,
		"allowed_cidrs":    k.AllowedCIDRs,
		"allowed_windows":  k.AllowedWindows,
		"suspended_at":     k.SuspendedAt,
		"revoked_at":       k.RevokedAt,
		"created_at":       k.CreatedAt,
		"updated_at":       k.UpdatedAt,
	}
	if includeActions {
		m["actions"] = map[string]bool{
			"suspend":   k.Status == store.KeyActive,
			"resume":    k.Status == store.KeySuspended,
			"revoke":    k.Status != store.KeyRevoked,
			"edit_meta": k.Status != store.KeyRevoked,
		}
	}
	return m
}

func keyStatusLabel(s store.KeyStatus) string {
	switch s {
	case store.KeyActive:
		return "Active"
	case store.KeySuspended:
		return "Suspendue"
	case store.KeyRevoked:
		return "Révoquée"
	default:
		return string(s)
	}
}

func (a *API) createKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Label           string   `json:"label"`
		Scope           string   `json:"scope"`
		RPMLimit        int      `json:"rpm_limit"`
		AllowedModels   []string `json:"allowed_models"`
		AllowedServices []string `json:"allowed_services"`
		AllowedTools    []string `json:"allowed_tools"`
		AllowedGroups   []string `json:"allowed_groups"`
		AllowedCIDRs    []string `json:"allowed_cidrs"`
		AllowedWindows  []string `json:"allowed_windows"`
		KeyValue        string   `json:"key_value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Label == "" {
		http.Error(w, `{"error":"libellé requis"}`, http.StatusBadRequest)
		return
	}
	secret := body.KeyValue
	if secret == "" {
		secret = "uk_" + randomHex(24)
	}
	k, err := a.Store.UpsertClientKey(r.Context(), store.ClientKey{
		Label:           body.Label,
		KeyValue:        secret,
		Scope:           store.KeyScope(body.Scope),
		Status:          store.KeyActive,
		RPMLimit:        body.RPMLimit,
		AllowedModels:   body.AllowedModels,
		AllowedServices: body.AllowedServices,
		AllowedTools:    body.AllowedTools,
		AllowedGroups:   body.AllowedGroups,
		AllowedCIDRs:    body.AllowedCIDRs,
		AllowedWindows:  body.AllowedWindows,
	})
	if err != nil {
		http.Error(w, `{"error":"échec création"}`, http.StatusInternalServerError)
		return
	}
	a.refreshKeys()
	_, _ = a.Store.AddAuditEvent(r.Context(), store.AuditEvent{
		Actor: r.Header.Get("X-Uniflot-User"), Role: r.Header.Get("X-Uniflot-Role"),
		Action: "key_create", TargetType: "client_key", TargetID: k.ID, Result: "ok",
		Detail: "empreinte " + k.Fingerprint,
	})
	resp := publicKey(k, true)
	resp["key_value_once"] = secret // shown once only
	writeJSON(w, resp)
}

func (a *API) handleKeyRoutes(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/admin/keys/"), "/")
	parts := strings.Split(path, "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	id := parts[0]
	action := ""
	if len(parts) > 1 {
		action = parts[1]
	}
	switch {
	case action == "" && r.Method == http.MethodGet:
		k, err := a.Store.GetClientKey(r.Context(), id)
		if err != nil {
			http.Error(w, `{"error":"clé introuvable"}`, http.StatusNotFound)
			return
		}
		writeJSON(w, publicKey(k, true))
	case action == "" && (r.Method == http.MethodPut || r.Method == http.MethodPatch):
		a.patchKey(w, r, id)
	case action == "suspend" && r.Method == http.MethodPost:
		a.setKeyStatus(w, r, id, store.KeySuspended, "key_suspend")
	case action == "resume" && r.Method == http.MethodPost:
		a.setKeyStatus(w, r, id, store.KeyActive, "key_resume")
	case action == "revoke" && r.Method == http.MethodPost:
		a.setKeyStatus(w, r, id, store.KeyRevoked, "key_revoke")
	case action == "tokens" && r.Method == http.MethodPost:
		a.mintKeyToken(w, r, id)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *API) patchKey(w http.ResponseWriter, r *http.Request, id string) {
	var body struct {
		Label           string   `json:"label"`
		Scope           string   `json:"scope"`
		RPMLimit        int      `json:"rpm_limit"`
		AllowedModels   []string `json:"allowed_models"`
		AllowedServices []string `json:"allowed_services"`
		AllowedTools    []string `json:"allowed_tools"`
		AllowedGroups   []string `json:"allowed_groups"`
		AllowedCIDRs    []string `json:"allowed_cidrs"`
		AllowedWindows  []string `json:"allowed_windows"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, `{"error":"requête invalide"}`, http.StatusBadRequest)
		return
	}
	cur, err := a.Store.GetClientKey(r.Context(), id)
	if err != nil {
		http.Error(w, `{"error":"clé introuvable"}`, http.StatusNotFound)
		return
	}
	label := body.Label
	if label == "" {
		label = cur.Label
	}
	scope := store.KeyScope(body.Scope)
	if scope == "" {
		scope = cur.Scope
	}
	k, err := a.Store.UpdateClientKeyMeta(r.Context(), id, label, scope, body.RPMLimit, body.AllowedModels, body.AllowedServices, body.AllowedTools, body.AllowedGroups, body.AllowedCIDRs, body.AllowedWindows)
	if err != nil {
		http.Error(w, `{"error":"échec mise à jour"}`, http.StatusInternalServerError)
		return
	}
	a.refreshKeys()
	_, _ = a.Store.AddAuditEvent(r.Context(), store.AuditEvent{
		Actor: r.Header.Get("X-Uniflot-User"), Role: r.Header.Get("X-Uniflot-Role"),
		Action: "key_update", TargetType: "client_key", TargetID: id, Result: "ok",
	})
	writeJSON(w, publicKey(k, true))
}

func (a *API) setKeyStatus(w http.ResponseWriter, r *http.Request, id string, status store.KeyStatus, action string) {
	k, err := a.Store.SetClientKeyStatus(r.Context(), id, status)
	if err != nil {
		http.Error(w, `{"error":"échec"}`, http.StatusInternalServerError)
		return
	}
	a.refreshKeys()
	_, _ = a.Store.AddAuditEvent(r.Context(), store.AuditEvent{
		Actor: r.Header.Get("X-Uniflot-User"), Role: r.Header.Get("X-Uniflot-Role"),
		Action: action, TargetType: "client_key", TargetID: id, Result: string(status),
		Detail: "empreinte " + k.Fingerprint,
	})
	writeJSON(w, publicKey(k, true))
}

func (a *API) handleActivity(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	services, err := a.Store.ListServices(r.Context())
	if err != nil {
		http.Error(w, `{"error":"inventaire indisponible"}`, http.StatusInternalServerError)
		return
	}
	hosts, _ := a.Store.ListHosts(r.Context())
	hostByID := map[string]store.Host{}
	for _, h := range hosts {
		hostByID[h.ID] = h
	}
	type serverRow struct {
		ServiceID      string `json:"service_id"`
		Name           string `json:"name"`
		HostName       string `json:"host_name"`
		Kind           string `json:"kind"`
		HealthLabel    string `json:"health_label"`
		AdmissionLabel string `json:"admission_label"`
		Active         int    `json:"active"`
		Capacity       int    `json:"capacity"`
		GPU            string `json:"gpu"`
	}
	servers := make([]serverRow, 0, len(services))
	for _, svc := range services {
		if svc.Kind == "mcp" {
			continue
		}
		hostName := ""
		host := store.Host{}
		if svc.HostID != nil {
			host = hostByID[*svc.HostID]
			hostName = host.Name
		}
		servers = append(servers, serverRow{
			ServiceID:      svc.ID,
			Name:           svc.Name,
			HostName:       hostName,
			Kind:           svc.Kind,
			HealthLabel:    healthLabel(svc.Health),
			AdmissionLabel: admissionLabel(a.Fleet.Admission(svc.ID)),
			Active:         a.Fleet.ActiveCount(svc.ID),
			Capacity:       svc.Capacity,
			GPU:            hostGPU(host),
		})
	}
	active := a.Fleet.AllActive()
	writeJSON(w, map[string]any{
		"environment":     a.EnvLabel,
		"refreshed_at":    time.Now().UTC(),
		"servers":         servers,
		"active_requests": active,
		"queue_depth":     a.Fleet.QueueDepth(),
		"seats_note":      "Places = requêtes d’inférence actives observées par la passerelle / capacité configurée (pas le GPU).",
	})
}

func (a *API) refusalFilterFromRequest(r *http.Request) store.RefusalFilter {
	f := store.RefusalFilter{
		Kind:    r.URL.Query().Get("kind"),
		KeyID:   r.URL.Query().Get("key_id"),
		Model:   r.URL.Query().Get("model"),
		Service: r.URL.Query().Get("service_id"),
		Limit:   200,
	}
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			f.Limit = n
		}
	}
	if v := r.URL.Query().Get("since"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			f.Since = &t
		}
	}
	if v := r.URL.Query().Get("until"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			f.Until = &t
		}
	}
	return f
}

func (a *API) handleRefusals(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// Chat users must not reach this route (RBAC); double-check.
	if store.Role(r.Header.Get("X-Uniflot-Role")) == store.RoleChat {
		http.Error(w, `{"error":"accès refusé"}`, http.StatusForbidden)
		return
	}
	f := a.refusalFilterFromRequest(r)
	events, err := a.Store.ListRefusalEvents(r.Context(), f)
	if err != nil {
		http.Error(w, `{"error":"refus indisponibles"}`, http.StatusInternalServerError)
		return
	}
	agg, _ := a.Store.AggregateRefusals(r.Context(), f)
	writeJSON(w, map[string]any{
		"environment": a.EnvLabel,
		"events":      events,
		"aggregates":  agg,
		"kinds": []string{
			"client_quota",
			"fleet_saturated",
			"queue_full",
			"suspended_key",
			"revoked_key",
			"ip_forbidden",
			"schedule_forbidden",
		},
		"note": "Aucun contenu de conversation ni valeur de clé dans ces exports.",
	})
}

func (a *API) handleRefusalsExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if store.Role(r.Header.Get("X-Uniflot-Role")) == store.RoleChat {
		http.Error(w, `{"error":"accès refusé"}`, http.StatusForbidden)
		return
	}
	f := a.refusalFilterFromRequest(r)
	agg, err := a.Store.AggregateRefusals(r.Context(), f)
	if err != nil {
		http.Error(w, `{"error":"export impossible"}`, http.StatusInternalServerError)
		return
	}
	_, _ = a.Store.AddAuditEvent(r.Context(), store.AuditEvent{
		Actor: r.Header.Get("X-Uniflot-User"), Role: r.Header.Get("X-Uniflot-Role"),
		Action: "refusals_export", Result: "ok", Detail: "agrégats sans secrets",
	})
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="uniflot-refusals.json"`)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"exported_at": time.Now().UTC(),
		"filters":     f,
		"aggregates":  agg,
		"privacy":     "no_prompts_no_key_values",
	})
}

func (a *API) handleAudit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			limit = n
		}
	}
	events, err := a.Store.ListAuditEvents(r.Context(), limit)
	if err != nil {
		http.Error(w, `{"error":"audit indisponible"}`, http.StatusInternalServerError)
		return
	}
	mcpCalls, err := a.Store.ListMCPToolCalls(r.Context(), limit)
	if err != nil {
		http.Error(w, `{"error":"audit MCP indisponible"}`, http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{
		"events":         events,
		"mcp_tool_calls": mcpCalls,
		"environment":    a.EnvLabel,
		"privacy":        "Pas de jetons amont, pas de prompts, pas de réponses, pas de valeurs de clés. Les arguments des tool calls sont redactés.",
	})
}

func (a *API) handleBackup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	hosts, _ := a.Store.ListHosts(r.Context())
	services, _ := a.Store.ListServices(r.Context())
	settings, _ := a.Store.GetFleetSettings(r.Context())
	overrides, _ := a.Store.ListModelOverrides(r.Context())
	keys, _ := a.Store.ListClientKeys(r.Context())
	groups, _ := a.Store.ListCapacityGroups(r.Context())
	mappings, _ := a.Store.ListOIDCRoleMappings(r.Context())
	users, _ := a.Store.ListLocalUsers(r.Context())

	svcOut := make([]map[string]any, 0, len(services))
	for _, svc := range services {
		row := publicService(svc)
		row["upstream_token_present"] = svc.UpstreamToken != ""
		delete(row, "upstream_token")
		svcOut = append(svcOut, row)
	}
	keyOut := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		keyOut = append(keyOut, map[string]any{
			"id": k.ID, "label": k.Label, "fingerprint": k.Fingerprint,
			"scope": k.Scope, "status": k.Status, "rpm_limit": k.RPMLimit,
			"allowed_models": k.AllowedModels, "allowed_services": k.AllowedServices, "allowed_tools": k.AllowedTools,
			"allowed_groups": k.AllowedGroups, "allowed_cidrs": k.AllowedCIDRs, "allowed_windows": k.AllowedWindows,
			// key_value intentionally omitted
		})
	}
	userOut := make([]map[string]any, 0, len(users))
	for _, u := range users {
		userOut = append(userOut, map[string]any{
			"username": u.Username, "role": u.Role, "enabled": u.Enabled, "emergency": u.Emergency,
		})
	}
	_, _ = a.Store.AddAuditEvent(r.Context(), store.AuditEvent{
		Actor: r.Header.Get("X-Uniflot-User"), Role: r.Header.Get("X-Uniflot-Role"),
		Action: "config_backup", Result: "ok",
	})
	w.Header().Set("Content-Disposition", `attachment; filename="uniflot-config-backup.json"`)
	writeJSON(w, map[string]any{
		"version":         1,
		"exported_at":     time.Now().UTC(),
		"environment":     a.EnvLabel,
		"hosts":           hosts,
		"capacity_groups": groups,
		"services":        svcOut,
		"fleet_settings":  settings,
		"overrides":       overrides,
		"client_keys":     keyOut,
		"oidc_role_mappings": mappings,
		"local_users":     userOut,
		"secrets_policy":  "Jetons amont et valeurs de clés exclus du fichier ; réinjecter via restauration guidée / env.",
	})
}

func (a *API) handleRestore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, `{"error":"corps invalide"}`, http.StatusBadRequest)
		return
	}
	var payload struct {
		FleetSettings    *store.FleetSettings         `json:"fleet_settings"`
		Overrides        []store.ModelRoutingOverride `json:"overrides"`
		Hosts            []store.Host                 `json:"hosts"`
		OIDCRoleMappings []store.OIDCRoleMapping      `json:"oidc_role_mappings"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		http.Error(w, `{"error":"JSON invalide"}`, http.StatusBadRequest)
		return
	}
	restored := map[string]any{}
	if payload.FleetSettings != nil {
		updated, err := a.Store.UpdateFleetSettings(r.Context(), *payload.FleetSettings)
		if err != nil {
			http.Error(w, `{"error":"échec réglages"}`, http.StatusInternalServerError)
			return
		}
		restored["fleet_settings"] = updated
	}
	nOv := 0
	for _, o := range payload.Overrides {
		if _, err := a.Store.UpsertModelOverride(r.Context(), o.PublicName, o.RoutingPolicy); err == nil {
			nOv++
		}
	}
	restored["overrides"] = nOv
	for _, h := range payload.Hosts {
		if h.Name != "" {
			_, _ = a.Store.UpsertHost(r.Context(), h.Name)
		}
	}
	restored["hosts"] = len(payload.Hosts)
	nMappings := 0
	for _, m := range payload.OIDCRoleMappings {
		if strings.TrimSpace(m.GroupName) == "" || m.Role == "" {
			continue
		}
		if _, err := a.Store.UpsertOIDCRoleMapping(r.Context(), m); err == nil {
			nMappings++
		}
	}
	restored["oidc_role_mappings"] = nMappings
	_, _ = a.Store.AddAuditEvent(r.Context(), store.AuditEvent{
		Actor: r.Header.Get("X-Uniflot-User"), Role: r.Header.Get("X-Uniflot-Role"),
		Action: "config_restore", Result: "ok", Detail: "sans secrets",
	})
	writeJSON(w, map[string]any{
		"ok":       true,
		"restored": restored,
		"note":     "Services/jetons amont et secrets de clés ne sont pas restaurés depuis le fichier (politique secrets).",
	})
}

func (a *API) refreshKeys() {
	if a.OnKeys != nil {
		a.OnKeys()
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (a *API) handleOIDCRoleMappings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		mappings, err := a.Store.ListOIDCRoleMappings(r.Context())
		if err != nil {
			http.Error(w, `{"error":"mappings OIDC indisponibles"}`, http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{"mappings": mappings})
	case http.MethodPost:
		var body struct {
			GroupName string `json:"group_name"`
			Role      string `json:"role"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.GroupName) == "" || strings.TrimSpace(body.Role) == "" {
			http.Error(w, `{"error":"groupe et rôle requis"}`, http.StatusBadRequest)
			return
		}
		mapping, err := a.Store.UpsertOIDCRoleMapping(r.Context(), store.OIDCRoleMapping{
			GroupName: body.GroupName,
			Role:      store.Role(body.Role),
		})
		if err != nil {
			http.Error(w, `{"error":"échec mapping OIDC"}`, http.StatusInternalServerError)
			return
		}
		_, _ = a.Store.AddAuditEvent(r.Context(), store.AuditEvent{
			Actor: r.Header.Get("X-Uniflot-User"), Role: r.Header.Get("X-Uniflot-Role"),
			Action: "oidc_mapping_upsert", TargetType: "oidc_group", TargetID: mapping.ID, Result: "ok",
			Detail: mapping.GroupName + " -> " + string(mapping.Role),
		})
		writeJSON(w, mapping)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *API) handleOIDCRoleMappingRoutes(w http.ResponseWriter, r *http.Request) {
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/admin/oidc/mappings/"), "/")
	if id == "" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodDelete {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := a.Store.DeleteOIDCRoleMapping(r.Context(), id); err != nil {
		http.Error(w, `{"error":"suppression mapping OIDC impossible"}`, http.StatusInternalServerError)
		return
	}
	_, _ = a.Store.AddAuditEvent(r.Context(), store.AuditEvent{
		Actor: r.Header.Get("X-Uniflot-User"), Role: r.Header.Get("X-Uniflot-Role"),
		Action: "oidc_mapping_delete", TargetType: "oidc_group", TargetID: id, Result: "ok",
	})
	writeJSON(w, map[string]any{"ok": true})
}

// EnsureAuthFields extends API with lot4 dependencies.
func (a *API) EnsureAuthFields() {
	if a.Limiter == nil {
		a.Limiter = quota.New()
	}
}
