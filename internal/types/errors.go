package types

import (
	"encoding/json"
	"fmt"
	"strings"
)

// RPC error codes sent in CALL_RESULT.error.code
type ErrorCode string

func (c ErrorCode) Error() string { return string(c) }

const (
	ErrNotSupported    ErrorCode = "NOT_SUPPORTED"
	ErrInvalidArgument ErrorCode = "INVALID_ARGUMENT"
	ErrRateLimited     ErrorCode = "RATE_LIMITED"
	ErrInternalError   ErrorCode = "INTERNAL_ERROR"
	ErrUnavailable     ErrorCode = "UNAVAILABLE"
	ErrConnectionClosed ErrorCode = "CONNECTION_CLOSED"
)

// Protocol error codes sent in ERROR.payload.code
type ProtocolErrorCode string

func (c ProtocolErrorCode) Error() string { return string(c) }

const (
	PErrHandshakeFailed         ProtocolErrorCode = "HANDSHAKE_FAILED"
	PErrProtocolVersionMismatch ProtocolErrorCode = "PROTOCOL_VERSION_MISMATCH"
	PErrUnexpectedMessage       ProtocolErrorCode = "UNEXPECTED_MESSAGE"
	PErrInvalidHeader           ProtocolErrorCode = "INVALID_HEADER"
	PErrInvalidPayload          ProtocolErrorCode = "INVALID_PAYLOAD"
)

// Local error codes never sent on the wire
type LocalErrorCode string

func (c LocalErrorCode) Error() string { return string(c) }

const (
	LErrTimeout             LocalErrorCode = "TIMEOUT"
	LErrConnectionClosed    LocalErrorCode = "CONNECTION_CLOSED"
	LErrMaxInflightExceeded LocalErrorCode = "MAX_INFLIGHT_EXCEEDED"
	LErrIDSpaceExhausted    LocalErrorCode = "ID_SPACE_EXHAUSTED"
)

// RPCError is returned inside CALL_RESULT when ok=false.
type RPCError struct {
	Code    ErrorCode       `json:"code"`
	Message string          `json:"message"`
	Details json.RawMessage `json:"details"`
}

func (e *RPCError) Error() string {
	return e.Message
}

func (e *RPCError) MarshalJSON() ([]byte, error) {
	details := e.Details
	if details == nil {
		details = json.RawMessage(`{}`)
	}
	return json.Marshal(&struct {
		Code    ErrorCode       `json:"code"`
		Message string          `json:"message"`
		Details json.RawMessage `json:"details"`
	}{
		Code:    e.Code,
		Message: e.Message,
		Details: details,
	})
}

// ProtocolError is sent in ERROR frames for transport-level violations.
type ProtocolError struct {
	Code    ProtocolErrorCode `json:"code"`
	Message string            `json:"message"`
	Details json.RawMessage   `json:"details"`
}

func (e *ProtocolError) Error() string {
	return e.Message
}

func (e *ProtocolError) MarshalJSON() ([]byte, error) {
	details := e.Details
	if details == nil {
		details = json.RawMessage(`{}`)
	}
	return json.Marshal(&struct {
		Code    ProtocolErrorCode `json:"code"`
		Message string            `json:"message"`
		Details json.RawMessage   `json:"details"`
	}{
		Code:    e.Code,
		Message: e.Message,
		Details: details,
	})
}

// LocalError is a local caller error that is never sent on the wire.
type LocalError struct {
	Code    LocalErrorCode
	Message string
}

func (e *LocalError) Error() string {
	return e.Message
}

// RedactSecrets replaces any occurrence of secret in err's message with "<redacted>".
// If secret is empty, err is returned unchanged.
func RedactSecrets(err error, secret string) error {
	if secret == "" || err == nil {
		return err
	}
	msg := strings.ReplaceAll(err.Error(), secret, "<redacted>")
	switch e := err.(type) {
	case *RPCError:
		return &RPCError{Code: e.Code, Message: msg, Details: e.Details}
	case *ProtocolError:
		return &ProtocolError{Code: e.Code, Message: msg, Details: e.Details}
	case *LocalError:
		return &LocalError{Code: e.Code, Message: msg}
	default:
		return fmt.Errorf("%s", msg)
	}
}
