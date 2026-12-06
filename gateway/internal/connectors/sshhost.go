package connectors

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// SSHEndpoint describes how the gateway reaches a host over SSH.
type SSHEndpoint struct {
	Host       string
	Port       int
	User       string
	AuthMode   string // password | key
	Password   string
	PrivateKey string
}

func (e SSHEndpoint) Addr() string {
	port := e.Port
	if port <= 0 {
		port = 22
	}
	host := strings.TrimSpace(e.Host)
	if host == "" {
		return ""
	}
	return net.JoinHostPort(host, fmt.Sprintf("%d", port))
}

func (e SSHEndpoint) clientConfig() (*ssh.ClientConfig, error) {
	user := strings.TrimSpace(e.User)
	if user == "" {
		return nil, fmt.Errorf("ssh user requis")
	}
	var auths []ssh.AuthMethod
	mode := strings.ToLower(strings.TrimSpace(e.AuthMode))
	if mode == "" {
		mode = "password"
	}
	switch mode {
	case "password":
		if strings.TrimSpace(e.Password) == "" {
			return nil, fmt.Errorf("mot de passe SSH requis")
		}
		auths = append(auths, ssh.Password(e.Password))
	case "key":
		key := strings.TrimSpace(e.PrivateKey)
		if key == "" {
			return nil, fmt.Errorf("clé privée SSH requise")
		}
		signer, err := ssh.ParsePrivateKey([]byte(key))
		if err != nil {
			return nil, fmt.Errorf("clé privée invalide: %w", err)
		}
		auths = append(auths, ssh.PublicKeys(signer))
	default:
		return nil, fmt.Errorf("ssh_auth_mode inconnu (%s)", mode)
	}
	return &ssh.ClientConfig{
		User:            user,
		Auth:            auths,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), // lab; tighten with known_hosts later
		Timeout:         12 * time.Second,
	}, nil
}

// DialSSH opens an SSH client to the endpoint.
func DialSSH(ctx context.Context, ep SSHEndpoint) (*ssh.Client, error) {
	addr := ep.Addr()
	if addr == "" {
		return nil, fmt.Errorf("ssh_host requis")
	}
	cfg, err := ep.clientConfig()
	if err != nil {
		return nil, err
	}
	d := net.Dialer{Timeout: 12 * time.Second}
	var dialErr error
	var conn net.Conn
	done := make(chan struct{})
	go func() {
		conn, dialErr = d.DialContext(ctx, "tcp", addr)
		close(done)
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-done:
		if dialErr != nil {
			return nil, dialErr
		}
	}
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return ssh.NewClient(c, chans, reqs), nil
}

// SSHRun executes a remote command and returns combined stdout/stderr.
func SSHRun(ctx context.Context, ep SSHEndpoint, command string) (string, error) {
	client, err := DialSSH(ctx, ep)
	if err != nil {
		return "", err
	}
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()

	var buf bytes.Buffer
	session.Stdout = &buf
	session.Stderr = &buf

	errCh := make(chan error, 1)
	go func() { errCh <- session.Run(command) }()
	select {
	case <-ctx.Done():
		_ = session.Signal(ssh.SIGKILL)
		return buf.String(), ctx.Err()
	case err := <-errCh:
		return buf.String(), err
	}
}

// SSHTest dials and runs a trivial command.
func SSHTest(ctx context.Context, ep SSHEndpoint) (map[string]any, error) {
	out, err := SSHRun(ctx, ep, "echo uniflot-ssh-ok; hostname; whoami; uname -m")
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error(), "output": out}, err
	}
	return map[string]any{"ok": true, "output": strings.TrimSpace(out)}, nil
}

