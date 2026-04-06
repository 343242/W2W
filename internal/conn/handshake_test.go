package conn

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"github.com/instant/w2w/internal/protocol"
)

// --- Token computation tests ---

func TestComputeAndVerifyToken(t *testing.T) {
	secret := "my-test-secret"
	ts := time.Now().UnixMilli()

	token := ComputeHandshakeToken(secret, ts)
	if token == "" {
		t.Fatal("token should not be empty")
	}

	if !VerifyHandshakeToken(secret, ts, token) {
		t.Error("token verification should succeed with correct secret and timestamp")
	}
}

func TestTokenWrongSecret(t *testing.T) {
	ts := time.Now().UnixMilli()
	token := ComputeHandshakeToken("correct-secret", ts)

	if VerifyHandshakeToken("wrong-secret", ts, token) {
		t.Error("token verification should fail with wrong secret")
	}
}

func TestTokenWrongTimestamp(t *testing.T) {
	secret := "test-secret"
	token := ComputeHandshakeToken(secret, 1000000)

	if VerifyHandshakeToken(secret, 2000000, token) {
		t.Error("token verification should fail with wrong timestamp")
	}
}

func TestTokenEmptySecret(t *testing.T) {
	ts := time.Now().UnixMilli()
	token := ComputeHandshakeToken("", ts)

	// Empty secret still produces a token (HMAC of empty key)
	if token == "" {
		t.Error("HMAC with empty key should still produce a token")
	}
}

// --- Validation tests ---

