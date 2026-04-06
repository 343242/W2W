package config

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// unmarshalYAML provides minimal YAML parsing without external dependencies.
// It handles the flat key: value format used by W2W config.
func unmarshalYAML(data []byte, cfg *Config) error {
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		idx := strings.Index(line, ":")
		if idx < 0 {
			continue
		}

		key := strings.TrimSpace(line[:idx])
		val := strings.TrimSpace(line[idx+1:])

		// Strip surrounding quotes
		if len(val) >= 2 && (val[0] == '"' || val[0] == '\'') {
			val = val[1 : len(val)-1]
		}

		if err := setField(cfg, key, val); err != nil {
			return fmt.Errorf("line %d: %w", i+1, err)
		}
	}
	return nil
}

func setField(cfg *Config, key, val string) error {
	switch key {
	case "host":
		cfg.Host = val
	case "port":
		v, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("invalid port %q: %w", val, err)
		}
		cfg.Port = v
	case "mode":
		cfg.Mode = val
	case "bind_mode":
		cfg.BindMode = val
	case "listen_host":
		cfg.ListenHost = val
	case "auth_mode":
		cfg.AuthMode = val
	case "secret":
		cfg.Secret = val
	case "heartbeat_interval":
		d, err := time.ParseDuration(val)
		if err != nil {
			return fmt.Errorf("invalid heartbeat_interval %q: %w", val, err)
		}
		cfg.HeartbeatInterval = d
	case "dead_connection_timeout":
		d, err := time.ParseDuration(val)
		if err != nil {
			return fmt.Errorf("invalid dead_connection_timeout %q: %w", val, err)
		}
		cfg.DeadConnectionTimeout = d
	case "request_timeout":
		d, err := time.ParseDuration(val)
		if err != nil {
			return fmt.Errorf("invalid request_timeout %q: %w", val, err)
		}
		cfg.RequestTimeout = d
	case "reconnect_base_delay":
		d, err := time.ParseDuration(val)
		if err != nil {
			return fmt.Errorf("invalid reconnect_base_delay %q: %w", val, err)
		}
		cfg.ReconnectBaseDelay = d
	case "reconnect_max_delay":
		d, err := time.ParseDuration(val)
		if err != nil {
			return fmt.Errorf("invalid reconnect_max_delay %q: %w", val, err)
		}
		cfg.ReconnectMaxDelay = d
	case "max_inflight":
		v, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("invalid max_inflight %q: %w", val, err)
		}
		cfg.MaxInflight = v
	case "handler_concurrency":
		v, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("invalid handler_concurrency %q: %w", val, err)
		}
		cfg.HandlerConcurrency = v
	case "allow_insecure":
		v, err := strconv.ParseBool(val)
		if err != nil {
			return fmt.Errorf("invalid allow_insecure %q: %w", val, err)
		}
		cfg.AllowInsecure = v
	case "auto_start":
		v, err := strconv.ParseBool(val)
		if err != nil {
			return fmt.Errorf("invalid auto_start %q: %w", val, err)
		}
		cfg.AutoStart = v
	case "firewall_scope":
		cfg.FirewallScope = val
	default:
		// Ignore unknown keys silently for forward compatibility
	}
	return nil
}
