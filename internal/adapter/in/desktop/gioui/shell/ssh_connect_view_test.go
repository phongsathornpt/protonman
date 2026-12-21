//go:build desktop || desktop_gio

package shell

import (
	"errors"
	"testing"

	"gioui.org/io/key"

	settingscomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/settings"
	sshconnectcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/sshconnect"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	"github.com/phongsathornpt/protonman/internal/core/sshconnection"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func sshConnectTestSnapshot() controller.Snapshot {
	return controller.Snapshot{
		Connection: controller.ConnectionConnected,
		Status:     "Connected",
		State: desktopstate.State{
			ActiveProjectID: "project-1",
			ActiveSessionID: "session-1",
			ActiveAgentID:   "ssh:staging",
			Projects: []desktopstate.ProjectState{{
				ID: "project-1", Name: "design-review", WorkspaceKey: "workspace-1",
			}},
			Sessions: []desktopstate.SessionState{{
				ID: "session-1", AgentID: "ssh:staging", ProjectID: "project-1",
				Title: "Remote session", Workspace: "/srv/app", WorkspaceName: "design-review", Status: desktopstate.TaskIdle,
			}},
		},
		SSHConnections: []controller.SSHConnectionSnapshot{{
			Profile: sshconnection.Profile{
				ID: "staging", Name: "staging-frontend", Host: "staging.example.com", Port: 22, User: "ubuntu",
				AuthMethod: sshconnection.AuthKey, PrivateKeyPath: "~/.ssh/id_ed25519", RemoteWorkspace: "/srv/app",
				KeepAlive: true,
			},
			State: "connected", LatencyMs: 42, AuthMethod: "publickey", HostKey: "SHA256:test",
		}, {
			Profile: sshconnection.Profile{
				ID: "prod", Name: "production-api", Host: "prod.example.com", Port: 2222, User: "deploy",
				AuthMethod: sshconnection.AuthPassword, RemoteWorkspace: "/srv/api",
			},
			State: "disconnected",
		}},
	}
}

func TestSSHConnectSidebarOpensSettingsRemoteAndMapsBindings(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	snapshot := sshConnectTestSnapshot()
	var savedProfile sshconnection.Profile
	var testedID, connectedID, disconnectedID, openedID string
	view.bind.SaveSSHConnection = func(profile sshconnection.Profile) (sshconnection.Profile, error) {
		profile.ID = "staging"
		savedProfile = profile
		return profile, nil
	}
	view.bind.TestSSHConnection = func(id, password, passphrase string) error {
		testedID = id
		return nil
	}
	view.bind.ConnectSSH = func(id, password, passphrase string) error {
		connectedID = id
		return nil
	}
	view.bind.DisconnectSSH = func(id string) error {
		disconnectedID = id
		return nil
	}
	view.bind.OpenSSHRemoteSession = func(id string) error {
		openedID = id
		return nil
	}

	view.shellRemoteConnectionButton.Click()
	renderProjectSettingsShellFrame(t, view, snapshot)
	if !view.settingsComponent.IsOpen() || view.settingsComponent.ActiveTab() != settingscomponent.RemoteTab {
		t.Fatalf("sidebar remote row did not open Settings -> Remote: open=%v tab=%d", view.settingsComponent.IsOpen(), view.settingsComponent.ActiveTab())
	}

	input := view.sshConnectInput(snapshot)
	if len(input.Items) != 2 || input.Items[0].State != "connected" || input.Items[0].AuthMethodLabel != "publickey" {
		t.Fatalf("ssh connect input items = %#v", input.Items)
	}
	savedID, err := input.OnSave(sshconnectcomponent.ProfileDraft{
		Name: "staging-frontend", Host: "staging.example.com", Port: 22, User: "ubuntu",
		AuthMethod: "key", PrivateKeyPath: "~/.ssh/id_ed25519", RemoteWorkspace: "/srv/app", KeepAlive: true,
	})
	if err != nil || savedID != "staging" {
		t.Fatalf("save callback id=%q err=%v", savedID, err)
	}
	if savedProfile.RemoteWorkspace != "/srv/app" || savedProfile.AuthMethod != sshconnection.AuthKey {
		t.Fatalf("saved profile = %#v", savedProfile)
	}
	if err := input.OnTest("staging", "pw", "phrase"); err != nil || testedID != "staging" {
		t.Fatalf("test callback id=%q err=%v", testedID, err)
	}
	if err := input.OnConnect("staging", "pw", "phrase"); err != nil || connectedID != "staging" {
		t.Fatalf("connect callback id=%q err=%v", connectedID, err)
	}
	if err := input.OnDisconnect("staging"); err != nil || disconnectedID != "staging" {
		t.Fatalf("disconnect callback id=%q err=%v", disconnectedID, err)
	}
	if err := input.OnOpenSession("staging"); err != nil || openedID != "staging" {
		t.Fatalf("open callback id=%q err=%v", openedID, err)
	}
	if !view.settingsComponent.IsOpen() {
		t.Fatal("OnOpenSession itself should not close Settings modal before UI-thread OnClose")
	}
	input.OnClose()
	if view.settingsComponent.IsOpen() {
		t.Fatal("OnClose should close Settings modal")
	}

	view.openSSHConnect()
	view.bind.OpenSSHRemoteSession = func(string) error { return errors.New("remote disconnected") }
	input = view.sshConnectInput(snapshot)
	if err := input.OnOpenSession("staging"); err == nil || err.Error() != "remote disconnected" {
		t.Fatalf("open error = %v", err)
	}
	if !view.settingsComponent.IsOpen() {
		t.Fatal("failed Open remote session must keep Settings modal open")
	}
}

