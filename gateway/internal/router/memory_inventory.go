package router

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

var ErrNotFound = errors.New("not found")

// MemoryInventory is an in-process inventory for unit/integration tests without PostgreSQL.
type MemoryInventory struct {
	mu        sync.RWMutex
	services  map[string]store.Service
	models    []store.ModelReplica
	settings  store.FleetSettings
	overrides []store.ModelRoutingOverride
	groups    map[string]store.CapacityGroup
}

func NewMemoryInventory(services []store.Service, models []store.ModelReplica) *MemoryInventory {
	m := &MemoryInventory{
		services: map[string]store.Service{},
		models:   append([]store.ModelReplica{}, models...),
		settings: store.FleetSettings{
			ID:                  "default",
			RoutingPolicy:       store.PolicyMinLoad,
			InventoryTTLSeconds: store.DefaultInventoryTTLSeconds,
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
