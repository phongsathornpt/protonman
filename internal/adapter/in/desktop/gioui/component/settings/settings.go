//go:build desktop || desktop_gio

// Package settings owns the desktop settings surface: modal interaction state,
// page navigation, dirty-edit guarding, scrolling, and shared settings layout.
// The shell provides each page's feature content and application callbacks.
package settings

import (
	"image"
	"image/color"
	"io"
	"math"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/clipboard"
	"gioui.org/io/key"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/base/buildinfo"
)

const (
	GeneralTab = iota
	AuthenticationTab
	ProvidersTab
	MCPTab
	PermissionsTab
	RemoteTab
	AboutTab
)

const (
	modalMaxWidthDp       = 1024
	modalMaxHeightDp      = 760
	modalViewportMarginDp = 24
	navWidthDp            = 200
	modalCompactWidthDp   = 820
)

var tabLabels = [...]string{"General", "Authentication", "Model Providers", "MCP Integrations", "Permissions", "Remote", "About"}

// Chrome is the shared uikit surface; settings needs no extra primitives.
type Chrome = uikit.Chrome

// RemoteHooks lets an embedded Remote tab participate in settings dirty-edit
// guarding and Escape stepping (Detail -> List) without coupling settings to
// the remote-connection component.
type RemoteHooks struct {
	Dirty       func() bool
	Discard     func()
	OnEscape    func() bool
	InDetail    func() bool
	BackToList  func()
	InlineGuard bool
}

type ViewInput struct {
	Chrome       Chrome
	Content      func(layout.Context, int, bool) layout.Dimensions
	OnClose      func()
	RemoteOnline bool
}

type Component struct {
	open                    bool
	activeTab               int
	scrim                   widget.Clickable
	card                    widget.Clickable
	close                   widget.Clickable
	tabButtons              [len(tabLabels)]widget.Clickable
	list                    layout.List
	providerList            layout.List
	providerModelsList      layout.List
	providerForm            layout.List
	mcpList                 layout.List
	mcpForm                 layout.List
	themeButtons            map[string]*widget.Clickable
	mcp                     MCPWidgets
	provider                ProviderWidgets
	permissions             PermissionWidgets
	authMethodButtons       map[string]*widget.Clickable
	authRefreshButton       widget.Clickable
	authLogoutButton        widget.Clickable
	authLogoutConfirmButton widget.Clickable
	authLogoutCancelButton  widget.Clickable
	authConfirmLogout       bool

	aboutCopyButton widget.Clickable
	aboutRepoButton widget.Clickable
	aboutCopiedAt   time.Time

	guardActive        bool
	pendingGuard       func()
	guardStayButton    widget.Clickable
	guardDiscardButton widget.Clickable
	remoteHooks        RemoteHooks
}

// ProviderWidgets keeps editor and interaction state for Model Providers in
// the settings feature component rather than in the root shell.
type ProviderWidgets struct {
	FormVisible, ShowKey, ModelsDropdownOpen bool
	FormSelectedID, SelectedType             string
	NameEditor, EndpointEditor, APIKeyEditor widget.Editor
	TypeOpenAIButton                         widget.Clickable
	ShowKeyButton, TestButton                widget.Clickable
	SaveButton, SaveActivateButton           widget.Clickable
	DeleteButton, CancelButton               widget.Clickable
	AddCustomButton                          widget.Clickable
	BackButton                               widget.Clickable
	ConfirmDeleteButton, CancelDeleteButton  widget.Clickable
	CardButtons                              map[string]*widget.Clickable
	TestStatus, TestError                    string
	DiscoveredModels                         []string
	SelectedModel                            string
	ModelSelectButtons                       map[string]*widget.Clickable
	ModelsDropdownButton                     widget.Clickable
	ConfirmDelete, ShowValidation            bool

	// SaveStatus is the transient UI feedback ("Saved", "Saving…"). Save
	// completion crosses from the controller goroutine through saveResult so
	// widget state is only mutated on the layout goroutine.
	SaveStatus  string
	savePending bool
	saveError   string
	saveSeq     uint64
	saveResult  chan providerSaveResult

	initialName, initialEndpoint, initialAPIKey string
	initialType, initialModel                   string
}

