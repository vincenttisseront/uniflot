package router

import (
	"context"
	"errors"
	"sync"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

var ErrNotFound = errors.New("not found")

// MemoryInventory is an in-process inventory for unit/integration tests without PostgreSQL.
type MemoryInventory struct {
	mu       sync.RWMutex
	services map[string]store.Service
	models   []store.ModelReplica
}

func NewMemoryInventory(services []store.Service, models []store.ModelReplica) *MemoryInventory {
	m := &MemoryInventory{
		services: map[string]store.Service{},
		models:   append([]store.ModelReplica{}, models...),
	}
	for _, s := range services {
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
