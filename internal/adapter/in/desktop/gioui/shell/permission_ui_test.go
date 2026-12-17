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

	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func TestPermissionPanelEnrichedRendering(t *testing.T) {
	view := New(NewTheme("dark"), Bindings{})
	state := desktopstate.State{
		ActiveSessionID: "s1",
		PermissionInbox: []desktopstate.PermissionRequest{
			{
				RequestID: "p1",
				SessionID: "s1",
				Title:     "Execute shell script",
				ToolName:  "bash",
				Command:   "go test -v ./...",
				Risk:      "destructive",
				RawJSON:   `{"command": "go test -v ./..."}`,
				Options: []desktopstate.PermissionOption{
					{ID: "allow_once", Name: "Allow once"},
					{ID: "allow_session", Name: "Allow for session"},
					{ID: "reject_once", Name: "Deny"},
				},
			},
		},
	}

	var operations op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &operations,
		Constraints: layout.Exact(image.Point{X: 800, Y: 600}),
		Metric:      unit.Metric{},
		Now:         time.Now(),
		Source:      router.Source(),
	}

	dims := view.layoutPermissionPanel(gtx, state, state.PermissionInbox[0])
	if dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("layoutPermissionPanel dims = %v, want positive size", dims.Size)
	}
}

func TestQuestionPanelEnrichedRendering(t *testing.T) {
	view := New(NewTheme("dark"), Bindings{})
	state := desktopstate.State{
		ActiveSessionID: "s1",
		QuestionInbox: []desktopstate.QuestionRequest{
			{
				RequestID: "q1",
				SessionID: "s1",
				Questions: []desktopstate.QuestionItemState{
					{
						Question:    "Which architecture layer should this adapter target?",
						Options:     []string{"internal/adapter/in", "internal/adapter/out", "internal/core"},
						Multiple:    false,
						Recommended: "internal/adapter/in",
					},
				},
			},
		},
	}

	var operations op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &operations,
		Constraints: layout.Exact(image.Point{X: 800, Y: 600}),
		Metric:      unit.Metric{},
		Now:         time.Now(),
		Source:      router.Source(),
	}

	dims := view.layoutQuestionPanel(gtx, state, state.QuestionInbox[0])
	if dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("layoutQuestionPanel dims = %v, want positive size", dims.Size)
	}
}

func TestBackgroundAttentionBanner(t *testing.T) {
	view := New(NewTheme("dark"), Bindings{})
	var selectedSession string
	view.bind.SelectSession = func(_ string, s string) {
		selectedSession = s
	}

	state := desktopstate.State{
		ActiveSessionID: "session-active",
		Sessions: []desktopstate.SessionState{
			{ID: "session-active", Title: "Current Work"},
			{ID: "session-bg", Title: "Background Refactor"},
		},
		PermissionInbox: []desktopstate.PermissionRequest{
			{
				RequestID: "p-bg",
				SessionID: "session-bg",
				Title:     "Run migrations",
				Command:   "npm run migrate",
			},
		},
	}

	var operations op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &operations,
		Constraints: layout.Exact(image.Point{X: 800, Y: 600}),
		Metric:      unit.Metric{},
		Now:         time.Now(),
		Source:      router.Source(),
	}

	target := backgroundAttentionTarget(state, "", "session-active")
	if target == nil {
		t.Fatal("backgroundAttentionTarget expected a waiting session, got nil")
	}
	if target.sessionID != "session-bg" || target.kind != "permission" {
		t.Fatalf("backgroundAttentionTarget = %+v, want session-bg/permission", target)
	}
	dims := view.layoutBackgroundAttentionBanner(gtx, *target)
	if dims.Size.Y <= 0 {
		t.Fatalf("layoutBackgroundAttentionBanner expected positive height, got %v", dims.Size)
	}

	// When current session is the waiting one, banner should not appear
	if current := backgroundAttentionTarget(state, "", "session-bg"); current != nil {
		t.Fatalf("backgroundAttentionTarget expected nil for active session, got %+v", current)
	}
	dimsCurrent := view.layoutBackgroundAttentionBanner(gtx, backgroundAttention{})
	if dimsCurrent.Size.Y != 0 {
		t.Fatalf("layoutBackgroundAttentionBanner expected zero height for empty target, got %v", dimsCurrent.Size)
	}
	_ = selectedSession
}

func TestPermissionAuditTimelineItemRendering(t *testing.T) {
	view := New(NewTheme("dark"), Bindings{})
	item := desktopstate.TimelineItem{
		ID:     "perm-audit-1",
		Kind:   desktopstate.TimelinePermission,
		Title:  "Allowed once · go test -v ./...",
		Text:   "Decision: allow_once",
		Status: "Allowed once",
	}

	var operations op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &operations,
		Constraints: layout.Exact(image.Point{X: 800, Y: 600}),
		Metric:      unit.Metric{},
		Now:         time.Now(),
		Source:      router.Source(),
	}

	dims := view.layoutPermissionAuditItem(gtx, item)
	if dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("layoutPermissionAuditItem dims = %v, want positive size", dims.Size)
	}
}

func TestOrderedPermissionOptionsPutsPrimaryAllowOnTheRight(t *testing.T) {
	options := []desktopstate.PermissionOption{
		{ID: "allow_once", Name: "Allow once"},
		{ID: "allow_session", Name: "Allow for this session"},
		{ID: "reject_once", Name: "Deny"},
	}
	ordered := orderedPermissionOptions(options)
	if len(ordered) != 3 || ordered[0].ID != "reject_once" || ordered[1].ID != "allow_session" || ordered[2].ID != "allow_once" {
		t.Fatalf("ordered permission options = %+v, want Deny, session allow, primary allow", ordered)
	}
}
