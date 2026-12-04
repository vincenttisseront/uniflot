package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config describes the host agent: listen address, auth, TLS, and an allow-list
// of controllable services. Free-form remote commands are not supported.
type Config struct {
	Listen           string        `yaml:"listen"`
	Token            string        `yaml:"token"`
	DeclaredCapacity int           `yaml:"declared_capacity"`
	TLS              TLSConfig     `yaml:"tls"`
	Services         []ServiceSpec `yaml:"services"`
}

type TLSConfig struct {
	CertFile string `yaml:"cert_file"`
	KeyFile  string `yaml:"key_file"`
	ClientCA string `yaml:"client_ca"` // if set, require client cert (mTLS)
}

type ServiceSpec struct {
	Name string `yaml:"name"`
	// Backend: systemd | process | script
	Backend string `yaml:"backend"`

	// systemd
	Unit string `yaml:"unit"`

	// process: argv declared in config only; PID tracked in PidFile
	StartCmd []string `yaml:"start_cmd"`
	PidFile  string   `yaml:"pid_file"`
	WorkDir  string   `yaml:"work_dir"`

	// script: fixed start/stop/status scripts from config
	StartScript  string `yaml:"start_script"`
	StopScript   string `yaml:"stop_script"`
	StatusScript string `yaml:"status_script"`
}

func LoadFile(path string) (Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := yaml.Unmarshal(b, &cfg); err != nil {
		return Config{}, err
	}
	if v := os.Getenv("UNIFLOT_AGENT_TOKEN"); v != "" {
		cfg.Token = v
	}
	if v := os.Getenv("UNIFLOT_AGENT_LISTEN"); v != "" {
		cfg.Listen = v
	}
	if v := os.Getenv("UNIFLOT_AGENT_DECLARED_CAPACITY"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.DeclaredCapacity = n
		}
	}
	if err := (&cfg).Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c *Config) Validate() error {
	if strings.TrimSpace(c.Listen) == "" {
		c.Listen = "127.0.0.1:9100"
	}
	if strings.TrimSpace(c.Token) == "" {
		return fmt.Errorf("token requis (config ou UNIFLOT_AGENT_TOKEN)")
	}
	if c.DeclaredCapacity <= 0 {
		c.DeclaredCapacity = len(c.Services)
		if c.DeclaredCapacity <= 0 {
			c.DeclaredCapacity = 1
		}
	}
	if len(c.Token) < 16 {
		return fmt.Errorf("token trop court (min 16 caractères)")
	}
	seen := map[string]struct{}{}
	for i, s := range c.Services {
		name := strings.TrimSpace(s.Name)
		if name == "" {
			return fmt.Errorf("services[%d]: name requis", i)
		}
		if _, ok := seen[name]; ok {
			return fmt.Errorf("service dupliqué: %s", name)
		}
		seen[name] = struct{}{}
		switch s.Backend {
		case "systemd":
			if strings.TrimSpace(s.Unit) == "" {
				return fmt.Errorf("service %s: unit systemd requis", name)
			}
		case "process":
			if len(s.StartCmd) == 0 || strings.TrimSpace(s.PidFile) == "" {
				return fmt.Errorf("service %s: start_cmd et pid_file requis", name)
			}
		case "script":
			if s.StartScript == "" || s.StopScript == "" {
				return fmt.Errorf("service %s: start_script et stop_script requis", name)
			}
		default:
			return fmt.Errorf("service %s: backend inconnu %q (systemd|process|script)", name, s.Backend)
		}
	}
	if len(c.Services) == 0 {
		return fmt.Errorf("au moins un service déclaré requis")
	}
	return nil
}

func (c Config) Service(name string) (ServiceSpec, bool) {
	for _, s := range c.Services {
		if s.Name == name {
			return s, true
		}
	}
	return ServiceSpec{}, false
}
