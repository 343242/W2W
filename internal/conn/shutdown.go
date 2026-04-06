package conn

import (
	"context"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/instant/w2w/internal/protocol"
	"github.com/instant/w2w/internal/types"
)

// ShutdownConfig controls graceful shutdown behavior.
type ShutdownConfig struct {
	// GracefulTimeout is the maximum time to wait for active handlers.
	GracefulTimeout time.Duration
}

// DefaultShutdownConfig returns the default shutdown configuration.
func DefaultShutdownConfig() ShutdownConfig {
	return ShutdownConfig{
		GracefulTimeout: 5 * time.Second,
	}
}

// ShutdownManager coordinates graceful connection shutdown.
type ShutdownManager struct {
	cfg     ShutdownConfig
	sm      *StateMachine
	framer  *protocol.Framer
	idMgr   IDFailer // interface to fail in-flight requests

	mu         sync.Mutex
	initiated  bool
	closeSent  bool
	done       chan struct{}
}

// IDFailer is implemented by *rpc.RequestIDManager to fail in-flight calls.
type IDFailer interface {
	FailAll()
	InflightCount() int
}

// NewShutdownManager creates a shutdown manager.
func NewShutdownManager(cfg ShutdownConfig, sm *StateMachine, framer *protocol.Framer, idMgr IDFailer) *ShutdownManager {
	return &ShutdownManager{
		cfg:    cfg,
		sm:     sm,
		framer: framer,
		idMgr:  idMgr,
		done:   make(chan struct{}),
	}
}

// WatchSignals installs a SIGINT/SIGTERM handler that triggers graceful shutdown.
// Returns a context that is cancelled when shutdown is requested.
func (s *ShutdownManager) WatchSignals() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-ch
		signal.Stop(ch)
		cancel()
	}()

	return ctx
}

// Initiate begins graceful shutdown:
//  1. Transitions to shutting_down state
//  2. Sends CLOSE frame (unless already received a remote CLOSE)
//  3. Waits up to GracefulTimeout for active handlers
//  4. Fails remaining in-flight calls with CONNECTION_CLOSED
//  5. Transitions to closed state
func (s *ShutdownManager) Initiate(ctx context.Context) {
	s.mu.Lock()
	if s.initiated {
		s.mu.Unlock()
		return
	}
	s.initiated = true
	s.mu.Unlock()

	// Transition to shutting_down
	_ = s.sm.Transition(StateShuttingDown)

	// Send CLOSE frame (if we haven't already from a remote CLOSE trigger)
	s.mu.Lock()
	if !s.closeSent && s.framer != nil {
		s.closeSent = true
		s.mu.Unlock()
		closeFrame := protocol.NewControlFrame(protocol.MsgClose, nil)
		sendCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		_ = s.framer.WriteFrame(sendCtx, closeFrame)
		cancel()
	} else {
		s.mu.Unlock()
	}

	// Wait for active handlers with timeout
	if s.cfg.GracefulTimeout > 0 {
		timer := time.NewTimer(s.cfg.GracefulTimeout)
		defer timer.Stop()

		select {
		case <-timer.C:
		case <-s.done:
		case <-ctx.Done():
		}
	}

	// Fail remaining in-flight calls
	if s.idMgr != nil {
		s.idMgr.FailAll()
	}

	_ = s.sm.Transition(StateClosed)
}

// HandleRemoteClose handles a CLOSE frame from the remote peer.
// It triggers shutdown WITHOUT sending a second CLOSE frame back.
func (s *ShutdownManager) HandleRemoteClose(ctx context.Context) {
	s.mu.Lock()
	// Mark close as sent (conceptually) so we don't send another
	s.closeSent = true
	s.mu.Unlock()

	s.Initiate(ctx)
}

// NotifyHandlerDone signals that an active handler has finished.
// When all handlers are done, the graceful wait ends early.
func (s *ShutdownManager) NotifyHandlerDone() {
	select {
	case s.done <- struct{}{}:
	default:
	}
}

// IsShuttingDown returns true if shutdown has been initiated.
func (s *ShutdownManager) IsShuttingDown() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.initiated
}

// FilterFrame determines whether a frame should be processed in the
// current state. Returns true if the frame is allowed, false otherwise.
// Also returns an optional error for protocol violations.
func FilterFrame(sm *StateMachine, frame *protocol.Frame) (allowed bool, err error) {
	if sm.IsActive() {
		// Active state: all valid frame types accepted
		return true, nil
	}

	if !sm.IsShuttingDown() {
		// Not active and not shutting down — reject all
		return false, nil
	}

	// Shutting down state: restrictive filtering
	switch frame.MessageType {
	case protocol.MsgCallResult, protocol.MsgHeartbeat, protocol.MsgHeartbeatAck, protocol.MsgClose:
		return true, nil
	case protocol.MsgCall:
		return false, &types.RPCError{
			Code:    types.ErrUnavailable,
			Message: "shutting down",
		}
	case protocol.MsgHandshake, protocol.MsgHandshakeAck:
		return false, &types.ProtocolError{
			Code:    types.PErrHandshakeFailed,
			Message: "handshake during shutdown is a protocol violation",
		}
	default:
		return false, nil
	}
}
