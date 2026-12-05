package admin

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/router"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

// Node semantic states for flotte topology (lot 22 #7).
const (
	NodeStateHealthy = "healthy"
	NodeStateDrain   = "drain"
	NodeStateDown    = "down"
	NodeStateCanary  = "canary"
)

func nodeStateLabel(state string) string {
	switch state {
	case NodeStateHealthy:
		return "Sain"
	case NodeStateDrain:
		return "Drain"
	case NodeStateDown:
		return "Down"
	case NodeStateCanary:
		return "Canary"
	default:
		return state
	}
}

// SemanticNodeState maps health + admission + canary into a single legend state.
func SemanticNodeState(health store.HealthStatus, admission store.AdmissionState, desired store.DesiredState, isCanary bool) string {
	if health == store.HealthUnhealthy || health == store.HealthAuthRefused {
		return NodeStateDown
	}
	if admission == store.AdmissionDraining {
		return NodeStateDrain
	}
	if admission == store.AdmissionClosed || desired == store.DesiredMaintenance {
		return NodeStateDown
	}
	if isCanary && health == store.HealthHealthy && admission == store.AdmissionAdmitting {
		return NodeStateCanary
	}
	if health == store.HealthHealthy && admission == store.AdmissionAdmitting {
		return NodeStateHealthy
	}
	return NodeStateDown
}

type topologyNode struct {
	ServiceID      string   `json:"service_id"`
	HostName       string   `json:"host_name"`
	ServiceName    string   `json:"service_name"`
	Label          string   `json:"label"`
	State          string   `json:"state"`
	StateLabel     string   `json:"state_label"`
	Active         int      `json:"active"`
	Capacity       int      `json:"capacity"`
	Load           float64  `json:"load"`
	Models         []string `json:"models"`
	VRAMMB         int      `json:"vram_mb"`
	VRAMFreeMB     int      `json:"vram_free_mb"`
	VRAMUsedRatio  float64  `json:"vram_used_ratio"`
	StickySessions int      `json:"sticky_sessions"`
	IsCanary       bool     `json:"is_canary"`
}

type topologyLink struct {
	From     string   `json:"from"`
	To       string   `json:"to"`
	Load     float64  `json:"load"`
	Models   []string `json:"models"`
	SharedBy int      `json:"shared_models"`
}

func (a *API) listCanaryTargets(ctx context.Context) map[string]bool {
	out := map[string]bool{}
	if a.Store == nil {
		return out
	}
	routes, err := a.Store.ListCanaryRoutes(ctx)
	if err != nil {
		return out
	}
	for _, r := range routes {
		if !r.Enabled && !r.DualPathEnabled {
			continue
		}
		if id := strings.TrimSpace(r.CanaryServiceID); id != "" {
			out[id] = true
		}
	}
	return out
}

func stickyCounts(a *API) map[string]int {
	if a.Proxy != nil && a.Proxy.Selector != nil && a.Proxy.Selector.Sticky != nil {
		return a.Proxy.Selector.Sticky.CountByService()
	}
	return map[string]int{}
}

func vramUsedRatio(total, free int) float64 {
	if total <= 0 {
		return 0
	}
	used := total - free
	if used < 0 {
		used = 0
	}
	if used > total {
		used = total
	}
	return float64(used) / float64(total)
}

func buildTopologyLinks(nodes []topologyNode) []topologyLink {
	links := make([]topologyLink, 0)
	for i := 0; i < len(nodes); i++ {
		for j := i + 1; j < len(nodes); j++ {
			shared := intersectSorted(nodes[i].Models, nodes[j].Models)
			if len(shared) == 0 {
				continue
			}
			load := (nodes[i].Load + nodes[j].Load) / 2
			links = append(links, topologyLink{
				From:     nodes[i].ServiceID,
				To:       nodes[j].ServiceID,
				Load:     load,
				Models:   shared,
				SharedBy: len(shared),
			})
		}
	}
	sort.Slice(links, func(i, j int) bool {
		if links[i].From == links[j].From {
			return links[i].To < links[j].To
		}
		return links[i].From < links[j].From
	})
	return links
}

func intersectSorted(a, b []string) []string {
	set := map[string]struct{}{}
	for _, x := range a {
		set[x] = struct{}{}
	}
	out := make([]string, 0)
	for _, y := range b {
		if _, ok := set[y]; ok {
			out = append(out, y)
		}
	}
	sort.Strings(out)
	return out
}

func (a *API) sampleHeatmap(nodes []topologyNode) {
	if a.Heatmap == nil {
		return
	}
	samples := make([]router.HeatSample, 0)
	for _, n := range nodes {
		if len(n.Models) == 0 {
			samples = append(samples, router.HeatSample{
				Model:     "_fleet",
				ServiceID: n.ServiceID,
				HostName:  n.HostName,
				Load:      n.Load,
			})
			continue
		}
		for _, m := range n.Models {
			samples = append(samples, router.HeatSample{
				Model:     m,
				ServiceID: n.ServiceID,
				HostName:  n.HostName,
				Load:      n.Load,
			})
		}
	}
	a.Heatmap.Sample(time.Now().UTC(), samples)
}

func (a *API) heatmapPayload() map[string]any {
	if a.Heatmap == nil {
		return map[string]any{
			"hours":  24,
			"models": []string{},
			"hosts":  []string{},
			"cells":  []any{},
		}
	}
	models, hosts := a.Heatmap.Summary()
	sort.Strings(models)
	sort.Strings(hosts)
	return map[string]any{
		"hours":  24,
		"models": models,
		"hosts":  hosts,
		"cells":  a.Heatmap.Matrix(),
		"unit":   "load_ratio",
		"note":   "Charge glissante 24 h · modèles × nœuds",
	}
}

func legendPayload() []map[string]string {
	return []map[string]string{
		{"state": NodeStateHealthy, "label": nodeStateLabel(NodeStateHealthy)},
		{"state": NodeStateDrain, "label": nodeStateLabel(NodeStateDrain)},
		{"state": NodeStateDown, "label": nodeStateLabel(NodeStateDown)},
		{"state": NodeStateCanary, "label": nodeStateLabel(NodeStateCanary)},
	}
}
