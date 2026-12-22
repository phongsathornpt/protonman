//go:build desktop_wails

package wailsdesktop

import (
	"context"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/controller"
	"github.com/phongsathornpt/protonman/internal/app"
	"github.com/phongsathornpt/protonman/internal/base/pathutil"
)

func Run(ctx context.Context, mcpIntegrations app.MCPIntegrations, preferences *app.DesktopPreferences, projectSettings app.ProjectSettings, sshConnections *app.SSHConnections, terminalServices ...*app.Terminals) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var wailsApp *application.App
	coalescer := newRefreshCoalescer(refreshCoalesceDelay, func() {
		if wailsApp != nil {
			wailsApp.Event.Emit("proton:refresh")
		}
	})
	defer coalescer.Stop()

	ctrl := controller.New(runCtx, coalescer.Notify, mcpIntegrations, preferences, terminalServices...)
	ctrl.SetProjectSettings(projectSettings)
	ctrl.SetSSHConnections(sshConnections)
	defer ctrl.Close()

	initialTheme := "mocha"
	if preferences != nil {
		if prefTheme := preferences.Snapshot().Theme; prefTheme != "" {
			initialTheme = normalizeTheme(prefTheme)
		}
	}
	ui := newUIState(initialTheme)
	handler := newHandler(ctrl, ui)

	wailsApp = application.New(application.Options{
		Name:        "Protonman",
		Description: "Protonman desktop client (Wails v3.1 + Templ + HTMX v4)",
		Assets: application.AssetOptions{
			Handler:        handler,
			DisableLogging: true,
		},
		OnShutdown: func() {
			coalescer.Stop()
			cancel()
		},
	})

	winOpts := application.WebviewWindowOptions{
		Name:           "main",
		Title:          "Protonman",
		Width:          1200,
		Height:         720,
		MinWidth:       760,
		MinHeight:      600,
		EnableFileDrop: true,
		URL:            "/",
	}
	if runtime.GOOS == "darwin" {
		winOpts.Mac = application.MacWindow{
			TitleBar: application.MacTitleBarHiddenInset,
		}
	}
	window := wailsApp.Window.NewWithOptions(winOpts)

	ui.mu.Lock()
	ui.pickImages = func() ([]string, error) {
		return wailsApp.Dialog.OpenFile().
			AttachToWindow(window).
			SetTitle("Attach images").
			AddFilter("Images", "*.png;*.jpg;*.jpeg;*.webp;*.gif").
			PromptForMultipleSelection()
	}
	ui.mu.Unlock()

	window.OnWindowEvent(events.Common.WindowFilesDropped, func(ev *application.WindowEvent) {
		files := ev.Context().DroppedFiles()
		if len(files) == 0 {
			return
		}
		valid := make([]string, 0, len(files))
		for _, p := range files {
			clean := filepath.Clean(p)
			if allowedImageMIME(pathutil.ImageMIMEForPath(clean)) {
				valid = append(valid, clean)
			}
		}
		if len(valid) == 0 {
			ui.mu.Lock()
			ui.draftError = "Only PNG, JPEG, WebP, or GIF images can be attached."
			ui.mu.Unlock()
			wailsApp.Event.Emit("proton:refresh")
			return
		}
		ui.addDraftAttachmentPaths(valid)
		wailsApp.Event.Emit("proton:refresh")
	})

	exited := make(chan struct{})
	var appDone atomic.Bool
	go func() {
		select {
		case <-exited:
			return
		case <-runCtx.Done():
			if !appDone.Load() {
				window.Close()
			}
		}
	}()

	// Memory-first: gently return unused Go heap pages after startup settle.
	go func() {
		t := time.NewTimer(15 * time.Second)
		defer t.Stop()
		select {
		case <-exited:
			return
		case <-runCtx.Done():
			return
		case <-t.C:
			debug.FreeOSMemory()
		}
	}()

	window.Show()
	err := wailsApp.Run()
	appDone.Store(true)
	close(exited)
	return err
}
