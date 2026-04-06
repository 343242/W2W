//go:build windows

package platform

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const isWindows = true
const isLinux = false

func ConfigDir() string {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		appData = filepath.Join(os.Getenv("USERPROFILE"), "AppData", "Roaming")
	}
	return filepath.Join(appData, "w2w")
}

func DefaultConfigPath() string {
	return filepath.Join(ConfigDir(), "w2w.yaml")
}

func StartupDir() string {
	return filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Start Menu", "Programs", "Startup")
}

func FirewallRuleName() string {
	return "W2W Bridge"
}

func SetupFirewall(port int, scope string) error {
	name := FirewallRuleName()
	_ = exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", fmt.Sprintf("name=%q", name)).Run()
	var remoteIP string
	switch scope {
	case "interface":
		wslIP := detectWSLInterfaceIP()
		if wslIP != "" {
			remoteIP = wslIP + "/32"
		} else {
			remoteIP = "172.16.0.0/12"
		}
	default:
		remoteIP = "172.16.0.0/12"
	}
	cmd := exec.Command("netsh", "advfirewall", "firewall", "add", "rule",
		fmt.Sprintf("name=%q", name),
		"dir=in",
		"action=allow",
		"protocol=TCP",
		fmt.Sprintf("localport=%d", port),
		fmt.Sprintf("remoteip=%s", remoteIP),
		"enable=yes",
		"profile=private",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("firewall rule creation failed: %s: %w", string(out), err)
	}
	return nil
}

func RemoveFirewall() error {
	name := FirewallRuleName()
	cmd := exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", fmt.Sprintf("name=%q", name))
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("firewall rule removal failed: %s: %w", string(out), err)
	}
	return nil
}

func GenerateSecret() (string, error) {
	return generateSecret()
}

func CreateStartupShortcut(exePath string) error {
	startupDir := StartupDir()
	if err := os.MkdirAll(startupDir, 0755); err != nil {
		return fmt.Errorf("create startup dir: %w", err)
	}
	lnkPath := filepath.Join(startupDir, "W2W Bridge.lnk")
	psScript := fmt.Sprintf(
		`$ws = New-Object -ComObject WScript.Shell; $sc = $ws.CreateShortcut('%s'); $sc.TargetPath = '%s'; $sc.Arguments = 'serve'; $sc.WindowStyle = 7; $sc.Save()`,
		lnkPath, exePath,
	)
	cmd := exec.Command("powershell", "-NoProfile", "-Command", psScript)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("create shortcut failed: %s: %w", string(out), err)
	}
	return nil
}

func IsAdmin() bool {
	_, err := os.Open("\\\\.\\PHYSICALDRIVE0")
	return err == nil
}

func detectWSLInterfaceIP() string {
	cmd := exec.Command("powershell", "-NoProfile", "-Command",
		"Get-NetIPAddress -AddressFamily IPv4 | Where-Object { $_.InterfaceAlias -match 'WSL|vEthernet' -and $_.PrefixOrigin -ne 'WellKnown' } | Select-Object -ExpandProperty IPAddress | Select-Object -First 1",
	)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	ip := strings.TrimSpace(string(out))
	if net.ParseIP(ip) == nil {
		return ""
	}
	return ip
}
