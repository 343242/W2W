package main

import (
	"fmt"
	"os"

	"github.com/instant/w2w/internal/config"
	"github.com/instant/w2w/internal/platform"
)

var version = "0.1.0"

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		printUsage()
		os.Exit(1)
	}

	switch args[0] {
	case "-version":
		fmt.Printf("w2w v%s\n", version)
	case "-help":
		printUsage()
	case "setup-windows":
		runSetupWindows(args[1:])
	case "serve":
		runServe(args[1:])
	case "connect":
		runConnect(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", args[0])
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`W2W - Windows/WSL2 Bridge

Usage:
  w2w [command] [flags]

Commands:
  serve          Start in serve mode (listen for connections)
  connect        Start in connect mode (dial to a peer)
  setup-windows  First-run Windows setup

Flags:
  -version       Print version and exit
  -help          Print this help message
  -config        Path to config file
  -host          Target host (overrides config)
  -port          Target port (overrides config)
  -mode          Connection mode: auto or manual
  -foreground    Keep console visible (Windows)
  -debug-console Enable debug output to console`)
}

func runSetupWindows(args []string) {
	if !platform.IsWindows() {
		fmt.Fprintln(os.Stderr, "Error: setup-windows is only available on Windows")
		os.Exit(1)
	}

	// Parse flags for setup
	port := 9700
	firewallScope := "interface"
	autoStart := false

	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-port":
			i++
			if i < len(args) {
				fmt.Sscanf(args[i], "%d", &port)
			}
		case "-scope":
			i++
			if i < len(args) {
				firewallScope = args[i]
			}
		case "-auto-start":
			autoStart = true
		case "-help":
			fmt.Println(`Usage: w2w setup-windows [flags]

Flags:
  -port         Port number (default: 9700)
  -scope        Firewall scope: interface or subnet (default: interface)
  -auto-start   Create auto-start shortcut`)
			return
		}
	}

	if err := setupWindows(port, firewallScope, autoStart); err != nil {
		fmt.Fprintf(os.Stderr, "Setup failed: %v\n", err)
		fmt.Fprintln(os.Stderr, "\nManual remediation:")
		fmt.Fprintln(os.Stderr, "  1. Create config directory: %APPDATA%\\w2w")
		fmt.Fprintln(os.Stderr, "  2. Create config file: w2w.yaml")
		fmt.Fprintln(os.Stderr, "  3. Add firewall rule: netsh advfirewall firewall add rule ...")
		os.Exit(1)
	}
}

func runServe(args []string) {
	cfg, _, err := config.LoadConfigFromCLI(append([]string{"serve"}, args...))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Starting W2W in serve mode on %s:%d\n", cfg.ListenHost, cfg.Port)
	// TODO: wire up listener, handshake, heartbeat, RPC
}

func runConnect(args []string) {
	cfg, _, err := config.LoadConfigFromCLI(append([]string{"connect"}, args...))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("Starting W2W in connect mode to %s:%d\n", cfg.Host, cfg.Port)
	// TODO: wire up dialer, handshake, heartbeat, RPC
}
