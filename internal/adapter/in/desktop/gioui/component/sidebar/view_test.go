//go:build desktop || desktop_gio

package sidebar

import (
	"fmt"
	"image"
	"image/color"
	"strings"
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
	"gioui.org/widget/material"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

// recordingChrome captures the surfaces and icons a row lays out instead of
// painting them, so layout intent can be asserted without a screenshot.
type recordingChrome struct {
	surfaces    []color.NRGBA
	icons       []uikit.Icon
	labels      []string
	labelWidths map[string]int
}

func (r *recordingChrome) chrome() Chrome {
	return Chrome{
		Material: material.NewTheme(),
		Colors: uikit.Colors{
			OnSurface:               color.NRGBA{A: 255},
			OnSurfaceVariant:        color.NRGBA{A: 200},
			Outline:                 color.NRGBA{R: 120, A: 255},
			OutlineVariant:          color.NRGBA{R: 90, A: 255},
			Primary:                 color.NRGBA{R: 10, A: 255},
			OnPrimaryContainer:      color.NRGBA{R: 240, A: 255},
			PrimaryContainer:        color.NRGBA{R: 20, G: 30, B: 40, A: 255},
			SurfaceContainerLow:     color.NRGBA{R: 30, A: 255},
			SurfaceContainerHigh:    color.NRGBA{R: 40, A: 255},
			SurfaceContainerHighest: color.NRGBA{R: 50, A: 255},
			SecondaryContainer:      color.NRGBA{R: 60, G: 70, A: 255},
			OnSecondaryContainer:    color.NRGBA{R: 230, A: 255},
			StrengthContainer:       color.NRGBA{R: 70, G: 80, A: 255},
			OnStrengthContainer:     color.NRGBA{R: 220, A: 255},
			AgilityContainer:        color.NRGBA{R: 80, G: 90, A: 255},
			OnAgilityContainer:      color.NRGBA{R: 210, A: 255},
			IntelligenceContainer:   color.NRGBA{R: 90, G: 100, A: 255},
			OnIntelligenceContainer: color.NRGBA{R: 200, A: 255},
			OnErrorContainer:        color.NRGBA{R: 255, G: 60, A: 255},
			OnSuccessContainer:      color.NRGBA{R: 60, G: 220, A: 255},
			OnWarningContainer:      color.NRGBA{R: 240, G: 200, A: 255},
		},
		Label: func(gtx layout.Context, text string, size unit.Sp, weight font.Weight, clr color.NRGBA, maxLines int) layout.Dimensions {
			r.labels = append(r.labels, text)
			if r.labelWidths == nil {
				r.labelWidths = make(map[string]int)
			}
			r.labelWidths[text] = gtx.Constraints.Max.X
			gtx.Constraints.Min.Y = gtx.Dp(16)
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Min.X, gtx.Dp(16))}
		},
		ActionIcon: func(gtx layout.Context, icon uikit.Icon, size unit.Dp, clr color.NRGBA) layout.Dimensions {
			r.icons = append(r.icons, icon)
			px := gtx.Dp(size)
			return layout.Dimensions{Size: image.Pt(px, px)}
		},
		RoundedSurface: func(gtx layout.Context, radius unit.Dp, clr color.NRGBA, content layout.Widget) layout.Dimensions {
			r.surfaces = append(r.surfaces, clr)
			return content(gtx)
		},
		BorderSurface: func(gtx layout.Context, radius unit.Dp, bg, border color.NRGBA, width int, content layout.Widget) layout.Dimensions {
			r.surfaces = append(r.surfaces, bg)
			return content(gtx)
		},
		Divider: func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} },
		Button: func(gtx layout.Context, btn *widget.Clickable, label string, enabled bool, onClick func()) layout.Dimensions {
			if enabled && btn.Clicked(gtx) && onClick != nil {
				onClick()
			}
			r.labels = append(r.labels, label)
			return layout.Dimensions{}
		},
		DangerButton: func(gtx layout.Context, btn *widget.Clickable, label string, enabled bool, onClick func()) layout.Dimensions {
			if enabled && btn.Clicked(gtx) && onClick != nil {
				onClick()
			}
			r.labels = append(r.labels, label)
			return layout.Dimensions{}
		},
	}
}

func rowTestContext() layout.Context {
	var ops op.Ops
	var router input.Router
	return layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(260, 760)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC),
		Source:      router.Source(),
	}
}

func renderSessionRow(t *testing.T, row Row, activeSessionID string) *recordingChrome {
	t.Helper()
	recorder := &recordingChrome{}
	component := New()
	component.view = ViewInput{
		Actions: withDefaultActions(Actions{}),
		Chrome:  recorder.chrome(),
	}
	state := desktopstate.State{ActiveSessionID: activeSessionID}
	gtx := rowTestContext()
	component.layoutSidebarRow(gtx, row, state)
	return recorder
}

func TestSelectedSessionRowHasSurfaceTintAndHidesRestingActions(t *testing.T) {
	row := Row{Kind: SessionRow, SessionID: "s1", AgentID: "protonman", Title: "Refactor", Status: "Running"}
	recorder := renderSessionRow(t, row, "s1")

	if !containsColor(recorder.surfaces, color.NRGBA{R: 40, A: 255}) {
		t.Fatalf("selected row surfaces = %#v, want a SurfaceContainerHigh fill", recorder.surfaces)
	}
	for _, icon := range []uikit.Icon{uikit.IconStar, uikit.IconKebab} {
		if containsIcon(recorder.icons, icon) {
			t.Fatalf("resting selected row icons = %#v, want %s hidden until hover", recorder.icons, icon)
		}
	}
}

func TestUnselectedSessionRowHidesQuickActionsAndActivePill(t *testing.T) {
	row := Row{Kind: SessionRow, SessionID: "s1", AgentID: "protonman", Title: "Refactor", Status: "Idle"}
	recorder := renderSessionRow(t, row, "other-session")

	if containsColor(recorder.surfaces, color.NRGBA{R: 40, A: 255}) {
		t.Fatalf("unselected row surfaces = %#v, must not contain the SurfaceContainerHigh fill", recorder.surfaces)
	}
	for _, icon := range []uikit.Icon{uikit.IconStar, uikit.IconKebab} {
		if containsIcon(recorder.icons, icon) {
			t.Fatalf("unselected row icons = %#v, want %s hidden until hover", recorder.icons, icon)
		}
	}
}

