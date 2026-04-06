package platform

import (
	"crypto/rand"
	"encoding/hex"
)

// generateSecret creates a 32-byte random hex-encoded secret.
func generateSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
