package admin

import (
	"testing"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestParseFailoverDetail(t *testing.T) {
	model, host, skipped := parseFailoverDetail("model=auto host=gpu-1 skipped=svc-a(closed),svc-b(drain)")
	if model != "auto" || host != "gpu-1" {
		t.Fatalf("model/host = %s %s", model, host)
	}
	if len(skipped) != 2 || skipped[0] != "svc-a" || skipped[1] != "svc-b" {
		t.Fatalf("skipped %#v", skipped)
	}
}

func TestAssembleTraceFailoverBeforeToken(t *testing.T) {
	view := assembleTrace("req-1", []store.AuditEvent{{
		Action:        "fleet_failover",
		TargetType:    "service",
		TargetID:      "svc-ok",
		Detail:        "model=auto host=gpu-2 skipped=svc-down(closed)",
		CorrelationID: "req-1",
	}}, nil, nil)
	if !view.Failover || view.ServiceID != "svc-ok" || view.Host != "gpu-2" || view.LogicalModel != "auto" {
		t.Fatalf("%#v", view)
	}
	if len(view.Skipped) != 1 || view.Skipped[0] != "svc-down" {
		t.Fatalf("skipped %#v", view.Skipped)
	}
}

func TestAssembleTraceRefusal(t *testing.T) {
	view := assembleTrace("req-2", nil, []store.RefusalEvent{{
		Kind:        "ip_forbidden",
		Reason:      "cidr",
		PublicModel: "auto",
		HostName:    "gpu-3",
		ServiceID:   "svc-3",
	}}, nil)
	if view.RefusalKind != "ip_forbidden" || view.LogicalModel != "auto" || view.Host != "gpu-3" {
		t.Fatalf("%#v", view)
	}
}
