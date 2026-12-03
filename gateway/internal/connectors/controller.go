package connectors

import (
	"context"
	"errors"
)

var ErrNotConfigured = errors.New("pilotage distant non configuré")

type Capabilities struct {
	Start   bool `json:"start"`
	Stop    bool `json:"stop"`
	Restart bool `json:"restart"`
	Status  bool `json:"status"`
}

type Controller interface {
	Capabilities(ctx context.Context, serviceID string) Capabilities
	Start(ctx context.Context, serviceID string) error
	Stop(ctx context.Context, serviceID string) error
	Restart(ctx context.Context, serviceID string) error
	Status(ctx context.Context, serviceID string) (string, error)
}

// StubController refuses remote control — lot 1 default.
type StubController struct{}

func (StubController) Capabilities(context.Context, string) Capabilities {
	return Capabilities{}
}

func (StubController) Start(context.Context, string) error {
	return ErrNotConfigured
}

func (StubController) Stop(context.Context, string) error {
	return ErrNotConfigured
}

func (StubController) Restart(context.Context, string) error {
	return ErrNotConfigured
}

func (StubController) Status(context.Context, string) (string, error) {
	return "", ErrNotConfigured
}

// SimulatorController accepts lifecycle commands without touching a real host (tests).
type SimulatorController struct {
	states map[string]string
}

func NewSimulator() *SimulatorController {
	return &SimulatorController{states: map[string]string{}}
}

func (s *SimulatorController) Capabilities(context.Context, string) Capabilities {
	return Capabilities{Start: true, Stop: true, Restart: true, Status: true}
}

func (s *SimulatorController) Start(_ context.Context, serviceID string) error {
	s.states[serviceID] = "running"
	return nil
}

func (s *SimulatorController) Stop(_ context.Context, serviceID string) error {
	s.states[serviceID] = "stopped"
	return nil
}

func (s *SimulatorController) Restart(_ context.Context, serviceID string) error {
	s.states[serviceID] = "running"
	return nil
}

func (s *SimulatorController) Status(_ context.Context, serviceID string) (string, error) {
	if st, ok := s.states[serviceID]; ok {
		return st, nil
	}
	return "unknown", nil
}
