package httputil

import (
	"crypto/tls"
	"fmt"
	"net/http"
	"time"
)

// AllowInsecureUpstreamTLS gates services.tls_skip_verify (lab/demo only).
// Set from config: DEMO_MODE or ALLOW_INSECURE_UPSTREAM_TLS=true.
var AllowInsecureUpstreamTLS bool

// ClientForService returns base unchanged, or a clone with InsecureSkipVerify when skip is set.
// If skip is requested but AllowInsecureUpstreamTLS is false, returns an error (never silently skips).
func ClientForService(base *http.Client, skip bool) (*http.Client, error) {
	if !skip {
		if base != nil {
			return base, nil
		}
		return http.DefaultClient, nil
	}
	if !AllowInsecureUpstreamTLS {
		return nil, fmt.Errorf("upstream TLS skip verify refused (set DEMO_MODE or ALLOW_INSECURE_UPSTREAM_TLS=true for lab only)")
	}
	timeout := time.Duration(0)
	if base != nil {
		timeout = base.Timeout
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, //nolint:gosec // gated by AllowInsecureUpstreamTLS
	}
	return &http.Client{Timeout: timeout, Transport: tr}, nil
}