// MCPWidgets stores the editor and interaction state for the MCP integration
// settings view while its renderer is being migrated into this package.
type MCPWidgets struct {
	NameEditor, CommandEditor, ArgsEditor, EnvEditor widget.Editor
	SelectedName, EditorKey                          string
	FormVisible                                      bool
	IntegrationButtons                               map[string]*widget.Clickable
	IntegrationLive                                  map[string]struct{}
	SyncRevision                                     uint64
	SyncRevisionSet                                  bool
	FormToggleButton, SaveButton, RemoveButton       widget.Clickable
	CloseButton, CancelButton, BackButton            widget.Clickable
	PresetGitHubButton, PresetMemoryButton           widget.Clickable
	PresetFilesystemButton, PresetFetchButton        widget.Clickable
	PresetCustomButton                               widget.Clickable
	ConfirmDelete                                    bool
	ConfirmDeleteButton, CancelDeleteButton          widget.Clickable
	ReconnectButton                                  widget.Clickable
	ShowValidation                                   bool

	initialName, initialCommand, initialArgs, initialEnv string
}

func New() *Component {
	return &Component{
		list:               layout.List{Axis: layout.Vertical},
		providerList:       layout.List{Axis: layout.Vertical},
		providerModelsList: layout.List{Axis: layout.Vertical},
		providerForm:       layout.List{Axis: layout.Vertical},
		mcpList:            layout.List{Axis: layout.Vertical},
		mcpForm:            layout.List{Axis: layout.Vertical},
		provider: ProviderWidgets{
			NameEditor:     widget.Editor{SingleLine: true, MaxLen: 256},
			EndpointEditor: widget.Editor{SingleLine: true, MaxLen: 2048},
			APIKeyEditor:   widget.Editor{SingleLine: true, MaxLen: 1024},
			CardButtons:    make(map[string]*widget.Clickable), ModelSelectButtons: make(map[string]*widget.Clickable),
		},
		mcp: MCPWidgets{
			NameEditor: widget.Editor{SingleLine: true, MaxLen: 256}, CommandEditor: widget.Editor{SingleLine: true, MaxLen: 1024},
			ArgsEditor: widget.Editor{MaxLen: 4096}, EnvEditor: widget.Editor{MaxLen: 4096},
			IntegrationButtons: make(map[string]*widget.Clickable),
		},
		permissions:       newPermissionWidgets(),
		authMethodButtons: make(map[string]*widget.Clickable),
	}
}

func (c *Component) MCPWidgets() *MCPWidgets           { return &c.mcp }
func (c *Component) ProviderWidgets() *ProviderWidgets { return &c.provider }

// AuthMethodButton returns the clickable owned by the authentication method id.
func (c *Component) AuthMethodButton(id string) *widget.Clickable {
	button, ok := c.authMethodButtons[id]
	if !ok {
		button = new(widget.Clickable)
		if c.authMethodButtons == nil {
			c.authMethodButtons = make(map[string]*widget.Clickable)
		}
		c.authMethodButtons[id] = button
	}
	return button
}

// AuthRefreshButton returns the manual auth/status refresh action.
func (c *Component) AuthRefreshButton() *widget.Clickable { return &c.authRefreshButton }

// AuthLogoutButton returns the authentication sign-out action.
func (c *Component) AuthLogoutButton() *widget.Clickable { return &c.authLogoutButton }

// AuthLogoutConfirmButton returns the inline sign-out confirmation action.
func (c *Component) AuthLogoutConfirmButton() *widget.Clickable { return &c.authLogoutConfirmButton }

func (c *Component) Show() { c.open = true }

func (c *Component) Close() {
	c.open = false
	c.DismissGuard()
}

func (c *Component) IsOpen() bool { return c.open }

func (c *Component) ActiveTab() int { return c.activeTab }

func (c *Component) SetActiveTab(tab int) { c.activeTab = max(0, min(tab, len(tabLabels)-1)) }

// SetRemoteHooks registers callbacks for the embedded Remote tab.
func (c *Component) SetRemoteHooks(hooks RemoteHooks) { c.remoteHooks = hooks }

// Navigate runs action immediately when clean or arms the unified unsaved-changes
// guard when the active settings surface has pending edits.
func (c *Component) Navigate(action func()) {
	if action == nil {
		return
	}
	c.navigate(action)
}

// NavigateToTab switches tabs through the unified unsaved-changes guard.
func (c *Component) NavigateToTab(tab int) {
	target := max(0, min(tab, len(tabLabels)-1))
	if target == c.activeTab {
		return
	}
	c.navigate(func() { c.setActiveTabClean(target) })
}

// LayoutGuardBar renders the unified unsaved-changes bar when active. Tabs with
// their own bottom footer call this directly above the footer so the dock stays
// intact as a single unit.
func (c *Component) LayoutGuardBar(gtx layout.Context, chrome Chrome) layout.Dimensions {
	if !c.guardActive {
		return layout.Dimensions{}
	}
	return c.layoutGuardBar(gtx, chrome)
}

