//go:build !desktop_wails

package wailsdesktop

import (
	"context"
	"errors"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/preferences"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshservice"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/updateservice"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

func Run(_ context.Context, _ userstores.MCPIntegrations, _ *preferences.DesktopPreferences, _ userstores.ProjectSettings, _ *sshservice.SSHConnections, _ *updateservice.Service, _ ...*terminalservice.Terminals) error {
	return errors.New("wails desktop requires the desktop_wails build tag (-tags desktop_wails)")
}
