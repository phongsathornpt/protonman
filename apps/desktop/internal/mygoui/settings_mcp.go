//go:build desktop_mygo

package mygoui

import (
	"encoding/json"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func mcpErrorMatchesServer(errMsg, name string) bool {
	if errMsg == "" || name == "" {
		return false
	}
	return strings.Contains(strings.ToLower(errMsg), strings.ToLower(name))
}

func renderSettingsMCP(st *appStore) {
	vm := st.vm.Get()
	tok := st.tokens.Get()
	detailID := st.settingsDetailID.Get()
	detailKind := st.settingsDetailKind.Get()

	initName, initCmd, initArgs, initEnv := "", "", "", ""
	if detailKind == "mcp" && detailID != "" {
		for _, item := range vm.MCP.Items {
			if item.Name == detailID {
				initName = item.Name
				initCmd = item.Command
				initArgs = item.Args
				initEnv = item.Env
				break
			}
		}
	}
	nameSig := ui.NewSignal(initName)
	cmdSig := ui.NewSignal(initCmd)
	argsSig := ui.NewSignal(initArgs)
	envSig := ui.NewSignal(initEnv)

	narrow := ui.Current().Size().Get().Width < 820
	editing := detailKind == "mcp" || detailKind == "mcp-new"

	ui.Column().Style(styleFull).Children(func() {
		ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			if !narrow || !editing {
				// Left list with per-server error dots
				listStyle := s.Of(s.Width(240), s.NoShrink(true), s.Height(s.Fill), s.BorderWidth(0, 1, 0, 0), s.BorderColor(tok.BorderSubtle))
				if narrow {
					listStyle = s.Of(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill))
				}
				ui.Column().Style(listStyle).Children(func() {
					ui.Row().Style(styleRowBetween, s.Padding(12, 14), s.BorderWidth(0, 0, 1, 0), s.BorderColor(tok.BorderSubtle), s.NoShrink(true)).Children(func() {
						ui.Text("MCP Servers").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(tok.FG))
						pillButton(st, "New", false, func() {
							st.settingsDetailKind.Set("mcp-new")
							st.settingsDetailID.Set("")
							st.mcpErr.Set("")
						})
					})
					ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Padding(8), s.Gap(4)).Children(func() {
							for _, item := range vm.MCP.Items {
								item := item
								active := detailKind == "mcp" && detailID == item.Name
								hasErr := mcpErrorMatchesServer(vm.MCP.Error, item.Name)
								bg := s.Transparent
								if active {
									bg = tok.PrimaryContainer
								}
								ui.Row().
									Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(radiusSM), s.Background(bg), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8), s.Cursor(s.CursorPointer), s.Hover(s.Background(tok.SurfaceHigh))).
									OnClick(func() {
										st.settingsDetailKind.Set("mcp")
										st.settingsDetailID.Set(item.Name)
										st.mcpErr.Set("")
									}).
									Children(func() {
										ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
											ui.Text(item.Name).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(tok.FG), styleTruncate)
											ui.Text(item.Command).Style(s.FontSize(10.5), s.TextColor(tok.Faint), styleTruncate)
										})
										if hasErr {
											statusDot(st, "error", 7)
										} else {
											statusDot(st, "connected", 6)
										}
									})
							}
						})
					})
				})
			}

			if narrow && !editing {
				return
			}

			// Right editor
			ui.ScrollView().Style(s.Grow(1), s.Height(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(18, 20), s.Gap(12)).Children(func() {
					if narrow {
						ghostLinkBtn(st, "← Back to MCP servers", func() {
							if st.settingsDirty.Peek() {
								st.settingsDirtyBar.Set(true)
								return
							}
							st.settingsDetailKind.Set("")
							st.settingsDetailID.Set("")
						})
					}
					if !editing {
						if vm.MCP.Error != "" {
							ui.Row().Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(radiusSM), s.Background(tok.DangerContainer), s.Gap(6), s.Align(s.Center)).Children(func() {
								icon("i-warn", 13, tok.Danger)
								ui.Text(vm.MCP.Error).Style(s.FontSize(12), s.TextColor(tok.Danger))
							})
						}
						ui.Text("Select an MCP server or click New. Environment variable values are read from Protonman's process environment and never persisted.").
							Style(s.FontSize(12.5), s.TextColor(tok.Faint))
						return
					}
					// Show inline form error or server-scoped backend error.
					if msg := st.mcpErr.Get(); msg != "" {
						ui.Row().Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(radiusSM), s.Background(tok.DangerContainer), s.Gap(6), s.Align(s.Center)).Children(func() {
							icon("i-warn", 13, tok.Danger)
							ui.Text(msg).Style(s.FontSize(12), s.TextColor(tok.Danger))
						})
					} else if msg := vm.MCP.Error; msg != "" && mcpErrorMatchesServer(msg, detailID) {
						ui.Row().Style(s.Width(s.Fill), s.Padding(8, 10), s.Radius(radiusSM), s.Background(tok.DangerContainer), s.Gap(6), s.Align(s.Center)).Children(func() {
							icon("i-warn", 13, tok.Danger)
							ui.Text(msg).Style(s.FontSize(12), s.TextColor(tok.Danger))
						})
					}
					formField(tok, "Name", func() {
						ui.TextInput(nameSig).Label("MCP server name").Style(s.Width(s.Fill)).OnChange(func() { st.settingsDirty.Set(true) })
					})
					formField(tok, "Command", func() {
						ui.TextInput(cmdSig).Label("MCP command").Style(s.Width(s.Fill)).OnChange(func() { st.settingsDirty.Set(true) })
					})
					formField(tok, "Arguments (one per line)", func() {
						ui.TextArea(argsSig).Label("MCP arguments").Style(s.Width(s.Fill), s.MinHeight(80)).OnChange(func() { st.settingsDirty.Set(true) })
					})
					formField(tok, "Environment variable names (one per line)", func() {
						ui.TextArea(envSig).Label("MCP env var names").Style(s.Width(s.Fill), s.MinHeight(70)).OnChange(func() { st.settingsDirty.Set(true) })
					})
					ui.Row().Style(styleRowBetween, s.PaddingTop(8)).Children(func() {
						if detailKind == "mcp" && detailID != "" {
							actionButton(st, "Delete", "danger", func() {
								if st.ctrl != nil {
									if err := st.ctrl.RemoveMCPIntegration(detailID); err != nil {
										st.mcpErr.Set(err.Error())
										return
									}
								}
								st.mcpErr.Set("")
								st.settingsDirty.Set(false)
								st.settingsDetailKind.Set("")
								st.settingsDetailID.Set("")
								st.syncNow()
							})
						} else {
							ui.Box()
						}
						ui.Row().Style(s.Gap(8)).Children(func() {
							actionButton(st, "Cancel", "ghost", func() {
								st.settingsDirty.Set(false)
								st.settingsDetailKind.Set("")
								st.settingsDetailID.Set("")
							})
							actionButton(st, "Save", "primary", func() {
								if st.ctrl == nil {
									return
								}
								argsJSON, err := json.Marshal(splitNonEmptyLines(argsSig.Peek()))
								if err != nil {
									st.mcpErr.Set("Invalid MCP arguments: " + err.Error())
									return
								}
								envJSON, err := json.Marshal(splitNonEmptyLines(envSig.Peek()))
								if err != nil {
									st.mcpErr.Set("Invalid MCP environment variables: " + err.Error())
									return
								}
								if err := st.ctrl.SaveMCPIntegration(
									strings.TrimSpace(nameSig.Peek()),
									strings.TrimSpace(cmdSig.Peek()),
									string(argsJSON),
									string(envJSON),
								); err != nil {
									st.mcpErr.Set(err.Error())
									return
								}
								st.mcpErr.Set("")
								st.settingsDirty.Set(false)
								st.showToast("Saved MCP server")
								st.syncNow()
							})
						})
					})
				})
			})
		})

		// Sticky Reconnect ACP footer (also surfaces unrelated server error count)
		ui.Row().Style(styleRowBetween, s.Padding(10, 20), s.Background(tok.SurfaceLowest), s.BorderWidth(1, 0, 0, 0), s.BorderColor(tok.BorderSubtle), s.NoShrink(true)).Children(func() {
			msg := "Reconnect ACP to apply MCP changes to active sessions."
			fg := tok.Muted
			if vm.MCP.Error != "" && !mcpErrorMatchesServer(vm.MCP.Error, detailID) {
				msg = "Server issue: " + vm.MCP.Error
				fg = tok.Danger
			}
			ui.Text(msg).Style(s.FontSize(11.5), s.TextColor(fg), styleTruncate, s.Grow(1))
			actionButton(st, "Reconnect ACP", "default", func() {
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