// GuardActive reports whether the unsaved-changes bar is waiting for a
// Stay/Discard decision.
func (c *Component) GuardActive() bool { return c.guardActive }

// Dirty reports whether the active settings page has unsaved edits.
func (c *Component) Dirty() bool { return c.isDirty() }

// HandleEscape applies Escape semantics: dismiss an active guard (Stay), let
// the Remote tab consume inner confirmations or step back from Detail to List
// (guarded if dirty), or request closing the modal.
func (c *Component) HandleEscape(onClose func()) {
	if !c.open {
		return
	}
	if c.guardActive {
		c.DismissGuard()
		return
	}
	if c.activeTab == AuthenticationTab && c.authConfirmLogout {
		c.authConfirmLogout = false
		return
	}
	if c.activeTab == ProvidersTab && c.provider.ConfirmDelete {
		c.provider.ConfirmDelete = false
		return
	}
	if c.activeTab == MCPTab && c.mcp.ConfirmDelete {
		c.mcp.ConfirmDelete = false
		return
	}
	if c.activeTab == RemoteTab {
		if c.remoteHooks.OnEscape != nil && c.remoteHooks.OnEscape() {
			return
		}
		if c.remoteHooks.InDetail != nil && c.remoteHooks.InDetail() && c.remoteHooks.BackToList != nil {
			c.navigate(c.remoteHooks.BackToList)
			return
		}
	}
	c.RequestClose(onClose)
}

// RequestClose closes the modal immediately when clean; otherwise it arms the
// inline unsaved-changes guard so the caller can resolve Stay/Discard.
func (c *Component) RequestClose(onClose func()) {
	if !c.open || c.guardActive {
		return
	}
	closeAction := func() {
		c.Close()
		if onClose != nil {
			onClose()
		}
	}
	if c.isDirty() {
		c.armGuard(closeAction)
		return
	}
	closeAction()
}

func (c *Component) DismissGuard() {
	c.guardActive = false
	c.pendingGuard = nil
}

func (c *Component) ConfirmDiscard() {
	if !c.guardActive {
		return
	}
	pending := c.pendingGuard
	c.DismissGuard()
	c.discardDirty()
	if pending != nil {
		pending()
	}
}

func (c *Component) isDirty() bool {
	if c.provider.FormVisible && c.provider.dirty() {
		return true
	}
	if c.mcp.FormVisible && c.mcp.dirty() {
		return true
	}
	if c.activeTab == PermissionsTab && c.permissions.dirty {
		return true
	}
	if c.activeTab == RemoteTab && c.remoteHooks.Dirty != nil && c.remoteHooks.Dirty() {
		return true
	}
	return false
}

func (c *Component) armGuard(pending func()) {
	c.guardActive = true
	c.pendingGuard = pending
}

func (c *Component) navigate(action func()) {
	if c.isDirty() {
		c.armGuard(action)
		return
	}
	action()
}

func (c *Component) discardDirty() {
	if c.provider.FormVisible && c.provider.dirty() {
		c.CloseProviderForm()
	}
	if c.mcp.FormVisible && c.mcp.dirty() {
		c.closeMCPForm()
	}
	if c.permissions.dirty {
		c.discardPermissionsDraft()
	}
	if c.remoteHooks.Dirty != nil && c.remoteHooks.Dirty() && c.remoteHooks.Discard != nil {
		c.remoteHooks.Discard()
	}
}

func (c *Component) setActiveTabClean(tab int) {
	if tab == c.activeTab {
		return
	}
	c.activeTab = tab
	c.providerList.Position = layout.Position{}
	c.providerModelsList.Position = layout.Position{}
	c.providerForm.Position = layout.Position{}
	c.mcpList.Position = layout.Position{}
	c.mcpForm.Position = layout.Position{}
	c.list.Position = layout.Position{}
}

// settingsScrimColor matches the reference modal backdrop tone: a cool
// near-black scrim at 46% sRGB for dark themes and a 24% sRGB scrim for Latte.
// Gio composites alpha in linear light, so the sRGB opacity is converted to
// linear-light alpha to avoid washed-out text bleeding through on dark themes.
func settingsScrimColor(surface color.NRGBA) color.NRGBA {
	luminance := 0.299*float32(surface.R) + 0.587*float32(surface.G) + 0.114*float32(surface.B)
	if luminance >= 128 {
		return color.NRGBA{A: srgbAlphaToLinearAlpha(0.24)}
	}
	return color.NRGBA{R: 8, G: 8, B: 16, A: srgbAlphaToLinearAlpha(0.46)}
}

