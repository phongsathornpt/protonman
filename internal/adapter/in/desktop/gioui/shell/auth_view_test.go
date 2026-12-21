//go:build desktop || desktop_gio

package shell

import (
	"image"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	settingscomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/settings"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func authTestSnapshot() controller.Snapshot {
	active := true
	return controller.Snapshot{
		Theme:               "slate-dark",
		Status:              "Connected",
		Connection:          controller.ConnectionConnected,
		AuthState:           "authenticated",
		AuthStatusSupported: true,
		LogoutSupported:     true,
		Revision:            7,
		State: desktopstate.State{
			ActiveSessionID: "session-1",
			Sessions:        []desktopstate.SessionState{{ID: "session-1", AgentID: controller.ProtonmanAgentID, Title: "Test"}},
		},
		AuthMethods: []controller.ACPAuthMethod{
			{ID: "login", Name: "Sign in with Acme", Type: "agent", Description: "Browser sign-in"},
			{ID: "terminal-login", Name: "Terminal sign in", Type: "terminal", Description: "Interactive terminal"},
		},
		AuthAccounts: []controller.ACPAuthAccount{{
			Label: "Work", Description: "API key", Name: "Dev", Email: "dev@example.com",
			Organization: "Acme", Active: &active,
		}},
	}
}

func renderShellFrame(sh *Shell, snapshot controller.Snapshot) {
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(1180, 760)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	sh.Layout(gtx, snapshot)
	router.Frame(gtx.Ops)
}

func TestAuthenticationSettingsTabRoutesBindings(t *testing.T) {
	var authenticated string
	refreshes, logouts := 0, 0
	sh := New(NewTheme("dark"), Bindings{
		Authenticate:      func(methodID string) { authenticated = methodID },
		RefreshAuthStatus: func() { refreshes++ },
		Logout:            func() { logouts++ },
	})
	snapshot := authTestSnapshot()
	sh.openSettingsModalAt(settingscomponent.AuthenticationTab)
	renderShellFrame(sh, snapshot)

	sh.settingsComponent.AuthMethodButton("login").Click()
	renderShellFrame(sh, snapshot)
	renderShellFrame(sh, snapshot)
	if authenticated != "login" {
		t.Fatalf("authenticated method = %q, want login", authenticated)
	}

	sh.settingsComponent.AuthRefreshButton().Click()
	renderShellFrame(sh, snapshot)
	renderShellFrame(sh, snapshot)
	if refreshes != 1 {
		t.Fatalf("refresh count = %d, want 1", refreshes)
	}

	sh.settingsComponent.AuthLogoutButton().Click()
	renderShellFrame(sh, snapshot)
	if logouts != 0 {
		t.Fatalf("first Sign out click must arm confirmation, got %d logouts", logouts)
	}
	// Verify Escape cancels confirmation without closing Settings.
	sh.settingsComponent.HandleEscape(nil)
	if !sh.settingsComponent.IsOpen() {
		t.Fatal("Escape canceling sign-out confirmation must keep Settings open")
	}
	// Re-arm and confirm through the Danger Zone confirm button.
	sh.settingsComponent.AuthLogoutButton().Click()
	renderShellFrame(sh, snapshot)
	sh.settingsComponent.AuthLogoutConfirmButton().Click()
	renderShellFrame(sh, snapshot)
	renderShellFrame(sh, snapshot)
	if logouts != 1 {
		t.Fatalf("confirmed logout count = %d, want 1", logouts)
	}
}

func TestTopBarSignInActionOpensAuthenticationSettings(t *testing.T) {
	sh := New(NewTheme("dark"), Bindings{})
	snapshot := authTestSnapshot()
	snapshot.AuthState = "unauthenticated"
	snapshot.AuthAccounts = nil
	snapshot.Connection = controller.ConnectionConnected
	renderShellFrame(sh, snapshot)
	if sh.settingsComponent.IsOpen() {
		t.Fatal("settings opened before sign-in click")
	}
	sh.authSignInButton.Click()
	renderShellFrame(sh, snapshot)
	renderShellFrame(sh, snapshot)
	if !sh.settingsComponent.IsOpen() {
		t.Fatal("top bar sign-in did not open settings")
	}
	if got := sh.settingsComponent.ActiveTab(); got != settingscomponent.AuthenticationTab {
		t.Fatalf("settings active tab = %d, want Authentication (%d)", got, settingscomponent.AuthenticationTab)
	}
}
