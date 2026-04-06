package rpc

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/instant/w2w/internal/types"
)

// MethodHandler is the interface for RPC method implementations.
type MethodHandler interface {
	Handle(ctx context.Context, version int, payload json.RawMessage) (*CallResult, error)
	SupportedVersions() []int
	DefaultVersion() int
}

// MethodFunc is a convenience adapter for single-function handlers.
type MethodFunc struct {
	Fn       func(ctx context.Context, version int, payload json.RawMessage) (*CallResult, error)
	Versions []int
	DefVer   int
}

func (mf *MethodFunc) Handle(ctx context.Context, version int, payload json.RawMessage) (*CallResult, error) {
	return mf.Fn(ctx, version, payload)
}

func (mf *MethodFunc) SupportedVersions() []int { return mf.Versions }
func (mf *MethodFunc) DefaultVersion() int       { return mf.DefVer }

// Dispatcher routes CALL frames to registered method handlers.
type Dispatcher struct {
	mu       sync.RWMutex
	methods  map[string]MethodHandler
	maxConc  int
	sem      chan struct{}
}

// NewDispatcher creates a new RPC dispatcher with the given concurrency limit.
func NewDispatcher(maxConcurrency int) *Dispatcher {
	return &Dispatcher{
		methods: make(map[string]MethodHandler),
		maxConc: maxConcurrency,
		sem:     make(chan struct{}, maxConcurrency),
	}
}

// Register adds a method handler to the dispatcher.
func (d *Dispatcher) Register(name string, handler MethodHandler) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.methods[name] = handler
}

// Dispatch routes a CallRequest to the appropriate handler.
func (d *Dispatcher) Dispatch(ctx context.Context, req *CallRequest) *CallResult {
	// Validate the request
	if err := req.Validate(); err != nil {
		return ErrorResult(types.ErrInvalidArgument, err.Error())
	}

	// Look up method
	d.mu.RLock()
	handler, ok := d.methods[req.Method]
	d.mu.RUnlock()

	if !ok {
		return ErrorResult(types.ErrNotSupported,
			fmt.Sprintf("method %q not found", req.Method))
	}

	// Check version support
	ver := req.Version
	if !isVersionSupported(handler, ver) {
		return ErrorResult(types.ErrNotSupported,
			fmt.Sprintf("method %q version %d not supported", req.Method, ver))
	}

	// Acquire concurrency slot
	select {
	case d.sem <- struct{}{}:
		defer func() { <-d.sem }()
	case <-ctx.Done():
		return ErrorResult(types.ErrUnavailable, "request cancelled")
	default:
		// Semaphore full — rate limited
		return ErrorResult(types.ErrRateLimited,
			fmt.Sprintf("handler concurrency limit reached (%d)", d.maxConc))
	}

	// Execute handler
	result, err := handler.Handle(ctx, ver, req.Payload)
	if err != nil {
		return ErrorResult(types.ErrInternalError, err.Error())
	}
	return result
}

// ListMethods returns info about all registered methods for w2w.support.
func (d *Dispatcher) ListMethods() []MethodInfo {
	d.mu.RLock()
	defer d.mu.RUnlock()

	var methods []MethodInfo
	for name, handler := range d.methods {
		methods = append(methods, MethodInfo{
			Name:             name,
			DefaultVersion:   handler.DefaultVersion(),
			SupportedVersions: handler.SupportedVersions(),
		})
	}
	return methods
}

// MethodInfo describes a registered method for capability reporting.
type MethodInfo struct {
	Name              string `json:"name"`
	DefaultVersion    int    `json:"default_version"`
	SupportedVersions []int  `json:"supported_versions"`
}

func isVersionSupported(h MethodHandler, ver int) bool {
	for _, v := range h.SupportedVersions() {
		if v == ver {
			return true
		}
	}
	return false
}
