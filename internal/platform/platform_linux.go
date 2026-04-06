//go:build linux

package platform

import "os"

const isWindows = false
const isLinux = true

func ConfigDir() string {
	return "/etc/w2w"
}

func DefaultConfigPath() string {
	return ConfigDir() + "/w2w.yaml"
}
func StartupDir() string { return "" }
func FirewallRuleName() string { return "" }
func SetupFirewall(port int, scope string) error { return nil }
func RemoveFirewall() error { return nil }
func GenerateSecret() (string, error) {
	return generateSecret()
}
func IsAdmin() bool {
	return os.Geteuid() == 0
}
