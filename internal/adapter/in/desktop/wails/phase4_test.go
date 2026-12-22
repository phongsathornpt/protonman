//go:build desktop_wails

package wailsdesktop

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func postForm(h http.Handler, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestPhase4SettingsTabsAuthProvidersMCPAndPermissions(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.AuthState = "signed_in"
	ctrl.snap.LogoutSupported = true
	ctrl.snap.AuthMethods = []controller.ACPAuthMethod{{ID: "oauth", Name: "OAuth Login"}}
	ctrl.snap.Providers = []desktopstate.ProviderState{{ID: "openai", Name: "OpenAI", Protocol: "openai-compatible", BaseURL: "https://api.openai.com/v1", IsActive: true}}
	ctrl.snap.State.Projects[0].WorkspaceKey = "wk-proton"
	h := newHandler(ctrl, newUIState("mocha"))

	for _, tab := range []string{"general", "auth", "providers", "mcp", "permissions", "remote", "about"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/"+tab, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("settings tab %s status = %d", tab, rec.Code)
		}
	}

	postForm(h, "/actions/auth/login", "methodId=oauth")
	postForm(h, "/actions/auth/logout", "")
	if len(ctrl.authCalls) < 3 || ctrl.authCalls[len(ctrl.authCalls)-2] != "login:oauth" || ctrl.authCalls[len(ctrl.authCalls)-1] != "logout" {
		t.Fatalf("authCalls = %#v", ctrl.authCalls)
	}

	postForm(h, "/actions/settings/provider", "providerName=custom&providerType=anthropic&baseURL=https://api.example.com&defaultModel=m1&activate=true")
	postForm(h, "/actions/settings/provider/delete", "name=custom")
	if len(ctrl.savedProviders) != 1 || ctrl.savedProviders[0].ProviderName != "custom" || !ctrl.savedProviders[0].Activate {
		t.Fatalf("savedProviders = %#v", ctrl.savedProviders)
	}
	if len(ctrl.deletedProvs) != 1 || ctrl.deletedProvs[0] != "custom" {
		t.Fatalf("deletedProvs = %#v", ctrl.deletedProvs)
	}

	postForm(h, "/actions/settings/mcp", "name=fs&command=npx&argsJSON=[]&envJSON={}")
	postForm(h, "/actions/settings/mcp/reconnect", "")
	postForm(h, "/actions/settings/mcp/delete", "name=fs")
	if len(ctrl.savedMCP) != 1 || ctrl.mcpReconnects != 1 || len(ctrl.removedMCP) != 1 {
		t.Fatalf("mcp counts unexpected: save=%d reconnect=%d del=%d", len(ctrl.savedMCP), ctrl.mcpReconnects, len(ctrl.removedMCP))
	}

	postForm(h, "/actions/settings/permissions", "mode=plan&defaultAction=ask&protectedPaths=.env%0Asecrets/&sessionGrants=true&interactiveReview=true")
	if ctrl.savedPerms == nil || ctrl.savedPerms.Mode != "plan" || len(ctrl.savedPerms.ProtectedPaths) != 2 || !ctrl.savedPerms.Approval.SessionGrants || ctrl.savedPerms.Approval.OutsideWorkspaceWrites {
		t.Fatalf("savedPerms = %#v", ctrl.savedPerms)
	}

	// Project multi-folder save + refresh.
	postForm(h, "/actions/project/save", "workspaceKey=wk-proton&name=protonman-v2&folderPath=/work/proton&folderAccess=read_write&primaryIndex=0&addFolderPath=/work/shared")
	postForm(h, "/actions/project/refresh", "")
	if ctrl.savedProject == nil || len(ctrl.savedProject.Folders) != 2 || ctrl.savedProject.Folders[1].Path != "/work/shared" || ctrl.projRefreshes != 1 {
		t.Fatalf("savedProject = %#v, refreshes=%d", ctrl.savedProject, ctrl.projRefreshes)
	}
}

