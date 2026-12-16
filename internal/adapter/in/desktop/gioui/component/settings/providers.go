//go:build desktop || desktop_gio

package settings

import (
	"fmt"
	"image/color"
	"slices"
	"strings"

	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

type ProviderSaveParams struct {
	ProviderName string
	ProviderType string
	PreviousName string
	BaseURL      string
	APIKey       string
	DefaultModel string
	Activate     bool
}

type ProviderFormInput struct {
	SelectedID            string
	ProviderModels        map[string][]string
	ProviderModelsLoading map[string]bool
	Updating              bool
	SaveError             string
	Chrome                Chrome
	OnSave                func(ProviderSaveParams, func(error))
	OnDelete              func(string, func(error))
	OnFetchModels         func(id, endpoint, key, proto string, cb func([]string, error))
}

type ProviderItem struct {
	ID, Name, Protocol, BaseURL, DefaultModel string
	RequiresKey, HasKey, IsActive, IsFree     bool
	IsConfigured                              bool
}

type ProviderCardInput struct {
	Provider ProviderItem
	Selected bool
	Enabled  bool
	Chrome   Chrome
	OnSelect func(ProviderItem)
}

type ProvidersInput struct {
	Providers []ProviderItem
	Compact   bool
	Updating  bool
	SaveError string
	Chrome    Chrome
	OnAdd     func()
	OnSelect  func(ProviderItem)
	Form      func(layout.Context) layout.Dimensions
}

func (c *Component) OpenProviderForm(id, name, endpoint, protocol, defaultModel string) {
	c.provider.FormVisible = true
	c.provider.FormSelectedID = id
	c.provider.NameEditor.SetText(name)
	c.provider.EndpointEditor.SetText(endpoint)
	c.provider.APIKeyEditor.SetText("")
	c.provider.SelectedType = "openai"
	if strings.TrimSpace(protocol) != "" {
		c.provider.SelectedType = strings.ToLower(strings.TrimSpace(protocol))
	}
	c.provider.ShowKey = false
	c.provider.TestStatus = ""
	c.provider.TestError = ""
	c.provider.DiscoveredModels = nil
	c.provider.SelectedModel = defaultModel
	c.provider.ModelsDropdownOpen = false
	c.providerModelsList.Position = layout.Position{}
	c.provider.ConfirmDelete = false
	c.provider.ShowValidation = false
	c.provider.initialName = name
	c.provider.initialEndpoint = endpoint
	c.provider.initialAPIKey = ""
	c.provider.initialType = c.provider.SelectedType
	c.provider.initialModel = defaultModel
}

func (c *Component) CloseProviderForm() {
	c.provider.FormVisible = false
	c.provider.FormSelectedID = ""
	c.provider.ConfirmDelete = false
	c.provider.ShowValidation = false
	c.provider.initialName = ""
	c.provider.initialEndpoint = ""
	c.provider.initialAPIKey = ""
	c.provider.initialType = ""
	c.provider.initialModel = ""
}

func (p *ProviderWidgets) dirty() bool {
	if !p.FormVisible {
		return false
	}
	return p.NameEditor.Text() != p.initialName ||
		p.EndpointEditor.Text() != p.initialEndpoint ||
		p.APIKeyEditor.Text() != p.initialAPIKey ||
		p.SelectedType != p.initialType ||
		p.SelectedModel != p.initialModel
}

func (p *ProviderWidgets) nameValue() string {
	name := strings.TrimSpace(p.NameEditor.Text())
	if name == "" {
		name = strings.TrimSpace(p.FormSelectedID)
	}
	return name
}

func providerIsPreset(id string) bool {
	for _, presetID := range []string{"protonman", "opencode", "opencode-go"} {
		if strings.EqualFold(presetID, id) {
			return true
		}
	}
	return false
}

func (c *Component) ProviderModelSelectButton(id string) *widget.Clickable {
	btn, ok := c.provider.ModelSelectButtons[id]
	if !ok {
		btn = new(widget.Clickable)
		if c.provider.ModelSelectButtons == nil {
			c.provider.ModelSelectButtons = make(map[string]*widget.Clickable)
		}
		c.provider.ModelSelectButtons[id] = btn
	}
	return btn
}

// LayoutProviders owns the provider master-detail page.
func (c *Component) LayoutProviders(gtx layout.Context, input ProvidersInput) layout.Dimensions {
	gtx = fillSettingsConstraints(gtx)
	if input.Compact {
		if c.provider.FormVisible {
			return c.layoutProviderEditorPane(gtx, input, true)
		}
		return c.layoutProviderListPane(gtx, input)
	}
	listWidth := gtx.Dp(unit.Dp(252))
	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = listWidth
			gtx.Constraints.Max.X = listWidth
			return c.layoutProviderListPane(gtx, input)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutSettingsVerticalDivider(gtx, input.Chrome)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if c.provider.FormVisible {
				return c.layoutProviderEditorPane(gtx, input, false)
			}
			return c.layoutProviderEmptyPane(gtx, input.Chrome)
		}),
	)
}

