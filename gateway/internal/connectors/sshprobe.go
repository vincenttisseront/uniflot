package connectors

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/vincenttisseront/uniflot/gateway/internal/store"
)

// Allowed local probe ports for SSH health checks (no free-form shell).
var allowedProbePorts = map[int]bool{
	11434: true, // ollama
	8000:  true, // vllm
	8080:  true, // llama.cpp / tgi
}

// SSHLocalProbe is the result of curling a local LLM endpoint over SSH.
type SSHLocalProbe struct {
	OK          bool
	Detail      string
	BindHint    string
	TagsJSON    string
	Models      []store.ModelReplica
	LocalOnly   bool // listens on loopback only
	NetworkFail bool
}

// ProbePathForKind returns the health path used for a service kind.
func ProbePathForKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "ollama", "":
		return "/api/tags"
	default:
		return "/v1/models"
	}
}

// PortFromBaseURL extracts the TCP port from a service base URL.
func PortFromBaseURL(baseURL string, fallback int) int {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Host == "" {
		return fallback
	}
	_, portStr, err := net.SplitHostPort(u.Host)
	if err != nil {
		// host without port
		if u.Scheme == "https" {
			return 443
		}
		return fallback
	}
	p, err := strconv.Atoi(portStr)
	if err != nil || p <= 0 {
		return fallback
	}
	return p
}

// SSHProbeScript builds an allow-listed remote probe script for a fixed port+path.
func SSHProbeScript(port int, path string) (string, error) {
	if !allowedProbePorts[port] {
		return "", fmt.Errorf("port local non autorisé pour sonde SSH: %d", port)
	}
	path = strings.TrimSpace(path)
	if path != "/api/tags" && path != "/v1/models" {
		return "", fmt.Errorf("chemin de sonde non autorisé: %s", path)
	}
	return fmt.Sprintf(`bash -s <<'UNIFLOT_PROBE'
PORT=%d
PATH_SUFFIX='%s'
BIND=$(ss -lnt 2>/dev/null | awk -v p=":$PORT" 'index($4,p)>0 {print $4; exit}')
[ -z "$BIND" ] && BIND=$(ss -lnt 2>/dev/null | grep -E ":$PORT\\b" | awk '{print $4; exit}')
[ -n "$BIND" ] && echo "BIND=$BIND"
BODY=$(curl -sf --max-time 5 "http://127.0.0.1:${PORT}${PATH_SUFFIX}" 2>/dev/null | head -c 12000)
RC=$?
echo "CURL_RC=$RC"
if [ -n "$BODY" ]; then
  echo "TAGS_JSON=$BODY"
  echo "LOCAL_OK=1"
else
  echo "LOCAL_OK=0"
fi
echo "UNIFLOT_PROBE_DONE=1"
UNIFLOT_PROBE`, port, path), nil
}

// ParseSSHProbe turns SSHProbeScript output into a structured result.
func ParseSSHProbe(raw string, svcID, engine string) SSHLocalProbe {
	out := SSHLocalProbe{NetworkFail: true, Detail: "sonde SSH locale sans réponse"}
	var bind, tags string
	localOK := false
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.Contains(line, "=") {
			continue
		}
		k, v, _ := strings.Cut(line, "=")
		switch k {
		case "BIND":
			bind = strings.TrimSpace(v)
			out.BindHint = bind
		case "LOCAL_OK":
			localOK = v == "1"
		case "TAGS_JSON":
			tags = v
		}
	}
	out.TagsJSON = tags
	if bind != "" && (strings.HasPrefix(bind, "127.0.0.1:") || strings.HasPrefix(bind, "[::1]:") || strings.HasPrefix(bind, "localhost:")) {
		out.LocalOnly = true
	}
	if !localOK || strings.TrimSpace(tags) == "" {
		if bind != "" && out.LocalOnly {
			out.Detail = "écoute locale détectée (" + bind + ") mais API HTTP locale sans payload"
		} else if bind == "" {
			out.Detail = "port local fermé ou API sans réponse"
		} else {
			out.Detail = "API locale sans réponse (bind " + bind + ")"
		}
		return out
	}
	out.OK = true
	out.NetworkFail = false
	out.Detail = "HTTP local OK via SSH"
	if out.LocalOnly {
		out.Detail = "HTTP local OK via SSH — écoute loopback seulement (" + bind + ")"
	} else if bind != "" {
		out.Detail = "HTTP local OK via SSH (bind " + bind + ")"
	}
	if engine == "" {
		engine = "ollama"
	}
	now := time.Now().UTC()
	for _, m := range parseOllamaTagsJSON(tags) {
		name, _ := m["name"].(string)
		digest, _ := m["digest"].(string)
		if name == "" {
			continue
		}
		out.Models = append(out.Models, store.ModelReplica{
			ServiceID:    svcID,
			PublicName:   name,
			UpstreamName: name,
			Digest:       digest,
			Engine:       engine,
			LastSeenAt:   now,
		})
	}
	// openai /v1/models shape fallback
	if len(out.Models) == 0 {
		out.Models = parseOpenAIModelsJSON(tags, svcID, engine, now)
	}
	return out
}

func parseOpenAIModelsJSON(raw, svcID, engine string, now time.Time) []store.ModelReplica {
	var body struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		return nil
	}
	out := make([]store.ModelReplica, 0, len(body.Data))
	for _, m := range body.Data {
		if strings.TrimSpace(m.ID) == "" {
			continue
		}
		out = append(out, store.ModelReplica{
			ServiceID:    svcID,
			PublicName:   m.ID,
			UpstreamName: m.ID,
			Engine:       engine,
			LastSeenAt:   now,
		})
	}
	return out
}

// SSHProbeLocalLLM runs the allow-listed local probe over SSH.
func SSHProbeLocalLLM(ctx context.Context, ep SSHEndpoint, svc store.Service) (SSHLocalProbe, error) {
	port := PortFromBaseURL(svc.BaseURL, 11434)
	path := ProbePathForKind(svc.Kind)
	script, err := SSHProbeScript(port, path)
	if err != nil {
		return SSHLocalProbe{Detail: err.Error(), NetworkFail: true}, err
	}
	raw, runErr := SSHRun(ctx, ep, script)
	res := ParseSSHProbe(raw, svc.ID, svc.Kind)
	if runErr != nil && !res.OK {
		res.NetworkFail = true
		if res.Detail == "" || res.Detail == "sonde SSH locale sans réponse" {
			res.Detail = runErr.Error()
		} else {
			res.Detail = res.Detail + "; " + runErr.Error()
		}
		return res, runErr
	}
	return res, nil
}
