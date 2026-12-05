package webhooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

// EndpointSource loads enabled webhook endpoints (usually store.Store).
type EndpointSource interface {
	ListWebhookEndpoints(ctx context.Context) ([]store.WebhookEndpoint, error)
	RecordWebhookDelivery(ctx context.Context, d store.WebhookDelivery) (store.WebhookDelivery, error)
	TouchWebhookEndpoint(ctx context.Context, id string, status int, errMsg string) error
}

// Dispatcher fans fleet events out to subscribed HTTP endpoints.
type Dispatcher struct {
	Store  EndpointSource
	HTTP   *http.Client
	Debounce time.Duration // default 30s for model_unavailable / quota_soft storms

	mu       sync.Mutex
	lastFire map[string]time.Time // key = type+"|"+dedupeKey
}

func NewDispatcher(src EndpointSource) *Dispatcher {
	return &Dispatcher{
		Store:    src,
		HTTP:     &http.Client{Timeout: 8 * time.Second},
		Debounce: 30 * time.Second,
		lastFire: map[string]time.Time{},
	}
}

// Emit builds an event and delivers asynchronously to matching endpoints.
func (d *Dispatcher) Emit(ctx context.Context, eventType string, data map[string]any) {
	if d == nil || d.Store == nil || !IsKnownEvent(eventType) {
		return
	}
	if data == nil {
		data = map[string]any{}
	}
	dedupe := dedupeKey(eventType, data)
	if d.shouldDebounce(eventType, dedupe) {
		return
	}
	ev := Event{
		ID:        uuid.NewString(),
		Type:      eventType,
		CreatedAt: time.Now().UTC(),
		Data:      data,
	}
	// Detach from request cancellation so delivery outlives the caller.
	go d.deliverAll(context.Background(), ev)
}

func (d *Dispatcher) shouldDebounce(eventType, dedupe string) bool {
	if eventType == EventNodeDrain {
		return false // every drain is actionable
	}
	win := d.Debounce
	if win <= 0 {
		win = 30 * time.Second
	}
	key := eventType + "|" + dedupe
	now := time.Now()
	d.mu.Lock()
	defer d.mu.Unlock()
	if last, ok := d.lastFire[key]; ok && now.Sub(last) < win {
		return true
	}
	d.lastFire[key] = now
	return false
}

func dedupeKey(eventType string, data map[string]any) string {
	switch eventType {
	case EventModelUnavailable:
		if m, ok := data["model"].(string); ok {
			return m
		}
	case EventQuotaSoft:
		if k, ok := data["key_id"].(string); ok {
			phase, _ := data["phase"].(string)
			return k + "|" + phase
		}
	case EventNodeDrain:
		if s, ok := data["service_id"].(string); ok {
			return s
		}
	}
	return ""
}

func (d *Dispatcher) deliverAll(ctx context.Context, ev Event) {
	endpoints, err := d.Store.ListWebhookEndpoints(ctx)
	if err != nil {
		log.Printf("webhooks: list endpoints: %v", err)
		return
	}
	body, err := json.Marshal(ev)
	if err != nil {
		return
	}
	client := d.HTTP
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	for _, ep := range endpoints {
		if !ep.Enabled || !endpointWants(ep, ev.Type) {
			continue
		}
		d.deliverOne(ctx, client, ep, ev, body)
	}
}

func endpointWants(ep store.WebhookEndpoint, eventType string) bool {
	if len(ep.Events) == 0 {
		return true // empty = all known events
	}
	for _, e := range ep.Events {
		if e == eventType || e == "*" {
			return true
		}
	}
	return false
}

