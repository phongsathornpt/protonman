//go:build desktop || desktop_gio

package shell

import (
	"gioui.org/layout"

	settingscomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/settings"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
)

func (s *Shell) syncMCPIntegrationEditors(state desktopstate.State) {
	// Gate before converting: this runs every Layout, and the conversion
	// allocates even when the callee would early-out on the same revision.
	if s.mcpSyncSet && s.mcpSyncRevision == s.syncRevision && !s.settingsComponent.MCPNeedsEditorSync() {
		return
	}
	s.mcpSyncRevision = s.syncRevision
	s.mcpSyncSet = true
	items := make([]settingscomponent.MCPIntegration, 0, len(state.Integrations))
	for _, item := range state.Integrations {
		items = append(items, settingscomponent.MCPIntegration{
			Name: item.Name, Command: item.Command, Args: item.Args, Env: item.Env,
		})
	}
	s.settingsComponent.SyncMCPIntegrationEditors(s.syncRevision, items)
}

func (s *Shell) layoutMCPIntegrationsPanel(gtx layout.Context, snapshot controller.Snapshot, compact bool) layout.Dimensions {
	items := make([]settingscomponent.MCPIntegration, 0, len(snapshot.State.Integrations))
	for _, item := range snapshot.State.Integrations {
		items = append(items, settingscomponent.MCPIntegration{
			Name: item.Name, Command: item.Command, Args: item.Args, Env: item.Env,
		})
	}
	busy := false
	for _, session := range snapshot.State.Sessions {
		if controller.SessionBusy(session.Status) {
			busy = true
			break
		}
	}
	return s.settingsComponent.LayoutMCP(gtx, settingscomponent.MCPInput{
		Integrations: items, Compact: compact, Updating: snapshot.MCPUpdating, Reconnecting: snapshot.MCPReconnecting,
		Connected: anyAgentConnected(snapshot), SessionBusy: busy, Error: snapshot.MCPError,
		Chrome: s.settingsChrome(), OnSave: s.bind.SaveMCPIntegration,
		OnRemove: s.bind.RemoveMCPIntegration, OnReconnect: s.bind.ReconnectMCP,
	})
}
