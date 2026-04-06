package rpc

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"

	"github.com/instant/w2w/internal/protocol"
	"github.com/instant/w2w/internal/types"
)

// SupportResponse is the payload for w2w.support.
type SupportResponse struct {
	ProtocolVersion uint8            `json:"protocol_version"`
	Methods         []MethodInfo     `json:"methods"`
	Limits          SupportLimits    `json:"limits"`
	Implementation  Implementation   `json:"implementation"`
}

// SupportLimits reports the peer's operational limits.
type SupportLimits struct {
	MaxPayloadSize           uint32 `json:"max_payload_size"`
	MaxFrameLength           uint32 `json:"max_frame_length"`
	MaxInflight              int    `json:"max_inflight"`
	RequestTimeoutMs         int64  `json:"request_timeout_ms"`
	HeartbeatIntervalMs      int64  `json:"heartbeat_interval_ms"`
	DeadConnectionTimeoutMs  int64  `json:"dead_connection_timeout_ms"`
	HandlerConcurrency       int    `json:"handler_concurrency"`
}

// Implementation reports runtime identity information.
type Implementation struct {
	Name     string `json:"name"`
	Version  string `json:"version"`
	Platform string `json:"platform"`
	Role     string `json:"role"`
}

// W2WSupport handles w2w.support requests.
type W2WSupport struct {
	dispatcher *Dispatcher
	role       string
	version    string // build version from ldflags
	limits     SupportLimits
}

// NewW2WSupport creates a w2w.support handler.
func NewW2WSupport(dispatcher *Dispatcher, role string, buildVersion string, limits SupportLimits) *W2WSupport {
	return &W2WSupport{
		dispatcher: dispatcher,
		role:       role,
		version:    buildVersion,
		limits:     limits,
	}
}

func (s *W2WSupport) Handle(ctx context.Context, version int, payload json.RawMessage) (*CallResult, error) {
	// Payload must be empty
	if len(payload) > 0 && string(payload) != "{}" {
		return ErrorResult(types.ErrInvalidArgument,
			"w2w.support request payload must be empty"), nil
	}

	resp := SupportResponse{
		ProtocolVersion: protocol.ProtocolVersion,
		Methods:         s.dispatcher.ListMethods(),
		Limits:          s.limits,
		Implementation: Implementation{
			Name:     "w2w",
			Version:  s.version,
			Platform: runtime.GOOS,
			Role:     s.role,
		},
	}

	respBytes, err := json.Marshal(resp)
	if err != nil {
		return nil, err
	}

	return SuccessResult(respBytes), nil
}

func (s *W2WSupport) SupportedVersions() []int { return []int{1} }
func (s *W2WSupport) DefaultVersion() int       { return 1 }

// FormatMethodName formats a method name for error messages.
func FormatMethodName(method string, version int) string {
	if version > 1 {
		return fmt.Sprintf("%s@v%d", method, version)
	}
	return method
}
