package router

import (
	"net/http"
	"strings"
	"time"
)

// PriorityClass distinguishes interactive VIP traffic from batch/indexation work.
type PriorityClass int

const (
	PriorityVIP   PriorityClass = 0
	PriorityBatch PriorityClass = 1
)

const (
	PriorityHeaderVIP   = "vip"
	PriorityHeaderBatch = "batch"
)

// ParsePriorityClass reads X-Uniflot-Priority (vip|interactive|batch). Default: VIP.
func ParsePriorityClass(r *http.Request) PriorityClass {
	if r == nil {
		return PriorityVIP
	}
	raw := strings.TrimSpace(strings.ToLower(r.Header.Get("X-Uniflot-Priority")))
	switch raw {
	case "batch", "background", "low":
		return PriorityBatch
	case "vip", "interactive", "high", "":
		return PriorityVIP
	default:
		return PriorityVIP
	}
}

func (c PriorityClass) String() string {
	if c == PriorityBatch {
		return PriorityHeaderBatch
	}
	return PriorityHeaderVIP
}

func (c PriorityClass) HeaderValue() string {
	return c.String()
}

// SoftLimitsPolicy configures soft RPM waits and VIP/batch queue waits (lot 14 #8).
type SoftLimitsPolicy struct {
	Enabled              bool
	SoftRPMWaitMs        int
	PriorityQueueEnabled bool
	QueueWaitVIPMs       int
	QueueWaitBatchMs     int
}

func normalizeSoftLimitsPolicy(p SoftLimitsPolicy) SoftLimitsPolicy {
	if p.SoftRPMWaitMs < 0 {
		p.SoftRPMWaitMs = 0
	}
	if p.QueueWaitVIPMs < 0 {
		p.QueueWaitVIPMs = 0
	}
	if p.QueueWaitBatchMs < 0 {
		p.QueueWaitBatchMs = 0
	}
	return p
}

func (p SoftLimitsPolicy) SoftRPMWait() time.Duration {
	if p.SoftRPMWaitMs <= 0 {
		return 60 * time.Second
	}
	return time.Duration(p.SoftRPMWaitMs) * time.Millisecond
}
