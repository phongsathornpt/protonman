//go:build desktop_wails

package wailsdesktop

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshconnection"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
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

func TestSSHConfigProfileUIAndValidation(t *testing.T) {
	ctrl := newFakeController()
	ctrl.sshConfigHosts = []sshconnection.ConfigHostEntry{
		{Alias: "prod-bastion", HostName: "10.0.0.10", User: "deploy", Port: 2222},
	}
	h := newHandler(ctrl, newUIState("mocha"))

	// Invalid port and authMethod must fail instead of silently defaulting to 22 / key.
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/modals/settings/remote/detail?mode=new", nil))
	rec := postForm(h, "/actions/ssh/save", "name=bad&host=h&port=99999&user=u&authMethod=key&remoteWorkspace=/srv")
	if !strings.Contains(rec.Body.String(), "SSH port must be between 1 and 65535") {
		t.Fatalf("invalid port was not rejected: %.400s", rec.Body.String())
	}
	rec = postForm(h, "/actions/ssh/save", "name=bad&host=h&port=22&user=u&authMethod=bogus&remoteWorkspace=/srv")
	if !strings.Contains(rec.Body.String(), "Unsupported SSH authentication method") {
		t.Fatalf("invalid authMethod was not rejected: %.400s", rec.Body.String())
	}

	// Detail view surfaces discovered ~/.ssh/config aliases.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/remote/detail?mode=new", nil))
	if !strings.Contains(rec.Body.String(), `value="config"`) || !strings.Contains(rec.Body.String(), `data-ssh-config-pick="prod-bastion"`) {
		t.Fatal("remote detail view missing SSH config option or discovered alias quick-pick")
	}

	// Saving an SSH config profile keeps Port=0 and sets ConfigHost.
	rec = postForm(h, "/actions/ssh/save", "name=Prod&authMethod=config&configHost=prod-bastion&remoteWorkspace=/srv/app")
	if len(ctrl.sshProfiles) != 1 || ctrl.sshProfiles[0].AuthMethod != sshconnection.AuthConfig || ctrl.sshProfiles[0].ConfigHost != "prod-bastion" || ctrl.sshProfiles[0].Port != 0 {
		t.Fatalf("saved config profile = %#v", ctrl.sshProfiles)
	}
	if !strings.Contains(rec.Body.String(), "ssh config") {
		t.Fatal("remote list card missing ssh config badge")
	}

	// Password-auth profile exposes ephemeral inline password connect form.
	postForm(h, "/actions/ssh/save", "name=PW&host=pw.internal&port=22&user=ubuntu&authMethod=password&remoteWorkspace=/srv")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/remote", nil))
	if !strings.Contains(rec.Body.String(), `name="password"`) {
		t.Fatal("password-auth SSH card missing ephemeral password connect input")
	}
}

