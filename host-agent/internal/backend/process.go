package backend

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/vincenttisseront/uniflot/host-agent/internal/config"
)

// Process manages a locally started process whose argv is fixed in config.
type Process struct {
	spec config.ServiceSpec
}

func NewProcess(spec config.ServiceSpec) *Process {
	return &Process{spec: spec}
}

func (p *Process) Status(context.Context) (State, string, error) {
	pid, err := p.readPID()
	if err != nil || pid <= 0 {
		return StateStopped, "no pid", nil
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return StateStopped, "pid introuvable", nil
	}
	if err := proc.Signal(syscall.Signal(0)); err != nil {
		_ = os.Remove(p.spec.PidFile)
		return StateStopped, "processus mort", nil
	}
	return StateRunning, fmt.Sprintf("pid=%d", pid), nil
}

func (p *Process) Start(ctx context.Context) error {
	st, _, _ := p.Status(ctx)
	if st == StateRunning {
		return nil
	}
	if len(p.spec.StartCmd) == 0 {
		return fmt.Errorf("start_cmd vide")
	}
	// Do not bind the child to the HTTP request context — it must outlive the API call.
	cmd := exec.Command(p.spec.StartCmd[0], p.spec.StartCmd[1:]...)
	if p.spec.WorkDir != "" {
		cmd.Dir = p.spec.WorkDir
	}
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := os.WriteFile(p.spec.PidFile, []byte(strconv.Itoa(cmd.Process.Pid)), 0o600); err != nil {
		_ = cmd.Process.Kill()
		return err
	}
	// Detach: do not wait; release so agent restart does not orphan waiters.
	go func() { _, _ = cmd.Process.Wait() }()
	return nil
}

func (p *Process) Stop(ctx context.Context) error {
	pid, err := p.readPID()
	if err != nil || pid <= 0 {
		return nil
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		_ = os.Remove(p.spec.PidFile)
		return nil
	}
	_ = proc.Signal(syscall.SIGTERM)
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if err := proc.Signal(syscall.Signal(0)); err != nil {
			_ = os.Remove(p.spec.PidFile)
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	_ = proc.Kill()
	_ = os.Remove(p.spec.PidFile)
	return nil
}

func (p *Process) Restart(ctx context.Context) error {
	if err := p.Stop(ctx); err != nil {
		return err
	}
	return p.Start(ctx)
}

func (p *Process) readPID() (int, error) {
	b, err := os.ReadFile(p.spec.PidFile)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(b)))
}
