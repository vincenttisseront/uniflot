package httputil

import (
	"crypto/tls"
	"net/http"
	"testing"
)

func TestClientForServiceNoSkip(t *testing.T) {
	base := &http.Client{Timeout: 5}
	c, err := ClientForService(base, false)
	if err != nil {
		t.Fatal(err)
	}
	if c != base {
		t.Fatal("expected same client when skip=false")
	}
}

func TestClientForServiceSkipGated(t *testing.T) {
	AllowInsecureUpstreamTLS = false
	t.Cleanup(func() { AllowInsecureUpstreamTLS = false })
	_, err := ClientForService(http.DefaultClient, true)
	if err == nil {
		t.Fatal("expected error when insecure not allowed")
	}
}

func TestClientForServiceSkipAllowed(t *testing.T) {
	AllowInsecureUpstreamTLS = true
	t.Cleanup(func() { AllowInsecureUpstreamTLS = false })
	c, err := ClientForService(&http.Client{}, true)
	if err != nil {
		t.Fatal(err)
	}
	tr, ok := c.Transport.(*http.Transport)
	if !ok || tr.TLSClientConfig == nil || !tr.TLSClientConfig.InsecureSkipVerify {
		t.Fatalf("expected InsecureSkipVerify transport, got %#v", c.Transport)
	}
	if tr.TLSClientConfig.MinVersion < tls.VersionTLS12 {
		t.Fatal("expected TLS 1.2+")
	}
}
