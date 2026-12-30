//go:build desktop_mygo

package desktopview

import (
	"strings"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

func buildAgentViews(snap controller.Snapshot) []model.AgentView {
	if len(snap.CLIAgents) == 0 {
		state := "starting"
		switch snap.Connection {
		case controller.ConnectionConnected, "":
			state = "connected"
		case controller.ConnectionReconnecting:
			state = "failed"
		}
		return []model.AgentView{{
			ID:             controller.ProtonmanAgentID,
			DisplayName:    "Protonman",
			ShortCode:      model.AgentCode(controller.ProtonmanAgentID),
			Icon:           model.AgentIconID(controller.ProtonmanAgentID),
			Kind:           "builtin",
			Transport:      "builtin",
			TransportLabel: model.AgentTransportLabel("builtin"),
			Installed:      true,
			Enabled:        true,
			AutoStart:      true,
			State:          state,
			StateLabel:     model.AgentStateLabel(state),
			IsProtonman:    true,
			Capabilities: model.AgentCapabilitiesView{
				LoadSession:           true,
				ListSessions:          true,
				Resume:                true,
				Close:                 true,
				Delete:                true,
				Title:                 true,
				Options:               true,
				AdditionalDirectories: true,
				Images:                true,
				AuthStatus:            snap.AuthStatusSupported,
				Logout:                snap.LogoutSupported,
			},
		}}
	}
	out := make([]model.AgentView, 0, len(snap.CLIAgents))
	for _, a := range snap.CLIAgents {
		accounts := make([]model.AuthAccountView, 0, len(a.AuthAccounts))
		for _, acc := range a.AuthAccounts {
			active := acc.Active != nil && *acc.Active
			accounts = append(accounts, model.AuthAccountView{
				Label:        acc.Label,
				Email:        acc.Email,
				Organization: acc.Organization,
				Active:       active,
			})
		}
		methods := make([]model.AuthMethodView, 0, len(a.AuthMethods))
		for _, m := range a.AuthMethods {
			name := strings.TrimSpace(m.Name)
			if name == "" {
				name = m.ID
			}
			methods = append(methods, model.AuthMethodView{
				ID:          m.ID,
				Name:        name,
				Description: m.Description,
				Type:        m.Type,
			})
		}
		isProtonman := a.ID == controller.ProtonmanAgentID || strings.HasPrefix(a.ID, "ssh:")
		out = append(out, model.AgentView{
			ID:                  a.ID,
			DisplayName:         a.DisplayName,
			ShortCode:           model.AgentCode(a.ID),
			Icon:                model.AgentIconID(a.ID),
			Kind:                a.Kind,
			Transport:           a.Transport,
			TransportLabel:      model.AgentTransportLabel(a.Transport),
			Command:             a.Command,
			Args:                strings.Join(a.Args, "\n"),
			Env:                 strings.Join(a.Env, "\n"),
			ResolvedPath:        a.ResolvedPath,
			Installed:           a.Installed,
			InstallCmd:          a.InstallCmd,
			Enabled:             a.Enabled,
			AutoStart:           a.AutoStart,
			Custom:              a.Custom,
			PreferredAuthMethod: a.PreferredAuthMethod,
			State:               a.State,
			StateLabel:          model.AgentStateLabel(a.State),
			Status:              a.Status,
			Error:               a.Error,
			Version:             a.Version,
			ProtocolVersion:     a.ProtocolVersion,
			AuthState:           a.AuthState,
			AuthAccounts:        accounts,
			AuthMethods:         methods,
			AuthStatusSupported: a.AuthStatusSupported,
			LogoutSupported:     a.LogoutSupported,
			AuthBusy:            a.AuthBusy,
			AuthProgress:        a.AuthProgress,
			AuthError:           a.AuthError,
			PendingAuth:         a.PendingAuth,
			IsProtonman:         isProtonman,
			Capabilities: model.AgentCapabilitiesView{
				LoadSession:           a.Features.SupportsLoadSession,
				ListSessions:          a.Features.SupportsSessionList,
				Resume:                a.Features.SupportsSessionResume,
				Close:                 a.Features.SupportsSessionClose,
				Delete:                a.Features.SupportsSessionDelete,
				Title:                 a.Features.SupportsSessionTitle,
				Options:               a.Features.SupportsSessionOptions,
				AdditionalDirectories: a.Features.SupportsAdditionalDirectories,
				Images:                a.Features.SupportsPromptImage,
				Audio:                 a.Features.SupportsPromptAudio,
				EmbeddedContext:       a.Features.SupportsPromptEmbeddedContext,
				MCPHTTP:               a.Features.SupportsMCPHTTP,
				MCPSSE:                a.Features.SupportsMCPSSE,
				AuthStatus:            a.Features.SupportsAuthStatus,
				Logout:                a.Features.SupportsLogout,
			},
		})
	}
	return out
}
