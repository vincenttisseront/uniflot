package router

import (
	"context"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

type Inventory interface {
	ListServices(ctx context.Context) ([]store.Service, error)
	ListModels(ctx context.Context) ([]store.ModelReplica, error)
}

type PolicySource interface {
	GetFleetSettings(ctx context.Context) (store.FleetSettings, error)
	ListModelOverrides(ctx context.Context) ([]store.ModelRoutingOverride, error)
	ListCapacityGroups(ctx context.Context) ([]store.CapacityGroup, error)
}

type Selector struct {
	Store   storeInventory
	Fleet   *Fleet
	Policy  PolicySource // optional; defaults to min_load when nil
}

// narrow interface to ease testing with fakes
type storeInventory interface {
	ListServices(ctx context.Context) ([]store.Service, error)
	ListModels(ctx context.Context) ([]store.ModelReplica, error)
	GetService(ctx context.Context, id string) (store.Service, error)
}

type ClientRights struct {
	Scope   store.KeyScope
	Allowed []string
}

func (s *Selector) Resolve(ctx context.Context, publicModel string) ([]Candidate, bool, error) {
	return s.ResolveFor(ctx, publicModel, ClientRights{Scope: store.ScopeFleet})
}

func (s *Selector) ResolveFor(ctx context.Context, publicModel string, rights ClientRights) ([]Candidate, bool, error) {
	models, err := s.Store.ListModels(ctx)
	if err != nil {
		return nil, false, err
	}
	services, err := s.Store.ListServices(ctx)
	if err != nil {
		return nil, false, err
	}
	byID := map[string]store.Service{}
	for _, svc := range services {
		byID[svc.ID] = svc
	}

	groupCap := map[string]int{}
	if s.Policy != nil {
		if groups, err := s.Policy.ListCapacityGroups(ctx); err == nil {
			for _, g := range groups {
				groupCap[g.ID] = g.Capacity
				s.Fleet.SetGroupCapacity(g.ID, g.Capacity)
			}
		}
	}

	known := false
	var cands []Candidate
	now := time.Now().UTC()
	for _, m := range models {
		if m.StaleAfter != nil && now.After(*m.StaleAfter) {
			continue
		}
		if !ModelMatches(m.PublicName, publicModel) && !ModelMatches(m.UpstreamName, publicModel) {
			continue
		}
		known = true
		if !ModelAllowed(m.PublicName, rights.Scope, rights.Allowed) {
			continue
		}
		svc, ok := byID[m.ServiceID]
		if !ok {
			continue
		}
		gc := 0
		gid := ""
		if svc.CapacityGroupID != nil {
			gid = *svc.CapacityGroupID
			gc = groupCap[gid]
			s.Fleet.BindServiceGroup(svc.ID, gid)
		}
		cands = append(cands, Candidate{
			Service:      svc,
			UpstreamName: m.UpstreamName,
			Active:       s.Fleet.ActiveCount(svc.ID),
			Capacity:     svc.Capacity,
			GroupID:      gid,
			GroupCap:     gc,
			Weight:       svc.Weight,
			Priority:     svc.Priority,
		})
	}
	return cands, known, nil
}

func (s *Selector) policyFor(ctx context.Context, publicModel string) store.RoutingPolicy {
	policy := store.PolicyMinLoad
	if s.Policy == nil {
		return policy
	}
	if fs, err := s.Policy.GetFleetSettings(ctx); err == nil && fs.RoutingPolicy != "" {
		policy = fs.RoutingPolicy
		s.Fleet.SetOptions(FleetOptions{
			Policy:    fs.RoutingPolicy,
			QueueWait: time.Duration(fs.QueueWaitMs) * time.Millisecond,
			QueueMax:  fs.QueueMax,
		})
	}
	if overrides, err := s.Policy.ListModelOverrides(ctx); err == nil {
		for _, o := range overrides {
			if ModelMatches(o.PublicName, publicModel) {
				return o.RoutingPolicy
			}
		}
	}
	return policy
}

func (s *Selector) AcquireForModel(ctx context.Context, publicModel string) (*LiveRequest, Candidate, error) {
	return s.AcquireForModelRights(ctx, publicModel, ClientRights{Scope: store.ScopeFleet})
}

func (s *Selector) AcquireForModelRights(ctx context.Context, publicModel string, rights ClientRights) (*LiveRequest, Candidate, error) {
	cands, known, err := s.ResolveFor(ctx, publicModel, rights)
	if err != nil {
		return nil, Candidate{}, err
	}
	if !known {
		// Distinguish unknown vs forbidden: if model exists in inventory but not allowed.
		all, _ := s.Store.ListModels(ctx)
		for _, m := range all {
			if ModelMatches(m.PublicName, publicModel) || ModelMatches(m.UpstreamName, publicModel) {
				if !ModelAllowed(m.PublicName, rights.Scope, rights.Allowed) {
					return nil, Candidate{}, ErrForbidden
				}
			}
		}
		return nil, Candidate{}, ErrModelUnknown
	}
	if len(cands) == 0 && known {
		// Known but no replica after rights filter → treat as forbidden if rights restricted.
		if rights.Scope == store.ScopeModels {
			return nil, Candidate{}, ErrForbidden
		}
	}
	policy := s.policyFor(ctx, publicModel)
	req, err := s.Fleet.AcquireWait(ctx, publicModel, cands, policy)
	if err != nil {
		return nil, Candidate{}, err
	}
	for _, c := range cands {
		if c.Service.ID == req.ServiceID {
			return req, c, nil
		}
	}
	return req, Candidate{}, nil
}

func (s *Selector) Catalogue(ctx context.Context, rights ClientRights) ([]PublicModel, error) {
	models, err := s.Store.ListModels(ctx)
	if err != nil {
		return nil, err
	}
	fed := Federate(models, FederateOptions{Now: time.Now().UTC()})
	return FilterByKeyRights(fed, rights.Scope, rights.Allowed), nil
}

func normalizeModel(name string) string {
	name = strings.TrimSpace(strings.ToLower(name))
	return name
}

func ModelMatches(public, requested string) bool {
	p := normalizeModel(public)
	r := normalizeModel(requested)
	if p == r {
		return true
	}
	// Divergent public identities (e.g. code:latest-deadbeef) only match exactly.
	if isDivergentPublic(p) || isDivergentPublic(r) {
		return false
	}
	pBase, pTag := splitModelTag(p)
	rBase, rTag := splitModelTag(r)
	if pBase != rBase {
		return false
	}
	// Bare name matches :latest.
	if rTag == "" && (pTag == "" || pTag == "latest") {
		return true
	}
	if pTag == "" && (rTag == "" || rTag == "latest") {
		return true
	}
	if (pTag == "latest" && rTag == "") || (rTag == "latest" && pTag == "") {
		return true
	}
	return false
}

func isDivergentPublic(public string) bool {
	_, tag := splitModelTag(public)
	return strings.HasPrefix(tag, "latest-")
}
