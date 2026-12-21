//go:build desktop || desktop_gio

package shell

import (
	"errors"
	"testing"

	"gioui.org/io/key"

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

func TestSSHConnectSidebarOpensAndMapsBindings(t *testing.T) {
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
	if !view.sshConnectOpen {
		t.Fatal("sidebar remote connection row did not open SSH Connect")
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
	// OnOpenSession does not mutate Shell off-thread; Component calls OnClose on
	// the UI thread after completion.
	if !view.sshConnectOpen {
		t.Fatal("OnOpenSession itself should not close modal before UI-thread OnClose")
	}
	input.OnClose()
	if view.sshConnectOpen {
		t.Fatal("OnClose should close SSH Connect")
	}

	// Errors from the binding surface without closing the modal.
	view.openSSHConnect()
	view.bind.OpenSSHRemoteSession = func(string) error { return errors.New("remote disconnected") }
	input = view.sshConnectInput(snapshot)
	if err := input.OnOpenSession("staging"); err == nil || err.Error() != "remote disconnected" {
		t.Fatalf("open error = %v", err)
	}
	if !view.sshConnectOpen {
		t.Fatal("failed Open remote session must keep the modal open")
	}
}

func TestSSHConnectShellPointerClicksAndEmptyState(t *testing.T) {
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
	// Empty first-run state must stay editable across frames.
	view.sshConnectComponent.AuthButton("password").Click()
	view.sshConnectComponent.NameEditor().SetText("edge-box")
	render()
	render()
	if got := view.sshConnectComponent.NameEditor().Text(); got != "edge-box" {
		t.Fatalf("empty state wiped name editor to %q", got)
	}
	// Escape when dirty triggers the inline guard instead of silently closing.
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	render()
	if !view.sshConnectOpen {
		t.Fatal("Escape with unsaved edits should ask before closing")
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
	if view.sshConnectOpen {
		t.Fatal("Escape should close SSH Connect")
	}
}
