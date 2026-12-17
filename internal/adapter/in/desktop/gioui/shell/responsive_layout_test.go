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

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func responsiveLayoutSnapshot(loading, empty bool) controller.Snapshot {
	response := "อัปเดตหน้าตา conversation timeline เรียบร้อยแล้วครับ\n\n### สิ่งที่ปรับ\n\n- ปรับ `Thinking` และ `Activity` เป็นแถว flat\n\n```go\nfunc main() { println(\"Protonman\") }\n```\n"
	session := desktopstate.SessionState{
		ID: "session", AgentID: controller.ProtonmanAgentID, ProjectID: "project",
		Title: "Responsive conversation timeline audit", Workspace: "/workspaces/protonman",
		Status: desktopstate.TaskCompleted,
		Context: desktopstate.SessionContextState{
			Goal: "ตรวจสอบทุกขนาดและทุก layout ของ conversation timeline และ chatbox รวมถึงข้อความ goal ที่ยาวมากเป็นพิเศษ",
			Todo: desktopstate.TodoState{Items: []desktopstate.TodoItemState{{Status: "completed"}, {Status: "in_progress"}}},
		},
		Runtime: desktopstate.RuntimeSettingsState{Provider: "protonman", Model: "deepseek-v4.1-flash-free", Reasoning: "high", PermissionMode: "ask"},
	}
	if !empty {
		session.Timeline = []desktopstate.TimelineItem{
			{ID: "u1", Kind: desktopstate.TimelineUser, Text: "ตรวจสอบทุกขนาดและทุก layout ของ conversation timeline"},
			{ID: "a1", Kind: desktopstate.TimelineAssistant, Text: "Checking layout...</think>" + response},
			{ID: "s1", Kind: desktopstate.TimelineStatus, Status: "warning", Title: "Context compacted", Text: "Older messages were summarized."},
			{ID: "t1", Kind: desktopstate.TimelineTool, Title: "edit: conversation_timeline.go", Status: "completed", Text: "diff --git a/x b/x\n+++ b/x\n@@ -1 +1 @@\n-old\n+new\n"},
		}
		session.Subagents = []desktopstate.SubagentState{{ID: "sub1", Profile: "agility", Task: "Inspect timeline hierarchy", Summary: "Flattened nested cards.", Status: "completed"}}
	}
	historyState := controller.HistoryStateLoaded
	if loading {
		session.Timeline = nil
		session.Subagents = nil
		historyState = controller.HistoryStateLoading
	}
	return controller.Snapshot{
		Connection: controller.ConnectionConnected, Status: "Connected", HistoryState: historyState, Revision: 1,
		State: desktopstate.State{
			ActiveProjectID: "project", ActiveSessionID: "session", ActiveAgentID: controller.ProtonmanAgentID,
			Projects: []desktopstate.ProjectState{{ID: "project", Name: "proton", DefaultAgentID: controller.ProtonmanAgentID}},
			Sessions: []desktopstate.SessionState{session},
		},
	}
}

func TestResponsiveLayoutMatrix(t *testing.T) {
	cases := []struct {
		name               string
		width, height      int
		dpi                float32
		sidebar, inspector bool
		loading, empty     bool
	}{
		{name: "wide 1920 inspector", width: 1920, height: 1080, sidebar: true, inspector: true},
		{name: "desktop 1440 inspector", width: 1440, height: 900, sidebar: true, inspector: true},
		{name: "wide 1360 inspector", width: 1360, height: 900, sidebar: true, inspector: true},
		{name: "docked 1180 inspector", width: 1180, height: 800, sidebar: true, inspector: true},
		{name: "tight 1024 inspector", width: 1024, height: 768, sidebar: true, inspector: true},
		{name: "takeover 900 inspector", width: 900, height: 700, sidebar: true, inspector: true},
		{name: "takeover 760 inspector", width: 760, height: 600, sidebar: true, inspector: true},
		{name: "docked 760 inspector no sidebar", width: 760, height: 600, sidebar: false, inspector: true},
		{name: "compact 900 default", width: 900, height: 700, sidebar: true},
		{name: "compact 800 default", width: 800, height: 620, sidebar: true},
		{name: "compact 760 default", width: 760, height: 600, sidebar: true},
		{name: "compact 760 no sidebar", width: 760, height: 600, sidebar: false},
		{name: "compact 760 loading", width: 760, height: 600, sidebar: true, loading: true},
		{name: "compact 760 empty", width: 760, height: 600, sidebar: true, empty: true},
		{name: "hidpi 760 docked inspector", width: 760, height: 600, dpi: 2, sidebar: false, inspector: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dpi := tc.dpi
			if dpi == 0 {
				dpi = 1
			}
			pixelWidth, pixelHeight := int(float32(tc.width)*dpi), int(float32(tc.height)*dpi)
			view := New(NewTheme("mocha"), Bindings{})
			view.sidebarData.SetVisible(tc.sidebar)
			snapshot := responsiveLayoutSnapshot(tc.loading, tc.empty)
			var ops op.Ops
			var router input.Router
			gtx := layout.Context{
				Ops:         &ops,
				Constraints: layout.Exact(image.Pt(pixelWidth, pixelHeight)),
				Metric:      unit.Metric{PxPerDp: dpi, PxPerSp: dpi},
				Now:         time.Unix(1, 0),
				Source:      router.Source(),
			}
			render := func() {
				ops.Reset()
				gtx.Ops = &ops
				dims := view.Layout(gtx, snapshot)
				if dims.Size != image.Pt(pixelWidth, pixelHeight) {
					t.Fatalf("layout dims = %v, want %dx%d", dims.Size, pixelWidth, pixelHeight)
				}
				router.Frame(gtx.Ops)
			}
			render()
			if tc.inspector {
				view.inspectorComponent.SetVisible(true)
				render()
			}
		})
	}
}
