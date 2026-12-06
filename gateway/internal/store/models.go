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
	PolicyVRAMLoad RoutingPolicy = "vram_load"
)

type KeyScope string

const (
	ScopeFleet  KeyScope = "fleet"
	ScopeGroup  KeyScope = "group"
	ScopeModels KeyScope = "models"
)

type KeyStatus string

const (
	KeyActive    KeyStatus = "active"
	KeySuspended KeyStatus = "suspended"
	KeyRevoked   KeyStatus = "revoked"
)

type Role string

const (
	RoleAdmin    Role = "administrateur"
	RoleOperator Role = "operateur"
	RoleChat     Role = "utilisateur_chat"
)

type Host struct {
	ID                    string     `json:"id"`
	Name                  string     `json:"name"`
	AgentBaseURL          string     `json:"agent_base_url,omitempty"`
	AgentToken            string     `json:"-"`
	AgentTLSSkipVerify    bool       `json:"agent_tls_skip_verify,omitempty"`
	AgentVersion          string     `json:"agent_version,omitempty"`
	AgentDeclaredCapacity int        `json:"agent_declared_capacity,omitempty"`
	AgentHeartbeatAt      *time.Time `json:"agent_heartbeat_at,omitempty"`
	AgentLastError        string     `json:"agent_last_error,omitempty"`
	CPUModel              string     `json:"cpu_model,omitempty"`
	CPUCores              int        `json:"cpu_cores,omitempty"`
	GPUSummary            string     `json:"gpu_summary,omitempty"`
	GPUDriver             string     `json:"gpu_driver,omitempty"`
	GPUVRAMMB             int        `json:"gpu_vram_mb,omitempty"`
	GPUVRAMFreeMB         int        `json:"gpu_vram_free_mb,omitempty"`
	InventoryUpdatedAt    *time.Time `json:"inventory_updated_at,omitempty"`
	Fingerprint           string     `json:"fingerprint,omitempty"`
	LabelsJSON            string     `json:"labels_json,omitempty"`
	Quarantined           bool       `json:"quarantined,omitempty"`
	QuarantineReason      string     `json:"quarantine_reason,omitempty"`
	DesiredConfigJSON     string     `json:"desired_config_json,omitempty"`
	ObservedConfigJSON    string     `json:"observed_config_json,omitempty"`
	DriftJSON             string     `json:"drift_json,omitempty"`
	HealthScore           int        `json:"health_score,omitempty"`
	GPUVendor             string     `json:"gpu_vendor,omitempty"`
	GPUProfileJSON        string     `json:"gpu_profile_json,omitempty"`
	SuggestedCapacity     int        `json:"suggested_capacity,omitempty"`
	TLSFingerprint        string     `json:"tls_fingerprint,omitempty"`
	ManagementMode        string     `json:"management_mode,omitempty"` // agent | ssh
	SSHHost               string     `json:"ssh_host,omitempty"`
	SSHPort               int        `json:"ssh_port,omitempty"`
	SSHUser               string     `json:"ssh_user,omitempty"`
	SSHAuthMode           string     `json:"ssh_auth_mode,omitempty"` // password | key
	SSHPassword           string     `json:"-"`
	SSHPrivateKey         string     `json:"-"`
	SSHLastError          string     `json:"ssh_last_error,omitempty"`
	SSHLastOKAt           *time.Time `json:"ssh_last_ok_at,omitempty"`
	SSHConfigured         bool       `json:"ssh_configured,omitempty"`
	CreatedAt             time.Time  `json:"created_at"`
}

type HostAgentSnapshot struct {
	Version            string
	DeclaredCapacity   int
	HeartbeatAt        *time.Time
	LastError          string
	CPUModel           string
	CPUCores           int
	GPUSummary         string
	GPUDriver          string
	GPUVRAMMB          int
	GPUVRAMFreeMB      int
	InventoryUpdatedAt *time.Time
	Fingerprint        string
	GPUVendor          string
	GPUProfileJSON     string
	SuggestedCapacity  int
	ObservedConfigJSON string
	DriftJSON          string
	HealthScore        int
}

