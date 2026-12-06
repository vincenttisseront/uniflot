package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
	"golang.org/x/crypto/bcrypt"
)

type Session struct {
	User string     `json:"user"`
	Role store.Role `json:"role"`
	Exp  int64      `json:"exp"`
	Via  string     `json:"via"` // local | oidc | emergency
}

type ClientKeyInfo struct {
	ID              string
	Label           string
	Scope           store.KeyScope
	Status          store.KeyStatus
	RPMLimit        int
	AllowedModels   []string
	AllowedServices []string
	AllowedTools    []string
	AllowedGroups   []string
	AllowedCIDRs    []string
	AllowedWindows  []string
}

type keyCtxType struct{}
type sessCtxType struct{}

var clientKeyCtx keyCtxType
var sessionCtx sessCtxType

func ContextWithClientKey(ctx context.Context, info *ClientKeyInfo) context.Context {
	return context.WithValue(ctx, clientKeyCtx, info)
}

func ClientKeyFromContext(ctx context.Context) *ClientKeyInfo {
	v, _ := ctx.Value(clientKeyCtx).(*ClientKeyInfo)
	return v
}

func ContextWithSession(ctx context.Context, sess Session) context.Context {
	return context.WithValue(ctx, sessionCtx, sess)
}

func SessionFromContext(ctx context.Context) (Session, bool) {
	v, ok := ctx.Value(sessionCtx).(Session)
	return v, ok
}

// Auth manages console sessions and client API keys.
type Auth struct {
	Secret           []byte
	LocalAuthEnabled bool
	Store            *store.Store
	Now              func() time.Time

	// Legacy demo env fallback when DB has no matching user.
	DemoAdminUser     string
	DemoAdminPassword string
	ClientAPIKey      string

	mu   sync.RWMutex
	keys map[string]ClientKeyInfo
}

func (a *Auth) SetKeys(keys []store.ClientKey) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.keys = map[string]ClientKeyInfo{}
	for _, k := range keys {
		// Keep suspended keys so RequireClientKeyQuota can return a typed refusal.
		if k.Status == store.KeyRevoked {
			continue
		}
		a.keys[k.KeyValue] = ClientKeyInfo{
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
	}
	if a.ClientAPIKey != "" {
		if _, ok := a.keys[a.ClientAPIKey]; !ok {
			a.keys[a.ClientAPIKey] = ClientKeyInfo{
				ID:     "demo-fleet",
				Label:  "Démo flotte",
				Scope:  store.ScopeFleet,
				Status: store.KeyActive,
			}
		}
	}
}

func (a *Auth) LookupKey(keyValue string) (ClientKeyInfo, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.keys != nil {
		if info, ok := a.keys[keyValue]; ok {
			return info, true
		}
	}
	if keyValue != "" && keyValue == a.ClientAPIKey {
		return ClientKeyInfo{ID: "demo-fleet", Label: "Démo flotte", Scope: store.ScopeFleet, Status: store.KeyActive}, true
	}
	return ClientKeyInfo{}, false
}

// ForceKey inserts or replaces a key entry (tests / admin cache refresh helpers).
func (a *Auth) ForceKey(keyValue string, info ClientKeyInfo) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.keys == nil {
		a.keys = map[string]ClientKeyInfo{}
	}
	a.keys[keyValue] = info
}

func (a *Auth) now() time.Time {
	if a != nil && a.Now != nil {
		return a.Now().UTC()
	}
	return time.Now().UTC()
}

func HashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(b), err
}

