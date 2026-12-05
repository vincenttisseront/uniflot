package oidc

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// MockProvider is an in-process OpenID Connect issuer for the demo profile.
// It is never a production IdP — enable only with OIDC_MOCK=true.
type MockProvider struct {
	Issuer       string
	ClientID     string
	ClientSecret string
	Secret       []byte

	mu    sync.Mutex
	codes map[string]codeEntry
	tokens map[string]codeEntry
}

type codeEntry struct {
	Sub   string
	Email string
	Role  string
	Groups []string
	Exp   time.Time
}

func NewMock(issuer, clientID, clientSecret string, secret []byte) *MockProvider {
	return &MockProvider{
		Issuer:       strings.TrimRight(issuer, "/"),
		ClientID:     clientID,
		ClientSecret: clientSecret,
		Secret:       secret,
		codes:        map[string]codeEntry{},
		tokens:       map[string]codeEntry{},
	}
}

func (m *MockProvider) Mount(mux *http.ServeMux) {
	mux.HandleFunc("/.well-known/openid-configuration", m.handleDiscovery)
	mux.HandleFunc("/oidc/authorize", m.handleAuthorize)
	mux.HandleFunc("/oidc/token", m.handleToken)
	mux.HandleFunc("/oidc/userinfo", m.handleUserInfo)
	mux.HandleFunc("/oidc/jwks", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"keys": []any{}})
	})
}

func (m *MockProvider) handleDiscovery(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{
		"issuer":                                m.Issuer,
		"authorization_endpoint":                m.Issuer + "/oidc/authorize",
		"token_endpoint":                        m.Issuer + "/oidc/token",
		"userinfo_endpoint":                     m.Issuer + "/oidc/userinfo",
		"jwks_uri":                              m.Issuer + "/oidc/jwks",
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"HS256"},
		"scopes_supported":                      []string{"openid", "profile", "email"},
		"claims_supported":                      []string{"sub", "email", "name", "uniflot_role", "groups"},
	})
}

func (m *MockProvider) handleAuthorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	clientID := q.Get("client_id")
	redirectURI := q.Get("redirect_uri")
	state := q.Get("state")
	if clientID != m.ClientID || redirectURI == "" {
		http.Error(w, "invalid client", http.StatusBadRequest)
		return
	}
	// Demo auto-login: pick role from query (default operateur for SSO demo).
	role := q.Get("demo_role")
	if role == "" {
		role = "operateur"
	}
	sub := q.Get("login_hint")
	if sub == "" {
		sub = "oidc-demo@" + role
	}
	groups := splitGroups(q.Get("demo_groups"))
	if len(groups) == 0 {
		groups = defaultGroupsForRole(role)
	}
	code := randomCode(m.Secret, sub+role+time.Now().String())
	m.mu.Lock()
	m.codes[code] = codeEntry{
		Sub:   sub,
		Email: sub,
		Role:  role,
		Groups: groups,
		Exp:   time.Now().Add(5 * time.Minute),
	}
	m.mu.Unlock()

	u, err := url.Parse(redirectURI)
	if err != nil {
		http.Error(w, "bad redirect", http.StatusBadRequest)
		return
	}
	vals := u.Query()
	vals.Set("code", code)
	if state != "" {
		vals.Set("state", state)
	}
	u.RawQuery = vals.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

func (m *MockProvider) handleToken(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if r.Form.Get("client_id") != m.ClientID || r.Form.Get("client_secret") != m.ClientSecret {
		http.Error(w, `{"error":"invalid_client"}`, http.StatusUnauthorized)
		return
	}
	code := r.Form.Get("code")
	m.mu.Lock()
	entry, ok := m.codes[code]
	if ok {
		delete(m.codes, code)
	}
	m.mu.Unlock()
	if !ok || time.Now().After(entry.Exp) {
		http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
		return
	}
	idToken, err := m.signIDToken(entry)
	if err != nil {
		http.Error(w, `{"error":"server_error"}`, http.StatusInternalServerError)
		return
	}
	accessToken := "mock-access-" + entry.Sub + "-" + randomCode(m.Secret, entry.Sub+time.Now().String())
	m.mu.Lock()
	m.tokens[accessToken] = entry
	m.mu.Unlock()
	writeJSON(w, map[string]any{
		"access_token": accessToken,
		"token_type":   "Bearer",
		"expires_in":   3600,
		"id_token":     idToken,
	})
}

func (m *MockProvider) handleUserInfo(w http.ResponseWriter, r *http.Request) {
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer mock-access-") {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	m.mu.Lock()
	entry, ok := m.tokens[strings.TrimPrefix(auth, "Bearer ")]
	m.mu.Unlock()
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	writeJSON(w, map[string]any{
		"sub":          entry.Sub,
		"email":        entry.Email,
		"name":         entry.Sub,
		"uniflot_role": entry.Role,
		"groups":       entry.Groups,
	})
}

type idClaims struct {
	Iss         string `json:"iss"`
	Sub         string `json:"sub"`
	Aud         string `json:"aud"`
	Exp         int64  `json:"exp"`
	Iat         int64  `json:"iat"`
	Email       string `json:"email"`
	Name        string `json:"name"`
	UniflotRole string `json:"uniflot_role"`
	Groups      []string `json:"groups"`
}

func (m *MockProvider) signIDToken(entry codeEntry) (string, error) {
	now := time.Now()
	claims := idClaims{
		Iss:         m.Issuer,
		Sub:         entry.Sub,
		Aud:         m.ClientID,
		Exp:         now.Add(time.Hour).Unix(),
		Iat:         now.Unix(),
		Email:       entry.Email,
		Name:        entry.Sub,
		UniflotRole: entry.Role,
		Groups:      entry.Groups,
	}
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	p := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, m.Secret)
	mac.Write([]byte(header + "." + p))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return header + "." + p + "." + sig, nil
}

// ParseIDToken verifies a mock HS256 id_token issued by this provider.
func (m *MockProvider) ParseIDToken(token string) (idClaims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return idClaims{}, errInvalidToken
	}
	mac := hmac.New(sha256.New, m.Secret)
	mac.Write([]byte(parts[0] + "." + parts[1]))
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(expected), []byte(parts[2])) {
		return idClaims{}, errInvalidToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return idClaims{}, err
	}
	var c idClaims
	if err := json.Unmarshal(raw, &c); err != nil {
		return idClaims{}, err
	}
	if c.Iss != m.Issuer || c.Aud != m.ClientID || time.Now().Unix() > c.Exp {
		return idClaims{}, errInvalidToken
	}
	return c, nil
}

var errInvalidToken = &tokenError{"invalid id_token"}

type tokenError struct{ s string }

func (e *tokenError) Error() string { return e.s }

func randomCode(secret []byte, seed string) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(seed))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))[:24]
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func splitGroups(v string) []string {
	if v == "" {
		return nil
	}
	out := []string{}
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func defaultGroupsForRole(role string) []string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "administrateur", "admin":
		return []string{"uniflot:admins"}
	case "utilisateur_chat", "chat", "user":
		return []string{"uniflot:chat"}
	default:
		return []string{"uniflot:operators"}
	}
}
