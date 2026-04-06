package conn

import (
	"bytes"
	"context"
	"encoding/binary"
	"sync/atomic"
	"testing"
	"time"

	"github.com/instant/w2w/internal/protocol"
	"github.com/instant/w2w/internal/types"
)

// mockFailer implements IDFailer for testing.
type mockFailer struct {
	failAllCalled atomic.Int32
	inflight      atomic.Int32
}

func (m *mockFailer) FailAll() {
	m.failAllCalled.Add(1)
	m.inflight.Store(0)
}

func (m *mockFailer) InflightCount() int {
	return int(m.inflight.Load())
}

// newTestShutdownManager creates a ShutdownManager with default config for testing.
func newTestShutdownManager() (*ShutdownManager, *StateMachine, *mockFailer) {
	sm := NewStateMachine("connect", "auto")
	sm.Transition(StateHandshaking)
	sm.Transition(StateActive)
	failer := &mockFailer{}
	mgr := NewShutdownManager(ShutdownConfig{GracefulTimeout: 500 * time.Millisecond}, sm, nil, failer)
	return mgr, sm, failer
}

func TestShutdownInitiate(t *testing.T) {
	mgr, sm, failer := newTestShutdownManager()

	if sm.IsShuttingDown() {
		t.Error("should not be shutting down initially")
	}

	mgr.Initiate(context.Background())

	if !sm.IsClosed() {
		t.Error("should be closed after initiate")
	}
	if failer.failAllCalled.Load() != 1 {
		t.Error("FailAll should have been called once")
	}
}

func TestShutdownInitiateIdempotent(t *testing.T) {
	mgr, _, _ := newTestShutdownManager()

	mgr.Initiate(context.Background())
	mgr.Initiate(context.Background()) // second call should be no-op

	if !mgr.IsShuttingDown() {
		t.Error("should still be shutting down")
	}
}