func CheckPassword(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func (a *Auth) LoginLocal(ctx context.Context, user, password string) (string, Session, string, bool) {
	if a.Store != nil {
		u, ok, err := a.Store.FindLocalUser(ctx, user)
		if err == nil && ok {
			if !u.Enabled && !u.Emergency {
				return "", Session{}, "compte désactivé", false
			}
			if !a.LocalAuthEnabled && !u.Emergency {
				return "", Session{}, "connexion locale désactivée (utilisez le SSO ou le compte de secours)", false
			}
			if !CheckPassword(u.PasswordHash, password) {
				return "", Session{}, "identifiants incorrects", false
			}
			via := "local"
			if u.Emergency {
				via = "emergency"
			}
			return a.issue(Session{User: u.Username, Role: u.Role, Exp: time.Now().Add(12 * time.Hour).Unix(), Via: via})
		}
	}
	// Env bootstrap (demo only) when no DB user yet.
	if a.LocalAuthEnabled && a.DemoAdminUser != "" && user == a.DemoAdminUser && password == a.DemoAdminPassword {
		return a.issue(Session{User: user, Role: store.RoleAdmin, Exp: time.Now().Add(12 * time.Hour).Unix(), Via: "local"})
	}
	return "", Session{}, "identifiants incorrects", false
}

// NeedsBootstrapAdmin is true when local auth is on and no regular local user exists yet.
func (a *Auth) NeedsBootstrapAdmin(ctx context.Context) bool {
	if a == nil || !a.LocalAuthEnabled || a.Store == nil {
		return false
	}
	n, err := a.Store.CountNonEmergencyLocalUsers(ctx)
	if err != nil {
		return false
	}
	return n == 0
}

const MinBootstrapPasswordLen = 8

// BootstrapFirstAdmin creates the first local administrateur and returns a session.
// Only available when NeedsBootstrapAdmin is true.
func (a *Auth) BootstrapFirstAdmin(ctx context.Context, username, password string) (string, Session, string, bool) {
	username = strings.TrimSpace(username)
	if !a.LocalAuthEnabled {
		return "", Session{}, "connexion locale désactivée", false
	}
	if username == "" {
		return "", Session{}, "identifiant requis", false
	}
	if len(password) < MinBootstrapPasswordLen {
		return "", Session{}, "mot de passe trop court (8 caractères minimum)", false
	}
	if a.Store == nil {
		return "", Session{}, "magasin indisponible", false
	}
	if !a.NeedsBootstrapAdmin(ctx) {
		return "", Session{}, "un administrateur local existe déjà — utilisez la connexion locale", false
	}
	hash, err := HashPassword(password)
	if err != nil {
		return "", Session{}, "échec hachage mot de passe", false
	}
	u, ok, err := a.Store.InsertBootstrapAdmin(ctx, store.LocalUser{
		Username:     username,
		PasswordHash: hash,
		Role:         store.RoleAdmin,
		Enabled:      true,
	})
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") || strings.Contains(err.Error(), "duplicate") {
			return "", Session{}, "identifiant déjà utilisé", false
		}
		return "", Session{}, "échec création administrateur", false
	}
	if !ok {
		return "", Session{}, "un administrateur local existe déjà — utilisez la connexion locale", false
	}
	return a.issue(Session{User: u.Username, Role: store.RoleAdmin, Exp: time.Now().Add(12 * time.Hour).Unix(), Via: "local"})
}

func (a *Auth) IssueOIDCSession(user string, role store.Role) (string, Session, bool) {
	if role == "" {
		role = store.RoleChat
	}
	tok, sess, errMsg, ok := a.issue(Session{User: user, Role: role, Exp: time.Now().Add(12 * time.Hour).Unix(), Via: "oidc"})
	_ = errMsg
	return tok, sess, ok
}

func (a *Auth) issue(sess Session) (string, Session, string, bool) {
	token, err := a.sign(sess)
	if err != nil {
		return "", Session{}, "échec session", false
	}
	return token, sess, "", true
}

func (a *Auth) ParseSession(token string) (Session, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return Session{}, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Session{}, false
	}
	mac := hmac.New(sha256.New, a.Secret)
	mac.Write(payload)
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(expected), []byte(parts[1])) {
		return Session{}, false
	}
	var sess Session
	if err := json.Unmarshal(payload, &sess); err != nil {
		return Session{}, false
	}
	if time.Now().Unix() > sess.Exp {
		return Session{}, false
	}
	if sess.Role == "" {
		sess.Role = store.RoleAdmin
	}
	return sess, true
}

func (a *Auth) sign(sess Session) (string, error) {
	payload, err := json.Marshal(sess)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, a.Secret)
	mac.Write(payload)
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return base64.RawURLEncoding.EncodeToString(payload) + "." + sig, nil
}

