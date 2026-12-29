package runtime

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
	adapteroutmodel "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/model"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	applicationturn "github.com/phongsathornpt/protonman/apps/cli/internal/engine/turn"
)

var tuiBenchmarkViewSink string

func BenchmarkHistoryStateRenderLines50Cells(b *testing.B) {
	state := NewHistoryState(1000)
	for i := 0; i < 25; i++ {
		state.Append(&UserCell{Text: fmt.Sprintf("User query number %d asking for assistance", i)})
		state.Append(&AssistantCell{Text: fmt.Sprintf("Assistant response number %d providing a detailed multi-line\nexplanation of the code.\nDone.", i)})
	}

	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		lines := state.RenderLines()
		if len(lines) == 0 {
			b.Fatal("expected rendered lines")
		}
	}
}

func BenchmarkSanitizeBubbleText(b *testing.B) {
	input := "\x1b[31mRed text\x1b[0m with \t tabs \r\n and \x07 bells"
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		_ = textview.Sanitize(input)
	}
}

func BenchmarkHistoryStateRenderLinesActiveMarkdown20KB(b *testing.B) {
	state := NewHistoryState(50000)
	for i := 0; i < 100; i++ {
		state.Append(&AssistantCell{Text: fmt.Sprintf("Committed response %d with **bold** and `code`.", i)})
	}
	state.AppendAssistantDelta(strings.Repeat("A paragraph with **bold text**, `inline code`, and [a link](https://example.com).\n", 250))
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		_ = state.RenderLines()
	}
}

func BenchmarkHistoryStateRenderLinesAt100Cells(b *testing.B) {
	state := NewHistoryState(50000)
	for i := 0; i < 50; i++ {
		state.Append(&UserCell{Text: fmt.Sprintf("Question %d", i)})
		state.Append(&AssistantCell{Text: fmt.Sprintf("## Answer %d\n\n- item one\n- item two with `code`", i)})
	}
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		_ = state.RenderLinesAt(68)
	}
}

func BenchmarkRefreshViewport100Cells(b *testing.B) {
	m := newBubbleModel(context.Background(), nil, nil, nil, nil, newPermissionBridge(), "/tmp/proton")
	m.resize(80, 24)
	for i := 0; i < 50; i++ {
		m.historyState.Append(&UserCell{Text: fmt.Sprintf("Question %d", i)})
		m.historyState.Append(&AssistantCell{Text: fmt.Sprintf("Answer %d with **markdown** and `code`.", i)})
	}
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		m.refreshViewport()
	}
}

func BenchmarkAssistantStreamingMarkdown20KB(b *testing.B) {
	chunk := "A paragraph with **bold text**, `inline code`, and [a link](https://example.com).\n"
	b.ReportAllocs()
	for b.Loop() {
		state := NewHistoryState(50000)
		for j := 0; j < 250; j++ {
			state.AppendAssistantDelta(chunk)
			_ = state.RenderLines()
		}
	}
}

func BenchmarkHistoryStateRaw100Cells(b *testing.B) {
	state := NewHistoryState(50000)
	for i := 0; i < 100; i++ {
		state.Append(&AssistantCell{Text: fmt.Sprintf("raw transcript line %d", i)})
	}
	_ = state.Raw()
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		_ = state.Raw()
	}
}

func BenchmarkHistoryStateRenderContentActiveMarkdown20KB(b *testing.B) {
	state := NewHistoryState(50000)
	for i := 0; i < 100; i++ {
		state.Append(&AssistantCell{Text: fmt.Sprintf("Committed response %d with **bold** and `code`.", i)})
	}
	state.AppendAssistantDelta(strings.Repeat("A paragraph with **bold text**, `inline code`, and [a link](https://example.com).\n", 250))
	_ = state.RenderContent()
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		_ = state.RenderContent()
	}
}

