// Package bufutil provides bounded thread-safe byte buffers.
package bufutil

import (
	"bytes"
	"sync"
)

// Mode selects which end of the stream is retained once Limit is exceeded.
type Mode uint8

const (
	KeepHead Mode = iota
	KeepTail
)

// BoundedBuffer implements a thread-safe io.Writer capped at maxBytes.
// A non-positive maxBytes disables capping (unbounded buffer).
type BoundedBuffer struct {
	mu       sync.Mutex
	buf      bytes.Buffer
	maxBytes int
	mode     Mode
	seen     int64
	limited  bool
	onLimit  func()
}

// NewBoundedBuffer creates a BoundedBuffer retaining either the head or tail.
func NewBoundedBuffer(maxBytes int, mode Mode, onLimit func()) *BoundedBuffer {
	return &BoundedBuffer{maxBytes: maxBytes, mode: mode, onLimit: onLimit}
}

func (b *BoundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	b.seen += int64(len(p))
	notify := false
	if b.maxBytes <= 0 {
		b.buf.Write(p)
		b.mu.Unlock()
		return len(p), nil
	}
	switch b.mode {
	case KeepHead:
		if b.buf.Len() < b.maxBytes {
			remaining := b.maxBytes - b.buf.Len()
			if len(p) > remaining {
				b.buf.Write(p[:remaining])
				if !b.limited {
					b.limited = true
					notify = true
				}
			} else {
				b.buf.Write(p)
			}
		} else if len(p) > 0 && !b.limited {
			b.limited = true
			notify = true
		}
	case KeepTail:
		if len(p) >= b.maxBytes {
			b.buf.Reset()
			b.buf.Write(p[len(p)-b.maxBytes:])
			if len(p) > b.maxBytes && !b.limited {
				b.limited = true
				notify = true
			}
		} else {
			overflow := b.buf.Len() + len(p) - b.maxBytes
			if overflow > 0 {
				kept := append([]byte(nil), b.buf.Bytes()[overflow:]...)
				b.buf.Reset()
				b.buf.Write(kept)
				if !b.limited {
					b.limited = true
					notify = true
				}
			}
			b.buf.Write(p)
		}
	}
	cb := b.onLimit
	b.mu.Unlock()
	if notify && cb != nil {
		cb()
	}
	return len(p), nil
}

// String returns a snapshot of the retained bytes.
func (b *BoundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// Bytes returns a defensive copy of the retained bytes.
func (b *BoundedBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.buf.Bytes()...)
}

// Truncated reports whether any written bytes were dropped.
func (b *BoundedBuffer) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.limited
}

// BytesSeen returns the total number of bytes written.
func (b *BoundedBuffer) BytesSeen() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.seen
}