// InventoryScript gathers host facts without uniflot-host-agent.
const InventoryScript = `set +e
echo "HOSTNAME=$(hostname)"
echo "USER=$(whoami)"
echo "ARCH=$(uname -m)"
echo "KERNEL=$(uname -r)"
if command -v nproc >/dev/null; then echo "CPU_CORES=$(nproc)"; fi
CPU_MODEL=$(lscpu 2>/dev/null | awk -F: '/Model name/{gsub(/^[ \t]+/,"",$2); print $2; exit}')
[ -n "$CPU_MODEL" ] && echo "CPU_MODEL=$CPU_MODEL"
if command -v nvidia-smi >/dev/null; then
  GPU_LINE=$(nvidia-smi --query-gpu=name,memory.total,driver_version --format=csv,noheader 2>/dev/null | head -1)
  echo "GPU_LINE=$GPU_LINE"
fi
if systemctl is-active --quiet ollama 2>/dev/null; then echo "OLLAMA=active"; else echo "OLLAMA=$(systemctl is-active ollama 2>/dev/null || echo unknown)"; fi
if command -v curl >/dev/null; then
  TAGS=$(curl -sf --max-time 2 http://127.0.0.1:11434/api/tags 2>/dev/null | head -c 400)
  [ -n "$TAGS" ] && echo "OLLAMA_TAGS_SNIP=$TAGS"
fi
echo "UNIFLOT_INVENTORY_DONE=1"
`

// ParseInventory turns InventoryScript output into structured fields.
func ParseInventory(raw string) map[string]any {
	out := map[string]any{"raw": raw}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.Contains(line, "=") {
			continue
		}
		k, v, _ := strings.Cut(line, "=")
		switch k {
		case "HOSTNAME":
			out["hostname"] = v
		case "USER":
			out["user"] = v
		case "ARCH":
			out["arch"] = v
		case "KERNEL":
			out["kernel"] = v
		case "CPU_CORES":
			out["cpu_cores"] = v
		case "CPU_MODEL":
			out["cpu_model"] = v
		case "GPU_LINE":
			out["gpu_line"] = v
			parts := strings.Split(v, ",")
			if len(parts) >= 1 {
				out["gpu_summary"] = strings.TrimSpace(parts[0])
			}
			if len(parts) >= 3 {
				out["gpu_driver"] = strings.TrimSpace(parts[2])
			}
		case "OLLAMA":
			out["ollama"] = v
		case "OLLAMA_TAGS_SNIP":
			out["ollama_tags_snip"] = v
		}
	}
	return out
}

// AllowlistedSSHCommands maps console ops to remote commands (no free-form shell via REST).
var AllowlistedSSHCommands = map[string]string{
	"inventory":      DiscoveryScript,
	"discover":       DiscoveryScript,
	"gpu-telemetry":  TelemetryScript,
	"ollama-status":  "systemctl status --no-pager ollama || true; curl -sf --max-time 2 http://127.0.0.1:11434/api/tags | head -c 500 || true",
	"ollama-start":   "sudo systemctl start ollama && systemctl is-active ollama",
	"ollama-stop":    "sudo systemctl stop ollama && systemctl is-active ollama || true",
	"ollama-restart": "sudo systemctl restart ollama && systemctl is-active ollama",
	"disk":           "df -h / | tail -1",
	"uptime":         "uptime",
	"health":         "echo ok; hostname; systemctl is-active ollama 2>/dev/null || echo ollama:n/a",
}

// SSHSessionPipes starts an interactive shell session (for WebSocket terminal).
func SSHSessionPipes(client *ssh.Client) (*ssh.Session, io.Writer, io.Reader, io.Reader, error) {
	session, err := client.NewSession()
	if err != nil {
		return nil, nil, nil, nil, err
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		_ = session.Close()
		return nil, nil, nil, nil, err
	}
	stdout, err := session.StdoutPipe()
	if err != nil {
		_ = session.Close()
		return nil, nil, nil, nil, err
	}
	stderr, err := session.StderrPipe()
	if err != nil {
		_ = session.Close()
		return nil, nil, nil, nil, err
	}
	modes := ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}
	if err := session.RequestPty("xterm-256color", 40, 120, modes); err != nil {
		_ = session.Close()
		return nil, nil, nil, nil, err
	}
	if err := session.Shell(); err != nil {
		_ = session.Close()
		return nil, nil, nil, nil, err
	}
	return session, stdin, stdout, stderr, nil
}
