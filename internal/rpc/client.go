package rpc

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/instant/w2w/internal/protocol"
	"github.com/instant/w2w/internal/types"
)

// Client manages outbound RPC calls over a framer.
type Client struct {
	framer    *protocol.Framer
	idManager *RequestIDManager
	timeout   time.Duration
}

// NewClient creates an RPC client.
func NewClient(framer *protocol.Framer, idManager *RequestIDManager, timeout time.Duration) *Client {
	return &Client{
		framer:    framer,
		idManager: idManager,
		timeout:   timeout,
	}
}

// Call sends a CALL frame and waits for the result.
func (c *Client) Call(ctx context.Context, method string, version int, payload json.RawMessage) (*CallResult, error) {
	req := &CallRequest{
		Method:  method,
		Version: version,
		Payload: payload,
	}

	if err := req.Validate(); err != nil {
		return nil, err
	}

	// Allocate request ID
	id, resultCh, err := c.idManager.Allocate()
	if err != nil {
		return nil, err
	}

	// Build CALL payload
	callPayload, err := json.Marshal(req)
	if err != nil {
		c.idManager.Timeout(id)
		return nil, fmt.Errorf("marshal call: %w", err)
	}

	// Send CALL frame
	frame := protocol.NewFrame(protocol.MsgCall, id, callPayload)
	if err := c.framer.WriteFrame(ctx, frame); err != nil {
		c.idManager.Timeout(id)
		return nil, fmt.Errorf("write call frame: %w", err)
	}

	// Wait for result with timeout
	timeoutCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	select {
	case result, ok := <-resultCh:
		if !ok {
			return nil, fmt.Errorf("request timed out: %w", types.LErrTimeout)
		}
		return result, nil
	case <-timeoutCtx.Done():
		c.idManager.Timeout(id)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("request timeout after %s: %w", c.timeout, types.LErrTimeout)
	}
}

// HandleCallResult processes an incoming CALL_RESULT frame.
func (c *Client) HandleCallResult(frame *protocol.Frame) bool {
	var result CallResult
	if err := json.Unmarshal(frame.Payload, &result); err != nil {
		// Invalid CALL_RESULT payload — log and drop
		return false
	}

	return c.idManager.Deliver(frame.RequestID, &result)
}
