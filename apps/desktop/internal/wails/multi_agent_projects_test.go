//go:build desktop_wails

package wailsdesktop

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

func newMultiAgentFixture(t *testing.T) (*fakeController, *uiState, http.Handler) {
	t.Helper()
	ctrl := newFakeController()
	ctrl.snap.SelectedAgentID = controller.ProtonmanAgentID
	ctrl.snap.CLIAgents = []controller.CLIAgentSnapshot{
		{
			ID:          controller.ProtonmanAgentID,
			DisplayName: "Protonman",
			Kind:        "builtin",
			Transport:   "builtin",
			Installed:   true,
			Enabled:     true,
			AutoStart:   true,
			State:       "connected",
		},
		{
			ID:          controller.AntigravityAgentID,
			DisplayName: "Antigravity",
			Kind:        "cli",
			Transport:   "native",
			Installed:   true,
			Enabled:     true,
			State:       "connected",
		},
	}
	ctrl.snap.State.ActiveProjectID = "workspace:/work/app"
	ctrl.snap.State.ActiveSessionID = "s-pro-app"
	ctrl.snap.State.ActiveAgentID = controller.ProtonmanAgentID
	ctrl.snap.State.Projects = []desktopstate.ProjectState{
		{
			ID:             "workspace:/work/app",
			Name:           "app",
			WorkspaceKey:   "abcdef0123456789",
			DefaultAgentID: controller.ProtonmanAgentID,
			AgentIDs:       []string{controller.ProtonmanAgentID, "antigravity"},
			Folders:        []desktopstate.ProjectFolder{{Path: "/work/app", Primary: true, Available: true}},
		},
		{
			ID:             "workspace:/personal/app",
			Name:           "app",
			WorkspaceKey:   "workspace:/personal/app",
			DefaultAgentID: "antigravity",
			AgentIDs:       []string{"antigravity"},
			Folders:        []desktopstate.ProjectFolder{{Path: "/personal/app", Primary: true, Available: true}},
		},
		{
			ID:             "workspace:/work/only-pro",
			Name:           "only-pro",
			WorkspaceKey:   "workspace:/work/only-pro",
			DefaultAgentID: controller.ProtonmanAgentID,
			AgentIDs:       []string{controller.ProtonmanAgentID},
			Folders:        []desktopstate.ProjectFolder{{Path: "/work/only-pro", Primary: true, Available: true}},
		},
		{
			ID:             controller.UnscopedProjectID,
			Name:           controller.UnscopedProjectName,
			WorkspaceKey:   controller.UnscopedProjectID,
			DefaultAgentID: "antigravity",
			AgentIDs:       []string{"antigravity"},
		},
	}
	now := time.Now().UTC()
	ctrl.snap.State.Sessions = []desktopstate.SessionState{
		{ID: "s-pro-app", AgentID: controller.ProtonmanAgentID, ProjectID: "workspace:/work/app", Title: "PRO app", Status: desktopstate.TaskIdle, LastActivityAt: now},
		{ID: "s-agy-app", AgentID: "antigravity", ProjectID: "workspace:/work/app", Title: "AGY app", Status: desktopstate.TaskRunning, LastActivityAt: now.Add(-time.Minute)},
		{ID: "s-agy-personal", AgentID: "antigravity", ProjectID: "workspace:/personal/app", Title: "AGY personal", Status: desktopstate.TaskIdle, LastActivityAt: now.Add(-2 * time.Minute)},
		{ID: "s-pro-only", AgentID: controller.ProtonmanAgentID, ProjectID: "workspace:/work/only-pro", Title: "PRO only", Status: desktopstate.TaskIdle, LastActivityAt: now.Add(-3 * time.Minute)},
		{ID: "s-agy-unscoped", AgentID: "antigravity", ProjectID: controller.UnscopedProjectID, Title: "Unscoped chat", Status: desktopstate.TaskIdle, LastActivityAt: now.Add(-4 * time.Minute)},
	}
	ui := newUIState("mocha")
	ui.view = "session"
	ui.expandedProjID = "workspace:/personal/app"
	return ctrl, ui, newHandler(ctrl, ui)
}

