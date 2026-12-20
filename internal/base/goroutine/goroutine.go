// Package goroutine launches background work with panic recovery and logging.
package goroutine

import (
	"log/slog"
	"runtime/debug"
)

// Go runs fn in a new goroutine, recovering panics so background failures are
// logged (and optionally reported to onPanic) instead of crashing the process.
func Go(name string, onPanic func(any), fn func()) {
	go func() {
		defer Recover(name, onPanic)
		fn()
	}()
}

// Recover catches panics inside the current goroutine, logs a stack trace, and
// invokes onPanic when non-nil.
func Recover(name string, onPanic func(any)) {
	recovered := recover()
	if recovered == nil {
		return
	}
	slog.Error("background goroutine panic recovered", "goroutine", name, "panic", recovered, "stack", string(debug.Stack()))
	if onPanic != nil {
		onPanic(recovered)
	}
}
