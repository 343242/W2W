package rpc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/instant/w2w/internal/types"
)

// MethodNameRegex validates RPC method names per spec.
var MethodNameRegex = regexp.MustCompile(`^[a-z][a-z0-9]*(\.[a-z][a-z0-9_]*)+$`)

// CallRequest represents the JSON payload of a CALL frame.
type CallRequest struct {
	Method  string          `json:"method"`
	Version int             `json:"version,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// ParseCallRequest parses a CALL payload with strict unknown-field rejection.
func ParseCallRequest(data []byte) (*CallRequest, error) {
	var req CallRequest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		return nil, fmt.Errorf("invalid CALL payload: %w", err)
	}
	if err := req.Validate(); err != nil {
		return nil, err
	}
	return &req, nil
}

// Validate checks the CallRequest against spec rules.
func (r *CallRequest) Validate() error {
	if r.Method == "" {
		return fmt.Errorf("method is required: %w", types.ErrInvalidArgument)
	}
	if !MethodNameRegex.MatchString(r.Method) {
		return fmt.Errorf("invalid method name %q: must match %s: %w",
			r.Method, MethodNameRegex.String(), types.ErrInvalidArgument)
	}
	if r.Version < 0 {
		return fmt.Errorf("version must be positive: %w", types.ErrInvalidArgument)
	}
	if r.Version == 0 {
		r.Version = 1
	}
	if r.Payload == nil {
		r.Payload = json.RawMessage(`{}`)
	}
	return nil
}

// CallResult represents the JSON payload of a CALL_RESULT frame.
type CallResult struct {
	OK      bool            `json:"ok"`
	Payload json.RawMessage `json:"payload,omitempty"`
	Error   *types.RPCError `json:"error,omitempty"`
}

// SuccessResult creates a successful CallResult.
func SuccessResult(payload json.RawMessage) *CallResult {
	if payload == nil {
		payload = json.RawMessage(`{}`)
	}
	return &CallResult{OK: true, Payload: payload}
}

// ErrorResult creates a failed CallResult.
func ErrorResult(code types.ErrorCode, message string) *CallResult {
	return &CallResult{
		OK: false,
		Error: &types.RPCError{
			Code:    code,
			Message: message,
		},
	}
}

// Validate checks the CallResult against spec rules.
func (r *CallResult) Validate() error {
	if r.OK {
		if r.Error != nil {
			return fmt.Errorf("ok=true but error is present")
		}
	} else {
		if r.Error == nil {
			return fmt.Errorf("ok=false but error is missing")
		}
	}
	return nil
}