func BenchmarkHistoryStateRenderJoinedActiveMarkdown20KB(b *testing.B) {
	state := NewHistoryState(50000)
	for i := 0; i < 100; i++ {
		state.Append(&AssistantCell{Text: fmt.Sprintf("Committed response %d with **bold** and `code`.", i)})
	}
	state.AppendAssistantDelta(strings.Repeat("A paragraph with **bold text**, `inline code`, and [a link](https://example.com).\n", 250))
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		_ = strings.Join(state.RenderLines(), "\n")
	}
}

func BenchmarkRefreshViewportStreamingLongHistory(b *testing.B) {
	m := newBubbleModel(context.Background(), nil, nil, nil, nil, newPermissionBridge(), "/tmp/proton")
	m.resize(100, 30)
	m.busy = true
	m.conversationViewport.setFollowing(true)
	for i := 0; i < 500; i++ {
		m.historyState.Append(&UserCell{Text: fmt.Sprintf("Question %d with enough text to represent a realistic long session", i)})
		m.historyState.Append(&AssistantCell{Text: fmt.Sprintf("Answer %d with **markdown**, `code`, and a second line.\nMore detail here.", i)})
	}
	m.historyState.AppendAssistantDelta(strings.Repeat("streaming **tail** with `code` and details\n", 250))
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		m.refreshViewport()
	}
}

func BenchmarkRefreshVisibleTranscriptStreamingLongHistory(b *testing.B) {
	m := newBubbleModel(context.Background(), nil, nil, nil, nil, newPermissionBridge(), "/tmp/proton")
	m.busy = true
	m.panes.showTranscript = true
	m.resize(100, 30)
	for i := 0; i < 250; i++ {
		m.historyState.Append(&UserCell{Text: fmt.Sprintf("Question %d with enough text to represent a realistic long session", i)})
		m.historyState.Append(&AssistantCell{Text: fmt.Sprintf("Answer %d with **markdown**, `code`, and a second line.\nMore detail here.", i)})
	}
	m.historyState.AppendAssistantDelta(strings.Repeat("streaming **tail** with `code` and details\n", 250))
	m.refreshTranscriptViewport(true)
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		m.refreshTranscriptViewport(true)
	}
}

func BenchmarkAssistantStreamingTailContent20KB(b *testing.B) {
	chunk := "A paragraph with **bold text**, `inline code`, and [a link](https://example.com).\n"
	b.ReportAllocs()
	for b.Loop() {
		state := NewHistoryState(50000)
		state.SetWidth(100)
		for j := 0; j < 250; j++ {
			state.AppendAssistantDelta(chunk)
			_, _ = state.RenderTailContent(24)
		}
	}
}

func BenchmarkApplyTurnTextDeltaLongHistory(b *testing.B) {
	m := newBubbleModel(context.Background(), nil, nil, nil, nil, newPermissionBridge(), "/tmp/proton")
	for i := 0; i < 500; i++ {
		m.historyState.Append(&UserCell{Text: fmt.Sprintf("question %d", i)})
		m.historyState.Append(&AssistantCell{Text: fmt.Sprintf("answer %d", i)})
	}
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		m.applyTurnEvent(applicationturn.Event{Kind: applicationturn.EventTextDelta, Text: "x"})
	}
}

func BenchmarkRefreshViewportScrolledLongHistory(b *testing.B) {
	m := newBubbleModel(context.Background(), nil, nil, nil, nil, newPermissionBridge(), "/tmp/proton")
	m.resize(100, 30)
	for i := 0; i < 500; i++ {
		m.historyState.Append(&UserCell{Text: fmt.Sprintf("Question %d with enough text for scrolling", i)})
		m.historyState.Append(&AssistantCell{Text: fmt.Sprintf("Answer %d with **markdown** and `code`.\nMore detail.", i)})
	}
	m.refreshViewport()
	m.conversationViewport.setFollowing(false)
	m.viewport.SetYOffset(max(0, m.viewport.TotalLineCount()/2))
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		m.refreshViewport()
	}
}