func TestShutdownSendsCloseFrame(t *testing.T) {
	sm := NewStateMachine("connect", "auto")
	sm.Transition(StateHandshaking)
	sm.Transition(StateActive)

	var buf bytes.Buffer
	framer := protocol.NewFramer(&buf)
	failer := &mockFailer{}
	mgr := NewShutdownManager(ShutdownConfig{GracefulTimeout: 0}, sm, framer, failer)

	mgr.Initiate(context.Background())

	if buf.Len() == 0 {
		t.Fatal("should have written a CLOSE frame")
	}

	frame, err := protocol.DecodeFrame(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if frame.MessageType != protocol.MsgClose {
		t.Errorf("expected CLOSE (0x%04x), got 0x%04x", protocol.MsgClose, frame.MessageType)
	}
	if frame.RequestID != 0 {
		t.Errorf("CLOSE should have request_id=0, got %d", frame.RequestID)
	}
}

func TestShutdownRemoteCloseNoSecondClose(t *testing.T) {
	sm := NewStateMachine("connect", "auto")
	sm.Transition(StateHandshaking)
	sm.Transition(StateActive)

	var buf bytes.Buffer
	framer := protocol.NewFramer(&buf)
	failer := &mockFailer{}
	mgr := NewShutdownManager(ShutdownConfig{GracefulTimeout: 0}, sm, framer, failer)

	mgr.HandleRemoteClose(context.Background())

	// Should NOT send a CLOSE frame (remote already sent one)
	if buf.Len() != 0 {
		decoded, _ := protocol.DecodeFrame(&buf)
		t.Errorf("HandleRemoteClose should NOT send CLOSE, got msg_type=0x%04x", decoded.MessageType)
	}

	if !sm.IsClosed() {
		t.Error("should be closed after remote CLOSE")
	}
}

func TestShutdownFailsInflightCalls(t *testing.T) {
	mgr, _, failer := newTestShutdownManager()
	failer.inflight.Store(5)

	if failer.InflightCount() != 5 {
		t.Fatalf("inflight = %d, want 5", failer.InflightCount())
	}

	mgr.Initiate(context.Background())

	if failer.InflightCount() != 0 {
		t.Errorf("inflight after shutdown = %d, want 0", failer.InflightCount())
	}
}

func TestShutdownWaitsForHandlers(t *testing.T) {
	sm := NewStateMachine("connect", "auto")
	sm.Transition(StateHandshaking)
	sm.Transition(StateActive)

	failer := &mockFailer{}
	mgr := NewShutdownManager(ShutdownConfig{GracefulTimeout: 5 * time.Second}, sm, nil, failer)

	start := time.Now()

	// Notify handler done after short delay
	go func() {
		time.Sleep(50 * time.Millisecond)
		mgr.NotifyHandlerDone()
	}()

	mgr.Initiate(context.Background())

	elapsed := time.Since(start)
	if elapsed > 1*time.Second {
		t.Errorf("should have exited early when handler finished, took %v", elapsed)
	}
}

func TestShutdownGracefulTimeoutExpires(t *testing.T) {
	sm := NewStateMachine("connect", "auto")
	sm.Transition(StateHandshaking)
	sm.Transition(StateActive)

	failer := &mockFailer{}
	timeout := 200 * time.Millisecond
	mgr := NewShutdownManager(ShutdownConfig{GracefulTimeout: timeout}, sm, nil, failer)

	start := time.Now()
	mgr.Initiate(context.Background())
	elapsed := time.Since(start)

	// Should wait at least the timeout (no handler completion notification)
	if elapsed < timeout-50*time.Millisecond {
		t.Errorf("should have waited close to %v, only waited %v", timeout, elapsed)
	}
}

func TestFilterFrameActiveState(t *testing.T) {
	sm := NewStateMachine("connect", "auto")
	sm.Transition(StateHandshaking)
	sm.Transition(StateActive)

	frame := protocol.NewFrame(protocol.MsgCall, 1, nil)
	allowed, err := FilterFrame(sm, frame)
	if !allowed {
		t.Error("CALL should be allowed in active state")
	}
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestFilterFrameShuttingDownAllowsCallResult(t *testing.T) {
	sm := NewStateMachine("connect", "auto")
	sm.Transition(StateHandshaking)
	sm.Transition(StateActive)
	sm.Transition(StateShuttingDown)

	frame := protocol.NewFrame(protocol.MsgCallResult, 1, nil)
	allowed, err := FilterFrame(sm, frame)
	if !allowed {
		t.Error("CALL_RESULT should be allowed in shutting_down")
	}
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestFilterFrameShuttingDownAllowsHeartbeat(t *testing.T) {
	sm := NewStateMachine("connect", "auto")
	sm.Transition(StateHandshaking)
	sm.Transition(StateActive)
	sm.Transition(StateShuttingDown)

	for _, msgType := range []uint16{protocol.MsgHeartbeat, protocol.MsgHeartbeatAck, protocol.MsgClose} {
		frame := protocol.NewControlFrame(msgType, nil)
		allowed, err := FilterFrame(sm, frame)
		if !allowed {
			t.Errorf("%s should be allowed in shutting_down", protocol.MsgName[msgType])
		}
		if err != nil {
			t.Errorf("%s unexpected error: %v", protocol.MsgName[msgType], err)
		}
	}
}

func TestFilterFrameShuttingDownRejectsCall(t *testing.T) {
	sm := NewStateMachine("connect", "auto")
	sm.Transition(StateHandshaking)
	sm.Transition(StateActive)
	sm.Transition(StateShuttingDown)

	frame := protocol.NewFrame(protocol.MsgCall, 1, nil)
	allowed, err := FilterFrame(sm, frame)
	if allowed {
		t.Error("CALL should be rejected in shutting_down")
	}

	rpcErr, ok := err.(*types.RPCError)
	if !ok {
		t.Fatalf("expected *RPCError, got %T", err)
	}
	if rpcErr.Code != types.ErrUnavailable {
		t.Errorf("code = %s, want UNAVAILABLE", rpcErr.Code)
	}
}

func TestFilterFrameShuttingDownRejectsHandshake(t *testing.T) {
	sm := NewStateMachine("connect", "auto")
	sm.Transition(StateHandshaking)
	sm.Transition(StateActive)
	sm.Transition(StateShuttingDown)

	for _, msgType := range []uint16{protocol.MsgHandshake, protocol.MsgHandshakeAck} {
		frame := protocol.NewControlFrame(msgType, nil)
		allowed, err := FilterFrame(sm, frame)
		if allowed {
			t.Errorf("%s should be rejected in shutting_down", protocol.MsgName[msgType])
		}

		protoErr, ok := err.(*types.ProtocolError)
		if !ok {
			t.Fatalf("%s: expected *ProtocolError, got %T", protocol.MsgName[msgType], err)
		}
		if protoErr.Code != types.PErrHandshakeFailed {
			t.Errorf("%s: code = %s, want HANDSHAKE_FAILED", protocol.MsgName[msgType], protoErr.Code)
		}
	}
}

func TestSimultaneousClose(t *testing.T) {
	// Both sides initiate shutdown simultaneously.
	// Local Initiate should send CLOSE; remote CLOSE should not send another.
	sm := NewStateMachine("connect", "auto")
	sm.Transition(StateHandshaking)
	sm.Transition(StateActive)

	var buf bytes.Buffer
	framer := protocol.NewFramer(&buf)
	failer := &mockFailer{}
	mgr := NewShutdownManager(ShutdownConfig{GracefulTimeout: 0}, sm, framer, failer)

	// Local shutdown sends CLOSE
	mgr.Initiate(context.Background())

	// Remote CLOSE arrives — should NOT send another CLOSE
	buf.Reset()
	mgr.HandleRemoteClose(context.Background())

	if buf.Len() != 0 {
		t.Error("remote CLOSE during local shutdown should not send another CLOSE")
	}

	if !sm.IsClosed() {
		t.Error("should be closed")
	}
}

func TestCloseFrameWireFormat(t *testing.T) {
	frame := protocol.NewControlFrame(protocol.MsgClose, nil)
	encoded, err := protocol.EncodeFrame(frame)
	if err != nil {
		t.Fatal(err)
	}

	// Verify frame_length
	frameLen := binary.BigEndian.Uint32(encoded[0:4])
	if frameLen != 16 {
		t.Errorf("frame_length = %d, want 16", frameLen)
	}

	// Verify msg_type at offset 12 (after length[4]+version[1]+reserved[3]+reqID[4])
	msgType := binary.BigEndian.Uint16(encoded[12:14])
	if msgType != protocol.MsgClose {
		t.Errorf("msg_type = 0x%04x, want 0x%04x", msgType, protocol.MsgClose)
	}

	// Verify request_id = 0 at offset 8 (after length[4]+version[1]+reserved[3])
	reqID := binary.BigEndian.Uint32(encoded[8:12])
	if reqID != 0 {
		t.Errorf("request_id = %d, want 0", reqID)
	}
}
