package auth

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

// Bearer protects routes with a strong shared token. No free-form command surface.
func Bearer(token string, next http.Handler) http.Handler {
	want := []byte(token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("Authorization")
		if strings.HasPrefix(got, "Bearer ") {
			got = strings.TrimPrefix(got, "Bearer ")
		} else {
			got = r.Header.Get("X-Uniflot-Agent-Token")
		}
		if subtle.ConstantTimeCompare([]byte(got), want) != 1 {
			http.Error(w, `{"error":"non autorisé"}`, http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
