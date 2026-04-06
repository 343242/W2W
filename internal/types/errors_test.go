package types

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestAllRPCErrorCodes(t *testing.T) {
	codes := []ErrorCode{
		ErrNotSupported,
		ErrInvalidArgument,
		ErrRateLimited,
		ErrInternalError,
		ErrUnavailable,
	}
	for _, c := range codes {
		if c == "" {
			t.Errorf("RPC error code is empty")
		}
	}
}

func TestAllProtocolErrorCodes(t *testing.T) {
	codes := []ProtocolErrorCode{
		PErrHandshakeFailed,
		PErrProtocolVersionMismatch,
		PErrUnexpectedMessage,
		PErrInvalidHeader,
		PErrInvalidPayload,
	}
	for _, c := range codes {
		if c == "" {
			t.Errorf("Protocol error code is empty")
		}
	}
}

func TestAllLocalErrorCodes(t *testing.T) {
	codes := []LocalErrorCode{
		LErrTimeout,
		LErrConnectionClosed,
		LErrMaxInflightExceeded,
		LErrIDSpaceExhausted,
	}
	for _, c := range codes {
		if c == "" {
			t.Errorf("Local error code is empty")
		}
	}
}

func TestRPCErrorImplementsError(t *testing.T) {
	var err error = &RPCError{Code: ErrNotSupported, Message: "test"}
	if err.Error() != "test" {
		t.Errorf("expected 'test', got %q", err.Error())
	}
}

func TestRPCErrorJSONMarshal(t *testing.T) {
	e := &RPCError{Code: ErrInvalidArgument, Message: "bad input", Details: nil}
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	expected := `{"code":"INVALID_ARGUMENT","message":"bad input","details":{}}`
	if string(b) != expected {
		t.Errorf("expected %s, got %s", expected, string(b))
	}
}

func TestRPCErrorJSONMarshalWithDetails(t *testing.T) {
	details := json.RawMessage(`{"field":"method"}`)
	e := &RPCError{Code: ErrInternalError, Message: "oops", Details: details}
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"field":"method"`) {
		t.Errorf("expected details in output, got %s", string(b))
	}
}

func TestProtocolErrorImplementsError(t *testing.T) {
	var err error = &ProtocolError{Code: PErrInvalidHeader, Message: "bad header"}
	if err.Error() != "bad header" {
		t.Errorf("expected 'bad header', got %q", err.Error())
	}
}

func TestProtocolErrorJSONMarshal(t *testing.T) {
	e := &ProtocolError{Code: PErrHandshakeFailed, Message: "auth fail", Details: nil}
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	expected := `{"code":"HANDSHAKE_FAILED","message":"auth fail","details":{}}`
	if string(b) != expected {
		t.Errorf("expected %s, got %s", expected, string(b))
	}
}

func TestLocalErrorImplementsError(t *testing.T) {
	var err error = &LocalError{Code: LErrTimeout, Message: "request timed out"}
	if err.Error() != "request timed out" {
		t.Errorf("expected 'request timed out', got %q", err.Error())
	}
}

func TestRedactSecretsFromRPCError(t *testing.T) {
	secret := "my-secret-key-12345"
	e := &RPCError{Code: ErrInternalError, Message: "failed with my-secret-key-12345 in context"}
	redacted := RedactSecrets(e, secret)
	if strings.Contains(redacted.Error(), secret) {
		t.Errorf("secret not redacted: %s", redacted.Error())
	}
	if !strings.Contains(redacted.Error(), "<redacted>") {
		t.Errorf("expected <redacted> placeholder, got: %s", redacted.Error())
	}
}

func TestRedactSecretsFromProtocolError(t *testing.T) {
	secret := "super-secret"
	e := &ProtocolError{Code: PErrHandshakeFailed, Message: "handshake failed using super-secret"}
	redacted := RedactSecrets(e, secret)
	if strings.Contains(redacted.Error(), secret) {
		t.Errorf("secret not redacted: %s", redacted.Error())
	}
}

func TestRedactSecretsFromLocalError(t *testing.T) {
	secret := "dont-show-me"
	e := &LocalError{Code: LErrConnectionClosed, Message: "closed with dont-show-me"}
	redacted := RedactSecrets(e, secret)
	if strings.Contains(redacted.Error(), secret) {
		t.Errorf("secret not redacted: %s", redacted.Error())
	}
}

func TestRedactSecretsFromGenericError(t *testing.T) {
	secret := "generic-secret"
	e := errors.New("something broke with generic-secret here")
	redacted := RedactSecrets(e, secret)
	if strings.Contains(redacted.Error(), secret) {
		t.Errorf("secret not redacted: %s", redacted.Error())
	}
}

func TestRedactSecretsEmptyNoop(t *testing.T) {
	e := &RPCError{Code: ErrNotSupported, Message: "no secret here"}
	redacted := RedactSecrets(e, "")
	if redacted.Error() != e.Error() {
		t.Errorf("empty secret should be no-op")
	}
}

func TestRedactSecretsNilNoop(t *testing.T) {
	redacted := RedactSecrets(nil, "secret")
	if redacted != nil {
		t.Errorf("nil error should return nil")
	}
}

func TestRedactSecretsPreservesType(t *testing.T) {
	secret := "hide-me"
	e := &RPCError{Code: ErrRateLimited, Message: "rate limited hide-me please"}
	redacted := RedactSecrets(e, secret)
	rpc, ok := redacted.(*RPCError)
	if !ok {
		t.Fatal("expected *RPCError type preserved")
	}
	if rpc.Code != ErrRateLimited {
		t.Errorf("code changed: %s", rpc.Code)
	}
}
