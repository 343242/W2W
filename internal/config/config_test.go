package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Port != 9876 {
		t.Errorf("Port = %d, want 9876", cfg.Port)
	}
	if cfg.Mode != "auto" {
		t.Errorf("Mode = %q, want 'auto'", cfg.Mode)
	}
	if cfg.BindMode != "nat" {
		t.Errorf("BindMode = %q, want 'nat'", cfg.BindMode)
	}
	if cfg.AuthMode != "shared_secret" {
		t.Errorf("AuthMode = %q, want 'shared_secret'", cfg.AuthMode)
	}
	if cfg.HeartbeatInterval != 30*time.Second {
		t.Errorf("HeartbeatInterval = %s, want 30s", cfg.HeartbeatInterval)
	}
	if cfg.DeadConnectionTimeout != 90*time.Second {
		t.Errorf("DeadConnectionTimeout = %s, want 90s", cfg.DeadConnectionTimeout)
	}
	if cfg.RequestTimeout != 30*time.Second {
		t.Errorf("RequestTimeout = %s, want 30s", cfg.RequestTimeout)
	}
	if cfg.MaxInflight != 256 {
		t.Errorf("MaxInflight = %d, want 256", cfg.MaxInflight)
	}
	if cfg.HandlerConcurrency != 10 {
		t.Errorf("HandlerConcurrency = %d, want 10", cfg.HandlerConcurrency)
	}
	if cfg.AllowInsecure != false {
		t.Error("AllowInsecure should be false")
	}
	if cfg.FirewallScope != "auto" {
		t.Errorf("FirewallScope = %q, want 'auto'", cfg.FirewallScope)
	}
	if cfg.Host != "" {
		t.Errorf("Host = %q, want empty (discovery mode)", cfg.Host)
	}
}

func TestBindModeDerivesListenHost(t *testing.T) {
	tests := []struct {
		bindMode   string
		wantHost   string
	}{
		{"nat", "0.0.0.0"},
		{"loopback", "127.0.0.1"},
	}
	for _, tc := range tests {
		cfg := DefaultConfig()
		cfg.BindMode = tc.bindMode
		cfg.Secret = "test-secret"
		if err := cfg.Validate(); err != nil {
			t.Fatalf("validate: %v", err)
		}
		if cfg.ListenHost != tc.wantHost {
			t.Errorf("bind_mode=%q: ListenHost = %q, want %q", tc.bindMode, cfg.ListenHost, tc.wantHost)
		}
	}
}

func TestValidationPortRange(t *testing.T) {
	tests := []struct {
		port    int
		wantErr bool
	}{
		{0, true},
		{-1, true},
		{1, false},
		{80, false},
		{9876, false},
		{65535, false},
		{65536, true},
	}
	for _, tc := range tests {
		cfg := DefaultConfig()
		cfg.Port = tc.port
		cfg.Secret = "test-secret"
		err := cfg.Validate()
		if tc.wantErr && err == nil {
			t.Errorf("port=%d: expected error", tc.port)
		}
		if !tc.wantErr && err != nil {
			t.Errorf("port=%d: unexpected error: %v", tc.port, err)
		}
	}
}

func TestValidationMode(t *testing.T) {
	tests := []struct {
		mode    string
		wantErr bool
	}{
		{"auto", false},
		{"manual", false},
		{"", true},
		{"automatic", true},
	}
	for _, tc := range tests {
		cfg := DefaultConfig()
		cfg.Mode = tc.mode
		cfg.Secret = "test-secret"
		err := cfg.Validate()
		if tc.wantErr && err == nil {
			t.Errorf("mode=%q: expected error", tc.mode)
		}
		if !tc.wantErr && err != nil {
			t.Errorf("mode=%q: unexpected error: %v", tc.mode, err)
		}
	}
}

func TestValidationBindMode(t *testing.T) {
	tests := []struct {
		bindMode string
		wantErr  bool
	}{
		{"nat", false},
		{"loopback", false},
		{"", true},
		{"public", true},
	}
	for _, tc := range tests {
		cfg := DefaultConfig()
		cfg.BindMode = tc.bindMode
		cfg.Secret = "test-secret"
		err := cfg.Validate()
		if tc.wantErr && err == nil {
			t.Errorf("bind_mode=%q: expected error", tc.bindMode)
		}
		if !tc.wantErr && err != nil {
			t.Errorf("bind_mode=%q: unexpected error: %v", tc.bindMode, err)
		}
	}
}

