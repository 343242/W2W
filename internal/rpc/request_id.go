package rpc

import (
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/instant/w2w/internal/types"
)

const (
	// MaxID is the threshold for ID space exhaustion.
	MaxID = uint32(1<<32 - 1024) // UINT32_MAX - 1024
)

// RequestIDManager allocates request IDs with parity and tracks in-flight calls.
type RequestIDManager struct {
	mu        sync.Mutex
	role      string // "wsl" or "windows"
	counter   uint32
	inflight  map[uint32]chan *CallResult
	maxInflight int
	exhausted atomic.Bool
	onExhaust func() // callback when ID space exhausted
}

// NewRequestIDManager creates a manager for the given role.
// role must be "wsl" (odd IDs) or "windows" (even IDs).
func NewRequestIDManager(role string, maxInflight int) *RequestIDManager {
	return &RequestIDManager{
		role:        role,
		inflight:    make(map[uint32]chan *CallResult),
		maxInflight: maxInflight,
	}
}

// SetExhaustionCallback registers a callback for ID space exhaustion.
func (m *RequestIDManager) SetExhaustionCallback(cb func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onExhaust = cb
}

// Allocate allocates a new request ID and registers an in-flight waiter.
// Returns the request ID and a channel that will receive the result.
func (m *RequestIDManager) Allocate() (uint32, <-chan *CallResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.exhausted.Load() {
		return 0, nil, fmt.Errorf("ID space exhausted: %w", types.LErrIDSpaceExhausted)
	}

	if len(m.inflight) >= m.maxInflight {
		return 0, nil, fmt.Errorf("max inflight exceeded (%d): %w",
			m.maxInflight, types.LErrMaxInflightExceeded)
	}

	// Allocate next ID with parity
	var id uint32
	for {
		m.counter++
		if m.role == "wsl" {
			// Odd IDs
			if m.counter%2 == 0 {
				m.counter++
			}
		} else {
			// Even IDs
			if m.counter%2 != 0 {
				m.counter++
			}
		}
		id = m.counter

		// Skip zero (not a valid call ID)
		if id == 0 {
			continue
		}
		// Skip already in-flight
		if _, exists := m.inflight[id]; !exists {
			break
		}
	}

	// Check exhaustion
	if id >= MaxID {
		m.exhausted.Store(true)
		if m.onExhaust != nil {
			go m.onExhaust()
		}
	}

	ch := make(chan *CallResult, 1)
	m.inflight[id] = ch
	return id, ch, nil
}

// Deliver sends a result to the waiting caller for the given request ID.
// Returns false if the request ID is not active (late result).
func (m *RequestIDManager) Deliver(id uint32, result *CallResult) bool {
	m.mu.Lock()
	ch, ok := m.inflight[id]
	if !ok {
		m.mu.Unlock()
		return false
	}
	delete(m.inflight, id)
	m.mu.Unlock()

	ch <- result
	return true
}

// Timeout removes an in-flight request without delivering a result.
// The caller's channel is closed.
func (m *RequestIDManager) Timeout(id uint32) {
	m.mu.Lock()
	ch, ok := m.inflight[id]
	if ok {
		delete(m.inflight, id)
	}
	m.mu.Unlock()
	if ok {
		close(ch)
	}
}

// FailAll fails all in-flight requests with CONNECTION_CLOSED and clears the map.
func (m *RequestIDManager) FailAll() {
	m.mu.Lock()
	defer m.mu.Unlock()

	for id, ch := range m.inflight {
		ch <- ErrorResult(types.ErrConnectionClosed, "connection closed")
		delete(m.inflight, id)
	}
}

// InflightCount returns the number of currently in-flight requests.
func (m *RequestIDManager) InflightCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.inflight)
}

// IsExhausted returns whether the ID space is exhausted.
func (m *RequestIDManager) IsExhausted() bool {
	return m.exhausted.Load()
}

// Reset resets the manager for a new connection.
func (m *RequestIDManager) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.counter = 0
	m.exhausted.Store(false)
	m.inflight = make(map[uint32]chan *CallResult)
}
