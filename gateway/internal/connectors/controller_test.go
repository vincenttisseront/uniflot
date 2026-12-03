package connectors

import (
	"context"
	"testing"
)

func TestSimulatorLifecycleAndPhases(t *testing.T) {
	sim := NewSimulator()
	caps := sim.Capabilities(context.Background(), "svc-a")
	if !caps.Start || !caps.Stop || !caps.Restart || !caps.Status {
		t.Fatalf("simulator caps incomplete: %+v", caps)
	}
	op, err := sim.Stop(context.Background(), "svc-a")
	if err != nil || op == "" {
		t.Fatalf("stop: %v %q", err, op)
	}
	st, err := sim.Status(context.Background(), "svc-a")
	if err != nil || st != "stopped" {
		t.Fatalf("status after stop: %v %q", err, st)
	}
	got, err := sim.GetOperation(context.Background(), op)
	if err != nil {
		t.Fatal(err)
	}
	if got.Phase != PhaseCompleted {
		t.Fatalf("phase=%s", got.Phase)
	}
	op2, err := sim.Restart(context.Background(), "svc-a")
	if err != nil {
		t.Fatal(err)
	}
	st, _ = sim.Status(context.Background(), "svc-a")
	if st != "running" {
		t.Fatalf("want running got %s", st)
	}
	_ = op2
}

func TestStubNotConfigured(t *testing.T) {
	var s StubController
	if caps := s.Capabilities(context.Background(), "x"); caps.Start {
		t.Fatal("stub must expose no caps")
	}
	if _, err := s.Stop(context.Background(), "x"); err != ErrNotConfigured {
		t.Fatalf("want ErrNotConfigured got %v", err)
	}
}

func TestOpTrackerPhases(t *testing.T) {
	tr := NewOpTracker()
	op := tr.Begin("svc", "restart")
	if op.Phase != PhaseAccepted {
		t.Fatal(op.Phase)
	}
	tr.Update(op.ID, PhaseDraining, "wait")
	tr.Update(op.ID, PhaseTimedOut, "no force")
	got, ok := tr.Get(op.ID)
	if !ok || got.Phase != PhaseTimedOut {
		t.Fatalf("%v %+v", ok, got)
	}
}
