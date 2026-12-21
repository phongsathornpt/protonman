//go:build desktop || desktop_gio

package settings

import (
	"encoding/json"
	"image"
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/base/strutil"
)

type MCPInput struct {
	Integrations           []MCPIntegration
	Compact                bool
	Updating, Reconnecting bool
	Connected, SessionBusy bool
	Error                  string
	Chrome                 Chrome
	OnSave                 func(name, command, args, env string)
	OnRemove               func(name string)
	OnReconnect            func()
}

// MCPNeedsEditorSync reports whether the selected MCP integration still needs
// its snapshot values copied into the form editors.
func (c *Component) MCPNeedsEditorSync() bool {
	return c.mcp.SelectedName != "" && c.mcp.SelectedName != c.mcp.EditorKey
}

// SyncMCPIntegrationEditors applies new integration snapshots without replacing
// a draft the user is currently editing.
func (c *Component) SyncMCPIntegrationEditors(revision uint64, items []MCPIntegration) {
	mcp := &c.mcp
	needsPopulate := mcp.SelectedName != "" && mcp.SelectedName != mcp.EditorKey
	if !needsPopulate && revision != 0 && mcp.SyncRevisionSet && mcp.SyncRevision == revision {
		return
	}
	if mcp.IntegrationLive == nil {
		mcp.IntegrationLive = make(map[string]struct{}, len(items))
	}
	clear(mcp.IntegrationLive)
	for _, item := range items {
		mcp.IntegrationLive[item.Name] = struct{}{}
		if mcp.IntegrationButtons[item.Name] == nil {
			mcp.IntegrationButtons[item.Name] = newClickable()
		}
	}
	for name := range mcp.IntegrationButtons {
		if _, ok := mcp.IntegrationLive[name]; !ok {
			delete(mcp.IntegrationButtons, name)
		}
	}
	if mcp.SelectedName != "" {
		if _, ok := mcp.IntegrationLive[mcp.SelectedName]; !ok {
			mcp.SelectedName, mcp.EditorKey, mcp.FormVisible, mcp.ConfirmDelete = "", "", false, false
			c.clearMCPEditors()
		}
	}
	if mcp.SelectedName == "" || mcp.SelectedName == mcp.EditorKey {
		c.setMCPSyncRevision(revision)
		return
	}
	for _, item := range items {
		if item.Name != mcp.SelectedName {
			continue
		}
		mcp.EditorKey = item.Name
		mcp.NameEditor.SetText(item.Name)
		mcp.CommandEditor.SetText(item.Command)
		mcp.ArgsEditor.SetText(mcpArgsText(item.Args))
		mcp.EnvEditor.SetText(mcpEnvText(item.Env))
		mcp.initialName = mcp.NameEditor.Text()
		mcp.initialCommand = mcp.CommandEditor.Text()
		mcp.initialArgs = mcp.ArgsEditor.Text()
		mcp.initialEnv = mcp.EnvEditor.Text()
		c.setMCPSyncRevision(revision)
		return
	}
	c.setMCPSyncRevision(revision)
}

func newClickable() *widget.Clickable { return new(widget.Clickable) }

func (c *Component) setMCPSyncRevision(revision uint64) {
	if revision != 0 {
		c.mcp.SyncRevision, c.mcp.SyncRevisionSet = revision, true
	}
}

func (c *Component) ClearMCPIntegrationEditors() { c.clearMCPEditors() }

func (c *Component) clearMCPEditors() {
	c.mcp.NameEditor.SetText("")
	c.mcp.CommandEditor.SetText("")
	c.mcp.ArgsEditor.SetText("")
	c.mcp.EnvEditor.SetText("")
	c.mcp.ConfirmDelete = false
	c.mcp.coreBaselineReset()
}

func (m *MCPWidgets) coreBaselineReset() {
	m.initialName, m.initialCommand, m.initialArgs, m.initialEnv = "", "", "", ""
}