func TestPhase4SSHAndRemoteFolderPicker(t *testing.T) {
	ctrl := newFakeController()
	ctrl.remoteListing = controller.RemoteDirList{
		Path:   "/home/ubuntu",
		Parent: "/home",
		Entries: []controller.RemoteDirEntry{
			{Name: "repo", Path: "/home/ubuntu/repo", IsGit: true},
		},
	}
	h := newHandler(ctrl, newUIState("mocha"))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/modals/settings/remote", nil))

	postForm(h, "/actions/ssh/save", "name=dev&host=dev.internal&port=2222&user=ubuntu&authMethod=key&remoteWorkspace=/home/ubuntu&keepAlive=true")
	if len(ctrl.sshProfiles) != 1 || ctrl.sshProfiles[0].Port != 2222 {
		t.Fatalf("sshProfiles = %#v", ctrl.sshProfiles)
	}

	postForm(h, "/actions/ssh/test", "id=dev-1")
	rec := postForm(h, "/actions/ssh/connect", "id=dev-1")
	if !strings.Contains(rec.Body.String(), "Browse…") {
		t.Fatal("connected SSH host should expose Remote Folder Picker Browse button")
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/remote-picker?agent=ssh:dev-1&path=/home/ubuntu", nil))
	if !strings.Contains(rec.Body.String(), "/home/ubuntu/repo") || !strings.Contains(rec.Body.String(), ">git<") {
		t.Fatalf("remote picker missing repo entry: %.300s", rec.Body.String())
	}

	postForm(h, "/actions/remote-project/add", "agentId=ssh:dev-1&path=/home/ubuntu/repo&name=repo")
	if len(ctrl.remoteAdded) != 1 || ctrl.remoteAdded[0] != "ssh:dev-1:/home/ubuntu/repo:repo" {
		t.Fatalf("remoteAdded = %#v", ctrl.remoteAdded)
	}

	postForm(h, "/actions/ssh/open", "id=dev-1")
	postForm(h, "/actions/ssh/disconnect", "id=dev-1")
	postForm(h, "/actions/ssh/delete", "id=dev-1")
	if len(ctrl.sshActions) != 5 {
		t.Fatalf("sshActions = %#v", ctrl.sshActions)
	}
}

func TestPhase4AttachmentSecurityAndImageLightbox(t *testing.T) {
	dir := t.TempDir()
	pngPath := filepath.Join(dir, "sample.png")
	svgPath := filepath.Join(dir, "evil.svg")
	linkPath := filepath.Join(dir, "link.png")
	pngBytes := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	if err := os.WriteFile(pngPath, pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(svgPath, []byte("<svg onload=alert(1)></svg>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(pngPath, linkPath); err != nil {
		t.Fatal(err)
	}

	ctrl := newFakeController()
	ctrl.snap.State.Sessions[0].Timeline[74].Attachments = []desktopstate.AttachmentState{
		{ID: "att-ok", Name: "sample.png", Path: pngPath, Width: 100, Height: 80, SizeBytes: int64(len(pngBytes)), MIME: "image/png"},
		{ID: "att-svg", Name: "evil.svg", Path: svgPath, MIME: "image/svg+xml"},
		{ID: "att-sym", Name: "link.png", Path: linkPath, MIME: "image/png"},
	}
	ui := newUIState("mocha")
	ui.view = "session"
	h := newHandler(ctrl, ui)

	// Valid PNG served with no-store & nosniff.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/attachment/att-ok", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("valid attachment response unexpected: code=%d cc=%q xcto=%q", rec.Code, rec.Header().Get("Cache-Control"), rec.Header().Get("X-Content-Type-Options"))
	}

	// Reject SVG (active content), symlink, and path traversal.
	for _, tc := range []struct {
		id   string
		want int
	}{
		{"att-svg", http.StatusUnsupportedMediaType},
		{"att-sym", http.StatusNotFound},
		{"..%2Fetc%2Fpasswd", http.StatusNotFound},
		{"missing", http.StatusNotFound},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/assets/attachment/"+tc.id, nil))
		if w.Code != tc.want {
			t.Fatalf("GET /assets/attachment/%s = %d, want %d", tc.id, w.Code, tc.want)
		}
	}

	// Lightbox open, transform, close releases DOM <img>.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/image-viewer/att-ok", nil))
	if !strings.Contains(rec.Body.String(), `id="lightboxImage"`) || !strings.Contains(rec.Body.String(), "100%") {
		t.Fatal("image viewer modal did not render image")
	}
	rec = postForm(h, "/actions/image-viewer/transform", "op=zoom-in")
	if !strings.Contains(rec.Body.String(), "125%") {
		t.Fatal("image viewer zoom-in failed")
	}
	rec = postForm(h, "/actions/image-viewer/transform", "op=rotate")
	if !strings.Contains(rec.Body.String(), "rotate(90deg)") {
		t.Fatal("image viewer rotate failed")
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/modals/close", nil))
	if strings.Contains(rec.Body.String(), `id="lightboxImage"`) {
		t.Fatal("closing image viewer did not remove lightboxImage from DOM")
	}
}

func TestAuditFixesModalsEditConfirmAboutAndFolders(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.Providers = []desktopstate.ProviderState{
		{ID: "openai", Name: "OpenAI", Protocol: "openai-compatible", BaseURL: "https://api.openai.com/v1", DefaultModel: "gpt-4.1", IsActive: true},
	}
	ctrl.snap.State.Integrations = []desktopstate.MCPIntegrationState{
		{Name: "filesystem", Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-filesystem"}, Env: []string{}},
	}
	ctrl.snap.State.Projects[0].Folders = []desktopstate.ProjectFolder{
		{Path: "/work/proton", Access: "read_write", Primary: true, Available: true},
		{Path: "/work/shared", Access: "read_only", Primary: false, Available: true},
	}
	h := newHandler(ctrl, newUIState("mocha"))

	// General tab: 5 theme tiles including System Default.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/general", nil))
	if !strings.Contains(rec.Body.String(), "System Default") || !strings.Contains(rec.Body.String(), `sw-system`) {
		t.Fatal("general tab missing System Default theme tile")
	}
	rec = postForm(h, "/actions/theme", "theme=system")
	if !strings.Contains(rec.Header().Get("HX-Trigger"), `"system"`) {
		t.Fatalf("theme=system not preserved in HX-Trigger: %q", rec.Header().Get("HX-Trigger"))
	}

	// Providers tab: List CTA -> Detail/Edit sub-view with eye toggle + Danger Zone hx-confirm.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/providers", nil))
	if !strings.Contains(rec.Body.String(), "Add provider") || !strings.Contains(rec.Body.String(), `/modals/settings/providers/detail?mode=edit&amp;id=openai`) {
		t.Fatal("providers list missing Add provider CTA or Edit detail link")
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/providers/detail?mode=edit&id=openai", nil))
	for _, want := range []string{`id="btnDetailBack"`, `data-toggle-secret="providerApiKey"`, "data-confirm-inline=", "Save &amp; Activate", "https://api.openai.com/v1"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("provider detail view missing %q", want)
		}
	}

	// MCP tab: Quick preset opens prefilled Detail view; newline args/env parse cleanly.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/mcp", nil))
	if !strings.Contains(rec.Body.String(), "Add integration") || !strings.Contains(rec.Body.String(), `preset=github`) {
		t.Fatal("mcp list missing Add integration CTA or github preset")
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/mcp/detail?mode=new&preset=github", nil))
	if !strings.Contains(rec.Body.String(), `GITHUB_PERSONAL_ACCESS_TOKEN`) || !strings.Contains(rec.Body.String(), "untrusted data") {
		t.Fatal("mcp preset detail missing env placeholder or untrusted warning banner")
	}
	if got := parseMCPArgsJSON("-y\n@modelcontextprotocol/server-github"); got != `["-y","@modelcontextprotocol/server-github"]` {
		t.Fatalf("parseMCPArgsJSON newline = %q", got)
	}
	if got := parseMCPEnvJSON("GITHUB_PERSONAL_ACCESS_TOKEN\nFOO=bar"); got != `{"FOO":"bar","GITHUB_PERSONAL_ACCESS_TOKEN":""}` {
		t.Fatalf("parseMCPEnvJSON newline = %q", got)
	}
	postForm(h, "/actions/settings/mcp", "name=gh&command=npx&argsJSON=-y%0A%40modelcontextprotocol%2Fserver-github&envJSON=GITHUB_PERSONAL_ACCESS_TOKEN")
	if got := ctrl.savedMCP[len(ctrl.savedMCP)-1]; got != "gh:npx" {
		t.Fatalf("mcp save call = %q, want gh:npx", got)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/mcp/detail?mode=edit&id=filesystem", nil))
	if !strings.Contains(rec.Body.String(), `id="btnDetailBack"`) || !strings.Contains(rec.Body.String(), "data-confirm-inline=") {
		t.Fatal("mcp edit detail missing back button or Remove data-confirm-inline")
	}

	// Permissions tab: 3 sub-tabs (Policy, Rules, Safety) + always-approve warning.
	ctrl.snap.PermissionSettings.Mode = "always-approve"
	for _, sub := range []string{"policy", "rules", "safety"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/permissions?sub="+sub, nil))
		if !strings.Contains(rec.Body.String(), `class="subtabs-ref"`) || !strings.Contains(rec.Body.String(), `class="bottom-dock-ref"`) {
			t.Fatalf("permissions sub-tab %s missing subtabs or bottom dock", sub)
		}
		if sub == "policy" && !strings.Contains(rec.Body.String(), "Elevated autonomy") {
			t.Fatal("always-approve mode missing elevated autonomy warning banner")
		}
	}

	// Remote tab: List -> save host -> Detail/Edit sub-view with hidden id & Danger Zone hx-confirm.
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/modals/settings/remote", nil))
	rec = postForm(h, "/actions/ssh/save", "name=dev&host=dev.internal&port=22&user=ubuntu&authMethod=key&remoteWorkspace=/home/ubuntu")
	if !strings.Contains(rec.Body.String(), "New connection") || !strings.Contains(rec.Body.String(), `/modals/settings/remote/detail?mode=edit&amp;id=dev-1`) {
		t.Fatal("remote list missing New connection CTA or Edit detail link")
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/remote/detail?mode=edit&id=dev-1", nil))
	if !strings.Contains(rec.Body.String(), `name="id" value="dev-1"`) || !strings.Contains(rec.Body.String(), `id="btnDetailBack"`) || !strings.Contains(rec.Body.String(), "data-confirm-inline=") {
		t.Fatal("remote detail missing hidden id, back button, or Delete data-confirm-inline")
	}

	// About tab: Checkpoints and Logs have distinct Copy targets.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/about", nil))
	body := rec.Body.String()
	if !strings.Contains(body, `data-copy-text="~/.protonman/checkpoints/"`) || !strings.Contains(body, `data-copy-text="~/.protonman/logs/"`) {
		t.Fatal("about tab missing separate checkpoints and logs copy buttons")
	}

	// Project modal: embedded in unified Settings rail with primary folder lock and non-primary Remove button.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/project?id=p1", nil))
	pbody := rec.Body.String()
	for _, want := range []string{`class="nav-group-label">Projects<`, `data-folder-row="true"`, `aria-label="Primary folder locked"`, `data-remove-row="true"`, `class="bottom-dock-ref"`} {
		if !strings.Contains(pbody, want) {
			t.Fatalf("unified project settings missing %q", want)
		}
	}
}