func srgbAlphaToLinearAlpha(srgbAlpha float64) uint8 {
	remaining := math.Max(0, math.Min(1, 1-srgbAlpha))
	var remainingLinear float64
	if remaining <= 0.04045 {
		remainingLinear = remaining / 12.92
	} else {
		remainingLinear = math.Pow((remaining+0.055)/1.055, 2.4)
	}
	return uint8(math.Round((1 - remainingLinear) * 255))
}

func (c *Component) Layout(gtx layout.Context, input ViewInput) layout.Dimensions {
	if !c.open {
		return layout.Dimensions{}
	}
	if c.escapePressed(gtx) {
		c.HandleEscape(input.OnClose)
		if !c.open {
			return layout.Dimensions{}
		}
	}
	if c.close.Clicked(gtx) || c.scrim.Clicked(gtx) {
		c.RequestClose(input.OnClose)
		if !c.open {
			return layout.Dimensions{}
		}
	}

	return layout.Stack{Alignment: layout.Center}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, settingsScrimColor(input.Chrome.Colors.Surface), clip.Rect{Max: gtx.Constraints.Max}.Op())
			return c.scrim.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: gtx.Constraints.Max}
			})
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			width := min(gtx.Dp(modalMaxWidthDp), max(0, gtx.Constraints.Max.X-gtx.Dp(2*modalViewportMarginDp)))
			maxHeightDp := unit.Dp(modalMaxHeightDp)
			height := min(gtx.Dp(maxHeightDp), max(0, gtx.Constraints.Max.Y-gtx.Dp(2*modalViewportMarginDp)))
			gtx.Constraints.Min = image.Pt(width, height)
			gtx.Constraints.Max = image.Pt(width, height)
			compactDetail := gtx.Metric.PxToDp(width) < modalCompactWidthDp
			return c.card.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return input.Chrome.BorderSurface(gtx, uikit.ShapeExtraLarge, input.Chrome.Colors.SurfaceContainerHigh, uikit.WithAlpha(input.Chrome.Colors.OutlineVariant, 0.85), 1, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							navWidth := gtx.Dp(navWidthDp)
							gtx.Constraints.Min.X = navWidth
							gtx.Constraints.Max.X = navWidth
							return c.layoutNav(gtx, input.Chrome, input.RemoteOnline)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							width := gtx.Dp(1)
							gtx.Constraints.Min.X = width
							gtx.Constraints.Max.X = width
							gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
							paint.FillShape(gtx.Ops, input.Chrome.Colors.OutlineVariant, clip.Rect{Max: image.Pt(width, gtx.Constraints.Max.Y)}.Op())
							return layout.Dimensions{Size: image.Pt(width, gtx.Constraints.Max.Y)}
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return c.layoutContentPane(gtx, input, compactDetail)
						}),
					)
				})
			})
		}),
	)
}

