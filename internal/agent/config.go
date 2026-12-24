package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Config stores agent runtime configuration persisted at /etc/oasis/agent.json (0600).
type Config struct {
	ServerURL    string `json:"server_url"`
	AgentToken   string `json:"agent_token"`
	TLSPinSHA256 string `json:"tls_pin_sha256,omitempty"`
	CAPEM        string `json:"ca_pem,omitempty"`
	MachineID    string `json:"machine_id"`
	DataDir      string `json:"data_dir"`
	RunDir       string `json:"run_dir"`
	BinPath      string `json:"bin_path"`
}

// LoadConfig reads and validates the agent config file.
func LoadConfig(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config %s: %w", path, err)
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config %s: %w", path, err)
	}
	if cfg.DataDir == "" {
		cfg.DataDir = "/var/lib/oasis"
	}
	if cfg.RunDir == "" {
		cfg.RunDir = "/run/oasis"
	}
	if cfg.BinPath == "" {
		cfg.BinPath = "/opt/oasis/bin/oasis-agent"
	}
	if cfg.ServerURL == "" || cfg.AgentToken == "" {
		return Config{}, fmt.Errorf("server_url and agent_token are required in %s", path)
	}
	return cfg, nil
}

// SaveConfig atomically writes cfg with mode 0600.
func SaveConfig(path string, cfg Config) error {
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return WriteFileAtomic(path, raw, 0o600)
}