type providerListRow struct {
	section string
	item    ProviderItem
	isItem  bool
}

func (c *Component) layoutProviderListPane(gtx layout.Context, input ProvidersInput) layout.Dimensions {
	gtx = fillSettingsConstraints(gtx)
	chrome := input.Chrome
	enabled := !input.Updating
	configured := make([]ProviderItem, 0, len(input.Providers))
	presets := make([]ProviderItem, 0, len(input.Providers))
	for _, provider := range input.Providers {
		if provider.IsConfigured {
			configured = append(configured, provider)
		} else {
			presets = append(presets, provider)
		}
	}
	rows := make([]providerListRow, 0, len(input.Providers)+2)
	if len(configured) > 0 {
		rows = append(rows, providerListRow{section: "CONFIGURED"})
		for _, provider := range configured {
			rows = append(rows, providerListRow{item: provider, isItem: true})
		}
	}
	if len(presets) > 0 {
		rows = append(rows, providerListRow{section: "PRESETS"})
		for _, provider := range presets {
			rows = append(rows, providerListRow{item: provider, isItem: true})
		}
	}
	if len(rows) == 0 {
		rows = append(rows, providerListRow{section: "NO PROVIDERS"})
	}
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 12, Bottom: 8, Left: 14, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layoutSettingsSectionLabel(gtx, chrome, "PROVIDERS")
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutSettingsOutlineButton(gtx, chrome, &c.provider.AddCustomButton, "+ Add", enabled, func() {
							c.navigate(func() {
								if input.OnAdd != nil {
									input.OnAdd()
								}
							})
						})
					}),
				)
			})
		}),
	}
	if strings.TrimSpace(input.SaveError) != "" && !c.provider.FormVisible {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Bottom: 8, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layoutSettingsInlineWarning(gtx, chrome, strings.TrimSpace(input.SaveError))
			})
		}))
	}
	children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		c.providerList.Axis = layout.Vertical
		return c.providerList.Layout(gtx, len(rows), func(gtx layout.Context, index int) layout.Dimensions {
			row := rows[index]
			if !row.isItem {
				if row.section == "NO PROVIDERS" {
					return uikit.Inset{Top: 16, Bottom: 8, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, "No providers configured. Add a provider to start.", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 3)
					})
				}
				return uikit.Inset{Top: 8, Bottom: 6, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layoutSettingsSectionLabel(gtx, chrome, row.section)
				})
			}
			provider := row.item
			return uikit.Inset{Left: 12, Right: 12, Bottom: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				selected := c.provider.FormVisible && c.provider.FormSelectedID == provider.ID
				return c.LayoutProviderCard(gtx, ProviderCardInput{
					Provider: provider, Selected: selected, Enabled: enabled, Chrome: chrome,
					OnSelect: func(item ProviderItem) {
						if c.provider.FormVisible && c.provider.FormSelectedID == item.ID {
							c.navigate(func() { c.CloseProviderForm() })
							return
						}
						c.navigate(func() {
							if input.OnSelect != nil {
								input.OnSelect(item)
							}
						})
					},
				})
			})
		})
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (c *Component) layoutProviderEditorPane(gtx layout.Context, input ProvidersInput, compact bool) layout.Dimensions {
	gtx = fillSettingsConstraints(gtx)
	children := make([]layout.FlexChild, 0, 2)
	if compact {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 6, Bottom: 2, Left: 10, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layoutSettingsBackRow(gtx, input.Chrome, &c.provider.BackButton, "Model Providers", func() {
					c.navigate(func() { c.CloseProviderForm() })
				})
			})
		}))
	}
	topInset := unit.Dp(14)
	if compact {
		topInset = 4
	}
	if input.Form != nil {
		children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if gtx.Constraints.Max.X > 0 {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
			}
			c.providerForm.Axis = layout.Vertical
			return c.providerForm.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
				if gtx.Constraints.Max.X > 0 {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
				}
				return uikit.Inset{Top: topInset, Bottom: 18, Left: 14, Right: 16}.Layout(gtx, input.Form)
			})
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (c *Component) layoutProviderEmptyPane(gtx layout.Context, chrome Chrome) layout.Dimensions {
	gtx = fillSettingsConstraints(gtx)
	return uikit.Inset{Top: 28, Bottom: 20, Left: 24, Right: 24}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, "Select a provider", uikit.TextTitleMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, "Choose a provider from the list to edit its endpoint, key, and default model, or add a custom OpenAI-compatible provider.", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 3)
				})
			}),
		)
	})
}