func BenchmarkViewBusyLongHistory(b *testing.B) {
	m := newBubbleModel(context.Background(), nil, nil, nil, nil, newPermissionBridge(), "/tmp/proton")
	m.resize(100, 30)
	m.busy = true
	m.conversationViewport.setFollowing(true)
	for i := 0; i < 500; i++ {
		m.historyState.Append(&AssistantCell{Text: fmt.Sprintf("Answer %d with **markdown** and `code`.", i)})
	}
	m.refreshViewport()
	m.primeViewCaches()
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		// Alternate the visible scroll offset so the compiler cannot collapse
		// repeated reads of an unchanged memoized frame.
		m.viewport.SetYOffset(i % 2)
		m.primeViewCaches()
		tuiBenchmarkViewSink = m.View().Content
	}
}

func BenchmarkAnimationTickViewLongHistory(b *testing.B) {
	m := newBubbleModel(context.Background(), nil, nil, nil, nil, newPermissionBridge(), "/tmp/proton")
	m.resize(100, 30)
	m.busy = true
	m.conversationViewport.setFollowing(true)
	for i := 0; i < 500; i++ {
		m.historyState.Append(&AssistantCell{Text: fmt.Sprintf("Answer %d with **markdown** and `code`.", i)})
	}
	m.refreshViewport()
	m.primeViewCaches()
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		m.refreshStatusFrame()
		// Update primes the memoized viewport and live frame before Bubble Tea
		// asks for View. Include that production boundary in this benchmark.
		m.primeViewCaches()
		tuiBenchmarkViewSink = m.View().Content
	}
}

func BenchmarkRelayoutLongPrompt(b *testing.B) {
	m := newBubbleModel(context.Background(), nil, nil, nil, nil, newPermissionBridge(), "/tmp/proton")
	m.resize(80, 24)
	m.panes.bottom.prompt().SetValue(strings.Repeat("long prompt with unicode ภาษาไทย 東京 and enough text to wrap ", 12))
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		m.requestRelayout()
		m.reconcileLayout()
	}
}

func BenchmarkKeystrokeLongHistory(b *testing.B) {
	m := newBubbleModel(context.Background(), nil, nil, nil, nil, newPermissionBridge(), "/tmp/proton")
	m.resize(100, 30)
	for i := 0; i < 500; i++ {
		m.historyState.Append(&UserCell{Text: fmt.Sprintf("Question %d", i)})
		m.historyState.Append(&AssistantCell{Text: fmt.Sprintf("Answer %d with **markdown** and `code`.", i)})
	}
	m.refreshViewport()
	msgChar := tea.KeyPressMsg{Code: 'a', Text: "a"}
	msgBack := tea.KeyPressMsg{Code: tea.KeyBackspace}
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		_, _ = m.Update(msgChar)
		_, _ = m.Update(msgBack)
	}
}

func BenchmarkFinalizeRetryingTools100Cells(b *testing.B) {
	state := NewHistoryState(50000)
	for i := 0; i < 50; i++ {
		state.Append(&UserCell{Text: fmt.Sprintf("question %d", i)})
		state.Append(&AssistantCell{Text: fmt.Sprintf("answer %d with **markdown** and `code`", i)})
	}
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		state.FinalizeRetryingTools()
	}
}

func BenchmarkHistoryStateAppendRenderIncremental(b *testing.B) {
	state := NewHistoryState(50000)
	for i := 0; i < 200; i++ {
		state.Append(&AssistantCell{Text: fmt.Sprintf("committed answer %d with **markdown** and `code`", i)})
	}
	_ = state.RenderContentLines()
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		state.Append(&AssistantCell{Text: fmt.Sprintf("next answer %d with **markdown**", i)})
		_ = state.RenderContentLines()
	}
}

