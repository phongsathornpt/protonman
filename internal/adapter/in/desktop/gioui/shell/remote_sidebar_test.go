//go:build desktop || desktop_gio

package shell

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"gioui.org/io/key"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	"github.com/phongsathornpt/protonman/internal/core/sshconnection"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func remoteSidebarTestSnapshot() controller.Snapshot {
	sessions := make([]desktopstate.SessionState, 0, 9)
	for i := 0; i < 8; i++ {
		sessions = append(sessions, desktopstate.SessionState{
			ID:             fmt.Sprintf("local-%d", i),
			ProjectID:      "local-proj",
			AgentID:        controller.ProtonmanAgentID,
			Title:          fmt.Sprintf("Local task %d", i),
			Workspace:      "/workspaces/local",
			WorkspaceName:  "local",
			LastActivityAt: time.Unix(int64(100+i), 0),
		})
	}
	sessions = append(sessions, desktopstate.SessionState{
		ID:             "remote-1",
		ProjectID:      "ssh:staging:workspace:/srv/app",
		AgentID:        "ssh:staging",
		Title:          "Fix nginx upstream",
		Workspace:      "/srv/app",
		WorkspaceName:  "app",
		LastActivityAt: time.Unix(200, 0),
	})
	return controller.Snapshot{
		Connection: controller.ConnectionConnected,
		State: desktopstate.State{
			ActiveProjectID: "local-proj",
			ActiveSessionID: "local-0",
			ActiveAgentID:   controller.ProtonmanAgentID,
			Projects: []desktopstate.ProjectState{
				{ID: "local-proj", Name: "local", DefaultAgentID: controller.ProtonmanAgentID},
				{ID: "ssh:staging:workspace:/srv/app", Name: "app", DefaultAgentID: "ssh:staging", AgentIDs: []string{"ssh:staging"}},
			},
			Sessions: sessions,
		},
		SSHConnections: []controller.SSHConnectionSnapshot{
			{
				Profile:   sshconnection.Profile{ID: "staging", Name: "staging", Host: "staging.example.com", Port: 22, User: "ubuntu"},
				State:     string(sshconnection.StateConnected),
				LatencyMs: 24,
			},
			{
				Profile: sshconnection.Profile{ID: "prod", Name: "prod", Host: "prod.example.com", Port: 22, User: "deploy"},
				State:   string(sshconnection.StateFailed),
				Error:   "connection refused",
			},
		},
	}
}

func TestSidebarHostsAndProjectFiltering(t *testing.T) {
	snap := remoteSidebarTestSnapshot()
	hosts := sidebarHosts(snap)
	if len(hosts) != 3 {
		t.Fatalf("hosts len = %d, want 3", len(hosts))
	}
	if hosts[0].remote || hosts[0].label != "This Mac" || hosts[0].state != "online" {
		t.Fatalf("local host = %#v", hosts[0])
	}
	if !hosts[1].remote || hosts[1].agentID != "ssh:staging" || hosts[1].state != "online" || hosts[1].latencyMs != 24 {
		t.Fatalf("staging host = %#v", hosts[1])
	}
	if hosts[2].state != "failed" || hosts[2].errorText != "connection refused" {
		t.Fatalf("prod host = %#v", hosts[2])
	}

	localProj, remoteProj := snap.State.Projects[0], snap.State.Projects[1]
	if !projectBelongsToHost(localProj, hosts[0]) || projectBelongsToHost(remoteProj, hosts[0]) {
		t.Fatalf("local host filtering mismatch")
	}
	if !projectBelongsToHost(remoteProj, hosts[1]) || projectBelongsToHost(localProj, hosts[1]) {
		t.Fatalf("staging host filtering mismatch")
	}
	if projectBelongsToHost(remoteProj, hosts[2]) {
		t.Fatalf("remote project should not appear under different SSH host")
	}
}

