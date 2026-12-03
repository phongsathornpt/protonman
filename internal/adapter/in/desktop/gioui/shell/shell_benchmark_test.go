//go:build desktop || desktop_gio

package shell

import (
	"image"
	"strconv"
	"strings"
	"testing"
	"time"

	"gioui.org/font"
	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

var compactTextBenchmarkSink string

func BenchmarkCompactInspectorTextLongMessage(b *testing.B) {
	message := strings.Repeat("長いストリーミング応答です。", 1<<15)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		compactTextBenchmarkSink = compactInspectorText(message, 512)
	}
}

func BenchmarkConversationItemDescriptionBounded(b *testing.B) {
	item := desktopstate.TimelineItem{
		Kind: desktopstate.TimelineAssistant,
		Text: strings.Repeat("x", controller.MaxMessageStreamBytes),
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		compactTextBenchmarkSink = conversationItemDescription(item)
	}
}

func BenchmarkConversationItemDescriptionLegacy(b *testing.B) {
	item := desktopstate.TimelineItem{
		Kind: desktopstate.TimelineAssistant,
		Text: strings.Repeat("x", controller.MaxMessageStreamBytes),
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		parts := []string{string(item.Kind)}
		if item.Title != "" {
			parts = append(parts, item.Title)
		}
		if item.Status != "" {
			parts = append(parts, item.Status)
		}
		if item.Text != "" {
			parts = append(parts, item.Text)
		}
		compactTextBenchmarkSink = compactInspectorText(strings.Join(parts, ", "), 512)
	}
}

func BenchmarkShellLayoutStable(b *testing.B) {
	view := New(NewTheme("light"), Bindings{})
	snapshot := benchmarkShellSnapshot()
	var operations op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &operations,
		Constraints: layout.Exact(image.Pt(1180, 760)),
		Metric:      unit.Metric{},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	view.Layout(gtx, snapshot)
	router.Frame(gtx.Ops)

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		operations.Reset()
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
}

func BenchmarkShellLayoutLargeHistory(b *testing.B) {
	view := New(NewTheme("light"), Bindings{})
	snapshot := benchmarkShellSnapshot()
	const count = 8192
	timeline := make([]desktopstate.TimelineItem, count)
	for index := range timeline {
		timeline[index] = desktopstate.TimelineItem{
			Kind: desktopstate.TimelineUser,
			ID:   "message-" + strconv.Itoa(index),
			Text: "A retained message in a large session.",
		}
	}
	snapshot.State.Sessions[0].Timeline = timeline
	var operations op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &operations,
		Constraints: layout.Exact(image.Pt(1180, 760)),
		Metric:      unit.Metric{},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	view.Layout(gtx, snapshot)
	router.Frame(gtx.Ops)

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		operations.Reset()
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
}

func BenchmarkSidebarRowsCacheMatchesManyProjects(b *testing.B) {
	const count = 256
	state := desktopstate.State{
		Projects: make([]desktopstate.ProjectState, count),
		Sessions: make([]desktopstate.SessionState, count),
	}
	for index := range count {
		id := strconv.Itoa(index)
		projectID := "project-" + id
		state.Projects[index] = desktopstate.ProjectState{ID: projectID, Name: "Project " + id}
		state.Sessions[index] = desktopstate.SessionState{
			ID:        "session-" + id,
			ProjectID: projectID,
			AgentID:   controller.ProtonmanAgentID,
			Title:     "Session " + id,
			Status:    desktopstate.TaskIdle,
		}
	}
	_, cache := buildSidebarRows(state)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if !cache.matches(state) {
			b.Fatal("unchanged sidebar state did not match cache")
		}
	}
}