func BenchmarkHistoryStateAppendAtCap(b *testing.B) {
	state := NewHistoryState(1000)
	for i := 0; i < 900; i++ {
		state.Append(&AssistantCell{Text: fmt.Sprintf("answer %d with **markdown** and `code`", i)})
	}
	_ = state.RenderContent()
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		state.Append(&AssistantCell{Text: fmt.Sprintf("answer overflow %d", i)})
	}
}

func BenchmarkReasoningStreamingTail(b *testing.B) {
	chunk := "a reasoning line with several words to wrap\n"
	b.ReportAllocs()
	for b.Loop() {
		state := NewHistoryState(50000)
		state.SetWidth(100)
		for j := 0; j < 250; j++ {
			reasoning := state.ActiveReasoning()
			if reasoning == nil {
				reasoning = state.StartReasoning("*", tuistyle.IconSet{})
			}
			reasoning.AppendContent(chunk)
			state.TouchActive()
			_, _ = state.RenderTailContent(24)
		}
	}
}

func benchModelSetupModels(count int) []adapteroutmodel.RemoteModel {
	models := make([]adapteroutmodel.RemoteModel, count)
	for i := range models {
		models[i] = adapteroutmodel.RemoteModel{
			ID:            fmt.Sprintf("vendor-model-%03d-free", i),
			Name:          fmt.Sprintf("Vendor Model %03d", i),
			Provider:      "vendor",
			Features:      []string{"tools", "vision"},
			ContextWindow: 200000,
		}
	}
	return models
}

func benchModelSetupView(b *testing.B) (*bubbleModel, *modelSetupPaneView) {
	b.Helper()
	m := newBubbleModel(context.Background(), nil, nil, nil, nil, newPermissionBridge(), "/tmp/proton")
	m.resize(100, 30)
	m.activeProvider = "protonman"
	m.activeModel = "vendor-model-000-free"
	m.modelCatalogs.Set("protonman", benchModelSetupModels(129))
	view := newModelSetupPaneView(m)
	m.panes.bottom.push(view)
	return m, view
}

func BenchmarkModelSetupBuild129Items(b *testing.B) {
	m, _ := benchModelSetupView(b)
	providerName := m.activeProvider
	models := m.modelCatalogs.Models(providerName)
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		_ = buildModelListItems(models, providerName, m.activeProvider, m.activeModel)
	}
}

func BenchmarkModelSetupFilterValue129Items(b *testing.B) {
	_, view := benchModelSetupView(b)
	items := view.picker.Items()
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		for _, item := range items {
			_ = item.FilterValue()
		}
	}
}

func BenchmarkPaneRenderModelSetup129(b *testing.B) {
	m, view := benchModelSetupView(b)
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		_ = view.Render(m.paneRenderContextForRender(view))
	}
}

func BenchmarkPaneKeyModelSetupOpen129(b *testing.B) {
	m, view := benchModelSetupView(b)
	msg := tea.KeyPressMsg{Code: tea.KeyDown}
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		_ = view.HandlePaneKey(m.paneRenderContextForHandler(view), msg)
	}
}

func BenchmarkPaneRenderContextWithPanes(b *testing.B) {
	m := newBubbleModel(context.Background(), nil, nil, nil, nil, newPermissionBridge(), "/tmp/proton")
	m.resize(100, 30)
	m.panes.bottom.push(&skillsPaneView{})
	m.panes.bottom.push(&todoPaneView{})
	tmp := &agentsPaneView{}
	m.panes.bottom.push(tmp)
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		_ = newPaneRenderContext(m)
	}
}

func BenchmarkRunningTools100Cells(b *testing.B) {
	state := NewHistoryState(50000)
	for i := 0; i < 100; i++ {
		state.Append(&ToolCell{CallID: fmt.Sprintf("call-%d", i), Name: "read", Target: fmt.Sprintf("file-%d.go", i), ToolKind: tool.KindRead, Summary: "ok"})
	}
	b.ResetTimer()
	b.ReportAllocs()
	for b.Loop() {
		_ = state.RunningTools()
	}
}
