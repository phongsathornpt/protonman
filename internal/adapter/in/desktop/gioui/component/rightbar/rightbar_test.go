//go:build desktop || desktop_gio

package rightbar

import (
	"image"
	"image/color"
	"strconv"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/app"
)

func testChrome() Chrome {
	theme := uikit.NewTheme("mocha")
	return Chrome{
		Colors:   theme.Colors,
		Material: theme.Material,
		MonoFont: theme.MonoFont,
		Label: func(gtx layout.Context, _ string, size unit.Sp, _ font.Weight, _ color.NRGBA, maxLines int) layout.Dimensions {
			lines := max(1, maxLines)
			h := gtx.Dp(unit.Dp(float32(size)*1.35)) * lines
			w := min(gtx.Constraints.Max.X, gtx.Dp(80))
			return layout.Dimensions{Size: image.Pt(max(1, w), max(1, h))}
		},
		ActionIcon: func(gtx layout.Context, _ uikit.Icon, size unit.Dp, _ color.NRGBA) layout.Dimensions {
			px := gtx.Dp(size)
			return layout.Dimensions{Size: image.Pt(px, px)}
		},
		RoundedSurface: func(gtx layout.Context, _ unit.Dp, _ color.NRGBA, content layout.Widget) layout.Dimensions {
			return content(gtx)
		},
		BorderSurface: func(gtx layout.Context, _ unit.Dp, _, _ color.NRGBA, _ int, content layout.Widget) layout.Dimensions {
			return content(gtx)
		},
		Divider: func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, 1)}
		},
		Inset: func(gtx layout.Context, inset layout.Inset, content layout.Widget) layout.Dimensions {
			return inset.Layout(gtx, content)
		},
		Button: func(gtx layout.Context, button *widget.Clickable, label string, enabled bool, action func()) layout.Dimensions {
			if enabled && button.Clicked(gtx) && action != nil {
				action()
			}
			return layout.Dimensions{Size: image.Pt(60, 30)}
		},
		PrimaryButton: func(gtx layout.Context, button *widget.Clickable, label string, enabled bool, action func()) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(60, 30)}
		},
		DangerButton: func(gtx layout.Context, button *widget.Clickable, label string, enabled bool, action func()) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(60, 30)}
		},
	}
}

func testGTX(width, height int) (layout.Context, *op.Ops, *input.Router) {
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(width, height)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	return gtx, &ops, &router
}

func testSnapshot() Snapshot {
	screen := app.TerminalScreen{
		Cols: 20, Rows: 2,
		Viewport: [][]app.TerminalCell{
			{{Text: "p"}, {Text: "r"}, {Text: "o"}, {Text: "m"}, {Text: "p"}, {Text: "t"}},
			{{Text: "$"}, {Text: " "}, {Text: "l"}, {Text: "s"}},
		},
		Scrollback: [][]app.TerminalCell{
			{{Text: "o"}, {Text: "l"}, {Text: "d"}},
		},
		CursorX: 4, CursorY: 1, CursorVisible: true,
	}
	return Snapshot{
		SessionKey: "session-1",
		Ready:      true,
		Tools: []ToolItem{
			{ID: "t1", Name: "bash", Target: "go test ./...", Icon: uikit.KindTerminal, Status: "running", StatusLabel: "Running", Duration: "1.2s", Output: "ok"},
			{ID: "t2", Name: "edit", Target: "sidebar.go", Icon: uikit.KindEdit, Status: "failed", StatusLabel: "Failed", Output: "- old\n+ new", IsDiff: true, Additions: 1, Deletions: 1},
			{ID: "t3", Name: "read", Target: "config.go", Icon: uikit.KindFolder, Status: "completed", StatusLabel: "Completed", Output: "package config"},
		},
		Terminals: []app.TerminalSnapshot{{
			ID: "term-1", SessionID: "session-1", Title: "Terminal 1", Command: "zsh", Cwd: "/workspace/proton", Running: true,
			Cols: 20, Rows: 2, Revision: 1, Screen: screen,
		}},
		Inspector: InspectorSummary{
			Connected: true, AgentName: "Protonman", Goal: "Ship the right bar",
			TodoCompleted: 1, TodoTotal: 3, MemoryWorkspace: 2, MemoryGlobal: 1, SkillsActive: 1, SkillsTotal: 2,
		},
	}
}

func TestNormalizeStateClampsAndDeduplicates(t *testing.T) {
	state := NormalizeState(State{
		Open: true, UserClosed: true, WidthDp: 900, ViewMode: "Tools", ToolsFilter: "FAILED", InspectorTab: 9,
		ExpandedToolIDs: []string{"a", "a", " ", "b"},
	})
	if !state.Open || state.UserClosed {
		t.Fatalf("open normalization = %+v", state)
	}
	if state.WidthDp != 800 || state.ViewMode != ModeTools || state.ToolsFilter != FilterFailed || state.InspectorTab != 2 {
		t.Fatalf("normalized = %+v", state)
	}
	if len(state.ExpandedToolIDs) != 2 || state.ExpandedToolIDs[0] != "a" || state.ExpandedToolIDs[1] != "b" {
		t.Fatalf("expanded = %#v", state.ExpandedToolIDs)
	}
	defaults := NormalizeState(State{})
	if defaults.Open || defaults.ViewMode != ModeOverview || defaults.ToolsFilter != FilterAll {
		t.Fatalf("defaults = %+v", defaults)
	}
}

