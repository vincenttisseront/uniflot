package router

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

var ErrNotFound = errors.New("not found")

// MemoryInventory is an in-process inventory for unit/integration tests without PostgreSQL.
type MemoryInventory struct {
	mu             sync.RWMutex
	services       map[string]store.Service
	models         []store.ModelReplica
	hosts          map[string]store.Host
	settings       store.FleetSettings
	overrides      []store.ModelRoutingOverride
	groups         map[string]store.CapacityGroup
	shadow         map[string]*memoryShadow
	canary         map[string]*memoryCanary
	shadowOutcomes     []store.ShadowOutcome
	canaryOutcomes     []store.CanaryOutcome
	canaryPerfOutcomes []store.CanaryPerfOutcome
}

func NewMemoryInventory(services []store.Service, models []store.ModelReplica) *MemoryInventory {
	m := &MemoryInventory{
		services: map[string]store.Service{},
		models:   append([]store.ModelReplica{}, models...),
		hosts:    map[string]store.Host{},
		settings: store.FleetSettings{
			ID:                     "default",
			RoutingPolicy:          store.PolicyMinLoad,
			InventoryTTLSeconds:    store.DefaultInventoryTTLSeconds,
			StickyEnabled:          true,
			StickyTTLSeconds:       1800,
			StreamCoalesceMs:       25,
			StreamCoalesceMaxBytes: 4096,
			StreamWriteTimeoutMs:   5000,
			EmbedBatchMax:          32,
			EmbedBatchConcurrency:  4,
		},
		groups: map[string]store.CapacityGroup{},
	}
	for _, s := range services {
		if s.Weight <= 0 {
			s.Weight = 1
		}
		if s.Priority == 0 {
			s.Priority = 100
		}
		m.services[s.ID] = s
	}
	return m
}

func (m *MemoryInventory) ListServices(context.Context) ([]store.Service, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]store.Service, 0, len(m.services))
	for _, s := range m.services {
		out = append(out, s)
	}
	return out, nil
}

func (m *MemoryInventory) ListModels(context.Context) ([]store.ModelReplica, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]store.ModelReplica{}, m.models...), nil
}

func (m *MemoryInventory) GetService(_ context.Context, id string) (store.Service, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.services[id]
	if !ok {
		return store.Service{}, ErrNotFound
	}
	return s, nil
}

func (m *MemoryInventory) SetHealth(id string, health store.HealthStatus) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.services[id]
	s.Health = health
	m.services[id] = s
}

func (m *MemoryInventory) SetService(svc store.Service) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.services[svc.ID] = svc
}

func (m *MemoryInventory) SetModels(models []store.ModelReplica) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.models = append([]store.ModelReplica{}, models...)
}

func (m *MemoryInventory) ReplaceModelsForService(serviceID string, models []store.ModelReplica) {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.models[:0]
	for _, mod := range m.models {
		if mod.ServiceID != serviceID {
			kept = append(kept, mod)
		}
	}
	m.models = append(kept, models...)
}

func (m *MemoryInventory) GetFleetSettings(context.Context) (store.FleetSettings, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.settings, nil
}

func (m *MemoryInventory) SetRoutingPolicy(p store.RoutingPolicy) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.settings.RoutingPolicy = p
}

func (m *MemoryInventory) SetSticky(enabled bool, ttlSeconds int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.settings.StickyEnabled = enabled
	if ttlSeconds > 0 {
		m.settings.StickyTTLSeconds = ttlSeconds
	}
}

func (m *MemoryInventory) ListHosts(context.Context) ([]store.Host, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]store.Host, 0, len(m.hosts))
	for _, h := range m.hosts {
		out = append(out, h)
	}
	return out, nil
}

func (m *MemoryInventory) SetHost(h store.Host) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hosts[h.ID] = h
}

func (m *MemoryInventory) SetQueue(waitMs, max int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.settings.QueueWaitMs = waitMs
	m.settings.QueueMax = max
}

func (m *MemoryInventory) ListModelOverrides(context.Context) ([]store.ModelRoutingOverride, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]store.ModelRoutingOverride{}, m.overrides...), nil
}

func (m *MemoryInventory) SetModelOverride(public string, policy store.RoutingPolicy) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, o := range m.overrides {
		if o.PublicName == public {
			m.overrides[i].RoutingPolicy = policy
			m.overrides[i].UpdatedAt = time.Now().UTC()
			return
		}
	}
	m.overrides = append(m.overrides, store.ModelRoutingOverride{
		PublicName: public, RoutingPolicy: policy, UpdatedAt: time.Now().UTC(),
	})
}

