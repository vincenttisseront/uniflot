package router

import (
	"context"
	"errors"
	"math/rand"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

var (
	ErrNoReplica    = errors.New("no eligible replica")
	ErrModelUnknown = errors.New("model unknown")
	ErrSaturated    = errors.New("fleet saturated")
	ErrNotAdmitting = errors.New("service not admitting traffic")
	ErrQueueFull    = errors.New("admission queue full")
	ErrForbidden    = errors.New("model not allowed for this key")
)

type LiveRequest struct {
	ID          string
	ServiceID   string
	PublicModel string
	Phase       string
	StartedAt   time.Time
	cancel      func()
}

type serviceRuntime struct {
	admission       store.AdmissionState
	active          map[string]*LiveRequest
	suspendedUntil  time.Time
	capacityGroupID string
}

type groupRuntime struct {
	capacity int
}

type FleetOptions struct {
	Policy               store.RoutingPolicy
	QueueWait            time.Duration
	QueueMax             int
	PriorityQueueEnabled bool
	QueueWaitVIP         time.Duration // 0 → QueueWait
	QueueWaitBatch       time.Duration // 0 → QueueWait
	Rand                 *rand.Rand
}

// Fleet holds in-process seats and admission (single gateway instance V1).
type Fleet struct {
	mu           sync.Mutex
	services     map[string]*serviceRuntime
	groups       map[string]*groupRuntime
	opts         FleetOptions
	vipWaiters   int
	batchWaiters int
	cond         *sync.Cond
	OnDrain      func(serviceID string, admission store.AdmissionState) // lot 17 webhooks
}

func NewFleet() *Fleet {
	return NewFleetWithOptions(FleetOptions{Policy: store.PolicyMinLoad})
}

func NewFleetWithOptions(opts FleetOptions) *Fleet {
	if opts.Policy == "" {
		opts.Policy = store.PolicyMinLoad
	}
	if opts.Rand == nil {
		opts.Rand = rand.New(rand.NewSource(time.Now().UnixNano()))
	}
	f := &Fleet{
		services: map[string]*serviceRuntime{},
		groups:   map[string]*groupRuntime{},
		opts:     opts,
	}
	f.cond = sync.NewCond(&f.mu)
	return f
}

func (f *Fleet) SetOptions(opts FleetOptions) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if opts.Policy == "" {
		opts.Policy = f.opts.Policy
	}
	if opts.Rand == nil {
		opts.Rand = f.opts.Rand
	}
	f.opts = opts
}

func (f *Fleet) SetGroupCapacity(groupID string, capacity int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if groupID == "" {
		return
	}
	g, ok := f.groups[groupID]
	if !ok {
		g = &groupRuntime{}
		f.groups[groupID] = g
	}
	g.capacity = capacity
}

func (f *Fleet) EnsureService(id string, desired store.DesiredState) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rt := f.getOrCreateLocked(id)
	if desired == store.DesiredMaintenance {
		if len(rt.active) == 0 {
			rt.admission = store.AdmissionClosed
		} else {
			rt.admission = store.AdmissionDraining
		}
	} else if desired == store.DesiredAdmitting && rt.admission != store.AdmissionDraining {
		rt.admission = store.AdmissionAdmitting
	}
}

func (f *Fleet) BindServiceGroup(serviceID, groupID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rt := f.getOrCreateLocked(serviceID)
	rt.capacityGroupID = groupID
}

func (f *Fleet) Drain(serviceID string) store.AdmissionState {
	f.mu.Lock()
	rt := f.getOrCreateLocked(serviceID)
	if len(rt.active) == 0 {
		rt.admission = store.AdmissionClosed
	} else {
		rt.admission = store.AdmissionDraining
	}
	adm := rt.admission
	hook := f.OnDrain
	f.cond.Broadcast()
	f.mu.Unlock()
	if hook != nil {
		hook(serviceID, adm)
	}
	return adm
}

// WaitUntilIdle blocks until the service has no active requests or the context expires.
// On timeout the caller must not force-stop the remote process.
func (f *Fleet) WaitUntilIdle(ctx context.Context, serviceID string) error {
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-ctx.Done():
			f.mu.Lock()
			f.cond.Broadcast()
			f.mu.Unlock()
		case <-stop:
		}
	}()

	f.mu.Lock()
	defer f.mu.Unlock()
	for {
		rt := f.getOrCreateLocked(serviceID)
		if len(rt.active) == 0 {
			if rt.admission == store.AdmissionDraining {
				rt.admission = store.AdmissionClosed
			}
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		f.cond.Wait()
	}
}

