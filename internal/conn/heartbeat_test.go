package conn

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/instant/w2w/internal/protocol"
)

// Compile-time check: bytes.Buffer satisfies io.ReadWriter.
var _ = func() {
	var buf bytes.Buffer
	_ = protocol.NewFramer(&buf)
}

func TestHeartbeatSend(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	framer := protocol.NewFramer(c1)
	peer := protocol.NewFramer(c2)

	hm := NewHeartbeatManager(framer, 50*time.Millisecond, 5*time.Second, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		hm.Start(ctx)
	}()

	// Read frames from peer — should see at least 2 heartbeats in 200ms
	count := 0
	peerCtx, peerCancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer peerCancel()

	for {
		frame, err := peer.ReadFrame(peerCtx)
		if err != nil {
			break
		}
		if frame.MessageType == protocol.MsgHeartbeat {
			count++
		}
	}

	wg.Wait()

	if count < 2 {
		t.Errorf("expected at least 2 heartbeats, got %d", count)
	}
}

func TestHeartbeatAckWrites(t *testing.T) {
	// Use bytes.Buffer (implements io.ReadWriter) to avoid net.Pipe deadlock.
	var buf bytes.Buffer
	framer := protocol.NewFramer(&buf)

	hm := NewHeartbeatManager(framer, 50*time.Millisecond, 5*time.Second, nil)

	ctx := context.Background()
	if err := hm.SendHeartbeatAck(ctx); err != nil {
		t.Fatal(err)
	}

	// Decode the written bytes
	decoded, err := protocol.DecodeFrame(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.MessageType != protocol.MsgHeartbeatAck {
		t.Errorf("expected HEARTBEAT_ACK (0x%04x), got 0x%04x", protocol.MsgHeartbeatAck, decoded.MessageType)
	}
	if decoded.RequestID != 0 {
		t.Errorf("expected request_id=0, got %d", decoded.RequestID)
	}
}

func TestRecordValidFrameResetsTimer(t *testing.T) {
	hm := NewHeartbeatManager(nil, 50*time.Millisecond, 200*time.Millisecond, nil)

	before := hm.LastValid()
	time.Sleep(10 * time.Millisecond)
	hm.RecordValidFrame()
	after := hm.LastValid()

	if !after.After(before) {
		t.Error("RecordValidFrame should update lastValid")
	}
	if !hm.IsAlive() {
		t.Error("should be alive immediately after RecordValidFrame")
	}
}

func TestDeadConnectionDetected(t *testing.T) {
	// No framer needed — we only test liveness detection, not heartbeat sending.
	var deadCalled atomic.Int32
	hm := NewHeartbeatManager(nil, 20*time.Millisecond, 80*time.Millisecond, func() {
		deadCalled.Add(1)
	})

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	hm.Start(ctx)

	if deadCalled.Load() == 0 {
		t.Error("onDead should have been called after timeout with no valid frames")
	}
}

func TestValidFramePreventsDeadDetection(t *testing.T) {
	var deadCalled atomic.Int32
	hm := NewHeartbeatManager(nil, 20*time.Millisecond, 100*time.Millisecond, func() {
		deadCalled.Add(1)
	})

	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		hm.Start(ctx)
	}()

	ticker := time.NewTicker(30 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			if deadCalled.Load() != 0 {
				t.Error("onDead should NOT have been called when valid frames arrive")
			}
			return
		case <-ticker.C:
			hm.RecordValidFrame()
		}
	}
}

func TestInvalidFrameDoesNotResetTimer(t *testing.T) {
	hm := NewHeartbeatManager(nil, 50*time.Millisecond, 100*time.Millisecond, nil)

	initial := hm.LastValid()
	time.Sleep(50 * time.Millisecond)

	// Invalid frame received — caller must NOT call RecordValidFrame
	// Verify lastValid unchanged
	if hm.LastValid().Sub(initial) > 10*time.Millisecond {
		t.Error("lastValid should not change when no valid frames are recorded")
	}
}

func TestHeartbeatFrameWireFormat(t *testing.T) {
	// Verify the heartbeat frame has correct wire format:
	// control frame with request_id=0, correct msg type
	frame := protocol.NewControlFrame(protocol.MsgHeartbeat, nil)

	encoded, err := protocol.EncodeFrame(frame)
	if err != nil {
		t.Fatal(err)
	}

	// Verify frame_length (4 bytes big-endian)
	frameLen := binary.BigEndian.Uint32(encoded[0:4])
	// Header(12) + CRC(4) = 16
	if frameLen != 16 {
		t.Errorf("frame_length = %d, want 16", frameLen)
	}

	// Verify message type at offset 9-10
	msgType := binary.BigEndian.Uint16(encoded[9:11])
	if msgType != protocol.MsgHeartbeat {
		t.Errorf("msg_type = 0x%04x, want 0x%04x", msgType, protocol.MsgHeartbeat)
	}

	// Verify request_id = 0 at offset 5-8
	reqID := binary.BigEndian.Uint32(encoded[5:9])
	if reqID != 0 {
		t.Errorf("request_id = %d, want 0", reqID)
	}
}
