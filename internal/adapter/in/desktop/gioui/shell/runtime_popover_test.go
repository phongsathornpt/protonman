//go:build desktop || desktop_gio

package shell

import (
	"testing"

	"gioui.org/io/key"
	"gioui.org/layout"

	conversationcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/conversation"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func TestRuntimePopoverDisabledWhenBusy(t *testing.T) {
	sh := New(NewTheme("light"), Bindings{})
	var modelChanged, reasoningChanged bool
	sh.bind.SetRuntimeModel = func(_, _ string) { modelChanged = true }
	sh.bind.SetRuntimeReasoning = func(_ string) { reasoningChanged = true }

	session := desktopstate.SessionState{
		ID:              "sess-1",
		AvailableModels: []string{"claude-3-7-sonnet"},
		Runtime: desktopstate.RuntimeSettingsState{
			Provider:  "protonman",
			Model:     "claude-3-5-sonnet",
			Reasoning: "auto",
		},
	}
	snapshot := controller.Snapshot{}

	gtx := testLayoutContext()

	// Try clicking model button when enabled is false
	sh.agentModelButton("claude-3-7-sonnet").Click()
	sh.layoutModelPopover(gtx, session, snapshot, false)
	if modelChanged {
		t.Fatal("model should not change when popover is disabled")
	}

	// Try clicking reasoning button when enabled is false
	sh.popoverReasoningButton("high").Click()
	sh.layoutReasoningPopover(gtx, session, false)
	if reasoningChanged {
		t.Fatal("reasoning should not change when popover is disabled")
	}
}

func TestPermissionModeDisabledWhenBusy(t *testing.T) {
	sh := New(NewTheme("light"), Bindings{})
	var modeChanged bool
	sh.bind.SetRuntimePermissionMode = func(_ string) { modeChanged = true }

	session := desktopstate.SessionState{
		ID: "sess-1",
		Runtime: desktopstate.RuntimeSettingsState{
			PermissionMode: "ask",
		},
	}

	gtx := testLayoutContext()
	sh.popoverPermissionModeButton("plan").Click()
	sh.layoutPermissionModePopover(gtx, session, false)

	if modeChanged {
		t.Fatal("permission mode should not change when popover is disabled")
	}
}

// Only one runtime popover may be open at a time. Overlapping overlays make the
// composer unusable and let a click land on the wrong surface, so opening one
// popover must close the others and ClosePopovers must close all of them.
func TestRuntimePopoverMutualExclusivity(t *testing.T) {
	sh := New(NewTheme("light"), Bindings{})
	widgets := sh.runtimeComponent.Widgets()
	if widgets.ModelPopoverVisible || widgets.ReasoningPopoverVisible || widgets.PermissionModePopoverVisible {
		t.Fatal("runtime popovers must start closed")
	}

	sh.openModelPopover()
	if !widgets.ModelPopoverVisible || widgets.ReasoningPopoverVisible || widgets.PermissionModePopoverVisible {
		t.Fatalf("after openModelPopover: model=%v reasoning=%v permission=%v; want only model open",
			widgets.ModelPopoverVisible, widgets.ReasoningPopoverVisible, widgets.PermissionModePopoverVisible)
	}
	if !widgets.ModelSearchFocusPending {
		t.Fatal("opening the model popover must request search focus")
	}

	sh.openReasoningPopover()
	if widgets.ModelPopoverVisible || !widgets.ReasoningPopoverVisible || widgets.PermissionModePopoverVisible {
		t.Fatalf("after openReasoningPopover: model=%v reasoning=%v permission=%v; want only reasoning open",
			widgets.ModelPopoverVisible, widgets.ReasoningPopoverVisible, widgets.PermissionModePopoverVisible)
	}

	sh.openPermissionModePopover()
	if widgets.ModelPopoverVisible || widgets.ReasoningPopoverVisible || !widgets.PermissionModePopoverVisible {
		t.Fatalf("after openPermissionModePopover: model=%v reasoning=%v permission=%v; want only permission open",
			widgets.ModelPopoverVisible, widgets.ReasoningPopoverVisible, widgets.PermissionModePopoverVisible)
	}

	sh.closePopovers()
	if widgets.ModelPopoverVisible || widgets.ReasoningPopoverVisible || widgets.PermissionModePopoverVisible {
		t.Fatalf("closePopovers left model=%v reasoning=%v permission=%v open",
			widgets.ModelPopoverVisible, widgets.ReasoningPopoverVisible, widgets.PermissionModePopoverVisible)
	}
}