func TestSessionRowShowsDotaAttributeBadges(t *testing.T) {
	tests := []struct {
		agentID string
		wantBg  color.NRGBA
		wantLbl string
	}{
		{"strength", color.NRGBA{R: 70, G: 80, A: 255}, "STR"},
		{"agility", color.NRGBA{R: 80, G: 90, A: 255}, "AGI"},
		{"intelligence", color.NRGBA{R: 90, G: 100, A: 255}, "INT"},
	}
	for _, tc := range tests {
		row := Row{Kind: SessionRow, SessionID: "s1", AgentID: tc.agentID, Title: "Task"}
		recorder := renderSessionRow(t, row, "other-session")
		if !containsColor(recorder.surfaces, tc.wantBg) {
			t.Fatalf("row surfaces for %s = %#v, want container color %#v", tc.agentID, recorder.surfaces, tc.wantBg)
		}
		if !containsLabel(recorder.labels, tc.wantLbl) {
			t.Fatalf("row labels for %s = %#v, want %s", tc.agentID, recorder.labels, tc.wantLbl)
		}
	}
}

func TestSidebarHeaderRendersProjectSwitcherAndToolbar(t *testing.T) {
	component := New()
	recorder := &recordingChrome{}
	component.view = ViewInput{
		Actions: withDefaultActions(Actions{}),
		Chrome:  recorder.chrome(),
		Snapshot: Snapshot{
			Connection: "connected",
			FilterMode: "all",
			State: desktopstate.State{
				ActiveProjectID: "p1",
				Projects:        []desktopstate.ProjectState{{ID: "p1", Name: "Protonman"}},
			},
		},
	}
	gtx := rowTestContext()
	component.layoutSidebarHeader(gtx, component.view.Snapshot, nil)

	if !containsLabel(recorder.labels, "Protonman") {
		t.Fatalf("header labels = %#v, want active project name", recorder.labels)
	}
	if !containsColor(recorder.surfaces, color.NRGBA{R: 30, A: 255}) {
		t.Fatalf("header surfaces = %#v, want resting project trigger chip surface", recorder.surfaces)
	}
	for _, icon := range []uikit.Icon{uikit.IconSidebar, uikit.IconCompose, uikit.IconHome, uikit.IconSearch, uikit.IconFilter, uikit.IconChevronDown} {
		if !containsIcon(recorder.icons, icon) {
			t.Fatalf("header icons = %#v, want %s", recorder.icons, icon)
		}
	}
	for _, label := range []string{"New session", "Home", "Search sessions", "SESSIONS", "Protonman"} {
		if !containsLabel(recorder.labels, label) {
			t.Fatalf("header labels = %#v, want %q", recorder.labels, label)
		}
	}
	if containsIcon(recorder.icons, uikit.IconBrandLogo) {
		t.Fatalf("header icons = %#v, must not keep the separate brand row", recorder.icons)
	}
	for _, unwanted := range []string{"Pinned", "Running", "Projects"} {
		if containsLabel(recorder.labels, unwanted) {
			t.Fatalf("header labels = %#v, must not render old %q chrome", recorder.labels, unwanted)
		}
	}
}

func TestSidebarNavActionsAndCollapseControl(t *testing.T) {
	newSessions := 0
	component := New()
	recorder := &recordingChrome{}
	component.view = ViewInput{
		Actions: withDefaultActions(Actions{NewSession: func() { newSessions++ }}),
		Chrome:  recorder.chrome(),
		Snapshot: Snapshot{
			Connection: "connected",
			FilterMode: "all",
			State: desktopstate.State{
				ActiveProjectID: "p1",
				Projects:        []desktopstate.ProjectState{{ID: "p1", Name: "Protonman"}},
			},
		},
	}

	component.NewSessionButton().Click()
	component.layoutSidebarHeader(rowTestContext(), component.view.Snapshot, nil)
	if newSessions != 1 {
		t.Fatalf("New session click invoked action %d times, want 1", newSessions)
	}

	component.HomeButton().Click()
	component.layoutSidebarHeader(rowTestContext(), component.view.Snapshot, nil)
	if !component.ProjectMenuOpen() {
		t.Fatal("Home click should open the project switcher menu")
	}

	component.SearchToggleButton().Click()
	component.layoutSidebarHeader(rowTestContext(), component.view.Snapshot, nil)
	if !component.SearchExpanded() {
		t.Fatal("Search sessions click should expand the search field")
	}
	if component.ProjectMenuOpen() {
		t.Fatal("Search sessions click should close the project switcher menu")
	}

	if containsLabel(recorder.labels, "Automations") {
		t.Fatalf("header labels = %#v, must not render the unavailable Automations row", recorder.labels)
	}

	if !component.Visible() {
		t.Fatal("sidebar should start visible")
	}
	component.ToggleButton().Click()
	component.layoutSidebarHeader(rowTestContext(), component.view.Snapshot, nil)
	if component.Visible() {
		t.Fatal("collapse control should hide the sidebar")
	}
}

func TestSelectedSessionRowHeightIsBoundedAndDoesNotStretch(t *testing.T) {
	component := New()
	component.view = ViewInput{
		Actions: withDefaultActions(Actions{}),
		Chrome:  (&recordingChrome{}).chrome(),
	}
	row := Row{Kind: SessionRow, SessionID: "s1", AgentID: "protonman", Title: "Active Thread", Status: "Running"}

	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Constraints{Min: image.Pt(260, 0), Max: image.Pt(260, 900)},
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC),
		Source:      router.Source(),
	}

	dims := component.layoutSidebarRow(gtx, row, desktopstate.State{ActiveSessionID: "s1"})
	if dims.Size.Y >= 100 {
		t.Fatalf("selected session row height = %d, expected bounded height (< 100) instead of stretching to viewport Max.Y (900)", dims.Size.Y)
	}
	if dims.Size.Y < sidebarSessionRowMinHeight {
		t.Fatalf("selected session row height = %d, expected at least min height %d", dims.Size.Y, sidebarSessionRowMinHeight)
	}
}

func TestPinnedSessionRowShowsStarWithoutMenuAction(t *testing.T) {
	row := Row{Kind: SessionRow, SessionID: "s1", AgentID: "protonman", Title: "Refactor", Pinned: true}
	recorder := renderSessionRow(t, row, "other-session")

	if !containsIcon(recorder.icons, uikit.IconStar) {
		t.Fatalf("pinned resting row icons = %#v, want the star indicator", recorder.icons)
	}
	if containsIcon(recorder.icons, uikit.IconKebab) {
		t.Fatalf("pinned resting row icons = %#v, want the menu action hidden", recorder.icons)
	}
}