func (m *MCPWidgets) dirty() bool {
	if !m.FormVisible {
		return false
	}
	return m.NameEditor.Text() != m.initialName ||
		m.CommandEditor.Text() != m.initialCommand ||
		m.ArgsEditor.Text() != m.initialArgs ||
		m.EnvEditor.Text() != m.initialEnv
}

func mcpArgsText(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return strings.Join(args, "\n")
}

func mcpEnvText(env []string) string {
	if len(env) == 0 {
		return ""
	}
	return strings.Join(env, "\n")
}

func parseMCPArgLines(raw string) []string {
	var values []string
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			values = append(values, line)
		}
	}
	return values
}

func parseMCPEnvLines(raw string) []string {
	tokens := strings.FieldsFunc(raw, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == ' ' || r == '\t'
	})
	values := make([]string, 0, len(tokens))
	seen := make(map[string]struct{}, len(tokens))
	for _, token := range tokens {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		if _, exists := seen[token]; exists {
			continue
		}
		seen[token] = struct{}{}
		values = append(values, token)
	}
	return values
}

func encodeMCPList(values []string) string {
	if len(values) == 0 {
		return "[]"
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return "[]"
	}
	return string(encoded)
}

func (c *Component) openNewMCPForm() {
	mcp := &c.mcp
	mcp.FormVisible = true
	mcp.SelectedName = ""
	mcp.EditorKey = ""
	mcp.ConfirmDelete = false
	mcp.ShowValidation = false
	c.clearMCPEditors()
}

func (c *Component) closeMCPForm() {
	mcp := &c.mcp
	mcp.FormVisible, mcp.SelectedName, mcp.EditorKey, mcp.ConfirmDelete, mcp.ShowValidation = false, "", "", false, false
	c.clearMCPEditors()
}

