package conn

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"strings"
)

// DiscoverWSLHost attempts to find the Windows host IP from within WSL2.
// Discovery chain: /etc/resolv.conf -> ip route default gateway -> fallback.
// Returns empty string if discovery fails.
func DiscoverWSLHost(ctx context.Context) string {
	// Method 1: /etc/resolv.conf nameserver
	if host := discoverFromResolveConf(); host != "" {
		return host
	}

	// Method 2: ip route default gateway
	if host := discoverFromIPRoute(); host != "" {
		return host
	}

	return ""
}

// discoverFromResolveConf reads /etc/resolv.conf and extracts the nameserver.
func discoverFromResolveConf() string {
	f, err := os.Open("/etc/resolv.conf")
	if err != nil {
		return ""
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "#") || line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "nameserver" {
			ip := fields[1]
			if isValidCandidate(ip) {
				return ip
			}
		}
	}
	return ""
}

// discoverFromIPRoute parses the default route to find the gateway IP.
func discoverFromIPRoute() string {
	// Read from /proc/net/route instead of shelling out
	f, err := os.Open("/proc/net/route")
	if err != nil {
		return ""
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 3 {
			continue
		}
		// Default route has destination "00000000"
		if fields[1] == "00000000" {
			gateway := fields[2]
			ip := hexToIP(gateway)
			if ip != "" && isValidCandidate(ip) {
				return ip
			}
		}
	}
	return ""
}

// hexToIP converts a hex IP from /proc/net/route to dotted decimal.
func hexToIP(hex string) string {
	if len(hex) != 8 {
		return ""
	}
	var octets [4]byte
	for i := 0; i < 4; i++ {
		var val byte
		for _, c := range hex[i*2 : i*2+2] {
			val <<= 4
			switch {
			case c >= '0' && c <= '9':
				val |= byte(c - '0')
			case c >= 'a' && c <= 'f':
				val |= byte(c - 'a' + 10)
			case c >= 'A' && c <= 'F':
				val |= byte(c - 'A' + 10)
			default:
				return ""
			}
		}
		// /proc/net/route stores IP in little-endian
		octets[3-i] = val
	}
	return fmt.Sprintf("%d.%d.%d.%d", octets[0], octets[1], octets[2], octets[3])
}

// isValidCandidate checks if an IP is a plausible Windows host address.
func isValidCandidate(ipStr string) bool {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}

	// Must be IPv4
	ip = ip.To4()
	if ip == nil {
		return false
	}

	// Reject loopback
	if ip.IsLoopback() {
		return false
	}

	// Reject multicast
	if ip.IsMulticast() {
		return false
	}

	// Reject unspecified (0.0.0.0)
	if ip.IsUnspecified() {
		return false
	}

	// Reject link-local (169.254.x.x) — not useful for WSL NAT
	if ip[0] == 169 && ip[1] == 254 {
		return false
	}

	return true
}

// ResolveHost performs the full discovery chain with configured fallback.
// On each connect attempt, re-run discovery rather than caching.
func ResolveHost(ctx context.Context, configuredHost string) (string, error) {
	// Try dynamic discovery first
	discovered := DiscoverWSLHost(ctx)
	if discovered != "" {
		return discovered, nil
	}

	// Fall back to configured host
	if configuredHost != "" {
		return configuredHost, nil
	}

	return "", fmt.Errorf("host discovery failed and no fallback host configured")
}