func TestAutoOpenRespectsExplicitCloseAndTracksToolActivity(t *testing.T) {
	component := New()
	if !component.AutoOpenForToolActivity() {
		t.Fatal("first tool activity should open a fresh panel")
	}
	if !component.Open() || component.State().ViewMode != ModeOverview || !component.State().ToolActivitySeen {
		t.Fatalf("state after auto open = %+v", component.State())
	}
	component.SetOpen(false)
	if component.Open() || !component.State().UserClosed || !component.State().ToolActivitySeen {
		t.Fatalf("explicit close not recorded: %+v", component.State())
	}
	if component.AutoOpenForToolActivity() {
		t.Fatal("auto open must not override an explicit close")
	}
	// A new session's fresh state can auto-open again.
	component.LoadState("session-2", State{})
	if component.State().UserClosed || component.State().ToolActivitySeen {
		t.Fatalf("LoadState leaked state: %+v", component.State())
	}
	if !component.AutoOpenForToolActivity() {
		t.Fatal("fresh session should auto-open on first tool activity")
	}
}

func TestFilteredToolsAppliesStatusFilter(t *testing.T) {
	component := New()
	snapshot := testSnapshot()
	if got := len(component.filteredTools(snapshot)); got != 3 {
		t.Fatalf("all tools = %d, want 3", got)
	}
	component.state.ToolsFilter = FilterFailed
	got := component.filteredTools(snapshot)
	if len(got) != 1 || got[0].ID != "t2" {
		t.Fatalf("failed tools = %+v", got)
	}
	component.state.ToolsFilter = FilterRunning
	got = component.filteredTools(snapshot)
	if len(got) != 1 || got[0].ID != "t1" {
		t.Fatalf("running tools = %+v", got)
	}
}

func TestLayoutsRenderAllModes(t *testing.T) {
	snapshot := testSnapshot()
	modes := []string{ModeOverview, ModeTools, ModeTerminal, ModeInspector}
	for _, mode := range modes {
		for _, themeName := range []string{"mocha", "latte"} {
			chrome := testChrome()
			if themeName == "latte" {
				theme := uikit.NewTheme(themeName)
				chrome.Colors = theme.Colors
				chrome.Material = theme.Material
			}
			component := New()
			component.LoadState("session-1", State{Open: true, ViewMode: mode, ExpandedToolIDs: []string{"t1"}})
			gtx, _, _ := testGTX(360, 760)
			dims := component.Layout(gtx, ViewInput{
				Snapshot: snapshot,
				Chrome:   chrome,
				Width:    PanelWidth,
				RenderInspector: func(gtx layout.Context, tab, index int) layout.Dimensions {
					return layout.Dimensions{Size: image.Pt(200, 80)}
				},
			})
			if dims.Size.X < 300 || dims.Size.Y < 600 {
				t.Fatalf("mode %s theme %s dims = %v", mode, themeName, dims.Size)
			}
		}
	}
}

func TestLayoutsRenderAtMinimumPanelWidthInCompactHeaders(t *testing.T) {
	snapshot := testSnapshot()
	snapshot.Terminals = append(snapshot.Terminals, app.TerminalSnapshot{ID: "term-2", SessionID: "session-1", Title: "A very long terminal title", Command: "zsh", Running: false})
	for _, mode := range []string{ModeOverview, ModeTools, ModeTerminal, ModeInspector} {
		component := New()
		component.LoadState("session-1", State{Open: true, ViewMode: mode, ActiveTerminalID: "term-1"})
		gtx, _, _ := testGTX(280, 760)
		dims := component.Layout(gtx, ViewInput{
			Snapshot: snapshot,
			Chrome:   testChrome(),
			Width:    280,
			RenderInspector: func(gtx layout.Context, tab, index int) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(200, 80)}
			},
		})
		if dims.Size.X != 280 || dims.Size.Y < 600 {
			t.Fatalf("mode %s at 280dp dims = %v", mode, dims.Size)
		}
	}
}

func TestCompactHeaderOmitsBackLabel(t *testing.T) {
	chrome := testChrome()
	var labels []string
	chrome.Label = func(gtx layout.Context, value string, size unit.Sp, _ font.Weight, _ color.NRGBA, maxLines int) layout.Dimensions {
		labels = append(labels, value)
		lines := max(1, maxLines)
		h := gtx.Dp(unit.Dp(float32(size)*1.35)) * lines
		return layout.Dimensions{Size: image.Pt(min(gtx.Constraints.Max.X, gtx.Dp(80)), h)}
	}
	for _, tc := range []struct {
		width    unit.Dp
		wantBack bool
	}{
		{width: 280, wantBack: false},
		{width: 336, wantBack: true},
	} {
		component := New()
		component.LoadState("session-1", State{Open: true, ViewMode: ModeTerminal, ActiveTerminalID: "term-1"})
		labels = labels[:0]
		gtx, _, _ := testGTX(int(tc.width), 760)
		component.Layout(gtx, ViewInput{Snapshot: testSnapshot(), Chrome: chrome, Width: tc.width})
		hasBack := false
		for _, label := range labels {
			if label == "Overview" {
				hasBack = true
			}
		}
		if hasBack != tc.wantBack {
			t.Fatalf("width %v has back label=%v, want %v (labels=%v)", tc.width, hasBack, tc.wantBack, labels)
		}
	}
}

