//go:build desktop || desktop_gio

package shell

import (
	"gioui.org/io/key"
	"gioui.org/layout"

	settingscomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/settings"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
)

func (s *Shell) openSettingsModal() {
	s.settingsComponent.Show()
	s.closePopovers()
	s.mentionActive = false
	if s.bind.RefreshPermissionSettings != nil {
		s.bind.RefreshPermissionSettings()
	}
}

func (s *Shell) openSettingsModalAt(tab int) {
	s.settingsComponent.SetActiveTab(tab)
	s.openSettingsModal()
}

func (s *Shell) closeSettingsModal() {
	s.settingsComponent.Close()
	if s.sshConnectComponent != nil {
		s.sshConnectComponent.Reset()
	}
	s.sshConnectActiveID = ""
}

func (s *Shell) layoutSettingsModal(gtx layout.Context, snapshot controller.Snapshot) layout.Dimensions {
	return s.settingsComponent.Layout(gtx, settingscomponent.ViewInput{
		Chrome: s.settingsChrome(),
		Content: func(gtx layout.Context, tab int, compact bool) layout.Dimensions {
			return s.layoutSettingsContent(gtx, snapshot, tab, compact)
		},
		RemoteOnline: anyRemoteConnectionOnline(snapshot),
		OnClose: func() {
			if s.sshConnectComponent != nil {
				s.sshConnectComponent.Reset()
			}
			s.sshConnectActiveID = ""
			gtx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
		},
	})
}

func (s *Shell) settingsChrome() settingscomponent.Chrome {
	return s.baseChrome()
}

func (s *Shell) layoutSettingsContent(gtx layout.Context, snapshot controller.Snapshot, tab int, compact bool) layout.Dimensions {
	if gtx.Constraints.Max.X > 0 {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
	}
	switch tab {
	case settingscomponent.AuthenticationTab:
		return s.layoutAuthenticationTab(gtx, snapshot)
	case settingscomponent.ProvidersTab:
		return s.layoutProvidersPanel(gtx, snapshot, compact)
	case settingscomponent.MCPTab:
		return s.layoutMCPIntegrationsPanel(gtx, snapshot, compact)
	case settingscomponent.PermissionsTab:
		return s.layoutPermissionsPanel(gtx, snapshot)
	case settingscomponent.RemoteTab:
		return s.layoutRemotePanel(gtx, snapshot)
	case settingscomponent.AboutTab:
		return s.layoutSettingsAboutTab(gtx)
	default:
		return s.layoutSettingsGeneralTab(gtx, snapshot)
	}
}

func (s *Shell) layoutSettingsGeneralTab(gtx layout.Context, snapshot controller.Snapshot) layout.Dimensions {
	return s.settingsComponent.LayoutGeneral(gtx, settingscomponent.GeneralInput{
		Theme: snapshot.Theme, SystemDark: s.systemDark, Chrome: s.settingsChrome(), OnSetTheme: s.bind.SetTheme,
	})
}

func (s *Shell) layoutAuthenticationTab(gtx layout.Context, snapshot controller.Snapshot) layout.Dimensions {
	methods := make([]settingscomponent.AuthMethodItem, 0, len(snapshot.AuthMethods))
	for _, method := range snapshot.AuthMethods {
		methods = append(methods, settingscomponent.AuthMethodItem{
			ID:          method.ID,
			Name:        method.Name,
			Type:        method.Type,
			Description: method.Description,
		})
	}
	accounts := make([]settingscomponent.AuthAccountItem, 0, len(snapshot.AuthAccounts))
	for _, account := range snapshot.AuthAccounts {
		item := settingscomponent.AuthAccountItem{
			Label:        account.Label,
			Description:  account.Description,
			Name:         account.Name,
			Email:        account.Email,
			Organization: account.Organization,
		}
		if account.Active != nil {
			item.HasActive = true
			item.Active = *account.Active
		}
		accounts = append(accounts, item)
	}
	return s.settingsComponent.LayoutAuthentication(gtx, settingscomponent.AuthenticationInput{
		State:           snapshot.AuthState,
		StatusSupported: snapshot.AuthStatusSupported,
		LogoutSupported: snapshot.LogoutSupported,
		Busy:            snapshot.AuthBusy,
		Progress:        snapshot.AuthProgress,
		Error:           snapshot.AuthError,
		Methods:         methods,
		Accounts:        accounts,
		Chrome:          s.settingsChrome(),
		OnAuthenticate: func(methodID string) {
			if s.bind.Authenticate != nil {
				s.bind.Authenticate(methodID)
			}
		},
		OnLogout: func() {
			if s.bind.Logout != nil {
				s.bind.Logout()
			}
		},
		OnRefresh: func() {
			if s.bind.RefreshAuthStatus != nil {
				s.bind.RefreshAuthStatus()
			}
		},
	})
}

func (s *Shell) layoutSettingsAboutTab(gtx layout.Context) layout.Dimensions {
	return s.settingsComponent.LayoutAbout(gtx, settingscomponent.AboutInput{
		Chrome: s.settingsChrome(),
		OnOpenRepo: func() {
			openBrowserURL("https://github.com/phongsathornpt/protonman")
		},
	})
}
