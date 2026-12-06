package connectors

import (
	"strings"
	"testing"
)

func TestSSHProbeScriptRejectsUnknownPort(t *testing.T) {
	if _, err := SSHProbeScript(22, "/api/tags"); err == nil {
		t.Fatal("expected reject")
	}
	if _, err := SSHProbeScript(11434, "/evil"); err == nil {
		t.Fatal("expected reject path")
	}
	script, err := SSHProbeScript(11434, "/api/tags")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(script, "11434") || !strings.Contains(script, "/api/tags") {
		t.Fatalf("script=%s", script)
	}
}

func TestParseSSHProbeLocalOnly(t *testing.T) {
	raw := strings.Join([]string{
		"BIND=127.0.0.1:11434",
		"CURL_RC=0",
		`TAGS_JSON={"models":[{"name":"llama3.2:latest","digest":"sha256:abc"}]}`,
		"LOCAL_OK=1",
		"UNIFLOT_PROBE_DONE=1",
	}, "\n")
	res := ParseSSHProbe(raw, "svc-1", "ollama")
	if !res.OK {
		t.Fatalf("expected OK: %+v", res)
	}
	if !res.LocalOnly {
		t.Fatalf("expected local-only bind")
	}
	if len(res.Models) != 1 || res.Models[0].PublicName != "llama3.2:latest" {
		t.Fatalf("models=%v", res.Models)
	}
	if !strings.Contains(res.Detail, "loopback") {
		t.Fatalf("detail=%q", res.Detail)
	}
}

func TestParseSSHProbeFailure(t *testing.T) {
	res := ParseSSHProbe("LOCAL_OK=0\nCURL_RC=7\nUNIFLOT_PROBE_DONE=1\n", "svc", "ollama")
	if res.OK {
		t.Fatal("expected failure")
	}
	if !res.NetworkFail {
		t.Fatal("expected network fail")
	}
}

func TestPortFromBaseURL(t *testing.T) {
	if p := PortFromBaseURL("http://192.168.1.10:11434", 1); p != 11434 {
		t.Fatalf("port=%d", p)
	}
	if p := PortFromBaseURL("http://bad", 11434); p != 11434 {
		t.Fatalf("fallback=%d", p)
	}
}

func TestProbePathForKind(t *testing.T) {
	if ProbePathForKind("ollama") != "/api/tags" {
		t.Fatal("ollama path")
	}
	if ProbePathForKind("openai") != "/v1/models" {
		t.Fatal("openai path")
	}
}
