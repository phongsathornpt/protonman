//go:build desktop_wails

package wailsdesktop

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/a-h/templ"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/controller"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/wails/views/model"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

//go:embed assets/*
var embeddedAssets embed.FS

// maxPooledBufferBytes prevents a single oversized HTML partial from pinning
// memory inside the buffer pool (memory-first P0).
const maxPooledBufferBytes = 64 << 10

const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' blob: data:; connect-src 'self'; object-src 'none'; base-uri 'none'"

var renderBufPool = sync.Pool{
	New: func() any {
		return new(bytes.Buffer)
	},
}

func acquireBuffer() *bytes.Buffer {
	buf := renderBufPool.Get().(*bytes.Buffer)
	buf.Reset()
	return buf
}

func releaseBuffer(buf *bytes.Buffer) {
	if buf.Cap() > maxPooledBufferBytes {
		return
	}
	buf.Reset()
	renderBufPool.Put(buf)
}

type questionDraftState struct {
	step    int
	answers []string
}

type syncDigestSet struct {
	view              string
	sessionID         string
	rightBarOpen      bool
	rightBarTab       string
	sidebarCollapsed  bool
	termID            string
	termRunning       bool
	sidebar           uint64
	hasSidebar        bool
	topbar            uint64
	hasTopbar         bool
	goalStrip         uint64
	hasGoalStrip      bool
	timeline          uint64
	hasTimeline       bool
	inboxDock         uint64
	hasInboxDock      bool
	attachments       uint64
	hasAttachments    bool
	composerSubmit    uint64
	hasComposerSubmit bool
	composerBusyHint  uint64
	hasComposerBusy   bool
	rightBar          uint64
	hasRightBar       bool
	termHead          uint64
	hasTermHead       bool
	termErr           uint64
	hasTermErr        bool
	termScreen        uint64
	hasTermScreen     bool
}

type uiState struct {
	mu                      sync.Mutex
	theme                   string
	view                    string
	hostID                  string
	expandedProjID          string
	projectCollapsed        bool
	sidebarCollapsed        bool
	projectsCollapsed       bool
	rightBarOpen            bool
	rightBarTab             string
	rightBarExpanded        bool
	termMenuOpen            bool
	activeTerminalID        string
	switcherOpen            bool
	sessionMenuID           string
	confirmDeleteID         string
	renamingSessionID       string
	filterMode              string
	filterOpen              bool
	searchOpen              bool
	showAllSessions         bool
	query                   string
	timelineLimit           int
	modal                   string
	settingsTab             string
	settingsDetailKind      string // "" | "new" | "edit"
	settingsDetailID        string
	settingsPreset          string
	permSubTab              string // "policy" | "rules" | "safety"
	modalProjectID          string
	confirmRemoveProjectKey string
	modalNotice             string
	modalError              string
	remotePicker            *model.RemotePickerView
	imageID                 string
	imageZoom               int
	imageRotate             int
	lastSyncedRevision      uint64
	syncedOnce              bool
	syncGen                 uint64
	syncDigests             syncDigestSet
	questionDrafts          map[string]questionDraftState
	draftAttachments        []desktopstate.AttachmentState
	draftError              string
	pickImages              func() ([]string, error)
}

const maxDraftAttachments = 8

func newUIState(initialTheme string) *uiState {
	return &uiState{
		theme:         normalizeTheme(initialTheme),
		view:          "home",
		hostID:        controller.ProtonmanAgentID,
		filterMode:    "all",
		rightBarTab:   "overview",
		settingsTab:   "general",
		permSubTab:    "policy",
		timelineLimit: defaultTimelinePageSize,
		imageZoom:     100,
	}
}

func normalizeFilterMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "pinned", "running":
		return strings.ToLower(strings.TrimSpace(mode))
	default:
		return "all"
	}
}

func normalizeSettingsTab(tab string) string {
	switch strings.ToLower(strings.TrimSpace(tab)) {
	case "general", "auth", "providers", "mcp", "permissions", "remote", "about":
		return strings.ToLower(strings.TrimSpace(tab))
	default:
		return "general"
	}
}

func normalizePermSubTab(sub string) string {
	switch strings.ToLower(strings.TrimSpace(sub)) {
	case "rules", "safety":
		return strings.ToLower(strings.TrimSpace(sub))
	default:
		return "policy"
	}
}

func normalizeTheme(theme string) string {
	switch strings.ToLower(strings.TrimSpace(theme)) {
	case "system", "mocha", "latte", "frappe", "macchiato":
		return strings.ToLower(strings.TrimSpace(theme))
	default:
		return "mocha"
	}
}

func normalizeRightBarTab(tab string) string {
	switch strings.ToLower(strings.TrimSpace(tab)) {
	case "terminal":
		return "terminal"
	default:
		return "overview"
	}
}

func (u *uiState) closePopoversLocked() {
	u.switcherOpen = false
	u.filterOpen = false
	u.termMenuOpen = false
	u.sessionMenuID = ""
	u.confirmDeleteID = ""
}

func (u *uiState) resetSyncDigestsLocked() {
	u.syncGen++
	u.syncDigests = syncDigestSet{}
	u.syncedOnce = false
	u.lastSyncedRevision = 0
}

func (u *uiState) clearSettingsDetailLocked() {
	u.settingsDetailKind = ""
	u.settingsDetailID = ""
	u.settingsPreset = ""
}

func (u *uiState) buildViewModel(ctrl runtimeController) model.ViewModel {
	snap := ctrl.Snapshot()
	u.mu.Lock()
	defer u.mu.Unlock()
	return snapshotToViewModel(snap, u, time.Now())
}

func newHandler(ctrl runtimeController, ui *uiState) http.Handler {
	mux := http.NewServeMux()
	assetSub, err := fs.Sub(embeddedAssets, "assets")
	if err != nil {
		panic(err)
	}
	assetHandler := http.StripPrefix("/assets/", http.FileServer(http.FS(assetSub)))
	mux.Handle("GET /assets/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		assetHandler.ServeHTTP(w, r)
	}))

	registerShellRoutes(mux, ctrl, ui)
	registerSessionRoutes(mux, ctrl, ui)
	registerRightBarRoutes(mux, ctrl, ui)
	registerSettingsRoutes(mux, ctrl, ui)
	registerRemoteRoutes(mux, ctrl, ui)
	registerProjectRoutes(mux, ctrl, ui)
	registerMediaRoutes(mux, ctrl, ui)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodDelete {
			if !isAllowedMutationOrigin(r) {
				http.Error(w, "forbidden origin", http.StatusForbidden)
				return
			}
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func isAllowedMutationOrigin(r *http.Request) bool {
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
		return false
	}
	origin := strings.ToLower(strings.TrimSpace(r.Header.Get("Origin")))
	if origin == "" {
		return true
	}
	return strings.HasPrefix(origin, "wails://") ||
		origin == "http://wails.localhost" ||
		strings.HasPrefix(origin, "http://wails.localhost:") ||
		origin == "https://wails.localhost" ||
		strings.HasPrefix(origin, "https://wails.localhost:")
}

func renderComponent(w http.ResponseWriter, r *http.Request, status int, comp templ.Component) {
	buf := acquireBuffer()
	defer releaseBuffer(buf)
	if err := comp.Render(r.Context(), buf); err != nil {
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}