func TestExpandButtonUsesDedicatedMaximizeAndRestoreIcons(t *testing.T) {
	if icon, tip := expandButtonIcon(false); icon != uikit.KindMaximize || tip != "Maximize panel" {
		t.Fatalf("collapsed expand icon = %d (%q), want maximize", icon, tip)
	}
	if icon, tip := expandButtonIcon(true); icon != uikit.KindRestore || tip != "Restore panel" {
		t.Fatalf("expanded expand icon = %d (%q), want restore", icon, tip)
	}
}

func TestFlexSpacerFillsAllocatedWidth(t *testing.T) {
	gtx, _, _ := testGTX(120, 30)
	gtx.Constraints.Min = image.Pt(48, 0)
	dims := flexSpacer(gtx)
	if dims.Size.X != 48 || dims.Size.Y != 0 {
		t.Fatalf("flexSpacer dims = %v, want width 48", dims.Size)
	}
}

func TestCenterVerticallyCentersContentInRowHeight(t *testing.T) {
	gtx, _, _ := testGTX(120, 30)
	gtx.Constraints.Min = image.Pt(40, 30)
	dims := centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Min.Y != 0 {
			t.Fatalf("content measured with Min.Y = %d, want 0", gtx.Constraints.Min.Y)
		}
		return layout.Dimensions{Size: image.Pt(20, 10), Baseline: 8}
	})
	if dims.Size != image.Pt(40, 30) || dims.Baseline != 18 {
		t.Fatalf("centered dims = %+v, want size 40x30 baseline 18", dims)
	}
	// Content taller than the row keeps its natural size and baseline.
	gtx.Constraints.Min = image.Pt(0, 12)
	tall := centerVertically(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: image.Pt(24, 20), Baseline: 16}
	})
	if tall.Size != image.Pt(24, 20) || tall.Baseline != 16 {
		t.Fatalf("tall content dims = %+v, want untouched 24x20 baseline 16", tall)
	}
}

func TestHeaderLabelsAreNotStretchedByRowMinHeight(t *testing.T) {
	chrome := testChrome()
	labelMinY := make(map[string]int)
	chrome.Label = func(gtx layout.Context, value string, size unit.Sp, _ font.Weight, _ color.NRGBA, maxLines int) layout.Dimensions {
		if _, seen := labelMinY[value]; !seen {
			labelMinY[value] = gtx.Constraints.Min.Y
		}
		lines := max(1, maxLines)
		h := gtx.Dp(unit.Dp(float32(size)*1.35)) * lines
		return layout.Dimensions{Size: image.Pt(min(gtx.Constraints.Max.X, gtx.Dp(80)), h), Baseline: h - 2}
	}
	for _, mode := range []string{ModeTools, ModeTerminal, ModeInspector} {
		component := New()
		component.LoadState("session-1", State{Open: true, ViewMode: mode, ActiveTerminalID: "term-1"})
		for label := range labelMinY {
			delete(labelMinY, label)
		}
		gtx, _, _ := testGTX(360, 760)
		component.Layout(gtx, ViewInput{
			Snapshot: testSnapshot(),
			Chrome:   chrome,
			Width:    PanelWidth,
			RenderInspector: func(gtx layout.Context, tab, index int) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(200, 80)}
			},
		})
		if len(labelMinY) == 0 {
			t.Fatalf("mode %s rendered no labels", mode)
		}
		for label, minY := range labelMinY {
			if minY != 0 {
				t.Fatalf("mode %s label %q measured with Min.Y = %d, want 0 (row minimum must not stretch labels)", mode, label, minY)
			}
		}
	}
}

func TestReviewAutoFollowDoesNotJumpOnReopenOrFilterChange(t *testing.T) {
	snapshot := testSnapshot()
	tools := make([]ToolItem, 0, 16)
	for i := 0; i < 14; i++ {
		tools = append(tools, ToolItem{
			ID: "tool-" + intString(i), Name: "bash", Target: "step " + intString(i),
			Icon: uikit.KindTerminal, Status: "completed", StatusLabel: "Completed",
		})
	}
	snapshot.Tools = tools
	component := New()
	component.LoadState("session-1", State{Open: true, ViewMode: ModeOverview})
	render := func() {
		gtx, _, _ := testGTX(336, 220)
		component.Layout(gtx, ViewInput{Snapshot: snapshot, Chrome: testChrome(), Width: PanelWidth})
	}

	// Entering Review with an overflowing list does not request a tail jump.
	component.setMode(ModeTools)
	render()
	if component.toolsList.ScrollToEnd || component.toolsList.Position.First != 0 {
		t.Fatalf("entering Review scrolled to end=%v first=%d, want top", component.toolsList.ScrollToEnd, component.toolsList.Position.First)
	}

	// New tools arriving while Review stays open still request live tail follow.
	snapshot.Tools = append(snapshot.Tools, ToolItem{ID: "tool-live", Name: "read", Target: "a.go", Status: "completed", StatusLabel: "Completed"})
	render()
	if !component.toolsList.ScrollToEnd || component.lastToolCount != 15 {
		t.Fatalf("new tool while Review is open did not enable tail follow (scrollToEnd=%v lastCount=%d)", component.toolsList.ScrollToEnd, component.lastToolCount)
	}

	// Leaving Review, accumulating tools, and returning must not jump the list.
	component.toolsList.Position = layout.Position{}
	component.setMode(ModeOverview)
	snapshot.Tools = append(snapshot.Tools, ToolItem{ID: "tool-away", Name: "edit", Target: "b.go", Status: "completed", StatusLabel: "Completed"})
	component.setMode(ModeTools)
	render()
	if component.toolsList.ScrollToEnd || component.toolsList.Position.First != 0 {
		t.Fatalf("reopening Review scrolled to end=%v first=%d, want top", component.toolsList.ScrollToEnd, component.toolsList.Position.First)
	}

	// Switching to a smaller filter and back must not jump either.
	component.toolsList.Position = layout.Position{}
	component.setToolsFilter(FilterFailed)
	render()
	component.setToolsFilter(FilterAll)
	render()
	if component.toolsList.ScrollToEnd || component.toolsList.Position.First != 0 {
		t.Fatalf("changing Review filter scrolled to end=%v first=%d, want top", component.toolsList.ScrollToEnd, component.toolsList.Position.First)
	}
}

