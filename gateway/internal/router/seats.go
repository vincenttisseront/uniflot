package router

import (
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

var (
	ErrNoReplica     = errors.New("no eligible replica")
	ErrModelUnknown  = errors.New("model unknown")
	ErrSaturated     = errors.New("fleet saturated")
	ErrNotAdmitting  = errors.New("service not admitting traffic")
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
	admission store.AdmissionState
	active    map[string]*LiveRequest
}

// Fleet holds in-process seats and admission (single gateway instance V1).
type Fleet struct {
	mu       sync.Mutex
	services map[string]*serviceRuntime
}

func NewFleet() *Fleet {
	return &Fleet{services: map[string]*serviceRuntime{}}
}

func (f *Fleet) EnsureService(id string, desired store.DesiredState) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rt, ok := f.services[id]
	if !ok {
		rt = &serviceRuntime{
			admission: store.AdmissionAdmitting,
			active:    map[string]*LiveRequest{},
		}
		f.services[id] = rt
	}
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

func (f *Fleet) Drain(serviceID string) store.AdmissionState {
	f.mu.Lock()
	defer f.mu.Unlock()
	rt := f.getOrCreateLocked(serviceID)
	if len(rt.active) == 0 {
		rt.admission = store.AdmissionClosed
	} else {
		rt.admission = store.AdmissionDraining
	}
	return rt.admission
}

func (f *Fleet) Admit(serviceID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	rt := f.getOrCreateLocked(serviceID)
	rt.admission = store.AdmissionAdmitting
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
	Service     store.Service
	UpstreamName string
	Active      int
	Capacity    int
}

// Acquire picks the lowest active/capacity among admitting healthy candidates that hold the model.
func (f *Fleet) Acquire(publicModel string, candidates []Candidate) (*LiveRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	var best *Candidate
	bestRatio := 2.0
	for i := range candidates {
		c := &candidates[i]
		rt := f.getOrCreateLocked(c.Service.ID)
		if rt.admission != store.AdmissionAdmitting {
			continue
		}
		if c.Service.Health != store.HealthHealthy {
			continue
		}
		active := len(rt.active)
		if active >= c.Capacity {
			continue
		}
		ratio := float64(active) / float64(c.Capacity)
		if best == nil || ratio < bestRatio {
			best = c
			bestRatio = ratio
		}
	}
	if best == nil {
		// Distinguish unknown vs known-but-unavailable is caller's job; here no seat.
		anyAdmittingFull := false
		for i := range candidates {
			c := &candidates[i]
			rt := f.getOrCreateLocked(c.Service.ID)
			if rt.admission == store.AdmissionAdmitting && c.Service.Health == store.HealthHealthy {
				anyAdmittingFull = true
				break
			}
		}
		if anyAdmittingFull {
			return nil, ErrSaturated
		}
		return nil, ErrNoReplica
	}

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