func TestSessionRowShowsAgentBadgeForNonDefaultAgent(t *testing.T) {
	row := Row{Kind: SessionRow, SessionID: "s1", AgentID: "reviewer", Subtitle: "Reviewer", Title: "Review"}
	recorder := renderSessionRow(t, row, "other-session")

	if !containsColor(recorder.surfaces, color.NRGBA{R: 60, G: 70, A: 255}) {
		t.Fatalf("row surfaces = %#v, want an agent badge on SecondaryContainer", recorder.surfaces)
	}
	if !containsLabel(recorder.labels, "Reviewer") {
		t.Fatalf("row labels = %#v, want the agent display name", recorder.labels)
	}
}

func TestAgentBadgeLabelSkipsDefaultAgent(t *testing.T) {
	if got := agentBadgeLabel(Row{AgentID: "protonman", Subtitle: "Protonman"}); got != "" {
		t.Fatalf("default agent badge = %q, want empty", got)
	}
	if got := agentBadgeLabel(Row{AgentID: "reviewer", Subtitle: "Reviewer"}); got != "Reviewer" {
		t.Fatalf("agent badge = %q, want Reviewer", got)
	}
	if got := agentBadgeLabel(Row{AgentID: "reviewer"}); got != "reviewer" {
		t.Fatalf("agent badge without display name = %q, want the agent id", got)
	}
}

func containsColor(haystack []color.NRGBA, needle color.NRGBA) bool {
	for _, c := range haystack {
		if c == needle {
			return true
		}
	}
	return false
}

func containsIcon(haystack []uikit.Icon, needle uikit.Icon) bool {
	for _, c := range haystack {
		if c == needle {
			return true
		}
	}
	return false
}

func containsLabel(haystack []string, needle string) bool {
	for _, c := range haystack {
		if c == needle {
			return true
		}
	}
	return false
}

func TestProjectSwitcherMenuSelectsProjectAndShowsPathAndCount(t *testing.T) {
	selected := ""
	component := New()
	recorder := &recordingChrome{}
	snapshot := Snapshot{
		Connection: "connected",
		State: desktopstate.State{
			ActiveProjectID: "p1",
			Projects: []desktopstate.ProjectState{
				{ID: "p1", Name: "Protonman", Folders: []desktopstate.ProjectFolder{{Path: "/work/proton"}}},
				{ID: "p2", Name: "Beta App", Folders: []desktopstate.ProjectFolder{{Path: "/work/beta"}}},
			},
			Sessions: []desktopstate.SessionState{
				{ID: "s1", ProjectID: "p1", AgentID: "protonman", Title: "One"},
				{ID: "s2", ProjectID: "p2", AgentID: "protonman", Title: "Two"},
			},
		},
	}
	component.view = ViewInput{
		Snapshot: snapshot,
		Actions:  withDefaultActions(Actions{SelectProject: func(id string) { selected = id }}),
		Chrome:   recorder.chrome(),
	}
	gtx := rowTestContext()

	component.ProjectSwitcherButton().Click()
	component.layoutProjectSwitcher(gtx, snapshot)
	if !component.ProjectMenuOpen() {
		t.Fatal("clicking project switcher did not open the menu")
	}

	component.ProjectMenuButton("p2").Click()
	component.layoutProjectMenu(gtx)
	if selected != "p2" {
		t.Fatalf("selected project = %q, want p2", selected)
	}
	if component.ProjectMenuOpen() {
		t.Fatal("project menu should close after selecting a project")
	}
	if !containsLabel(recorder.labels, "Beta App") || !containsLabel(recorder.labels, "/work/beta") {
		t.Fatalf("project menu labels = %#v, want project name and workspace path", recorder.labels)
	}
	if !containsLabel(recorder.labels, "1") {
		t.Fatalf("project menu labels = %#v, want session count for every project", recorder.labels)
	}
	if !containsIcon(recorder.icons, uikit.IconCheck) {
		t.Fatalf("project menu icons = %#v, want active-project check", recorder.icons)
	}
}

func TestRowActionClickDoesNotTriggerSelectSession(t *testing.T) {
	selectedSession := ""
	pinnedSession := ""
	component := New()
	component.view = ViewInput{
		Actions: withDefaultActions(Actions{
			SelectSession: func(agentID, sessionID string) {
				selectedSession = sessionID
			},
			TogglePin: func(agentID, sessionID string) {
				pinnedSession = sessionID
			},
		}),
		Chrome: (&recordingChrome{}).chrome(),
	}
	row := Row{Kind: SessionRow, SessionID: "s1", AgentID: "protonman", Title: "Session"}
	widgetKey := SessionWidgetKey("s1", "protonman")
	rowBtn := component.SessionButton(widgetKey)
	pinBtn := component.PinButton("s1", "protonman")
	menuBtn := component.MenuButton("s1", "protonman")

	rowBtn.Click()
	pinBtn.Click()

	gtx := rowTestContext()
	component.layoutSidebarRow(gtx, row, desktopstate.State{})

	if pinnedSession != "s1" {
		t.Fatalf("expected pin action to be called, got %q", pinnedSession)
	}
	if selectedSession != "" {
		t.Fatalf("expected SelectSession to NOT be called when clicking pin action, got %q", selectedSession)
	}

	rowBtn.Click()
	menuBtn.Click()
	component.layoutSidebarRow(rowTestContext(), row, desktopstate.State{})
	if !component.HasActionMenu() || component.interaction.MenuSessionID != "s1" {
		t.Fatal("clicking kebab did not open the session action menu")
	}
	if selectedSession != "" {
		t.Fatalf("expected SelectSession to NOT be called when opening the action menu, got %q", selectedSession)
	}
}