// LayoutProviderCard renders one provider summary card and owns its click state.
func (c *Component) LayoutProviderCard(gtx layout.Context, input ProviderCardInput) layout.Dimensions {
	p, chrome := input.Provider, input.Chrome
	button := c.provider.CardButtons[p.ID]
	if button == nil {
		button = new(widget.Clickable)
		c.provider.CardButtons[p.ID] = button
	}
	if input.Enabled && button.Clicked(gtx) && input.OnSelect != nil {
		input.OnSelect(p)
	}
	rowGtx := gtx
	if !input.Enabled {
		rowGtx = rowGtx.Disabled()
	}
	semantic.Button.Add(rowGtx.Ops)
	semantic.EnabledOp(input.Enabled).Add(rowGtx.Ops)
	semantic.SelectedOp(input.Selected).Add(rowGtx.Ops)
	semantic.DescriptionOp("Configure provider " + p.Name).Add(rowGtx.Ops)
	bg, border, borderWidth := chrome.Colors.SurfaceContainerLow, chrome.Colors.OutlineVariant, 1
	if input.Selected {
		bg, border, borderWidth = chrome.Colors.SurfaceContainerHigh, chrome.Colors.Primary, 2
	} else if input.Enabled && button.Hovered() {
		bg = chrome.Colors.SurfaceContainerHighest
	}
	return button.Layout(rowGtx, func(gtx layout.Context) layout.Dimensions {
		return chrome.BorderSurface(gtx, uikit.ShapeLarge, bg, border, borderWidth, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 10, Bottom: 10, Left: 12, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, p.Name, uikit.TextLabelLarge, font.SemiBold, chrome.Colors.OnSurface, 1)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if chrome.ActionIcon == nil {
									return layout.Dimensions{}
								}
								icon := uikit.IconChevronRight
								if input.Selected {
									icon = uikit.IconChevronDown
								}
								return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.ActionIcon(gtx, icon, 12, chrome.Colors.OnSurfaceVariant)
								})
							}),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						badges := make([]layout.FlexChild, 0, 6)
						addBadge := func(label string, bg, fg color.NRGBA) {
							if len(badges) > 0 {
								badges = append(badges, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return layout.Spacer{Width: unit.Dp(4)}.Layout(gtx)
								}))
							}
							badges = append(badges, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return layoutSettingsBadge(gtx, chrome, label, bg, fg)
							}))
						}
						if p.IsActive {
							addBadge("Active Default", chrome.Colors.Primary, chrome.Colors.OnPrimary)
						}
						if p.IsFree {
							addBadge("Free", chrome.Colors.SuccessContainer, chrome.Colors.OnSuccessContainer)
						}
						if p.RequiresKey && !p.IsActive {
							if p.HasKey {
								addBadge("Configured", chrome.Colors.SecondaryContainer, chrome.Colors.OnSecondaryContainer)
							} else {
								addBadge("API Key Required", chrome.Colors.SurfaceContainerHighest, chrome.Colors.OnSurfaceVariant)
							}
						}
						if len(badges) == 0 {
							return layout.Dimensions{}
						}
						return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, badges...)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						sub := strings.TrimSpace(p.BaseURL)
						if p.DefaultModel != "" {
							if sub != "" {
								sub += " · "
							}
							sub += "Default: " + p.DefaultModel
						}
						if sub == "" {
							sub = strings.TrimSpace(p.Protocol)
						}
						if sub == "" {
							return layout.Dimensions{}
						}
						return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, sub, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
						})
					}),
				)
			})
		})
	})
}