func (c *Component) layoutNav(gtx layout.Context, chrome Chrome, remoteOnline bool) layout.Dimensions {
	gtx = fillSettingsConstraints(gtx)
	return chrome.RoundedSurface(gtx, uikit.ShapeNone, chrome.Colors.SurfaceContainerLow, func(gtx layout.Context) layout.Dimensions {
		gtx = fillSettingsConstraints(gtx)
		children := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 16, Bottom: 12, Left: 14, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if chrome.ActionIcon == nil {
								return layout.Dimensions{}
							}
							return chrome.ActionIcon(gtx, uikit.IconSettings, 16, chrome.Colors.Primary)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, "Settings", uikit.TextTitleMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
							})
						}),
					)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					items := make([]layout.FlexChild, 0, 3)
					for i := 0; i < AboutTab; i++ {
						index := i
						items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Bottom: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return c.layoutNavItem(gtx, index, chrome, remoteOnline)
							})
						}))
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, items...)
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Spacer{}.Layout(gtx) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 12, Right: 12, Top: 8, Bottom: 8}.Layout(gtx, chrome.Divider)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 10, Right: 10, Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return c.layoutNavItem(gtx, AboutTab, chrome, remoteOnline)
				})
			}),
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func (c *Component) layoutNavItem(gtx layout.Context, index int, chrome Chrome, remoteOnline bool) layout.Dimensions {
	button := &c.tabButtons[index]
	if button.Clicked(gtx) && index != c.activeTab {
		target := index
		c.navigate(func() { c.setActiveTabClean(target) })
	}
	active := c.activeTab == index
	background := color.NRGBA{}
	foreground := chrome.Colors.OnSurfaceVariant
	weight := font.Medium
	if active {
		// Match the provider list's neutral selection language instead of
		// introducing a second, louder purple selection style.
		background = uikit.InterpolateColor(chrome.Colors.SurfaceContainerLow, chrome.Colors.SurfaceContainerHighest, 0.55)
		foreground = chrome.Colors.OnSurface
		weight = font.SemiBold
	} else if button.Hovered() {
		background = chrome.Colors.SurfaceContainerHigh
		foreground = chrome.Colors.OnSurface
	}
	showOnlineDot := index == RemoteTab && remoteOnline
	gtx.Constraints.Min.Y = gtx.Dp(36)
	semantic.Button.Add(gtx.Ops)
	semantic.SelectedOp(active).Add(gtx.Ops)
	desc := tabLabels[index]
	if showOnlineDot {
		desc += ", connected"
	}
	semantic.DescriptionOp(desc).Add(gtx.Ops)
	dims := button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = gtx.Dp(36)
		return chrome.RoundedSurface(gtx, uikit.ShapeMedium, background, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 8, Bottom: 8, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if !showOnlineDot {
					return chrome.Label(gtx, tabLabels[index], uikit.TextLabelMedium, weight, foreground, 1)
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, tabLabels[index], uikit.TextLabelMedium, weight, foreground, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							dot := max(6, gtx.Dp(7))
							paint.FillShape(gtx.Ops, chrome.Colors.OnSuccessContainer, clip.Ellipse{Max: image.Pt(dot, dot)}.Op(gtx.Ops))
							return layout.Dimensions{Size: image.Pt(dot, dot)}
						})
					}),
				)
			})
		})
	})
	if gtx.Focused(button) {
		widget.Border{Color: uikit.WithAlpha(chrome.Colors.Primary, 0.75), CornerRadius: uikit.ShapeMedium, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: dims.Size}
		})
	}
	return dims
}

func (c *Component) layoutContentPane(gtx layout.Context, input ViewInput, compactDetail bool) layout.Dimensions {
	gtx = fillSettingsConstraints(gtx)
	chrome := input.Chrome
	title, subtitle := pageHeader(c.activeTab)
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 16, Bottom: 12, Left: 20, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, title, uikit.TextHeadlineSmall, font.SemiBold, chrome.Colors.OnSurface, 1)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, subtitle, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 2)
								})
							}),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layoutSettingsIconButton(gtx, chrome, &c.close, uikit.IconClose, unit.Dp(28), "Close settings", true)
						})
					}),
				)
			})
		}),
		layout.Rigid(chrome.Divider),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if input.Content == nil {
				return layout.Dimensions{}
			}
			if c.activeTab == GeneralTab || c.activeTab == AuthenticationTab || c.activeTab == AboutTab {
				scrollGtx := fillSettingsConstraints(gtx)
				c.list.Axis = layout.Vertical
				return c.list.Layout(scrollGtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
					if gtx.Constraints.Max.X > 0 {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
					}
					return uikit.Inset{Top: 16, Bottom: 18, Left: 20, Right: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return input.Content(gtx, c.activeTab, compactDetail)
					})
				})
			}
			return input.Content(gtx, c.activeTab, compactDetail)
		}),
	}
	inlineGuard := c.activeTab == PermissionsTab || c.activeTab == MCPTab || (c.activeTab == RemoteTab && c.remoteHooks.InlineGuard)
	if c.guardActive && !inlineGuard {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutGuardBar(gtx, chrome)
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func pageHeader(tab int) (string, string) {
	switch tab {
	case AuthenticationTab:
		return "Authentication", "Review sign-in status, accounts, and available sign-in methods."
	case ProvidersTab:
		return "Model Providers", "Configure API keys, endpoints, and default models for LLM providers."
	case MCPTab:
		return "MCP Integrations", "Connect external stdio tools to your sessions."
	case PermissionsTab:
		return "Permissions", "Choose how tools run, define allow/ask/deny rules, and protect workspace paths."
	case RemoteTab:
		return "Remote", "Manage saved SSH profiles and connect to remote Protonman runtimes."
	case AboutTab:
		return "About", "Version and runtime information."
	default:
		return "General", "Appearance and application preferences."
	}
}

func (c *Component) layoutGuardBar(gtx layout.Context, chrome Chrome) layout.Dimensions {
	background := uikit.InterpolateColor(chrome.Colors.SurfaceContainerLow, chrome.Colors.WarningContainer, 0.38)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(chrome.Divider),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return chrome.RoundedSurface(gtx, uikit.ShapeNone, background, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 8, Bottom: 8, Left: 16, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if chrome.ActionIcon == nil {
								return layout.Dimensions{}
							}
							return chrome.ActionIcon(gtx, uikit.IconWarning, 14, chrome.Colors.OnWarningContainer)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, "Unsaved changes", uikit.TextLabelSmall, font.SemiBold, chrome.Colors.OnWarningContainer, 1)
							})
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Spacer{}.Layout(gtx) }),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layoutSettingsActionButton(gtx, chrome, &c.guardStayButton, "Stay", true, 30, settingsActionSecondary, func() {
								c.DismissGuard()
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layoutSettingsActionButton(gtx, chrome, &c.guardDiscardButton, "Discard", true, 30, settingsActionDanger, func() {
									c.ConfirmDiscard()
								})
							})
						}),
					)
				})
			})
		}),
	)
}

