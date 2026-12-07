package router

import (
	"bytes"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/vincenttisseront/uniflot/gateway/internal/auth"
	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

/*
Client opacity helpers (capability profiles / Slice A).

Client API keys must not see farm topology. Operators and console may still see it.

Integration snippets (do not apply here — owned by later slices / other files):

  // openai.go — after WriteOpsHeadersSticky / topology headers, before WriteHeader:
  if !IsOperatorSession(r) {
      ClientOpaqueHeaders(w)
      WriteClientSafeHeaders(w, live.ID) // keeps X-Uniflot-Request only
      // OpenAI SSE passthrough: wrap body so upstream model ids stay opaque
      observed = metrics.NewObservedReader(
          NewRewriteSSEModelReader(resp.Body, req.Model),
      )
      // upstream errors:
      // http.Error(..., SanitizeUpstreamError(msg), ...)
  }

  // proxy.go — WriteOpsHeadersSticky / canary/shadow headers:
  if IsOperatorSession(r) {
      p.WriteOpsHeadersSticky(w, r.Context(), svc, live.ID, sticky)
      // … set X-Uniflot-Canary / Shadow / Upstream-Kind as today
  } else {
      WriteClientSafeHeaders(w, live.ID)
      // do not set OperatorOnlyResponseHeaders
  }
*/

// OperatorOnlyResponseHeaders leak farm topology / placement. They are for
// operator/console sessions only. Opaque client responses must strip or never
// set them. Correlation seat id X-Uniflot-Request is intentionally kept.
var OperatorOnlyResponseHeaders = []string{
	"X-Uniflot-Service",
	"X-Uniflot-Host",
	"X-Uniflot-Upstream-Kind",
	"X-Uniflot-Canary",
	"X-Uniflot-Shadow",
	"X-Uniflot-Desired",
	"X-Uniflot-Admission",
}

// ClientOpaqueHeaders removes operator-only topology headers from the response.
// Call after WriteOpsHeadersSticky (or equivalent) when serving a client API key.
func ClientOpaqueHeaders(w http.ResponseWriter) {
	if w == nil {
		return
	}
	h := w.Header()
	for _, name := range OperatorOnlyResponseHeaders {
		h.Del(name)
	}
}

// WriteClientSafeHeaders ensures opaque clients only receive the correlation seat
// id. Topology headers listed in OperatorOnlyResponseHeaders are stripped.
func WriteClientSafeHeaders(w http.ResponseWriter, requestID string) {
	ClientOpaqueHeaders(w)
	if w == nil {
		return
	}
	if requestID != "" {
		w.Header().Set("X-Uniflot-Request", requestID)
	}
}

// IsOperatorSession reports whether the request may see farm topology.
// True when X-Uniflot-Role is administrateur/operateur, or the path is clearly
// an admin/console chat route. False for Bearer client API keys on /v1/*.
func IsOperatorSession(r *http.Request) bool {
	if r == nil {
		return false
	}
	role := store.Role(strings.TrimSpace(r.Header.Get("X-Uniflot-Role")))
	if role == store.RoleAdmin || role == store.RoleOperator {
		return true
	}
	if sess, ok := auth.SessionFromContext(r.Context()); ok {
		if sess.Role == store.RoleAdmin || sess.Role == store.RoleOperator {
			return true
		}
	}
	if isAdminChatPath(r.URL.Path) {
		return true
	}
	return false
}

func isAdminChatPath(path string) bool {
	path = strings.TrimSuffix(path, "/")
	return path == "/api/admin/chat/completions" ||
		path == "/api/admin/chat/models" ||
		path == "/api/admin/chat/ops" ||
		strings.HasPrefix(path, "/api/admin/chat/")
}

var (
	reHTTPURL   = regexp.MustCompile(`(?i)https?://[^\s"'<>\]]+`)
	reBaseURL   = regexp.MustCompile(`(?i)\bbase_url\b\s*[=:]\s*[^\s"'<>\]]+`)
	reHostPort  = regexp.MustCompile(`\b(?:[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z]{2,}(?::\d{1,5})?\b`)
	reIPv4Port  = regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}(?::\d{1,5})?\b`)
	reDialTCP   = regexp.MustCompile(`(?i)\bdial\s+tcp\s+[^\s]+`)
	reBracketHP = regexp.MustCompile(`\[[^\]]*\]:[0-9]{1,5}`)
)

// SanitizeUpstreamError removes hostnames, URLs, and base_url fragments from
// client-facing upstream error messages so farm topology does not leak.
func SanitizeUpstreamError(msg string) string {
	if msg == "" {
		return msg
	}
	out := msg
	out = reHTTPURL.ReplaceAllString(out, "[redacted]")
	out = reBaseURL.ReplaceAllString(out, "base_url=[redacted]")
	out = reDialTCP.ReplaceAllString(out, "dial tcp [redacted]")
	out = reBracketHP.ReplaceAllString(out, "[redacted]")
	out = reHostPort.ReplaceAllString(out, "[redacted]")
	out = reIPv4Port.ReplaceAllString(out, "[redacted]")
	out = strings.TrimSpace(out)
	if out == "" {
		return "upstream error"
	}
	return out
}

// RewriteOpenAISSEModel sets JSON "model" to logicalModel when the SSE data
// payload is JSON that already contains a model field. Leaves [DONE], non-JSON,
// and unrelated SSE frames unchanged.
func RewriteOpenAISSEModel(chunk []byte, logicalModel string) []byte {
	if logicalModel == "" || len(chunk) == 0 {
		return chunk
	}

	// Preserve leading/trailing whitespace and newlines around the logical line.
	start := 0
	for start < len(chunk) && (chunk[start] == ' ' || chunk[start] == '\t') {
		start++
	}
	end := len(chunk)
	for end > start && (chunk[end-1] == '\n' || chunk[end-1] == '\r' || chunk[end-1] == ' ' || chunk[end-1] == '\t') {
		end--
	}
	if start >= end {
		return chunk
	}

	line := chunk[start:end]
	prefix := ""
	payload := line
	if bytes.HasPrefix(line, []byte("data:")) {
		rest := bytes.TrimSpace(bytes.TrimPrefix(line, []byte("data:")))
		// Prefer canonical "data: " when rewriting.
		prefix = "data: "
		payload = rest
	}

	if bytes.Equal(payload, []byte("[DONE]")) {
		return chunk
	}
	if len(payload) == 0 || payload[0] != '{' {
		return chunk
	}

	var obj map[string]any
	if err := json.Unmarshal(payload, &obj); err != nil {
		return chunk
	}
	if _, ok := obj["model"]; !ok {
		return chunk
	}
	obj["model"] = logicalModel
	rewritten, err := json.Marshal(obj)
	if err != nil {
		return chunk
	}

	var b bytes.Buffer
	b.Grow(start + len(prefix) + len(rewritten) + (len(chunk) - end))
	b.Write(chunk[:start])
	if prefix != "" {
		b.WriteString(prefix)
	}
	b.Write(rewritten)
	b.Write(chunk[end:])
	return b.Bytes()
}