type CapacityGroup struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Capacity  int       `json:"capacity"`
	CreatedAt time.Time `json:"created_at"`
}

type Service struct {
	ID                  string       `json:"id"`
	HostID              *string      `json:"host_id,omitempty"`
	Name                string       `json:"name"`
	Kind                string       `json:"kind"`
	BaseURL             string       `json:"base_url"`
	AuthHeaderName      string       `json:"auth_header_name"`
	AuthHeaderType      string       `json:"auth_header_type"`
	UpstreamToken       string       `json:"-"`
	TLSSkipVerify       bool         `json:"tls_skip_verify,omitempty"`
	Capacity            int          `json:"capacity"`
	CapacityGroupID     *string      `json:"capacity_group_id,omitempty"`
	Weight              int          `json:"weight"`
	Priority            int          `json:"priority"`
	DesiredState        DesiredState `json:"desired_state"`
	Health              HealthStatus `json:"health"`
	LastProbeAt         *time.Time   `json:"last_probe_at,omitempty"`
	LastProbeDetail     string       `json:"last_probe_detail,omitempty"`
	SuspendedUntil      *time.Time   `json:"suspended_until,omitempty"`
	ConsecutiveFailures int          `json:"consecutive_failures"`
	MCPProtocolVersion  string       `json:"mcp_protocol_version,omitempty"`
	AgentServiceName    string       `json:"agent_service_name,omitempty"` // empty → service.Name
	CreatedAt           time.Time    `json:"created_at"`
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

type ContextMode string

const (
	ContextOff     ContextMode = "off"
	ContextSliding ContextMode = "sliding"
	ContextSummary ContextMode = "summary"
)

type FleetSettings struct {
	ID                  string        `json:"id"`
	RoutingPolicy       RoutingPolicy `json:"routing_policy"`
	InventoryTTLSeconds int           `json:"inventory_ttl_seconds"`
	QueueWaitMs         int           `json:"queue_wait_ms"`
	QueueMax            int           `json:"queue_max"`
	StickyEnabled       bool          `json:"sticky_enabled"`
	StickyTTLSeconds    int           `json:"sticky_ttl_seconds"`
	WarmPoolEnabled     bool          `json:"warm_pool_enabled"`
	WarmPoolSize        int           `json:"warm_pool_size"`
	WarmKeepAlive       string        `json:"warm_keep_alive"`
	ContextMode             ContextMode `json:"context_mode"`
	ContextMaxTokens        int         `json:"context_max_tokens"`
	StreamCoalesceMs        int         `json:"stream_coalesce_ms"`
	StreamCoalesceMaxBytes  int         `json:"stream_coalesce_max_bytes"`
	StreamWriteTimeoutMs    int         `json:"stream_write_timeout_ms"`
	EmbedBatchMax           int         `json:"embed_batch_max"`
	EmbedBatchConcurrency   int         `json:"embed_batch_concurrency"`
	ResponseCacheEnabled    bool        `json:"response_cache_enabled"`
	ResponseCacheTTLSeconds int         `json:"response_cache_ttl_seconds"`
	ResponseCacheMaxEntries int         `json:"response_cache_max_entries"`
	SoftLimitsEnabled       bool        `json:"soft_limits_enabled"`
	SoftRPMWaitMs           int         `json:"soft_rpm_wait_ms"`
	PriorityQueueEnabled    bool        `json:"priority_queue_enabled"`
	QueueWaitVIPMs          int         `json:"queue_wait_vip_ms"`
	QueueWaitBatchMs        int         `json:"queue_wait_batch_ms"`
	MetricsEnabled          bool        `json:"metrics_enabled"`
	MetricsSampleSize       int         `json:"metrics_sample_size"`
	UpdatedAt               time.Time   `json:"updated_at"`
}

// WarmPin keeps a model resident (hot) on a given Ollama service.
type WarmPin struct {
	ID           string    `json:"id"`
	ServiceID    string    `json:"service_id"`
	UpstreamName string    `json:"upstream_name"`
	PinnedBy     string    `json:"pinned_by,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

type ModelRoutingOverride struct {
	PublicName    string        `json:"public_name"`
	RoutingPolicy RoutingPolicy `json:"routing_policy"`
	UpdatedAt     time.Time     `json:"updated_at"`
}

type ClientKey struct {
	ID              string     `json:"id"`
	Label           string     `json:"label"`
	KeyValue        string     `json:"-"`
	Fingerprint     string     `json:"fingerprint"`
	Scope           KeyScope   `json:"scope"`
	Status          KeyStatus  `json:"status"`
	RPMLimit        int        `json:"rpm_limit"`
	AllowedModels   []string   `json:"allowed_models"`
	AllowedServices []string   `json:"allowed_services"` // MCP services; empty + non-fleet = denied
	AllowedTools    []string   `json:"allowed_tools"`    // MCP tool names or aliases; empty = allow tools from allowed services
	AllowedGroups   []string   `json:"allowed_groups"`   // capacity group names / ids for scope=group
	AllowedCIDRs    []string   `json:"allowed_cidrs"`    // trusted client IPs or CIDR ranges
	AllowedWindows  []string   `json:"allowed_windows"`  // UTC windows, e.g. mon-fri@08:00-18:00
	SuspendedAt     *time.Time `json:"suspended_at,omitempty"`
	RevokedAt       *time.Time `json:"revoked_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type OIDCRoleMapping struct {
	ID        string    `json:"id"`
	GroupName string    `json:"group_name"`
	Role      Role      `json:"role"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type LocalUser struct {
	ID           string    `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"`
	Role         Role      `json:"role"`
	Enabled      bool      `json:"enabled"`
	Emergency    bool      `json:"emergency"`
	CreatedAt    time.Time `json:"created_at"`
}

type AuditEvent struct {
	ID            string    `json:"id"`
	CreatedAt     time.Time `json:"created_at"`
	Actor         string    `json:"actor"`
	Role          string    `json:"role"`
	Action        string    `json:"action"`
	TargetType    string    `json:"target_type"`
	TargetID      string    `json:"target_id"`
	Result        string    `json:"result"`
	Detail        string    `json:"detail,omitempty"`
	CorrelationID string    `json:"correlation_id,omitempty"`
}

type MCPToolCall struct {
	ID             string    `json:"id"`
	CreatedAt      time.Time `json:"created_at"`
	KeyID          string    `json:"key_id"`
	KeyLabel       string    `json:"key_label"`
	ToolName       string    `json:"tool_name"`
	BackendService string    `json:"backend_service"`
	BackendTool    string    `json:"backend_tool"`
	Result         string    `json:"result"`
	DurationMs     int       `json:"duration_ms"`
	ArgsRedacted   string    `json:"args_redacted"`
	CorrelationID  string    `json:"correlation_id,omitempty"`
}

type RefusalEvent struct {
	ID            string    `json:"id"`
	CreatedAt     time.Time `json:"created_at"`
	Kind          string    `json:"kind"` // client_quota | fleet_saturated | queue_full | suspended_key | revoked_key
	Reason        string    `json:"reason"`
	KeyID         string    `json:"key_id"`
	KeyLabel      string    `json:"key_label"`
	PublicModel   string    `json:"public_model"`
	ServiceID     string    `json:"service_id"`
	HostName      string    `json:"host_name"`
	HTTPStatus    int       `json:"http_status"`
	CorrelationID string    `json:"correlation_id"`
}

// InventoryTTL documents the default retention of a last-known upstream inventory
// when a sync fails partially. Overridable via fleet_settings.inventory_ttl_seconds.
const DefaultInventoryTTLSeconds = 300

// ShadowRoute duplicates a % of traffic to a candidate node without exposing its response.
type ShadowRoute struct {
	ID                 string    `json:"id"`
	PublicModel        string    `json:"public_model"`
	Enabled            bool      `json:"enabled"`
	Percent            int       `json:"percent"` // 0–100
	CandidateServiceID string    `json:"candidate_service_id"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// CanaryRoute sends a % of requests for a public model to a new upstream revision.
type CanaryRoute struct {
	ID                 string    `json:"id"`
	PublicModel        string    `json:"public_model"`
	Enabled            bool      `json:"enabled"`
	Percent            int       `json:"percent"` // typically 5–10
	CanaryServiceID    string    `json:"canary_service_id"`
	CanaryUpstreamName string    `json:"canary_upstream_name"`
	DualPathEnabled    bool      `json:"dual_path_enabled"`  // lot 15: measure A/B before switch
	DualPathPercent    int       `json:"dual_path_percent"`  // % of baseline reqs that also probe canary
	UpdatedAt          time.Time `json:"updated_at"`
}

// ShadowOutcome records primary vs shadow status/latency for ops.
type ShadowOutcome struct {
	ID               string    `json:"id"`
	CreatedAt        time.Time `json:"created_at"`
	PublicModel      string    `json:"public_model"`
	PrimaryServiceID string    `json:"primary_service_id"`
	ShadowServiceID  string    `json:"shadow_service_id"`
	CorrelationID    string    `json:"correlation_id"`
	PrimaryStatus    int       `json:"primary_status"`
	ShadowStatus     int       `json:"shadow_status"`
	PrimaryLatencyMs int       `json:"primary_latency_ms"`
	ShadowLatencyMs  int       `json:"shadow_latency_ms"`
	Divergent        bool      `json:"divergent"`
	ShadowError      string    `json:"shadow_error,omitempty"`
	Detail           string    `json:"detail,omitempty"`
}

// CanaryOutcome records whether a request hit the canary revision and its result.
type CanaryOutcome struct {
	ID            string    `json:"id"`
	CreatedAt     time.Time `json:"created_at"`
	PublicModel   string    `json:"public_model"`
	Canary        bool      `json:"canary"`
	ServiceID     string    `json:"service_id"`
	UpstreamName  string    `json:"upstream_name"`
	CorrelationID string    `json:"correlation_id"`
	HTTPStatus    int       `json:"http_status"`
	LatencyMs     int       `json:"latency_ms"`
	Error         string    `json:"error,omitempty"`
	Detail        string    `json:"detail,omitempty"`
}

// CanaryPerfOutcome records dual-path baseline vs canary latency before promotion.
type CanaryPerfOutcome struct {
	ID                 string    `json:"id"`
	CreatedAt          time.Time `json:"created_at"`
	PublicModel        string    `json:"public_model"`
	BaselineServiceID  string    `json:"baseline_service_id"`
	CanaryServiceID    string    `json:"canary_service_id"`
	CanaryUpstreamName string    `json:"canary_upstream_name"`
	CorrelationID      string    `json:"correlation_id"`
	BaselineStatus     int       `json:"baseline_status"`
	CanaryStatus       int       `json:"canary_status"`
	BaselineLatencyMs  int       `json:"baseline_latency_ms"`
	CanaryLatencyMs    int       `json:"canary_latency_ms"`
	GapMs              int       `json:"gap_ms"` // canary - baseline (positive = canary slower)
	CanaryError        string    `json:"canary_error,omitempty"`
	Detail             string    `json:"detail,omitempty"`
}

// WebhookEndpoint is a CI/agent HTTPS subscriber for fleet events (lot 17).
type WebhookEndpoint struct {
	ID              string     `json:"id"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	Label           string     `json:"label"`
	URL             string     `json:"url"`
	Secret          string     `json:"secret,omitempty"` // HMAC shared secret; omitted in list views when redacted
	Events          []string   `json:"events"`           // empty = all known events
	Enabled         bool       `json:"enabled"`
	LastStatus      int        `json:"last_status"`
	LastError       string     `json:"last_error,omitempty"`
	LastDeliveredAt *time.Time `json:"last_delivered_at,omitempty"`
}

// WebhookDelivery is a single outbound attempt (audit for ops).
type WebhookDelivery struct {
	ID         string    `json:"id"`
	CreatedAt  time.Time `json:"created_at"`
	EndpointID string    `json:"endpoint_id"`
	EventID    string    `json:"event_id"`
	EventType  string    `json:"event_type"`
	HTTPStatus int       `json:"http_status"`
	Success    bool      `json:"success"`
	Error      string    `json:"error,omitempty"`
	DurationMs int       `json:"duration_ms"`
}
