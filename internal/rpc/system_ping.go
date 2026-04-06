package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/instant/w2w/internal/types"
)

// PingRequest is the payload for system.ping.
type PingRequest struct {
	Nonce string `json:"nonce,omitempty"`
}

// PingResponse is the payload for a successful system.ping result.
type PingResponse struct {
	Nonce       string `json:"nonce,omitempty"`
	TimestampMs int64  `json:"timestamp_ms"`
}

// SystemPing handles system.ping requests.
type SystemPing struct{}

func (p *SystemPing) Handle(ctx context.Context, version int, payload json.RawMessage) (*CallResult, error) {
	// Parse payload with strict field checking
	var req PingRequest
	if len(payload) > 0 && string(payload) != "{}" {
		decoder := json.NewDecoder(bytes.NewReader(payload))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&req); err != nil {
			return ErrorResult(types.ErrInvalidArgument,
				fmt.Sprintf("invalid system.ping payload: %v", err)), nil
		}
	}

	resp := PingResponse{
		Nonce:       req.Nonce,
		TimestampMs: time.Now().UnixMilli(),
	}

	respBytes, err := json.Marshal(resp)
	if err != nil {
		return nil, err
	}

	return SuccessResult(respBytes), nil
}

func (p *SystemPing) SupportedVersions() []int { return []int{1} }
func (p *SystemPing) DefaultVersion() int       { return 1 }