func TestValidateSharedSecretSuccess(t *testing.T) {
	secret := "bridge-secret-123"
	ts := time.Now().UnixMilli()
	token := ComputeHandshakeToken(secret, ts)

	req := &HandshakeRequest{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "shared_secret",
		TimestampMs:     ts,
		Token:           token,
	}

	cfg := &HandshakeConfig{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "shared_secret",
		Secret:          secret,
		MaxSkew:         60 * time.Second,
	}

	ack, err := ValidateHandshake(req, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !ack.OK {
		t.Error("ack should be OK")
	}
	if ack.ProtocolVersion != protocol.ProtocolVersion {
		t.Errorf("ack version = %d, want %d", ack.ProtocolVersion, protocol.ProtocolVersion)
	}
	if ack.AuthMode != "shared_secret" {
		t.Errorf("ack auth_mode = %q", ack.AuthMode)
	}
}

func TestValidateSharedSecretInvalidHMAC(t *testing.T) {
	req := &HandshakeRequest{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "shared_secret",
		TimestampMs:     time.Now().UnixMilli(),
		Token:           "invalid-token-base64==",
	}

	cfg := &HandshakeConfig{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "shared_secret",
		Secret:          "real-secret",
		MaxSkew:         60 * time.Second,
	}

	_, err := ValidateHandshake(req, cfg)
	if err == nil {
		t.Error("expected error for invalid HMAC")
	}
}

func TestValidateSharedSecretClockSkew(t *testing.T) {
	secret := "test-secret"
	// Timestamp 2 minutes in the past
	oldTs := time.Now().Add(-2 * time.Minute).UnixMilli()
	token := ComputeHandshakeToken(secret, oldTs)

	req := &HandshakeRequest{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "shared_secret",
		TimestampMs:     oldTs,
		Token:           token,
	}

	cfg := &HandshakeConfig{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "shared_secret",
		Secret:          secret,
		MaxSkew:         60 * time.Second, // 60s max, timestamp is 120s old
	}

	_, err := ValidateHandshake(req, cfg)
	if err == nil {
		t.Error("expected error for clock skew exceeded")
	}
}

func TestValidateSharedSecretMissingTimestamp(t *testing.T) {
	req := &HandshakeRequest{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "shared_secret",
		TimestampMs:     0, // missing
		Token:           "sometoken",
	}

	cfg := &HandshakeConfig{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "shared_secret",
		Secret:          "secret",
		MaxSkew:         60 * time.Second,
	}

	_, err := ValidateHandshake(req, cfg)
	if err == nil {
		t.Error("expected error for missing timestamp")
	}
}

func TestValidateSharedSecretMissingToken(t *testing.T) {
	req := &HandshakeRequest{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "shared_secret",
		TimestampMs:     time.Now().UnixMilli(),
		Token:           "", // missing
	}

	cfg := &HandshakeConfig{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "shared_secret",
		Secret:          "secret",
		MaxSkew:         60 * time.Second,
	}

	_, err := ValidateHandshake(req, cfg)
	if err == nil {
		t.Error("expected error for missing token")
	}
}

func TestValidateInsecureSuccess(t *testing.T) {
	req := &HandshakeRequest{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "insecure",
	}

	cfg := &HandshakeConfig{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "insecure",
		Secret:          "",
		MaxSkew:         60 * time.Second,
	}

	ack, err := ValidateHandshake(req, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !ack.OK {
		t.Error("insecure ack should be OK")
	}
	if ack.AuthMode != "insecure" {
		t.Errorf("ack auth_mode = %q", ack.AuthMode)
	}
}

func TestValidateAuthModeMismatch(t *testing.T) {
	req := &HandshakeRequest{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "insecure",
	}

	cfg := &HandshakeConfig{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "shared_secret",
		Secret:          "secret",
		MaxSkew:         60 * time.Second,
	}

	_, err := ValidateHandshake(req, cfg)
	if err == nil {
		t.Error("expected error for auth mode mismatch")
	}
}

func TestValidateVersionMismatch(t *testing.T) {
	req := &HandshakeRequest{
		ProtocolVersion: 99,
		AuthMode:        "insecure",
	}

	cfg := &HandshakeConfig{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "insecure",
		MaxSkew:         60 * time.Second,
	}

	_, err := ValidateHandshake(req, cfg)
	if err == nil {
		t.Error("expected error for version mismatch")
	}
}

// --- Round-trip handshake over pipe ---

func TestHandshakeRoundTripSharedSecret(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	secret := "round-trip-secret"
	cfg := &HandshakeConfig{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "shared_secret",
		Secret:          secret,
		MaxSkew:         60 * time.Second,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Server side in goroutine
	serverErr := make(chan error, 1)
	go func() {
		serverErr <- PerformServerHandshake(ctx, protocol.NewFramer(serverConn), cfg)
	}()

	// Client side
	if err := PerformClientHandshake(ctx, protocol.NewFramer(clientConn), protocol.ProtocolVersion, "shared_secret", secret); err != nil {
		t.Fatalf("client handshake: %v", err)
	}

	if err := <-serverErr; err != nil {
		t.Fatalf("server handshake: %v", err)
	}
}

func TestHandshakeRoundTripInsecure(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	cfg := &HandshakeConfig{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "insecure",
		Secret:          "",
		MaxSkew:         60 * time.Second,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	serverErr := make(chan error, 1)
	go func() {
		serverErr <- PerformServerHandshake(ctx, protocol.NewFramer(serverConn), cfg)
	}()

	if err := PerformClientHandshake(ctx, protocol.NewFramer(clientConn), protocol.ProtocolVersion, "insecure", ""); err != nil {
		t.Fatalf("client handshake: %v", err)
	}

	if err := <-serverErr; err != nil {
		t.Fatalf("server handshake: %v", err)
	}
}

func TestHandshakeRoundTripWrongSecret(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	cfg := &HandshakeConfig{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "shared_secret",
		Secret:          "correct-secret",
		MaxSkew:         60 * time.Second,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	serverErr := make(chan error, 1)
	go func() {
		serverErr <- PerformServerHandshake(ctx, protocol.NewFramer(serverConn), cfg)
	}()

	err := PerformClientHandshake(ctx, protocol.NewFramer(clientConn), protocol.ProtocolVersion, "shared_secret", "wrong-secret")
	if err == nil {
		t.Error("expected error for wrong secret")
	}

	// Server should also fail
	if err := <-serverErr; err == nil {
		t.Error("server should also fail for wrong secret")
	}
}

func TestHandshakeRejectsNonHandshakeFrame(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer clientConn.Close()
	defer serverConn.Close()

	cfg := &HandshakeConfig{
		ProtocolVersion: protocol.ProtocolVersion,
		AuthMode:        "insecure",
		MaxSkew:         60 * time.Second,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Client sends a HEARTBEAT instead of HANDSHAKE
	go func() {
		framer := protocol.NewFramer(clientConn)
		frame := protocol.NewControlFrame(protocol.MsgHeartbeat, nil)
		framer.WriteFrame(ctx, frame)
	}()

	_, err := ReceiveHandshake(ctx, protocol.NewFramer(serverConn), cfg)
	if err == nil {
		t.Error("expected error for non-handshake frame")
	}
}

func TestHandshakeJSONPayload(t *testing.T) {
	// Verify handshake payload structure matches spec
	ts := time.Now().UnixMilli()
	req := &HandshakeRequest{
		ProtocolVersion: 1,
		AuthMode:        "shared_secret",
		TimestampMs:     ts,
		Token:           ComputeHandshakeToken("secret", ts),
	}

	data, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}

	// Verify it's valid JSON with expected fields
	var parsed map[string]interface{}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}

	requiredFields := []string{"protocol_version", "auth_mode", "timestamp_ms", "token"}
	for _, f := range requiredFields {
		if _, ok := parsed[f]; !ok {
			t.Errorf("missing field %q in handshake payload", f)
		}
	}
}

func TestHandshakeAckJSONPayload(t *testing.T) {
	ack := &HandshakeAck{
		OK:              true,
		ProtocolVersion: 1,
		AuthMode:        "shared_secret",
	}

	data, err := json.Marshal(ack)
	if err != nil {
		t.Fatal(err)
	}

	var parsed map[string]interface{}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}

	if ok, _ := parsed["ok"].(bool); !ok {
		t.Error("ok should be true")
	}
	// ACK has only ok, protocol_version, auth_mode — no methods, no capabilities
	requiredFields := []string{"ok", "protocol_version", "auth_mode"}
	for _, f := range requiredFields {
		if _, ok := parsed[f]; !ok {
			t.Errorf("missing field %q in handshake_ack payload", f)
		}
	}

	// Should NOT have methods or capabilities
	forbiddenFields := []string{"methods", "capabilities"}
	for _, f := range forbiddenFields {
		if _, ok := parsed[f]; ok {
			t.Errorf("handshake_ack should not have %q field", f)
		}
	}
}

func TestHandshakeUnknownFieldsRejected(t *testing.T) {
	// Spec: unknown top-level fields in HANDSHAKE are protocol violations
	// Create a handshake payload with an unknown field
	payload := []byte(`{"protocol_version":1,"auth_mode":"insecure","unknown_field":true}`)

	var req HandshakeRequest
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()

	err := decoder.Decode(&req)
	if err == nil {
		t.Error("expected error for unknown fields in handshake payload")
	}
}
