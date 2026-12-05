package auth

import (
	"net/http"
	"strconv"

	"github.com/vincenttisseront/uniflot/gateway/internal/quota"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

type RefusalRecorder func(kind, reason string, info *ClientKeyInfo, status int)

// RequireClientKeyQuota authenticates the client key then enforces per-key RPM before upstream.
func (a *Auth) RequireClientKeyQuota(limiter *quota.Limiter, record RefusalRecorder, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := extractClientKey(r)
		info, ok := a.LookupKey(key)
		if !ok {
			http.Error(w, `{"error":"clé cliente invalide"}`, http.StatusUnauthorized)
			return
		}
		if info.Status == store.KeyRevoked {
			if record != nil {
				record("revoked_key", "clé révoquée", &info, http.StatusUnauthorized)
			}
			http.Error(w, `{"error":"clé révoquée","kind":"revoked_key"}`, http.StatusUnauthorized)
			return
		}
		if info.Status == store.KeySuspended {
			if record != nil {
				record("suspended_key", "clé suspendue", &info, http.StatusForbidden)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"clé suspendue","kind":"suspended_key"}`))
			return
		}
		if denied := EvaluateKeyRestrictions(r, &info, a.now()); denied != nil {
			if record != nil {
				record(denied.Kind, denied.Err, &info, denied.Status)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(denied.Status)
			_, _ = w.Write([]byte(`{"error":"` + denied.Err + `","kind":"` + denied.Kind + `"}`))
			return
		}
		if limiter != nil {
			allowed, retry := limiter.Allow(info.ID, info.RPMLimit)
			if !allowed {
				if record != nil {
					record("client_quota", "quota application dépassé", &info, http.StatusTooManyRequests)
				}
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Retry-After", strconv.Itoa(retry))
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"error":"quota application dépassé","kind":"client_quota"}`))
				return
			}
		}
		ctx := ContextWithClientKey(r.Context(), &info)
		next(w, r.WithContext(ctx))
	}
}