// LayoutMCP owns the MCP master-detail page and sticky reconnect footer.
func (c *Component) LayoutMCP(gtx layout.Context, input MCPInput) layout.Dimensions {
	gtx = fillSettingsConstraints(gtx)
	body := layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		gtx = fillSettingsConstraints(gtx)
		if input.Compact {
			if c.mcp.FormVisible {
				return c.layoutMCPEditorPane(gtx, input, true)
			}
			return c.layoutMCPListPane(gtx, input)
		}
		listWidth := gtx.Dp(unit.Dp(252))
		return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = listWidth
				gtx.Constraints.Max.X = listWidth
				return c.layoutMCPListPane(gtx, input)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layoutSettingsVerticalDivider(gtx, input.Chrome)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if c.mcp.FormVisible {
					return c.layoutMCPEditorPane(gtx, input, false)
				}
				return c.layoutMCPEmptyPane(gtx, input.Chrome)
			}),
		)
	})
	children := []layout.FlexChild{body}
	if c.guardActive {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutGuardBar(gtx, input.Chrome)
		}))
	}
	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return c.layoutMCPFooter(gtx, input)
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (c *Component) layoutMCPListPane(gtx layout.Context, input MCPInput) layout.Dimensions {
	gtx = fillSettingsConstraints(gtx)
	mcp, chrome := &c.mcp, input.Chrome
	enabled := !input.Updating && !input.Reconnecting
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 12, Bottom: 8, Left: 14, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layoutSettingsSectionLabel(gtx, chrome, "MCP INTEGRATIONS")
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutSettingsActionButton(gtx, chrome, &mcp.FormToggleButton, "+ Add", enabled, 28, settingsActionGhostAccent, func() {
							c.navigate(func() { c.openNewMCPForm() })
						})
					}),
				)
			})
		}),
	}
	children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		rows := len(input.Integrations)
		if rows == 0 {
			rows = 1
		}
		c.mcpList.Axis = layout.Vertical
		return c.mcpList.Layout(gtx, rows, func(gtx layout.Context, index int) layout.Dimensions {
			if len(input.Integrations) == 0 {
				return uikit.Inset{Top: 16, Bottom: 8, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "No MCP integrations configured", uikit.TextLabelMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, "Add a stdio server definition to connect external tools like GitHub, Memory, or Filesystem to your Protonman sessions.", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 3)
							})
						}),
					)
				})
			}
			item := input.Integrations[index]
			return uikit.Inset{Left: 12, Right: 12, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				selected := item.Name == mcp.SelectedName && mcp.FormVisible
				return c.LayoutMCPIntegrationRow(gtx, item, selected, enabled, chrome)
			})
		})
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (c *Component) layoutMCPEditorPane(gtx layout.Context, input MCPInput, compact bool) layout.Dimensions {
	gtx = fillSettingsConstraints(gtx)
	enabled := !input.Updating && !input.Reconnecting
	children := make([]layout.FlexChild, 0, 2)
	if compact {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 4, Bottom: 0, Left: 8, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layoutSettingsBackRow(gtx, input.Chrome, &c.mcp.BackButton, "MCP Integrations", func() {
					c.navigate(func() { c.closeMCPForm() })
				})
			})
		}))
	}
	topInset := unit.Dp(12)
	if compact {
		topInset = 2
	}
	children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		c.mcpForm.Axis = layout.Vertical
		viewportW, viewportH := gtx.Constraints.Max.X, gtx.Constraints.Max.Y
		dims := c.mcpForm.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
			if gtx.Constraints.Max.X > 0 {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
			}
			return uikit.Inset{Top: topInset, Bottom: 12, Left: 14, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.layoutMCPConfigurationCard(gtx, input, enabled, compact)
			})
		})
		if compact && c.mcpForm.Position.BeforeEnd {
			layoutSettingsScrollHint(gtx, input.Chrome, viewportW, viewportH)
		}
		return dims
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (c *Component) layoutMCPEmptyPane(gtx layout.Context, chrome Chrome) layout.Dimensions {
	gtx = fillSettingsConstraints(gtx)
	return layout.Stack{Alignment: layout.Center}.Layout(gtx, layout.Stacked(func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(300))
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Start}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				size := gtx.Dp(34)
				gtx.Constraints.Min = image.Pt(size, size)
				gtx.Constraints.Max = image.Pt(size, size)
				return chrome.RoundedSurface(gtx, uikit.ShapeFull, chrome.Colors.SurfaceContainerLow, func(gtx layout.Context) layout.Dimensions {
					return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						if chrome.ActionIcon == nil {
							return layout.Dimensions{}
						}
						return chrome.ActionIcon(gtx, uikit.IconTerminal, 15, chrome.Colors.Primary)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, "Select an integration", uikit.TextTitleMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, "Choose an MCP integration from the list to edit its command, arguments, or environment keys, or add a new stdio server.", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 3)
				})
			}),
		)
	}))
}

func (c *Component) layoutMCPFooter(gtx layout.Context, input MCPInput) layout.Dimensions {
	mcp, chrome := &c.mcp, input.Chrome
	reconnectEnabled := input.Connected && !input.Updating && !input.Reconnecting && !input.SessionBusy
	reconnectLabel := "Reconnect ACP"
	if input.Reconnecting {
		reconnectLabel = "Reconnecting…"
	}
	status, statusColor := "Reconnect ACP to apply changes to existing sessions. Environment values are read at launch and never stored.", chrome.Colors.OnSurfaceVariant
	switch {
	case input.Error != "":
		status, statusColor = "MCP settings unavailable · "+compactMCPError(input.Error, 240), chrome.Colors.OnErrorContainer
	case input.Updating:
		status = "Saving MCP settings…"
	case input.Reconnecting:
		status = "Waiting for ACP to reconnect…"
	case input.SessionBusy:
		status = "Reconnect is unavailable while a session is active"
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(chrome.Divider),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 10, Bottom: 12, Left: 16, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, status, uikit.TextLabelSmall, font.Normal, statusColor, 3)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutSettingsActionButton(gtx, chrome, &mcp.ReconnectButton, reconnectLabel, reconnectEnabled, 32, settingsActionSecondary, input.OnReconnect)
					}),
				)
			})
		}),
	)
}