func TestTerminalKeyFiltersAreCached(t *testing.T) {
	component := New()
	first := component.terminalKeyFilters()
	second := component.terminalKeyFilters()
	if len(first) == 0 {
		t.Fatal("terminal key filters are empty")
	}
	if &first[0] != &second[0] {
		t.Fatal("terminal key filters were rebuilt on the second frame")
	}
	component.LoadState("session-2", State{})
	if third := component.terminalKeyFilters(); &third[0] == &first[0] {
		t.Fatal("LoadState did not reset cached terminal key filters")
	}
}

func TestToolFilterCountsMatchStatuses(t *testing.T) {
	counts := countToolStatuses(testSnapshot().Tools)
	if counts.all != 3 || counts.running != 1 || counts.failed != 1 {
		t.Fatalf("counts = %+v, want all=3 running=1 failed=1", counts)
	}
	if got := counts.selected(FilterFailed); got.value != FilterFailed || got.count != "1" {
		t.Fatalf("selected failed = %+v", got)
	}
	if got := counts.selected("bogus"); got.value != FilterAll || got.count != "3" {
		t.Fatalf("selected fallback = %+v", got)
	}
}

func TestLoadStateRestoresAndResetsTransientState(t *testing.T) {
	component := New()
	state := State{
		Open: true, ViewMode: ModeTools, ToolsFilter: FilterRunning, InspectorTab: InspectorSkills,
		ExpandedToolIDs: []string{"t1"}, ActiveTerminalID: "term-2", ToolsCollapsed: true,
		Expanded: true,
	}
	component.LoadState("session-1", state)
	got := component.State()
	if !got.Open || got.ViewMode != ModeTools || got.ToolsFilter != FilterRunning || got.InspectorTab != InspectorSkills || !got.ToolsCollapsed {
		t.Fatalf("restored state = %+v", got)
	}
	if len(got.ExpandedToolIDs) != 1 || got.ExpandedToolIDs[0] != "t1" || got.ActiveTerminalID != "term-2" {
		t.Fatalf("restored tool/terminal state = %+v", got)
	}
	if !component.Expanded() {
		t.Fatal("Expanded state was not restored")
	}
	component.menuOpen = true
	component.toolsFilterMenuOpen = true
	component.LoadState("session-2", State{})
	if component.menuOpen || component.toolsFilterMenuOpen || component.Expanded() || component.Open() {
		t.Fatalf("session switch leaked transient state: expanded=%v open=%v", component.Expanded(), component.Open())
	}
}

func TestTerminalTitleAndStatusHelpers(t *testing.T) {
	term := app.TerminalSnapshot{Command: "zsh", Cwd: "/workspaces/proton", Running: true}
	if got := app.TerminalDisplayTitle(term, 64); got != "zsh · proton" {
		t.Fatalf("display title = %q", got)
	}
}

func TestTerminalKeyBytesMapsControlAndSpecialKeys(t *testing.T) {
	tests := []struct {
		name string
		ev   key.Event
		want string
	}{
		{name: "return", ev: key.Event{Name: key.NameReturn}, want: "\r"},
		{name: "tab", ev: key.Event{Name: key.NameTab}, want: "\t"},
		{name: "shift tab", ev: key.Event{Name: key.NameTab, Modifiers: key.ModShift}, want: "\x1b[Z"},
		{name: "ctrl c", ev: key.Event{Name: "C", Modifiers: key.ModCtrl}, want: "\x03"},
		{name: "ctrl d", ev: key.Event{Name: "D", Modifiers: key.ModCtrl}, want: "\x04"},
		{name: "up", ev: key.Event{Name: key.NameUpArrow}, want: "\x1b[A"},
		{name: "alt b", ev: key.Event{Name: "B", Modifiers: key.ModAlt}, want: "\x1bb"},
		{name: "backspace", ev: key.Event{Name: key.NameDeleteBackward}, want: "\x7f"},
		{name: "f5", ev: key.Event{Name: key.NameF5}, want: "\x1b[15~"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data, scroll, ok := terminalKeyBytes(tc.ev)
			if !ok || scroll != 0 || string(data) != tc.want {
				t.Fatalf("terminalKeyBytes(%+v) = %q scroll=%d ok=%v, want %q", tc.ev, data, scroll, ok, tc.want)
			}
		})
	}
	// Printable key events are ignored because EditEvent carries text.
	if data, _, ok := terminalKeyBytes(key.Event{Name: "A", Modifiers: key.ModShift}); ok || len(data) != 0 {
		t.Fatalf("printable key event = %q ok=%v, want ignored", data, ok)
	}
	// Shift+PageUp/Down scrolls scrollback instead of sending input.
	if _, scroll, ok := terminalKeyBytes(key.Event{Name: key.NamePageUp, Modifiers: key.ModShift}); !ok || scroll <= 0 {
		t.Fatalf("shift+pageup scroll = %d ok=%v", scroll, ok)
	}
}

