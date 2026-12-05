package router

import (
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	StickyNew      = "new"
	StickyHit      = "hit"
	StickyMiss     = "miss"
	StickyDisabled = "disabled"
)

// StickyBinding pins a conversation session to a service for KV-cache reuse.
type StickyBinding struct {
	ServiceID string
	Model     string
	ExpiresAt time.Time
}

// StickyOutcome is returned to clients via X-Uniflot-Sticky / X-Uniflot-Session.
type StickyOutcome struct {
	SessionID         string
	Status            string // new | hit | miss | disabled
	ServiceID         string
	PreviousServiceID string
}

// StickyStore keeps in-process session→node affinity (single gateway V1).
type StickyStore struct {
	mu      sync.Mutex
	byKey   map[string]StickyBinding
	enabled bool
	ttl     time.Duration
}

func NewStickyStore(enabled bool, ttl time.Duration) *StickyStore {
	if ttl <= 0 {
		ttl = 30 * time.Minute
	}
	return &StickyStore{
		byKey:   map[string]StickyBinding{},
		enabled: enabled,
		ttl:     ttl,
	}
}

func (s *StickyStore) Configure(enabled bool, ttl time.Duration) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.enabled = enabled
	if ttl > 0 {
		s.ttl = ttl
	}
}

func (s *StickyStore) Enabled() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enabled
}

func NormalizeSessionID(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return uuid.NewString()
	}
	if len(raw) > 128 {
		return raw[:128]
	}
	return raw
}

func stickyMapKey(sessionID, publicModel string) string {
	return strings.ToLower(strings.TrimSpace(sessionID)) + "|" + normalizeModel(publicModel)
}

func (s *StickyStore) Lookup(sessionID, publicModel string) (StickyBinding, bool) {
	if s == nil || sessionID == "" {
		return StickyBinding{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.enabled {
		return StickyBinding{}, false
	}
	key := stickyMapKey(sessionID, publicModel)
	b, ok := s.byKey[key]
	if !ok {
		return StickyBinding{}, false
	}
	if time.Now().After(b.ExpiresAt) {
		delete(s.byKey, key)
		return StickyBinding{}, false
	}
	return b, true
}

func (s *StickyStore) Bind(sessionID, publicModel, serviceID string) {
	if s == nil || sessionID == "" || serviceID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.enabled {
		return
	}
	s.byKey[stickyMapKey(sessionID, publicModel)] = StickyBinding{
		ServiceID: serviceID,
		Model:     publicModel,
		ExpiresAt: time.Now().Add(s.ttl),
	}
}

func (s *StickyStore) Clear(sessionID, publicModel string) {
	if s == nil || sessionID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.byKey, stickyMapKey(sessionID, publicModel))
}

func (s *StickyStore) Len() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, b := range s.byKey {
		if now.After(b.ExpiresAt) {
			delete(s.byKey, k)
		}
	}
	return len(s.byKey)
}

// CountByService returns live sticky session counts keyed by service ID (lot 22).
func (s *StickyStore) CountByService() map[string]int {
	out := map[string]int{}
	if s == nil {
		return out
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for k, b := range s.byKey {
		if now.After(b.ExpiresAt) {
			delete(s.byKey, k)
			continue
		}
		if b.ServiceID == "" {
			continue
		}
		out[b.ServiceID]++
	}
	return out
}
