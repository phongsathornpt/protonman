//go:build desktop || desktop_gio

package shell

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	settingscomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/settings"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	"github.com/phongsathornpt/protonman/internal/core/sshconnection"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func phase2CaptureSnapshot() controller.Snapshot {
	return controller.Snapshot{
		Connection: controller.ConnectionConnected, Status: "Connected", HistoryState: controller.HistoryStateLoaded, Revision: 1,
		State: desktopstate.State{
			ActiveProjectID: "workspace-design-review", ActiveSessionID: "session", ActiveAgentID: controller.ProtonmanAgentID,
			Projects: []desktopstate.ProjectState{{
				ID: "workspace-design-review", Name: "design-review", WorkspaceKey: "workspace-7f9c2a",
				Folders: []desktopstate.ProjectFolder{
					{Path: "/workspaces/design-review", Primary: true, Label: "Workspace", Description: "ACP cwd · project root", Access: "read_write", Available: true},
					{Path: "/workspaces/design-review/frontend", Label: "Frontend", Description: "Web client", Access: "read_write", Available: true},
					{Path: "/workspaces/design-review/backend", Label: "Backend", Description: "API service", Access: "read_only", Available: true},
				},
			}},
			Sessions: []desktopstate.SessionState{{
				ID: "session", ProjectID: "workspace-design-review", AgentID: controller.ProtonmanAgentID,
				Title: "Debug staging frontend", Workspace: "/workspaces/design-review", WorkspaceName: "design-review",
				Status: desktopstate.TaskCompleted, LastActivityAt: time.Unix(400, 0),
				Runtime: desktopstate.RuntimeSettingsState{Provider: "protonman", Model: "coding-model", Reasoning: "high", LowConcurrency: "auto"},
				Timeline: []desktopstate.TimelineItem{
					{ID: "u1", Kind: desktopstate.TimelineUser, Text: "Compare these screenshots and refine the desktop experience."},
					{ID: "a1", Kind: desktopstate.TimelineAssistant, Text: "I checked the staging workspace and captured both themes for comparison."},
				},
			}},
		},
		PermissionSettings: controller.PermissionSettingsSnapshot{
			Mode: "ask", DefaultAction: "ask",
			Rules: []controller.PermissionRuleSnapshot{
				{Action: "deny", Tool: "bash", Pattern: "rm -rf*"},
				{Action: "ask", Tool: "bash", Pattern: "git push*"},
				{Action: "allow", Tool: "read", Pattern: "**/*.md"},
			},
			ProtectedPaths: []string{".git/**", "secrets/**", "*.pem"},
			Approval: controller.PermissionApprovalSnapshot{
				SessionGrants: true, InteractiveReview: true, OutsideWorkspaceWrites: true,
			},
		},
		PermissionSettingsLoaded: true,
		SSHConnections: []controller.SSHConnectionSnapshot{
			{
				Profile: sshconnection.Profile{
					ID: "staging", Name: "staging-frontend", Host: "staging.example.com", Port: 22, User: "ubuntu",
					AuthMethod: sshconnection.AuthKey, PrivateKeyPath: "~/.ssh/id_ed25519",
					RemoteWorkspace: "/srv/app/design-review", KeepAlive: true,
				},
				State: "connected", LatencyMs: 42, AuthMethod: "publickey", HostKey: "SHA256:8f2c…a91d",
				ConnectedAt: time.Now().Add(-14*time.Minute - 32*time.Second),
				Logs: []controller.SSHLogSnapshot{
					{At: time.Now(), Text: "Connected to ubuntu@staging.example.com:22"},
					{At: time.Now(), Text: "Host key verified (SHA256:8f2c…a91d)"},
					{At: time.Now(), Text: "Authenticated with publickey"},
					{At: time.Now(), Text: "Shell ready · /srv/app/design-review"},
					{At: time.Now(), Text: "port forwards: none"},
				},
			},
			{
				Profile: sshconnection.Profile{
					ID: "prod", Name: "production-api", Host: "prod.example.com", Port: 2222, User: "deploy",
					AuthMethod: sshconnection.AuthKey, PrivateKeyPath: "~/.ssh/id_ed25519", RemoteWorkspace: "/srv/api",
				},
				State: "disconnected",
			},
			{
				Profile: sshconnection.Profile{
					ID: "devbox", Name: "local-devbox", Host: "192.168.1.24", Port: 22, User: "dev",
					AuthMethod: sshconnection.AuthAgent, RemoteWorkspace: "/home/dev/app",
				},
				State: "disconnected",
			},
		},
	}
}

