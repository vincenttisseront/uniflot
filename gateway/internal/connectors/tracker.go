package connectors

import (
	"sync"
	"time"

	"github.com/google/uuid"
)

// OpTracker holds gateway-side remote-control operations, including drain phases
// that happen before the host agent is called.
type OpTracker struct {
	mu  sync.Mutex
	ops map[string]*RemoteOperation
}

func NewOpTracker() *OpTracker {
	return &OpTracker{ops: map[string]*RemoteOperation{}}
}

func (t *OpTracker) Begin(serviceID, action string) RemoteOperation {
	now := time.Now().UTC()
	op := &RemoteOperation{
		ID:        uuid.NewString(),
		ServiceID: serviceID,
		Action:    action,
		Phase:     PhaseAccepted,
		Detail:    "commande acceptée",
		CreatedAt: now,
		UpdatedAt: now,
	}
	t.mu.Lock()
	t.ops[op.ID] = op
	t.mu.Unlock()
	return *op
}

func (t *OpTracker) Update(id string, phase Phase, detail string) (RemoteOperation, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	op, ok := t.ops[id]
	if !ok {
		return RemoteOperation{}, false
	}
	op.Phase = phase
	if detail != "" {
		op.Detail = detail
	}
	op.UpdatedAt = time.Now().UTC()
	return *op, true
}

func (t *OpTracker) SetAgentOp(id, agentOpID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if op, ok := t.ops[id]; ok {
		op.AgentOpID = agentOpID
		op.UpdatedAt = time.Now().UTC()
	}
}

func (t *OpTracker) Get(id string) (RemoteOperation, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	op, ok := t.ops[id]
	if !ok {
		return RemoteOperation{}, false
	}
	return *op, true
}
