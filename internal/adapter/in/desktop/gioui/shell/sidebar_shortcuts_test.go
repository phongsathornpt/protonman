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
