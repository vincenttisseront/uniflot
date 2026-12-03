package connectors

import (
	"context"
	"errors"
	"sync"
	"time"
)

var ErrNotConfigured = errors.New("pilotage distant non configuré")
var ErrDrainTimeout = errors.New("délai de drainage dépassé — arrêt non forcé")
var ErrUnknownService = errors.New("service inconnu du connecteur")

type Capabilities struct {
	Start   bool `json:"start"`
	Stop    bool `json:"stop"`
	Restart bool `json:"restart"`
	Status  bool `json:"status"`
}

// Phase distinguishes accepted command ≠ restarted ≠ ready for traffic.
type Phase string

const (
	PhaseAccepted        Phase = "accepted"
	PhaseDraining        Phase = "draining"
	PhaseCommandAccepted Phase = "command_accepted"
	PhaseCompleted       Phase = "completed" // host reports start/stop/restart done
	PhaseFailed          Phase = "failed"
	PhaseTimedOut        Phase = "timed_out"
)

type RemoteOperation struct {
	ID        string    `json:"id"`
	ServiceID string    `json:"service_id"`
	Action    string    `json:"action"`
	Phase     Phase     `json:"phase"`
	Detail    string    `json:"detail,omitempty"`
	AgentOpID string    `json:"agent_operation_id,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Controller is the ServiceController contract used by the admin API.
type Controller interface {
	Capabilities(ctx context.Context, serviceID string) Capabilities
	// Start/Stop/Restart return a gateway-side operation id when accepted.
	Start(ctx context.Context, serviceID string) (opID string, err error)
	Stop(ctx context.Context, serviceID string) (opID string, err error)
	Restart(ctx context.Context, serviceID string) (opID string, err error)
	Status(ctx context.Context, serviceID string) (string, error)
	GetOperation(ctx context.Context, opID string) (RemoteOperation, error)
}

// StubController refuses remote control — default when no host agent is configured.
type StubController struct{}

func (StubController) Capabilities(context.Context, string) Capabilities {
	return Capabilities{}
}

func (StubController) Start(context.Context, string) (string, error) {
	return "", ErrNotConfigured
}

func (StubController) Stop(context.Context, string) (string, error) {
	return "", ErrNotConfigured
}

func (StubController) Restart(context.Context, string) (string, error) {
	return "", ErrNotConfigured
}

func (StubController) Status(context.Context, string) (string, error) {
	return "", ErrNotConfigured
}

func (StubController) GetOperation(context.Context, string) (RemoteOperation, error) {
	return RemoteOperation{}, ErrNotConfigured
}

// SimulatorController accepts lifecycle commands without touching a real host (tests).
type SimulatorController struct {
	mu     sync.Mutex
	states map[string]string
	ops    map[string]*RemoteOperation
}

func NewSimulator() *SimulatorController {
	return &SimulatorController{
		states: map[string]string{},
		ops:    map[string]*RemoteOperation{},
	}
}

func (s *SimulatorController) Capabilities(context.Context, string) Capabilities {
	return Capabilities{Start: true, Stop: true, Restart: true, Status: true}
}

func (s *SimulatorController) Start(_ context.Context, serviceID string) (string, error) {
	return s.finish(serviceID, "start", "running"), nil
}

func (s *SimulatorController) Stop(_ context.Context, serviceID string) (string, error) {
	return s.finish(serviceID, "stop", "stopped"), nil
}

func (s *SimulatorController) Restart(_ context.Context, serviceID string) (string, error) {
	return s.finish(serviceID, "restart", "running"), nil
}

func (s *SimulatorController) Status(_ context.Context, serviceID string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st, ok := s.states[serviceID]; ok {
		return st, nil
	}
	return "unknown", nil
}

func (s *SimulatorController) GetOperation(_ context.Context, opID string) (RemoteOperation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	op, ok := s.ops[opID]
	if !ok {
		return RemoteOperation{}, ErrUnknownService
	}
	return *op, nil
}

func (s *SimulatorController) finish(serviceID, action, state string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	id := "sim-" + action + "-" + serviceID + "-" + now.Format("150405.000")
	s.states[serviceID] = state
	s.ops[id] = &RemoteOperation{
		ID:        id,
		ServiceID: serviceID,
		Action:    action,
		Phase:     PhaseCompleted,
		Detail:    "simulateur: " + state,
		CreatedAt: now,
		UpdatedAt: now,
	}
	return id
}