func (c *Component) LayoutProviderForm(gtx layout.Context, input ProviderFormInput) layout.Dimensions {
	isPreset := providerIsPreset(c.provider.FormSelectedID)
	nameValue := c.provider.nameValue()
	title := "Configure " + nameValue
	if !isPreset && c.provider.FormSelectedID == "" {
		title = "Add Custom OpenAI-Compatible Provider"
	} else if nameValue == "" {
		title = "Configure Provider"
	}
	chrome := input.Chrome
	enabled := !input.Updating
	if !enabled {
		gtx = gtx.Disabled()
	}
	c.provider.SelectedType = "openai"
	c.provider.APIKeyEditor.Mask = '•'
	if c.provider.ShowKey {
		c.provider.APIKeyEditor.Mask = 0
	}
	if enabled && c.provider.ShowKeyButton.Clicked(gtx) {
		c.provider.ShowKey = !c.provider.ShowKey
		if c.provider.ShowKey {
			c.provider.APIKeyEditor.Mask = 0
		} else {
			c.provider.APIKeyEditor.Mask = '•'
		}
	}

	nameEditable := !isPreset && enabled
	c.provider.NameEditor.ReadOnly = !nameEditable
	c.provider.EndpointEditor.ReadOnly = !enabled
	c.provider.APIKeyEditor.ReadOnly = !enabled

	nameError := ""
	if c.provider.ShowValidation && !isPreset && strings.TrimSpace(c.provider.NameEditor.Text()) == "" {
		nameError = "Provider name is required."
	}
	endpointError := ""
	if c.provider.ShowValidation && strings.TrimSpace(c.provider.EndpointEditor.Text()) == "" {
		endpointError = "Base URL is required."
	}
	validate := func() bool {
		c.provider.ShowValidation = true
		if !isPreset && strings.TrimSpace(c.provider.NameEditor.Text()) == "" {
			return false
		}
		if strings.TrimSpace(c.provider.EndpointEditor.Text()) == "" {
			return false
		}
		return true
	}

	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return chrome.Label(gtx, title, uikit.TextTitleMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
		}),
	}
	if strings.TrimSpace(input.SaveError) != "" {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layoutSettingsInlineWarning(gtx, chrome, strings.TrimSpace(input.SaveError))
			})
		}))
	}
	children = append(children,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 12, Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layoutSettingsEditor(gtx, chrome, "Provider Name", "", &c.provider.NameEditor, nameEditable, unit.Dp(38), nameError)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layoutSettingsEditor(gtx, chrome, "Base URL / Endpoint", "", &c.provider.EndpointEditor, enabled, unit.Dp(38), endpointError)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, "Protocol", uikit.TextLabelSmall, font.Medium, chrome.Colors.OnSurfaceVariant, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layoutSettingsBadge(gtx, chrome, "OpenAI-compatible", chrome.Colors.PrimaryContainer, chrome.Colors.OnPrimaryContainer)
						})
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, "API Key", uikit.TextLabelSmall, font.Medium, chrome.Colors.OnSurfaceVariant, 1)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									icon := uikit.IconEye
									description := "Show API key"
									if c.provider.ShowKey {
										icon = uikit.IconEyeOff
										description = "Hide API key"
									}
									return layoutSettingsIconButton(gtx, chrome, &c.provider.ShowKeyButton, icon, unit.Dp(28), description, enabled)
								}),
							)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutSettingsEditor(gtx, chrome, "", "Leave blank to keep existing key", &c.provider.APIKeyEditor, enabled, unit.Dp(38), "")
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.layoutTestConnectionRow(gtx, testConnectionInput{
					Loading: input.ProviderModelsLoading, Enabled: enabled, Chrome: chrome, OnFetch: input.OnFetchModels,
				})
			})
		}),
	)

	models := c.provider.DiscoveredModels
	if len(models) == 0 && input.ProviderModels != nil {
		models = input.ProviderModels[strings.ToLower(c.provider.FormSelectedID)]
	}
	if len(models) > 0 {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Bottom: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.layoutModelSelectionDropdown(gtx, models, enabled, chrome)
			})
		}))
	}

	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return c.layoutProviderFormButtons(gtx, providerFormInput{
				IsPreset: isPreset, Enabled: enabled, Chrome: chrome, OnSave: input.OnSave, OnDelete: input.OnDelete,
				Validate: validate,
			})
		})
	}))

	return chrome.BorderSurface(gtx, uikit.ShapeLarge, chrome.Colors.SurfaceContainerLow, chrome.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 16, Bottom: 16, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		})
	})
}

