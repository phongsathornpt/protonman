package runtime

import (
	"fmt"
	"image/color"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/paneutil"
	agentpane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/agent"
	panecommon "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/common"
	permissionpane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/permission"
	questionpane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/question"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/config"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/model"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/session"
	featureagent "github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
	tododomain "github.com/phongsathornpt/protonman/apps/cli/internal/feature/todo"
)

var tuiWidthMethods = []struct {
	name   string
	method ansi.Method
}{
	{"wcwidth", ansi.WcWidth},
	{"grapheme", ansi.GraphemeWidth},
}

func useRuntimeWidthMethod(t *testing.T, method ansi.Method) {
	t.Helper()
	previous := textview.ActiveWidthMethod()
	textview.SetWidthMethod(method)
	t.Cleanup(func() { textview.SetWidthMethod(previous) })
}

func assertLinesWithinWidth(t *testing.T, label string, rendered string, width int) {
	t.Helper()
	for index, line := range strings.Split(rendered, "\n") {
		if got := textview.Width(line); got > width {
			t.Fatalf("%s row %d width=%d exceeds %d: %q", label, index, got, width, ansi.Strip(line))
		}
	}
}

const widthSample = "น้ำใจ 👨‍💻 你好 " + thaiPromptSample

func TestModalAndSettingsCardsRespectActiveWidth(t *testing.T) {
	rows := []string{
		tuistyle.SelectionStyle.Render(widthSample),
		strings.Repeat(widthSample+" ", 6),
		ansi.Strip(strings.Repeat("plain 你好 ", 10)),
	}
	sizes := []struct {
		name          string
		width, height int
	}{
		{"normal", 80, 24},
		{"compact", 32, 18},
		{"tiny", 20, 12},
	}
	for _, method := range tuiWidthMethods {
		t.Run(method.name, func(t *testing.T) {
			useRuntimeWidthMethod(t, method.method)
			for _, size := range sizes {
				t.Run(size.name, func(t *testing.T) {
					ctx := paneRenderContext{width: size.width, height: size.height}
					assertLinesWithinWidth(t, "modal", renderModalRows(ctx, color.RGBA{}, rows), size.width)
					assertLinesWithinWidth(t, "settings card", paneutil.RenderSettingsCard(ctx.width, ctx.height, color.RGBA{}, rows), size.width)
					assertLinesWithinWidth(t, "wide settings card", renderWideSettingsCard(ctx, color.RGBA{}, rows), size.width)
				})
			}
		})
	}
}

func TestTranscriptOverlayRespectsActiveWidth(t *testing.T) {
	for _, method := range tuiWidthMethods {
		t.Run(method.name, func(t *testing.T) {
			useRuntimeWidthMethod(t, method.method)
			for _, width := range []int{40, 80} {
				m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
				m.resize(width, 24)
				m.appendUser(widthSample)
				m.appendAssistant(widthSample)
				m.panes.showTranscript = true
				m.refreshTranscriptViewport(true)

				overlay := m.transcriptOverlayView()
				assertLinesWithinWidth(t, "transcript overlay", overlay, width)
				view := m.View().Content
				assertLinesWithinWidth(t, "overlay view", view, width)
				if got := strings.Count(view, "\n"); got > 24 {
					t.Fatalf("overlay view height=%d exceeds 24", got)
				}
			}
		})
	}
}

