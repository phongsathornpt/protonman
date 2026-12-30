//go:build desktop_mygo

package mygoui

import (
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/field"
	"github.com/lobehub/lobe-mygo/pkg/layout"
)

func mcpErrorMatchesServer(errMsg, name string) bool {
	if errMsg == "" || name == "" {
		return false
	}
	return strings.Contains(strings.ToLower(errMsg), strings.ToLower(name))
}

func renderSettingsMCP(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	vm := st.vm
	detailID := st.settingsDetailID
	detailKind := st.settingsDetailKind
	winW, _ := c.Size()
	narrow := winW < 820
	editing := detailKind == "mcp" || detailKind == "mcp-new"

	initKey := detailKind + ":" + detailID
	if editing && st.mcpInitKey != initKey {
		st.mcpInitKey = initKey
		st.mcpName = ""
		st.mcpCmd = ""
		st.mcpArgs = ""
		st.mcpEnv = ""
		if detailKind == "mcp" && detailID != "" {
			for _, item := range vm.MCP.Items {
				if item.Name == detailID {
					st.mcpName = item.Name
					st.mcpCmd = item.Command
					st.mcpArgs = item.Args
					st.mcpEnv = item.Env
					break
				}
			}
		}
	}

	ui.Column(c).Fill().Children(func() {
		ui.Row(c).Grow(1).FillWidth().MinHeight(0).Children(func() {
			if !narrow || !editing {
				listCol := ui.Column(c).FillHeight()
				if narrow {
					listCol.Grow(1).FillWidth()
				} else {
					listCol.Width(240).Shrink(0).BorderWidth(0, 1, 0, 0).BorderColor(tok.BorderSubtle)
				}
				listCol.Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(12, 14).BorderWidth(0, 0, 1, 0).BorderColor(tok.BorderSubtle).Shrink(0).Children(func() {
						ui.Text(c, "MCP Servers").FontSize(13).FontWeight(600).TextColor(tok.FG)
						pillButton(c, tok, "New", false, func() {
							st.settingsDetailKind = "mcp-new"
							st.settingsDetailID = ""
							st.mcpInitKey = ""
							st.mcpErr = ""
						})
					})
					layout.ScrollArea(c, layout.ScrollAreaProps{}, func() {
						ui.Column(c).FillWidth().Padding(8).Gap(4).Children(func() {
							for _, item := range vm.MCP.Items {
								item := item
								active := detailKind == "mcp" && detailID == item.Name
								hasErr := mcpErrorMatchesServer(vm.MCP.Error, item.Name)
								bg := ui.Transparent
								if active {
									bg = tok.PrimaryContainer
								}
								row := ui.Row(c).
									FillWidth().Padding(8, 10).Radius(radiusSM).Background(bg).
									AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Cursor(ui.CursorPointer)
								if row.Hovered() && !active {
									row.Background(tok.SurfaceHigh)
								}
								row.Children(func() {
									ui.Column(c).Grow(1).MinWidth(0).Clip().Children(func() {
										ui.Text(c, item.Name).FontSize(12.5).FontWeight(500).TextColor(tok.FG).NoWrap()
										ui.Text(c, item.Command).FontSize(10.5).TextColor(tok.Faint).NoWrap()
									})
									if hasErr {
										statusDot(c, tok, "error", 7)
									} else {
										statusDot(c, tok, "connected", 6)
									}
								})
								if row.Clicked() {
									st.settingsDetailKind = "mcp"
									st.settingsDetailID = item.Name
									st.mcpInitKey = ""
									st.mcpErr = ""
								}
							}
						})
					}).Grow(1).FillWidth().MinHeight(0)
				})
			}

			if narrow && !editing {
				return
			}

			layout.ScrollArea(c, layout.ScrollAreaProps{}, func() {
				ui.Column(c).FillWidth().Padding(18, 20).Gap(12).Children(func() {
					if narrow {
						ghostLinkBtn(c, "← Back to MCP servers", func() {
							if st.settingsDirty {
								st.settingsDirtyBar = true
								return
							}
							st.settingsDetailKind = ""
							st.settingsDetailID = ""
							st.mcpInitKey = ""
						})
					}
					if !editing {
						if vm.MCP.Error != "" {
							feedback.Alert(c, vm.MCP.Error, feedback.AlertProps{Type: feedback.Error, Variant: feedback.Soft}).FillWidth()
						}
						ui.Text(c, "Select an MCP server or click New. Environment variable values are read from Protonman's process environment and never persisted.").
							FontSize(12.5).TextColor(tok.Faint)
						return
					}
					if msg := vm.MCP.Error; msg != "" && mcpErrorMatchesServer(msg, detailID) {
						feedback.Alert(c, msg, feedback.AlertProps{Type: feedback.Error, Variant: feedback.Soft}).FillWidth()
					}
					formField(c, tok, "Name", func() {
						ui.Box(c).FillWidth().Children(func() {
							if field.Input(c, &st.mcpName, field.InputProps{}).Label("MCP server name").Changed() {
								st.settingsDirty = true
							}
						})
					})
					formField(c, tok, "Command", func() {
						ui.Box(c).FillWidth().Children(func() {
							if field.Input(c, &st.mcpCmd, field.InputProps{}).Label("MCP command").Changed() {
								st.settingsDirty = true
							}
						})
					})
					formField(c, tok, "Arguments (one per line)", func() {
						ui.Box(c).FillWidth().Children(func() {
							if field.TextArea(c, &st.mcpArgs, field.TextAreaProps{MinRows: 3, MaxRows: 8}).Label("MCP arguments").Changed() {
								st.settingsDirty = true
							}
						})
					})
					formField(c, tok, "Environment variable names (one per line)", func() {
						ui.Box(c).FillWidth().Children(func() {
							if field.TextArea(c, &st.mcpEnv, field.TextAreaProps{MinRows: 3, MaxRows: 8}).Label("MCP env var names").Changed() {
								st.settingsDirty = true
							}
						})
					})
					ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(8, 0, 0, 0).Gap(8).Children(func() {
						if detailKind == "mcp" && detailID != "" {
							if st.confirmDeleteMCP == detailID {
								ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
									ui.Text(c, "Delete server?").FontSize(12).FontWeight(500).TextColor(tok.Danger).NoWrap()
									actionButton(c, tok, "Keep", "default", func() {
										st.confirmDeleteMCP = ""
									})
									actionButton(c, tok, "Confirm delete", "danger", func() {
										if st.ctrl != nil {
											st.ctrl.RemoveMCPIntegration(detailID)
										}
										st.confirmDeleteMCP = ""
										st.settingsDirty = false
										st.settingsDetailKind = ""
										st.settingsDetailID = ""
										st.mcpInitKey = ""
										st.syncNow()
									})
								})
							} else {
								actionButton(c, tok, "Delete", "danger", func() {
									st.confirmDeleteMCP = detailID
								})
							}
						} else {
							ui.Box(c)
						}
						ui.Row(c).Gap(8).Children(func() {
							actionButton(c, tok, "Cancel", "ghost", func() {
								st.confirmDeleteMCP = ""
								st.settingsDirty = false
								st.settingsDetailKind = ""
								st.settingsDetailID = ""
								st.mcpInitKey = ""
							})
							actionButton(c, tok, "Save", "primary", func() {
								if st.ctrl == nil {
									return
								}
								argsJSON, _ := json.Marshal(splitNonEmptyLines(st.mcpArgs))
								envJSON, _ := json.Marshal(splitNonEmptyLines(st.mcpEnv))
								st.ctrl.SaveMCPIntegration(
									strings.TrimSpace(st.mcpName),
									strings.TrimSpace(st.mcpCmd),
									string(argsJSON),
									string(envJSON),
								)
								st.settingsDirty = false
								st.showToast("Saved MCP server")
								st.syncNow()
							})
						})
					})
				})
			}).Grow(1).FillHeight().MinHeight(0)
		})

		// Sticky Reconnect ACP footer.
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(10, 20).Background(tok.SurfaceLowest).BorderWidth(1, 0, 0, 0).BorderColor(tok.BorderSubtle).Shrink(0).Children(func() {
			msg := "Reconnect ACP to apply MCP changes to active sessions."
			fg := tok.Muted
			if vm.MCP.Error != "" && !mcpErrorMatchesServer(vm.MCP.Error, detailID) {
				msg = "Server issue: " + vm.MCP.Error
				fg = tok.Danger
			}
			ui.Text(c, msg).FontSize(11.5).TextColor(fg).NoWrap().Grow(1)
			actionButton(c, tok, "Reconnect ACP", "default", func() {
				if st.ctrl != nil {
					st.ctrl.ReconnectMCP()
				}
				st.syncNow()
			})
		})
	})
}

func splitNonEmptyLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			out = append(out, t)
		}
	}
	return out
}