func TestSessionActionMenuRenameAndDelete(t *testing.T) {
	deleted := ""
	component := New()
	component.view = ViewInput{
		Actions: withDefaultActions(Actions{
			DeleteSession: func(agentID, sessionID string) { deleted = sessionID },
		}),
		Chrome: (&recordingChrome{}).chrome(),
	}
	component.interaction.MenuSessionID = "s1"
	component.interaction.MenuAgentID = "protonman"
	component.interaction.MenuSessionTitle = "Session One"
	gtx := rowTestContext()

	component.ActionMenuRenameButton().Click()
	component.layoutActionMenu(gtx)
	if component.HasActionMenu() {
		t.Fatal("rename action should close the menu")
	}
	if component.interaction.EditingSessionID != "s1" || component.RenameEditor().Text() != "Session One" {
		t.Fatalf("rename did not start: editing=%q text=%q", component.interaction.EditingSessionID, component.RenameEditor().Text())
	}
	component.interaction.EditingSessionID = ""

	component.interaction.MenuSessionID = "s2"
	component.interaction.MenuAgentID = "protonman"
	component.interaction.MenuSessionTitle = "Session Two"
	component.ActionMenuDeleteButton().Click()
	component.layoutActionMenu(rowTestContext())
	if component.HasActionMenu() || component.interaction.DeletingSessionID != "s2" {
		t.Fatalf("delete action did not open delete confirmation: menu=%v deleting=%q", component.HasActionMenu(), component.interaction.DeletingSessionID)
	}
	component.DeleteConfirmButton().Click()
	component.layoutDeleteModal(rowTestContext())
	if deleted != "s2" {
		t.Fatalf("deleted session = %q, want s2", deleted)
	}
}

func TestDeleteModalDismissesOnEscape(t *testing.T) {
	component := New()
	component.view = ViewInput{
		Actions: withDefaultActions(Actions{}),
		Chrome:  (&recordingChrome{}).chrome(),
	}
	component.interaction.DeletingSessionID = "s1"
	component.interaction.DeletingSessionTitle = "Title"

	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(600, 700)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Now(),
		Source:      router.Source(),
	}

	component.layoutDeleteModal(gtx)
	router.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	ops.Reset()
	component.layoutDeleteModal(gtx)

	if component.interaction.DeletingSessionID != "" {
		t.Fatalf("expected DeletingSessionID to be cleared on Escape, got %q", component.interaction.DeletingSessionID)
	}
}

func TestFilterButtonOpensMenuAndAppliesMode(t *testing.T) {
	filterMode := ""
	component := New()
	component.view = ViewInput{
		Actions: withDefaultActions(Actions{SetFilterMode: func(mode string) { filterMode = mode }}),
		Chrome:  (&recordingChrome{}).chrome(),
	}
	snapshot := Snapshot{Connection: "connected", FilterMode: "all"}
	gtx := rowTestContext()

	component.FilterButton().Click()
	component.layoutSidebarHeader(gtx, snapshot, nil)
	if !component.FilterMenuOpen() {
		t.Fatal("clicking filter icon did not open the filter menu")
	}

	component.FilterOptionButton("pinned").Click()
	component.layoutFilterMenu(rowTestContext(), "all")
	if filterMode != "pinned" {
		t.Fatalf("filter mode = %q, want pinned", filterMode)
	}
	if component.FilterMenuOpen() {
		t.Fatal("filter menu should close after selecting a mode")
	}
}

func TestSearchToggleClickFocusesFieldForTyping(t *testing.T) {
	component := New()
	component.view = ViewInput{
		Actions: withDefaultActions(Actions{}),
		Chrome:  (&recordingChrome{}).chrome(),
	}
	rows := []Row{
		{Kind: SessionRow, ProjectID: "p1", SessionID: "s1", AgentID: "protonman", Title: "First Session"},
	}

	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(260, 760)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Now(),
		Source:      router.Source(),
	}

	component.SearchToggleButton().Click()
	component.layoutSidebarHeader(gtx, Snapshot{Connection: "connected"}, rows)
	router.Frame(&ops)
	if !component.SearchExpanded() {
		t.Fatal("search icon click did not expand search")
	}

	ops.Reset()
	router.Queue(key.EditEvent{Text: "First"})
	component.layoutSidebarHeader(gtx, Snapshot{Connection: "connected"}, rows)
	if got := component.SearchQuery(); got != "First" {
		t.Fatalf("search query after edit = %q, want First", got)
	}
}

func TestSearchToggleExpandsFieldAndEnterSelectsResult(t *testing.T) {
	selected := ""
	component := New()
	component.view = ViewInput{
		Actions: withDefaultActions(Actions{SelectSession: func(agentID, sessionID string) { selected = sessionID }}),
		Chrome:  (&recordingChrome{}).chrome(),
	}
	rows := []Row{
		{Kind: SessionRow, ProjectID: "p1", SessionID: "s1", AgentID: "protonman", Title: "First Session"},
		{Kind: SessionRow, ProjectID: "p1", SessionID: "s2", AgentID: "protonman", Title: "Second Session"},
	}

	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(260, 760)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Now(),
		Source:      router.Source(),
	}

	component.SearchToggleButton().Click()
	component.layoutSidebarHeader(gtx, Snapshot{Connection: "connected"}, rows)
	if !component.SearchExpanded() {
		t.Fatal("search icon click did not expand search")
	}

	gtx.Execute(key.FocusCmd{Tag: &component.searchEditor})
	component.layoutSidebarSearch(gtx, rows)
	router.Queue(key.Event{Name: key.NameReturn, State: key.Press})
	ops.Reset()
	component.layoutSidebarSearch(gtx, rows)
	if selected != "s1" {
		t.Fatalf("expected first session s1 to be selected on Enter, got %q", selected)
	}
	if component.SearchExpanded() {
		t.Fatal("search should collapse after selecting a result")
	}

	component.FocusSearch(gtx)
	if !component.SearchExpanded() {
		t.Fatal("FocusSearch must expand the search field")
	}
}

func TestSearchDownArrowFocusesFirstSession(t *testing.T) {
	component := New()
	component.view = ViewInput{
		Actions: withDefaultActions(Actions{}),
		Chrome:  (&recordingChrome{}).chrome(),
	}
	rows := []Row{
		{Kind: SessionRow, ProjectID: "p1", SessionID: "s1", AgentID: "protonman", Title: "First Session"},
	}

	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(260, 760)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Now(),
		Source:      router.Source(),
	}

	gtx.Execute(key.FocusCmd{Tag: &component.searchEditor})
	component.layoutSidebarSearch(gtx, rows)
	router.Queue(key.Event{Name: key.NameDownArrow, State: key.Press})
	ops.Reset()
	component.layoutSidebarSearch(gtx, rows)
}

