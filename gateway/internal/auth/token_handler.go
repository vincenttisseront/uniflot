package auth

import (
	"encoding/json"
	"net/http"
	"time"
)

// HandleMintToken issues a short-lived JWT from the authenticated parent client key.
// POST /v1/auth/token  body: { "ttl_seconds": 900, "label": "optional" }
func (a *Auth) HandleMintToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}
	parent := ClientKeyFromContext(r.Context())
	if parent == nil {
		http.Error(w, `{"error":"clé cliente invalide"}`, http.StatusUnauthorized)
		return
	}
	var body struct {
		TTLSeconds int    `json:"ttl_seconds"`
		Label      string `json:"label"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	ttl := time.Duration(body.TTLSeconds) * time.Second
	tok, claims, err := a.MintTTLToken(*parent, MintTTLOptions{TTL: ttl, Label: body.Label})
	if err != nil {
		http.Error(w, `{"error":"échec émission jeton"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Uniflot-Auth", "api_key")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token": tok,
		"token_type":   "Bearer",
		"expires_in":   claims.Exp - claims.Iat,
		"expires_at":   time.Unix(claims.Exp, 0).UTC().Format(time.RFC3339),
		"jti":          claims.JTI,
		"key_id":       claims.KeyID,
		"purpose":      claims.Purpose,
		"note":         "Jeton court durée pour CI éphémère ; héritage ACL de la clé parente. Révoquer la clé parente invalide tous les jetons.",
	})
}
