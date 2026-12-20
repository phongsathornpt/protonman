// SPDX-License-Identifier: Unlicense OR MIT

package app

import (
	"errors"
	"io"
	"time"

	"gioui.org/f32"
)

// ExternalDropKind describes a phase of an external OS drag over or into a
// window. Unlike io/transfer, these events originate outside the application.
type ExternalDropKind uint8

const (
	// ExternalDropEnter is sent when an accepted drag first enters the window.
	ExternalDropEnter ExternalDropKind = iota + 1
	// ExternalDropOver is sent while an accepted drag moves within the window.
	ExternalDropOver
	// ExternalDropLeave is sent when a drag leaves the window or is rejected.
	ExternalDropLeave
	// ExternalDropDrop is sent once after a drag is dropped and its selected
	// payload has been read (or reading failed).
	ExternalDropDrop
)

func (ExternalDropEvent) ImplementsEvent() {}

// ExternalDropEvent reports an external drag-and-drop interaction. Position is
// in window pixels with the origin at the top-left of the content area.
//
// Data is populated only for ExternalDropDrop. A nil Data with a nil Err means
// the payload was empty.
type ExternalDropEvent struct {
	Kind      ExternalDropKind
	Position  f32.Point
	MIMETypes []string
	MIMEType  string
	Data      []byte
	Err       error
}

// ExternalDropPolicy decides whether an external drag is accepted at pos and
// which offered MIME type to read on drop. Returning an empty string rejects
// the drag. The policy is invoked synchronously on the platform event thread,
// so it must not block or mutate UI state directly; callers should publish an
// immutable hit-test snapshot and read only that snapshot here.
type ExternalDropPolicy func(pos f32.Point, mimes []string) string

type externalDropPolicyBox struct {
	policy ExternalDropPolicy
}

// MaxExternalDropPayload bounds the bytes read for an external drop.
const MaxExternalDropPayload = 32 << 20

// externalDropReadTimeout bounds asynchronous transfer reads.
const externalDropReadTimeout = 5 * time.Second

var errExternalDropTooLarge = errors.New("app: external drop payload exceeds limit")

// SetExternalDropPolicy installs the policy consulted for external drags.
// Passing nil rejects all external drags.
func (w *Window) SetExternalDropPolicy(policy ExternalDropPolicy) {
	if policy == nil {
		w.externalDrop.Store(nil)
		return
	}
	w.externalDrop.Store(&externalDropPolicyBox{policy: policy})
}

func (c *callbacks) ExternalDropMIME(pos f32.Point, mimes []string) string {
	box := c.w.externalDrop.Load()
	if box == nil || box.policy == nil || len(mimes) == 0 {
		return ""
	}
	// Copy the slice: the policy runs on the platform thread and must not
	// retain backend-owned memory.
	offered := append([]string(nil), mimes...)
	chosen := box.policy(pos, offered)
	if chosen == "" {
		return ""
	}
	for _, mime := range offered {
		if mime == chosen {
			return chosen
		}
	}
	return ""
}

func (w *Window) queueExternalDrop(evt ExternalDropEvent) {
	// Coalesce consecutive over events while preserving enter/leave/drop order.
	if evt.Kind == ExternalDropOver && len(w.coalesced.drops) > 0 {
		last := &w.coalesced.drops[len(w.coalesced.drops)-1]
		if last.Kind == ExternalDropOver {
			*last = evt
			w.coalesced.wakeup = true
			return
		}
	}
	w.coalesced.drops = append(w.coalesced.drops, evt)
	w.coalesced.wakeup = true
}

// boundedDropReader enforces MaxExternalDropPayload while reading. The caller
// is expected to close r.
func readExternalDropPayload(r io.Reader, max int64) ([]byte, error) {
	if r == nil {
		return nil, nil
	}
	if max <= 0 || max > MaxExternalDropPayload {
		max = MaxExternalDropPayload
	}
	limited := io.LimitReader(r, max+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, errExternalDropTooLarge
	}
	return data, nil
}

// externalDropReadGroup lets a backend start a bounded read without blocking
// its event loop. Completion is invoked on a goroutine; backends must marshal
// it back onto their event thread.
type externalDropRead struct {
	done chan struct{}
	data []byte
	err  error
}

func startExternalDropRead(r io.Reader, max int64, timeout time.Duration) *externalDropRead {
	read := &externalDropRead{done: make(chan struct{})}
	if timeout <= 0 {
		timeout = externalDropReadTimeout
	}
	go func() {
		defer close(read.done)
		if r == nil {
			return
		}
		type result struct {
			data []byte
			err  error
		}
		ch := make(chan result, 1)
		go func() {
			data, err := readExternalDropPayload(r, max)
			if closer, ok := r.(io.Closer); ok {
				_ = closer.Close()
			}
			ch <- result{data: data, err: err}
		}()
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		select {
		case res := <-ch:
			read.data, read.err = res.data, res.err
		case <-timer.C:
			if closer, ok := r.(io.Closer); ok {
				_ = closer.Close()
			}
			select {
			case res := <-ch:
				read.data, read.err = res.data, res.err
			default:
				read.err = errors.New("app: external drop read timed out")
			}
		}
	}()
	return read
}

func (r *externalDropRead) wait() ([]byte, error) {
	if r == nil {
		return nil, nil
	}
	<-r.done
	if r.err != nil {
		return nil, r.err
	}
	return append([]byte(nil), r.data...), nil
}