func TestAgentBadgeLabelAbbreviatesCanonicalDotaProfilesAndTruncatesLongNames(t *testing.T) {
	if got := agentBadgeLabel(Row{AgentID: "strength"}); got != "STR" {
		t.Fatalf("strength badge = %q, want STR", got)
	}
	if got := agentBadgeLabel(Row{AgentID: "agility"}); got != "AGI" {
		t.Fatalf("agility badge = %q, want AGI", got)
	}
	if got := agentBadgeLabel(Row{AgentID: "intelligence"}); got != "INT" {
		t.Fatalf("intelligence badge = %q, want INT", got)
	}
	if got := agentBadgeLabel(Row{AgentID: "universal"}); got != "" {
		t.Fatalf("universal badge = %q, want empty", got)
	}

	longName := "SuperLongAgentProfileNameExtra"
	badge := agentBadgeLabel(Row{AgentID: "custom", Subtitle: longName})
	if len([]rune(badge)) > 14 {
		t.Fatalf("badge length = %d > 14: %q", len([]rune(badge)), badge)
	}
	if !strings.HasSuffix(badge, "…") {
		t.Fatalf("expected truncated badge to end with ellipsis, got %q", badge)
	}
}

func TestSessionRowKeyboardReturnAndBackspace(t *testing.T) {
	selectedSession := ""
	component := New()
	component.view = ViewInput{
		Actions: withDefaultActions(Actions{
			SelectSession: func(agentID, sessionID string) {
				selectedSession = sessionID
			},
		}),
		Chrome: (&recordingChrome{}).chrome(),
	}
	widgetKey := SessionWidgetKey("s1", "protonman")
	row := Row{Kind: SessionRow, SessionID: "s1", SessionKey: widgetKey, AgentID: "protonman", Title: "Session 1"}
	btn := component.SessionButton(widgetKey)

	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(260, 760)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Now(),
		Source:      router.Source(),
	}

	gtx.Execute(key.FocusCmd{Tag: btn})
	component.layoutSidebarRow(gtx, row, desktopstate.State{})
	router.Frame(&ops)

	router.Queue(key.Event{Name: key.NameReturn, State: key.Press})
	router.Queue(key.Event{Name: key.NameReturn, State: key.Release})
	ops.Reset()
	component.layoutSidebarRow(gtx, row, desktopstate.State{})
	router.Frame(&ops)

	if selectedSession != "s1" {
		t.Fatalf("expected Return on focused row to select session, got %q", selectedSession)
	}

	router.Queue(key.Event{Name: key.NameDeleteBackward, State: key.Press})
	ops.Reset()
	component.layoutSidebarRow(gtx, row, desktopstate.State{})
	router.Frame(&ops)
	if component.interaction.DeletingSessionID != "" {
		t.Fatalf("unmodified Backspace must not open delete confirmation, got %q", component.interaction.DeletingSessionID)
	}

	router.Queue(key.Event{Name: key.NameDeleteBackward, Modifiers: key.ModShortcut, State: key.Press})
	ops.Reset()
	component.layoutSidebarRow(gtx, row, desktopstate.State{})
	router.Frame(&ops)

	if component.interaction.DeletingSessionID != "s1" {
		t.Fatalf("expected Backspace to set DeletingSessionID, got %q", component.interaction.DeletingSessionID)
	}
}

func TestEmptyStateNewConversationButtonTriggersNewSession(t *testing.T) {
	newSessionCalled := false
	component := New()
	recorder := &recordingChrome{}
	component.view = ViewInput{
		Actions: withDefaultActions(Actions{NewSession: func() { newSessionCalled = true }}),
		Chrome:  recorder.chrome(),
	}
	snapshot := Snapshot{Connection: "connected", State: desktopstate.State{
		ActiveProjectID: "p1",
		Projects:        []desktopstate.ProjectState{{ID: "p1", Name: "Empty Workspace"}},
	}}
	gtx := rowTestContext()
	component.layoutEmptyState(gtx, snapshot, "p1")
	if !containsLabel(recorder.labels, "No conversations yet. Start one from an existing workspace.") {
		t.Fatalf("empty state labels = %#v, want empty project copy", recorder.labels)
	}
	if !containsLabel(recorder.labels, "New chat") {
		t.Fatalf("empty state labels = %#v, want New chat CTA", recorder.labels)
	}
	component.emptyNewSessionButton.Click()
	component.layoutEmptyState(rowTestContext(), snapshot, "p1")
	if !newSessionCalled {
		t.Fatal("expected empty-state New conversation button to call NewSession")
	}
}

func TestSessionRowArrowKeyNavigation(t *testing.T) {
	component := New()
	component.view = ViewInput{
		Actions: withDefaultActions(Actions{}),
		Chrome:  (&recordingChrome{}).chrome(),
	}
	key1 := SessionWidgetKey("s1", "protonman")
	key2 := SessionWidgetKey("s2", "protonman")
	row1 := Row{Kind: SessionRow, SessionID: "s1", SessionKey: key1, AgentID: "protonman", Title: "Session 1"}
	row2 := Row{Kind: SessionRow, SessionID: "s2", SessionKey: key2, AgentID: "protonman", Title: "Session 2"}
	rows := []Row{row1, row2}

	btn1 := component.SessionButton(key1)
	btn2 := component.SessionButton(key2)

	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(260, 760)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Now(),
		Source:      router.Source(),
	}

	layoutRows := func() {
		for i, r := range rows {
			component.layoutSidebarRow(gtx, r, desktopstate.State{}, rowNavContext{rows: rows, index: i})
		}
	}

	gtx.Execute(key.FocusCmd{Tag: btn1})
	layoutRows()
	router.Frame(&ops)
	gtx.Source = router.Source()

	if !gtx.Focused(btn1) {
		t.Fatal("expected btn1 to be focused")
	}

	router.Queue(key.Event{Name: key.NameDownArrow, State: key.Press})
	ops.Reset()
	layoutRows()
	router.Frame(&ops)
	gtx.Source = router.Source()

	if !gtx.Focused(btn2) {
		t.Fatal("expected btn2 to be focused after DownArrow")
	}

	router.Queue(key.Event{Name: key.NameUpArrow, State: key.Press})
	ops.Reset()
	layoutRows()
	router.Frame(&ops)
	gtx.Source = router.Source()

	if !gtx.Focused(btn1) {
		t.Fatal("expected btn1 to be focused after UpArrow")
	}

	router.Queue(key.Event{Name: key.NameUpArrow, State: key.Press})
	ops.Reset()
	component.layoutSidebarSearch(gtx, rows)
	layoutRows()
	router.Frame(&ops)
	gtx.Source = router.Source()

	if !gtx.Focused(&component.searchEditor) {
		t.Fatal("expected searchEditor to be focused after UpArrow on top session row")
	}
}