func TestSidebarFilterPopoverChipsDisambiguationAndFiltering(t *testing.T) {
	ctrl, ui, h := newMultiAgentFixture(t)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()
	for _, want := range []string{
		`id="btnFilterTrigger"`,
		`work/app`,
		`personal/app`,
		`General / Unscoped`,
		`class="proj-run-dot"`,
		`class="proj-agent-marks"`,
		`New conversation in work/app`,
		`class="foot-status-btn`,
		`title="Plugins & MCP"`,
		`title="Settings"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("sidebar missing %q", want)
		}
	}
	// Always-on agent pill strip is removed in favor of unified filter popover + active chips.
	if strings.Contains(body, `class="sb-agent-pills"`) {
		t.Fatal("always-on sb-agent-pills bar must not render")
	}
	// SVG sprite must not use display:none so WebKit resolves gradient paint servers like #i-agy-grad.
	if strings.Contains(body, `<svg xmlns="http://www.w3.org/2000/svg" style="display:none"`) {
		t.Fatal("SVG sprite must not use display:none (breaks url(#i-agy-grad) in WKWebView)")
	}
	if !strings.Contains(body, `fill="url(#i-agy-grad)"`) || strings.Contains(body, `use href="#i-agent-antigravity"`) {
		t.Fatal("expected Antigravity icon to render inline with url(#i-agy-grad) outside <use> shadow tree")
	}
	// Active filter chip strip stays hidden when filters are default.
	if strings.Contains(body, `class="sb-active-filters"`) {
		t.Fatal("active filter chips must stay hidden when no filter is active")
	}
	// General / Unscoped must omit quick-add and gear buttons.
	if strings.Contains(body, "New conversation in General / Unscoped") || strings.Contains(body, "Project settings for General / Unscoped") {
		t.Fatal("unscoped project must not expose quick-add or settings buttons")
	}
	if strings.Index(body, "personal/app") > strings.Index(body, "General / Unscoped") {
		t.Fatal("unscoped project must render last")
	}
	// Running session must keep its agent mark inside .sess-lead.running (never hidden by spinner).
	_ = postForm(h, "/actions/project/toggle", "projectId=workspace%3A%2Fwork%2Fapp")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	multiBody := rec.Body.String()
	if !strings.Contains(multiBody, `class="sess-lead running"`) {
		t.Fatal("expected running session to render agent mark with running ring")
	}
	cssBytes, err := os.ReadFile("assets/app.css")
	if err != nil {
		t.Fatalf("read app.css: %v", err)
	}
	css := string(cssBytes)
	if strings.Contains(css, "sb-ring-spin") {
		t.Fatal("expected wobbling square sb-ring-spin animation to be removed")
	}
	for _, want := range []string{
		".sess-lead.running::after",
		".step-spin.sb-run-spin",
		"@keyframes sb-dot-pulse",
	} {
		if !strings.Contains(css, want) {
			t.Fatalf("app.css missing sidebar loading animation rule %q", want)
		}
	}
	// Multi-expand keeps both personal/app and work/app expanded.
	if !strings.Contains(multiBody, "AGY personal") || !strings.Contains(multiBody, "AGY app") {
		t.Fatal("expected multi-expand to keep both projects expanded simultaneously")
	}
	ctrl.mu.Lock()
	saved := ctrl.expandedSaved
	ctrl.mu.Unlock()
	if len(saved) == 0 || len(saved[len(saved)-1]) != 2 {
		t.Fatalf("expected persisted multi-expand set of 2 projects, got %#v", saved)
	}

	// Filter to Antigravity: hides only-pro, keeps active/expanded projects visible, shows active filter chip.
	_ = postForm(h, "/actions/filter/agent", "agent=antigravity")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	filtered := rec.Body.String()
	if strings.Contains(filtered, "only-pro") {
		t.Fatal("expected only-pro hidden when filtering by antigravity")
	}
	if !strings.Contains(filtered, "work/app") || !strings.Contains(filtered, "personal/app") {
		t.Fatal("expected matching/active projects to stay visible under antigravity filter")
	}
	if strings.Contains(filtered, `class="proj-agent-marks"`) {
		t.Fatal("expected project agent marks hidden while filtered to single agent")
	}
	if !strings.Contains(filtered, `class="sb-active-filters"`) || !strings.Contains(filtered, `Clear Antigravity filter`) {
		t.Fatal("expected active filter chip strip when agent filter is active")
	}

	// Dual filters show Clear button; /actions/filter/clear resets both.
	_ = postForm(h, "/actions/filter", "mode=running")
	recDual := httptest.NewRecorder()
	h.ServeHTTP(recDual, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(recDual.Body.String(), `class="sb-filter-clear"`) {
		t.Fatal("expected Clear button when both status and agent filters are active")
	}
	_ = postForm(h, "/actions/filter/clear", "")
	recCleared := httptest.NewRecorder()
	h.ServeHTTP(recCleared, httptest.NewRequest(http.MethodGet, "/", nil))
	if strings.Contains(recCleared.Body.String(), `class="sb-active-filters"`) {
		t.Fatal("expected active filter chips cleared after /actions/filter/clear")
	}

	// Soft filter-leads-creation: New Conversation under AGY filter targets antigravity and explicit projectId.
	_ = postForm(h, "/actions/filter/agent", "agent=antigravity")
	_ = postForm(h, "/actions/session/new", "projectId=workspace%3A%2Fwork%2Fapp")
	ctrl.mu.Lock()
	calls := append([][2]string(nil), ctrl.newSessionCalls...)
	ctrl.mu.Unlock()
	if len(calls) != 1 || calls[0] != [2]string{"workspace:/work/app", "antigravity"} {
		t.Fatalf("newSessionCalls = %#v, want [workspace:/work/app, antigravity]", calls)
	}

	// Clearing filter back to All falls back to SelectedAgentID.
	_ = postForm(h, "/actions/filter/agent", "agent=")
	_ = postForm(h, "/actions/session/new", "projectId=workspace%3A%2Fwork%2Fonly-pro")
	ctrl.mu.Lock()
	calls = append([][2]string(nil), ctrl.newSessionCalls...)
	ctrl.mu.Unlock()
	if len(calls) != 2 || calls[1] != [2]string{"workspace:/work/only-pro", controller.ProtonmanAgentID} {
		t.Fatalf("newSessionCalls = %#v, want second call with protonman", calls)
	}

	// Single-agent mode omits agent filter section inside popover.
	ui.agentFilter = ""
	ctrl.snap.CLIAgents = nil
	rec = postForm(h, "/actions/filter/toggle", "")
	if strings.Contains(rec.Body.String(), `All agents`) {
		t.Fatal("single-agent mode must not render Agent filter section in popover")
	}
}

func TestSidebarPinnedSectionPerProjectShowMoreAndSearchMetadata(t *testing.T) {
	ctrl, _, h := newMultiAgentFixture(t)
	now := time.Now().UTC()
	// Add 8 sessions to only-pro so per-project Show More triggers only on only-pro.
	for i := range 8 {
		ctrl.snap.State.Sessions = append(ctrl.snap.State.Sessions, desktopstate.SessionState{
			ID:             "extra-" + string(rune('a'+i)),
			AgentID:        controller.ProtonmanAgentID,
			ProjectID:      "workspace:/work/only-pro",
			Title:          "Extra session " + string(rune('A'+i)),
			Status:         desktopstate.TaskIdle,
			LastActivityAt: now.Add(-time.Duration(10+i) * time.Minute),
		})
	}
	// Pin one session and check dedicated Pinned section appears & collapses cleanly.
	_ = postForm(h, "/actions/session/pin", "agentId=protonman&sessionId=s-pro-app")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()
	if !strings.Contains(body, `id="sb-pinned"`) || !strings.Contains(body, `class="sess-proj-tag">work/app</span>`) {
		t.Fatalf("expected dedicated Pinned section with project tag, got: %.800s", body)
	}
	// Opening session menu in pinned scope must not duplicate menu in project tree.
	_ = postForm(h, "/actions/project/toggle", "projectId=workspace%3A%2Fwork%2Fapp")
	menuRec := postForm(h, "/actions/session/menu", "sessionId=s-pro-app&scope=pinned")
	if got := strings.Count(menuRec.Body.String(), `role="menu"`); got != 1 {
		t.Fatalf("expected exactly 1 open menu for pinned session, got %d", got)
	}
	_ = postForm(h, "/actions/popover/close", "")
	// Collapse Pinned section hides pinned list while keeping header.
	collapseRec := postForm(h, "/actions/pinned/collapse", "")
	if !strings.Contains(collapseRec.Body.String(), `id="sb-pinned"`) || strings.Contains(collapseRec.Body.String(), `class="sb-pinned-list"`) {
		t.Fatal("collapsing Pinned section should hide .sb-pinned-list while keeping header")
	}

	// Expand only-pro and toggle Show More scoped to only-pro only.
	_ = postForm(h, "/actions/project/toggle", "projectId=workspace%3A%2Fwork%2Fonly-pro")
	recMore := httptest.NewRecorder()
	h.ServeHTTP(recMore, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(recMore.Body.String(), "Show More (9 total)") {
		t.Fatal("expected Show More (9 total) on only-pro")
	}
	recExpanded := postForm(h, "/actions/sessions/show-all", "projectId=workspace%3A%2Fwork%2Fonly-pro")
	if !strings.Contains(recExpanded.Body.String(), "Show Less") || !strings.Contains(recExpanded.Body.String(), "Extra session H") {
		t.Fatal("expected per-project Show More to reveal all only-pro sessions and show Show Less")
	}

	// Search results show match count header + project name subtitle + keyboard option semantics.
	_ = postForm(h, "/actions/search/toggle", "")
	srchRec := httptest.NewRecorder()
	h.ServeHTTP(srchRec, httptest.NewRequest(http.MethodGet, "/partials/search?q=app", nil))
	srchBody := srchRec.Body.String()
	for _, want := range []string{
		`id="sb-search-results"`,
		`data-search-mode="true"`,
		`role="option"`,
		`matches · ↑↓ ↵`,
		`class="sb-search-sub"`,
	} {
		if !strings.Contains(srchBody, want) {
			t.Fatalf("search results missing %q: %.500s", want, srchBody)
		}
	}
}

func TestProjectSettingsShowsRuntimesAndCompatibilityNote(t *testing.T) {
	_, _, h := newMultiAgentFixture(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/project?id=workspace%3A%2Fwork%2Fapp", nil))
	body := rec.Body.String()
	for _, want := range []string{
		`proj-runtimes-card`,
		`data-project-runtime="protonman"`,
		`data-project-runtime="antigravity"`,
		`Full folder access`,
		`Primary folder only`,
		`Additional folders and read_only / read_write access apply in full to Protonman.`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("project settings missing %q: %.600s", want, body)
		}
	}
}

func TestSidebarLoadingSkeletonRefreshAndCreatingStates(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.SessionsLoading = true
	ctrl.snap.CreatingSession = true
	ui := newUIState("mocha")
	h := newHandler(ctrl, ui)

	// Populated sidebar shows subtle header spinner + New Conversation Creating… state.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()
	for _, want := range []string{`sb-head-spin`, `Creating…`, `sb-btn-spin`, `aria-busy="true"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("populated loading sidebar missing %q", want)
		}
	}

	// Empty sidebar while loading shows shimmer skeleton instead of "No projects ... yet."
	ctrl.snap.State.Projects = nil
	ctrl.snap.State.Sessions = nil
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	emptyBody := rec.Body.String()
	sbStart := strings.Index(emptyBody, `id="sidebar"`)
	sbEnd := strings.Index(emptyBody, `</aside>`)
	if sbStart < 0 || sbEnd <= sbStart {
		t.Fatal("missing #sidebar section")
	}
	sbBody := emptyBody[sbStart:sbEnd]
	if !strings.Contains(sbBody, `class="sb-skel-list"`) {
		t.Fatal("expected sidebar skeleton rows when SessionsLoading is true and no projects are loaded")
	}
	if strings.Contains(sbBody, "No projects on") {
		t.Fatal("empty loading sidebar must not flash empty-state message")
	}

	// Empty active session with HistoryStateLoading shows transcript skeleton instead of starter chips.
	ctrl.snap.HistoryState = controller.HistoryStateLoading
	ctrl.snap.State.Sessions = []desktopstate.SessionState{
		{ID: "s-hist", AgentID: controller.ProtonmanAgentID, ProjectID: "p1", Title: "Loading thread"},
	}
	ctrl.snap.State.ActiveSessionID = "s-hist"
	ui.view = "session"
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	tlBody := rec.Body.String()
	if !strings.Contains(tlBody, `class="tl-loading-skel"`) {
		t.Fatal("expected timeline loading skeleton when HistoryState is loading")
	}
	if strings.Contains(tlBody, "No messages loaded yet") {
		t.Fatal("loading timeline must not flash empty-state copy")
	}
}