func (a *Auth) attachSession(w http.ResponseWriter, r *http.Request, next http.HandlerFunc) {
	token := bearerOrCookie(r)
	if token == "" {
		token = strings.TrimSpace(r.URL.Query().Get("token"))
	}
	if token == "" {
		http.Error(w, `{"error":"non authentifié"}`, http.StatusUnauthorized)
		return
	}
	sess, ok := a.ParseSession(token)
	if !ok {
		http.Error(w, `{"error":"session invalide"}`, http.StatusUnauthorized)
		return
	}
	r.Header.Set("X-Uniflot-User", sess.User)
	r.Header.Set("X-Uniflot-Role", string(sess.Role))
	r.Header.Set("X-Uniflot-Auth-Via", sess.Via)
	next(w, r.WithContext(ContextWithSession(r.Context(), sess)))
}

// RequireSession accepts any authenticated console user.
func (a *Auth) RequireSession(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a.attachSession(w, r, next)
	}
}

// RequireAdmin is kept for compatibility — any session with admin OR operator for read-heavy routes
// should use RequireRoles. Here it means administrateur only.
func (a *Auth) RequireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return a.RequireRoles(next, store.RoleAdmin)
}

func (a *Auth) RequireRoles(next http.HandlerFunc, roles ...store.Role) http.HandlerFunc {
	allowed := map[store.Role]bool{}
	for _, r := range roles {
		allowed[r] = true
	}
	return func(w http.ResponseWriter, r *http.Request) {
		a.attachSession(w, r, func(w http.ResponseWriter, r *http.Request) {
			role := store.Role(r.Header.Get("X-Uniflot-Role"))
			if !allowed[role] {
				http.Error(w, `{"error":"accès refusé pour ce rôle"}`, http.StatusForbidden)
				return
			}
			next(w, r)
		})
	}
}

func (a *Auth) RequireClientKey(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := extractClientKey(r)
		info, ok := a.ResolveClientCredential(key)
		if !ok {
			http.Error(w, `{"error":"clé cliente invalide"}`, http.StatusUnauthorized)
			return
		}
		if info.Status == store.KeySuspended {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"clé suspendue","kind":"suspended_key"}`))
			return
		}
		if info.Status == store.KeyRevoked {
			http.Error(w, `{"error":"clé révoquée","kind":"revoked_key"}`, http.StatusUnauthorized)
			return
		}
		if denied := EvaluateKeyRestrictions(r, &info, a.now()); denied != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(denied.Status)
			_, _ = w.Write([]byte(`{"error":"` + denied.Err + `","kind":"` + denied.Kind + `"}`))
			return
		}
		if LooksLikeJWT(key) {
			w.Header().Set("X-Uniflot-Auth", "ttl")
		} else {
			w.Header().Set("X-Uniflot-Auth", "api_key")
		}
		ctx := ContextWithClientKey(r.Context(), &info)
		next(w, r.WithContext(ctx))
	}
}

func CanOperateFleet(role store.Role) bool {
	return role == store.RoleAdmin || role == store.RoleOperator
}

func CanManageKeys(role store.Role) bool {
	return role == store.RoleAdmin
}

func CanViewAudit(role store.Role) bool {
	return role == store.RoleAdmin || role == store.RoleOperator
}

func CanRemoteControl(role store.Role) bool {
	return role == store.RoleAdmin || role == store.RoleOperator
}

func extractClientKey(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	if strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimPrefix(auth, "Bearer ")
	}
	if key := r.Header.Get("X-API-Key"); key != "" {
		return key
	}
	return ""
}

func bearerOrCookie(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	if strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimPrefix(auth, "Bearer ")
	}
	if c, err := r.Cookie("uniflot_session"); err == nil {
		return c.Value
	}
	if c, err := r.Cookie("uniflot_token"); err == nil {
		return c.Value
	}
	return ""
}

// SessionFromRequest resolves a console session from Authorization, cookie, or ?token=.
func (a *Auth) SessionFromRequest(r *http.Request) (Session, bool) {
	if tok := strings.TrimSpace(r.URL.Query().Get("token")); tok != "" {
		return a.ParseSession(tok)
	}
	return a.ParseSession(bearerOrCookie(r))
}

// DemoAuth is an alias retained for gradual migration of call sites.
type DemoAuth = Auth