func TestTerminalFocusedRoutesKeyAndEditEvents(t *testing.T) {
	chrome := testChrome()
	component := New()
	component.LoadState("session-1", State{Open: true, ViewMode: ModeTerminal, ActiveTerminalID: "term-1"})
	var writes []string
	viewInput := ViewInput{
		Snapshot: testSnapshot(),
		Chrome:   chrome,
		Width:    PanelWidth,
		Actions: Actions{
			WriteTerminal: func(id string, data []byte) {
				writes = append(writes, id+":"+string(data))
			},
		},
	}
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops: &ops, Constraints: layout.Exact(image.Pt(360, 760)),
		Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Now: time.Unix(1, 0), Source: router.Source(),
	}
	gtx.Execute(key.FocusCmd{Tag: &component.terminal.focusTag})
	component.Layout(gtx, viewInput)
	router.Frame(&ops)

	router.Queue(key.Event{Name: "C", Modifiers: key.ModCtrl, State: key.Press})
	ops.Reset()
	component.Layout(gtx, viewInput)
	router.Frame(&ops)
	router.Queue(key.EditEvent{Text: "ls"})
	ops.Reset()
	component.Layout(gtx, viewInput)
	router.Frame(&ops)
	if len(writes) < 2 {
		t.Fatalf("terminal wrote %v, want control key and edit text", writes)
	}
	foundCtrl, foundText := false, false
	for _, w := range writes {
		if w == "term-1:\x03" {
			foundCtrl = true
		}
		if w == "term-1:ls" {
			foundText = true
		}
	}
	if !foundCtrl || !foundText {
		t.Fatalf("terminal writes = %q, want control byte and edit text", writes)
	}
}

// An active terminal must not intercept pointer input outside its viewport.
// Registering the terminal input tags at the panel root without a clip makes
// Gio's hit test stop on the terminal area and swallows every click in the
// window, including the panel's own header controls.
func TestTerminalViewportDoesNotBlockPointerInputOutsideIt(t *testing.T) {
	chrome := testChrome()
	component := New()
	component.LoadState("session-1", State{Open: true, ViewMode: ModeTerminal, ActiveTerminalID: "term-1"})
	viewInput := ViewInput{Snapshot: testSnapshot(), Chrome: chrome, Width: PanelWidth}
	gtx, ops, router := testGTX(360, 760)
	render := func() {
		ops.Reset()
		gtx.Ops = ops
		component.Layout(gtx, viewInput)
		router.Frame(gtx.Ops)
	}
	render()
	render()
	// Click inside the terminal viewport first: the terminal should focus.
	windowClick := func(x, y float32) {
		router.Queue(
			pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Press, Position: f32.Pt(x, y)},
			pointer.Event{Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Kind: pointer.Release, Position: f32.Pt(x, y)},
		)
		render()
		render()
	}
	windowClick(180, 300)
	if !component.TerminalFocused() {
		t.Fatal("clicking the terminal viewport did not focus the terminal")
	}
	// Click the Overview back button in the terminal header.
	windowClick(14, 16)
	if component.state.ViewMode != ModeOverview {
		t.Fatalf("clicking the terminal header left view mode %q, want overview", component.state.ViewMode)
	}
	if component.TerminalFocused() {
		t.Fatal("terminal remained focused after navigating back to overview")
	}
}

func layoutForTest(component *Component, chrome Chrome, snapshot Snapshot, width int) layout.Dimensions {
	gtx, _, _ := testGTX(width, 760)
	return component.Layout(gtx, ViewInput{
		Snapshot: snapshot,
		Chrome:   chrome,
		Width:    PanelWidth,
		RenderInspector: func(gtx layout.Context, tab, index int) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(200, 80)}
		},
	})
}

func TestFocusedViewHeadersUseSingleRowAndReturnToOverview(t *testing.T) {
	chrome := testChrome()
	for _, mode := range []string{ModeTools, ModeTerminal, ModeInspector} {
		component := New()
		component.LoadState("session-1", State{Open: true, ViewMode: mode, ActiveTerminalID: "term-1"})
		layoutForTest(component, chrome, testSnapshot(), 360)
		if component.state.ViewMode != mode {
			t.Fatalf("layout unexpectedly changed mode %q to %q", mode, component.state.ViewMode)
		}
		component.overviewBackButton.Click()
		layoutForTest(component, chrome, testSnapshot(), 360)
		if component.state.ViewMode != ModeOverview {
			t.Fatalf("mode %q back button left view in %q, want overview", mode, component.state.ViewMode)
		}
	}
}

func TestReviewFilterDropdownChangesFilter(t *testing.T) {
	component := New()
	component.LoadState("session-1", State{Open: true, ViewMode: ModeTools})
	chrome := testChrome()
	snapshot := testSnapshot()
	component.toolsFilterButton.Click()
	layoutForTest(component, chrome, snapshot, 360)
	if !component.toolsFilterMenuOpen {
		t.Fatal("filter dropdown did not open")
	}
	component.toolsFilterButton.Click()
	layoutForTest(component, chrome, snapshot, 360)
	if component.toolsFilterMenuOpen {
		t.Fatal("filter dropdown did not close on second click")
	}
	component.toolsFilterButton.Click()
	layoutForTest(component, chrome, snapshot, 360)
	if !component.toolsFilterMenuOpen {
		t.Fatal("filter dropdown did not reopen")
	}
	btn := buttonFor(&component.menuButtons, menuButtonKey{kind: menuButtonToolsFilter, target: FilterFailed})
	btn.Click()
	layoutForTest(component, chrome, snapshot, 360)
	if component.state.ToolsFilter != FilterFailed || component.toolsFilterMenuOpen {
		t.Fatalf("filter state = %q menuOpen=%v, want failed closed", component.state.ToolsFilter, component.toolsFilterMenuOpen)
	}
}

