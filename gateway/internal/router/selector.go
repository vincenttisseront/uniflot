package router

import (
	"context"
	"strings"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

type Inventory interface {
	ListServices(ctx context.Context) ([]store.Service, error)
	ListModels(ctx context.Context) ([]store.ModelReplica, error)
}

type Selector struct {
	Store storeInventory
	Fleet *Fleet
}

// narrow interface to ease testing with fakes
type storeInventory interface {
	ListServices(ctx context.Context) ([]store.Service, error)
	ListModels(ctx context.Context) ([]store.ModelReplica, error)
	GetService(ctx context.Context, id string) (store.Service, error)
}

func (s *Selector) Resolve(ctx context.Context, publicModel string) ([]Candidate, bool, error) {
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

	known := false
	var cands []Candidate
	for _, m := range models {
		if !ModelMatches(m.PublicName, publicModel) && !ModelMatches(m.UpstreamName, publicModel) {
			continue
		}
		known = true
		svc, ok := byID[m.ServiceID]
		if !ok {
			continue
		}
		cands = append(cands, Candidate{
			Service:      svc,
			UpstreamName: m.UpstreamName,
			Active:       s.Fleet.ActiveCount(svc.ID),
			Capacity:     svc.Capacity,
		})
	}
	return cands, known, nil
}

func (s *Selector) AcquireForModel(ctx context.Context, publicModel string) (*LiveRequest, Candidate, error) {
	cands, known, err := s.Resolve(ctx, publicModel)
	if err != nil {
		return nil, Candidate{}, err
	}
	if !known {
		return nil, Candidate{}, ErrModelUnknown
	}
	req, err := s.Fleet.Acquire(publicModel, cands)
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

func normalizeModel(name string) string {
	name = strings.TrimSpace(strings.ToLower(name))
	if i := strings.IndexByte(name, ':'); i >= 0 {
		// Keep full tag match preferred, but also allow bare name equality upstream.
		return name
	}
	return name
}

func ModelMatches(public, requested string) bool {
	p := normalizeModel(public)
	r := normalizeModel(requested)
	if p == r {
		return true
	}
	// bare name matches tagged public if tag is latest or omitted
	pBase := strings.Split(p, ":")[0]
	rBase := strings.Split(r, ":")[0]
	if pBase == rBase {
		if !strings.Contains(r, ":") || strings.HasSuffix(r, ":latest") || strings.HasSuffix(p, ":latest") {
			return true
		}
	}
	return false
}
