//go:build desktop || desktop_gio

package shell

import (
	"image"
	"os/exec"
	"runtime"

	"image/color"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	sidebarcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/sidebar"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
)

type sidebarRow = sidebarcomponent.Row

type sidebarRowsCache struct {
	cache sidebarcomponent.RowsCache
	model sidebarcomponent.Model
}

func (cache sidebarRowsCache) matches(state desktopstate.State) bool {
	model := cache.model
	model.State = state
	return cache.cache.Matches(model)
}

func (cache sidebarRowsCache) matchesWithOptions(state desktopstate.State, pinnedSessions []string, customTitles map[string]string) bool {
	model := cache.model
	model.State = state
	model.Pinned = pinnedSessions
	model.CustomTitles = customTitles
	return cache.cache.Matches(model)
}

const (
	sidebarSessionRow      = sidebarcomponent.SessionRow
	sidebarPinnedHeaderRow = sidebarcomponent.PinnedHeaderRow
)

func (s *Shell) layoutSidebar(gtx layout.Context, snapshot controller.Snapshot, width unit.Dp) layout.Dimensions {
	return s.sidebarData.Layout(gtx, s.sidebarViewInput(snapshot, width))
}

func (s *Shell) sidebarViewInput(snapshot controller.Snapshot, width unit.Dp) sidebarcomponent.ViewInput {
	input := sidebarcomponent.ViewInput{
		Snapshot: sidebarcomponent.Snapshot{
			State:          snapshot.State,
			PinnedSessions: snapshot.PinnedSessions, CustomTitles: snapshot.CustomTitles,
			FilterMode: snapshot.FilterMode, Revision: snapshot.Revision,
			Connection: string(snapshot.Connection), Status: snapshot.Status,
			CreatingSession: snapshot.CreatingSession,
			SessionsLoading: snapshot.SessionsLoading, SessionsError: snapshot.SessionsError,
		},
		Actions: sidebarcomponent.Actions{
			SelectSession:   s.bind.SelectSession,
			SelectProject:   s.bind.SelectProject,
			NewSession:      s.bind.NewSession,
			DeleteSession:   s.bind.DeleteSession,
			RenameSession:   s.bind.RenameSession,
			TogglePin:       s.bind.TogglePinSession,
			SetFilterMode:   s.bind.SetFilterMode,
			RefreshSessions: s.bind.RefreshSessions,
			OpenSettings:    s.openSettingsModal,
		},
		Chrome: s.sidebarChrome(),
		Width:  width,
	}
	if s.windowChrome == WindowChromeMacOS {
		input.WindowChromeHeight = macOSTitleBarHeight
		input.WindowControlsWidth = macOSTrafficLightZone
		input.OnWindowTitleDoubleClick = func() {
			s.bind.Window.ToggleMaximize(s.maximized)
		}
	}
	return input
}

func (s *Shell) sidebarChrome() sidebarcomponent.Chrome {
	return s.baseChrome()
}

func (s *Shell) sidebarRows(snapshot controller.Snapshot) []sidebarRow {
	return s.sidebarData.Rows(sidebarcomponent.Model{
		State:  snapshot.State,
		Pinned: snapshot.PinnedSessions, CustomTitles: snapshot.CustomTitles,
		Revision: snapshot.Revision,
	})
}

func buildSidebarRows(state desktopstate.State) ([]sidebarRow, sidebarRowsCache) {
	return buildSidebarRowsWithOptions(state, nil, nil)
}

func buildSidebarRowsWithOptions(state desktopstate.State, pinnedSessions []string, customTitles map[string]string) ([]sidebarRow, sidebarRowsCache) {
	model := sidebarcomponent.Model{State: state, Pinned: pinnedSessions, CustomTitles: customTitles}
	cache := sidebarcomponent.BuildRows(model)
	return cache.Rows(), sidebarRowsCache{cache: cache, model: model}
}

func (s *Shell) syncSessionButtons(snapshot controller.Snapshot) {
	// Rows first so the generation reflects this snapshot: it advances only
	// on an actual rebuild (matches() hits keep it stable), which is what
	// makes the button sync below skippable on streaming-flush frames.
	_ = s.sidebarRows(snapshot)
	s.sidebarData.SyncSessionButtons(snapshot.State, s.sidebarData.RowsGeneration())
}

// layoutMiniIconButton remains a shell primitive used by non-sidebar views.
func (s *Shell) layoutMiniIconButton(gtx layout.Context, button *widget.Clickable, label string, normalColor color.NRGBA) layout.Dimensions {
	background := color.NRGBA{}
	foreground := normalColor
	if button.Hovered() {
		background = s.theme.Colors.SurfaceContainerHighest
		foreground = s.theme.Colors.OnSurface
	}
	dims := button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(gtx.Dp(22), gtx.Dp(22))
		gtx.Constraints.Max = image.Pt(gtx.Dp(22), gtx.Dp(22))
		return s.roundedSurface(gtx, shapeSmall, background, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if label == "✕" || label == "×" {
					return uikit.LayoutActionIcon(gtx, uikit.KindClose, 12, foreground)
				}
				return s.layoutLabel(gtx, label, textLabelSmall, font.Bold, foreground, 1)
			})
		})
	})
	return dims
}

func openBrowserURL(targetURL string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", targetURL)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", targetURL)
	default:
		cmd = exec.Command("xdg-open", targetURL)
	}
	if cmd != nil {
		_ = cmd.Start()
	}
}
