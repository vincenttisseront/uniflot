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
)

type Session struct {
	User string `json:"user"`
	Role string `json:"role"`
	Exp  int64  `json:"exp"`
}

type ClientKeyInfo struct {
	ID               string
	Label            string
	Scope            store.KeyScope
	AllowedModels    []string
	AllowedServices  []string // MCP service names; fleet scope implies all
}

type keyCtxType struct{}

var clientKeyCtx keyCtxType

func ContextWithClientKey(ctx context.Context, info *ClientKeyInfo) context.Context {
	return context.WithValue(ctx, clientKeyCtx, info)
}

func ClientKeyFromContext(ctx context.Context) *ClientKeyInfo {
	v, _ := ctx.Value(clientKeyCtx).(*ClientKeyInfo)
	return v
}

type DemoAuth struct {
	AdminUser     string
	AdminPassword string
	ClientAPIKey  string // legacy fleet key (always accepted)
	Secret        []byte

	mu   sync.RWMutex
	keys map[string]ClientKeyInfo // key_value -> info
}

func (a *DemoAuth) SetKeys(keys []store.ClientKey) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.keys = map[string]ClientKeyInfo{}
	for _, k := range keys {
		a.keys[k.KeyValue] = ClientKeyInfo{
			ID:              k.ID,
			Label:           k.Label,
			Scope:           k.Scope,
			AllowedModels:   append([]string{}, k.AllowedModels...),
			AllowedServices: append([]string{}, k.AllowedServices...),
		}
	}
	if a.ClientAPIKey != "" {
		if _, ok := a.keys[a.ClientAPIKey]; !ok {
			a.keys[a.ClientAPIKey] = ClientKeyInfo{
				ID:    "demo-fleet",
				Label: "Démo flotte",
				Scope: store.ScopeFleet,
			}
		}
	}
}

func (a *DemoAuth) LookupKey(keyValue string) (ClientKeyInfo, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.keys != nil {
		if info, ok := a.keys[keyValue]; ok {
			return info, true
		}
	}
	if keyValue != "" && keyValue == a.ClientAPIKey {
		return ClientKeyInfo{ID: "demo-fleet", Label: "Démo flotte", Scope: store.ScopeFleet}, true
	}
	return ClientKeyInfo{}, false
}

func (a *DemoAuth) Login(user, password string) (string, Session, bool) {
	if user != a.AdminUser || password != a.AdminPassword {
		return "", Session{}, false
	}
	sess := Session{
		User: user,
		Role: "administrateur",
		Exp:  time.Now().Add(12 * time.Hour).Unix(),
	}
	token, err := a.sign(sess)
	if err != nil {
		return "", Session{}, false
	}
	return token, sess, true
}

func (a *DemoAuth) ParseSession(token string) (Session, bool) {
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
	return sess, true
}

func (a *DemoAuth) sign(sess Session) (string, error) {
	payload, err := json.Marshal(sess)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, a.Secret)
	mac.Write(payload)
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return base64.RawURLEncoding.EncodeToString(payload) + "." + sig, nil
}

func (a *DemoAuth) RequireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := bearerOrCookie(r)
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
		r.Header.Set("X-Uniflot-Role", sess.Role)
		next(w, r)
	}
}

func (a *DemoAuth) RequireClientKey(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := extractClientKey(r)
		info, ok := a.LookupKey(key)
		if !ok {
			http.Error(w, `{"error":"clé cliente invalide"}`, http.StatusUnauthorized)
			return
		}
		ctx := ContextWithClientKey(r.Context(), &info)
		next(w, r.WithContext(ctx))
	}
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
	return ""
}
