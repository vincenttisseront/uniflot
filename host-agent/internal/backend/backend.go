package backend

import (
	"context"
	"fmt"

	"github.com/vincenttisseront/uniflot/host-agent/internal/config"
)

type State string

const (
	StateRunning State = "running"
	StateStopped State = "stopped"
	StateUnknown State = "unknown"
)

// Controller runs local lifecycle actions for one declared service.
type Controller interface {
	Status(ctx context.Context) (State, string, error)
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
	Restart(ctx context.Context) error
}

func New(spec config.ServiceSpec) (Controller, error) {
	switch spec.Backend {
	case "systemd":
		return NewSystemd(spec.Unit), nil
	case "process":
		return NewProcess(spec), nil
	case "script":
		return NewScript(spec), nil
	default:
		return nil, fmt.Errorf("backend %q non supporté", spec.Backend)
	}
}