func (c *Component) layoutMCPConfigurationCard(gtx layout.Context, input MCPInput, enabled, compact bool) layout.Dimensions {
	mcp, chrome := &c.mcp, input.Chrome
	isEditing := mcp.SelectedName != ""
	title := "Add New MCP Integration"
	if isEditing {
		title = "Edit MCP: " + mcp.SelectedName
	}
	if gtx.Constraints.Max.X > 0 {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
	}
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, title, uikit.TextTitleMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if compact {
						return layout.Dimensions{}
					}
					if enabled && mcp.CloseButton.Clicked(gtx) {
						c.navigate(func() { c.closeMCPForm() })
					}
					return layoutSettingsIconButton(gtx, chrome, &mcp.CloseButton, uikit.IconClose, unit.Dp(28), "Close MCP editor", enabled)
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.BorderSurface(gtx, uikit.ShapeMedium, uikit.WithAlpha(chrome.Colors.WarningContainer, 0.38), uikit.WithAlpha(chrome.Colors.OnWarningContainer, 0.38), 1, func(gtx layout.Context) layout.Dimensions {
					if gtx.Constraints.Max.X > 0 {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
					}
					return uikit.Inset{Top: 7, Bottom: 7, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if chrome.ActionIcon == nil {
									return layout.Dimensions{}
								}
								return chrome.ActionIcon(gtx, uikit.IconInfo, 12, chrome.Colors.OnWarningContainer)
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, "External MCP tool schemas and outputs are treated as untrusted data.", uikit.TextLabelSmall, font.Medium, chrome.Colors.OnWarningContainer, 2)
								})
							}),
						)
					})
				})
			})
		}),
	}
	if !isEditing {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.LayoutMCPPresets(gtx, enabled, chrome)
			})
		}))
	}
	name := strings.TrimSpace(mcp.NameEditor.Text())
	command := strings.TrimSpace(mcp.CommandEditor.Text())
	nameError := ""
	if mcp.ShowValidation && name == "" {
		nameError = "Name is required."
	}
	commandError := ""
	if mcp.ShowValidation && command == "" {
		commandError = "Command is required."
	}
	envError := ""
	if mcp.ShowValidation {
		for _, key := range parseMCPEnvLines(mcp.EnvEditor.Text()) {
			if strings.Contains(key, "=") {
				envError = "Use variable names only; values are read from the process environment."
				break
			}
		}
	}
	nameField := func(gtx layout.Context) layout.Dimensions {
		return layoutSettingsEditor(gtx, chrome, "Name", "", &mcp.NameEditor, enabled, unit.Dp(38), nameError)
	}
	commandField := func(gtx layout.Context) layout.Dimensions {
		return layoutSettingsEditor(gtx, chrome, "Command", "", &mcp.CommandEditor, enabled, unit.Dp(38), commandError)
	}
	argsHeight := unit.Dp(76)
	envHeight := unit.Dp(62)
	if compact {
		argsHeight = 60
		envHeight = 48
	}
	children = append(children,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 10, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if gtx.Constraints.Max.X < gtx.Dp(380) {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return nameField(gtx) }),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 8}.Layout(gtx, commandField)
						}),
					)
				}
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return nameField(gtx) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Spacer{Width: unit.Dp(10)}.Layout(gtx) }),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return commandField(gtx) }),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutSettingsEditor(gtx, chrome, "Arguments", "", &mcp.ArgsEditor, enabled, argsHeight, "")
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "One argument per line; spaces are preserved.", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
						})
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutSettingsEditor(gtx, chrome, "Environment variable names", "", &mcp.EnvEditor, enabled, envHeight, envError)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "Variable names only; values come from the process environment.", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
						})
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.layoutMCPActions(gtx, input, enabled)
			})
		}),
	)
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, chrome.Colors.SurfaceContainerLow, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.72), 1, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 16, Bottom: 14, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		})
	})
}