type GeneralInput struct {
	Theme      string
	SystemDark bool
	Chrome     Chrome
	OnSetTheme func(string)
}

// LayoutGeneral owns the appearance settings view with preview swatches.
func (c *Component) LayoutGeneral(gtx layout.Context, input GeneralInput) layout.Dimensions {
	chrome := input.Chrome
	currentTheme := uikit.NormalizeThemeMode(input.Theme)
	if currentTheme == "" {
		currentTheme = "system"
	}
	systemFlavor := "Latte"
	if input.SystemDark {
		systemFlavor = "Mocha"
	}
	themes := [...]themeChoice{
		{"system", "System Default", "Automatically match the OS appearance (currently " + systemFlavor + ")"},
		{"latte", "Latte", "Catppuccin Latte · light palette"},
		{"frappe", "Frappe", "Catppuccin Frappe · warm dark palette"},
		{"macchiato", "Macchiato", "Catppuccin Macchiato · mid dark palette"},
		{"mocha", "Mocha", "Catppuccin Mocha · deep dark palette"},
	}
	columns := 3
	if gtx.Constraints.Max.X < gtx.Dp(560) {
		columns = 2
	}
	if gtx.Constraints.Max.X < gtx.Dp(320) {
		columns = 1
	}
	rows := make([]layout.FlexChild, 0, (len(themes)+columns-1)/columns+3)
	rows = append(rows,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutSettingsSectionLabel(gtx, chrome, "APPEARANCE")
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 4, Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, "Select the visual color scheme for the application chrome and components.", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 2)
			})
		}),
	)
	for start := 0; start < len(themes); start += columns {
		rowStart := start
		rowEnd := min(start+columns, len(themes))
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			children := make([]layout.FlexChild, 0, columns*2)
			for index := rowStart; index < rowEnd; index++ {
				index := index
				children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return c.layoutThemeTile(gtx, themeChoiceInput{
						Choice: themes[index], SelectedTheme: currentTheme, Chrome: chrome, OnSelect: input.OnSetTheme,
						SystemDark: input.SystemDark,
					})
				}))
				if index+1 < rowEnd {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Spacer{Width: unit.Dp(10)}.Layout(gtx)
					}))
				}
			}
			for index := rowEnd; index < rowStart+columns; index++ {
				children = append(children,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Spacer{Width: unit.Dp(10)}.Layout(gtx) }),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} }),
				)
			}
			return uikit.Inset{Bottom: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx, children...)
			})
		}))
	}
	selected := themes[0]
	for _, choice := range themes {
		if choice.mode == currentTheme {
			selected = choice
			break
		}
	}
	rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return chrome.Label(gtx, selected.label+": "+selected.desc, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 2)
		})
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}

// themeChoice describes one selectable appearance option.
type themeChoice struct {
	mode  string
	label string
	desc  string
}

// themeChoiceInput groups the state needed to render one appearance option.
type themeChoiceInput struct {
	Choice        themeChoice
	SelectedTheme string
	Chrome        Chrome
	OnSelect      func(string)
	SystemDark    bool
}

