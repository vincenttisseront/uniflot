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
	GetCapacityGroup(ctx context.Context, id string) (store.CapacityGroup, error)
}

// HostVRAMSource supplies GPU inventory for vram_load scoring (optional).
type HostVRAMSource interface {
	ListHosts(ctx context.Context) ([]store.Host, error)
}

type Selector struct {
	Store   storeInventory
	Fleet   *Fleet
	Policy  PolicySource // optional; defaults to min_load when nil
	Hosts   HostVRAMSource
	Sticky  *StickyStore
	// OnStickyFailover optional timeline hook when affinity remaps after a miss.
	OnStickyFailover func(sessionID, publicModel, fromService, toService string)
}

// narrow interface to ease testing with fakes
type storeInventory interface {
	ListServices(ctx context.Context) ([]store.Service, error)
	ListModels(ctx context.Context) ([]store.ModelReplica, error)
	GetService(ctx context.Context, id string) (store.Service, error)
}

type ClientRights struct {
	Scope   store.KeyScope
	Allowed []string // models when scope=models
	Groups  []string // capacity group id or name when scope=group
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
		if rights.Scope == store.ScopeModels && !ModelAllowed(m.PublicName, rights.Scope, rights.Allowed) {
			continue
		}
		svc, ok := byID[m.ServiceID]
		if !ok {
			continue
		}
		gc := 0
		gid := ""
		gname := ""
		if svc.CapacityGroupID != nil {
			gid = *svc.CapacityGroupID
			gc = groupCap[gid]
			s.Fleet.BindServiceGroup(svc.ID, gid)
			if s.Policy != nil {
				if g, err := s.Policy.GetCapacityGroup(ctx, gid); err == nil {
					gname = g.Name
				}
			}
		}
		if rights.Scope == store.ScopeGroup && !GroupAllowed(gid, gname, rights.Groups) {
			continue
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
	s.enrichVRAM(ctx, cands)
	cands = s.filterQuarantinedHosts(ctx, cands)
	return cands, known, nil
}

// filterQuarantinedHosts drops candidates whose host is cordoned (lot 23 item 15).
func (s *Selector) filterQuarantinedHosts(ctx context.Context, cands []Candidate) []Candidate {
	if s == nil || s.Hosts == nil || len(cands) == 0 {
		return cands
	}
	hosts, err := s.Hosts.ListHosts(ctx)
	if err != nil {
		return cands
	}
	blocked := map[string]bool{}
	for _, h := range hosts {
		if h.Quarantined {
			blocked[h.ID] = true
		}
	}
	if len(blocked) == 0 {
		return cands
	}
	out := make([]Candidate, 0, len(cands))
	for _, c := range cands {
		if c.Service.HostID != nil && blocked[*c.Service.HostID] {
			continue
		}
		out = append(out, c)
	}
	return out
}

func (s *Selector) enrichVRAM(ctx context.Context, cands []Candidate) {
	if s == nil || s.Hosts == nil || len(cands) == 0 {
		return
	}
	hosts, err := s.Hosts.ListHosts(ctx)
	if err != nil {
		return
	}
	byID := map[string]store.Host{}
	for _, h := range hosts {
		byID[h.ID] = h
	}
	for i := range cands {
		if cands[i].Service.HostID == nil {
			continue
		}
		h, ok := byID[*cands[i].Service.HostID]
		if !ok {
			continue
		}
		cands[i].VRAMTotalMB = h.GPUVRAMMB
		cands[i].VRAMFreeMB = h.GPUVRAMFreeMB
	}
}

func (s *Selector) syncStickySettings(ctx context.Context) {
	if s == nil || s.Sticky == nil || s.Policy == nil {
		return
	}
	fs, err := s.Policy.GetFleetSettings(ctx)
	if err != nil {
		return
	}
	ttl := time.Duration(fs.StickyTTLSeconds) * time.Second
	s.Sticky.Configure(fs.StickyEnabled, ttl)
}

func (s *Selector) syncQueueSettings(ctx context.Context) {
	if s == nil || s.Fleet == nil || s.Policy == nil {
		return
	}
	fs, err := s.Policy.GetFleetSettings(ctx)
	if err != nil {
		return
	}
	s.Fleet.SetOptions(fleetOptionsFromSettings(fs))
}

func fleetOptionsFromSettings(fs store.FleetSettings) FleetOptions {
	return FleetOptions{
		Policy:               fs.RoutingPolicy,
		QueueWait:            time.Duration(fs.QueueWaitMs) * time.Millisecond,
		QueueMax:             fs.QueueMax,
		PriorityQueueEnabled: fs.PriorityQueueEnabled,
		QueueWaitVIP:         time.Duration(fs.QueueWaitVIPMs) * time.Millisecond,
		QueueWaitBatch:       time.Duration(fs.QueueWaitBatchMs) * time.Millisecond,
	}
}

func (s *Selector) policyFor(ctx context.Context, publicModel string) store.RoutingPolicy {
	policy := store.PolicyMinLoad
	if s.Policy == nil {
		return policy
	}
	if fs, err := s.Policy.GetFleetSettings(ctx); err == nil && fs.RoutingPolicy != "" {
		policy = fs.RoutingPolicy
		s.Fleet.SetOptions(fleetOptionsFromSettings(fs))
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

// AcquireCandidate takes a seat on a specific candidate (canary revision path).
func (s *Selector) AcquireCandidate(ctx context.Context, publicModel string, cand Candidate) (*LiveRequest, error) {
	if s == nil || s.Fleet == nil {
		return nil, ErrNoReplica
	}
	s.Fleet.EnsureService(cand.Service.ID, cand.Service.DesiredState)
	gid := ""
	if cand.Service.CapacityGroupID != nil {
		gid = *cand.Service.CapacityGroupID
		s.Fleet.BindServiceGroup(cand.Service.ID, gid)
	}
	cand.Active = s.Fleet.ActiveCount(cand.Service.ID)
	cand.Capacity = cand.Service.Capacity
	cand.GroupID = gid
	if s.Policy != nil && gid != "" {
		if groups, err := s.Policy.ListCapacityGroups(ctx); err == nil {
			for _, g := range groups {
				if g.ID == gid {
					cand.GroupCap = g.Capacity
					s.Fleet.SetGroupCapacity(gid, g.Capacity)
					break
				}
			}
		}
	}
	return s.Fleet.AcquireWait(ctx, publicModel, []Candidate{cand}, store.PolicyMinLoad)
}

func (s *Selector) AcquireForModelRights(ctx context.Context, publicModel string, rights ClientRights) (*LiveRequest, Candidate, error) {
	req, cand, _, err := s.AcquireForModelRightsSticky(ctx, publicModel, rights, "")
	return req, cand, err
}

// AcquireForModelRightsSticky applies optional KV-cache session affinity before policy pick.
func (s *Selector) AcquireForModelRightsSticky(ctx context.Context, publicModel string, rights ClientRights, sessionID string) (*LiveRequest, Candidate, StickyOutcome, error) {
	return s.AcquireForModelRightsStickyClass(ctx, publicModel, rights, sessionID, PriorityVIP)
}

// AcquireForModelRightsStickyClass adds VIP/batch priority for the admission queue (lot 14).
func (s *Selector) AcquireForModelRightsStickyClass(ctx context.Context, publicModel string, rights ClientRights, sessionID string, class PriorityClass) (*LiveRequest, Candidate, StickyOutcome, error) {
	out := StickyOutcome{SessionID: NormalizeSessionID(sessionID), Status: StickyDisabled}
	s.syncStickySettings(ctx)
	s.syncQueueSettings(ctx)

	cands, known, err := s.ResolveFor(ctx, publicModel, rights)
	if err != nil {
		return nil, Candidate{}, out, err
	}
	if !known {
		// Distinguish unknown vs forbidden: if model exists in inventory but not allowed.
		all, _ := s.Store.ListModels(ctx)
		for _, m := range all {
			if ModelMatches(m.PublicName, publicModel) || ModelMatches(m.UpstreamName, publicModel) {
				if !ModelAllowed(m.PublicName, rights.Scope, rights.Allowed) {
					return nil, Candidate{}, out, ErrForbidden
				}
			}
		}
		return nil, Candidate{}, out, ErrModelUnknown
	}
	if len(cands) == 0 && known {
		// Known but no replica after rights filter → treat as forbidden if rights restricted.
		if rights.Scope == store.ScopeModels || rights.Scope == store.ScopeGroup {
			return nil, Candidate{}, out, ErrForbidden
		}
	}
	policy := s.policyFor(ctx, publicModel)

	prefer := ""
	stickyOn := s.Sticky != nil && s.Sticky.Enabled()
	if stickyOn {
		if b, ok := s.Sticky.Lookup(out.SessionID, publicModel); ok {
			prefer = b.ServiceID
		}
	}

	req, err := s.Fleet.AcquireWaitPreferClass(ctx, publicModel, cands, policy, prefer, class)
	if err != nil {
		return nil, Candidate{}, out, err
	}

	out.ServiceID = req.ServiceID
	if !stickyOn {
		out.Status = StickyDisabled
	} else if prefer != "" && req.ServiceID == prefer {
		out.Status = StickyHit
		s.Sticky.Bind(out.SessionID, publicModel, req.ServiceID)
	} else if prefer != "" {
		out.Status = StickyMiss
		out.PreviousServiceID = prefer
		s.Sticky.Bind(out.SessionID, publicModel, req.ServiceID)
		if s.OnStickyFailover != nil {
			s.OnStickyFailover(out.SessionID, publicModel, prefer, req.ServiceID)
		}
	} else {
		out.Status = StickyNew
		s.Sticky.Bind(out.SessionID, publicModel, req.ServiceID)
	}

	for _, c := range cands {
		if c.Service.ID == req.ServiceID {
			return req, c, out, nil
		}
	}
	return req, Candidate{}, out, nil
}

func (s *Selector) Catalogue(ctx context.Context, rights ClientRights) ([]PublicModel, error) {
	models, err := s.Store.ListModels(ctx)
	if err != nil {
		return nil, err
	}
	fed := Federate(models, FederateOptions{Now: time.Now().UTC()})
	if rights.Scope == store.ScopeGroup {
		return FilterByGroupRights(ctx, s, fed, rights.Groups)
	}
	return FilterByKeyRights(fed, rights.Scope, rights.Allowed), nil
}

func GroupAllowed(groupID, groupName string, allowed []string) bool {
	if len(allowed) == 0 {
		return false
	}
	for _, a := range allowed {
		a = strings.TrimSpace(a)
		if a == "" {
			continue
		}
		if a == groupID || a == groupName {
			return true
		}
	}
	return false
}

func FilterByGroupRights(ctx context.Context, s *Selector, models []PublicModel, groups []string) ([]PublicModel, error) {
	services, err := s.Store.ListServices(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[string]store.Service{}
	for _, svc := range services {
		byID[svc.ID] = svc
	}
	var out []PublicModel
	for _, m := range models {
		ok := false
		var reps []PublicModelReplica
		for _, r := range m.Replicas {
			svc, exists := byID[r.ServiceID]
			if !exists {
				continue
			}
			gid, gname := "", ""
			if svc.CapacityGroupID != nil {
				gid = *svc.CapacityGroupID
				if s.Policy != nil {
					if g, err := s.Policy.GetCapacityGroup(ctx, gid); err == nil {
						gname = g.Name
					}
				}
			}
			if GroupAllowed(gid, gname, groups) {
				ok = true
				reps = append(reps, r)
			}
		}
		if ok {
			m.Replicas = reps
			out = append(out, m)
		}
	}
	return out, nil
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