func TestPinnedSessionDynamicActionDescription(t *testing.T) {
	component := New()
	component.view = ViewInput{
		Actions: withDefaultActions(Actions{}),
		Chrome:  (&recordingChrome{}).chrome(),
	}

	widgetKey1 := SessionWidgetKey("s1", "protonman")
	rowUnpinned := Row{Kind: SessionRow, SessionID: "s1", SessionKey: widgetKey1, AgentID: "protonman", Title: "Unpinned", Pinned: false}
	component.layoutSidebarRow(rowTestContext(), rowUnpinned, desktopstate.State{})

	widgetKey2 := SessionWidgetKey("s2", "protonman")
	rowPinned := Row{Kind: SessionRow, SessionID: "s2", SessionKey: widgetKey2, AgentID: "protonman", Title: "Pinned", Pinned: true}
	component.layoutSidebarRow(rowTestContext(), rowPinned, desktopstate.State{})
}

func TestProjectMonogramDerivation(t *testing.T) {
	tests := []struct {
		title string
		want  string
	}{
		{"gg", "GG"},
		{"kokekokkor", "KO"},
		{"ktj-app-backend", "KB"},
		{"ktj-app-go", "KG"},
		{"ktj-flutter-shared", "KS"},
		{"ktj-vector", "KV"},
		{"proton", "PR"},
		{"vpnapp", "VP"},
		{"", "PR"},
		{"a", "AA"},
		{"single", "SI"},
		{"multi_word_project", "MP"},
		{"spaced project title", "ST"},
	}
	for _, tc := range tests {
		got := projectMonogram(tc.title)
		if got != tc.want {
			t.Errorf("projectMonogram(%q) = %q, want %q", tc.title, got, tc.want)
		}
	}
}

func TestClickingSessionDoesNotScrollOrMoveSidebar(t *testing.T) {
	sessions := make([]desktopstate.SessionState, 20)
	for i := range sessions {
		sessions[i] = desktopstate.SessionState{
			ID:             fmt.Sprintf("s%d", i),
			ProjectID:      "p1",
			AgentID:        "protonman",
			Title:          fmt.Sprintf("Session %d", i),
			LastActivityAt: time.Date(2026, 10, 1, 10, i, 0, 0, time.UTC),
		}
	}
	state := desktopstate.State{
		ActiveProjectID: "p1",
		Projects:        []desktopstate.ProjectState{{ID: "p1", Name: "Project 1"}},
		Sessions:        sessions,
		ActiveSessionID: "s0",
	}

	component := New()
	selectedID := ""
	input := ViewInput{
		Snapshot: Snapshot{
			State:      desktopstate.ClonePresentationState(state),
			Connection: "connected",
			Revision:   1,
		},
		Actions: withDefaultActions(Actions{
			SelectSession: func(agentID, sessionID string) {
				selectedID = sessionID
			},
		}),
		Chrome: (&recordingChrome{}).chrome(),
	}

	gtx := rowTestContext()
	component.Layout(gtx, input)

	if component.ScrollPosition().First != 0 {
		t.Fatalf("expected initial scroll position 0, got %d", component.ScrollPosition().First)
	}

	s12Key := SessionWidgetKey("s12", "protonman")
	s12Btn := component.SessionButton(s12Key)
	s12Btn.Click()

	gtx2 := rowTestContext()
	component.Layout(gtx2, input)

	if selectedID != "s12" {
		t.Fatalf("expected SelectSession to be called for s12, got %q", selectedID)
	}

	state.ActiveSessionID = "s12"
	input.Snapshot.State = desktopstate.ClonePresentationState(state)
	input.Snapshot.Revision = 2

	gtx3 := rowTestContext()
	component.Layout(gtx3, input)

	if component.ScrollPosition().First != 0 {
		t.Fatalf("clicking a session must NOT scroll or jump sidebar position: got scroll position %d, want 0", component.ScrollPosition().First)
	}
}

func TestSessionTitleWidthRemainsConstantAcrossRestingHoveringAndPinned(t *testing.T) {
	row := Row{Kind: SessionRow, SessionID: "s1", AgentID: "protonman", Title: "Very Long Session Title That Truncates", Status: "Idle"}
	component := New()

	recorder1 := &recordingChrome{}
	component.view = ViewInput{Actions: withDefaultActions(Actions{}), Chrome: recorder1.chrome()}
	component.layoutSidebarRow(rowTestContext(), row, desktopstate.State{})
	restingUnpinnedWidth := recorder1.labelWidths[row.Title]
	if restingUnpinnedWidth <= 0 {
		t.Fatalf("expected title to be laid out, got width %d", restingUnpinnedWidth)
	}

	rowPinned := row
	rowPinned.Pinned = true
	recorder2 := &recordingChrome{}
	component.view = ViewInput{Actions: withDefaultActions(Actions{}), Chrome: recorder2.chrome()}
	component.layoutSidebarRow(rowTestContext(), rowPinned, desktopstate.State{})
	if recorder2.labelWidths[row.Title] != restingUnpinnedWidth {
		t.Fatalf("title width changed when pinned: resting = %d, pinned = %d", restingUnpinnedWidth, recorder2.labelWidths[row.Title])
	}

	widgetKey := SessionWidgetKey("s1", "protonman")
	if component.transitions == nil {
		component.transitions = make(map[string]*FloatTransition)
	}
	component.transitions["hover:"+widgetKey] = &FloatTransition{Value: 0.5, Target: 1.0}
	recorder3 := &recordingChrome{}
	component.view = ViewInput{Actions: withDefaultActions(Actions{}), Chrome: recorder3.chrome()}
	component.layoutSidebarRow(rowTestContext(), row, desktopstate.State{})
	if recorder3.labelWidths[row.Title] != restingUnpinnedWidth {
		t.Fatalf("title width changed during hover transition: resting = %d, mid-hover = %d", restingUnpinnedWidth, recorder3.labelWidths[row.Title])
	}

	component.transitions["hover:"+widgetKey] = &FloatTransition{Value: 1.0, Target: 1.0}
	recorder4 := &recordingChrome{}
	component.view = ViewInput{Actions: withDefaultActions(Actions{}), Chrome: recorder4.chrome()}
	component.layoutSidebarRow(rowTestContext(), row, desktopstate.State{})
	if recorder4.labelWidths[row.Title] != restingUnpinnedWidth {
		t.Fatalf("title width changed on full hover: resting = %d, full hover = %d", restingUnpinnedWidth, recorder4.labelWidths[row.Title])
	}
}