func (c *Component) layoutMCPActions(gtx layout.Context, input MCPInput, enabled bool) layout.Dimensions {
	mcp, chrome := &c.mcp, input.Chrome
	isEditing := mcp.SelectedName != ""
	if mcp.ConfirmDelete && isEditing {
		panelBackground := uikit.InterpolateColor(chrome.Colors.SurfaceContainerLow, chrome.Colors.ErrorContainer, 0.38)
		panelBorder := uikit.WithAlpha(chrome.Colors.OnErrorContainer, 0.28)
		return chrome.BorderSurface(gtx, uikit.ShapeMedium, panelBackground, panelBorder, 1, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 10, Bottom: 10, Left: 12, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if chrome.ActionIcon == nil {
									return layout.Dimensions{}
								}
								return chrome.ActionIcon(gtx, uikit.IconWarning, 13, chrome.Colors.OnErrorContainer)
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, "Delete this MCP integration? This cannot be undone.", uikit.TextLabelSmall, font.Medium, chrome.Colors.OnErrorContainer, 2)
								})
							}),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layoutSettingsActionButton(gtx, chrome, &mcp.CancelDeleteButton, "Cancel", enabled, 32, settingsActionGhost, func() { mcp.ConfirmDelete = false })
								}),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Spacer{}.Layout(gtx) }),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layoutSettingsActionButton(gtx, chrome, &mcp.ConfirmDeleteButton, "Confirm Delete", enabled, 32, settingsActionDangerSolid, func() {
										target := mcp.SelectedName
										c.closeMCPForm()
										if input.OnRemove != nil {
											input.OnRemove(target)
										}
									})
								}),
							)
						})
					}),
				)
			})
		})
	}
	save := func(gtx layout.Context) layout.Dimensions {
		return layoutSettingsActionButton(gtx, chrome, &mcp.SaveButton, "Save integration", enabled, 34, settingsActionPrimary, func() {
			mcp.ShowValidation = true
			name := strings.TrimSpace(mcp.NameEditor.Text())
			command := strings.TrimSpace(mcp.CommandEditor.Text())
			envKeys := parseMCPEnvLines(mcp.EnvEditor.Text())
			invalid := name == "" || command == "" || strings.Contains(mcp.EnvEditor.Text(), "=")
			if invalid {
				return
			}
			argsJSON := encodeMCPList(parseMCPArgLines(mcp.ArgsEditor.Text()))
			envJSON := encodeMCPList(envKeys)
			c.closeMCPForm()
			if input.OnSave != nil {
				input.OnSave(name, command, argsJSON, envJSON)
			}
		})
	}
	cancel := func(gtx layout.Context) layout.Dimensions {
		return layoutSettingsActionButton(gtx, chrome, &mcp.CancelButton, "Cancel", enabled, 34, settingsActionGhost, func() {
			c.closeMCPForm()
			gtx.Execute(op.InvalidateCmd{})
		})
	}
	deleteButton := func(gtx layout.Context) layout.Dimensions {
		if !isEditing {
			return layout.Dimensions{}
		}
		return layoutSettingsActionButton(gtx, chrome, &mcp.RemoveButton, "Remove integration", enabled, 34, settingsActionDanger, func() {
			mcp.ConfirmDelete = true
		})
	}
	if gtx.Constraints.Max.X > 0 && gtx.Constraints.Max.X < gtx.Dp(380) {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(cancel),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 6}.Layout(gtx, save)
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !isEditing {
					return layout.Dimensions{}
				}
				return uikit.Inset{Top: 8}.Layout(gtx, deleteButton)
			}),
		)
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(deleteButton),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Spacer{}.Layout(gtx) }),
		layout.Rigid(cancel),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 6}.Layout(gtx, save)
		}),
	)
}

func compactMCPError(value string, maxRunes int) string {
	return strutil.TruncateRunesWithEllipsis(strings.TrimSpace(value), maxRunes)
}
