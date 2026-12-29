//go:build desktop_wails

package wailsdesktop

import (
	"context"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/preferences"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshservice"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/updateservice"
	"github.com/phongsathornpt/protonman/packages/shared/pathutil"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

type nativeTermAttachment struct {
	mu           sync.Mutex
	shuttingDown bool
	feeder       *nativeTermFeeder
}

func (a *nativeTermAttachment) attach(
	ui *uiState,
	termSvc *terminalservice.Terminals,
	initialTheme string,
	getWindow func() unsafe.Pointer,
	newHost func(unsafe.Pointer, nativeTermCallbacks) nativeTermHost,
	callbacks nativeTermCallbacks,
) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	ui.mu.Lock()
	skip := a.shuttingDown || ui.nativeTerm != nil
	ui.mu.Unlock()
	if skip {
		return false
	}
	nativeWin := getWindow()
	if nativeWin == nil {
		return false
	}
	host := newHost(nativeWin, callbacks)
	if host == nil || !host.Supported() {
		return false
	}
	host.SetTheme(initialTheme)
	feeder := newNativeTermFeeder(func(termID string, data []byte) {
		ui.mu.Lock()
		h := ui.nativeTerm
		activeID := ui.nativeTermActiveID
		ui.mu.Unlock()
		// Only feed the currently tracked active terminal so background
		// sessions never allocate leaking SwiftTerm views.
		if h != nil && h.Supported() && activeID != "" && termID == activeID {
			h.FeedBytes(termID, data)
		}
	})
	ui.mu.Lock()
	if a.shuttingDown || ui.nativeTerm != nil {
		ui.mu.Unlock()
		feeder.Stop()
		host.Destroy()
		return false
	}
	ui.nativeTerm = host
	ui.nativeTermTheme = initialTheme
	a.feeder = feeder
	if termSvc != nil {
		ui.termRawHistory = termSvc.RawHistory
	}
	ui.mu.Unlock()
	if termSvc != nil {
		termSvc.SetRawOutputHandler(func(id string, data []byte) {
			ui.mu.Lock()
			activeID := ui.nativeTermActiveID
			ui.mu.Unlock()
			if activeID == "" || id != activeID {
				return
			}
			feeder.Enqueue(id, data)
		})
		termSvc.SetSuppressOutputNotify(true)
	}
	return true
}

func (a *nativeTermAttachment) shutdown(ui *uiState, termSvc *terminalservice.Terminals) {
	a.mu.Lock()
	if termSvc != nil {
		termSvc.SetSuppressOutputNotify(false)
		termSvc.SetRawOutputHandler(nil)
	}
	ui.mu.Lock()
	a.shuttingDown = true
	host := ui.nativeTerm
	ui.nativeTerm = nil
	feeder := a.feeder
	a.feeder = nil
	ui.mu.Unlock()
	a.mu.Unlock()
	if feeder != nil {
		feeder.Stop()
	}
	if host != nil {
		host.Destroy()
	}
}

func Run(ctx context.Context, mcpIntegrations userstores.MCPIntegrations, preferences *preferences.DesktopPreferences, projectSettings userstores.ProjectSettings, sshConnections *sshservice.SSHConnections, updates *updateservice.Service, terminalServices ...*terminalservice.Terminals) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var termSvc *terminalservice.Terminals
	if len(terminalServices) > 0 {
		termSvc = terminalServices[0]
	}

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
	if updates != nil {
		ctrl.SetUpdateService(updates)
	}
	defer ctrl.Close()

	initialTheme := "mocha"
	if preferences != nil {
		if prefTheme := preferences.Snapshot().Theme; prefTheme != "" {
			initialTheme = normalizeTheme(prefTheme)
		}
	}
	ui := newUIState(initialTheme)
	handler := newHandler(ctrl, ui)

	var termAttach nativeTermAttachment
	wailsApp = application.New(application.Options{
		Name:        "Protonman",
		Description: "Protonman desktop client (Wails v3.2 + Templ + HTMX v4)",
		Assets: application.AssetOptions{
			Handler:        handler,
			DisableLogging: true,
		},
		OnShutdown: func() {
			termAttach.shutdown(ui, termSvc)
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
		key := ui.activeDraftKey(ctrl.Snapshot())
		if len(valid) == 0 {
			ui.setDraftError(key, "Only PNG, JPEG, WebP, or GIF images can be attached.")
			wailsApp.Event.Emit("proton:refresh")
			return
		}
		ui.addDraftAttachmentPaths(key, valid)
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

	attachNativeTerm := func() {
		attached := termAttach.attach(ui, termSvc, initialTheme, window.NativeWindow, newNativeTermHost, nativeTermCallbacks{
			OnInput: func(termID string, data []byte) {
				ctrl.WriteTerminal(termID, data)
			},
			OnResize: func(termID string, cols, rows int) {
				ctrl.ResizeTerminal(termID, cols, rows)
			},
			OnShortcut: func(shortcutID int) {
				if shortcutID == 1 {
					ui.mu.Lock()
					ui.searchOpen = !ui.searchOpen
					if ui.searchOpen {
						ui.sidebarCollapsed = false
						ui.closePopoversLocked()
					} else {
						ui.query = ""
					}
					ui.mu.Unlock()
					wailsApp.Event.Emit("proton:refresh")
				}
			},
		})
		if attached {
			wailsApp.Event.Emit("proton:refresh")
		}
	}

	window.OnWindowEvent(events.Common.WindowFocus, func(_ *application.WindowEvent) {
		attachNativeTerm()
	})

	if updates != nil {
		updates.SetCallbacks(ctrl.BumpUpdateRevision, func() {
			wailsApp.Quit()
		})
		updates.Start(runCtx)
	}

	window.Show()
	attachNativeTerm()
	err := wailsApp.Run()
	appDone.Store(true)
	close(exited)
	return err
}
