//go:build !desktop_wails

package wailsdesktop

import (
	"context"
	"errors"

	"github.com/phongsathornpt/protonman/internal/app"
)

func Run(_ context.Context, _ app.MCPIntegrations, _ *app.DesktopPreferences, _ app.ProjectSettings, _ *app.SSHConnections, _ ...*app.Terminals) error {
	return errors.New("wails desktop requires the desktop_wails build tag (-tags desktop_wails)")
}