func TestValidationAuthMode(t *testing.T) {
	tests := []struct {
		authMode string
		secret   string
		insecure bool
		wantErr  bool
	}{
		{"shared_secret", "my-secret", false, false},
		{"shared_secret", "", false, true},   // empty secret fails
		{"insecure", "", true, false},         // insecure with allow_insecure
		{"insecure", "", false, true},         // insecure without allow_insecure
		{"", "secret", false, true},           // invalid auth_mode
		{"oauth", "secret", false, true},      // invalid auth_mode
	}
	for _, tc := range tests {
		cfg := DefaultConfig()
		cfg.AuthMode = tc.authMode
		cfg.Secret = tc.secret
		cfg.AllowInsecure = tc.insecure
		err := cfg.Validate()
		if tc.wantErr && err == nil {
			t.Errorf("auth=%q secret=%q insecure=%v: expected error", tc.authMode, tc.secret, tc.insecure)
		}
		if !tc.wantErr && err != nil {
			t.Errorf("auth=%q secret=%q insecure=%v: unexpected error: %v", tc.authMode, tc.secret, tc.insecure, err)
		}
	}
}

func TestValidationDurations(t *testing.T) {
	cfg := DefaultConfig()
	cfg.HeartbeatInterval = 0
	cfg.Secret = "test-secret"
	err := cfg.Validate()
	if err == nil {
		t.Error("expected error for zero heartbeat_interval")
	}
	if !strings.Contains(err.Error(), "heartbeat_interval") {
		t.Errorf("error should mention heartbeat_interval: %v", err)
	}
}

func TestValidationPositiveIntegers(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxInflight = 0
	cfg.Secret = "test-secret"
	err := cfg.Validate()
	if err == nil {
		t.Error("expected error for zero max_inflight")
	}

	cfg = DefaultConfig()
	cfg.HandlerConcurrency = -1
	cfg.Secret = "test-secret"
	err = cfg.Validate()
	if err == nil {
		t.Error("expected error for negative handler_concurrency")
	}
}

func TestValidationFirewallScope(t *testing.T) {
	tests := []struct {
		scope   string
		wantErr bool
	}{
		{"auto", false},
		{"interface", false},
		{"private-subnet", false},
		{"", true},
		{"open", true},
	}
	for _, tc := range tests {
		cfg := DefaultConfig()
		cfg.FirewallScope = tc.scope
		cfg.Secret = "test-secret"
		err := cfg.Validate()
		if tc.wantErr && err == nil {
			t.Errorf("firewall_scope=%q: expected error", tc.scope)
		}
		if !tc.wantErr && err != nil {
			t.Errorf("firewall_scope=%q: unexpected error: %v", tc.scope, err)
		}
	}
}

