package conn

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"

	"github.com/instant/w2w/internal/protocol"
)

// HandshakeRequest is the payload sent by the connect side in a HANDSHAKE frame.
type HandshakeRequest struct {
	ProtocolVersion uint8  `json:"protocol_version"`
	AuthMode        string `json:"auth_mode"`
	TimestampMs     int64  `json:"timestamp_ms,omitempty"`
	Token           string `json:"token,omitempty"`
}

// HandshakeAck is the payload sent by the serve side in a HANDSHAKE_ACK frame.
type HandshakeAck struct {
	OK              bool   `json:"ok"`
	ProtocolVersion uint8  `json:"protocol_version"`
	AuthMode        string `json:"auth_mode"`
}

// HandshakeConfig holds the parameters needed for handshake validation.
type HandshakeConfig struct {
	ProtocolVersion uint8
	AuthMode        string
	Secret          string
	MaxSkew         time.Duration
}

// ComputeHandshakeToken generates the HMAC-SHA256 token for shared-secret auth.
func ComputeHandshakeToken(secret string, timestampMs int64) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(fmt.Sprintf("%d", timestampMs)))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// VerifyHandshakeToken checks that the provided token matches the expected HMAC.
func VerifyHandshakeToken(secret string, timestampMs int64, token string) bool {
	expected := ComputeHandshakeToken(secret, timestampMs)
	return hmac.Equal([]byte(expected), []byte(token))
}

// ValidateHandshake performs server-side handshake validation.
// Returns a HandshakeAck if valid, or an error describing why validation failed.
func ValidateHandshake(req *HandshakeRequest, cfg *HandshakeConfig) (*HandshakeAck, error) {
	// Check protocol version
	if req.ProtocolVersion != cfg.ProtocolVersion {
		return nil, fmt.Errorf("protocol version mismatch: got %d, want %d",
			req.ProtocolVersion, cfg.ProtocolVersion)
	}

	// Check auth mode matches
	if req.AuthMode != cfg.AuthMode {
		return nil, fmt.Errorf("auth mode mismatch: got %q, want %q",
			req.AuthMode, cfg.AuthMode)
	}

	switch cfg.AuthMode {
	case "shared_secret":
		return validateSharedSecretHandshake(req, cfg)
	case "insecure":
		return validateInsecureHandshake(req)
	default:
		return nil, fmt.Errorf("unsupported auth mode: %q", cfg.AuthMode)
	}
}

func validateSharedSecretHandshake(req *HandshakeRequest, cfg *HandshakeConfig) (*HandshakeAck, error) {
	if req.TimestampMs == 0 {
		return nil, fmt.Errorf("missing timestamp_ms in shared_secret handshake")
	}
	if req.Token == "" {
		return nil, fmt.Errorf("missing token in shared_secret handshake")
	}

	// Check clock skew
	now := time.Now().UnixMilli()
	skew := abs64(now - req.TimestampMs)
	maxSkewMs := cfg.MaxSkew.Milliseconds()
	if skew > maxSkewMs {
		return nil, fmt.Errorf("clock skew too large: %dms > %dms", skew, maxSkewMs)
	}

	// Verify HMAC
	if !VerifyHandshakeToken(cfg.Secret, req.TimestampMs, req.Token) {
		return nil, fmt.Errorf("HMAC verification failed")
	}

	return &HandshakeAck{
		OK:              true,
		ProtocolVersion: cfg.ProtocolVersion,
		AuthMode:        cfg.AuthMode,
	}, nil
}

func validateInsecureHandshake(req *HandshakeRequest) (*HandshakeAck, error) {
	// Insecure mode: no timestamp or token needed
	// But we still reject if extra fields present (checked by caller)
	return &HandshakeAck{
		OK:              true,
		ProtocolVersion: req.ProtocolVersion,
		AuthMode:        "insecure",
	}, nil
}

