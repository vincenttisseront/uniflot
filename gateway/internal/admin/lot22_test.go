package admin

import (
	"testing"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

func TestSemanticNodeState(t *testing.T) {
	cases := []struct {
		name      string
		health    store.HealthStatus
		admission store.AdmissionState
		desired   store.DesiredState
		canary    bool
		want      string
	}{
		{"healthy", store.HealthHealthy, store.AdmissionAdmitting, store.DesiredAdmitting, false, NodeStateHealthy},
		{"canary", store.HealthHealthy, store.AdmissionAdmitting, store.DesiredAdmitting, true, NodeStateCanary},
		{"drain beats canary", store.HealthHealthy, store.AdmissionDraining, store.DesiredAdmitting, true, NodeStateDrain},
		{"down unhealthy", store.HealthUnhealthy, store.AdmissionAdmitting, store.DesiredAdmitting, false, NodeStateDown},
		{"down closed", store.HealthHealthy, store.AdmissionClosed, store.DesiredMaintenance, false, NodeStateDown},
		{"auth refused", store.HealthAuthRefused, store.AdmissionAdmitting, store.DesiredAdmitting, false, NodeStateDown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SemanticNodeState(tc.health, tc.admission, tc.desired, tc.canary)
			if got != tc.want {
				t.Fatalf("got %s want %s", got, tc.want)
			}
		})
	}
}

func TestBuildTopologyLinksSharedModels(t *testing.T) {
	nodes := []topologyNode{
		{ServiceID: "a", HostName: "ubuntu-a", Models: []string{"code", "chat"}, Load: 0.2},
		{ServiceID: "b", HostName: "ubuntu-b", Models: []string{"code", "embed"}, Load: 0.6},
		{ServiceID: "c", HostName: "ubuntu-c", Models: []string{"other"}, Load: 0.1},
	}
	links := buildTopologyLinks(nodes)
	if len(links) != 1 {
		t.Fatalf("expected 1 link (A↔B on code), got %d", len(links))
	}
	if links[0].From != "a" || links[0].To != "b" {
		t.Fatalf("unexpected endpoints %+v", links[0])
	}
	if links[0].SharedBy != 1 || links[0].Models[0] != "code" {
		t.Fatalf("shared models %+v", links[0].Models)
	}
}

func TestVRAMUsedRatio(t *testing.T) {
	if v := vramUsedRatio(24576, 8192); v < 0.66 || v > 0.67 {
		t.Fatalf("ratio=%v", v)
	}
	if vramUsedRatio(0, 0) != 0 {
		t.Fatal("zero total")
	}
}
