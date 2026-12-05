package router

import (
	"bytes"
	"context"
	"io"
	"log"
	"math/rand"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/httputil"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
	"github.com/vincenttisseront/uniflot/gateway/internal/trace"
)

// TrafficStore backs shadow/canary config and outcome persistence.
type TrafficStore interface {
	GetShadowRoute(ctx context.Context, publicModel string) (store.ShadowRoute, bool, error)
	GetCanaryRoute(ctx context.Context, publicModel string) (store.CanaryRoute, bool, error)
	GetService(ctx context.Context, id string) (store.Service, error)
	ListModels(ctx context.Context) ([]store.ModelReplica, error)
	AddShadowOutcome(ctx context.Context, o store.ShadowOutcome) (store.ShadowOutcome, error)
	AddCanaryOutcome(ctx context.Context, o store.CanaryOutcome) (store.CanaryOutcome, error)
	AddCanaryPerfOutcome(ctx context.Context, o store.CanaryPerfOutcome) (store.CanaryPerfOutcome, error)
}

// Traffic implements shadow duplication and canary model revision sampling.
type Traffic struct {
	Store        TrafficStore
	OnFleetEvent func(store.AuditEvent)
	Rand         *rand.Rand
	mu           sync.Mutex
}

func NewTraffic(st TrafficStore) *Traffic {
	return &Traffic{
		Store: st,
		Rand:  rand.New(rand.NewSource(time.Now().UnixNano())),
	}
}

func (t *Traffic) sample(percent int) bool {
	if t == nil || percent <= 0 {
		return false
	}
	if percent >= 100 {
		return true
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	r := t.Rand
	if r == nil {
		r = rand.New(rand.NewSource(time.Now().UnixNano()))
		t.Rand = r
	}
	return r.Intn(100) < percent
}

// SetRand injects a deterministic RNG (tests).
func (t *Traffic) SetRand(r *rand.Rand) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Rand = r
}

// MaybeCanary returns a forced candidate when the canary bucket is selected.
func (t *Traffic) MaybeCanary(ctx context.Context, publicModel string) (cand Candidate, hit bool, cfg store.CanaryRoute, err error) {
	if t == nil || t.Store == nil {
		return Candidate{}, false, store.CanaryRoute{}, nil
	}
	route, ok, err := t.Store.GetCanaryRoute(ctx, publicModel)
	if err != nil || !ok || !route.Enabled || route.Percent <= 0 {
		return Candidate{}, false, route, err
	}
	if !t.sample(route.Percent) {
		return Candidate{}, false, route, nil
	}
	svc, err := t.Store.GetService(ctx, route.CanaryServiceID)
	if err != nil {
		return Candidate{}, false, route, err
	}
	upstream := route.CanaryUpstreamName
	if upstream == "" {
		upstream = publicModel
	}
	return Candidate{
		Service:      svc,
		UpstreamName: upstream,
		Capacity:     svc.Capacity,
		Weight:       svc.Weight,
		Priority:     svc.Priority,
	}, true, route, nil
}

func (t *Traffic) RecordCanary(ctx context.Context, o store.CanaryOutcome) {
	if t == nil || t.Store == nil {
		return
	}
	if _, err := t.Store.AddCanaryOutcome(ctx, o); err != nil {
		log.Printf("canary outcome: %v", err)
	}
	if o.Canary && t.OnFleetEvent != nil {
		result := "ok"
		if o.Error != "" || o.HTTPStatus == 0 || o.HTTPStatus >= 400 {
			result = "error"
		}
		t.OnFleetEvent(store.AuditEvent{
			Actor:         "router",
			Role:          "system",
			Action:        "fleet_canary",
			TargetType:    "service",
			TargetID:      o.ServiceID,
			Result:        result,
			Detail:        "model=" + o.PublicModel + " upstream=" + o.UpstreamName + " status=" + itoa(o.HTTPStatus),
			CorrelationID: o.CorrelationID,
		})
	}
}