func (m *MemoryInventory) ListCapacityGroups(context.Context) ([]store.CapacityGroup, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]store.CapacityGroup, 0, len(m.groups))
	for _, g := range m.groups {
		out = append(out, g)
	}
	return out, nil
}

func (m *MemoryInventory) GetCapacityGroup(_ context.Context, id string) (store.CapacityGroup, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	g, ok := m.groups[id]
	if !ok {
		return store.CapacityGroup{}, ErrNotFound
	}
	return g, nil
}

func (m *MemoryInventory) SetCapacityGroup(g store.CapacityGroup) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.groups[g.ID] = g
}

// --- Lot 7: in-memory shadow / canary for unit tests ---

type memoryShadow struct {
	route    store.ShadowRoute
	outcomes []store.ShadowOutcome
}

type memoryCanary struct {
	route    store.CanaryRoute
	outcomes []store.CanaryOutcome
}

func (m *MemoryInventory) SetShadowRoute(r store.ShadowRoute) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.shadow == nil {
		m.shadow = map[string]*memoryShadow{}
	}
	cp := r
	m.shadow[strings.ToLower(r.PublicModel)] = &memoryShadow{route: cp}
}

func (m *MemoryInventory) SetCanaryRoute(r store.CanaryRoute) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.canary == nil {
		m.canary = map[string]*memoryCanary{}
	}
	cp := r
	m.canary[strings.ToLower(r.PublicModel)] = &memoryCanary{route: cp}
}

func (m *MemoryInventory) GetShadowRoute(_ context.Context, publicModel string) (store.ShadowRoute, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.shadow == nil {
		return store.ShadowRoute{}, false, nil
	}
	key := strings.ToLower(strings.TrimSpace(publicModel))
	if s, ok := m.shadow[key]; ok {
		return s.route, true, nil
	}
	if i := strings.IndexByte(key, ':'); i >= 0 {
		if s, ok := m.shadow[key[:i]]; ok {
			return s.route, true, nil
		}
	}
	return store.ShadowRoute{}, false, nil
}

func (m *MemoryInventory) GetCanaryRoute(_ context.Context, publicModel string) (store.CanaryRoute, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.canary == nil {
		return store.CanaryRoute{}, false, nil
	}
	key := strings.ToLower(strings.TrimSpace(publicModel))
	if c, ok := m.canary[key]; ok {
		return c.route, true, nil
	}
	if i := strings.IndexByte(key, ':'); i >= 0 {
		if c, ok := m.canary[key[:i]]; ok {
			return c.route, true, nil
		}
	}
	return store.CanaryRoute{}, false, nil
}

func (m *MemoryInventory) AddShadowOutcome(_ context.Context, o store.ShadowOutcome) (store.ShadowOutcome, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if o.ID == "" {
		o.ID = fmt.Sprintf("sh-%d", len(m.shadowOutcomes)+1)
	}
	o.CreatedAt = time.Now().UTC()
	m.shadowOutcomes = append(m.shadowOutcomes, o)
	key := strings.ToLower(o.PublicModel)
	if m.shadow != nil {
		if s, ok := m.shadow[key]; ok {
			s.outcomes = append(s.outcomes, o)
		}
	}
	return o, nil
}

func (m *MemoryInventory) AddCanaryOutcome(_ context.Context, o store.CanaryOutcome) (store.CanaryOutcome, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if o.ID == "" {
		o.ID = fmt.Sprintf("cy-%d", len(m.canaryOutcomes)+1)
	}
	o.CreatedAt = time.Now().UTC()
	m.canaryOutcomes = append(m.canaryOutcomes, o)
	return o, nil
}

func (m *MemoryInventory) ShadowOutcomes() []store.ShadowOutcome {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]store.ShadowOutcome{}, m.shadowOutcomes...)
}

func (m *MemoryInventory) CanaryOutcomes() []store.CanaryOutcome {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]store.CanaryOutcome{}, m.canaryOutcomes...)
}

func (m *MemoryInventory) AddCanaryPerfOutcome(_ context.Context, o store.CanaryPerfOutcome) (store.CanaryPerfOutcome, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if o.ID == "" {
		o.ID = fmt.Sprintf("cp-%d", len(m.canaryPerfOutcomes)+1)
	}
	o.CreatedAt = time.Now().UTC()
	o.GapMs = o.CanaryLatencyMs - o.BaselineLatencyMs
	m.canaryPerfOutcomes = append(m.canaryPerfOutcomes, o)
	return o, nil
}

func (m *MemoryInventory) CanaryPerfOutcomes() []store.CanaryPerfOutcome {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]store.CanaryPerfOutcome{}, m.canaryPerfOutcomes...)
}
