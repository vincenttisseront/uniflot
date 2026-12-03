package store

import "time"

type DesiredState string

const (
	DesiredAdmitting   DesiredState = "admitting"
	DesiredMaintenance DesiredState = "maintenance"
)

type HealthStatus string

const (
	HealthUnknown     HealthStatus = "unknown"
	HealthHealthy     HealthStatus = "healthy"
	HealthUnhealthy   HealthStatus = "unhealthy"
	HealthAuthRefused HealthStatus = "auth_refused"
	HealthRateLimited HealthStatus = "rate_limited"
)

type AdmissionState string

const (
	AdmissionAdmitting AdmissionState = "admitting"
	AdmissionDraining  AdmissionState = "draining"
	AdmissionClosed    AdmissionState = "closed"
)

type RoutingPolicy string

const (
	PolicyMinLoad  RoutingPolicy = "min_load"
	PolicyPriority RoutingPolicy = "priority"
	PolicyWeighted RoutingPolicy = "weighted"
)

type KeyScope string

const (
	ScopeFleet  KeyScope = "fleet"
	ScopeModels KeyScope = "models"
)

type Host struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

type CapacityGroup struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Capacity int       `json:"capacity"`
	CreatedAt time.Time `json:"created_at"`
}

type Service struct {
	ID                   string       `json:"id"`
	HostID               *string      `json:"host_id,omitempty"`
	Name                 string       `json:"name"`
	Kind                 string       `json:"kind"`
	BaseURL              string       `json:"base_url"`
	AuthHeaderName       string       `json:"auth_header_name"`
	AuthHeaderType       string       `json:"auth_header_type"`
	UpstreamToken        string       `json:"-"`
	Capacity             int          `json:"capacity"`
	CapacityGroupID      *string      `json:"capacity_group_id,omitempty"`
	Weight               int          `json:"weight"`
	Priority             int          `json:"priority"`
	DesiredState         DesiredState `json:"desired_state"`
	Health               HealthStatus `json:"health"`
	LastProbeAt          *time.Time   `json:"last_probe_at,omitempty"`
	LastProbeDetail      string       `json:"last_probe_detail,omitempty"`
	SuspendedUntil       *time.Time   `json:"suspended_until,omitempty"`
	ConsecutiveFailures  int          `json:"consecutive_failures"`
	MCPProtocolVersion   string       `json:"mcp_protocol_version,omitempty"`
	CreatedAt            time.Time    `json:"created_at"`
}

type ModelReplica struct {
	ID           string     `json:"id"`
	ServiceID    string     `json:"service_id"`
	PublicName   string     `json:"public_name"`
	UpstreamName string     `json:"upstream_name"`
	Digest       string     `json:"digest,omitempty"`
	Engine       string     `json:"engine"`
	IdentityKey  string     `json:"identity_key"`
	LastSeenAt   time.Time  `json:"last_seen_at"`
	StaleAfter   *time.Time `json:"stale_after,omitempty"`
}

type Operation struct {
	ID        string    `json:"id"`
	ServiceID string    `json:"service_id"`
	Action    string    `json:"action"`
	Operator  string    `json:"operator"`
	Result    string    `json:"result"`
	Detail    string    `json:"detail,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type ActiveRequest struct {
	ID          string    `json:"id"`
	ServiceID   string    `json:"service_id"`
	PublicModel string    `json:"public_model"`
	Phase       string    `json:"phase"`
	StartedAt   time.Time `json:"started_at"`
}

type FleetSettings struct {
	ID                  string        `json:"id"`
	RoutingPolicy       RoutingPolicy `json:"routing_policy"`
	InventoryTTLSeconds int           `json:"inventory_ttl_seconds"`
	QueueWaitMs         int           `json:"queue_wait_ms"`
	QueueMax            int           `json:"queue_max"`
	UpdatedAt           time.Time     `json:"updated_at"`
}

type ModelRoutingOverride struct {
	PublicName    string        `json:"public_name"`
	RoutingPolicy RoutingPolicy `json:"routing_policy"`
	UpdatedAt     time.Time     `json:"updated_at"`
}

type ClientKey struct {
	ID               string    `json:"id"`
	Label            string    `json:"label"`
	KeyValue         string    `json:"-"`
	Scope            KeyScope  `json:"scope"`
	AllowedModels    []string  `json:"allowed_models"`
	AllowedServices  []string  `json:"allowed_services"` // MCP services; empty + non-fleet = denied
	CreatedAt        time.Time `json:"created_at"`
}

// InventoryTTL documents the default retention of a last-known upstream inventory
// when a sync fails partially. Overridable via fleet_settings.inventory_ttl_seconds.
const DefaultInventoryTTLSeconds = 300
