//go:build desktop || desktop_gio

package shell

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func TestSidebarStatesCapture(t *testing.T) {
	captureDir := os.Getenv("PROTONMAN_CAPTURE_DIR")
	if captureDir == "" {
		t.Skip("PROTONMAN_CAPTURE_DIR not set")
	}
	if err := os.MkdirAll(captureDir, 0o755); err != nil {
		t.Fatalf("mkdir capture dir: %v", err)
	}

	base := desktopCaptureSnapshot()
	base.State.Sessions = append(base.State.Sessions,
		desktopstate.SessionState{
			ID: "s2", ProjectID: "project", AgentID: controller.ProtonmanAgentID,
			Title: "Sidebar redesign", Workspace: "/workspaces/protonman", WorkspaceName: "Protonman",
			Status: desktopstate.TaskCompleted, LastActivityAt: time.Unix(100, 0),
			Runtime: desktopstate.RuntimeSettingsState{Provider: "protonman", Model: "coding-model", Reasoning: "high", LowConcurrency: "auto"},
		},
		desktopstate.SessionState{
			ID: "s3", ProjectID: "project", AgentID: controller.ProtonmanAgentID,
			Title: "Tune macOS title bar", Workspace: "/workspaces/protonman", WorkspaceName: "Protonman",
			Status: desktopstate.TaskCompleted, LastActivityAt: time.Unix(90, 0),
			Runtime: desktopstate.RuntimeSettingsState{Provider: "protonman", Model: "coding-model", Reasoning: "high", LowConcurrency: "auto"},
		},
	)
	base.State.Projects = append(base.State.Projects,
		desktopstate.ProjectState{ID: "docs", Name: "Proton Docs", Folders: []desktopstate.ProjectFolder{{Path: "/workspaces/proton-docs"}}},
	)

	newSession := desktopCaptureSnapshot()
	newSession.Revision = base.Revision + 1
	newSession.State.Sessions = append(newSession.State.Sessions,
		desktopstate.SessionState{
			ID: "session-new", ProjectID: "project", AgentID: controller.ProtonmanAgentID,
			Title: "Session 8f2c", Workspace: "/workspaces/protonman", WorkspaceName: "Protonman",
			Status: desktopstate.TaskIdle, LastActivityAt: time.Unix(200, 0),
			Runtime: desktopstate.RuntimeSettingsState{Provider: "protonman", Model: "coding-model", Reasoning: "medium", LowConcurrency: "auto"},
		},
	)
	newSession.State.ActiveSessionID = "session-new"
	newSession.State.ActiveAgentID = controller.ProtonmanAgentID

	type env struct {
		view     *Shell
		snapshot *controller.Snapshot
		gtx      *layout.Context
		ops      *op.Ops
		router   *input.Router
		render   func()
	}

	captureState := func(t *testing.T, name string, setup func(e *env)) {
		t.Run(name, func(t *testing.T) {
			const width, height = 1360, 800
			win, err := headless.NewWindow(width, height)
			if err != nil {
				t.Skipf("headless window unavailable: %v", err)
			}
			defer win.Release()

			snapshot := base
			view := New(NewTheme("mocha"), Bindings{})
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
			e := &env{view: view, snapshot: &snapshot, gtx: &gtx, ops: &ops, router: &router, render: render}
			setup(e)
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
		})
	}

	captureState(t, "desktop-macos-home", func(e *env) {
		e.view.sidebarData.HomeButton().Click()
		e.render() // toggles menu during layout; next frame renders it
	})

	captureState(t, "desktop-macos-search", func(e *env) {
		e.view.sidebarData.SearchToggleButton().Click()
		e.render() // expands search and keeps it focused in the same frame
		e.router.Queue(key.EditEvent{Text: "re"})
		e.render() // applies the query before the captured frame
		if query := e.view.sidebarData.SearchQuery(); query != "re" {
			t.Fatalf("search query = %q, want re", query)
		}
	})

	captureState(t, "desktop-macos-new-session", func(e *env) {
		e.view.bind.NewSession = func() {
			*e.snapshot = newSession
		}
		e.view.sidebarData.NewSessionButton().Click()
		e.render() // triggers the binding and swaps in the new session snapshot
	})
}