func TestSSHConnectShellEmptyStateAndUnifiedEscapeGuard(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	snapshot := sshConnectTestSnapshot()
	snapshot.SSHConnections = nil
	view.openSSHConnect()
	gtx, ops, router := layoutTestContext(1600, 1000)
	render := func() {
		ops.Reset()
		gtx.Ops = ops
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
	render()
	if view.sshConnectComponent.InDetail() {
		t.Fatal("Settings -> Remote should start on List View")
	}
	view.sshConnectComponent.StartNew()
	render()
	view.sshConnectComponent.AuthButton("password").Click()
	view.sshConnectComponent.NameEditor().SetText("edge-box")
	render()
	render()
	if got := view.sshConnectComponent.NameEditor().Text(); got != "edge-box" {
		t.Fatalf("new connection state wiped name editor to %q", got)
	}
	// Escape in dirty Detail arms the unified Settings guard instead of closing.
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	render()
	if !view.settingsComponent.IsOpen() || !view.settingsComponent.GuardActive() || !view.sshConnectComponent.InDetail() {
		t.Fatalf("dirty Detail Escape state: open=%v guard=%v detail=%v", view.settingsComponent.IsOpen(), view.settingsComponent.GuardActive(), view.sshConnectComponent.InDetail())
	}
	// Confirming Discard steps back to List View while keeping Settings open.
	view.settingsComponent.ConfirmDiscard()
	render()
	if !view.settingsComponent.IsOpen() || view.sshConnectComponent.InDetail() {
		t.Fatalf("ConfirmDiscard should step back to List: open=%v detail=%v", view.settingsComponent.IsOpen(), view.sshConnectComponent.InDetail())
	}
	// Escape on clean List View closes Settings.
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	render()
	if view.settingsComponent.IsOpen() {
		t.Fatal("Escape on clean List View should close Settings")
	}
}

func TestSSHConnectEscapeAndRemotePill(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	snapshot := sshConnectTestSnapshot()
	if id, ok := activeRemoteConnection(snapshot); !ok || id != "staging" {
		t.Fatalf("active remote connection = %q ok=%v", id, ok)
	}
	if !view.remoteConnectionOnline(snapshot, "staging") {
		t.Fatal("staging connection should be online")
	}
	if view.remoteConnectionOnline(snapshot, "prod") {
		t.Fatal("prod connection should be offline")
	}
	if !anyRemoteConnectionOnline(snapshot) {
		t.Fatal("anyRemoteConnectionOnline should be true when staging is connected")
	}

	view.openSSHConnect()
	gtx, ops, router := layoutTestContext(1280, 900)
	render := func() {
		ops.Reset()
		gtx.Ops = ops
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
	render()
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	render()
	if view.settingsComponent.IsOpen() {
		t.Fatal("Escape on clean List View should close Settings")
	}
}
