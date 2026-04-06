//go:build windows

package main

import (
	"fmt"
	"os"

	"github.com/instant/w2w/internal/platform"
)

func setupWindows(port int, scope string, autoStart bool) error {
	if !platform.IsAdmin() {
		return fmt.Errorf("setup-windows requires administrator privileges.\nRun from an elevated command prompt")
	}
	secret, err := platform.GenerateSecret()
	if err != nil {
		return fmt.Errorf("generate secret: %w", err)
	}
	cfgDir := platform.ConfigDir()
	if err := os.MkdirAll(cfgDir, 0700); err != nil {
		return fmt.Errorf("create config dir %s: %w", cfgDir, err)
	}
	cfgPath := platform.DefaultConfigPath()
	yamlContent := fmt.Sprintf("mode: auto\nbind_mode: nat\nport: %d\nauth_mode: shared_secret\nsecret: %s\nheartbeat_interval: 30s\ndead_connection_timeout: 90s\nrequest_timeout: 30s\nreconnect_base_delay: 2s\nreconnect_max_delay: 30s\nmax_inflight: 256\nhandler_concurrency: 10\n", port, secret)
	if err := os.WriteFile(cfgPath, []byte(yamlContent), 0600); err != nil {
		return fmt.Errorf("write config %s: %w", cfgPath, err)
	}
	fmt.Printf("Config written to %s\n", cfgPath)
	if err := platform.SetupFirewall(port, scope); err != nil {
		return fmt.Errorf("firewall setup: %w", err)
	}
	fmt.Printf("Firewall rule created for port %d (scope: %s)\n", port, scope)
	if autoStart {
		exe, _ := os.Executable()
		if err := platform.CreateStartupShortcut(exe); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: auto-start shortcut failed: %v\n", err)
		} else {
			fmt.Println("Auto-start shortcut created")
		}
	}
	fmt.Println("\n--- WSL-side setup ---")
	fmt.Printf("Run this command in WSL:\n")
	fmt.Printf("  w2w connect -host auto -port %d -secret %s\n", port, secret)
	fmt.Println("\nOr add to /etc/w2w/w2w.yaml:")
	fmt.Printf("  host: auto\n  port: %d\n  auth_mode: shared_secret\n  secret: %s\n", port, secret)
	return nil
}
