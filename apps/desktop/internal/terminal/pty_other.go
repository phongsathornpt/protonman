//go:build !darwin && !linux

package terminal

import (
	"errors"
	"runtime"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
)

// ErrTerminalUnsupported is returned on platforms without a PTY adapter.
var ErrTerminalUnsupported = errors.New("interactive terminals are not supported on " + runtime.GOOS)

// PTYFactory is the unsupported-platform stub.
type PTYFactory struct{}

// NewPTYFactory returns a factory that fails closed on unsupported platforms.
func NewPTYFactory() *PTYFactory { return &PTYFactory{} }

// StartTerminal reports that PTY terminals are unavailable on this platform.
func (f *PTYFactory) StartTerminal(terminalservice.TerminalStartOptions) (terminalservice.TerminalProcess, error) {
	return nil, ErrTerminalUnsupported
}
