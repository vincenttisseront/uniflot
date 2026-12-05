package webhooks

import "time"

// Fleet webhook event types (lot 17 #13) for CI / agents.
const (
	EventNodeDrain        = "node_drain"
	EventModelUnavailable = "model_unavailable"
	EventQuotaSoft        = "quota_soft"
)

// KnownEvents is the allow-list for endpoint subscriptions.
var KnownEvents = []string{
	EventNodeDrain,
	EventModelUnavailable,
	EventQuotaSoft,
}

func IsKnownEvent(t string) bool {
	switch t {
	case EventNodeDrain, EventModelUnavailable, EventQuotaSoft:
		return true
	default:
		return false
	}
}

// Event is the JSON body POSTed to subscriber URLs.
type Event struct {
	ID        string         `json:"id"`
	Type      string         `json:"type"`
	CreatedAt time.Time      `json:"created_at"`
	Data      map[string]any `json:"data"`
}
