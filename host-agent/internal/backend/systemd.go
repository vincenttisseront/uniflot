package backend

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// Systemd controls a single unit via systemctl --user or systemctl (host-local).
// The unit name is fixed in agent config; callers cannot pass arbitrary units.
type Systemd struct {
	Unit string
}

func NewSystemd(unit string) *Systemd {
	return &Systemd{Unit: unit}
}

func (s *Systemd) Status(ctx context.Context) (State, string, error) {
	out, err := run(ctx, "systemctl", "is-active", s.Unit)
	active := strings.TrimSpace(out)
	if err != nil {
		// systemctl returns non-zero for inactive/failed
		switch active {
		case "inactive", "failed", "dead":
			return StateStopped, active, nil
		case "":
			return StateUnknown, err.Error(), nil
		default:
			return StateUnknown, active, nil
		}
	}
	if active == "active" {
		return StateRunning, active, nil
	}
	return StateUnknown, active, nil
}

func (s *Systemd) Start(ctx context.Context) error {
	_, err := run(ctx, "systemctl", "start", s.Unit)
	return err
}

func (s *Systemd) Stop(ctx context.Context) error {
	_, err := run(ctx, "systemctl", "stop", s.Unit)
	return err
}

func (s *Systemd) Restart(ctx context.Context) error {
	_, err := run(ctx, "systemctl", "restart", s.Unit)
	return err
}

func run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	b, err := cmd.CombinedOutput()
	out := string(b)
	if err != nil {
		return out, fmt.Errorf("%s %v: %w (%s)", name, args, err, strings.TrimSpace(out))
	}
	return out, nil
}
