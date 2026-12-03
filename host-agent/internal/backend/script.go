package backend

import (
	"context"
	"fmt"
	"os/exec"
	"strings"

	"github.com/vincenttisseront/uniflot/host-agent/internal/config"
)

// Script runs pre-declared start/stop/status scripts from agent config only.
type Script struct {
	spec config.ServiceSpec
}

func NewScript(spec config.ServiceSpec) *Script {
	return &Script{spec: spec}
}

func (s *Script) Status(ctx context.Context) (State, string, error) {
	if s.spec.StatusScript == "" {
		return StateUnknown, "pas de status_script", nil
	}
	out, err := exec.CommandContext(ctx, s.spec.StatusScript).CombinedOutput()
	msg := strings.TrimSpace(string(out))
	if err != nil {
		return StateStopped, msg, nil
	}
	low := strings.ToLower(msg)
	if strings.Contains(low, "running") || strings.Contains(low, "active") || msg == "0" {
		return StateRunning, msg, nil
	}
	if msg == "" {
		return StateRunning, "ok", nil
	}
	return StateRunning, msg, nil
}

func (s *Script) Start(ctx context.Context) error {
	return runScript(ctx, s.spec.StartScript)
}

func (s *Script) Stop(ctx context.Context) error {
	return runScript(ctx, s.spec.StopScript)
}

func (s *Script) Restart(ctx context.Context) error {
	if err := s.Stop(ctx); err != nil {
		return err
	}
	return s.Start(ctx)
}

func runScript(ctx context.Context, path string) error {
	if path == "" {
		return fmt.Errorf("script vide")
	}
	cmd := exec.CommandContext(ctx, path)
	b, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w (%s)", path, err, strings.TrimSpace(string(b)))
	}
	return nil
}
