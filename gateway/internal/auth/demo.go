package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

type Session struct {
	User string `json:"user"`
	Role string `json:"role"`
	Exp  int64  `json:"exp"`
}

type DemoAuth struct {
	AdminUser     string
	AdminPassword string
	ClientAPIKey  string
	Secret        []byte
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
		auth := r.Header.Get("Authorization")
		if auth == "Bearer "+a.ClientAPIKey {
			next(w, r)
			return
		}
		if key := r.Header.Get("X-API-Key"); key == a.ClientAPIKey {
			next(w, r)
			return
		}
		http.Error(w, `{"error":"clé cliente invalide"}`, http.StatusUnauthorized)
	}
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
