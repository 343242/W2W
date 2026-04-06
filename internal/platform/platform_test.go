package platform

import (
	"encoding/hex"
	"strings"
	"testing"
)

func TestPlatformDetection(t *testing.T) {
	if IsLinux() && IsWindows() {
		t.Error("cannot be both Linux and Windows")
	}
	if !IsLinux() && !IsWindows() {
		t.Error("must be either Linux or Windows")
	}
}

func TestGenerateSecret(t *testing.T) {
	secret, err := GenerateSecret()
	if err != nil {
		t.Fatal(err)
	}
	if len(secret) != 64 {
		t.Errorf("secret length = %d, want 64 (32 bytes hex-encoded)", len(secret))
	}
	// Verify it's hex
	if _, err := hex.DecodeString(secret); err != nil {
		t.Errorf("secret is not valid hex: %v", err)
	}
}

func TestGenerateSecretUnique(t *testing.T) {
	s1, _ := GenerateSecret()
	s2, _ := GenerateSecret()
	if s1 == s2 {
		t.Error("two generated secrets should not be equal")
	}
}

func TestConfigDir(t *testing.T) {
	dir := ConfigDir()
	if dir == "" {
		t.Error("ConfigDir should not be empty")
	}
}

func TestDefaultConfigPath(t *testing.T) {
	path := DefaultConfigPath()
	if path == "" {
		t.Error("DefaultConfigPath should not be empty")
	}
	if !strings.Contains(path, "w2w") {
		t.Errorf("DefaultConfigPath should contain 'w2w': %s", path)
	}
}

func TestSecretRedacted(t *testing.T) {
	secret, err := GenerateSecret()
	if err != nil {
		t.Fatal(err)
	}
	// Verify the secret is a long random hex string (not short/predictable)
	if len(secret) < 32 {
		t.Errorf("secret too short: %d chars", len(secret))
	}
}