func TestInspectorTabDropdownChangesTab(t *testing.T) {
	component := New()
	component.LoadState("session-1", State{Open: true, ViewMode: ModeInspector})
	chrome := testChrome()
	snapshot := testSnapshot()
	component.inspectorTabButton.Click()
	layoutForTest(component, chrome, snapshot, 360)
	if !component.inspectorMenuOpen {
		t.Fatal("inspector dropdown did not open")
	}
	btn := buttonFor(&component.menuButtons, menuButtonKey{kind: menuButtonInspectorTab, target: "Memory"})
	btn.Click()
	layoutForTest(component, chrome, snapshot, 360)
	if component.state.InspectorTab != InspectorMemory || component.inspectorMenuOpen {
		t.Fatalf("inspector tab = %d menuOpen=%v, want memory closed", component.state.InspectorTab, component.inspectorMenuOpen)
	}
}

func TestTerminalDropdownsSelectAndControlTerminal(t *testing.T) {
	component := New()
	snapshot := testSnapshot()
	snapshot.Terminals = append(snapshot.Terminals, app.TerminalSnapshot{ID: "term-2", SessionID: "session-1", Title: "Terminal 2", Command: "bash", Cwd: "/workspace/proton", Running: false})
	component.LoadState("session-1", State{Open: true, ViewMode: ModeTerminal, ActiveTerminalID: "term-1"})
	chrome := testChrome()
	killed, cleared, closed := "", "", ""
	actions := Actions{
		KillTerminal:  func(id string) { killed = id },
		ClearTerminal: func(id string) { cleared = id },
		CloseTerminal: func(id string) { closed = id },
	}
	layout := func() layout.Dimensions {
		gtx, _, _ := testGTX(320, 760)
		return component.Layout(gtx, ViewInput{
			Snapshot: snapshot, Chrome: chrome, Width: PanelWidth, Actions: actions,
			RenderInspector: func(gtx layout.Context, tab, index int) layout.Dimensions { return layout.Dimensions{} },
		})
	}
	layout()
	component.terminalSelectorButton.Click()
	layout()
	if !component.terminalSelectorOpen {
		t.Fatal("terminal selector did not open")
	}
	buttonFor(&component.menuButtons, menuButtonKey{kind: menuButtonTerminalSelect, target: "term-2"}).Click()
	layout()
	if component.state.ActiveTerminalID != "term-2" || component.terminalSelectorOpen {
		t.Fatalf("active terminal = %q open=%v, want term-2 closed", component.state.ActiveTerminalID, component.terminalSelectorOpen)
	}
	component.terminalActionsButton.Click()
	layout()
	if !component.terminalActionsOpen {
		t.Fatal("terminal actions did not open")
	}
	// Kill is disabled for an exited terminal.
	buttonFor(&component.menuButtons, menuButtonKey{kind: menuButtonTerminalAction, target: "term-2", action: "kill"}).Click()
	layout()
	if killed != "" {
		t.Fatalf("kill invoked for exited terminal: %q", killed)
	}
	buttonFor(&component.menuButtons, menuButtonKey{kind: menuButtonTerminalAction, target: "term-2", action: "clear"}).Click()
	layout()
	if cleared != "term-2" || component.terminalActionsOpen {
		t.Fatalf("clear = %q open=%v", cleared, component.terminalActionsOpen)
	}
	component.terminalActionsButton.Click()
	layout()
	buttonFor(&component.menuButtons, menuButtonKey{kind: menuButtonTerminalAction, target: "term-2", action: "close"}).Click()
	layout()
	if closed != "term-2" {
		t.Fatalf("close = %q, want term-2", closed)
	}
}

func TestHiddenSectionsAreOmittedFromOverview(t *testing.T) {
	component := New()
	snapshot := testSnapshot()
	component.LoadState("session-1", State{Open: true, ToolsHidden: true, TerminalHidden: true})
	blocks := component.overviewBlocks(snapshot)
	for _, block := range blocks {
		if block.kind == blockSectionHeader && (block.section == SectionTools || block.section == SectionTerminal) {
			t.Fatalf("hidden section %d still produced a header", block.section)
		}
	}
	if len(blocks) == 0 {
		t.Fatal("visible inspector section should still produce overview blocks")
	}
	component.state = component.state.withSectionHidden(SectionInspector, true)
	if blocks := component.overviewBlocks(snapshot); len(blocks) != 0 {
		t.Fatalf("all hidden sections produced blocks: %+v", blocks)
	}
}