// MaybeShadow fires a background duplicate request; the client never sees the
// shadow response. Returns true when a shadow request was scheduled (lot 24).
func (t *Traffic) MaybeShadow(ctx context.Context, client *http.Client, publicModel, path string, body []byte, primary store.Service, primaryStatus, primaryLatencyMs int, correlationID string) bool {
	if t == nil || t.Store == nil || client == nil {
		return false
	}
	route, ok, err := t.Store.GetShadowRoute(ctx, publicModel)
	if err != nil || !ok || !route.Enabled || route.Percent <= 0 {
		return false
	}
	if route.CandidateServiceID == "" || route.CandidateServiceID == primary.ID {
		return false
	}
	if !t.sample(route.Percent) {
		return false
	}
	cand, err := t.Store.GetService(ctx, route.CandidateServiceID)
	if err != nil {
		return false
	}
	upstream := t.shadowUpstream(ctx, publicModel, cand.ID)
	shadowCtx := context.WithoutCancel(ctx)
	payload := append([]byte(nil), body...)
	go t.runShadow(shadowCtx, client, publicModel, path, payload, upstream, primary, cand, primaryStatus, primaryLatencyMs, correlationID)
	return true
}

func (t *Traffic) shadowUpstream(ctx context.Context, publicModel, serviceID string) string {
	models, err := t.Store.ListModels(ctx)
	if err != nil {
		return publicModel
	}
	for _, m := range models {
		if m.ServiceID != serviceID {
			continue
		}
		if ModelMatches(m.PublicName, publicModel) || ModelMatches(m.UpstreamName, publicModel) {
			return m.UpstreamName
		}
	}
	return publicModel
}

