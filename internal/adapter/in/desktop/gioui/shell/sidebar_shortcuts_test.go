//go:build desktop || desktop_gio

package shell

import (
	"testing"

	"gioui.org/io/key"

	sidebarcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/sidebar"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
)

func TestSidebarKeyboardShortcutsRenamePinAndDelete(t *testing.T) {
	pinned := ""
	view := New(NewTheme("mocha"), Bindings{
		TogglePinSession: func(agentID, sessionID string) { pinned = agentID + ":" + sessionID },
	})
	snapshot := desktopCaptureSnapshot()
	snapshot.CustomTitles = map[string]string{
		sidebarcomponent.SessionWidgetKey("session", controller.ProtonmanAgentID): "Custom title",
	}
	gtx, ops, router := layoutTestContext(1360, 820)
	render := func() {
		ops.Reset()
		gtx.Ops = ops
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
	render()

	router.Queue(key.Event{Name: "P", Modifiers: key.ModShortcut | key.ModShift, State: key.Press})
	render()
	if pinned != controller.ProtonmanAgentID+":session" {
		t.Fatalf("Cmd/Ctrl+Shift+P pinned %q, want active session", pinned)
	}

	router.Queue(key.Event{Name: key.NameF2, State: key.Press})
	render()
	if got := view.sidebarData.EditingSessionID(); got != "session" {
		t.Fatalf("F2 started renaming %q, want active session", got)
	}
	if got := view.sidebarData.RenameEditor().Text(); got != "Custom title" {
		t.Fatalf("F2 rename editor text = %q, want custom title", got)
	}

	router.Queue(key.Event{Name: key.NameDeleteBackward, Modifiers: key.ModShortcut, State: key.Press})
	render()
	if !view.sidebarData.HasDeleteTarget() {
		t.Fatal("Cmd/Ctrl+Backspace did not open delete confirmation for the active session")
	}
}

func TestReferenceSidebarSearchRenameAndCollapse(t *testing.T) {
	var renamed string
	view := New(NewTheme("mocha"), Bindings{
		RenameSession: func(agentID, sessionID, title string) {
			renamed = agentID + ":" + sessionID + "=" + title
		},
	})
	snapshot := desktopCaptureSnapshot()
	gtx, ops, router := layoutTestContext(1360, 820)
	render := func() {
		ops.Reset()
		gtx.Ops = ops
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
	render()

	// Cmd+K opens inline search and Escape clears/closes it.
	router.Queue(key.Event{Name: "K", Modifiers: key.ModShortcut, State: key.Press})
	render()
	if !view.sidebarData.SearchExpanded() {
		t.Fatal("Cmd/Ctrl+K did not expand sidebar search")
	}
	view.sidebarData.SearchEditor().SetText("nomatch")
	render()
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	render()
	if view.sidebarData.SearchExpanded() || view.sidebarData.SearchQuery() != "" {
		t.Fatalf("Escape did not close/clear search: expanded=%v query=%q", view.sidebarData.SearchExpanded(), view.sidebarData.SearchQuery())
	}

	// F2 renders inline rename editor in the reference sidebar and Return commits.
	router.Queue(key.Event{Name: key.NameF2, State: key.Press})
	render()
	view.sidebarData.RenameEditor().SetText("Renamed session")
	render()
	router.Queue(key.Event{Name: key.NameReturn, State: key.Press})
	render()
	want := controller.ProtonmanAgentID + ":session=Renamed session"
	if renamed != want {
		t.Fatalf("renamed = %q, want %q", renamed, want)
	}
	if view.sidebarData.EditingSessionID() != "" {
		t.Fatalf("rename editor stayed active after Return: %q", view.sidebarData.EditingSessionID())
	}

	// Section header toggles flip collapse flags.
	view.shellProjectsToggle.Click()
	view.shellSessionsToggle.Click()
	render()
	if !view.shellProjectsCollapsed || !view.shellSessionsCollapsed {
		t.Fatalf("section collapse flags = projects:%v sessions:%v, want both true", view.shellProjectsCollapsed, view.shellSessionsCollapsed)
	}
	view.shellProjectsToggle.Click()
	view.shellSessionsToggle.Click()
	render()
	if view.shellProjectsCollapsed || view.shellSessionsCollapsed {
		t.Fatalf("section collapse flags = projects:%v sessions:%v, want both false", view.shellProjectsCollapsed, view.shellSessionsCollapsed)
	}
}
