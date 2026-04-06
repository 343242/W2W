package conn

import (
	"context"
	"sync"
	"time"

	"github.com/instant/w2w/internal/protocol"
)

// HeartbeatManager manages heartbeat sending and liveness detection.
// It sends HEARTBEAT frames at a regular interval and tracks the last
// valid frame time to detect dead connections.
type HeartbeatManager struct {
	framer   *protocol.Framer
	interval time.Duration
	timeout  time.Duration
	onDead   func() // called when dead connection detected

	mu        sync.Mutex
	lastValid time.Time
	stopped   bool
}

// NewHeartbeatManager creates a heartbeat manager.
// onDead is called when no valid frame has been received for timeout duration.
func NewHeartbeatManager(framer *protocol.Framer, interval, timeout time.Duration, onDead func()) *HeartbeatManager {
	return &HeartbeatManager{
		framer:   framer,
		interval: interval,
		timeout:  timeout,
		onDead:   onDead,
	}
}

// Start begins the heartbeat loop. Blocks until context is cancelled
// or a dead connection is detected. Heartbeat sends are best-effort;
// liveness detection is independent of send success.
func (h *HeartbeatManager) Start(ctx context.Context) {
	h.mu.Lock()
	h.lastValid = time.Now()
	h.stopped = false
	h.mu.Unlock()

	ticker := time.NewTicker(h.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// Check liveness first
			if !h.IsAlive() {
				h.mu.Lock()
				if !h.stopped {
					h.stopped = true
					h.mu.Unlock()
					if h.onDead != nil {
						h.onDead()
					}
				} else {
					h.mu.Unlock()
				}
				return
			}

			// Send heartbeat (best-effort, non-blocking)
			if h.framer != nil {
				frame := protocol.NewControlFrame(protocol.MsgHeartbeat, nil)
				writeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
				_ = h.framer.WriteFrame(writeCtx, frame)
				cancel()
			}
		}
	}
}

// RecordValidFrame records that a valid frame was received,
// resetting the dead connection timer.
func (h *HeartbeatManager) RecordValidFrame() {
	h.mu.Lock()
	h.lastValid = time.Now()
	h.mu.Unlock()
}

// IsAlive returns true if a valid frame has been received within the timeout.
func (h *HeartbeatManager) IsAlive() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return time.Since(h.lastValid) <= h.timeout
}

// SendHeartbeatAck sends a HEARTBEAT_ACK frame.
func (h *HeartbeatManager) SendHeartbeatAck(ctx context.Context) error {
	frame := protocol.NewControlFrame(protocol.MsgHeartbeatAck, nil)
	return h.framer.WriteFrame(ctx, frame)
}

// LastValid returns the time of the last valid frame.
func (h *HeartbeatManager) LastValid() time.Time {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.lastValid
}