func TestPanePresentationsRespectActiveWidth(t *testing.T) {
	for _, method := range tuiWidthMethods {
		t.Run(method.name, func(t *testing.T) {
			useRuntimeWidthMethod(t, method.method)
			for _, size := range [][3]int{{80, 24, 80}, {32, 18, 32}, {20, 12, 20}} {
				snapshotWidth, height, outerWidth := size[0], size[1], size[2]

				t.Run("question", func(t *testing.T) {
					result := questionpane.QuestionView(questionpane.QuestionSnapshot{
						Width:          snapshotWidth,
						Height:         height,
						Question:       widthSample,
						Options:        []string{widthSample, "👨‍💻 " + strings.Repeat("น้ำใจ ", 12)},
						Multiple:       true,
						WriteInMode:    true,
						WriteInText:    widthSample,
						Index:          1,
						QuestionIndex:  1,
						TotalQuestions: 3,
					})
					for index, row := range result.Rows {
						if got := textview.Width(row); got > outerWidth {
							t.Fatalf("question row %d width=%d exceeds %d: %q", index, got, outerWidth, ansi.Strip(row))
						}
					}
				})

				t.Run("permission", func(t *testing.T) {
					snapshot := permissionpane.PermissionSnapshot{
						Width:        snapshotWidth,
						Height:       height,
						Title:        "Permission required — " + widthSample,
						Tone:         panecommon.ToneError,
						ToolName:     "edit " + widthSample,
						ToolKind:     "write",
						Detail:       "internal/" + widthSample,
						DetailExtras: []string{"Action: " + widthSample},
						DiffPreview:  []string{"@@ -1 +1 @@", "-" + widthSample, "+" + widthSample},
						Options:      []string{"Allow " + widthSample, "Deny " + widthSample},
						Index:        0,
						ShortcutHint: "y once · s session",
					}
					result := permissionpane.PermissionView(snapshot)
					for index, row := range result.Rows {
						assertLinesWithinWidth(t, fmt.Sprintf("permission row %d", index), row, outerWidth)
					}
					snapshot.Parked = true
					parked := permissionpane.PermissionView(snapshot)
					if got := textview.Width(parked.Inline); got > outerWidth-2 {
						t.Fatalf("parked permission width=%d exceeds %d: %q", got, outerWidth-2, ansi.Strip(parked.Inline))
					}
				})

				t.Run("agents", func(t *testing.T) {
					now := time.Now()
					rows := agentpane.AgentRows(agentpane.AgentsSnapshot{
						Width:            snapshotWidth,
						Height:           height,
						SubagentsEnabled: true,
						Now:              now,
						Retained: []featureagent.AgentStatus{{
							ID:        "น้ำใจ-" + strings.Repeat("long", 20),
							Profile:   featureagent.ProfileStrength,
							Task:      widthSample,
							DependsOn: []string{"น้ำใจ-1", "กำลัง-2"},
							Provider:  "ผู้ให้บริการ",
							Model:     "โมเดล-" + strings.Repeat("น้ำใจ", 12),
							Reason:    widthSample,
							State:     featureagent.StateFailed,
							StartedAt: now.Add(-time.Second),
						}},
						Activity: map[string]string{"น้ำใจ-" + strings.Repeat("long", 20): widthSample},
					})
					for index, row := range rows {
						if got := textview.Width(row); got > outerWidth {
							t.Fatalf("agent row %d width=%d exceeds %d: %q", index, got, outerWidth, ansi.Strip(row))
						}
					}
				})
			}
		})
	}
}

