package server

import (
	"fmt"
	"os"
	"time"

	"go.yaml.in/yaml/v3"
)

type Config struct {
	Listen   []string `yaml:"listen"`   // e.g. ["127.0.0.1:8480", "10.0.0.1:8480"]
	Database string   `yaml:"database"` // postgres://fleetd:...@127.0.0.1/fleetd
	KeyFile  string   `yaml:"key_file"`
	// Trust CF-Connecting-IP / X-Forwarded-For only from a reverse proxy on loopback (nginx, cloudflared, ...).
	TrustLoopbackProxy bool `yaml:"trust_loopback_proxy"`
	// Public key from `fleetd-release keygen`. Optional; when set, uploads signed by another key are refused.
	ReleaseKey string `yaml:"release_key"`
	// Optional agent endpoint on a private network (e.g. ws://10.0.0.1:8480/agent/ws);
	// the admin page then offers it when generating install commands.
	InternalAgentURL string `yaml:"internal_agent_url"`
	// Language of alerts, e-mails and API errors: en (default) or zh.
	Language string `yaml:"language"`
	SMTP     SMTP   `yaml:"smtp"`
	Alerts   Alerts `yaml:"alerts"`
}

type SMTP struct {
	Host     string   `yaml:"host"` // empty: alerts are only logged
	Port     int      `yaml:"port"` // 465 = implicit TLS, otherwise STARTTLS
	Username string   `yaml:"username"`
	Password string   `yaml:"password"`
	From     string   `yaml:"from"`
	To       []string `yaml:"to"`
}

type Alerts struct {
	Offline      time.Duration `yaml:"offline"`
	CPUPercent   float64       `yaml:"cpu_percent"`
	MemPercent   float64       `yaml:"mem_percent"`
	Sustain      time.Duration `yaml:"sustain"` // CPU / memory must stay above threshold this long
	DiskPercent  float64       `yaml:"disk_percent"`
	InodePercent float64       `yaml:"inode_percent"`
	WGHandshake  time.Duration `yaml:"wg_handshake"` // 0 disables; peers that never shook hands are ignored
}

func LoadConfig(path string) (*Config, error) {
	cfg := &Config{
		Listen:  []string{"127.0.0.1:8480"},
		KeyFile: "/etc/fleetd/server.key",
		SMTP:    SMTP{Port: 587},
		Alerts: Alerts{
			Offline: 40 * time.Second, CPUPercent: 90, MemPercent: 90, Sustain: 5 * time.Minute,
			DiskPercent: 90, InodePercent: 90, WGHandshake: 5 * time.Minute,
		},
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(raw, cfg); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if cfg.Language != "" && cfg.Language != "en" && cfg.Language != "zh" {
		return nil, fmt.Errorf("%s: language must be en or zh", path)
	}
	if cfg.Database == "" {
		return nil, fmt.Errorf("%s: database is required", path)
	}
	return cfg, nil
}