func writePhase2CaptureImage(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 420, 280))
	for y := 0; y < 280; y++ {
		for x := 0; x < 420; x++ {
			dx := float64(x-210) / 210
			dy := float64(y-140) / 140
			dist := dx*dx + dy*dy
			glow := 1 - dist
			if glow < 0 {
				glow = 0
			}
			if glow > 1 {
				glow = 1
			}
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(30 + 40*glow),
				G: uint8(70 + 120*glow),
				B: uint8(95 + 130*glow),
				A: 255,
			})
		}
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, img); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestPhase2Capture(t *testing.T) {
	captureDir := os.Getenv("PROTONMAN_CAPTURE_DIR")
	if captureDir == "" {
		t.Skip("PROTONMAN_CAPTURE_DIR not set")
	}
	if err := os.MkdirAll(captureDir, 0o755); err != nil {
		t.Fatalf("mkdir capture dir: %v", err)
	}

	const width, height = 1600, 1000
	capture := func(name, themeMode string, scrollDown bool, setup func(view *Shell, snapshot *controller.Snapshot)) {
		t.Helper()
		win, err := headless.NewWindow(width, height)
		if err != nil {
			t.Skipf("headless window unavailable: %v", err)
		}
		defer win.Release()
		snapshot := phase2CaptureSnapshot()
		view := New(NewTheme(themeMode), Bindings{})
		view.SetWindowChromeStyle(WindowChromeMacOS)
		var ops op.Ops
		var router input.Router
		gtx := layout.Context{
			Ops:         &ops,
			Constraints: layout.Exact(image.Pt(width, height)),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Now:         time.Unix(1, 0),
			Source:      router.Source(),
		}
		render := func() {
			ops.Reset()
			view.Layout(gtx, snapshot)
			router.Frame(gtx.Ops)
			if err := win.Frame(gtx.Ops); err != nil {
				t.Fatalf("win.Frame failed: %v", err)
			}
		}
		render()
		setup(view, &snapshot)
		render()
		if scrollDown {
			router.Queue(pointer.Event{
				Kind:     pointer.Scroll,
				Source:   pointer.Mouse,
				Position: f32.Pt(800, 460),
				Scroll:   f32.Pt(0, 900),
			})
			render()
		}
		render()
		img := image.NewRGBA(image.Rect(0, 0, width, height))
		if err := win.Screenshot(img); err != nil {
			t.Fatalf("win.Screenshot failed: %v", err)
		}
		path := filepath.Join(captureDir, name+".png")
		file, err := os.Create(path)
		if err != nil {
			t.Fatalf("create capture: %v", err)
		}
		if err := png.Encode(file, img); err != nil {
			file.Close()
			t.Fatalf("encode capture: %v", err)
		}
		if err := file.Close(); err != nil {
			t.Fatalf("close capture: %v", err)
		}
	}

	capture("m1-project-settings-our", "mocha", false, func(view *Shell, _ *controller.Snapshot) {
		view.openProjectSettings("workspace-design-review")
	})
	capture("m3-permissions-our", "mocha", false, func(view *Shell, _ *controller.Snapshot) {
		view.openSettingsModalAt(settingscomponent.PermissionsTab)
	})
	capture("m3-permissions-remote-mocha", "mocha", false, func(view *Shell, snapshot *controller.Snapshot) {
		remote := snapshot.State.Sessions[0]
		remote.ID = "session-remote"
		remote.AgentID = "ssh:staging"
		remote.Workspace = "/srv/app/design-review"
		snapshot.State.Sessions[0] = remote
		snapshot.State.ActiveSessionID = "session-remote"
		snapshot.State.ActiveAgentID = "ssh:staging"
		view.openSettingsModalAt(settingscomponent.PermissionsTab)
	})
	capture("m3-permissions-rules-mocha", "mocha", false, func(view *Shell, _ *controller.Snapshot) {
		view.openSettingsModalAt(settingscomponent.PermissionsTab)
		view.settingsComponent.SetPermissionsSubTab(1)
	})
	capture("m3-permissions-safety-mocha", "mocha", false, func(view *Shell, _ *controller.Snapshot) {
		view.openSettingsModalAt(settingscomponent.PermissionsTab)
		view.settingsComponent.SetPermissionsSubTab(2)
	})
	capture("m3-permissions-policy-latte", "latte", false, func(view *Shell, _ *controller.Snapshot) {
		view.openSettingsModalAt(settingscomponent.PermissionsTab)
		view.settingsComponent.SetPermissionsSubTab(0)
	})
	capture("m5-auth-mocha", "mocha", false, func(view *Shell, snapshot *controller.Snapshot) {
		active := true
		snapshot.AuthState = "authenticated"
		snapshot.AuthStatusSupported = true
		snapshot.LogoutSupported = true
		snapshot.AuthAccounts = []controller.ACPAuthAccount{{
			Label: "Developer Account", Name: "Dev", Email: "dev@example.com", Organization: "Engineering",
			Active: &active,
		}}
		snapshot.AuthMethods = []controller.ACPAuthMethod{
			{ID: "login", Name: "Browser OAuth", Type: "agent", Description: "Opens your default browser to complete secure sign-in."},
			{ID: "terminal", Name: "Terminal Login", Type: "terminal"},
		}
		view.openSettingsModalAt(settingscomponent.AuthenticationTab)
	})
	capture("m6-mcp-mocha", "mocha", false, func(view *Shell, snapshot *controller.Snapshot) {
		snapshot.State.Integrations = []desktopstate.MCPIntegrationState{
			{Name: "filesystem", Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-filesystem", "."}},
			{Name: "github", Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-github"}, Env: []string{"GITHUB_PERSONAL_ACCESS_TOKEN"}},
		}
		view.openSettingsModalAt(settingscomponent.MCPTab)
		view.settingsComponent.MCPWidgets().FormVisible = true
		view.settingsComponent.MCPWidgets().SelectedName = "github"
	})
	dir := t.TempDir()
	capture("m2-image-show-our", "mocha", false, func(view *Shell, snapshot *controller.Snapshot) {
		snapshot.State.Sessions[0].Title = "Compare visual diffs"
		path := filepath.Join(dir, "mocha.png")
		writePhase2CaptureImage(t, path)
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		attachments := []desktopstate.AttachmentState{{
			ID: "att-1", Name: "mocha.png", Path: path, Width: 420, Height: 280, SizeBytes: info.Size(),
			MIME: "image/png", Format: "PNG", Source: "Composer attachment", SessionID: "session",
		}}
		snapshot.State.Sessions[0].Timeline[0].Attachments = attachments
		snapshot.State.Sessions[0].Timeline[0].Text = "Compare these screenshots"
		view.openTimelineImageViewer(attachments, 0)
	})
	capture("m4-ssh-connect-our", "mocha", false, func(view *Shell, snapshot *controller.Snapshot) {
		remote := snapshot.State.Sessions[0]
		remote.ID = "session-remote"
		remote.AgentID = "ssh:staging"
		remote.Workspace = "/srv/app/design-review"
		snapshot.State.Sessions[0] = remote
		snapshot.State.ActiveSessionID = "session-remote"
		snapshot.State.ActiveAgentID = "ssh:staging"
		snapshot.SSHConnections[1].State = "failed"
		snapshot.SSHConnections[1].Error = "REMOTE HOST IDENTIFICATION HAS CHANGED in known_hosts"
		view.openSSHConnect()
	})
	capture("m4-remote-detail-mocha", "mocha", false, func(view *Shell, snapshot *controller.Snapshot) {
		view.openSSHConnect()
		view.sshConnectComponent.EditProfile("staging")
	})
	capture("m4-remote-detail-bottom-mocha", "mocha", true, func(view *Shell, snapshot *controller.Snapshot) {
		view.openSSHConnect()
		view.sshConnectComponent.EditProfile("staging")
	})
	capture("m4-remote-list-latte", "latte", false, func(view *Shell, snapshot *controller.Snapshot) {
		snapshot.SSHConnections[1].State = "failed"
		snapshot.SSHConnections[1].Error = "REMOTE HOST IDENTIFICATION HAS CHANGED in known_hosts"
		view.openSSHConnect()
	})
	capture("m4-remote-detail-failed-latte", "latte", false, func(view *Shell, snapshot *controller.Snapshot) {
		snapshot.SSHConnections[1].State = "failed"
		snapshot.SSHConnections[1].Error = "REMOTE HOST IDENTIFICATION HAS CHANGED in known_hosts"
		snapshot.SSHConnections[1].Logs = []controller.SSHLogSnapshot{
			{At: time.Now(), Text: "Connecting to deploy@prod.example.com:2222"},
			{At: time.Now(), Text: "REMOTE HOST IDENTIFICATION HAS CHANGED"},
		}
		view.openSSHConnect()
		view.sshConnectComponent.EditProfile("prod")
	})
	capture("m4-remote-detail-log-latte", "latte", true, func(view *Shell, snapshot *controller.Snapshot) {
		snapshot.SSHConnections[1].State = "failed"
		snapshot.SSHConnections[1].Error = "REMOTE HOST IDENTIFICATION HAS CHANGED in known_hosts"
		snapshot.SSHConnections[1].Logs = []controller.SSHLogSnapshot{
			{At: time.Now(), Text: "Connecting to deploy@prod.example.com:2222"},
			{At: time.Now(), Text: "REMOTE HOST IDENTIFICATION HAS CHANGED"},
		}
		view.openSSHConnect()
		view.sshConnectComponent.EditProfile("prod")
	})
	capture("m4-remote-empty-mocha", "mocha", false, func(view *Shell, snapshot *controller.Snapshot) {
		snapshot.SSHConnections = nil
		view.openSSHConnect()
	})
	setupRemoteSidebar := func(view *Shell, snapshot *controller.Snapshot) {
		snapshot.SSHConnections[1].State = "failed"
		snapshot.SSHConnections[1].Error = "Host key mismatch"
		snapshot.State.Projects = append(snapshot.State.Projects, desktopstate.ProjectState{
			ID: "ssh:staging:workspace:/srv/app/design-review", Name: "design-review",
			DefaultAgentID: "ssh:staging", AgentIDs: []string{"ssh:staging"},
			Folders: []desktopstate.ProjectFolder{
				{Path: "/srv/app/design-review", Primary: true, Label: "Workspace", Access: "read_write", Available: true},
			},
		})
		snapshot.State.Sessions = append(snapshot.State.Sessions,
			desktopstate.SessionState{
				ID: "remote-s1", ProjectID: "ssh:staging:workspace:/srv/app/design-review", AgentID: "ssh:staging",
				Title: "Fix nginx proxy timeout", Workspace: "/srv/app/design-review", WorkspaceName: "design-review",
				Status: desktopstate.TaskCompleted, LastActivityAt: time.Unix(500, 0),
			},
			desktopstate.SessionState{
				ID: "remote-s2", ProjectID: "ssh:staging:workspace:/srv/app/design-review", AgentID: "ssh:staging",
				Title: "Audit API rate limits", Workspace: "/srv/app/design-review", WorkspaceName: "design-review",
				Status: desktopstate.TaskCompleted, LastActivityAt: time.Unix(480, 0),
			},
		)
		snapshot.State.ActiveProjectID = "ssh:staging:workspace:/srv/app/design-review"
		snapshot.State.ActiveSessionID = "remote-s1"
		snapshot.State.ActiveAgentID = "ssh:staging"
		snapshot.Revision++
		view.shellHostFilter = "ssh:staging"
	}
	capture("m7-sidebar-remote-mocha", "mocha", false, setupRemoteSidebar)
	capture("m7-sidebar-host-switcher-mocha", "mocha", false, func(view *Shell, snapshot *controller.Snapshot) {
		setupRemoteSidebar(view, snapshot)
		view.shellHostMenuOpen = true
	})
	capture("m7-sidebar-remote-picker-mocha", "mocha", false, func(view *Shell, snapshot *controller.Snapshot) {
		setupRemoteSidebar(view, snapshot)
		view.remotePickerMu.Lock()
		view.remotePickerOpen = true
		view.remotePickerAgentID = "ssh:staging"
		view.remotePickerHostLabel = "staging-frontend"
		view.remotePickerPath = "/srv/app"
		view.remotePickerParent = "/srv"
		view.remotePickerEntries = []controller.RemoteDirEntry{
			{Name: "design-review", Path: "/srv/app/design-review", IsGit: true},
			{Name: "billing-api", Path: "/srv/app/billing-api", IsGit: true},
			{Name: "infra-scripts", Path: "/srv/app/infra-scripts", IsGit: false},
		}
		view.remotePickerSelected = "/srv/app/billing-api"
		view.remotePickerMu.Unlock()
	})
	capture("m7-sidebar-remote-latte", "latte", false, setupRemoteSidebar)
	capture("m7-sidebar-search-mocha", "mocha", false, func(view *Shell, snapshot *controller.Snapshot) {
		setupRemoteSidebar(view, snapshot)
		view.sidebarData.SearchEditor().SetText("e")
		view.sidebarData.FocusSearch(layout.Context{
			Ops:         &op.Ops{},
			Constraints: layout.Exact(image.Pt(1600, 1000)),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		})
	})
	capture("m7-sidebar-error-mocha", "mocha", false, func(view *Shell, snapshot *controller.Snapshot) {
		setupRemoteSidebar(view, snapshot)
		snapshot.SSHConnections[0].State = "failed"
		snapshot.SSHConnections[0].Error = "Host key mismatch"
		snapshot.Revision++
	})
	capture("m1-project-settings-disconnected-mocha", "mocha", false, func(view *Shell, snapshot *controller.Snapshot) {
		setupRemoteSidebar(view, snapshot)
		snapshot.SSHConnections[0].State = "disconnected"
		snapshot.Revision++
		view.openProjectSettings("ssh:staging:workspace:/srv/app/design-review")
		view.projectSettingsComponent.Sync(view.projectSettingsInput(*snapshot))
	})
	capture("m1-project-settings-missing-mocha", "mocha", false, func(view *Shell, snapshot *controller.Snapshot) {
		snapshot.State.Projects[0].Folders[2].Available = false
		snapshot.Revision++
		view.openProjectSettings("workspace-design-review")
	})
	capture("m1-project-settings-latte", "latte", false, func(view *Shell, snapshot *controller.Snapshot) {
		view.openProjectSettings("workspace-design-review")
	})
}