type testConnectionInput struct {
	Loading map[string]bool
	Enabled bool
	Chrome  Chrome
	OnFetch func(id, endpoint, key, proto string, cb func([]string, error))
}

func (c *Component) layoutTestConnectionRow(gtx layout.Context, in testConnectionInput) layout.Dimensions {
	loading := in.Loading
	enabled := in.Enabled
	chrome := in.Chrome
	onFetch := in.OnFetch
	id := c.provider.FormSelectedID
	if id == "" {
		id = strings.TrimSpace(c.provider.NameEditor.Text())
	}
	isLoading := loading != nil && loading[strings.ToLower(id)]
	btnText := "Test & Fetch Models"
	if isLoading {
		btnText = "Testing…"
	}
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return chrome.Button(gtx, &c.provider.TestButton, btnText, enabled && !isLoading, func() {
				c.provider.TestStatus = "Connecting & discovering models…"
				c.provider.TestError = ""
				endpoint := strings.TrimSpace(c.provider.EndpointEditor.Text())
				key := strings.TrimSpace(c.provider.APIKeyEditor.Text())
				proto := c.provider.SelectedType
				if onFetch != nil {
					onFetch(id, endpoint, key, proto, func(models []string, err error) {
						if err != nil {
							c.provider.TestError = err.Error()
							c.provider.TestStatus = ""
						} else {
							c.provider.DiscoveredModels = models
							c.provider.TestStatus = fmt.Sprintf("Connected · %d models found", len(models))
							if len(models) > 0 && c.provider.SelectedModel == "" {
								c.provider.SelectedModel = models[0]
							}
						}
					})
				}
			})
		}),
	}
	if c.provider.TestError != "" || c.provider.TestStatus != "" {
		children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			text := c.provider.TestStatus
			fg := chrome.Colors.OnSuccessContainer
			icon := uikit.IconCheck
			if c.provider.TestError != "" {
				text = c.provider.TestError
				fg = chrome.Colors.OnErrorContainer
				icon = uikit.IconWarning
			}
			return uikit.Inset{Left: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if chrome.ActionIcon == nil {
							return layout.Dimensions{}
						}
						return chrome.ActionIcon(gtx, icon, 12, fg)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, text, uikit.TextLabelSmall, font.Medium, fg, 2)
						})
					}),
				)
			})
		}))
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
}