func (f *Fleet) Admit(serviceID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rt := f.getOrCreateLocked(serviceID)
	rt.admission = store.AdmissionAdmitting
	f.cond.Broadcast()
}

func (f *Fleet) SuspendUntil(serviceID string, until time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rt := f.getOrCreateLocked(serviceID)
	rt.suspendedUntil = until
}

func (f *Fleet) ClearSuspension(serviceID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rt := f.getOrCreateLocked(serviceID)
	rt.suspendedUntil = time.Time{}
}

func (f *Fleet) IsSuspended(serviceID string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	rt, ok := f.services[serviceID]
	if !ok {
		return false
	}
	return !rt.suspendedUntil.IsZero() && time.Now().Before(rt.suspendedUntil)
}

func (f *Fleet) Admission(serviceID string) store.AdmissionState {
	f.mu.Lock()
	defer f.mu.Unlock()
	rt, ok := f.services[serviceID]
	if !ok {
		return store.AdmissionAdmitting
	}
	return rt.admission
}

func (f *Fleet) ActiveCount(serviceID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	rt, ok := f.services[serviceID]
	if !ok {
		return 0
	}
	return len(rt.active)
}

func (f *Fleet) GroupActive(groupID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.groupActiveLocked(groupID)
}

func (f *Fleet) groupActiveLocked(groupID string) int {
	if groupID == "" {
		return 0
	}
	n := 0
	for _, rt := range f.services {
		if rt.capacityGroupID == groupID {
			n += len(rt.active)
		}
	}
	return n
}

func (f *Fleet) QueueDepth() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.vipWaiters + f.batchWaiters
}

// QueueDepthByClass returns VIP and batch waiter counts (lot 14).
func (f *Fleet) QueueDepthByClass() (vip, batch int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.vipWaiters, f.batchWaiters
}

func (f *Fleet) ActiveRequests(serviceID string) []store.ActiveRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	rt, ok := f.services[serviceID]
	if !ok {
		return nil
	}
	out := make([]store.ActiveRequest, 0, len(rt.active))
	for _, r := range rt.active {
		out = append(out, store.ActiveRequest{
			ID:          r.ID,
			ServiceID:   r.ServiceID,
			PublicModel: r.PublicModel,
			Phase:       r.Phase,
			StartedAt:   r.StartedAt,
		})
	}
	return out
}

func (f *Fleet) AllActive() []store.ActiveRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []store.ActiveRequest
	for _, rt := range f.services {
		for _, r := range rt.active {
			out = append(out, store.ActiveRequest{
				ID:          r.ID,
				ServiceID:   r.ServiceID,
				PublicModel: r.PublicModel,
				Phase:       r.Phase,
				StartedAt:   r.StartedAt,
			})
		}
	}
	return out
}

type Candidate struct {
	Service      store.Service
	UpstreamName string
	Active       int
	Capacity     int
	GroupID      string
	GroupCap     int
	GroupActive  int
	Weight       int
	Priority     int
	VRAMTotalMB  int
	VRAMFreeMB   int
}

type AcquireOpts struct {
	Policy store.RoutingPolicy
}

// Acquire picks among eligible candidates according to policy and capacity ceilings.
func (f *Fleet) Acquire(publicModel string, candidates []Candidate) (*LiveRequest, error) {
	return f.AcquireWithPolicy(publicModel, candidates, f.opts.Policy)
}

func (f *Fleet) AcquireWithPolicy(publicModel string, candidates []Candidate, policy store.RoutingPolicy) (*LiveRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if policy == "" {
		policy = f.opts.Policy
	}
	return f.acquireLocked(publicModel, candidates, policy, "")
}

// AcquireWait tries to acquire a seat, optionally waiting in a bounded queue.
func (f *Fleet) AcquireWait(ctx context.Context, publicModel string, candidates []Candidate, policy store.RoutingPolicy) (*LiveRequest, error) {
	return f.AcquireWaitPrefer(ctx, publicModel, candidates, policy, "")
}

// AcquireWaitPrefer is AcquireWait with an optional sticky/preferred service id (VIP default).
func (f *Fleet) AcquireWaitPrefer(ctx context.Context, publicModel string, candidates []Candidate, policy store.RoutingPolicy, preferServiceID string) (*LiveRequest, error) {
	return f.AcquireWaitPreferClass(ctx, publicModel, candidates, policy, preferServiceID, PriorityVIP)
}

