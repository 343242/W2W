package conn

import (
	"fmt"
	"sync"
)

// State represents a connection state in the W2W state machine.
type State int

const (
	StateListening    State = iota // Serve side waiting for a peer
	StateDialing                   // Connect side attempting TCP socket
	StateHandshaking               // TCP open, only handshake frames valid
	StateActive                    // Normal RPC and control traffic
	StateShuttingDown              // Local or remote shutdown started
	StateClosed                    // Connection fully closed
)

func (s State) String() string {
	switch s {
	case StateListening:
		return "listening"
	case StateDialing:
		return "dialing"
	case StateHandshaking:
		return "handshaking"
	case StateActive:
		return "active"
	case StateShuttingDown:
		return "shutting_down"
	case StateClosed:
		return "closed"
	default:
		return fmt.Sprintf("unknown(%d)", s)
	}
}

// transition defines a valid state transition.
type transition struct {
	from State
	to   State
}

// validTransitions is the set of allowed state transitions per the spec.
var validTransitions = map[transition]bool{
	// Listening transitions
	{StateListening, StateHandshaking}: true, // incoming connection accepted
	{StateListening, StateClosed}:      true, // listen closed manually

	// Dialing transitions
	{StateDialing, StateHandshaking}: true, // connection established
	{StateDialing, StateDialing}:     true, // auto mode retry (re-dial)
	{StateDialing, StateClosed}:      true, // manual mode disconnect

	// Handshaking transitions
	{StateHandshaking, StateActive}:     true, // handshake success
	{StateHandshaking, StateListening}:  true, // serve: handshake failed, continue listening
	{StateHandshaking, StateDialing}:    true, // connect: handshake failed, retry
	{StateHandshaking, StateClosed}:     true, // fatal handshake error

	// Active transitions
	{StateActive, StateShuttingDown}: true, // graceful shutdown initiated
	{StateActive, StateListening}:    true, // auto mode: disconnected, will retry accept
	{StateActive, StateDialing}:      true, // auto mode: disconnected, will retry dial
	{StateActive, StateClosed}:       true, // manual mode: disconnected

	// Shutting down transitions
	{StateShuttingDown, StateClosed}:    true, // shutdown complete
	{StateShuttingDown, StateListening}: true, // serve auto: restart listening
	{StateShuttingDown, StateDialing}:   true, // connect auto: restart dialing

	// Closed transitions (re-open)
	{StateClosed, StateListening}: true, // reopen for serve/auto mode
	{StateClosed, StateDialing}:   true, // reconnect for auto mode
}

// StateMachine manages connection state transitions.
type StateMachine struct {
	mu    sync.RWMutex
	state State
	role  string // "serve" or "connect"
	mode  string // "auto" or "manual"
}

// NewStateMachine creates a state machine in the appropriate initial state.
func NewStateMachine(role, mode string) *StateMachine {
	initial := StateDialing
	if role == "serve" {
		initial = StateListening
	}
	return &StateMachine{
		state: initial,
		role:  role,
		mode:  mode,
	}
}

// Current returns the current state.
func (sm *StateMachine) Current() State {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	return sm.state
}

// Transition attempts to move from the current state to the target state.
// Returns an error if the transition is not valid.
func (sm *StateMachine) Transition(target State) error {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	from := sm.state
	if from == target {
		return nil // same state is a no-op
	}

	t := transition{from: from, to: target}
	if !validTransitions[t] {
		return fmt.Errorf("invalid state transition: %s -> %s", from, target)
	}

	sm.state = target
	return nil
}

// MustTransition transitions or panics (for use in tests or init).
func (sm *StateMachine) MustTransition(target State) {
	if err := sm.Transition(target); err != nil {
		panic(err)
	}
}

// IsAccepting returns true if the state machine can accept new connections.
func (sm *StateMachine) IsAccepting() bool {
	return sm.Current() == StateListening
}

// IsActive returns true if the connection is in active state.
func (sm *StateMachine) IsActive() bool {
	return sm.Current() == StateActive
}

// IsShuttingDown returns true if the connection is shutting down.
func (sm *StateMachine) IsShuttingDown() bool {
	return sm.Current() == StateShuttingDown
}

// IsClosed returns true if the connection is fully closed.
func (sm *StateMachine) IsClosed() bool {
	return sm.Current() == StateClosed
}