func (c *Component) layoutModelSelectionDropdown(gtx layout.Context, models []string, enabled bool, chrome Chrome) layout.Dimensions {
	if enabled && c.provider.ModelsDropdownButton.Clicked(gtx) {
		c.provider.ModelsDropdownOpen = !c.provider.ModelsDropdownOpen
		if c.provider.ModelsDropdownOpen {
			// Start scrolled so the selected model is in the visible window.
			first := 0
			if idx := slices.Index(models, c.provider.SelectedModel); idx > 7 {
				first = idx - 7
			}
			c.providerModelsList.Position = layout.Position{First: first}
		}
	}
	current := c.provider.SelectedModel
	if current == "" && len(models) > 0 {
		current = models[0]
	}
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, "Default Model", uikit.TextLabelSmall, font.Medium, chrome.Colors.OnSurfaceVariant, 1)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = gtx.Dp(38)
			if gtx.Constraints.Max.X > 0 {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
			}
			return c.provider.ModelsDropdownButton.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.BorderSurface(gtx, uikit.ShapeSmall, chrome.Colors.Surface, chrome.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 8, Bottom: 8, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, current, uikit.TextLabelMedium, font.Medium, chrome.Colors.OnSurface, 1)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if chrome.ActionIcon == nil {
									return layout.Dimensions{}
								}
								icon := uikit.IconChevronDown
								if c.provider.ModelsDropdownOpen {
									icon = uikit.IconChevronUp
								}
								return chrome.ActionIcon(gtx, icon, 12, chrome.Colors.OnSurfaceVariant)
							}),
						)
					})
				})
			})
		}),
	}
	if c.provider.ModelsDropdownOpen {
		// Virtualized: only visible rows are measured, shaped, and click-polled.
		// The previous Flex laid out every discovered model per frame and grew
		// unbounded in height. Height fits ~8 rows; the list scrolls beyond.
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.BorderSurface(gtx, uikit.ShapeSmall, chrome.Colors.SurfaceContainerHigh, chrome.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 4, Bottom: 4, Left: 4, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.Y = 0
						gtx.Constraints.Max.Y = gtx.Dp(31 * 8)
						c.providerModelsList.Axis = layout.Vertical
						return c.providerModelsList.Layout(gtx, len(models), func(gtx layout.Context, index int) layout.Dimensions {
							modelID := models[index]
							btn := c.ProviderModelSelectButton(modelID)
							if enabled && btn.Clicked(gtx) {
								c.provider.SelectedModel = modelID
								c.provider.ModelsDropdownOpen = false
							}
							isSelected := modelID == current
							bg := color.NRGBA{}
							fg := chrome.Colors.OnSurface
							if isSelected {
								bg = chrome.Colors.PrimaryContainer
								fg = chrome.Colors.OnPrimaryContainer
							}
							return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.RoundedSurface(gtx, uikit.ShapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Top: 5, Bottom: 5, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												if !isSelected || chrome.ActionIcon == nil {
													return layout.Dimensions{}
												}
												return uikit.Inset{Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
													return chrome.ActionIcon(gtx, uikit.IconCheck, 12, fg)
												})
											}),
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												return chrome.Label(gtx, modelID, uikit.TextLabelSmall, font.Normal, fg, 1)
											}),
										)
									})
								})
							})
						})
					})
				})
			})
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

type providerFormInput struct {
	IsPreset bool
	Enabled  bool
	Chrome   Chrome
	OnSave   func(ProviderSaveParams, func(error))
	OnDelete func(string, func(error))
	Validate func() bool
}

