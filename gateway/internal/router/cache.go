package router

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"sync"
	"time"
)

const (
	CacheHit      = "hit"
	CacheMiss     = "miss"
	CacheBypass   = "bypass"
	CacheDisabled = "disabled"
)

// CachePolicy configures the semantic response cache (lot 14 #7).
type CachePolicy struct {
	Enabled    bool
	TTLSeconds int
	MaxEntries int
}

func normalizeCachePolicy(p CachePolicy) CachePolicy {
	if p.TTLSeconds <= 0 {
		p.TTLSeconds = 300
	}
	if p.MaxEntries <= 0 {
		p.MaxEntries = 1024
	}
	return p
}

// CachedResponse stores a non-streaming inference body for TTL reuse.
type CachedResponse struct {
	StatusCode  int
	ContentType string
	Body        []byte
	ExpiresAt   time.Time
}

type cacheEntry struct {
	resp CachedResponse
}

// ResponseCache is an in-process TTL map keyed by hash(model + prompt) (V1 single instance).
type ResponseCache struct {
	mu      sync.Mutex
	byKey   map[string]cacheEntry
	order   []string // approximate FIFO for eviction
	policy  CachePolicy
}

func NewResponseCache(policy CachePolicy) *ResponseCache {
	return &ResponseCache{
		byKey:  map[string]cacheEntry{},
		policy: normalizeCachePolicy(policy),
	}
}

func (c *ResponseCache) Configure(policy CachePolicy) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.policy = normalizeCachePolicy(policy)
	if !c.policy.Enabled {
		c.byKey = map[string]cacheEntry{}
		c.order = nil
	}
}

func (c *ResponseCache) Policy() CachePolicy {
	if c == nil {
		return CachePolicy{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.policy
}

func (c *ResponseCache) Len() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.purgeExpiredLocked(time.Now())
	return len(c.byKey)
}

// PromptCacheKey hashes model + canonical prompt payload (stream/options ignored).
func PromptCacheKey(model string, body []byte) string {
	model = strings.TrimSpace(strings.ToLower(model))
	canonical := canonicalizePromptBody(body)
	sum := sha256.Sum256([]byte(model + "\n" + canonical))
	return hex.EncodeToString(sum[:])
}

func canonicalizePromptBody(body []byte) string {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return strings.TrimSpace(string(body))
	}
	// Prefer chat messages, then generate prompt, then embed input.
	if msgs, ok := raw["messages"]; ok {
		return "messages:" + string(msgs)
	}
	if prompt, ok := raw["prompt"]; ok {
		return "prompt:" + string(prompt)
	}
	if input, ok := raw["input"]; ok {
		return "input:" + string(input)
	}
	// Fallback: stable stringify without volatile keys.
	delete(raw, "stream")
	delete(raw, "options")
	delete(raw, "keep_alive")
	b, err := json.Marshal(raw)
	if err != nil {
		return strings.TrimSpace(string(body))
	}
	return string(b)
}

// BodyRequestsStream reports whether the JSON body asks for streaming.
func BodyRequestsStream(body []byte) bool {
	var meta struct {
		Stream bool `json:"stream"`
	}
	_ = json.Unmarshal(body, &meta)
	return meta.Stream
}

func (c *ResponseCache) Get(key string) (CachedResponse, bool) {
	if c == nil || key == "" {
		return CachedResponse{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.policy.Enabled {
		return CachedResponse{}, false
	}
	now := time.Now()
	c.purgeExpiredLocked(now)
	e, ok := c.byKey[key]
	if !ok {
		return CachedResponse{}, false
	}
	if now.After(e.resp.ExpiresAt) {
		delete(c.byKey, key)
		return CachedResponse{}, false
	}
	out := e.resp
	out.Body = append([]byte(nil), e.resp.Body...)
	return out, true
}

func (c *ResponseCache) Put(key string, resp CachedResponse) {
	if c == nil || key == "" || len(resp.Body) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.policy.Enabled {
		return
	}
	now := time.Now()
	c.purgeExpiredLocked(now)
	ttl := time.Duration(c.policy.TTLSeconds) * time.Second
	resp.ExpiresAt = now.Add(ttl)
	resp.Body = append([]byte(nil), resp.Body...)
	if _, exists := c.byKey[key]; !exists {
		c.order = append(c.order, key)
	}
	c.byKey[key] = cacheEntry{resp: resp}
	for len(c.byKey) > c.policy.MaxEntries && len(c.order) > 0 {
		old := c.order[0]
		c.order = c.order[1:]
		delete(c.byKey, old)
	}
}

func (c *ResponseCache) purgeExpiredLocked(now time.Time) {
	for k, e := range c.byKey {
		if now.After(e.resp.ExpiresAt) {
			delete(c.byKey, k)
		}
	}
	if len(c.byKey) == 0 {
		c.order = nil
		return
	}
	kept := c.order[:0]
	for _, k := range c.order {
		if _, ok := c.byKey[k]; ok {
			kept = append(kept, k)
		}
	}
	c.order = kept
}