func BenchmarkSidebarRowsSnapshotRevisionHit(b *testing.B) {
	for _, count := range []int{16, 256, 4096} {
		b.Run(strconv.Itoa(count), func(b *testing.B) {
			state := desktopstate.State{
				Projects: make([]desktopstate.ProjectState, count),
				Sessions: make([]desktopstate.SessionState, count),
			}
			for index := range count {
				id := strconv.Itoa(index)
				projectID := "project-" + id
				state.Projects[index] = desktopstate.ProjectState{ID: projectID, Name: "Project " + id}
				state.Sessions[index] = desktopstate.SessionState{ID: "session-" + id, ProjectID: projectID, AgentID: controller.ProtonmanAgentID, Title: "Session " + id}
			}
			snapshot := controller.Snapshot{State: state, Revision: 1}
			view := New(NewTheme("light"), Bindings{})
			view.sidebarRows(snapshot)
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if len(view.sidebarRows(snapshot)) != count*2 {
					b.Fatal("cached sidebar row count changed")
				}
			}
		})
	}
}

func BenchmarkShellLayoutStreamingAssistant(b *testing.B) {
	view := New(NewTheme("light"), Bindings{})
	snapshot := benchmarkShellSnapshot()
	textVariants := benchmarkStreamingTextVariants(strings.Repeat("streamed markdown **content** ", 160))
	snapshot.State.Sessions[0].Timeline = []desktopstate.TimelineItem{{
		Kind:      desktopstate.TimelineAssistant,
		ID:        "assistant-1",
		Text:      textVariants[0],
		Streaming: true,
	}}
	var operations op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &operations,
		Constraints: layout.Exact(image.Pt(1180, 760)),
		Metric:      unit.Metric{},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	view.Layout(gtx, snapshot)
	router.Frame(gtx.Ops)

	b.ReportAllocs()
	b.ResetTimer()
	for index := range b.N {
		snapshot.State.Sessions[0].Timeline[0].Text = textVariants[index%len(textVariants)]
		snapshot.Revision++
		operations.Reset()
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
}

func BenchmarkShellLayoutStreamingAssistantStableText(b *testing.B) {
	view := New(NewTheme("light"), Bindings{})
	snapshot := benchmarkShellSnapshot()
	snapshot.State.Sessions[0].Timeline = []desktopstate.TimelineItem{{
		Kind:      desktopstate.TimelineAssistant,
		ID:        "assistant-1",
		Text:      strings.Repeat("streamed markdown **content** ", 160),
		Streaming: true,
	}}
	var operations op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &operations,
		Constraints: layout.Exact(image.Pt(1180, 760)),
		Metric:      unit.Metric{},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	view.Layout(gtx, snapshot)
	router.Frame(gtx.Ops)

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		snapshot.Revision++
		operations.Reset()
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
}

func BenchmarkShellLayoutStreamingAssistantLongText(b *testing.B) {
	view := New(NewTheme("light"), Bindings{})
	snapshot := benchmarkShellSnapshot()
	textVariants := benchmarkStreamingTextVariants(strings.Repeat("streamed markdown **content** ", 640))
	snapshot.State.Sessions[0].Timeline = []desktopstate.TimelineItem{{
		Kind:      desktopstate.TimelineAssistant,
		ID:        "assistant-1",
		Text:      textVariants[0],
		Streaming: true,
	}}
	var operations op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &operations,
		Constraints: layout.Exact(image.Pt(1180, 760)),
		Metric:      unit.Metric{},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	view.Layout(gtx, snapshot)
	router.Frame(gtx.Ops)

	b.ReportAllocs()
	b.ResetTimer()
	for index := range b.N {
		snapshot.State.Sessions[0].Timeline[0].Text = textVariants[index%len(textVariants)]
		snapshot.Revision++
		operations.Reset()
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
}

func BenchmarkShellLayoutCompletedAssistantOversized(b *testing.B) {
	view := New(NewTheme("light"), Bindings{})
	snapshot := benchmarkShellSnapshot()
	textA := strings.Repeat("completed response **markdown** a ", 1<<15)
	textB := strings.Repeat("completed response **markdown** b ", 1<<15)
	snapshot.State.Sessions[0].Timeline = []desktopstate.TimelineItem{{
		Kind: desktopstate.TimelineAssistant,
		ID:   "assistant-completed",
		Text: textA,
	}}
	var operations op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &operations,
		Constraints: layout.Exact(image.Pt(1180, 760)),
		Metric:      unit.Metric{},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	view.Layout(gtx, snapshot)
	router.Frame(gtx.Ops)

	b.ReportAllocs()
	b.ResetTimer()
	for index := range b.N {
		if index%2 == 0 {
			snapshot.State.Sessions[0].Timeline[0].Text = textB
		} else {
			snapshot.State.Sessions[0].Timeline[0].Text = textA
		}
		snapshot.Revision++
		operations.Reset()
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
}

func BenchmarkShellLayoutExpandedAssistantOversizedPart(b *testing.B) {
	view := New(NewTheme("light"), Bindings{})
	snapshot := benchmarkShellSnapshot()
	textA := strings.Repeat("completed response **markdown** a ", 1<<15)
	textB := strings.Repeat("completed response **markdown** b ", 1<<15)
	snapshot.State.Sessions[0].Timeline = []desktopstate.TimelineItem{{
		Kind: desktopstate.TimelineAssistant,
		ID:   "assistant-completed",
		Text: textA,
	}}
	var operations op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &operations,
		Constraints: layout.Exact(image.Pt(1180, 760)),
		Metric:      unit.Metric{},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	view.Layout(gtx, snapshot)
	router.Frame(gtx.Ops)
	key := makeConversationCacheKey(snapshot.State.ActiveSessionID, 0, snapshot.State.Sessions[0].Timeline[0])
	view.conversationExpanded[key] = true
	view.conversationPage[key] = 12
	view.Layout(gtx, snapshot)
	router.Frame(gtx.Ops)

	b.ReportAllocs()
	b.ResetTimer()
	for index := range b.N {
		if index%2 == 0 {
			snapshot.State.Sessions[0].Timeline[0].Text = textB
		} else {
			snapshot.State.Sessions[0].Timeline[0].Text = textA
		}
		snapshot.Revision++
		operations.Reset()
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
}

func benchmarkStreamingTextVariants(text string) []string {
	prefix := text[:len(text)-1]
	variants := make([]string, 26)
	for index := range variants {
		variants[index] = prefix + string(rune('a'+index))
	}
	return variants
}

func BenchmarkShellLayoutLargeHistoryRichResponses(b *testing.B) {
	view := New(NewTheme("light"), Bindings{})
	snapshot := benchmarkShellSnapshot()
	const count = 8192
	prose := strings.Repeat("streamed markdown **content** with a [link](https://example.com) and `inline code`.\n\n", 16)
	timeline := make([]desktopstate.TimelineItem, count)
	for index := range timeline {
		kind := desktopstate.TimelineAssistant
		text := prose
		if index%2 == 0 {
			kind = desktopstate.TimelineUser
			text = "A retained user message in a large session."
		}
		timeline[index] = desktopstate.TimelineItem{
			Kind: kind,
			ID:   "message-" + strconv.Itoa(index),
			Text: text,
		}
	}
	snapshot.State.Sessions[0].Timeline = timeline
	var operations op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &operations,
		Constraints: layout.Exact(image.Pt(1180, 760)),
		Metric:      unit.Metric{},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	view.Layout(gtx, snapshot)
	router.Frame(gtx.Ops)

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		operations.Reset()
		view.Layout(gtx, snapshot)
		router.Frame(gtx.Ops)
	}
}

func BenchmarkLayoutLabelLongText(b *testing.B) {
	view := New(NewTheme("light"), Bindings{})
	text := strings.Repeat("streamed markdown **content** ", 160)
	var operations op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &operations,
		Constraints: layout.Exact(image.Pt(840, 600)),
		Metric:      unit.Metric{},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	view.layoutLabel(gtx, text, textBodyMedium, font.Normal, view.theme.Colors.OnSurface, 0)
	router.Frame(gtx.Ops)

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		operations.Reset()
		view.layoutLabel(gtx, text, textBodyMedium, font.Normal, view.theme.Colors.OnSurface, 0)
		router.Frame(gtx.Ops)
	}
}

// benchmarkToolTimeline builds a conversation timeline dominated by expanded
// tool items, the scroll-jank worst case: half the items are diffs (which
// previously defaulted expanded) and half carry large plain tool output.
func benchmarkToolTimeline(count int) []desktopstate.TimelineItem {
	timeline := make([]desktopstate.TimelineItem, count)
	for index := range timeline {
		if index%2 == 0 {
			lines := make([]string, 0, 200)
			for line := 0; line < 200; line++ {
				marker := "+"
				if line%2 == 0 {
					marker = "-"
				}
				lines = append(lines, marker+" changed line of the patch body "+strconv.Itoa(line))
			}
			timeline[index] = desktopstate.TimelineItem{
				Kind:   desktopstate.TimelineTool,
				ID:     "tool-diff-" + strconv.Itoa(index),
				Title:  "edit",
				Status: "completed",
				Text:   "diff --git a/file.go b/file.go\n@@ -1,2 +1,2 @@\n" + strings.Join(lines, "\n"),
			}
			continue
		}
		timeline[index] = desktopstate.TimelineItem{
			Kind:   desktopstate.TimelineTool,
			ID:     "tool-out-" + strconv.Itoa(index),
			Title:  "bash",
			Status: "completed",
			Text:   strings.Repeat("tool output line with some diagnostic detail\n", 2000),
		}
	}
	return timeline
}

// benchmarkConversationFrame lays out the conversation list once against a
// fixed frame context, mirroring how production draws a single frame.
func benchmarkConversationFrame(b *testing.B, timeline []desktopstate.TimelineItem) {
	view := New(NewTheme("light"), Bindings{})
	snapshot := benchmarkShellSnapshot()
	snapshot.State.Sessions[0].Timeline = timeline
	var operations op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &operations,
		Constraints: layout.Exact(image.Pt(1180, 760)),
		Metric:      unit.Metric{},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	session := snapshot.State.Sessions[0]
	view.layoutConversation(gtx, session, controller.HistoryStateLoaded)
	router.Frame(gtx.Ops)

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		operations.Reset()
		view.layoutConversation(gtx, session, controller.HistoryStateLoaded)
		router.Frame(gtx.Ops)
	}
}

func BenchmarkConversationFrameToolHeavy(b *testing.B) {
	benchmarkConversationFrame(b, benchmarkToolTimeline(64))
}

// BenchmarkConversationFrameMixedProse renders a transcript shaped like a real
// working session: prose answers with code cards, one oversized paged answer,
// and interleaved user messages.
func BenchmarkConversationFrameMixedProse(b *testing.B) {
	prose := "## Plan\n\nRun the checks first.\n\n```go\nfunc main() {\n\tfmt.Println(\"hello world\")\n}\n```\n\nDone. See the numbers above and the referenced file list."
	timeline := make([]desktopstate.TimelineItem, 48)
	for index := range timeline {
		switch index % 4 {
		case 0:
			timeline[index] = desktopstate.TimelineItem{
				Kind: desktopstate.TimelineUser,
				ID:   "message-" + strconv.Itoa(index),
				Text: "Please continue with step " + strconv.Itoa(index) + " and verify the result.",
			}
		case 1:
			timeline[index] = desktopstate.TimelineItem{
				Kind:      desktopstate.TimelineAssistant,
				ID:        "message-" + strconv.Itoa(index),
				Text:      prose,
				Streaming: false,
			}
		case 2:
			timeline[index] = desktopstate.TimelineItem{
				Kind:      desktopstate.TimelineAssistant,
				ID:        "message-" + strconv.Itoa(index),
				Text:      strings.Repeat("long analysis paragraph with markdown **emphasis** and `inline code`.\n\n", 1500),
				Streaming: false,
			}
		default:
			timeline[index] = desktopstate.TimelineItem{
				Kind:   desktopstate.TimelineTool,
				ID:     "tool-" + strconv.Itoa(index),
				Title:  "bash",
				Status: "completed",
				Text:   "exit 0\n" + strings.Repeat("output line\n", 60),
			}
		}
	}
	benchmarkConversationFrame(b, timeline)
}

func BenchmarkConversationFrameToolHeavyScaling(b *testing.B) {
	for _, items := range []int{16, 64, 256} {
		b.Run("items-"+strconv.Itoa(items), func(b *testing.B) {
			benchmarkConversationFrame(b, benchmarkToolTimeline(items))
		})
	}
}

func BenchmarkInspectorMemoryTabScaling(b *testing.B) {
	for _, count := range []int{16, 128, 512} {
		b.Run("entries-"+strconv.Itoa(count), func(b *testing.B) {
			view := New(NewTheme("dark"), Bindings{})
			view.inspectorComponent.SetActiveTab(1)

			workspace := make([]desktopstate.MemoryEntryState, count)
			global := make([]desktopstate.MemoryEntryState, count/4)
			for i := range workspace {
				workspace[i] = desktopstate.MemoryEntryState{
					ID:         "ws-" + strconv.Itoa(i),
					Kind:       "repo_fact",
					Key:        "Repository fact " + strconv.Itoa(i),
					Value:      "Protonman desktop drives the CLI runtime through ACP over stdio and caches layout state.",
					Confidence: 0.92,
					UsageCount: uint64(i + 1),
				}
			}
			for i := range global {
				global[i] = desktopstate.MemoryEntryState{
					ID:         "gl-" + strconv.Itoa(i),
					Kind:       "preference",
					Key:        "User preference " + strconv.Itoa(i),
					Value:      "Keep responses concise and verify with focused tests.",
					Confidence: 1.0,
					UsageCount: uint64(i + 1),
				}
			}
			session := desktopstate.SessionState{
				ID:     "session-bench",
				Status: desktopstate.TaskIdle,
				Context: desktopstate.SessionContextState{
					Memory: desktopstate.MemoryState{
						Revision:  1,
						Workspace: workspace,
						Global:    global,
					},
				},
			}
			snapshot := controller.Snapshot{Connection: controller.ConnectionConnected}

			var ops op.Ops
			var router input.Router
			gtx := layout.Context{
				Ops:         &ops,
				Constraints: layout.Exact(image.Pt(336, 640)),
				Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
				Now:         time.Unix(1, 0),
				Source:      router.Source(),
			}
			view.layoutInspector(gtx, session, snapshot, false)

			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				ops.Reset()
				gtx.Ops = &ops
				view.layoutInspector(gtx, session, snapshot, false)
			}
		})
	}
}

