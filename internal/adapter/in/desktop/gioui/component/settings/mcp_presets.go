//go:build desktop || desktop_gio

package settings

import (
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

// LayoutMCPPresets owns the quick-preset interactions for MCP integration forms.
func (c *Component) LayoutMCPPresets(gtx layout.Context, enabled bool, chrome Chrome) layout.Dimensions {
	mcp := &c.mcp
	if mcp.PresetGitHubButton.Clicked(gtx) {
		mcp.NameEditor.SetText("github")
		mcp.CommandEditor.SetText("npx")
		mcp.ArgsEditor.SetText("-y\n@modelcontextprotocol/server-github")
		mcp.EnvEditor.SetText("GITHUB_PERSONAL_ACCESS_TOKEN")
	}
	if mcp.PresetMemoryButton.Clicked(gtx) {
		mcp.NameEditor.SetText("memory")
		mcp.CommandEditor.SetText("npx")
		mcp.ArgsEditor.SetText("-y\n@modelcontextprotocol/server-memory")
		mcp.EnvEditor.SetText("")
	}
	if mcp.PresetFilesystemButton.Clicked(gtx) {
		mcp.NameEditor.SetText("filesystem")
		mcp.CommandEditor.SetText("npx")
		mcp.ArgsEditor.SetText("-y\n@modelcontextprotocol/server-filesystem\n.")
		mcp.EnvEditor.SetText("")
	}
	if mcp.PresetFetchButton.Clicked(gtx) {
		mcp.NameEditor.SetText("fetch")
		mcp.CommandEditor.SetText("uvx")
		mcp.ArgsEditor.SetText("mcp-server-fetch")
		mcp.EnvEditor.SetText("")
	}
	if mcp.PresetCustomButton.Clicked(gtx) {
		mcp.NameEditor.SetText("")
		mcp.CommandEditor.SetText("")
		mcp.ArgsEditor.SetText("")
		mcp.EnvEditor.SetText("")
		mcp.ConfirmDelete = false
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutSettingsSectionLabel(gtx, chrome, "QUICK PRESETS")
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 6, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return c.LayoutPresetChip(gtx, &mcp.PresetGitHubButton, "GitHub", enabled, chrome)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return c.LayoutPresetChip(gtx, &mcp.PresetMemoryButton, "Memory", enabled, chrome)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return c.LayoutPresetChip(gtx, &mcp.PresetFilesystemButton, "Filesystem", enabled, chrome)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return c.LayoutPresetChip(gtx, &mcp.PresetFetchButton, "Fetch", enabled, chrome)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return c.LayoutPresetChip(gtx, &mcp.PresetCustomButton, "Custom", enabled, chrome)
						})
					}),
				)
			})
		}),
	)
}

func (c *Component) LayoutPresetChip(gtx layout.Context, button *widget.Clickable, label string, enabled bool, chrome Chrome) layout.Dimensions {
	background, foreground, border := chrome.Colors.SurfaceContainerLow, chrome.Colors.OnSurface, chrome.Colors.OutlineVariant
	if enabled && button.Hovered() {
		background, border = chrome.Colors.SurfaceContainerHigh, chrome.Colors.Primary
	}
	btnGtx := gtx
	if !enabled {
		btnGtx = btnGtx.Disabled()
	}
	return button.Layout(btnGtx, func(gtx layout.Context) layout.Dimensions {
		return chrome.BorderSurface(gtx, uikit.ShapeSmall, background, border, 1, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 6, Bottom: 6, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, label, uikit.TextLabelSmall, font.SemiBold, foreground, 1)
			})
		})
	})
}