func (c *Component) layoutProviderFormButtons(gtx layout.Context, in providerFormInput) layout.Dimensions {
	chrome := in.Chrome
	enabled := in.Enabled
	providerName := c.provider.nameValue()
	canRemove := !in.IsPreset && c.provider.FormSelectedID != ""
	if c.provider.ConfirmDelete && canRemove {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return chrome.BorderSurface(gtx, uikit.ShapeSmall, chrome.Colors.ErrorContainer, chrome.Colors.ErrorContainer, 1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 10, Bottom: 10, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, "Delete this provider? This cannot be undone.", uikit.TextLabelSmall, font.SemiBold, chrome.Colors.OnErrorContainer, 2)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return chrome.Button(gtx, &c.provider.CancelDeleteButton, "Cancel", enabled, func() {
												c.provider.ConfirmDelete = false
											})
										}),
										layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Spacer{}.Layout(gtx) }),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return chrome.DangerButton(gtx, &c.provider.ConfirmDeleteButton, "Confirm Delete", enabled, func() {
												if in.OnDelete == nil {
													return
												}
												target := providerName
												c.provider.ConfirmDelete = false
												in.OnDelete(target, func(err error) {
													if err == nil {
														c.CloseProviderForm()
													}
												})
											})
										}),
									)
								})
							}),
						)
					})
				})
			}),
		)
	}
	saveActivate := func(gtx layout.Context) layout.Dimensions {
		return chrome.PrimaryButton(gtx, &c.provider.SaveActivateButton, "Save & Activate", enabled, func() {
			if in.Validate != nil && !in.Validate() {
				return
			}
			c.submitProviderSave(providerName, true, in.OnSave)
		})
	}
	save := func(gtx layout.Context) layout.Dimensions {
		return chrome.Button(gtx, &c.provider.SaveButton, "Save", enabled, func() {
			if in.Validate != nil && !in.Validate() {
				return
			}
			c.submitProviderSave(providerName, false, in.OnSave)
		})
	}
	cancel := func(gtx layout.Context) layout.Dimensions {
		return chrome.Button(gtx, &c.provider.CancelButton, "Cancel", enabled, func() {
			c.CloseProviderForm()
		})
	}
	deleteButton := func(gtx layout.Context) layout.Dimensions {
		if !canRemove {
			return layout.Dimensions{}
		}
		return chrome.DangerButton(gtx, &c.provider.DeleteButton, "Delete Provider", enabled, func() {
			c.provider.ConfirmDelete = true
		})
	}
	if gtx.Constraints.Max.X > 0 && gtx.Constraints.Max.X < gtx.Dp(380) {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(saveActivate),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 8}.Layout(gtx, save)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 8}.Layout(gtx, cancel)
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if !canRemove {
					return layout.Dimensions{}
				}
				return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(deleteButton),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Spacer{}.Layout(gtx) }),
					)
				})
			}),
		)
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(saveActivate),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 8}.Layout(gtx, save)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 8}.Layout(gtx, cancel)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Spacer{}.Layout(gtx) }),
		layout.Rigid(deleteButton),
	)
}

func (c *Component) submitProviderSave(name string, activate bool, onSave func(ProviderSaveParams, func(error))) {
	if onSave == nil {
		return
	}
	params := ProviderSaveParams{
		ProviderName: name,
		ProviderType: c.provider.SelectedType,
		PreviousName: c.provider.FormSelectedID,
		BaseURL:      strings.TrimSpace(c.provider.EndpointEditor.Text()),
		APIKey:       strings.TrimSpace(c.provider.APIKeyEditor.Text()),
		DefaultModel: strings.TrimSpace(c.provider.SelectedModel),
		Activate:     activate,
	}
	onSave(params, func(err error) {
		if err == nil {
			c.CloseProviderForm()
		}
	})
}