// SendHandshake creates and sends a HANDSHAKE frame from the connect side.
func SendHandshake(ctx context.Context, framer *protocol.Framer, protocolVersion uint8, authMode string, secret string) error {
	req := &HandshakeRequest{
		ProtocolVersion: protocolVersion,
		AuthMode:        authMode,
	}

	if authMode == "shared_secret" {
		now := time.Now().UnixMilli()
		req.TimestampMs = now
		req.Token = ComputeHandshakeToken(secret, now)
	}

	payload, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("marshal handshake: %w", err)
	}

	frame := protocol.NewControlFrame(protocol.MsgHandshake, payload)
	return framer.WriteFrame(ctx, frame)
}

// ReceiveHandshake reads and validates a HANDSHAKE frame on the serve side.
func ReceiveHandshake(ctx context.Context, framer *protocol.Framer, cfg *HandshakeConfig) (*HandshakeAck, error) {
	frame, err := framer.ReadFrame(ctx)
	if err != nil {
		return nil, fmt.Errorf("read handshake frame: %w", err)
	}

	if frame.MessageType != protocol.MsgHandshake {
		return nil, fmt.Errorf("expected HANDSHAKE (0x%04X), got 0x%04X",
			protocol.MsgHandshake, frame.MessageType)
	}

	var req HandshakeRequest
	decoder := json.NewDecoder(bytes.NewReader(frame.Payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		return nil, fmt.Errorf("invalid handshake payload: %w", err)
	}

	ack, err := ValidateHandshake(&req, cfg)
	if err != nil {
		return nil, fmt.Errorf("handshake validation failed: %w", err)
	}

	return ack, nil
}

// SendHandshakeAck sends a HANDSHAKE_ACK frame from the serve side.
func SendHandshakeAck(ctx context.Context, framer *protocol.Framer, ack *HandshakeAck) error {
	payload, err := json.Marshal(ack)
	if err != nil {
		return fmt.Errorf("marshal handshake ack: %w", err)
	}

	frame := protocol.NewControlFrame(protocol.MsgHandshakeAck, payload)
	return framer.WriteFrame(ctx, frame)
}

// ReceiveHandshakeAck reads a HANDSHAKE_ACK on the connect side.
func ReceiveHandshakeAck(ctx context.Context, framer *protocol.Framer, expectedVersion uint8, expectedAuthMode string) error {
	frame, err := framer.ReadFrame(ctx)
	if err != nil {
		return fmt.Errorf("read handshake ack: %w", err)
	}

	if frame.MessageType != protocol.MsgHandshakeAck {
		return fmt.Errorf("expected HANDSHAKE_ACK (0x%04X), got 0x%04X",
			protocol.MsgHandshakeAck, frame.MessageType)
	}

	var ack HandshakeAck
	if err := json.Unmarshal(frame.Payload, &ack); err != nil {
		return fmt.Errorf("invalid handshake ack payload: %w", err)
	}

	if !ack.OK {
		return fmt.Errorf("handshake rejected by peer")
	}

	if ack.ProtocolVersion != expectedVersion {
		return fmt.Errorf("protocol version mismatch in ack: got %d, want %d",
			ack.ProtocolVersion, expectedVersion)
	}

	if ack.AuthMode != expectedAuthMode {
		return fmt.Errorf("auth mode mismatch in ack: got %q, want %q",
			ack.AuthMode, expectedAuthMode)
	}

	return nil
}

// PerformClientHandshake runs the full client-side handshake sequence.
func PerformClientHandshake(ctx context.Context, framer *protocol.Framer, protocolVersion uint8, authMode string, secret string) error {
	if err := SendHandshake(ctx, framer, protocolVersion, authMode, secret); err != nil {
		return fmt.Errorf("send handshake: %w", err)
	}

	if err := ReceiveHandshakeAck(ctx, framer, protocolVersion, authMode); err != nil {
		return fmt.Errorf("receive handshake ack: %w", err)
	}

	return nil
}

// PerformServerHandshake runs the full server-side handshake sequence.
func PerformServerHandshake(ctx context.Context, framer *protocol.Framer, cfg *HandshakeConfig) error {
	ack, err := ReceiveHandshake(ctx, framer, cfg)
	if err != nil {
		return err
	}

	return SendHandshakeAck(ctx, framer, ack)
}

func abs64(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}