func TestOverviewLimitsSectionsAndShowsSeeAllOnlyWhenNeeded(t *testing.T) {
	component := New()
	component.LoadState("session-1", State{Open: true})
	snapshot := testSnapshot()
	snapshot.Tools = append(snapshot.Tools, ToolItem{ID: "t4", Name: "grep", Status: "completed"}, ToolItem{ID: "t5", Name: "find", Status: "completed"})
	blocks := component.overviewBlocks(snapshot)
	toolRows, seeAll := 0, false
	for _, block := range blocks {
		if block.kind == blockTool {
			toolRows++
		}
		if block.kind == blockSectionHeader && block.section == SectionTools {
			t.Fatal("overview should not render a Tools section heading")
		}
		if block.kind == blockAction && block.action == "see-all-tools" {
			seeAll = true
		}
	}
	if toolRows != 4 {
		t.Fatalf("tool rows = %d, want 4", toolRows)
	}
	if !seeAll {
		t.Fatal("more than four tools should add a See all action")
	}
	snapshot.Tools = snapshot.Tools[:3]
	blocks = component.overviewBlocks(snapshot)
	for _, block := range blocks {
		if block.kind == blockAction && block.action == "see-all-tools" {
			t.Fatal("three tools should not need See all")
		}
	}
}

func TestRightBarPrunesStaleToolWidgetState(t *testing.T) {
	component := New()
	component.LoadState("session-1", State{Open: true, ViewMode: ModeTools})
	for i := 0; i < 100; i++ {
		key := toolButtonKey{id: "stale-" + strconv.Itoa(i)}
		component.toolRowButtons[key] = new(widget.Clickable)
		component.toolCopyButtons[key] = new(widget.Clickable)
		component.toolTranscriptButtons[key] = new(widget.Clickable)
	}
	component.copiedAt[toolButtonKey{id: "expired"}] = time.Unix(1, 0)

	snapshot := testSnapshot()
	layoutForTest(component, testChrome(), snapshot, 360)

	if len(component.copiedAt) != 0 {
		t.Fatalf("expired copied feedback retained: %+v", component.copiedAt)
	}
	live := make(map[toolButtonKey]struct{}, len(snapshot.Tools))
	for _, tool := range snapshot.Tools {
		live[toolKeyFor(tool)] = struct{}{}
	}
	for name, buttons := range map[string]map[toolButtonKey]*widget.Clickable{
		"row":        component.toolRowButtons,
		"copy":       component.toolCopyButtons,
		"transcript": component.toolTranscriptButtons,
	} {
		for key := range buttons {
			if _, ok := live[key]; !ok {
				t.Fatalf("%s button map retained stale tool %+v", name, key)
			}
		}
	}

	component.LoadState("session-2", State{Open: true})
	if len(component.toolRowButtons) != 0 || len(component.toolCopyButtons) != 0 || len(component.toolTranscriptButtons) != 0 {
		t.Fatalf("session switch retained tool widgets: row=%d copy=%d transcript=%d",
			len(component.toolRowButtons), len(component.toolCopyButtons), len(component.toolTranscriptButtons))
	}
}

func TestEffectiveActiveTerminalIDPrefersValidStateThenSnapshot(t *testing.T) {
	component := New()
	component.LoadState("session-1", State{Open: true, ViewMode: ModeTerminal})
	snapshot := testSnapshot()
	snapshot.Terminals = append(snapshot.Terminals, app.TerminalSnapshot{ID: "term-2", SessionID: "session-1", Title: "Terminal 2", Running: true})
	snapshot.ActiveTerminalID = "term-2"
	if got := component.effectiveActiveTerminalID(snapshot); got != "term-2" {
		t.Fatalf("snapshot active terminal = %q, want term-2", got)
	}
	component.state.ActiveTerminalID = "term-1"
	if got := component.effectiveActiveTerminalID(snapshot); got != "term-1" {
		t.Fatalf("state active terminal = %q, want term-1", got)
	}
	// A persisted selection that no longer exists falls back to the snapshot.
	component.state.ActiveTerminalID = "missing"
	if got := component.effectiveActiveTerminalID(snapshot); got != "term-2" {
		t.Fatalf("stale state fallback = %q, want term-2", got)
	}
	term, ok := component.activeTerminal(snapshot)
	if !ok || term.ID != "term-2" {
		t.Fatalf("activeTerminal = %+v ok=%v, want term-2", term, ok)
	}
}

func TestLoadStateClearsSessionScopedWidgetsAndScrollPositions(t *testing.T) {
	component := New()
	component.LoadState("session-1", State{Open: true})
	component.terminalButtons["header-new"] = new(widget.Clickable)
	component.terminalButtons["empty-new"] = new(widget.Clickable)
	component.menuButtons[menuButtonKey{kind: menuButtonTerminalSelect, target: "term-1"}] = new(widget.Clickable)
	component.actionButtons[overviewButtonKey{kind: overviewButtonPreview, title: "Goal"}] = new(widget.Clickable)
	component.inspectorMemoryList.Position = layout.Position{First: 3}
	component.inspectorSkillsList.Position = layout.Position{First: 2}

	component.LoadState("session-2", State{Open: true})
	if len(component.terminalButtons) != 0 || len(component.menuButtons) != 0 || len(component.actionButtons) != 0 {
		t.Fatalf("session switch retained widgets: terminal=%d menu=%d action=%d",
			len(component.terminalButtons), len(component.menuButtons), len(component.actionButtons))
	}
	if component.inspectorMemoryList.Position != (layout.Position{}) || component.inspectorSkillsList.Position != (layout.Position{}) {
		t.Fatalf("session switch retained inspector scroll positions: memory=%+v skills=%+v",
			component.inspectorMemoryList.Position, component.inspectorSkillsList.Position)
	}
}