func (c *Component) layoutThemeTile(gtx layout.Context, in themeChoiceInput) layout.Dimensions {
	choice := in.Choice
	if c.themeButtons == nil {
		c.themeButtons = make(map[string]*widget.Clickable)
	}
	button := c.themeButtons[choice.mode]
	if button == nil {
		button = new(widget.Clickable)
		c.themeButtons[choice.mode] = button
	}
	chrome := in.Chrome
	selected := choice.mode == in.SelectedTheme
	if button.Clicked(gtx) && in.OnSelect != nil {
		in.OnSelect(choice.mode)
	}
	background := uikit.InterpolateColor(chrome.Colors.SurfaceContainerHigh, chrome.Colors.SurfaceContainerLow, 0.65)
	border := uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.65)
	if selected {
		background = uikit.InterpolateColor(chrome.Colors.SurfaceContainerHigh, chrome.Colors.PrimaryContainer, 0.55)
		border = uikit.WithAlpha(chrome.Colors.Primary, 0.62)
	} else if button.Hovered() {
		background = uikit.InterpolateColor(chrome.Colors.SurfaceContainerHigh, chrome.Colors.SurfaceContainerHighest, 0.38)
	}
	semantic.Button.Add(gtx.Ops)
	semantic.SelectedOp(selected).Add(gtx.Ops)
	semantic.DescriptionOp(choice.label + ". " + choice.desc).Add(gtx.Ops)
	dims := button.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return chrome.BorderSurface(gtx, uikit.ShapeLarge, background, border, 1, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 8, Bottom: 10, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						mode := choice.mode
						if mode == "system" {
							if in.SystemDark {
								mode = "mocha"
							} else {
								mode = "latte"
							}
						}
						palette := uikit.ColorsForMode(mode)
						return layoutThemeSwatch(gtx, chrome, palette)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, choice.label, uikit.TextLabelMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if !selected || chrome.ActionIcon == nil {
										return layout.Dimensions{}
									}
									return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return chrome.ActionIcon(gtx, uikit.IconCheck, 12, chrome.Colors.Primary)
									})
								}),
							)
						})
					}),
				)
			})
		})
	})
	if gtx.Focused(button) {
		widget.Border{Color: uikit.WithAlpha(chrome.Colors.Primary, 0.75), CornerRadius: uikit.ShapeLarge, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: dims.Size}
		})
	}
	return dims
}

func layoutThemeSwatch(gtx layout.Context, chrome Chrome, palette uikit.Colors) layout.Dimensions {
	height := gtx.Dp(54)
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Max.Y = height
	return chrome.BorderSurface(gtx, uikit.ShapeSmall, palette.Surface, palette.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
		width := gtx.Constraints.Max.X
		gtx.Constraints.Min.Y = height
		gtx.Constraints.Max.Y = height
		if width <= 0 {
			return layout.Dimensions{Size: image.Pt(width, height)}
		}
		topBar := gtx.Dp(12)
		sideWidth := min(gtx.Dp(18), width/4)
		paint.FillShape(gtx.Ops, palette.SurfaceContainerHigh, clip.Rect{Max: image.Pt(width, topBar)}.Op())
		paint.FillShape(gtx.Ops, palette.SurfaceContainerLow, clip.Rect{Min: image.Pt(0, topBar), Max: image.Pt(sideWidth, height)}.Op())
		x := sideWidth + gtx.Dp(8)
		y := topBar + gtx.Dp(8)
		lineWidth := max(gtx.Dp(16), (width-x-gtx.Dp(8))/2)
		paint.FillShape(gtx.Ops, palette.OnSurfaceVariant, clip.RRect{Rect: image.Rect(x, y, min(width-gtx.Dp(8), x+lineWidth), y+gtx.Dp(4)), NE: gtx.Dp(2), NW: gtx.Dp(2), SE: gtx.Dp(2), SW: gtx.Dp(2)}.Op(gtx.Ops))
		y2 := y + gtx.Dp(8)
		paint.FillShape(gtx.Ops, palette.Outline, clip.RRect{Rect: image.Rect(x, y2, min(width-gtx.Dp(8), x+lineWidth*2/3), y2+gtx.Dp(4)), NE: gtx.Dp(2), NW: gtx.Dp(2), SE: gtx.Dp(2), SW: gtx.Dp(2)}.Op(gtx.Ops))
		pillY := height - gtx.Dp(14)
		pillW := min(gtx.Dp(24), max(gtx.Dp(10), width-x-gtx.Dp(8)))
		paint.FillShape(gtx.Ops, palette.Primary, clip.RRect{Rect: image.Rect(x, pillY, x+pillW, pillY+gtx.Dp(8)), NE: gtx.Dp(4), NW: gtx.Dp(4), SE: gtx.Dp(4), SW: gtx.Dp(4)}.Op(gtx.Ops))
		dotSize := gtx.Dp(6)
		dotX, dotY := sideWidth+gtx.Dp(4), topBar+gtx.Dp(4)
		paint.FillShape(gtx.Ops, palette.Primary, clip.RRect{Rect: image.Rect(dotX, dotY, dotX+dotSize, dotY+dotSize), NE: dotSize / 2, NW: dotSize / 2, SE: dotSize / 2, SW: dotSize / 2}.Op(gtx.Ops))
		return layout.Dimensions{Size: image.Pt(width, height)}
	})
}