func TestListPanesAndModelRowsRespectActiveWidth(t *testing.T) {
	for _, method := range tuiWidthMethods {
		t.Run(method.name, func(t *testing.T) {
			useRuntimeWidthMethod(t, method.method)
			for _, size := range [][2]int{{80, 24}, {32, 18}, {20, 12}} {
				width, height := size[0], size[1]

				t.Run("skills", func(t *testing.T) {
					ctx := paneRenderContext{
						width:  width,
						height: height,
						skillItems: []skillListItem{
							{name: "น้ำใจ-" + strings.Repeat("long-", 12), description: widthSample, active: true},
							{name: "👨‍💻-กำลัง-" + strings.Repeat("long-", 12), description: widthSample},
						},
					}
					view := &skillsPaneView{}
					view.resize(ctx)
					assertLinesWithinWidth(t, "skills pane", view.Render(ctx), width)
				})

				t.Run("todos", func(t *testing.T) {
					ctx := paneRenderContext{
						width:  width,
						height: height,
						todos: []tododomain.Item{
							{ID: "น้ำใจ-" + strings.Repeat("task", 12), Text: widthSample, Status: tododomain.StatusInProgress},
							{ID: "👨‍💻-" + strings.Repeat("task", 12), Text: strings.Repeat(widthSample, 2), Status: tododomain.StatusPending},
						},
					}
					view := &todoPaneView{icons: tuistyle.UnicodeIcons}
					view.resize(ctx)
					assertLinesWithinWidth(t, "todo pane", view.Render(ctx), width)
				})

				t.Run("providers", func(t *testing.T) {
					m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
					thaiProvider := "น้ำใจ-provider"
					m.providers = map[string]config.ProviderConfig{
						thaiProvider: {Name: "น้ำใจผู้ให้บริการ " + widthSample, Type: "openai", BaseURL: "https://example.com/" + strings.Repeat("น้ำใจ", 10)},
					}
					m.activeProvider = thaiProvider
					m.activeModel = "น้ำใจ-model"
					m.resize(width, height)
					m.executeCommand("/provider")
					view, ok := m.panes.bottom.find(providerSelectViewID).(*providerSelectPaneView)
					if !ok || view == nil {
						t.Fatal("provider select pane did not open")
					}
					assertLinesWithinWidth(t, "provider pane", view.Render(newPaneRenderContext(m)), width)
				})

				t.Run("sessions", func(t *testing.T) {
					now := time.Now()
					repo := &sessionResumeTestRepo{summaries: []session.Summary{{
						ID:            "session-thai",
						Title:         widthSample,
						WorkspaceName: "น้ำใจ workspace",
						UpdatedAt:     now,
						AgentProfile:  "universal",
						Preview:       strings.Repeat(widthSample, 2),
					}}}
					m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
					m.sessions = app.NewSessions(repo)
					m.sessionID = "session-thai"
					m.resize(width, height)
					m.executeCommand("/resume")
					view, ok := m.panes.bottom.find(sessionResumeViewID).(*sessionResumePaneView)
					if !ok || view == nil {
						t.Fatal("session resume pane did not open")
					}
					assertLinesWithinWidth(t, "session pane", view.Render(newPaneRenderContext(m)), width)
				})

				t.Run("model rows", func(t *testing.T) {
					for _, rowWidth := range []int{18, 38, 76} {
						entry := modelListItem{
							model:        model.RemoteModel{ID: "น้ำใจ-free-model", Name: widthSample + " 👨‍💻 你好 " + strings.Repeat("น้ำใจ", 10)},
							providerName: "น้ำใจ-provider",
							current:      true,
						}
						for _, selected := range []bool{false, true} {
							row := renderModelRow(entry, selected, rowWidth)
							if got := textview.Width(row); got > rowWidth {
								t.Fatalf("model row selected=%v width=%d exceeds %d: %q", selected, got, rowWidth, ansi.Strip(row))
							}
						}
					}
				})
			}
		})
	}
}

func TestShortcutHintClampsThaiHelpToContentWidth(t *testing.T) {
	for _, method := range tuiWidthMethods {
		t.Run(method.name, func(t *testing.T) {
			useRuntimeWidthMethod(t, method.method)
			m := newTestBubbleModel(t, permission.ModeAsk, emptyTodoItems())
			m.resize(20, 24)
			m.keys.Submit = key.NewBinding(key.WithKeys("enter"), key.WithHelp(thaiPromptSample, thaiPromptSample))
			contentWidth := m.layoutProfile().ContentWidth(m.layout.width)
			hint := m.shortcutHint()
			if got := textview.Width(hint); got > contentWidth {
				t.Fatalf("shortcut hint width=%d exceeds content width=%d: %q", got, contentWidth, ansi.Strip(hint))
			}
		})
	}
}

// Ensure the runtime test suite keeps consuming tea messages without a
// compile-time dependency regression when width tests are moved.
var _ tea.Msg = tea.ModeReportMsg{}
