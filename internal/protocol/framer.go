package protocol

import (
	"context"
	"io"
	"sync"
)

// Framer handles reading and writing frames on a single connection.
// It is safe for concurrent writes but not concurrent reads.
type Framer struct {
	mu   sync.Mutex
	r    io.Reader
	w    io.Writer
}

// NewFramer creates a new Framer wrapping a read/write pair.
func NewFramer(rw io.ReadWriter) *Framer {
	return &Framer{
		r: rw,
		w: rw,
	}
}

// ReadFrame reads and validates one frame from the underlying reader.
func (f *Framer) ReadFrame(ctx context.Context) (*Frame, error) {
	// For now, ReadFrame is blocking. Context cancellation would require
	// the reader to support deadlines (net.Conn).
	type result struct {
		frame *Frame
		err   error
	}
	ch := make(chan result, 1)
	go func() {
		fr, err := DecodeFrame(f.r)
		ch <- result{frame: fr, err: err}
	}()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-ch:
		return r.frame, r.err
	}
}

// WriteFrame encodes and writes one frame to the underlying writer.
func (f *Framer) WriteFrame(ctx context.Context, frame *Frame) error {
	encoded, err := EncodeFrame(frame)
	if err != nil {
		return err
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	// Check context before writing
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}

	_, err = f.w.Write(encoded)
	return err
}
