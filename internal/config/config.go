package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

// Config holds all configuration for a W2W peer.
type Config struct {
	Host                  string        `yaml:"host" json:"host"`
	Port                  int           `yaml:"port" json:"port"`
	Mode                  string        `yaml:"mode" json:"mode"`
	BindMode              string        `yaml:"bind_mode" json:"bind_mode"`
	ListenHost            string        `yaml:"listen_host" json:"listen_host"`
	AuthMode              string        `yaml:"auth_mode" json:"auth_mode"`
	Secret                string        `yaml:"secret" json:"-"`
	HeartbeatInterval     time.Duration `yaml:"heartbeat_interval" json:"heartbeat_interval"`
	DeadConnectionTimeout time.Duration `yaml:"dead_connection_timeout" json:"dead_connection_timeout"`
	RequestTimeout        time.Duration `yaml:"request_timeout" json:"request_timeout"`
	ReconnectBaseDelay    time.Duration `yaml:"reconnect_base_delay" json:"reconnect_base_delay"`
	ReconnectMaxDelay     time.Duration `yaml:"reconnect_max_delay" json:"reconnect_max_delay"`
	MaxInflight           int           `yaml:"max_inflight" json:"max_inflight"`
	HandlerConcurrency    int           `yaml:"handler_concurrency" json:"handler_concurrency"`
	AllowInsecure         bool          `yaml:"allow_insecure" json:"allow_insecure"`
	AutoStart             bool          `yaml:"auto_start" json:"auto_start"`
	FirewallScope         string        `yaml:"firewall_scope" json:"firewall_scope"`
	Foreground            bool          `yaml:"-" json:"-"`
	DebugConsole          bool          `yaml:"-" json:"-"`
}

// DefaultConfig returns a config with spec-defined defaults.
func DefaultConfig() *Config {
	return &Config{
		Host:                  "",
		Port:                  9876,
		Mode:                  "auto",
		BindMode:              "nat",
		ListenHost:            "", // derived from BindMode
		AuthMode:              "shared_secret",
		Secret:                "",
		HeartbeatInterval:     30 * time.Second,
		DeadConnectionTimeout: 90 * time.Second,
		RequestTimeout:        30 * time.Second,
		ReconnectBaseDelay:    2 * time.Second,
		ReconnectMaxDelay:     30 * time.Second,
		MaxInflight:           256,
		HandlerConcurrency:    10,
		AllowInsecure:         false,
		AutoStart:             false,
		FirewallScope:         "auto",
		Foreground:            false,
		DebugConsole:          false,
	}
}

// Validate checks all config fields against spec rules.
func (c *Config) Validate() error {
	// host: empty allowed; when set, must be valid
	// (empty means discovery-only, which is valid for WSL connect side)

	// port: 1..65535
	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("port must be 1..65535, got %d", c.Port)
	}

	// mode: auto or manual
	if c.Mode != "auto" && c.Mode != "manual" {
		return fmt.Errorf("mode must be 'auto' or 'manual', got %q", c.Mode)
	}

	// bind_mode: nat or loopback
	if c.BindMode != "nat" && c.BindMode != "loopback" {
		return fmt.Errorf("bind_mode must be 'nat' or 'loopback', got %q", c.BindMode)
	}

	// Derive listen_host from bind_mode if not explicitly set
	if c.ListenHost == "" {
		switch c.BindMode {
		case "nat":
			c.ListenHost = "0.0.0.0"
		case "loopback":
			c.ListenHost = "127.0.0.1"
		}
	}

	// auth_mode: shared_secret or insecure
	if c.AuthMode != "shared_secret" && c.AuthMode != "insecure" {
		return fmt.Errorf("auth_mode must be 'shared_secret' or 'insecure', got %q", c.AuthMode)
	}

	// secret required when shared_secret mode
	if c.AuthMode == "shared_secret" && c.Secret == "" {
		return fmt.Errorf("secret is required when auth_mode is 'shared_secret'")
	}

	// allow_insecure must be true when insecure mode
	if c.AuthMode == "insecure" && !c.AllowInsecure {
		return fmt.Errorf("allow_insecure must be true when auth_mode is 'insecure'")
	}

	// Duration fields must be > 0
	if c.HeartbeatInterval <= 0 {
		return fmt.Errorf("heartbeat_interval must be greater than zero, got %s", c.HeartbeatInterval)
	}
	if c.DeadConnectionTimeout <= 0 {
		return fmt.Errorf("dead_connection_timeout must be greater than zero, got %s", c.DeadConnectionTimeout)
	}
	if c.RequestTimeout <= 0 {
		return fmt.Errorf("request_timeout must be greater than zero, got %s", c.RequestTimeout)
	}
	if c.ReconnectBaseDelay <= 0 {
		return fmt.Errorf("reconnect_base_delay must be greater than zero, got %s", c.ReconnectBaseDelay)
	}
	if c.ReconnectMaxDelay <= 0 {
		return fmt.Errorf("reconnect_max_delay must be greater than zero, got %s", c.ReconnectMaxDelay)
	}

	// max_inflight must be > 0
	if c.MaxInflight <= 0 {
		return fmt.Errorf("max_inflight must be greater than zero, got %d", c.MaxInflight)
	}

	// handler_concurrency must be > 0
	if c.HandlerConcurrency <= 0 {
		return fmt.Errorf("handler_concurrency must be greater than zero, got %d", c.HandlerConcurrency)
	}

	// firewall_scope: auto, interface, or private-subnet
	if c.FirewallScope != "auto" && c.FirewallScope != "interface" && c.FirewallScope != "private-subnet" {
		return fmt.Errorf("firewall_scope must be 'auto', 'interface', or 'private-subnet', got %q", c.FirewallScope)
	}

	return nil
}

// ConfigPath returns the platform-specific config file path.
func ConfigPath() (string, error) {
	switch runtime.GOOS {
	case "windows":
		dir := os.Getenv("USERPROFILE")
		if dir == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", fmt.Errorf("cannot determine user profile directory: %w", err)
			}
			dir = home
		}
		return filepath.Join(dir, ".w2w", "config.yaml"), nil
	case "linux":
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot determine home directory: %w", err)
		}
		return filepath.Join(home, ".w2w", "config.yaml"), nil
	default:
		return "", fmt.Errorf("unsupported platform: %s", runtime.GOOS)
	}
}

// ApplyOverrides applies CLI flag values on top of config values.
// Non-zero-valued CLI flags override config file values.
func (c *Config) ApplyOverrides(cli *CLIOptions) {
	if cli == nil {
		return
	}
	if cli.Host != "" {
		c.Host = cli.Host
	}
	if cli.Port != 0 {
		c.Port = cli.Port
	}
	if cli.Mode != "" {
		c.Mode = cli.Mode
	}
	if cli.BindMode != "" {
		c.BindMode = cli.BindMode
	}
	if cli.AuthMode != "" {
		c.AuthMode = cli.AuthMode
	}
	if cli.Secret != "" {
		c.Secret = cli.Secret
	}
	if cli.ListenHost != "" {
		c.ListenHost = cli.ListenHost
	}
	c.Foreground = cli.Foreground
	c.DebugConsole = cli.DebugConsole
}