func BenchmarkInspectorSkillsTabScaling(b *testing.B) {
	for _, count := range []int{16, 128, 512} {
		b.Run("skills-"+strconv.Itoa(count), func(b *testing.B) {
			view := New(NewTheme("dark"), Bindings{})
			view.inspectorComponent.SetActiveTab(2)

			skills := make([]desktopstate.SkillState, count)
			for i := range skills {
				skills[i] = desktopstate.SkillState{
					Name:        "skill-" + strconv.Itoa(i),
					Scope:       "project",
					Description: "Reusable skill workflow for repository verification and automation.",
					Active:      i%2 == 0,
					Resources:   []string{"SKILL.md", "scripts/run.sh"},
				}
			}
			session := desktopstate.SessionState{
				ID:             "session-skills-bench",
				Status:         desktopstate.TaskIdle,
				Skills:         skills,
				SkillsRevision: 1,
			}
			snapshot := controller.Snapshot{Connection: controller.ConnectionConnected}

			var ops op.Ops
			var router input.Router
			gtx := layout.Context{
				Ops:         &ops,
				Constraints: layout.Exact(image.Pt(336, 640)),
				Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
				Now:         time.Unix(1, 0),
				Source:      router.Source(),
			}
			view.layoutInspector(gtx, session, snapshot, false)

			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				ops.Reset()
				gtx.Ops = &ops
				view.layoutInspector(gtx, session, snapshot, false)
			}
		})
	}
}

func benchmarkShellSnapshot() controller.Snapshot {
	sessions := make([]desktopstate.SessionState, 32)
	for index := range sessions {
		sessions[index] = desktopstate.SessionState{
			ID:        "session-" + string(rune('a'+index)),
			AgentID:   controller.ProtonmanAgentID,
			ProjectID: "project",
			Status:    desktopstate.TaskRunning,
			Timeline:  make([]desktopstate.TimelineItem, 64),
		}
	}
	return controller.Snapshot{
		State: desktopstate.State{
			ActiveSessionID: sessions[0].ID,
			ActiveProjectID: "project",
			Projects:        []desktopstate.ProjectState{{ID: "project", Name: "project"}},
			Sessions:        sessions,
		},
		Connection: controller.ConnectionConnected,
		Status:     "Connected",
		Revision:   1,
	}
}
