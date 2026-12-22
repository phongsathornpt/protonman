//go:build desktop_wails

package wailsdesktop

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshconnection"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views/model"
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
		{"evil wails origin", "wails://evil.example", "", http.StatusForbidden},
		{"evil wails prefix", "wails://wails.evil", "", http.StatusForbidden},
		{"evil wails path", "wails://wails/path", "", http.StatusForbidden},
		{"evil localhost suffix", "http://wails.localhost.evil", "", http.StatusForbidden},
		{"evil userinfo", "https://wails.localhost@evil.example", "", http.StatusForbidden},
		{"cross-site fetch", "", "cross-site", http.StatusForbidden},
		{"wails darwin origin", "wails://wails", "", http.StatusOK},
		{"wails localhost scheme", "wails://wails.localhost", "", http.StatusOK},
		{"wails localhost origin", "http://wails.localhost", "", http.StatusOK},
		{"wails localhost port", "http://wails.localhost:5173", "", http.StatusOK},
		{"wails https localhost port", "https://wails.localhost:8443", "", http.StatusOK},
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

func BenchmarkSnapshotToViewModel1000NoTimeline(b *testing.B) {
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
		ui.mu.Lock()
		uvs := ui.viewSnapshotLocked(ctrl.snap)
		ui.mu.Unlock()
		vm = buildViewModelFromSnapshot(ctrl.snap, uvs, now, false)
	}
	_ = vm
}

func TestSyncDeltaDigestsAndAssetCaching(t *testing.T) {
	ctrl := newFakeController()
	// Ensure > defaultHomeRecentCap sessions exist to verify Home cap.
	for i := range 6 {
		ctrl.snap.State.Sessions = append(ctrl.snap.State.Sessions, desktopstate.SessionState{
			ID:             fmt.Sprintf("extra-sess-%d", i),
			ProjectID:      ctrl.snap.State.Projects[0].ID,
			Title:          fmt.Sprintf("Extra %d", i),
			LastActivityAt: time.Now().Add(-time.Duration(i) * time.Minute),
		})
	}
	ui := newUIState("mocha")
	ui.view = "session"
	h := newHandler(ctrl, ui)

	// Static assets carry public cache header; draft-attachment stays no-store.
	cssRec := httptest.NewRecorder()
	h.ServeHTTP(cssRec, httptest.NewRequest(http.MethodGet, "/assets/app.css", nil))
	if got := cssRec.Header().Get("Cache-Control"); got != "public, max-age=3600" {
		t.Fatalf("/assets/app.css Cache-Control = %q, want public, max-age=3600", got)
	}
	attRec := httptest.NewRecorder()
	h.ServeHTTP(attRec, httptest.NewRequest(http.MethodGet, "/assets/draft-attachment?id=missing", nil))
	if got := attRec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("/assets/draft-attachment Cache-Control = %q, want no-store", got)
	}

	// Home recent cap keeps idle startup compact.
	vmHome := snapshotToViewModel(ctrl.snap, ui, time.Now())
	if len(vmHome.Recent) != defaultHomeRecentCap {
		t.Fatalf("len(vm.Recent) = %d, want %d", len(vmHome.Recent), defaultHomeRecentCap)
	}

	// First sync after GET / emits full session targets.
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/partials/sync", nil))
	if rec1.Code != http.StatusOK {
		t.Fatalf("first sync status = %d, want 200", rec1.Code)
	}
	if !strings.Contains(rec1.Body.String(), `hx-target="#sidebar"`) || !strings.Contains(rec1.Body.String(), `hx-target="#timeline"`) {
		t.Fatalf("first sync missing expected partials: %.200s", rec1.Body.String())
	}

	// Unrelated revision bump yields 204 No Content (zero DOM morph churn).
	ctrl.snap.Revision++
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/partials/sync", nil))
	if rec2.Code != http.StatusNoContent {
		t.Fatalf("unchanged revision sync status = %d, want 204 (body=%q)", rec2.Code, rec2.Body.String())
	}

	// Timeline-only mutation emits only #timeline (skips sidebar, topbar, composer, goal-strip, inbox).
	ctrl.snap.Revision++
	ctrl.snap.State.Sessions[0].Timeline = append(ctrl.snap.State.Sessions[0].Timeline, desktopstate.TimelineItem{
		ID:   "delta-item-1",
		Kind: desktopstate.TimelineAssistant,
		Text: "delta message",
	})
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, httptest.NewRequest(http.MethodGet, "/partials/sync", nil))
	if rec3.Code != http.StatusOK {
		t.Fatalf("timeline-delta sync status = %d, want 200", rec3.Code)
	}
	body3 := rec3.Body.String()
	if !strings.Contains(body3, `hx-target="#timeline"`) || !strings.Contains(body3, "delta message") {
		t.Fatalf("timeline-delta sync missing #timeline update: %.200s", body3)
	}
	for _, skipped := range []string{
		`hx-target="#sidebar"`,
		`hx-target="#topbar"`,
		`hx-target="#goal-strip"`,
		`hx-target="#inbox-dock"`,
		`hx-target="#composer-attachments"`,
		`hx-target="#composer-submit"`,
		`hx-target="#composer-busy-hint"`,
	} {
		if strings.Contains(body3, skipped) {
			t.Fatalf("timeline-delta sync unexpectedly emitted unchanged %s", skipped)
		}
	}

	// Full GET / resets sync digests so next sync emits all targets again.
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	rec4 := httptest.NewRecorder()
	h.ServeHTTP(rec4, httptest.NewRequest(http.MethodGet, "/partials/sync", nil))
	if rec4.Code != http.StatusOK || !strings.Contains(rec4.Body.String(), `hx-target="#sidebar"`) {
		t.Fatalf("sync after GET / reset failed: code=%d body=%.200s", rec4.Code, rec4.Body.String())
	}
}

