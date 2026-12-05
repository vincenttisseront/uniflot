package trace

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResolvePrefersInboundRequestID(t *testing.T) {
	h := http.Header{}
	h.Set("X-Request-Id", "client-abc")
	h.Set("traceparent", "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01")
	h.Set("tracestate", "congo=t61rcWkgMzE")
	info := Resolve(h, "fallback")
	if info.RequestID != "client-abc" {
		t.Fatalf("request id %q", info.RequestID)
	}
	if info.Traceparent == "" || info.Tracestate == "" {
		t.Fatalf("trace headers missing: %+v", info)
	}
}

func TestResolveFallbackAndGenerate(t *testing.T) {
	info := Resolve(http.Header{}, "seat-1")
	if info.RequestID != "seat-1" {
		t.Fatalf("want fallback, got %q", info.RequestID)
	}
	info2 := Resolve(http.Header{}, "")
	if info2.RequestID == "" {
		t.Fatal("expected generated uuid")
	}
}

func TestApplyUpstreamAndCorrelation(t *testing.T) {
	info := Info{RequestID: "rid", Traceparent: "tp", Tracestate: "ts"}
	dst := http.Header{}
	ApplyUpstream(dst, info)
	if dst.Get(HeaderRequestID) != "rid" || dst.Get(HeaderTraceparent) != "tp" {
		t.Fatalf("upstream headers: %v", dst)
	}
	ctx := WithInfo(context.Background(), info)
	if CorrelationID(ctx, "seat") != "rid" {
		t.Fatal("correlation should prefer context")
	}
	if CorrelationID(context.Background(), "seat") != "seat" {
		t.Fatal("correlation fallback")
	}
}

func TestMiddlewareEchoesRequestID(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := FromContext(r.Context())
		if info.RequestID != "from-client" {
			t.Fatalf("ctx id %q", info.RequestID)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Request-Id", "from-client")
	Middleware(inner).ServeHTTP(rr, req)
	if rr.Header().Get("X-Request-Id") != "from-client" {
		t.Fatalf("echo %q", rr.Header().Get("X-Request-Id"))
	}
}
