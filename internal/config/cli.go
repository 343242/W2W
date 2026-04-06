package config

import (
	"flag"
	"fmt"
	"os"
)

// CLIOptions holds parsed CLI flag values.
type CLIOptions struct {
	ConfigFile  string
	Host        string
	Port        int
	Mode        string
	BindMode    string
	ListenHost  string
	AuthMode    string
	Secret      string
	Foreground  bool
	DebugConsole bool
	Version     bool
	Help        bool
}

// ParseCLI parses command-line flags and returns CLIOptions.
// Returns the options and any remaining positional args.
func ParseCLI(args []string) (*CLIOptions, []string, error) {
	fs := flag.NewFlagSet("w2w", flag.ContinueOnError)

	opts := &CLIOptions{}
	fs.StringVar(&opts.ConfigFile, "config", "", "Path to config file")
	fs.StringVar(&opts.Host, "host", "", "Target host (overrides config)")
	fs.IntVar(&opts.Port, "port", 0, "Target port (overrides config)")
	fs.StringVar(&opts.Mode, "mode", "", "Connection mode: auto or manual")
	fs.StringVar(&opts.BindMode, "bind-mode", "", "Bind mode: nat or loopback")
	fs.StringVar(&opts.ListenHost, "listen-host", "", "Listen address (overrides bind_mode default)")
	fs.StringVar(&opts.AuthMode, "auth-mode", "", "Auth mode: shared_secret or insecure")
	fs.StringVar(&opts.Secret, "secret", "", "Shared secret (overrides config)")
	fs.BoolVar(&opts.Foreground, "foreground", false, "Keep console visible (Windows)")
	fs.BoolVar(&opts.DebugConsole, "debug-console", false, "Enable debug output to console")
	fs.BoolVar(&opts.Version, "version", false, "Print version and exit")
	fs.BoolVar(&opts.Help, "help", false, "Print help and exit")

	if err := fs.Parse(args); err != nil {
		return nil, nil, fmt.Errorf("parsing CLI flags: %w", err)
	}

	return opts, fs.Args(), nil
}

// LoadConfigFromCLI loads config from file and applies CLI overrides.
func LoadConfigFromCLI(args []string) (*Config, []string, error) {
	opts, positional, err := ParseCLI(args)
	if err != nil {
		return nil, nil, err
	}

	cfg := DefaultConfig()

	// Load config file
	configPath := opts.ConfigFile
	if configPath == "" {
		if p, err := ConfigPath(); err == nil {
			configPath = p
		}
	}

	if configPath != "" {
		if _, err := os.Stat(configPath); err == nil {
			fileCfg, err := LoadFromFile(configPath)
			if err != nil {
				return nil, nil, fmt.Errorf("loading config from %s: %w", configPath, err)
			}
			cfg = fileCfg
		}
		// If config file doesn't exist, use defaults (not an error)
	}

	// Apply CLI overrides
	cfg.ApplyOverrides(opts)

	// Validate final config
	if err := cfg.Validate(); err != nil {
		return nil, nil, fmt.Errorf("invalid configuration: %w", err)
	}

	return cfg, positional, nil
}

// LoadFromFile reads and parses a YAML config file.
func LoadFromFile(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config file: %w", err)
	}

	cfg := DefaultConfig()
	if err := unmarshalYAML(data, cfg); err != nil {
		return nil, fmt.Errorf("parsing config file: %w", err)
	}

	return cfg, nil
}