func TestLocalAttachmentOpaqueIDServedCleanly(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "sample.png")
	pngBytes := []byte{
		0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
		0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
		0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
		0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
		0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
		0x42, 0x60, 0x82,
	}
	if err := os.WriteFile(imgPath, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	atts := controller.PromptAttachmentsFromPaths([]string{imgPath})
	if len(atts) != 1 || atts[0].ID == imgPath {
		t.Fatalf("unexpected attachment: %#v", atts)
	}
	ctrl := newFakeController()
	ctrl.snap.State.Sessions[0].Timeline[0].Attachments = atts
	h := newHandler(ctrl, newUIState("mocha"))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/attachment?id="+atts[0].ID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /assets/attachment?id=%s status = %d, want 200", atts[0].ID, rec.Code)
	}
}

type countingNativeTermHost struct {
	destroyed atomic.Int32
}

func (f *countingNativeTermHost) Supported() bool                             { return true }
func (f *countingNativeTermHost) SetVisible(bool)                             {}
func (f *countingNativeTermHost) SetFrame(float64, float64, float64, float64) {}
func (f *countingNativeTermHost) SelectSession(string)                        {}
func (f *countingNativeTermHost) CloseSession(string)                         {}
func (f *countingNativeTermHost) FeedBytes(string, []byte)                    {}
func (f *countingNativeTermHost) Clear(string)                                {}
func (f *countingNativeTermHost) SetTheme(string)                             {}
func (f *countingNativeTermHost) Focus(string)                                {}
func (f *countingNativeTermHost) HasSession(string) bool                      { return false }
func (f *countingNativeTermHost) Destroy()                                    { f.destroyed.Add(1) }

func TestNativeTermAttachmentSerializesConcurrentAttach(t *testing.T) {
	ui := newUIState("mocha")
	var attach nativeTermAttachment
	var created atomic.Int32
	var hostRef countingNativeTermHost
	var dummy int
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			attach.attach(ui, nil, "mocha", func() unsafe.Pointer { return unsafe.Pointer(&dummy) }, func(unsafe.Pointer, nativeTermCallbacks) nativeTermHost {
				created.Add(1)
				time.Sleep(5 * time.Millisecond)
				return &hostRef
			}, nativeTermCallbacks{})
		}()
	}
	wg.Wait()
	if got := created.Load(); got != 1 {
		t.Fatalf("newHost called %d times, want 1", got)
	}
	attach.shutdown(ui, nil)
	if got := hostRef.destroyed.Load(); got != 1 {
		t.Fatalf("host.Destroy called %d times, want 1", got)
	}
	attach.attach(ui, nil, "mocha", func() unsafe.Pointer { return unsafe.Pointer(&dummy) }, func(unsafe.Pointer, nativeTermCallbacks) nativeTermHost {
		created.Add(1)
		return &hostRef
	}, nativeTermCallbacks{})
	if got := created.Load(); got != 1 {
		t.Fatalf("attach after shutdown called newHost (%d total)", got)
	}
}
