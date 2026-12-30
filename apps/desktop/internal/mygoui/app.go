//go:build desktop_mygo

package mygoui

import (
	"context"
	"runtime"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/preferences"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshservice"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/updateservice"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

// Run launches the native MyGo desktop client backed by the shared ACP controller.
func Run(
	ctx context.Context,
	mcpIntegrations userstores.MCPIntegrations,
	prefs *preferences.DesktopPreferences,
	projectSettings userstores.ProjectSettings,
	sshConnections *sshservice.SSHConnections,
	updates *updateservice.Service,
	terminalServices ...*terminalservice.Terminals,
) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var termSvc *terminalservice.Terminals
	if len(terminalServices) > 0 {
		termSvc = terminalServices[0]
	}

	var st *appStore
	coalescer := desktopview.NewRefreshCoalescer(desktopview.RefreshCoalesceDelay, func() {
		if st != nil {
			st.notify()
		}
	})
	defer coalescer.Stop()

	ctrl := controller.New(runCtx, coalescer.Notify, mcpIntegrations, prefs, terminalServices...)
	ctrl.SetProjectSettings(projectSettings)
	ctrl.SetSSHConnections(sshConnections)
	if updates != nil {
		ctrl.SetUpdateService(updates)
	}
	defer ctrl.Close()

	initialTheme := "mocha"
	if prefs != nil {
		if pt := prefs.Snapshot().Theme; pt != "" {
			initialTheme = desktopview.NormalizeTheme(pt)
		}
	}
	st = newAppStore(ctrl, initialTheme, termSvc)
	st.quitApp = func() {
		mygo.App.Quit()
	}

	var appDone atomic.Bool
	exited := make(chan struct{})

	mygo.App.OnQuit(func() {
		if st.termHost != nil {
			st.termHost.closeAll()
		}
		coalescer.Stop()
		cancel()
	})

	mygo.App.WhenReady(func() {
		winOpts := mygo.WindowOptions{
			Title:         "Protonman",
			Width:         1200,
			Height:        720,
			MinWidth:      760,
			MinHeight:     600,
			StateKey:      "protonman-main",
			TitleBarStyle: mygo.TitleBarHidden,
			Content: ui.View(func(c *ui.Context) {
				renderShell(c, st)
			}),
		}
		if runtime.GOOS == "darwin" {
			// Use TitleBarHidden with an explicit TrafficLightPosition instead of
			// an empty HiddenInset NSToolbar so macOS keeps the traffic lights
			// vertically centered inside the single-tier header.
			winOpts.TrafficLightPosition = &mygo.Point{X: 16, Y: 16}
		}
		win := mygo.NewWindow(winOpts)
		st.setWindow(win)

		win.OnFileDrop(func(e *mygo.FileDropEvent) {
			if e != nil && len(e.Paths) > 0 {
				win.Update(func() {
					st.addDraftAttachmentPaths(e.Paths)
				})
			}
		})

		st.pickImages = func() ([]string, error) {
			return mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent:   win,
				Title:    "Attach images",
				Multiple: true,
				Filters: []mygo.FileFilter{
					{Name: "Images", MIMETypes: []string{"image/*"}, Extensions: []string{"png", "jpg", "jpeg", "webp", "gif"}},
				},
			})
		}

		st.pickFolders = func() ([]string, error) {
			return mygo.Dialog.Open(mygo.OpenDialogOptions{
				Parent:            win,
				Title:             "Add project folders",
				Directory:         true,
				Multiple:          true,
				CreateDirectories: true,
			})
		}

		st.syncNow()

		go func() {
			select {
			case <-exited:
				return
			case <-runCtx.Done():
				if !appDone.Load() {
					win.Close()
				}
			}
		}()

		if updates != nil {
			updates.SetCallbacks(ctrl.BumpUpdateRevision, func() {
				mygo.App.Quit()
			})
			updates.Start(runCtx)
		}
	})

	err := mygo.App.Run()
	appDone.Store(true)
	close(exited)
	return err
}