func TestPruneSnapshotWidgetsDropsStaleTerminalMenusAndBoundsActions(t *testing.T) {
	component := New()
	component.LoadState("session-1", State{Open: true, ViewMode: ModeTerminal, ActiveTerminalID: "term-1"})
	component.menuButtons[menuButtonKey{kind: menuButtonTerminalSelect, target: "term-1"}] = new(widget.Clickable)
	for i := 0; i < 40; i++ {
		id := "stale-" + strconv.Itoa(i)
		component.menuButtons[menuButtonKey{kind: menuButtonTerminalSelect, target: id}] = new(widget.Clickable)
		component.menuButtons[menuButtonKey{kind: menuButtonTerminalAction, target: id, action: "clear"}] = new(widget.Clickable)
	}
	for i := 0; i < 200; i++ {
		component.actionButtons[overviewButtonKey{kind: overviewButtonAction, action: strconv.Itoa(i)}] = new(widget.Clickable)
	}
	layoutForTest(component, testChrome(), testSnapshot(), 360)
	if _, ok := component.menuButtons[menuButtonKey{kind: menuButtonTerminalSelect, target: "term-1"}]; !ok {
		t.Fatal("live terminal menu widget was pruned")
	}
	for key := range component.menuButtons {
		if key.target != "term-1" {
			t.Fatalf("stale terminal menu widget retained: %+v", key)
		}
	}
	if len(component.actionButtons) != 0 {
		t.Fatalf("oversized action button map was not bounded: %d", len(component.actionButtons))
	}
}

func TestToolsLiveTailFollowsFirstBatchAfterEmptyBaseline(t *testing.T) {
	component := New()
	component.LoadState("session-1", State{Open: true, ViewMode: ModeTools})
	empty := testSnapshot()
	empty.Tools = nil
	layoutForTest(component, testChrome(), empty, 336)
	if component.toolsList.ScrollToEnd || !component.toolsFollowSet || component.lastToolCount != 0 {
		t.Fatalf("empty baseline = scroll=%v set=%v count=%d", component.toolsList.ScrollToEnd, component.toolsFollowSet, component.lastToolCount)
	}
	live := testSnapshot()
	live.Tools = make([]ToolItem, 0, 20)
	for i := 0; i < 20; i++ {
		live.Tools = append(live.Tools, ToolItem{ID: "live-" + strconv.Itoa(i), Name: "bash", Target: "step", Status: "running", StatusLabel: "Running"})
	}
	layoutForTest(component, testChrome(), live, 336)
	if !component.toolsList.ScrollToEnd || component.lastToolCount != 20 {
		t.Fatalf("first live batch = scroll=%v count=%d, want tail follow", component.toolsList.ScrollToEnd, component.lastToolCount)
	}
}

func TestTerminalMenusCloseWhenTerminalDisappears(t *testing.T) {
	component := New()
	component.LoadState("session-1", State{Open: true, ViewMode: ModeTerminal, ActiveTerminalID: "term-1"})
	component.terminalSelectorOpen = true
	component.terminalActionsOpen = true
	snapshot := testSnapshot()
	snapshot.Terminals = nil
	snapshot.TerminalError = "terminal process exited"
	layoutForTest(component, testChrome(), snapshot, 360)
	if component.terminalSelectorOpen || component.terminalActionsOpen {
		t.Fatalf("terminal menus stayed open with no terminals: selector=%v actions=%v",
			component.terminalSelectorOpen, component.terminalActionsOpen)
	}
}

func TestBoundedTextNormalizationAndPluralCount(t *testing.T) {
	if got := boundedText("a\r\nb\tc", 0); got != "a\nb    c" {
		t.Fatalf("boundedText = %q, want normalized text", got)
	}
	if got := boundedText("abcdef", 4); got != "abcd…" {
		t.Fatalf("boundedText truncation = %q, want abcd…", got)
	}
	if got := boundedText("plain", 10); got != "plain" {
		t.Fatalf("boundedText passthrough = %q, want plain", got)
	}
	if got := pluralCount(1, "tool"); got != "1 tool" {
		t.Fatalf("pluralCount singular = %q", got)
	}
	if got := pluralCount(0, "memory"); got != "0 memories" {
		t.Fatalf("pluralCount irregular = %q, want 0 memories", got)
	}
	if got := pluralCount(2, "tool"); got != "2 tools" {
		t.Fatalf("pluralCount plural = %q, want 2 tools", got)
	}
}

func TestCustomizeMenuRendersAndTogglesSectionVisibility(t *testing.T) {
	component := New()
	component.LoadState("session-1", State{Open: true})
	chrome := testChrome()
	for i := 0; i < sectionCount; i++ {
		component.menuItemButtons[i].Click()
		gtx, _, _ := testGTX(320, 200)
		dims := component.layoutCustomizeMenu(gtx, chrome)
		if dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("customize menu layout dims = %v", dims.Size)
		}
	}
	for section := 0; section < sectionCount; section++ {
		if !component.state.sectionHidden(section) {
			t.Fatalf("section %d should be hidden after menu toggle", section)
		}
	}
	gtx, _, _ := testGTX(320, 200)
	_ = component.layoutCustomizeMenu(gtx, chrome)
	if !component.state.sectionHidden(SectionTools) {
		t.Fatal("layout without click changed hidden state")
	}
	component.menuItemButtons[SectionTools].Click()
	gtx, _, _ = testGTX(320, 200)
	_ = component.layoutCustomizeMenu(gtx, chrome)
	if component.state.sectionHidden(SectionTools) {
		t.Fatal("second toggle did not restore the Tools section")
	}
}