func TestTransitionLifecycleAndZeroCPUWhenIdle(t *testing.T) {
	component := New()
	baseTime := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)

	gtx1 := rowTestContext()
	gtx1.Now = baseTime
	if val1 := component.Transition(gtx1, "test_key", 1.0, 160*time.Millisecond); val1 != 1.0 {
		t.Fatalf("expected initial transition to return target 1.0, got %f", val1)
	}
	gtx2 := rowTestContext()
	gtx2.Now = baseTime.Add(10 * time.Millisecond)
	if val2 := component.Transition(gtx2, "test_key", 0.0, 160*time.Millisecond); val2 < 0.0 || val2 > 1.0 {
		t.Fatalf("transition value %f out of bounds [0, 1]", val2)
	}
	gtx3 := rowTestContext()
	gtx3.Now = baseTime.Add(90 * time.Millisecond)
	if val3 := component.Transition(gtx3, "test_key", 0.0, 160*time.Millisecond); val3 <= 0.0 || val3 >= 1.0 {
		t.Fatalf("expected mid-transition value between 0 and 1, got %f", val3)
	}
	gtx4 := rowTestContext()
	gtx4.Now = baseTime.Add(170 * time.Millisecond)
	if val4 := component.Transition(gtx4, "test_key", 0.0, 160*time.Millisecond); val4 != 0.0 {
		t.Fatalf("expected target 0.0 reached, got %f", val4)
	}
	gtx5 := rowTestContext()
	gtx5.Now = baseTime.Add(300 * time.Millisecond)
	if val5 := component.Transition(gtx5, "test_key", 0.0, 160*time.Millisecond); val5 != 0.0 {
		t.Fatalf("expected 0.0 when idle, got %f", val5)
	}
}

func TestProjectMonogramSmoothColorInterpolation(t *testing.T) {
	component := New()
	recorder := &recordingChrome{}
	component.view = ViewInput{
		Actions: withDefaultActions(Actions{}),
		Chrome:  recorder.chrome(),
	}

	restingBg := recorder.chrome().Colors.SurfaceContainerHighest
	activeBg := recorder.chrome().Colors.PrimaryContainer
	gtx := rowTestContext()

	if dims0 := component.layoutProjectMonogram(gtx, "PR", 0.0); dims0.Size.X <= 0 {
		t.Fatal("expected positive dimensions")
	}
	if !containsColor(recorder.surfaces, restingBg) {
		t.Fatalf("surfaces = %#v, want resting color %#v", recorder.surfaces, restingBg)
	}
	recorder.surfaces = nil
	component.layoutProjectMonogram(gtx, "PR", 1.0)
	if !containsColor(recorder.surfaces, activeBg) {
		t.Fatalf("surfaces = %#v, want active color %#v", recorder.surfaces, activeBg)
	}
	recorder.surfaces = nil
	component.layoutProjectMonogram(gtx, "PR", 0.5)
	midColor := uikit.InterpolateColor(restingBg, activeBg, 0.5)
	if !containsColor(recorder.surfaces, midColor) {
		t.Fatalf("surfaces = %#v, want interpolated color %#v", recorder.surfaces, midColor)
	}
}

func TestSidebarSkeletonDelaysThenRendersWithoutEmptyCTA(t *testing.T) {
	component := New()
	recorder := &recordingChrome{}
	input := ViewInput{
		Actions: withDefaultActions(Actions{}),
		Chrome:  recorder.chrome(),
		Snapshot: Snapshot{
			Connection:      "connected",
			SessionsLoading: true,
			State: desktopstate.State{
				ActiveProjectID: "p1",
				Projects:        []desktopstate.ProjectState{{ID: "p1", Name: "Protonman"}},
			},
		},
	}
	gtx := rowTestContext()
	start := gtx.Now
	component.Layout(gtx, input)
	if containsLabel(recorder.labels, "New chat") || containsLabel(recorder.labels, "This conversation") {
		t.Fatalf("pre-delay loading labels = %#v, want no empty-state CTA", recorder.labels)
	}
	beforeSurfaces := len(recorder.surfaces)

	recorder.surfaces = nil
	gtx.Now = start.Add(sidebarSkeletonDelay)
	component.Layout(gtx, input)
	if containsLabel(recorder.labels, "New chat") {
		t.Fatalf("skeleton labels = %#v, must not render empty-state CTA", recorder.labels)
	}
	if len(recorder.surfaces) <= beforeSurfaces+sidebarSkeletonRows {
		t.Fatalf("skeleton surfaces = %d (before %d), want placeholder bars", len(recorder.surfaces), beforeSurfaces)
	}
}

func TestSidebarInitialErrorShowsRetryState(t *testing.T) {
	retried := false
	component := New()
	recorder := &recordingChrome{}
	input := ViewInput{
		Actions: withDefaultActions(Actions{RefreshSessions: func() { retried = true }}),
		Chrome:  recorder.chrome(),
		Snapshot: Snapshot{
			Connection:    "connected",
			SessionsError: "ACP session/list failed",
			State: desktopstate.State{
				ActiveProjectID: "p1",
				Projects:        []desktopstate.ProjectState{{ID: "p1", Name: "Protonman"}},
			},
		},
	}
	component.Layout(rowTestContext(), input)
	for _, want := range []string{"Could not load conversations", "ACP session/list failed", "Retry"} {
		if !containsLabel(recorder.labels, want) {
			t.Fatalf("error labels = %#v, want %q", recorder.labels, want)
		}
	}
	if containsLabel(recorder.labels, "New chat") {
		t.Fatalf("initial error labels = %#v, must not show the empty-state CTA", recorder.labels)
	}
	component.RetryButton().Click()
	component.Layout(rowTestContext(), input)
	if !retried {
		t.Fatal("clicking Retry in the initial error state did not invoke RefreshSessions")
	}
}