func (d *Dispatcher) deliverOne(ctx context.Context, client *http.Client, ep store.WebhookEndpoint, ev Event, body []byte) {
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep.URL, bytes.NewReader(body))
	if err != nil {
		d.record(ctx, ep, ev, 0, false, err.Error(), start)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "uniflot-webhooks/1")
	req.Header.Set("X-Uniflot-Event", ev.Type)
	req.Header.Set("X-Uniflot-Delivery", ev.ID)
	if ep.Secret != "" {
		req.Header.Set("X-Uniflot-Signature", "sha256="+SignBody(ep.Secret, body))
	}
	resp, err := client.Do(req)
	if err != nil {
		d.record(ctx, ep, ev, 0, false, err.Error(), start)
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	ok := resp.StatusCode >= 200 && resp.StatusCode < 300
	errMsg := ""
	if !ok {
		errMsg = "http " + resp.Status
	}
	d.record(ctx, ep, ev, resp.StatusCode, ok, errMsg, start)
}

func (d *Dispatcher) record(ctx context.Context, ep store.WebhookEndpoint, ev Event, status int, ok bool, errMsg string, start time.Time) {
	_, _ = d.Store.RecordWebhookDelivery(ctx, store.WebhookDelivery{
		EndpointID: ep.ID,
		EventID:    ev.ID,
		EventType:  ev.Type,
		HTTPStatus: status,
		Success:    ok,
		Error:      errMsg,
		DurationMs: int(time.Since(start).Milliseconds()),
	})
	_ = d.Store.TouchWebhookEndpoint(ctx, ep.ID, status, errMsg)
}

// SignBody returns hex HMAC-SHA256 of body with secret.
func SignBody(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// VerifySignature checks X-Uniflot-Signature header value.
func VerifySignature(secret, header string, body []byte) bool {
	header = strings.TrimSpace(header)
	const prefix = "sha256="
	if !strings.HasPrefix(header, prefix) {
		return false
	}
	want, err := hex.DecodeString(strings.TrimPrefix(header, prefix))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return hmac.Equal(want, mac.Sum(nil))
}

// DeliverTest POSTs a synthetic event synchronously (admin test button).
func (d *Dispatcher) DeliverTest(ctx context.Context, ep store.WebhookEndpoint, eventType string) (store.WebhookDelivery, error) {
	if eventType == "" {
		eventType = EventNodeDrain
	}
	if !IsKnownEvent(eventType) {
		eventType = EventNodeDrain
	}
	ev := Event{
		ID:        uuid.NewString(),
		Type:      eventType,
		CreatedAt: time.Now().UTC(),
		Data: map[string]any{
			"test":    true,
			"message": "uniflot webhook test delivery",
		},
	}
	body, err := json.Marshal(ev)
	if err != nil {
		return store.WebhookDelivery{}, err
	}
	client := d.HTTP
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep.URL, bytes.NewReader(body))
	if err != nil {
		return store.WebhookDelivery{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "uniflot-webhooks/1")
	req.Header.Set("X-Uniflot-Event", ev.Type)
	req.Header.Set("X-Uniflot-Delivery", ev.ID)
	if ep.Secret != "" {
		req.Header.Set("X-Uniflot-Signature", "sha256="+SignBody(ep.Secret, body))
	}
	resp, err := client.Do(req)
	del := store.WebhookDelivery{
		EndpointID: ep.ID,
		EventID:    ev.ID,
		EventType:  ev.Type,
		DurationMs: int(time.Since(start).Milliseconds()),
	}
	if err != nil {
		del.Error = err.Error()
		_, _ = d.Store.RecordWebhookDelivery(ctx, del)
		_ = d.Store.TouchWebhookEndpoint(ctx, ep.ID, 0, del.Error)
		return del, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	del.HTTPStatus = resp.StatusCode
	del.Success = resp.StatusCode >= 200 && resp.StatusCode < 300
	if !del.Success {
		del.Error = "http " + resp.Status
	}
	out, _ := d.Store.RecordWebhookDelivery(ctx, del)
	_ = d.Store.TouchWebhookEndpoint(ctx, ep.ID, del.HTTPStatus, del.Error)
	if out.ID != "" {
		return out, nil
	}
	return del, nil
}