func TestAccordionEntriesCapSearchAndRemoteAdd(t *testing.T) {
	snap := remoteSidebarTestSnapshot()
	view := New(NewTheme("mocha"), Bindings{})
	hosts := sidebarHosts(snap)

	// Local host caps expanded project sessions at 6 with Show More.
	entries := view.buildAccordionEntries(snap, hosts[0])
	var projects, sessions, showMore, addRemote int
	for _, e := range entries {
		switch e.kind {
		case accProject:
			projects++
		case accSession:
			sessions++
		case accShowMore:
			showMore++
			if e.label != "Show More" {
				t.Fatalf("show more label = %q, want Show More", e.label)
			}
		case accAddRemoteProject:
			addRemote++
		}
	}
	if projects != 1 || sessions != 6 || showMore != 1 || addRemote != 0 {
		t.Fatalf("local entries counts = proj:%d sess:%d more:%d add:%d", projects, sessions, showMore, addRemote)
	}

	// Expanding shows all 8 and switches label to Show Less.
	view.shellShowAllSessions = true
	entries = view.buildAccordionEntries(snap, hosts[0])
	sessions = 0
	for _, e := range entries {
		if e.kind == accSession {
			sessions++
		}
		if e.kind == accShowMore && e.label != "Show Less" {
			t.Fatalf("expanded label = %q, want Show Less", e.label)
		}
	}
	if sessions != 8 {
		t.Fatalf("expanded sessions = %d, want 8", sessions)
	}

	// Online remote host appends Add project action.
	entries = view.buildAccordionEntries(snap, hosts[1])
	foundAdd := false
	for _, e := range entries {
		if e.kind == accAddRemoteProject && e.label == "Add project…" {
			foundAdd = true
		}
	}
	if !foundAdd {
		t.Fatalf("expected Add project row for online remote host: %#v", entries)
	}

	// Failed remote host hides Add project action.
	for _, e := range view.buildAccordionEntries(snap, hosts[2]) {
		if e.kind == accAddRemoteProject {
			t.Fatal("failed remote host must not expose Add project action")
		}
	}

	// Search filters sessions across projects directly and attaches host tag.
	view.sidebarData.SearchEditor().SetText("nginx")
	entries = view.buildAccordionEntries(snap, hosts[0])
	if len(entries) != 1 || entries[0].kind != accSession || entries[0].row.SessionID != "remote-1" || entries[0].hostTag != "staging" {
		t.Fatalf("search entries = %#v, want [remote-1 hostTag=staging]", entries)
	}
}

func TestHostSwitcherPopoverEscapeAndRemotePickerLifecycle(t *testing.T) {
	done := make(chan struct{})
	added := make(chan string, 1)
	var listErr error
	view := New(NewTheme("mocha"), Bindings{
		ListRemoteDirectories: func(agentID, target string) (controller.RemoteDirList, error) {
			if listErr != nil {
				return controller.RemoteDirList{}, listErr
			}
			return controller.RemoteDirList{
				Path:   "/srv/app",
				Parent: "/srv",
				Entries: []controller.RemoteDirEntry{
					{Name: "frontend", Path: "/srv/app/frontend", IsGit: true},
					{Name: "backend", Path: "/srv/app/backend", IsGit: true},
				},
			}, nil
		},
		AddRemoteProject: func(agentID, dir, name string) error {
			added <- agentID + ":" + dir + ":" + name
			close(done)
			return nil
		},
	})
	snap := remoteSidebarTestSnapshot()
	gtx, ops, router := layoutTestContext(1360, 820)
	render := func() {
		ops.Reset()
		gtx.Ops = ops
		view.Layout(gtx, snap)
		router.Frame(gtx.Ops)
	}

	// Host switcher opens and closes on Escape.
	view.shellHostTriggerButton.Click()
	render()
	if !view.shellHostMenuOpen {
		t.Fatal("host trigger did not open popover")
	}
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	render()
	if view.shellHostMenuOpen {
		t.Fatal("Escape did not close host switcher popover")
	}

	// Picker refuses offline hosts and loads online host directories asynchronously.
	hosts := sidebarHosts(snap)
	view.openRemoteFolderPicker(hosts[2])
	if view.isRemotePickerOpen() {
		t.Fatal("picker opened for failed SSH host")
	}
	view.openRemoteFolderPicker(hosts[1])
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		view.remotePickerMu.Lock()
		loading := view.remotePickerLoading
		path := view.remotePickerPath
		view.remotePickerMu.Unlock()
		if !loading && path == "/srv/app" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	render()

	// Select frontend and confirm Add project; drains pending host filter safely on UI thread.
	view.remotePickerRowButton("/srv/app/frontend").Click()
	render()
	view.remotePickerConfirmBtn.Click()
	render()
	select {
	case got := <-added:
		if got != "ssh:staging:/srv/app/frontend:frontend" {
			t.Fatalf("AddRemoteProject = %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for AddRemoteProject")
	}
	<-done
	// Wait briefly for goroutine to release state and then render to drain pending host filter.
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && view.isRemotePickerOpen() {
		time.Sleep(5 * time.Millisecond)
	}
	render()
	if view.isRemotePickerOpen() {
		t.Fatal("picker should close after AddRemoteProject succeeds")
	}
	if view.shellHostFilter != "ssh:staging" {
		t.Fatalf("shellHostFilter = %q, want ssh:staging", view.shellHostFilter)
	}

	// Surface ListRemoteDirectories errors cleanly and dismiss with Escape.
	listErr = errors.New("permission denied")
	view.openRemoteFolderPicker(hosts[1])
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		view.remotePickerMu.Lock()
		errText := view.remotePickerError
		view.remotePickerMu.Unlock()
		if errText != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	render()
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	render()
	if view.isRemotePickerOpen() {
		t.Fatal("Escape did not close remote folder picker")
	}
}
