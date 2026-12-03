package store

import "time"

type DesiredState string

const (
	DesiredAdmitting DesiredState = "admitting"
	DesiredMaintenance DesiredState = "maintenance"
)

type HealthStatus string

const (
	HealthUnknown HealthStatus = "unknown"
	HealthHealthy HealthStatus = "healthy"
	HealthUnhealthy HealthStatus = "unhealthy"
	HealthAuthRefused HealthStatus = "auth_refused"
)

type AdmissionState string

const (
	AdmissionAdmitting AdmissionState = "admitting"
	AdmissionDraining  AdmissionState = "draining"
	AdmissionClosed    AdmissionState = "closed"
)

type Host struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

type Service struct {
	ID              string       `json:"id"`
	HostID          *string      `json:"host_id,omitempty"`
	Name            string       `json:"name"`
	Kind            string       `json:"kind"`
	BaseURL         string       `json:"base_url"`
	AuthHeaderName  string       `json:"auth_header_name"`
	AuthHeaderType  string       `json:"auth_header_type"`
	UpstreamToken   string       `json:"-"`
	Capacity        int          `json:"capacity"`
	DesiredState    DesiredState `json:"desired_state"`
	Health          HealthStatus `json:"health"`
	LastProbeAt     *time.Time   `json:"last_probe_at,omitempty"`
	LastProbeDetail string       `json:"last_probe_detail,omitempty"`
	CreatedAt       time.Time    `json:"created_at"`
}

type ModelReplica struct {
	ID          string    `json:"id"`
	ServiceID   string    `json:"service_id"`
	PublicName  string    `json:"public_name"`
	UpstreamName string   `json:"upstream_name"`
	Digest      string    `json:"digest,omitempty"`
	LastSeenAt  time.Time `json:"last_seen_at"`
}

type Operation struct {
	ID         string    `json:"id"`
	ServiceID  string    `json:"service_id"`
	Action     string    `json:"action"`
	Operator   string    `json:"operator"`
	Result     string    `json:"result"`
	Detail     string    `json:"detail,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

type ActiveRequest struct {
	ID         string    `json:"id"`
	ServiceID  string    `json:"service_id"`
	PublicModel string   `json:"public_model"`
	Phase      string    `json:"phase"`
	StartedAt  time.Time `json:"started_at"`
}
