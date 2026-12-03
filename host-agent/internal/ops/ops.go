package ops

import (
	"sync"
	"time"

	"github.com/google/uuid"
)

type Phase string

const (
	PhaseAccepted  Phase = "accepted"
	PhaseRunning   Phase = "running"
	PhaseSucceeded Phase = "succeeded"
	PhaseFailed    Phase = "failed"
)

type Operation struct {
	ID        string    `json:"id"`
	Service   string    `json:"service"`
	Action    string    `json:"action"`
	Phase     Phase     `json:"phase"`
	Detail    string    `json:"detail,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Registry struct {
	mu   sync.RWMutex
	byID map[string]*Operation
}

func NewRegistry() *Registry {
	return &Registry{byID: map[string]*Operation{}}
}

func (r *Registry) Create(service, action string) *Operation {
	now := time.Now().UTC()
	op := &Operation{
		ID:        uuid.NewString(),
		Service:   service,
		Action:    action,
		Phase:     PhaseAccepted,
		CreatedAt: now,
		UpdatedAt: now,
	}
	r.mu.Lock()
	r.byID[op.ID] = op
	r.mu.Unlock()
	return op
}

func (r *Registry) Update(id string, phase Phase, detail string) (*Operation, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	op, ok := r.byID[id]
	if !ok {
		return nil, false
	}
	op.Phase = phase
	op.Detail = detail
	op.UpdatedAt = time.Now().UTC()
	cp := *op
	return &cp, true
}

func (r *Registry) Get(id string) (Operation, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	op, ok := r.byID[id]
	if !ok {
		return Operation{}, false
	}
	return *op, true
}
