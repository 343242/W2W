package conn

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/instant/w2w/internal/config"
)

var (
	ErrAlreadyConnected = errors.New("already have an active connection")
	ErrNotConnected     = errors.New("not connected")
)

// Listener manages the serve-side connection lifecycle.
type Listener struct {
	cfg    *config.Config
	sm     *StateMachine
	conn   net.Conn
	listen net.Listener
}

// NewListener creates a serve-mode connection listener.
func NewListener(cfg *config.Config) *Listener {
	return &Listener{
		cfg: cfg,
		sm:  NewStateMachine("serve", cfg.Mode),
	}
}

// AcceptAndWait listens for a single incoming connection.
// Blocks until a connection is received or context is cancelled.
// Returns the accepted connection.
func (l *Listener) AcceptAndWait(ctx context.Context) (net.Conn, error) {
	addr := fmt.Sprintf("%s:%d", l.cfg.ListenHost, l.cfg.Port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", addr, err)
	}
	l.listen = ln

	// Accept in a goroutine so we can respect context cancellation
	type acceptResult struct {
		conn net.Conn
		err  error
	}
	ch := make(chan acceptResult, 1)
	go func() {
		c, e := ln.Accept()
		ch <- acceptResult{conn: c, err: e}
	}()

	select {
	case <-ctx.Done():
		ln.Close()
		return nil, ctx.Err()
	case result := <-ch:
		if result.err != nil {
			ln.Close()
			return nil, result.err
		}

		// Check for existing connection
		if l.conn != nil {
			// Close the new connection immediately (spec: only one active)
			result.conn.Close()
			return nil, ErrAlreadyConnected
		}

		// Apply socket options
		if err := setSocketOptions(result.conn); err != nil {
			// Log but don't fail — socket options are best-effort
			_ = err
		}

		l.conn = result.conn
		l.sm.Transition(StateHandshaking)
		return result.conn, nil
	}
}

// Close shuts down the listener and any active connection.
func (l *Listener) Close() error {
	var errs []error
	if l.listen != nil {
		if err := l.listen.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if l.conn != nil {
		if err := l.conn.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	l.sm.Transition(StateClosed)
	if len(errs) > 0 {
		return fmt.Errorf("close errors: %v", errs)
	}
	return nil
}

// State returns the current connection state.
func (l *Listener) State() State {
	return l.sm.Current()
}

// Dialer manages the connect-side connection lifecycle.
type Dialer struct {
	cfg *config.Config
	sm  *StateMachine
}

// NewDialer creates a connect-mode dialer.
func NewDialer(cfg *config.Config) *Dialer {
	return &Dialer{
		cfg: cfg,
		sm:  NewStateMachine("connect", cfg.Mode),
	}
}

// DialOnce performs a single dial attempt with host discovery.
func (d *Dialer) DialOnce(ctx context.Context) (net.Conn, error) {
	// Resolve host on each attempt
	host, err := ResolveHost(ctx, d.cfg.Host)
	if err != nil {
		return nil, fmt.Errorf("resolve host: %w", err)
	}

	addr := fmt.Sprintf("%s:%d", host, d.cfg.Port)
	dialer := net.Dialer{
		Timeout: d.cfg.RequestTimeout,
	}

	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", addr, err)
	}

	// Apply socket options
	if err := setSocketOptions(conn); err != nil {
		_ = err
	}

	d.sm.Transition(StateHandshaking)
	return conn, nil
}

// DialWithRetry performs repeated dial attempts with exponential backoff.
// For auto mode, retries until context is cancelled.
// For manual mode, exits after the first failure.
func (d *Dialer) DialWithRetry(ctx context.Context) (net.Conn, error) {
	delay := d.cfg.ReconnectBaseDelay
	maxDelay := d.cfg.ReconnectMaxDelay

	for {
		conn, err := d.DialOnce(ctx)
		if err == nil {
			return conn, nil
		}

		// Manual mode: exit on failure
		if d.cfg.Mode == "manual" {
			d.sm.Transition(StateClosed)
			return nil, fmt.Errorf("connect failed (manual mode): %w", err)
		}

		// Auto mode: wait and retry
		select {
		case <-ctx.Done():
			d.sm.Transition(StateClosed)
			return nil, ctx.Err()
		case <-time.After(delay):
			// Exponential backoff with cap
			delay *= 2
			if delay > maxDelay {
				delay = maxDelay
			}
		}
	}
}

// State returns the current connection state.
func (d *Dialer) State() State {
	return d.sm.Current()
}

// setSocketOptions applies TCP keepalive and TCP_NODELAY.
func setSocketOptions(conn net.Conn) error {
 tcpConn, ok := conn.(*net.TCPConn)
	if !ok {
		return nil
	}

	if err := tcpConn.SetKeepAlive(true); err != nil {
		return fmt.Errorf("enable keepalive: %w", err)
	}

	if err := tcpConn.SetKeepAlivePeriod(30 * time.Second); err != nil {
		return fmt.Errorf("set keepalive period: %w", err)
	}

	if err := tcpConn.SetNoDelay(true); err != nil {
		return fmt.Errorf("set nodelay: %w", err)
	}

	return nil
}