func TestYAMLParsing(t *testing.T) {
	yaml := `host: "192.168.1.100"
port: 9999
mode: manual
bind_mode: loopback
auth_mode: shared_secret
secret: "my-super-secret"
heartbeat_interval: 15s
dead_connection_timeout: 60s
request_timeout: 10s
reconnect_base_delay: 1s
reconnect_max_delay: 15s
max_inflight: 128
handler_concurrency: 5
allow_insecure: false
auto_start: true
firewall_scope: interface
`
	cfg := DefaultConfig()
	if err := unmarshalYAML([]byte(yaml), cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Host != "192.168.1.100" {
		t.Errorf("Host = %q", cfg.Host)
	}
	if cfg.Port != 9999 {
		t.Errorf("Port = %d", cfg.Port)
	}
	if cfg.Mode != "manual" {
		t.Errorf("Mode = %q", cfg.Mode)
	}
	if cfg.BindMode != "loopback" {
		t.Errorf("BindMode = %q", cfg.BindMode)
	}
	if cfg.Secret != "my-super-secret" {
		t.Errorf("Secret mismatch")
	}
	if cfg.HeartbeatInterval != 15*time.Second {
		t.Errorf("HeartbeatInterval = %s", cfg.HeartbeatInterval)
	}
	if cfg.MaxInflight != 128 {
		t.Errorf("MaxInflight = %d", cfg.MaxInflight)
	}
	if !cfg.AutoStart {
		t.Error("AutoStart should be true")
	}
	if cfg.FirewallScope != "interface" {
		t.Errorf("FirewallScope = %q", cfg.FirewallScope)
	}
}

func TestYAMLComments(t *testing.T) {
	yaml := `# This is a comment
host: "localhost"
# Another comment
port: 8080
`
	cfg := DefaultConfig()
	if err := unmarshalYAML([]byte(yaml), cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Host != "localhost" {
		t.Errorf("Host = %q", cfg.Host)
	}
	if cfg.Port != 8080 {
		t.Errorf("Port = %d", cfg.Port)
	}
}

func TestYAMLEmptyValues(t *testing.T) {
	yaml := `host:
port: 9876
`
	cfg := DefaultConfig()
	if err := unmarshalYAML([]byte(yaml), cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Host != "" {
		t.Errorf("Host should be empty, got %q", cfg.Host)
	}
}

func TestLoadFromFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := []byte(`host: "192.168.1.1"
port: 7777
auth_mode: shared_secret
secret: "file-secret"
mode: auto
`)
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadFromFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Host != "192.168.1.1" {
		t.Errorf("Host = %q", cfg.Host)
	}
	if cfg.Port != 7777 {
		t.Errorf("Port = %d", cfg.Port)
	}
	if cfg.Secret != "file-secret" {
		t.Error("Secret mismatch")
	}
}

func TestLoadFromFileNotFound(t *testing.T) {
	_, err := LoadFromFile("/nonexistent/config.yaml")
	if err == nil {
		t.Error("expected error for missing file")
	}
}

func TestCLIOverrides(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Secret = "file-secret"
	cfg.Port = 9876

	cli := &CLIOptions{
		Host:   "10.0.0.1",
		Port:   5555,
		Secret: "cli-secret",
	}
	cfg.ApplyOverrides(cli)

	if cfg.Host != "10.0.0.1" {
		t.Errorf("Host = %q, want 10.0.0.1", cfg.Host)
	}
	if cfg.Port != 5555 {
		t.Errorf("Port = %d, want 5555", cfg.Port)
	}
	if cfg.Secret != "cli-secret" {
		t.Error("Secret should be overridden by CLI")
	}
}

func TestCLINoOverrides(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Secret = "original"

	cli := &CLIOptions{} // all zero values
	cfg.ApplyOverrides(cli)

	if cfg.Secret != "original" {
		t.Error("Secret should not be changed by empty CLI options")
	}
	if cfg.Port != 9876 {
		t.Errorf("Port = %d, want 9876", cfg.Port)
	}
}

func TestCLIParsing(t *testing.T) {
	opts, args, err := ParseCLI([]string{"-host", "10.0.0.1", "-port", "5555", "-foreground"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.Host != "10.0.0.1" {
		t.Errorf("Host = %q", opts.Host)
	}
	if opts.Port != 5555 {
		t.Errorf("Port = %d", opts.Port)
	}
	if !opts.Foreground {
		t.Error("Foreground should be true")
	}
	if len(args) != 0 {
		t.Errorf("expected no positional args, got %v", args)
	}
}

func TestCLIForegroundAndDebugConsole(t *testing.T) {
	opts, _, err := ParseCLI([]string{"-foreground", "-debug-console"})
	if err != nil {
		t.Fatal(err)
	}
	if !opts.Foreground {
		t.Error("Foreground should be true")
	}
	if !opts.DebugConsole {
		t.Error("DebugConsole should be true")
	}
}

func TestCLIVersionAndHelp(t *testing.T) {
	opts, _, err := ParseCLI([]string{"-version"})
	if err != nil {
		t.Fatal(err)
	}
	if !opts.Version {
		t.Error("Version should be true")
	}

	opts, _, err = ParseCLI([]string{"-help"})
	if err != nil {
		t.Fatal(err)
	}
	if !opts.Help {
		t.Error("Help should be true")
	}
}

func TestConfigPath(t *testing.T) {
	path, err := ConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if path == "" {
		t.Error("expected non-empty config path")
	}
	if !strings.HasSuffix(path, "config.yaml") {
		t.Errorf("path should end with config.yaml, got %q", path)
	}
}

func TestWSLDiscoveryOnlyHost(t *testing.T) {
	// WSL connect side with empty host = discovery only
	cfg := &Config{
		Host:                  "",
		Port:                  9876,
		Mode:                  "auto",
		BindMode:              "nat",
		AuthMode:              "shared_secret",
		Secret:                "test-secret",
		HeartbeatInterval:     30 * time.Second,
		DeadConnectionTimeout: 90 * time.Second,
		RequestTimeout:        30 * time.Second,
		ReconnectBaseDelay:    2 * time.Second,
		ReconnectMaxDelay:     30 * time.Second,
		MaxInflight:           256,
		HandlerConcurrency:    10,
		FirewallScope:         "auto",
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("empty host should be valid (discovery mode): %v", err)
	}
}

func TestApplyOverridesNil(t *testing.T) {
	cfg := DefaultConfig()
	cfg.ApplyOverrides(nil) // should not panic
	if cfg.Port != 9876 {
		t.Error("nil overrides should not change config")
	}
}

func TestConfigAllFieldsPresent(t *testing.T) {
	cfg := DefaultConfig()
	// Verify all expected fields exist and have defaults
	fields := map[string]interface{}{
		"host":                   cfg.Host,
		"port":                   cfg.Port,
		"mode":                   cfg.Mode,
		"bind_mode":              cfg.BindMode,
		"listen_host":            cfg.ListenHost,
		"auth_mode":              cfg.AuthMode,
		"heartbeat_interval":     cfg.HeartbeatInterval,
		"dead_connection_timeout": cfg.DeadConnectionTimeout,
		"request_timeout":        cfg.RequestTimeout,
		"reconnect_base_delay":   cfg.ReconnectBaseDelay,
		"reconnect_max_delay":    cfg.ReconnectMaxDelay,
		"max_inflight":           cfg.MaxInflight,
		"handler_concurrency":    cfg.HandlerConcurrency,
		"allow_insecure":         cfg.AllowInsecure,
		"auto_start":             cfg.AutoStart,
		"firewall_scope":         cfg.FirewallScope,
	}
	for name, val := range fields {
		if val == nil {
			t.Errorf("field %q is nil", name)
		}
	}
}
