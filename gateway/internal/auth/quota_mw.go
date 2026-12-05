package auth

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/quota"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

// RefusalRecorder records a typed client refusal. r may be used for correlation headers (lot 18).
type RefusalRecorder func(r *http.Request, kind, reason string, info *ClientKeyInfo, status int)

// SoftQuotaPolicy replaces hard RPM 429s with a bounded wait (lot 14).
type SoftQuotaPolicy struct {
	Enabled bool
	MaxWait time.Duration
}

// SoftQuotaSource supplies the live soft-quota policy (admin can toggle at runtime).
type SoftQuotaSource func() SoftQuotaPolicy

// SoftQuotaNotifier is called when soft RPM waits or exhausts (lot 17 webhook quota_soft).
type SoftQuotaNotifier func(info ClientKeyInfo, phase string, waited bool)

// RequireClientKeyQuota authenticates the client key then enforces per-key RPM before upstream.
func (a *Auth) RequireClientKeyQuota(limiter *quota.Limiter, record RefusalRecorder, next http.HandlerFunc) http.HandlerFunc {
	return a.RequireClientKeyQuotaSoft(limiter, nil, record, next)
}

// RequireClientKeyQuotaSoft is RequireClientKeyQuota with optional soft RPM waits.
func (a *Auth) RequireClientKeyQuotaSoft(limiter *quota.Limiter, soft SoftQuotaSource, record RefusalRecorder, next http.HandlerFunc) http.HandlerFunc {
	return a.RequireClientKeyQuotaSoftNotify(limiter, soft, record, nil, next)
}

// RequireClientKeyQuotaSoftNotify adds optional soft-quota webhook notifications.
func (a *Auth) RequireClientKeyQuotaSoftNotify(limiter *quota.Limiter, soft SoftQuotaSource, record RefusalRecorder, notify SoftQuotaNotifier, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := extractClientKey(r)
		info, ok := a.ResolveClientCredential(key)
		if !ok {
			http.Error(w, `{"error":"clé cliente invalide"}`, http.StatusUnauthorized)
			return
		}
		if info.Status == store.KeyRevoked {
			if record != nil {
				record(r, "revoked_key", "clé révoquée", &info, http.StatusUnauthorized)
			}
			http.Error(w, `{"error":"clé révoquée","kind":"revoked_key"}`, http.StatusUnauthorized)
			return
		}
		if info.Status == store.KeySuspended {
			if record != nil {
				record(r, "suspended_key", "clé suspendue", &info, http.StatusForbidden)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"clé suspendue","kind":"suspended_key"}`))
			return
		}
		if denied := EvaluateKeyRestrictions(r, &info, a.now()); denied != nil {
			if record != nil {
				record(r, denied.Kind, denied.Err, &info, denied.Status)
			}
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
		if limiter != nil {
			policy := SoftQuotaPolicy{}
			if soft != nil {
				policy = soft()
			}
			if policy.Enabled && policy.MaxWait > 0 {
				allowed, waited, retry := limiter.SoftAllow(r.Context(), info.ID, info.RPMLimit, policy.MaxWait)
				if waited {
					w.Header().Set("X-Uniflot-Quota", "soft_wait")
					if notify != nil {
						notify(info, "soft_wait", true)
					}
				}
				if !allowed {
					if record != nil {
						record(r, "client_quota", "quota application dépassé", &info, http.StatusTooManyRequests)
					}
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("Retry-After", strconv.Itoa(retry))
					w.Header().Set("X-Uniflot-Quota", "soft_exhausted")
					if notify != nil {
						notify(info, "soft_exhausted", waited)
					}
					w.WriteHeader(http.StatusTooManyRequests)
					_, _ = w.Write([]byte(`{"error":"quota application dépassé","kind":"client_quota"}`))
					return
				}
			} else {
				allowed, retry := limiter.Allow(info.ID, info.RPMLimit)
				if !allowed {
					if record != nil {
						record(r, "client_quota", "quota application dépassé", &info, http.StatusTooManyRequests)
					}
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("Retry-After", strconv.Itoa(retry))
					w.WriteHeader(http.StatusTooManyRequests)
					_, _ = w.Write([]byte(`{"error":"quota application dépassé","kind":"client_quota"}`))
					return
				}
			}
		}
		ctx := ContextWithClientKey(r.Context(), &info)
		next(w, r.WithContext(ctx))
	}
}

// SoftQuotaHolder is a mutex-guarded SoftQuotaPolicy for runtime updates.
type SoftQuotaHolder struct {
	mu sync.RWMutex
	p  SoftQuotaPolicy
}

func (h *SoftQuotaHolder) Get() SoftQuotaPolicy {
	if h == nil {
		return SoftQuotaPolicy{}
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.p
}

func (h *SoftQuotaHolder) Set(p SoftQuotaPolicy) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.p = p
	h.mu.Unlock()
}
