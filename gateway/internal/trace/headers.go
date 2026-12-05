// Package trace resolves and propagates client request IDs and W3C trace context (lot 18).
package trace

import (
	"context"
	"net/http"

	"github.com/google/uuid"
)

const (
	HeaderRequestID   = "X-Request-Id"
	HeaderTraceparent = "traceparent"
	HeaderTracestate  = "tracestate"
)

// Info holds the resolved request correlation headers for one inbound call.
type Info struct {
	RequestID   string
	Traceparent string
	Tracestate  string
}

type ctxKey struct{}

// Resolve picks X-Request-Id (or X-Request-ID) from inbound headers.
// When missing, fallback is used; when that is also empty a UUID is generated.
// traceparent / tracestate are copied when present (never synthesized).
func Resolve(h http.Header, fallback string) Info {
	info := Info{
		RequestID:   firstNonEmpty(h.Get(HeaderRequestID), h.Get("X-Request-ID")),
		Traceparent: h.Get(HeaderTraceparent),
		Tracestate:  h.Get(HeaderTracestate),
	}
	if info.RequestID == "" {
		info.RequestID = fallback
	}
	if info.RequestID == "" {
		info.RequestID = uuid.NewString()
	}
	return info
}

// WithInfo stores Info on the request context.
func WithInfo(ctx context.Context, info Info) context.Context {
	return context.WithValue(ctx, ctxKey{}, info)
}

// FromContext returns Info previously stored with WithInfo (zero value if absent).
func FromContext(ctx context.Context) Info {
	v, _ := ctx.Value(ctxKey{}).(Info)
	return v
}

// CorrelationID prefers the client/gateway request id from context, else fallback
// (typically the seat LiveRequest.ID / X-Uniflot-Request).
func CorrelationID(ctx context.Context, fallback string) string {
	if id := FromContext(ctx).RequestID; id != "" {
		return id
	}
	return fallback
}

// ApplyUpstream copies request-id and W3C trace headers onto an upstream request.
func ApplyUpstream(dst http.Header, info Info) {
	if info.RequestID != "" {
		dst.Set(HeaderRequestID, info.RequestID)
	}
	if info.Traceparent != "" {
		dst.Set(HeaderTraceparent, info.Traceparent)
	}
	if info.Tracestate != "" {
		dst.Set(HeaderTracestate, info.Tracestate)
	}
}

// ApplyUpstreamFromContext is ApplyUpstream using context-stored Info.
func ApplyUpstreamFromContext(ctx context.Context, dst http.Header) {
	ApplyUpstream(dst, FromContext(ctx))
}

// WriteResponse echoes X-Request-Id (and inbound traceparent/tracestate) to the client.
func WriteResponse(w http.ResponseWriter, info Info) {
	if info.RequestID != "" {
		w.Header().Set(HeaderRequestID, info.RequestID)
	}
	if info.Traceparent != "" {
		w.Header().Set(HeaderTraceparent, info.Traceparent)
	}
	if info.Tracestate != "" {
		w.Header().Set(HeaderTracestate, info.Tracestate)
	}
}

// Middleware resolves inbound headers, stores them on the context, and echoes X-Request-Id.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := Resolve(r.Header, "")
		WriteResponse(w, info)
		next.ServeHTTP(w, r.WithContext(WithInfo(r.Context(), info)))
	})
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