// Opening an overlay from the live tail must suspend tail-follow, and closing
// it must restore the tail and clear the anchor. If the anchor leaked, the
// transcript would stop following new messages forever after the first popover.
func TestOpeningPopoverSuspendsTailFollowUntilClosed(t *testing.T) {
	sh := New(NewTheme("light"), Bindings{})
	timeline := sh.conversationUI.Timeline()

	sh.openModelPopover()
	if !sh.tailFollowBeforeOverlay {
		t.Fatal("opening an overlay from the live tail must suspend tail-follow")
	}
	// move the transcript while suspended; closing must snap back to the end.
	timeline.Position = layout.Position{First: 12, Offset: 400}
	timeline.ScrollToEnd = false

	sh.closePopovers()
	if sh.tailFollowBeforeOverlay {
		t.Fatal("closing the overlay must clear the tail-follow anchor")
	}
	if !timeline.ScrollToEnd || timeline.Position.First != 0 {
		t.Fatalf("closing an overlay must resume the tail: ScrollToEnd=%v Position=%v",
			timeline.ScrollToEnd, timeline.Position)
	}
}

func TestComposerOverlayHelperIncludesSkillPopoverAndMention(t *testing.T) {
	sh := New(NewTheme("light"), Bindings{})
	if sh.hasRuntimePopoverOpen() || sh.hasComposerOverlayOpen() {
		t.Fatal("fresh shell must report no overlays open")
	}

	sh.skillPopoverVisible = true
	sh.tailFollowBeforeOverlay = true
	if !sh.hasRuntimePopoverOpen() || !sh.hasComposerOverlayOpen() {
		t.Fatal("skill popover must be treated as an open runtime/composer overlay")
	}
	sh.conversationUI.Timeline().Position = layout.Position{BeforeEnd: true}
	sh.openModelPopover()
	if !sh.tailFollowBeforeOverlay {
		t.Fatal("switching from skill popover to model popover must preserve tail-follow anchor")
	}
	sh.closePopovers()
	if sh.hasRuntimePopoverOpen() {
		t.Fatal("closePopovers must clear skill and model popovers")
	}

	sh.mentionActive = true
	sh.mentionItems = []conversationcomponent.MentionItem{{Name: "main.go"}}
	if !sh.hasComposerOverlayOpen() {
		t.Fatal("active mention popup with items must count as an open composer overlay")
	}
	if sh.hasRuntimePopoverOpen() {
		t.Fatal("mention popup must not count as a runtime popover")
	}
}

func TestGlobalPopoverShortcutsRequireEditableSession(t *testing.T) {
	sh := New(NewTheme("dark"), Bindings{})
	busySession := desktopstate.SessionState{
		ID:        "session-a",
		AgentID:   controller.ProtonmanAgentID,
		ProjectID: "project",
		Workspace: "/workspace",
		Status:    desktopstate.TaskRunning,
	}
	snapshot := controller.Snapshot{
		Connection:   controller.ConnectionConnected,
		HistoryState: controller.HistoryStateLoaded,
		State: desktopstate.State{
			ActiveProjectID: "project",
			ActiveSessionID: busySession.ID,
			Projects:        []desktopstate.ProjectState{{ID: "project", Name: "Protonman"}},
			Sessions:        []desktopstate.SessionState{busySession},
		},
	}
	gtx, ops, router := layoutTestContext(1280, 760)
	render := func() {
		ops.Reset()
		gtx.Ops = ops
		sh.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
	render()
	for _, name := range []key.Name{"M", "R", "P"} {
		router.Queue(key.Event{Name: name, Modifiers: key.ModAlt, State: key.Press})
		render()
		if sh.hasRuntimePopoverOpen() {
			t.Fatalf("Alt+%s opened a popover while session is busy", name)
		}
	}
}
