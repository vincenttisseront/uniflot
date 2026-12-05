package admin

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func (a *API) mountLot20(mux *http.ServeMux, adminOnly []store.Role) {
	// Nested under /api/admin/keys/{id}/tokens — handled via key routes extension.
	mux.HandleFunc("/api/admin/tokens", a.Auth.RequireRoles(a.handleAdminMintToken, adminOnly...))
}

// handleAdminMintToken mints a short-lived JWT for a client key (admin only).
// POST /api/admin/tokens  { "key_id": "...", "ttl_seconds": 900, "label": "gha-job" }
func (a *API) handleAdminMintToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if a.Store == nil || a.Auth == nil {
		http.Error(w, `{"error":"jetons indisponibles"}`, http.StatusServiceUnavailable)
		return
	}
	var body struct {
		KeyID      string `json:"key_id"`
		TTLSeconds int    `json:"ttl_seconds"`
		Label      string `json:"label"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.KeyID) == "" {
		http.Error(w, `{"error":"key_id requis"}`, http.StatusBadRequest)
		return
	}
	k, err := a.Store.GetClientKey(r.Context(), body.KeyID)
	if err != nil {
		http.Error(w, `{"error":"clé introuvable"}`, http.StatusNotFound)
		return
	}
	if k.Status != store.KeyActive {
		http.Error(w, `{"error":"clé non active","kind":"inactive_key"}`, http.StatusConflict)
		return
	}
	parent := auth.ClientKeyInfo{
		ID:              k.ID,
		Label:           k.Label,
		Scope:           k.Scope,
		Status:          k.Status,
		RPMLimit:        k.RPMLimit,
		AllowedModels:   append([]string{}, k.AllowedModels...),
		AllowedServices: append([]string{}, k.AllowedServices...),
		AllowedTools:    append([]string{}, k.AllowedTools...),
		AllowedGroups:   append([]string{}, k.AllowedGroups...),
		AllowedCIDRs:    append([]string{}, k.AllowedCIDRs...),
		AllowedWindows:  append([]string{}, k.AllowedWindows...),
	}
	tok, claims, err := a.Auth.MintTTLToken(parent, auth.MintTTLOptions{
		TTL:   time.Duration(body.TTLSeconds) * time.Second,
		Label: body.Label,
	})
	if err != nil {
		http.Error(w, `{"error":"échec émission jeton"}`, http.StatusInternalServerError)
		return
	}
	_, _ = a.Store.AddAuditEvent(r.Context(), store.AuditEvent{
		Actor: r.Header.Get("X-Uniflot-User"), Role: r.Header.Get("X-Uniflot-Role"),
		Action: "token_mint", TargetType: "client_key", TargetID: k.ID, Result: "ok",
		Detail: "jti=" + claims.JTI + " ttl_s=" + strconv.FormatInt(claims.Exp-claims.Iat, 10),
	})
	writeJSON(w, map[string]any{
		"access_token": tok,
		"token_type":   "Bearer",
		"expires_in":   claims.Exp - claims.Iat,
		"expires_at":   time.Unix(claims.Exp, 0).UTC().Format(time.RFC3339),
		"jti":          claims.JTI,
		"key_id":       claims.KeyID,
		"key_label":    k.Label,
		"fingerprint":  k.Fingerprint,
		"purpose":      claims.Purpose,
		"note":         "Jeton court durée (CI). La valeur secrète longue durée n’est jamais exposée. Révoquer la clé parente invalide les jetons.",
	})
}

// mintKeyToken handles POST /api/admin/keys/{id}/tokens
func (a *API) mintKeyToken(w http.ResponseWriter, r *http.Request, id string) {
	var body struct {
		TTLSeconds int    `json:"ttl_seconds"`
		Label      string `json:"label"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if a.Store == nil || a.Auth == nil {
		http.Error(w, `{"error":"jetons indisponibles"}`, http.StatusServiceUnavailable)
		return
	}
	k, err := a.Store.GetClientKey(r.Context(), id)
	if err != nil {
		http.Error(w, `{"error":"clé introuvable"}`, http.StatusNotFound)
		return
	}
	if k.Status != store.KeyActive {
		http.Error(w, `{"error":"clé non active","kind":"inactive_key"}`, http.StatusConflict)
		return
	}
	parent := auth.ClientKeyInfo{
		ID: k.ID, Label: k.Label, Scope: k.Scope, Status: k.Status, RPMLimit: k.RPMLimit,
		AllowedModels: append([]string{}, k.AllowedModels...), AllowedServices: append([]string{}, k.AllowedServices...),
		AllowedTools: append([]string{}, k.AllowedTools...), AllowedGroups: append([]string{}, k.AllowedGroups...),
		AllowedCIDRs: append([]string{}, k.AllowedCIDRs...), AllowedWindows: append([]string{}, k.AllowedWindows...),
	}
	tok, claims, err := a.Auth.MintTTLToken(parent, auth.MintTTLOptions{
		TTL: time.Duration(body.TTLSeconds) * time.Second, Label: body.Label,
	})
	if err != nil {
		http.Error(w, `{"error":"échec émission jeton"}`, http.StatusInternalServerError)
		return
	}
	_, _ = a.Store.AddAuditEvent(r.Context(), store.AuditEvent{
		Actor: r.Header.Get("X-Uniflot-User"), Role: r.Header.Get("X-Uniflot-Role"),
		Action: "token_mint", TargetType: "client_key", TargetID: k.ID, Result: "ok",
		Detail: "jti=" + claims.JTI,
	})
	writeJSON(w, map[string]any{
		"access_token": tok,
		"token_type":   "Bearer",
		"expires_in":   claims.Exp - claims.Iat,
		"expires_at":   time.Unix(claims.Exp, 0).UTC().Format(time.RFC3339),
		"jti":          claims.JTI,
		"key_id":       claims.KeyID,
		"purpose":      claims.Purpose,
	})
}