func TestSSHHostMenuHiddenWhenDisabled(t *testing.T) {
	ctrl := newFakeController()
	h := newHandler(ctrl, newUIState("mocha"))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()
	for _, hidden := range []string{`id="btnHostTrigger"`, `Manage SSH`, `Open Remote SSH settings`} {
		if strings.Contains(body, hidden) {
			t.Fatalf("SSH host menu should be hidden, found %q", hidden)
		}
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/general", nil))
	if strings.Contains(rec.Body.String(), `hx-get="/modals/settings/remote"`) {
		t.Fatal("Settings Remote tab nav item should be hidden while SSH host menu is disabled")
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

func TestSettingsModalRedesignUXContracts(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.CLIAgents = []controller.CLIAgentSnapshot{
		{
			ID:          controller.ProtonmanAgentID,
			DisplayName: "Protonman",
			Kind:        "builtin",
			Transport:   "builtin",
			Installed:   true,
			Enabled:     true,
			State:       "connected",
			Status:      "Connected",
		},
		{
			ID:          controller.AntigravityAgentID,
			DisplayName: "Antigravity",
			Kind:        "cli",
			Transport:   "native",
			Command:     "agy",
			Installed:   true,
			Enabled:     true,
			State:       "auth_required",
			AuthState:   "not_required",
			Status:      "Sign in needed",
		},
	}
	ctrl.snap.Providers = []desktopstate.ProviderState{
		{ID: "openai", Name: "OpenAI", Protocol: "openai-compatible", BaseURL: "https://api.openai.com/v1", RequiresKey: true, HasKey: false, IsActive: true},
	}
	ctrl.snap.State.Integrations = []desktopstate.MCPIntegrationState{
		{Name: "github", Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-github"}, Env: []string{"GITHUB_PERSONAL_ACCESS_TOKEN"}},
	}
	ctrl.snap.PermissionSettings.Mode = "always-approve"
	h := newHandler(ctrl, newUIState("mocha"))

	// Grouped rail navigation with icons and status/count badges.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/general", nil))
	genBody := rec.Body.String()
	for _, want := range []string{
		`Runtime &amp; AI`,
		`Security`,
		`href="#i-palette"`,
		`href="#i-cpu"`,
		`href="#i-key"`,
		`href="#i-plug"`,
		`href="#i-shield"`,
		`nav-badge-ref warn`,
		`swatch-split-light`,
		`prec-chain-inline`,
	} {
		if !strings.Contains(genBody, want) {
			t.Fatalf("general settings missing %q", want)
		}
	}

	// Agents detail uses q-textarea (not 32px q-input), humanized auth state, and switch checkbox.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/agents/detail?mode=edit&id=antigravity", nil))
	agentBody := rec.Body.String()
	for _, want := range []string{
		`class="q-textarea mono-sub" name="args"`,
		`class="q-textarea mono-sub" name="env"`,
		`>not required<`,
		`class="switch-check-input"`,
	} {
		if !strings.Contains(agentBody, want) {
			t.Fatalf("agents detail missing %q", want)
		}
	}

	// Providers list flags missing API key; detail secret toggle exposes aria-pressed.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/providers", nil))
	if !strings.Contains(rec.Body.String(), "Key missing") {
		t.Fatal("providers list missing 'Key missing' badge when RequiresKey && !HasKey")
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/providers/detail?mode=edit&id=openai", nil))
	if !strings.Contains(rec.Body.String(), `aria-pressed="false"`) || !strings.Contains(rec.Body.String(), `href="#i-eye-off"`) {
		t.Fatal("provider secret toggle missing aria-pressed or eye-off icon")
	}

	// MCP list shows preset cards and env count chip.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/mcp", nil))
	mcpBody := rec.Body.String()
	for _, want := range []string{`preset-card-ref`, `1 env`, `Issues, PRs &amp; repo search`} {
		if !strings.Contains(mcpBody, want) {
			t.Fatalf("mcp tab missing %q", want)
		}
	}

	// Permissions safety uses switch checkboxes while preserving <label class="kv-row check-row">.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/permissions?sub=safety", nil))
	permSafetyBody := rec.Body.String()
	for _, want := range []string{`class="switch-check-input"`, `role="tabpanel"`, `aria-controls="perm-panel-safety"`, `aria-labelledby="perm-tab-safety"`} {
		if !strings.Contains(permSafetyBody, want) {
			t.Fatalf("permissions safety tab missing %q", want)
		}
	}

	// Unsupported permissions disables form controls via fieldset.
	ctrl.snap.PermissionSettingsUnsupported = true
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/permissions?sub=policy", nil))
	if !strings.Contains(rec.Body.String(), `<fieldset class="perm-fieldset" disabled>`) {
		t.Fatal("unsupported permissions did not disable permForm controls with fieldset")
	}

	// Agents summary and badge include failed and starting agents; missing adapters split into Available to Install.
	ctrl.snap.CLIAgents = append(ctrl.snap.CLIAgents,
		controller.CLIAgentSnapshot{ID: "claude", DisplayName: "Claude Code", Kind: "cli", Installed: true, Enabled: true, State: "failed", Status: "Error"},
		controller.CLIAgentSnapshot{ID: "codex", DisplayName: "Codex", Kind: "cli", Installed: true, Enabled: true, State: "starting", Status: "Starting…"},
		controller.CLIAgentSnapshot{ID: "cursor", DisplayName: "Cursor", Kind: "cli", Installed: false, Enabled: false, State: "missing", Status: "Not installed"},
	)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/agents", nil))
	agentsBody := rec.Body.String()
	for _, want := range []string{`1 failed`, `1 starting`, `nav-badge-ref danger`, `Installed Runtimes`, `Available to Install`} {
		if !strings.Contains(agentsBody, want) {
			t.Fatalf("agents view missing %q", want)
		}
	}

	// Auth tab links tablist buttons to tabpanel when multiple agents are enabled.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/auth?agent=antigravity", nil))
	if !strings.Contains(rec.Body.String(), `id="auth-tabpanel" role="tabpanel"`) || !strings.Contains(rec.Body.String(), `aria-controls="auth-tabpanel"`) {
		t.Fatal("auth tab missing tabpanel/aria-controls wiring")
	}

	// New provider mode shows non-edit API key placeholder and data-secret-label.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/providers/detail?mode=new", nil))
	newProvBody := rec.Body.String()
	if !strings.Contains(newProvBody, `placeholder="Enter API key"`) || strings.Contains(newProvBody, `Leave blank to keep existing key`) || !strings.Contains(newProvBody, `data-secret-label="API key"`) {
		t.Fatalf("new provider detail has wrong API key placeholder/label: %.600s", newProvBody)
	}

	// Remote list hides stale latency when disconnected/failed.
	ctrl.snap.SSHConnections = []controller.SSHConnectionSnapshot{
		{Profile: sshconnection.Profile{ID: "h1", Name: "Box", Host: "box.internal", User: "u", AuthMethod: sshconnection.AuthKey}, State: "disconnected", LatencyMs: 42},
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/remote", nil))
	if strings.Contains(rec.Body.String(), `42ms`) {
		t.Fatal("disconnected SSH card should not display stale latency")
	}

	// CSS uses :has(input:checked) for live radio card selection and drops dead/washed rules.
	cssRec := httptest.NewRecorder()
	h.ServeHTTP(cssRec, httptest.NewRequest(http.MethodGet, "/assets/app.css", nil))
	cssBody := cssRec.Body.String()
	if !strings.Contains(cssBody, `.mode-card-ref:has(input:checked)`) {
		t.Fatal("app.css missing .mode-card-ref:has(input:checked)")
	}
	for _, gone := range []string{`.preset-strip`, `filter: brightness(1.06)`, `.ag-inner-ref`} {
		if strings.Contains(cssBody, gone) {
			t.Fatalf("app.css should not contain %q", gone)
		}
	}

	// JS guards focus trap against .hidden ancestors and tracks copy reset timers.
	jsRec := httptest.NewRecorder()
	h.ServeHTTP(jsRec, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	jsBody := jsRec.Body.String()
	for _, want := range []string{`copyResetTimers`, `el.closest(".hidden")`, `data-secret-label`} {
		if !strings.Contains(jsBody, want) {
			t.Fatalf("app.js missing %q", want)
		}
	}
}

func TestProfilesSettingsTabAndRoutes(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.Providers = []desktopstate.ProviderState{
		{ID: "openai", Name: "OpenAI", Protocol: "openai-compatible", BaseURL: "https://api.openai.com/v1", DefaultModel: "gpt-4.1", IsActive: true},
	}
	h := newHandler(ctrl, newUIState("mocha"))

	// Verify Agents and Profiles are merged under one sidebar menu item.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/agents?sub=runtimes", nil))
	runtimesBody := rec.Body.String()
	if strings.Contains(runtimesBody, `hx-get="/modals/settings/profiles"`) {
		t.Fatal("sidebar must not expose a separate Profiles menu item once merged under Agents")
	}
	for _, want := range []string{`id="agents-tab-runtimes"`, `id="agents-tab-profiles"`, `role="tabpanel"`, `aria-controls="agents-panel-runtimes"`} {
		if !strings.Contains(runtimesBody, want) {
			t.Fatalf("merged Agents runtimes view missing %q", want)
		}
	}

	// Both /modals/settings/agents?sub=profiles and legacy /modals/settings/profiles open Profiles subtab.
	ctrl.snap.CLIAgents = []controller.CLIAgentSnapshot{
		{ID: controller.ProtonmanAgentID, DisplayName: "Protonman", Kind: "builtin", Transport: "builtin", Installed: true, Enabled: true, State: "connected"},
		{ID: controller.AntigravityAgentID, DisplayName: "Antigravity", Kind: "cli", Transport: "native", Command: "agy", Installed: true, Enabled: true, State: "connected"},
	}
	for _, path := range []string{"/modals/settings/agents?sub=profiles", "/modals/settings/profiles"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		body := rec.Body.String()
		for _, want := range []string{"UNI", "STR", "AGI", "INT", "Universal", "Enable subagent delegation", "Save profiles", "OpenAI (openai)", `id="agents-panel-profiles"`, "Custom overrides", "How overrides resolve", "Trusted project .protonman/config.json", "Root ACP runtime", `data-profile-runtime="agility"`, `value="antigravity"`} {
			if !strings.Contains(body, want) {
				t.Fatalf("%s missing %q", path, want)
			}
		}
	}

	// Reject half-configured provider/model pair while preserving unsaved edits and canonical metadata.
	rec = postForm(h, "/actions/settings/profiles", "subagentsEnabled=true&profile=universal&runtime=protonman&reasoningEffort=auto&root_provider=openai&root_model=gpt-4.1&provider_strength=openai&reasoning_agility=low")
	errBody := rec.Body.String()
	for _, want := range []string{"set both provider and model", `value="low" checked`, `Reasoning: Low`, `>Mutating<`, `substantial implementation`, `data-profile-ext-field="agility"`, `data-model-select="root_model"`, `data-effort-group="strength"`} {
		if !strings.Contains(errBody, want) {
			t.Fatalf("validation error response missing %q", want)
		}
	}

	// Valid save routes UNI -> protonman (+ root model) and AGI -> antigravity (+ ext_model) while keeping STR provider/model override.
	ctrl.snap.AgentAvailableModels = map[string][]string{
		controller.AntigravityAgentID: {"gemini-2.5-flash", "claude-sonnet-4"},
	}
	rec = postForm(h, "/actions/settings/profiles", "profile=universal&runtime=protonman&root_provider=openai&root_model=gpt-4.1&reasoningEffort=high&provider_strength=openai&model_strength=gpt-4.1&reasoning_strength=medium&runtime_agility=antigravity&provider_agility=openai&model_agility=ignored&ext_model_agility=gemini-2.5-flash&reasoning_agility=low")
	saveBody := rec.Body.String()
	for _, want := range []string{"Profiles saved.", `id="agents-panel-profiles"`, "Custom model", "ACP: Antigravity", "Reasoning: Low", "2 / 3", "Delegation paused", "Antigravity · gemini-2.5-flash · Low"} {
		if !strings.Contains(saveBody, want) {
			t.Fatalf("expected %q on Agents->Profiles after save", want)
		}
	}
	if ctrl.savedProfiles == nil || ctrl.savedProfiles.SubagentsEnabled || ctrl.savedProfiles.Runtime != "protonman" || ctrl.savedProfiles.ReasoningEffort != "high" {
		t.Fatalf("savedProfiles = %#v", ctrl.savedProfiles)
	}
	if got := ctrl.savedProfiles.Subagents[0]; got.Profile != "strength" || !got.Mutating || got.ShortLabel != "STR" || got.Runtime != "" || got.Provider != "openai" || got.Model != "gpt-4.1" || got.ReasoningEffort != "medium" {
		t.Fatalf("strength override = %#v", got)
	}
	if got := ctrl.savedProfiles.Subagents[1]; got.Profile != "agility" || got.Runtime != "antigravity" || got.Provider != "" || got.Model != "" || got.ReasoningEffort != "low" {
		t.Fatalf("agility override = %#v", got)
	}
	if got := ctrl.snap.AgentDefaultModels[controller.ProtonmanAgentID]; got != "gpt-4.1" {
		t.Fatalf("protonman default model = %q, want gpt-4.1", got)
	}
	if got := ctrl.snap.AgentProfileModels["agility"]; got != "gemini-2.5-flash" {
		t.Fatalf("agility external model = %q, want gemini-2.5-flash", got)
	}

	// Switching agility back to protonman clears its external model override; custom external root model saves cleanly.
	rec = postForm(h, "/actions/settings/profiles", "subagentsEnabled=true&profile=universal&runtime=antigravity&root_ext_model=custom-agy-model&reasoningEffort=auto&runtime_agility=protonman&reasoning_agility=auto")
	extRootBody := rec.Body.String()
	if got := ctrl.snap.AgentProfileModels["agility"]; got != "" {
		t.Fatalf("expected agility ext model cleared when switched back to protonman, got %q", got)
	}
	if got := ctrl.snap.AgentDefaultModels[controller.AntigravityAgentID]; got != "custom-agy-model" {
		t.Fatalf("antigravity default model = %q, want custom-agy-model", got)
	}
	if !strings.Contains(extRootBody, `value="custom-agy-model"`) || !strings.Contains(extRootBody, `Antigravity · custom-agy-model · Auto`) {
		t.Fatalf("expected custom root external model input rendered after save")
	}

	// Missing provider flags card clearly; disconnected state disables form.
	ctrl.snap.ProfileSettings.Subagents[0].Provider = "deleted-gw"
	ctrl.snap.Connection = controller.ConnectionReconnecting
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/agents?sub=profiles", nil))
	discBody := rec.Body.String()
	for _, want := range []string{"Provider missing", "Local Protonman runtime is disconnected", `<fieldset class="perm-fieldset" disabled>`} {
		if !strings.Contains(discBody, want) {
			t.Fatalf("disconnected/missing-provider view missing %q", want)
		}
	}

	// Verify load-models route + hidden live catalog element + auto refresh on opening Profiles.
	beforeAll := ctrl.allModelsRefreshed
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/agents?sub=profiles", nil))
	if ctrl.allModelsRefreshed != beforeAll+1 {
		t.Fatalf("opening Profiles should trigger RefreshAllProfileModelsAsync (got %d, want %d)", ctrl.allModelsRefreshed, beforeAll+1)
	}
	if !strings.Contains(rec.Body.String(), `id="profiles-model-catalog"`) || !strings.Contains(rec.Body.String(), `hx-post="/actions/settings/profiles/load-models"`) {
		t.Fatal("Profiles tab missing #profiles-model-catalog or load-models button")
	}
	rec = postForm(h, "/actions/settings/profiles/load-models", "agentId=antigravity")
	if len(ctrl.refreshedModels) != 1 || ctrl.refreshedModels[0] != "antigravity" {
		t.Fatalf("load-models connected agent = %#v, want [antigravity]", ctrl.refreshedModels)
	}
	if !strings.Contains(rec.Body.String(), "Loading models from Antigravity via ACP") {
		t.Fatalf("unexpected load-models status notice")
	}
	rec = postForm(h, "/actions/settings/profiles/load-models", "agentId=antigravity&keepForm=1")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("keepForm load-models status = %d, want 204", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("expected empty body on keepForm=1 load-models, got %q", rec.Body.String())
	}
	// Verify agent states JSON, live runtime helper, and provider-grouped <optgroup> options.
	ctrl.snap.AgentDefaultModels[controller.AntigravityAgentID] = ""
	ctrl.snap.AgentAvailableModels[controller.AntigravityAgentID] = []string{
		"mystery-x", "gemini-2.5-flash", "openai/gpt-4.1", "claude-sonnet-4", "gemini-2.5-pro",
	}
	ctrl.snap.State.Sessions[0].AvailableModels = []string{
		"mystery-x", "gemini-2.5-flash", "openai/gpt-4.1", "claude-sonnet-4",
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/agents?sub=profiles", nil))
	groupedBody := rec.Body.String()
	for _, want := range []string{`data-agent-states=`, `data-runtime-help="strength"`} {
		if !strings.Contains(groupedBody, want) {
			t.Fatalf("Profiles tab missing %q", want)
		}
	}
	agyStart := strings.Index(groupedBody, `data-model-select="root_ext_model"`)
	if agyStart < 0 {
		t.Fatal("missing root external model select")
	}
	agyChunk := groupedBody[agyStart:]
	for _, want := range []string{
		`<optgroup label="Anthropic (1)">`,
		`<optgroup label="Google (2)">`,
		`<optgroup label="OpenAI (1)">`,
		`<optgroup label="Other (1)">`,
	} {
		if !strings.Contains(agyChunk, want) {
			t.Fatalf("root external model select missing %q", want)
		}
	}
	if strings.Index(agyChunk, `label="Anthropic (1)"`) > strings.Index(agyChunk, `label="Google (2)"`) ||
		strings.Index(agyChunk, `label="Google (2)"`) > strings.Index(agyChunk, `label="OpenAI (1)"`) ||
		strings.Index(agyChunk, `label="OpenAI (1)"`) > strings.Index(agyChunk, `label="Other (1)"`) {
		t.Fatal("expected provider optgroups sorted alphabetically with Other last")
	}

	// Composer model popover groups models by provider as well.
	composerUI := newUIState("mocha")
	composerUI.view = "session"
	composerUI.composerMenu = "model"
	compH := newHandler(ctrl, composerUI)
	compRec := httptest.NewRecorder()
	compH.ServeHTTP(compRec, httptest.NewRequest(http.MethodGet, "/", nil))
	compBody := compRec.Body.String()
	for _, want := range []string{`class="comp-pop-group-label"`, `<span>Anthropic</span>`, `<span>Google</span>`, `<span>OpenAI</span>`, `<span>Other</span>`} {
		if !strings.Contains(compBody, want) {
			t.Fatalf("Composer model popover missing %q", want)
		}
	}

	// CSS prevents horizontal overflow inside profile-override-grid and JS toggles runtime fields.
	cssRec := httptest.NewRecorder()
	h.ServeHTTP(cssRec, httptest.NewRequest(http.MethodGet, "/assets/app.css", nil))
	if !strings.Contains(cssRec.Body.String(), `.profile-override-grid .q-input`) {
		t.Fatal("app.css missing .profile-override-grid .q-input min-width override")
	}
	jsRec := httptest.NewRecorder()
	h.ServeHTTP(jsRec, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	if !strings.Contains(jsRec.Body.String(), `data-profile-runtime`) {
		t.Fatal("app.js missing data-profile-runtime handler")
	}
}

func TestInputComponentColorAndFlowFixes(t *testing.T) {
	ctrl := newFakeController()
	ctrl.snap.State.QuestionInbox = []desktopstate.QuestionRequest{
		{
			RequestID: "q-input-1",
			Questions: []desktopstate.QuestionItemState{{Question: "Pick one?", Options: []string{"A", "B"}}},
		},
	}
	ctrl.snap.State.Sessions[0].Title = "Original Title"
	h := newHandler(ctrl, newUIState("mocha"))

	// Tokens expose color-scheme and WCAG 1.4.11 --outline-control across all themes.
	tokRec := httptest.NewRecorder()
	h.ServeHTTP(tokRec, httptest.NewRequest(http.MethodGet, "/assets/tokens.css", nil))
	tokCSS := tokRec.Body.String()
	for _, want := range []string{"color-scheme: dark;", "color-scheme: light;", "--outline-control: #6c7086;", "--outline-control: #7c7f93;", "--outline-control: #838ba7;", "--outline-control: #6e738d;"} {
		if !strings.Contains(tokCSS, want) {
			t.Fatalf("tokens.css missing %q", want)
		}
	}

	// CSS resets select, restores input text/placeholder color, focus rings, and readonly/disabled cues.
	cssRec := httptest.NewRecorder()
	h.ServeHTTP(cssRec, httptest.NewRequest(http.MethodGet, "/assets/app.css", nil))
	css := cssRec.Body.String()
	for _, want := range []string{
		"button, input, textarea, select { font: inherit; color: inherit; }",
		".q-input::placeholder, .term-input::placeholder, .q-textarea::placeholder",
		".q-input.mono-sub, .q-textarea.mono-sub { color: var(--fg); }",
		".q-input[readonly], .q-textarea[readonly]",
		".q-other-row:focus-within",
		"border-color: var(--primary);\n  box-shadow: 0 0 0 1px var(--primary);",
	} {
		if !strings.Contains(css, want) {
			t.Fatalf("app.css missing %q", want)
		}
	}

	// JS guards attachment-only Enter, empty suggest Enter, SSH hidden disabled/required, secret caret, dirty Esc, and duplicate submit.
	jsRec := httptest.NewRecorder()
	h.ServeHTTP(jsRec, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	js := jsRec.Body.String()
	for _, want := range []string{
		"hasAttachments",
		"data-unsaved-esc",
		"setFormSubmitPending",
		"ctrl.required = isConfig",
		"secretInp.setSelectionRange",
		"dirtyFormsSelector",
	} {
		if !strings.Contains(js, want) {
			t.Fatalf("app.js missing %q", want)
		}
	}

	// Provider API key label does not wrap eye button; error keeps non-secret draft and never echoes secret.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/providers/detail?mode=new", nil))
	provHTML := rec.Body.String()
	if !strings.Contains(provHTML, `<label for="providerApiKey">API key</label>`) {
		t.Fatalf("provider detail missing explicit label for providerApiKey")
	}
	rec = postForm(h, "/actions/settings/provider", "providerName=my-gw&providerType=anthropic&baseURL=&apiKey=sk-secret-value&defaultModel=claude-sonnet")
	provErr := rec.Body.String()
	for _, want := range []string{`value="my-gw"`, `value="anthropic" selected`, `value="claude-sonnet"`, "data-dirty", "Re-enter API key"} {
		if !strings.Contains(provErr, want) {
			t.Fatalf("provider error response missing %q", want)
		}
	}
	if strings.Contains(provErr, "sk-secret-value") {
		t.Fatal("provider error response echoed raw secret")
	}

	// MCP error keeps draft values.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/mcp/detail?mode=new", nil))
	rec = postForm(h, "/actions/settings/mcp", "name=my-mcp&command=&argsJSON=-y%0Apkg&envJSON=API_TOKEN")
	mcpErr := rec.Body.String()
	for _, want := range []string{`value="my-mcp"`, "-y\npkg", "API_TOKEN", "data-dirty"} {
		if !strings.Contains(mcpErr, want) {
			t.Fatalf("mcp error response missing %q", want)
		}
	}

	// SSH invalid port preserves draft and toggles disabled/required for config vs key mode.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/modals/settings/remote/detail?mode=new", nil))
	rec = postForm(h, "/actions/ssh/save", "name=Bastion&authMethod=config&configHost=prod-b&port=99999&user=ops&remoteWorkspace=/srv/app")
	sshErr := rec.Body.String()
	for _, want := range []string{`value="Bastion"`, `value="prod-b"`, `value="99999"`, `value="ops"`, `value="/srv/app"`, `name="host"`, `disabled`, `required`, "data-dirty"} {
		if !strings.Contains(sshErr, want) {
			t.Fatalf("ssh error response missing %q", want)
		}
	}

	// Profiles reports all invalid subagent profiles at once instead of stopping at the first.
	rec = postForm(h, "/actions/settings/profiles", "subagentsEnabled=true&profile=universal&runtime=protonman&reasoningEffort=auto&provider_strength=openai&model_agility=fast")
	if body := rec.Body.String(); !strings.Contains(body, "strength: set both provider and model") || !strings.Contains(body, "agility: set both provider and model") {
		t.Fatalf("expected both profile validation errors, got %.500s", body)
	}

	// Question Other badge is linked via <label for=...>.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if qRec := postForm(h, "/actions/session/select", "hostId=protonman&agentId=protonman&projectId=p1&sessionId=s1"); !strings.Contains(qRec.Body.String(), `<label class="q-num" for="q-other-q-input-1">`) {
		t.Fatalf("question other badge not associated with input")
	}

	// Blank session rename keeps rename input open instead of silently discarding.
	_ = postForm(h, "/actions/session/rename-start", "sessionId=s1")
	renEmpty := postForm(h, "/actions/session/rename", "agentId=protonman&sessionId=s1&title=+++")
	if !strings.Contains(renEmpty.Body.String(), `id="sessRenameInput"`) {
		t.Fatal("blank rename should keep rename input open")
	}
	if len(ctrl.renamedSessions) != 0 {
		t.Fatalf("blank rename should not invoke RenameSession: %#v", ctrl.renamedSessions)
	}
}
