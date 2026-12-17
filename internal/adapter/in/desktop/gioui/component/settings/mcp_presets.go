//go:build desktop || desktop_gio

package settings

import (
	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

// LayoutMCPPresets owns the quick-preset interactions for MCP integration forms.
func (c *Component) LayoutMCPPresets(gtx layout.Context, enabled bool, chrome Chrome) layout.Dimensions {
	mcp := &c.mcp
	chip := func(button *widget.Clickable, label, name, command, args, env string) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutSettingsActionButton(gtx, chrome, button, label, enabled, 28, settingsActionTonal, func() {
				mcp.NameEditor.SetText(name)
				mcp.CommandEditor.SetText(command)
				mcp.ArgsEditor.SetText(args)
				mcp.EnvEditor.SetText(env)
				mcp.ConfirmDelete = false
			})
		})
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutSettingsSectionLabel(gtx, chrome, "QUICK PRESETS")
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 6, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					chip(&mcp.PresetGitHubButton, "GitHub", "github", "npx", "-y\n@modelcontextprotocol/server-github", "GITHUB_PERSONAL_ACCESS_TOKEN"),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layoutSettingsActionButton(gtx, chrome, &mcp.PresetMemoryButton, "Memory", enabled, 28, settingsActionTonal, func() {
								mcp.NameEditor.SetText("memory")
								mcp.CommandEditor.SetText("npx")
								mcp.ArgsEditor.SetText("-y\n@modelcontextprotocol/server-memory")
								mcp.EnvEditor.SetText("")
								mcp.ConfirmDelete = false
							})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layoutSettingsActionButton(gtx, chrome, &mcp.PresetFilesystemButton, "Filesystem", enabled, 28, settingsActionTonal, func() {
								mcp.NameEditor.SetText("filesystem")
								mcp.CommandEditor.SetText("npx")
								mcp.ArgsEditor.SetText("-y\n@modelcontextprotocol/server-filesystem\n.")
								mcp.EnvEditor.SetText("")
								mcp.ConfirmDelete = false
							})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layoutSettingsActionButton(gtx, chrome, &mcp.PresetFetchButton, "Fetch", enabled, 28, settingsActionTonal, func() {
								mcp.NameEditor.SetText("fetch")
								mcp.CommandEditor.SetText("uvx")
								mcp.ArgsEditor.SetText("mcp-server-fetch")
								mcp.EnvEditor.SetText("")
								mcp.ConfirmDelete = false
							})
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layoutSettingsActionButton(gtx, chrome, &mcp.PresetCustomButton, "Custom", enabled, 28, settingsActionTonal, func() {
								mcp.NameEditor.SetText("")
								mcp.CommandEditor.SetText("")
								mcp.ArgsEditor.SetText("")
								mcp.EnvEditor.SetText("")
								mcp.ConfirmDelete = false
							})
						})
					}),
				)
			})
		}),
	)
}

func (c *Component) LayoutPresetChip(gtx layout.Context, button *widget.Clickable, label string, enabled bool, chrome Chrome) layout.Dimensions {
	return layoutSettingsActionButton(gtx, chrome, button, label, enabled, 28, settingsActionTonal, nil)
}
