//go:build desktop_wails

package wailsdesktop

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/controller"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/wails/views/model"
	"github.com/phongsathornpt/protonman/internal/core/sshconnection"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func TestPhase5SecurityOriginAndHeaders(t *testing.T) {
	ctrl := newFakeController()
	h := newHandler(ctrl, newUIState("mocha"))

	// Security headers on GET /.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Fatalf("Referrer-Policy = %q, want no-referrer", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}

	// Cross-origin & cross-site POSTs rejected fail-closed.
	for _, tc := range []struct {
		name   string
		origin string
		sfs    string
		want   int
	}{
		{"evil origin", "https://evil.example", "", http.StatusForbidden},
		{"cross-site fetch", "", "cross-site", http.StatusForbidden},
		{"wails darwin origin", "wails://wails", "", http.StatusOK},
		{"wails localhost origin", "http://wails.localhost", "", http.StatusOK},
		{"wails localhost port", "http://wails.localhost:5173", "", http.StatusOK},
		{"empty in-process", "", "", http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/actions/sidebar/toggle", nil)
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.sfs != "" {
				req.Header.Set("Sec-Fetch-Site", tc.sfs)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d", w.Code, tc.want)
			}
		})
	}
}

func TestPhase5XSSAcrossAllSurfaces(t *testing.T) {
	payload := `<img src=x onerror="alert('xss')">`
	ctrl := newFakeController()
	ctrl.snap.State.Projects[0].Name = "proj " + payload
	ctrl.snap.State.Sessions[0].Title = "sess " + payload
	ctrl.snap.State.Integrations = []desktopstate.MCPIntegrationState{{Name: "mcp " + payload, Command: "cmd"}}
	ctrl.snap.SSHConnections = []controller.SSHConnectionSnapshot{
		{
			Profile: sshconnection.Profile{ID: "s1", Name: "ssh " + payload, Host: "h", Port: 22, User: "u", RemoteWorkspace: "/tmp"},
			State:   "failed",
			Error:   "err " + payload,
		},
	}
	ctrl.snap.State.Sessions[0].Timeline[73] = desktopstate.TimelineItem{
		ID:   "xss-md",
		Kind: desktopstate.TimelineAssistant,
		Text: "hi " + payload,
	}
	ctrl.snap.State.Sessions[0].Timeline[74] = desktopstate.TimelineItem{
		ID:    "xss-tool",
		Kind:  desktopstate.TimelineTool,
		Title: "tool " + payload,
		Text:  "@@ -1 +1 @@\n+" + payload,
	}
	ctrl.remoteListing = controller.RemoteDirList{
		Path:    "/tmp",
		Entries: []controller.RemoteDirEntry{{Name: payload, Path: "/tmp/" + payload}},
	}

	ui := newUIState("mocha")
	ui.view = "session"
	h := newHandler(ctrl, ui)

	for _, path := range []string{
		"/",
		"/modals/settings/mcp",
		"/modals/settings/remote",
		"/modals/remote-picker?agent=ssh:s1&path=/tmp",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if strings.Contains(rec.Body.String(), payload) {
			t.Fatalf("GET %s leaked unescaped XSS payload", path)
		}
	}
}

func TestPhase5HeavySession1000ItemsDOMCap(t *testing.T) {
	ctrl := newFakeController()
	big := make([]desktopstate.TimelineItem, 1000)
	for i := range big {
		big[i] = desktopstate.TimelineItem{
			ID:   fmt.Sprintf("item-%d", i),
			Kind: desktopstate.TimelineAssistant,
			Text: fmt.Sprintf("Message **#%d** with `code`", i),
		}
	}
	ctrl.snap.State.Sessions[0].Timeline = big

	ui := newUIState("mocha")
	ui.view = "session"
	h := newHandler(ctrl, ui)

	// Initial window = 60 items.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if got := strings.Count(rec.Body.String(), `class="tl-item `); got != defaultTimelinePageSize {
		t.Fatalf("initial 1000-item DOM count = %d, want %d", got, defaultTimelinePageSize)
	}
	if !strings.Contains(rec.Body.String(), "Load earlier (940 hidden)") {
		t.Fatal("missing hidden-count indicator for 1,000-item session")
	}

	// Expanding repeatedly never exceeds maxTimelinePageSize (150).
	for range 5 {
		postForm(h, "/actions/timeline/more", "")
	}
	rec = postForm(h, "/actions/timeline/more", "")
	if got := strings.Count(rec.Body.String(), `class="tl-item `); got != maxTimelinePageSize {
		t.Fatalf("capped 1000-item DOM count = %d, want %d", got, maxTimelinePageSize)
	}
}

func BenchmarkRenderAssistantHTML(b *testing.B) {
	md := "## Summary\n\nUpdated **handler** with `pool`.\n\n```go\nfunc serve(w http.ResponseWriter) { return }\n```\n"
	b.ReportAllocs()
	for b.Loop() {
		_ = renderAssistantHTML(md)
	}
}

func BenchmarkSnapshotToViewModel1000(b *testing.B) {
	ctrl := newFakeController()
	big := make([]desktopstate.TimelineItem, 1000)
	for i := range big {
		big[i] = desktopstate.TimelineItem{
			ID:   fmt.Sprintf("item-%d", i),
			Kind: desktopstate.TimelineAssistant,
			Text: fmt.Sprintf("Turn %d **ok** `x := 1`", i),
		}
	}
	ctrl.snap.State.Sessions[0].Timeline = big
	ui := newUIState("mocha")
	ui.view = "session"
	now := time.Now()
	var vm model.ViewModel
	b.ReportAllocs()
	for b.Loop() {
		vm = snapshotToViewModel(ctrl.snap, ui, now)
	}
	_ = vm
}
