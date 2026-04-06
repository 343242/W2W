package rpc

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/instant/w2w/internal/types"
)

// --- Types tests ---

func TestMethodNameRegex(t *testing.T) {
	valid := []string{
		"system.ping",
		"w2w.support",
		"exec.run",
		"fs.stat",
		"a.b",
		"abc.def.ghi",
		"x.y_z",
	}
	for _, name := range valid {
		if !MethodNameRegex.MatchString(name) {
			t.Errorf("method %q should be valid", name)
		}
	}

	invalid := []string{
		"",
		"system",
		"System.Ping",
		"system.Ping",
		"1system.ping",
		"_system.ping",
		"system..ping",
		".system.ping",
		"system.ping.",
		"sys tem.ping",
		"system.p&ing",
	}
	for _, name := range invalid {
		if MethodNameRegex.MatchString(name) {
			t.Errorf("method %q should be invalid", name)
		}
	}
}

func TestCallRequestValidation(t *testing.T) {
	tests := []struct {
		name    string
		req     *CallRequest
		wantErr bool
	}{
		{"valid", &CallRequest{Method: "system.ping"}, false},
		{"with version", &CallRequest{Method: "system.ping", Version: 1}, false},
		{"with payload", &CallRequest{Method: "system.ping", Payload: json.RawMessage(`{"nonce":"abc"}`)}, false},
		{"empty method", &CallRequest{Method: ""}, true},
		{"invalid method", &CallRequest{Method: "invalid"}, true},
		{"uppercase method", &CallRequest{Method: "System.Ping"}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.req.Validate()
			if tc.wantErr && err == nil {
				t.Error("expected error")
			}
			if !tc.wantErr && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

func TestCallRequestVersionDefault(t *testing.T) {
	req := &CallRequest{Method: "system.ping", Version: 0}
	if err := req.Validate(); err != nil {
		t.Fatal(err)
	}
	if req.Version != 1 {
		t.Errorf("version = %d, want 1 (default)", req.Version)
	}
}

func TestCallRequestPayloadDefault(t *testing.T) {
	req := &CallRequest{Method: "system.ping"}
	if err := req.Validate(); err != nil {
		t.Fatal(err)
	}
	if string(req.Payload) != `{}` {
		t.Errorf("payload = %s, want {}", string(req.Payload))
	}
}

func TestCallResultValidation(t *testing.T) {
	tests := []struct {
		name    string
		result  *CallResult
		wantErr bool
	}{
		{"success", &CallResult{OK: true, Payload: json.RawMessage(`{}`)}, false},
		{"success no payload", &CallResult{OK: true}, false},
		{"error", &CallResult{OK: false, Error: &types.RPCError{Code: types.ErrNotSupported, Message: "not found"}}, false},
		{"ok but has error", &CallResult{OK: true, Error: &types.RPCError{Code: types.ErrInternalError}}, true},
		{"not ok but no error", &CallResult{OK: false}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.result.Validate()
			if tc.wantErr && err == nil {
				t.Error("expected error")
			}
			if !tc.wantErr && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

func TestSuccessResult(t *testing.T) {
	r := SuccessResult(json.RawMessage(`{"pong":true}`))
	if !r.OK {
		t.Error("should be OK")
	}
	if r.Error != nil {
		t.Error("error should be nil")
	}
}

func TestErrorResult(t *testing.T) {
	r := ErrorResult(types.ErrRateLimited, "too many requests")
	if r.OK {
		t.Error("should not be OK")
	}
	if r.Error == nil {
		t.Fatal("error should not be nil")
	}
	if r.Error.Code != types.ErrRateLimited {
		t.Errorf("code = %s, want RATE_LIMITED", r.Error.Code)
	}
}

// --- Request ID tests ---

func TestRequestIDParityWSL(t *testing.T) {
	m := NewRequestIDManager("wsl", 256)
	for i := 0; i < 100; i++ {
		id, _, err := m.Allocate()
		if err != nil {
			t.Fatal(err)
		}
		if id%2 == 0 {
			t.Errorf("WSL ID %d should be odd", id)
		}
	}
}

func TestRequestIDParityWindows(t *testing.T) {
	m := NewRequestIDManager("windows", 256)
	for i := 0; i < 100; i++ {
		id, _, err := m.Allocate()
		if err != nil {
			t.Fatal(err)
		}
		if id%2 != 0 {
			t.Errorf("Windows ID %d should be even", id)
		}
	}
}

func TestRequestIDMaxInflight(t *testing.T) {
	m := NewRequestIDManager("wsl", 5)
	for i := 0; i < 5; i++ {
		_, _, err := m.Allocate()
		if err != nil {
			t.Fatal(err)
		}
	}
	// 6th should fail
	_, _, err := m.Allocate()
	if err == nil {
		t.Error("expected MAX_INFLIGHT_EXCEEDED")
	}
	if !strings.Contains(err.Error(), "max inflight") {
		t.Errorf("error should mention max inflight: %v", err)
	}
}

func TestRequestIDDeliverAndTimeout(t *testing.T) {
	m := NewRequestIDManager("wsl", 256)

	id, ch, err := m.Allocate()
	if err != nil {
		t.Fatal(err)
	}

	// Deliver result
	result := SuccessResult(json.RawMessage(`{"ok":true}`))
	if !m.Deliver(id, result) {
		t.Error("deliver should succeed for active ID")
	}

	got := <-ch
	if !got.OK {
		t.Error("result should be OK")
	}

	// Deliver again for same ID (late result)
	if m.Deliver(id, SuccessResult(nil)) {
		t.Error("second deliver should fail for inactive ID")
	}
}

func TestRequestIDTimeout(t *testing.T) {
	m := NewRequestIDManager("wsl", 256)

	id, ch, err := m.Allocate()
	if err != nil {
		t.Fatal(err)
	}

	m.Timeout(id)

	// Channel should be closed
	_, ok := <-ch
	if ok {
		t.Error("channel should be closed after timeout")
	}
}

func TestRequestIDFailAll(t *testing.T) {
	m := NewRequestIDManager("wsl", 256)

	var chs []<-chan *CallResult
	for i := 0; i < 10; i++ {
		_, ch, err := m.Allocate()
		if err != nil {
			t.Fatal(err)
		}
		chs = append(chs, ch)
	}

	m.FailAll()

	for i, ch := range chs {
		got := <-ch
		if got.OK {
			t.Errorf("result %d should be error", i)
		}
		if got.Error.Code != types.ErrConnectionClosed {
			t.Errorf("result %d code = %s, want CONNECTION_CLOSED", i, got.Error.Code)
		}
	}

	if m.InflightCount() != 0 {
		t.Errorf("inflight = %d, want 0", m.InflightCount())
	}
}

func TestRequestIDConcurrency(t *testing.T) {
	m := NewRequestIDManager("wsl", 1000)
	var wg sync.WaitGroup
	errors := make([]error, 500)

	for i := 0; i < 500; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, _, errors[idx] = m.Allocate()
		}(i)
	}
	wg.Wait()

	successCount := 0
	for _, e := range errors {
		if e == nil {
			successCount++
		}
	}
	if successCount != 500 {
		t.Errorf("expected 500 successful allocations, got %d", successCount)
	}
	if m.InflightCount() != 500 {
		t.Errorf("inflight = %d, want 500", m.InflightCount())
	}
}

func TestRequestIDReset(t *testing.T) {
	m := NewRequestIDManager("wsl", 256)
	for i := 0; i < 10; i++ {
		m.Allocate()
	}
	m.Reset()
	if m.InflightCount() != 0 {
		t.Errorf("after reset, inflight = %d, want 0", m.InflightCount())
	}
	if m.IsExhausted() {
		t.Error("after reset, should not be exhausted")
	}
}

// --- Dispatcher tests ---

func TestDispatcherUnknownMethod(t *testing.T) {
	d := NewDispatcher(10)
	req := &CallRequest{Method: "unknown.method"}
	result := d.Dispatch(context.Background(), req)
	if result.OK {
		t.Error("unknown method should fail")
	}
	if result.Error.Code != types.ErrNotSupported {
		t.Errorf("code = %s, want NOT_SUPPORTED", result.Error.Code)
	}
}

func TestDispatcherUnsupportedVersion(t *testing.T) {
	d := NewDispatcher(10)
	d.Register("test.ping", &MethodFunc{
		Fn: func(ctx context.Context, v int, p json.RawMessage) (*CallResult, error) {
			return SuccessResult(nil), nil
		},
		Versions: []int{1},
		DefVer:   1,
	})

	req := &CallRequest{Method: "test.ping", Version: 99}
	result := d.Dispatch(context.Background(), req)
	if result.OK {
		t.Error("unsupported version should fail")
	}
	if result.Error.Code != types.ErrNotSupported {
		t.Errorf("code = %s, want NOT_SUPPORTED", result.Error.Code)
	}
}

func TestDispatcherRateLimited(t *testing.T) {
	d := NewDispatcher(2) // very low concurrency
	d.Register("slow.method", &MethodFunc{
		Fn: func(ctx context.Context, v int, p json.RawMessage) (*CallResult, error) {
			time.Sleep(100 * time.Millisecond)
			return SuccessResult(nil), nil
		},
		Versions: []int{1},
		DefVer:   1,
	})

	// Start 2 slow calls to fill the semaphore
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d.Dispatch(context.Background(), &CallRequest{Method: "slow.method"})
		}()
	}

	time.Sleep(10 * time.Millisecond) // let goroutines start

	// 3rd call should be rate limited
	req := &CallRequest{Method: "slow.method"}
	result := d.Dispatch(context.Background(), req)
	if result.OK {
		t.Error("should be rate limited")
	}
	if result.Error.Code != types.ErrRateLimited {
		t.Errorf("code = %s, want RATE_LIMITED", result.Error.Code)
	}

	wg.Wait()
}

// --- system.ping tests ---

func TestSystemPing(t *testing.T) {
	p := &SystemPing{}
	payload := json.RawMessage(`{}`)
	result, err := p.Handle(context.Background(), 1, payload)
	if err != nil {
		t.Fatal(err)
	}
	if !result.OK {
		t.Error("ping should succeed")
	}

	var resp PingResponse
	if err := json.Unmarshal(result.Payload, &resp); err != nil {
		t.Fatal(err)
	}
	if resp.TimestampMs == 0 {
		t.Error("timestamp_ms should be set")
	}
}

func TestSystemPingWithNonce(t *testing.T) {
	p := &SystemPing{}
	payload := json.RawMessage(`{"nonce":"test-123"}`)
	result, err := p.Handle(context.Background(), 1, payload)
	if err != nil {
		t.Fatal(err)
	}
	if !result.OK {
		t.Error("ping should succeed")
	}

	var resp PingResponse
	if err := json.Unmarshal(result.Payload, &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Nonce != "test-123" {
		t.Errorf("nonce = %q, want 'test-123'", resp.Nonce)
	}
}

func TestSystemPingRejectsUnknownFields(t *testing.T) {
	p := &SystemPing{}
	payload := json.RawMessage(`{"nonce":"abc","extra":true}`)
	result, err := p.Handle(context.Background(), 1, payload)
	if err != nil {
		t.Fatal(err)
	}
	if result.OK {
		t.Error("should reject unknown fields")
	}
	if result.Error.Code != types.ErrInvalidArgument {
		t.Errorf("code = %s, want INVALID_ARGUMENT", result.Error.Code)
	}
}

// --- w2w.support tests ---

func TestW2WSupport(t *testing.T) {
	d := NewDispatcher(10)
	s := NewW2WSupport(d, "serve", "0.1.0", SupportLimits{
		MaxPayloadSize:          10485760,
		MaxFrameLength:          10485776,
		MaxInflight:             256,
		RequestTimeoutMs:        30000,
		HeartbeatIntervalMs:     30000,
		DeadConnectionTimeoutMs: 90000,
		HandlerConcurrency:      10,
	})

	result, err := s.Handle(context.Background(), 1, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if !result.OK {
		t.Error("support should succeed")
	}

	var resp SupportResponse
	if err := json.Unmarshal(result.Payload, &resp); err != nil {
		t.Fatal(err)
	}

	if resp.ProtocolVersion != 1 {
		t.Errorf("protocol_version = %d, want 1", resp.ProtocolVersion)
	}
	if resp.Implementation.Name != "w2w" {
		t.Errorf("name = %q, want 'w2w'", resp.Implementation.Name)
	}
	if resp.Implementation.Version != "0.1.0" {
		t.Errorf("version = %q, want '0.1.0'", resp.Implementation.Version)
	}
	if resp.Implementation.Role != "serve" {
		t.Errorf("role = %q, want 'serve'", resp.Implementation.Role)
	}
	if resp.Limits.MaxPayloadSize != 10485760 {
		t.Errorf("max_payload_size = %d", resp.Limits.MaxPayloadSize)
	}
}

func TestW2WSupportRejectsNonEmptyPayload(t *testing.T) {
	d := NewDispatcher(10)
	s := NewW2WSupport(d, "serve", "0.1.0", SupportLimits{})

	result, err := s.Handle(context.Background(), 1, json.RawMessage(`{"extra":true}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.OK {
		t.Error("should reject non-empty payload")
	}
	if result.Error.Code != types.ErrInvalidArgument {
		t.Errorf("code = %s, want INVALID_ARGUMENT", result.Error.Code)
	}
}