// AcquireWaitPreferClass is AcquireWaitPrefer with VIP/batch priority (lot 14 #8).
func (f *Fleet) AcquireWaitPreferClass(ctx context.Context, publicModel string, candidates []Candidate, policy store.RoutingPolicy, preferServiceID string, class PriorityClass) (*LiveRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if policy == "" {
		policy = f.opts.Policy
	}
	if class != PriorityBatch {
		class = PriorityVIP
	}

	req, err := f.acquireLocked(publicModel, candidates, policy, preferServiceID)
	if err == nil || !errors.Is(err, ErrSaturated) {
		return req, err
	}
	waitBudget := f.queueWaitForClassLocked(class)
	if waitBudget <= 0 {
		return nil, err
	}
	if f.opts.QueueMax > 0 && (f.vipWaiters+f.batchWaiters) >= f.opts.QueueMax {
		return nil, ErrQueueFull
	}

	f.incWaiterLocked(class)
	defer f.decWaiterLocked(class)

	deadline := time.Now().Add(waitBudget)
	for {
		if time.Now().After(deadline) {
			return nil, ErrSaturated
		}
		// Soft priority: batch yields the next free seat while VIP waiters remain.
		yieldToVIP := f.opts.PriorityQueueEnabled && class == PriorityBatch && f.vipWaiters > 0
		if !yieldToVIP {
			req, err := f.acquireLocked(publicModel, candidates, policy, preferServiceID)
			if err == nil {
				return req, nil
			}
			if !errors.Is(err, ErrSaturated) {
				return nil, err
			}
		}
		wait := time.Until(deadline)
		if wait <= 0 {
			return nil, ErrSaturated
		}
		timer := time.AfterFunc(wait, func() {
			f.mu.Lock()
			f.cond.Broadcast()
			f.mu.Unlock()
		})
		f.cond.Wait()
		timer.Stop()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
}

func (f *Fleet) queueWaitForClassLocked(class PriorityClass) time.Duration {
	switch class {
	case PriorityBatch:
		if f.opts.QueueWaitBatch > 0 {
			return f.opts.QueueWaitBatch
		}
	default:
		if f.opts.QueueWaitVIP > 0 {
			return f.opts.QueueWaitVIP
		}
	}
	return f.opts.QueueWait
}

func (f *Fleet) incWaiterLocked(class PriorityClass) {
	if class == PriorityBatch {
		f.batchWaiters++
		return
	}
	f.vipWaiters++
}

func (f *Fleet) decWaiterLocked(class PriorityClass) {
	if class == PriorityBatch {
		if f.batchWaiters > 0 {
			f.batchWaiters--
		}
		return
	}
	if f.vipWaiters > 0 {
		f.vipWaiters--
	}
}

func (f *Fleet) acquireLocked(publicModel string, candidates []Candidate, policy store.RoutingPolicy, preferServiceID string) (*LiveRequest, error) {
	eligible := make([]Candidate, 0, len(candidates))
	now := time.Now()
	anyHealthyAdmitting := false
	for i := range candidates {
		c := candidates[i]
		rt := f.getOrCreateLocked(c.Service.ID)
		if c.Service.CapacityGroupID != nil {
			rt.capacityGroupID = *c.Service.CapacityGroupID
		}
		if rt.admission != store.AdmissionAdmitting {
			continue
		}
		if !rt.suspendedUntil.IsZero() && now.Before(rt.suspendedUntil) {
			continue
		}
		if c.Service.Health != store.HealthHealthy {
			continue
		}
		anyHealthyAdmitting = true
		active := len(rt.active)
		if active >= c.Capacity {
			continue
		}
		groupID := rt.capacityGroupID
		groupCap := c.GroupCap
		groupActive := 0
		if groupID != "" {
			if g, ok := f.groups[groupID]; ok && g.capacity > 0 {
				groupCap = g.capacity
			}
			groupActive = f.groupActiveLocked(groupID)
			if groupCap > 0 && groupActive >= groupCap {
				continue
			}
		}
		c.Active = active
		c.GroupID = groupID
		c.GroupCap = groupCap
		c.GroupActive = groupActive
		if c.Weight <= 0 {
			c.Weight = c.Service.Weight
			if c.Weight <= 0 {
				c.Weight = 1
			}
		}
		if c.Priority == 0 {
			c.Priority = c.Service.Priority
			if c.Priority == 0 {
				c.Priority = 100
			}
		}
		eligible = append(eligible, c)
	}
	if len(eligible) == 0 {
		if anyHealthyAdmitting {
			return nil, ErrSaturated
		}
		return nil, ErrNoReplica
	}

	best := pickCandidate(eligible, policy, f.opts.Rand, preferServiceID)
	req := &LiveRequest{
		ID:          "req_" + uuid.NewString(),
		ServiceID:   best.Service.ID,
		PublicModel: publicModel,
		Phase:       "Streaming",
		StartedAt:   time.Now().UTC(),
	}
	rt := f.getOrCreateLocked(best.Service.ID)
	rt.active[req.ID] = req
	return req, nil
}

func pickCandidate(eligible []Candidate, policy store.RoutingPolicy, rng *rand.Rand, preferServiceID string) Candidate {
	if preferServiceID != "" {
		for _, c := range eligible {
			if c.Service.ID == preferServiceID {
				return c
			}
		}
	}
	switch policy {
	case store.PolicyPriority:
		best := eligible[0]
		for _, c := range eligible[1:] {
			if c.Priority < best.Priority { // lower number = higher priority
				best = c
			} else if c.Priority == best.Priority {
				if betterVRAMLoad(c, best) {
					best = c
				}
			}
		}
		return best
	case store.PolicyWeighted:
		total := 0
		for _, c := range eligible {
			total += c.Weight
		}
		if total <= 0 {
			return eligible[0]
		}
		n := rng.Intn(total)
		for _, c := range eligible {
			n -= c.Weight
			if n < 0 {
				return c
			}
		}
		return eligible[len(eligible)-1]
	case store.PolicyVRAMLoad:
		best := eligible[0]
		bestScore := vramLoadScore(best)
		for _, c := range eligible[1:] {
			score := vramLoadScore(c)
			if score < bestScore {
				best = c
				bestScore = score
			}
		}
		return best
	default: // min_load — VRAM as tie-breaker when load ratios match
		best := eligible[0]
		bestRatio := float64(best.Active) / float64(max(best.Capacity, 1))
		for _, c := range eligible[1:] {
			ratio := float64(c.Active) / float64(max(c.Capacity, 1))
			if ratio < bestRatio {
				best = c
				bestRatio = ratio
			} else if ratio == bestRatio && betterVRAMLoad(c, best) {
				best = c
			}
		}
		return best
	}
}

// vramLoadScore combines seat load and free VRAM (lower is better).
func vramLoadScore(c Candidate) float64 {
	load := float64(c.Active) / float64(max(c.Capacity, 1))
	freeRatio := freeVRAMRatio(c)
	return 0.55*load + 0.45*(1-freeRatio)
}

func freeVRAMRatio(c Candidate) float64 {
	if c.VRAMTotalMB > 0 {
		free := c.VRAMFreeMB
		if free < 0 {
			free = 0
		}
		if free > c.VRAMTotalMB {
			free = c.VRAMTotalMB
		}
		return float64(free) / float64(c.VRAMTotalMB)
	}
	// No GPU inventory: approximate free capacity from seat headroom.
	return 1 - float64(c.Active)/float64(max(c.Capacity, 1))
}

func betterVRAMLoad(c, best Candidate) bool {
	return vramLoadScore(c) < vramLoadScore(best)
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (f *Fleet) Release(serviceID, requestID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rt, ok := f.services[serviceID]
	if !ok {
		return
	}
	delete(rt.active, requestID)
	if rt.admission == store.AdmissionDraining && len(rt.active) == 0 {
		rt.admission = store.AdmissionClosed
	}
	f.cond.Broadcast()
}

func (f *Fleet) SetPhase(serviceID, requestID, phase string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rt, ok := f.services[serviceID]
	if !ok {
		return
	}
	if r, ok := rt.active[requestID]; ok {
		r.Phase = phase
	}
}

func (f *Fleet) getOrCreateLocked(id string) *serviceRuntime {
	rt, ok := f.services[id]
	if !ok {
		rt = &serviceRuntime{
			admission: store.AdmissionAdmitting,
			active:    map[string]*LiveRequest{},
		}
		f.services[id] = rt
	}
	return rt
}

func (f *Fleet) SnapshotAdmission() map[string]store.AdmissionState {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]store.AdmissionState, len(f.services))
	for id, rt := range f.services {
		out[id] = rt.admission
	}
	return out
}