func (t *Traffic) runShadow(ctx context.Context, client *http.Client, publicModel, path string, body []byte, upstream string, primary, shadow store.Service, primaryStatus, primaryLatencyMs int, correlationID string) {
	if path == "" {
		path = "/api/chat"
	}
	if upstream == "" {
		upstream = publicModel
	}
	upstreamBody := rewriteModel(body, upstream)
	url := strings.TrimRight(shadow.BaseURL, "/") + path
	started := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(upstreamBody))
	outcome := store.ShadowOutcome{
		PublicModel:      publicModel,
		PrimaryServiceID: primary.ID,
		ShadowServiceID:  shadow.ID,
		CorrelationID:    correlationID,
		PrimaryStatus:    primaryStatus,
		PrimaryLatencyMs: primaryLatencyMs,
	}
	if err != nil {
		outcome.ShadowError = err.Error()
		outcome.Divergent = true
		t.persistShadow(ctx, outcome)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if shadow.UpstreamToken != "" {
		req.Header.Set(shadow.AuthHeaderName, authValue(shadow))
	}
	trace.ApplyUpstreamFromContext(ctx, req.Header)
	httpClient, cErr := httputil.ClientForService(client, shadow.TLSSkipVerify)
	if cErr != nil {
		outcome.ShadowError = cErr.Error()
		outcome.Divergent = true
		t.persistShadow(ctx, outcome)
		return
	}
	resp, err := httpClient.Do(req)
	outcome.ShadowLatencyMs = int(time.Since(started).Milliseconds())
	if err != nil {
		outcome.ShadowError = err.Error()
		outcome.Divergent = true
		t.persistShadow(ctx, outcome)
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	outcome.ShadowStatus = resp.StatusCode
	outcome.Divergent = primaryStatus > 0 && resp.StatusCode != primaryStatus
	if resp.StatusCode >= 400 {
		outcome.ShadowError = "HTTP " + itoa(resp.StatusCode)
	}
	outcome.Detail = "path=" + path + " upstream=" + upstream
	t.persistShadow(ctx, outcome)
}

func (t *Traffic) persistShadow(ctx context.Context, o store.ShadowOutcome) {
	if _, err := t.Store.AddShadowOutcome(ctx, o); err != nil {
		log.Printf("shadow outcome: %v", err)
	}
	if t.OnFleetEvent != nil {
		result := "ok"
		if o.Divergent || o.ShadowError != "" {
			result = "divergent"
		}
		t.OnFleetEvent(store.AuditEvent{
			Actor:         "router",
			Role:          "system",
			Action:        "fleet_shadow",
			TargetType:    "service",
			TargetID:      o.ShadowServiceID,
			Result:        result,
			Detail:        "model=" + o.PublicModel + " primary=" + o.PrimaryServiceID + " shadow_status=" + itoa(o.ShadowStatus),
			CorrelationID: o.CorrelationID,
		})
	}
}

// MaybeDualPathCanary probes the canary revision in parallel with baseline to measure
// latency gap before promoting live canary traffic (lot 15 / innovation #10).
// Client always sees the baseline response; canary is speculative only.
func (t *Traffic) MaybeDualPathCanary(ctx context.Context, client *http.Client, publicModel, path string, body []byte, primary store.Service, primaryStatus, primaryLatencyMs int, correlationID string, alreadyCanaryHit bool) {
	if t == nil || t.Store == nil || client == nil || alreadyCanaryHit {
		return
	}
	route, ok, err := t.Store.GetCanaryRoute(ctx, publicModel)
	if err != nil || !ok || !route.DualPathEnabled || route.DualPathPercent <= 0 {
		return
	}
	if route.CanaryServiceID == "" || route.CanaryServiceID == primary.ID {
		// Still allow same service with different upstream revision.
		if route.CanaryServiceID == "" {
			return
		}
	}
	if !t.sample(route.DualPathPercent) {
		return
	}
	cand, err := t.Store.GetService(ctx, route.CanaryServiceID)
	if err != nil {
		return
	}
	upstream := route.CanaryUpstreamName
	if upstream == "" {
		upstream = publicModel
	}
	dualCtx := context.WithoutCancel(ctx)
	payload := append([]byte(nil), body...)
	go t.runDualPath(dualCtx, client, publicModel, path, payload, upstream, primary, cand, route, primaryStatus, primaryLatencyMs, correlationID)
}

func (t *Traffic) runDualPath(ctx context.Context, client *http.Client, publicModel, path string, body []byte, upstream string, primary, canary store.Service, route store.CanaryRoute, primaryStatus, primaryLatencyMs int, correlationID string) {
	if path == "" {
		path = "/api/chat"
	}
	if upstream == "" {
		upstream = publicModel
	}
	upstreamBody := rewriteModel(body, upstream)
	url := strings.TrimRight(canary.BaseURL, "/") + path
	started := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(upstreamBody))
	outcome := store.CanaryPerfOutcome{
		PublicModel:        publicModel,
		BaselineServiceID:  primary.ID,
		CanaryServiceID:    canary.ID,
		CanaryUpstreamName: upstream,
		CorrelationID:      correlationID,
		BaselineStatus:     primaryStatus,
		BaselineLatencyMs:  primaryLatencyMs,
	}
	if err != nil {
		outcome.CanaryError = err.Error()
		t.persistCanaryPerf(ctx, outcome)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if canary.UpstreamToken != "" {
		req.Header.Set(canary.AuthHeaderName, authValue(canary))
	}
	trace.ApplyUpstreamFromContext(ctx, req.Header)
	httpClient, cErr := httputil.ClientForService(client, canary.TLSSkipVerify)
	if cErr != nil {
		outcome.CanaryError = cErr.Error()
		t.persistCanaryPerf(ctx, outcome)
		return
	}
	resp, err := httpClient.Do(req)
	outcome.CanaryLatencyMs = int(time.Since(started).Milliseconds())
	outcome.GapMs = outcome.CanaryLatencyMs - outcome.BaselineLatencyMs
	if err != nil {
		outcome.CanaryError = err.Error()
		t.persistCanaryPerf(ctx, outcome)
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	outcome.CanaryStatus = resp.StatusCode
	if resp.StatusCode >= 400 {
		outcome.CanaryError = "HTTP " + itoa(resp.StatusCode)
	}
	outcome.Detail = "path=" + path + " dual_path_percent=" + itoa(route.DualPathPercent)
	t.persistCanaryPerf(ctx, outcome)
}

func (t *Traffic) persistCanaryPerf(ctx context.Context, o store.CanaryPerfOutcome) {
	if _, err := t.Store.AddCanaryPerfOutcome(ctx, o); err != nil {
		log.Printf("canary perf outcome: %v", err)
	}
	if t.OnFleetEvent != nil {
		result := "ok"
		if o.CanaryError != "" || o.CanaryStatus == 0 || o.CanaryStatus >= 400 {
			result = "error"
		}
		t.OnFleetEvent(store.AuditEvent{
			Actor:         "router",
			Role:          "system",
			Action:        "fleet_canary_perf",
			TargetType:    "service",
			TargetID:      o.CanaryServiceID,
			Result:        result,
			Detail:        "model=" + o.PublicModel + " gap_ms=" + itoa(o.GapMs) + " baseline_ms=" + itoa(o.BaselineLatencyMs) + " canary_ms=" + itoa(o.CanaryLatencyMs),
			CorrelationID: o.CorrelationID,
		})
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [16]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