type AboutInput struct {
	Version    string
	Chrome     Chrome
	OnOpenRepo func()
}

// LayoutAbout renders the compact product summary and repository actions.
func (c *Component) LayoutAbout(gtx layout.Context, input AboutInput) layout.Dimensions {
	chrome := input.Chrome
	version := strings.TrimSpace(input.Version)
	if version == "" {
		version = buildinfo.Version()
	}
	now := gtx.Now
	copied := !c.aboutCopiedAt.IsZero() && now.Sub(c.aboutCopiedAt) < 2*time.Second
	if copied {
		gtx.Execute(op.InvalidateCmd{At: c.aboutCopiedAt.Add(2 * time.Second)})
	}
	copyLabel := "Copy version"
	if copied {
		copyLabel = "Copied"
	}
	copyAction := func() {
		c.aboutCopiedAt = now
		gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(version))})
		gtx.Execute(op.InvalidateCmd{})
	}
	repoAction := func() {
		if input.OnOpenRepo != nil {
			input.OnOpenRepo()
		}
	}
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, chrome.Colors.SurfaceContainerLow, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.72), 1, func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 18, Bottom: 18, Left: 18, Right: 18}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							size := gtx.Dp(42)
							gtx.Constraints.Min = image.Pt(size, size)
							gtx.Constraints.Max = image.Pt(size, size)
							return chrome.RoundedSurface(gtx, uikit.ShapeMedium, chrome.Colors.PrimaryContainer, func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min = image.Pt(size, size)
								gtx.Constraints.Max = image.Pt(size, size)
								return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									if chrome.ActionIcon == nil {
										return layout.Dimensions{}
									}
									return chrome.ActionIcon(gtx, uikit.IconBrandLogo, 22, chrome.Colors.OnPrimaryContainer)
								})
							})
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return chrome.Label(gtx, "Protonman Desktop", uikit.TextTitleLarge, font.SemiBold, chrome.Colors.OnSurface, 1)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return uikit.Inset{Top: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return chrome.Label(gtx, "Autonomous coding agent · Native Gio frontend", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 2)
										})
									}),
								)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layoutSettingsBadge(gtx, chrome, version, uikit.InterpolateColor(chrome.Colors.SurfaceContainerHigh, chrome.Colors.SurfaceContainerHighest, 0.35), chrome.Colors.OnSurfaceVariant)
							})
						}),
					)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, "Drives the Protonman CLI runtime over Agent Client Protocol (ACP) stdio with fail-closed permissions and workspace confinement.", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 3)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						tags := [][]string{{"ACP stdio", "Clean Architecture", "Gio Native GUI", "Fail-Closed Security"}}
						if gtx.Constraints.Max.X < gtx.Dp(520) {
							tags = [][]string{{"ACP stdio", "Clean Architecture"}, {"Gio Native GUI", "Fail-Closed Security"}}
						}
						rows := make([]layout.FlexChild, 0, len(tags))
						for _, row := range tags {
							row := row
							rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Bottom: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									chips := make([]layout.FlexChild, 0, len(row)*2)
									for i, tag := range row {
										tag := tag
										if i > 0 {
											chips = append(chips, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												return layout.Spacer{Width: unit.Dp(6)}.Layout(gtx)
											}))
										}
										chips = append(chips, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											chipBg := uikit.InterpolateColor(chrome.Colors.SurfaceContainerHigh, chrome.Colors.SurfaceContainerHighest, 0.35)
											return chrome.RoundedSurface(gtx, uikit.ShapeFull, chipBg, func(gtx layout.Context) layout.Dimensions {
												return uikit.Inset{Top: 4, Bottom: 4, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
													return chrome.Label(gtx, tag, uikit.TextLabelSmall, font.Medium, chrome.Colors.OnSurfaceVariant, 1)
												})
											})
										}))
									}
									return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, chips...)
								})
							}))
						}
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 8, Bottom: 14}.Layout(gtx, chrome.Divider)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Spacer{}.Layout(gtx) }),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layoutSettingsActionButton(gtx, chrome, &c.aboutCopyButton, copyLabel, true, 34, settingsActionSecondary, copyAction)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layoutSettingsActionButton(gtx, chrome, &c.aboutRepoButton, "Open GitHub", true, 34, settingsActionPrimary, repoAction)
							})
						}),
					)
				}),
			)
		})
	})
}

func (c *Component) escapePressed(gtx layout.Context) bool {
	for {
		event, ok := gtx.Event(key.Filter{Name: key.NameEscape})
		if !ok {
			return false
		}
		if ev, ok := event.(key.Event); ok && ev.State == key.Press {
			return true
		}
	}
}