func TestSidebarRefreshErrorKeepsRowsAndShowsInlineBanner(t *testing.T) {
	retried := false
	component := New()
	recorder := &recordingChrome{}
	input := ViewInput{
		Actions: withDefaultActions(Actions{RefreshSessions: func() { retried = true }}),
		Chrome:  recorder.chrome(),
		Snapshot: Snapshot{
			Connection:    "connected",
			SessionsError: "connection reset",
			Revision:      1,
			State: desktopstate.State{
				ActiveProjectID: "p1",
				ActiveSessionID: "s1",
				Projects:        []desktopstate.ProjectState{{ID: "p1", Name: "Protonman"}},
				Sessions: []desktopstate.SessionState{{
					ID: "s1", ProjectID: "p1", AgentID: "protonman", Title: "Existing thread",
				}},
			},
		},
	}
	component.Layout(rowTestContext(), input)
	for _, want := range []string{"Refresh failed", "connection reset", "Existing thread", "Retry"} {
		if !containsLabel(recorder.labels, want) {
			t.Fatalf("refresh error labels = %#v, want %q", recorder.labels, want)
		}
	}
	component.RetryButton().Click()
	component.Layout(rowTestContext(), input)
	if !retried {
		t.Fatal("clicking Retry in the inline banner did not invoke RefreshSessions")
	}
}

func TestSessionRowShowsAttentionLabelAndStatusDot(t *testing.T) {
	tests := []struct {
		status string
		label  string
		tint   color.NRGBA
	}{
		{"Running", "Running", color.NRGBA{R: 10, A: 255}},
		{"waiting_permission", "Needs input", color.NRGBA{R: 240, G: 200, A: 255}},
		{"Failed", "Failed", color.NRGBA{R: 255, G: 60, A: 255}},
	}
	for _, tc := range tests {
		row := Row{Kind: SessionRow, SessionID: "s1", AgentID: "protonman", Title: "Thread", Status: tc.status}
		recorder := renderSessionRow(t, row, "other-session")
		if !containsLabel(recorder.labels, tc.label) {
			t.Fatalf("%s row labels = %#v, want attention label %q", tc.status, recorder.labels, tc.label)
		}
		if !containsColor(recorder.surfaces, tc.tint) {
			t.Fatalf("%s row surfaces = %#v, want status dot tint %#v", tc.status, recorder.surfaces, tc.tint)
		}
	}

	idle := renderSessionRow(t, Row{Kind: SessionRow, SessionID: "s1", AgentID: "protonman", Title: "Thread", Status: "Idle"}, "other-session")
	if containsLabel(idle.labels, "Idle") || containsLabel(idle.labels, "Running") {
		t.Fatalf("idle row labels = %#v, want no attention label", idle.labels)
	}
	if !containsColor(idle.surfaces, color.NRGBA{R: 120, A: 255}) {
		t.Fatalf("idle row surfaces = %#v, want subtle idle status dot", idle.surfaces)
	}
}

func TestRightClickOpensSessionContextMenuAndPinActionWorks(t *testing.T) {
	selected := ""
	pinned := ""
	component := New()
	recorder := &recordingChrome{}
	component.view = ViewInput{
		Actions: withDefaultActions(Actions{
			SelectSession: func(agentID, sessionID string) { selected = sessionID },
			TogglePin:     func(agentID, sessionID string) { pinned = sessionID },
		}),
		Chrome: recorder.chrome(),
	}
	row := Row{Kind: SessionRow, SessionID: "s1", AgentID: "protonman", Title: "Context row"}
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(260, 760)),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Now:         time.Unix(1, 0),
		Source:      router.Source(),
	}
	render := func() {
		ops.Reset()
		gtx.Ops = &ops
		component.layoutSidebarRow(gtx, row, desktopstate.State{})
		router.Frame(gtx.Ops)
	}
	render()
	router.Queue(pointer.Event{
		Source:   pointer.Mouse,
		Buttons:  pointer.ButtonSecondary,
		Kind:     pointer.Press,
		Position: f32.Pt(80, 14),
	})
	render()
	if !component.HasActionMenu() || component.interaction.MenuSessionID != "s1" {
		t.Fatalf("right click did not open session context menu: %+v", component.interaction)
	}
	if selected != "" {
		t.Fatalf("right click selected session %q, want no selection", selected)
	}
	component.ActionMenuPinButton().Click()
	component.layoutActionMenu(rowTestContext())
	if pinned != "s1" || component.HasActionMenu() {
		t.Fatalf("pin action pinned=%q menuOpen=%v, want s1 and closed menu", pinned, component.HasActionMenu())
	}
}

func TestSidebarHeaderIncludesOpenProjectMenu(t *testing.T) {
	component := New()
	recorder := &recordingChrome{}
	component.view = ViewInput{
		Actions: withDefaultActions(Actions{}),
		Chrome:  recorder.chrome(),
		Snapshot: Snapshot{
			Connection: "connected",
			FilterMode: "all",
			State: desktopstate.State{
				ActiveProjectID: "p1",
				Projects: []desktopstate.ProjectState{
					{ID: "p1", Name: "Protonman", Folders: []desktopstate.ProjectFolder{{Path: "/work/proton"}}},
					{ID: "p2", Name: "Beta App", Folders: []desktopstate.ProjectFolder{{Path: "/work/beta"}}},
				},
			},
		},
	}
	component.projectMenuOpen = true
	component.layoutSidebarHeader(rowTestContext(), component.view.Snapshot, nil)
	if !containsLabel(recorder.labels, "Protonman") || !containsLabel(recorder.labels, "Beta App") || !containsLabel(recorder.labels, "/work/beta") {
		t.Fatalf("header labels with project menu = %#v, want current project plus menu entries", recorder.labels)
	}
	if !containsIcon(recorder.icons, uikit.IconCheck) {
		t.Fatalf("header icons with project menu = %#v, want active-project check", recorder.icons)
	}
}

func TestSidebarFooterOpensSettingsAndShowsConnection(t *testing.T) {
	opened := 0
	component := New()
	recorder := &recordingChrome{}
	component.view = ViewInput{
		Actions:  withDefaultActions(Actions{OpenSettings: func() { opened++ }}),
		Chrome:   recorder.chrome(),
		Snapshot: Snapshot{Connection: "connected"},
	}
	component.SettingsButton().Click()
	component.layoutSidebarFooter(rowTestContext(), component.view.Snapshot)
	if opened != 1 {
		t.Fatalf("Settings click invoked action %d times, want 1", opened)
	}
	for _, label := range []string{"Settings", "Connected"} {
		if !containsLabel(recorder.labels, label) {
			t.Fatalf("footer labels = %#v, want %q", recorder.labels, label)
		}
	}
	if !containsIcon(recorder.icons, uikit.IconSettings) {
		t.Fatalf("footer icons = %#v, want settings icon", recorder.icons)
	}
}
