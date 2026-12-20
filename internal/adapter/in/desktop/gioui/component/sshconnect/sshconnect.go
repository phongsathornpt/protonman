//go:build desktop || desktop_gio

// Package sshconnect owns the desktop SSH Connect page: connection profiles,
// host/key/password form, live status, remote workspace card, and bounded log
// presentation. Application persistence and SSH transport stay outside.
package sshconnect

import (
	"fmt"
	"image"
	"image/color"
	"strconv"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

const (
	modalMaxWidthDp     = 1120
	modalMaxHeightDp    = 760
	modalMarginDp       = 24
	modalSidebarWidthDp = 210
)

type LogEntry struct {
	At   time.Time
	Text string
}

type Profile struct {
	ID              string
	Name            string
	Host            string
	Port            int
	User            string
	AuthMethod      string
	PrivateKeyPath  string
	RemoteWorkspace string
	KeepAlive       bool
	ForwardAgent    bool
	State           string
	LatencyMs       int64
	AuthMethodLabel string
	HostKey         string
	ConnectedAt     time.Time
	Error           string
	Logs            []LogEntry
}

// ProfileDraft is emitted to the shell for persistence/connect callbacks.
type ProfileDraft struct {
	ID              string
	Name            string
	Host            string
	Port            int
	User            string
	AuthMethod      string
	PrivateKeyPath  string
	RemoteWorkspace string
	KeepAlive       bool
	ForwardAgent    bool
	Password        string
	Passphrase      string
}

type Input struct {
	Chrome        uikit.Chrome
	Items         []Profile
	ActiveID      string
	Error         string
	OnSelect      func(string)
	OnNew         func()
	OnBack        func()
	OnClose       func()
	OnDelete      func(string) error
	OnSave        func(ProfileDraft) (string, error)
	OnTest        func(id, password, passphrase string) error
	OnConnect     func(id, password, passphrase string) error
	OnDisconnect  func(id string) error
	OnOpenSession func(id string) error
	OnBrowseKey   func() (string, error)
}

type Component struct {
	selectedID        string
	loaded            bool
	loadedFingerprint string
	loadedDraft       ProfileDraft
	draft             ProfileDraft
	dirty             bool
	localError        string

	scrim   widget.Clickable
	scroll  layout.List
	navList layout.List

	nameEditor       widget.Editor
	hostEditor       widget.Editor
	portEditor       widget.Editor
	userEditor       widget.Editor
	keyEditor        widget.Editor
	workspaceEditor  widget.Editor
	passwordEditor   widget.Editor
	passphraseEditor widget.Editor

	backButton          widget.Clickable
	closeButton         widget.Clickable
	newButton           widget.Clickable
	saveButton          widget.Clickable
	cancelButton        widget.Clickable
	deleteButton        widget.Clickable
	testButton          widget.Clickable
	connectButton       widget.Clickable
	footerConnectButton widget.Clickable
	disconnectButton    widget.Clickable
	openButton          widget.Clickable
	browseButton        widget.Clickable
	connectionButtons   map[string]*widget.Clickable
	authButtons         map[string]*widget.Clickable
	switchButtons       map[string]*widget.Clickable
}

func New() *Component {
	return &Component{
		scroll:            layout.List{Axis: layout.Vertical},
		navList:           layout.List{Axis: layout.Vertical},
		connectionButtons: make(map[string]*widget.Clickable),
		authButtons:       make(map[string]*widget.Clickable),
		switchButtons:     make(map[string]*widget.Clickable),
		nameEditor:        widget.Editor{SingleLine: true, MaxLen: 120},
		hostEditor:        widget.Editor{SingleLine: true, MaxLen: 512},
		portEditor:        widget.Editor{SingleLine: true, MaxLen: 5},
		userEditor:        widget.Editor{SingleLine: true, MaxLen: 256},
		keyEditor:         widget.Editor{SingleLine: true, MaxLen: 4096},
		workspaceEditor:   widget.Editor{SingleLine: true, MaxLen: 4096},
		passwordEditor:    widget.Editor{SingleLine: true, MaxLen: 1024},
		passphraseEditor:  widget.Editor{SingleLine: true, MaxLen: 1024},
	}
}

func (c *Component) Reset() {
	if c == nil {
		return
	}
	c.selectedID = ""
	c.loaded = false
	c.loadedFingerprint = ""
	c.loadedDraft = ProfileDraft{}
	c.draft = ProfileDraft{}
	c.dirty = false
	c.localError = ""
	c.passwordEditor.SetText("")
	c.passphraseEditor.SetText("")
}

func (c *Component) SelectedID() string { return c.selectedID }

// NameEditor exposes the connection-name editor for focus restoration.
func (c *Component) NameEditor() *widget.Editor { return &c.nameEditor }

func (c *Component) AuthButton(method string) *widget.Clickable {
	if c.authButtons == nil {
		c.authButtons = make(map[string]*widget.Clickable)
	}
	btn := c.authButtons[method]
	if btn == nil {
		btn = new(widget.Clickable)
		c.authButtons[method] = btn
	}
	return btn
}

func (c *Component) SwitchButton(key string) *widget.Clickable {
	if c.switchButtons == nil {
		c.switchButtons = make(map[string]*widget.Clickable)
	}
	btn := c.switchButtons[key]
	if btn == nil {
		btn = new(widget.Clickable)
		c.switchButtons[key] = btn
	}
	return btn
}

func (c *Component) connectionButton(id string) *widget.Clickable {
	if c.connectionButtons == nil {
		c.connectionButtons = make(map[string]*widget.Clickable)
	}
	btn := c.connectionButtons[id]
	if btn == nil {
		btn = new(widget.Clickable)
		c.connectionButtons[id] = btn
	}
	return btn
}

func (c *Component) LoadProfile(profile Profile) {
	c.selectedID = profile.ID
	c.draft = draftFromProfile(profile)
	c.loadedDraft = c.draft
	c.loadedFingerprint = profileFingerprint(profile)
	c.loaded = true
	c.dirty = false
	c.localError = ""
	c.setEditors(c.draft)
}

func (c *Component) StartNew() {
	c.selectedID = ""
	c.draft = ProfileDraft{
		Name: "New connection", Host: "", Port: 22, User: "", AuthMethod: "key",
		RemoteWorkspace: "/srv/app", KeepAlive: true, ForwardAgent: false,
	}
	c.loadedDraft = c.draft
	c.loadedFingerprint = ""
	c.loaded = true
	c.dirty = true
	c.localError = ""
	c.setEditors(c.draft)
}

func (c *Component) setEditors(draft ProfileDraft) {
	c.nameEditor.SetText(draft.Name)
	c.hostEditor.SetText(draft.Host)
	port := draft.Port
	if port <= 0 {
		port = 22
	}
	c.portEditor.SetText(strconv.Itoa(port))
	c.userEditor.SetText(draft.User)
	c.keyEditor.SetText(draft.PrivateKeyPath)
	c.workspaceEditor.SetText(draft.RemoteWorkspace)
	c.passwordEditor.SetText("")
	c.passphraseEditor.SetText("")
}

func draftFromProfile(profile Profile) ProfileDraft {
	auth := strings.TrimSpace(profile.AuthMethod)
	if auth == "" {
		auth = "key"
	}
	return ProfileDraft{
		ID: profile.ID, Name: profile.Name, Host: profile.Host, Port: profile.Port,
		User: profile.User, AuthMethod: auth, PrivateKeyPath: profile.PrivateKeyPath,
		RemoteWorkspace: profile.RemoteWorkspace, KeepAlive: profile.KeepAlive, ForwardAgent: profile.ForwardAgent,
	}
}

func profileFingerprint(profile Profile) string {
	return strings.Join([]string{profile.ID, profile.Name, profile.Host, strconv.Itoa(profile.Port), profile.User, profile.AuthMethod, profile.PrivateKeyPath, profile.RemoteWorkspace, fmt.Sprintf("%t:%t", profile.KeepAlive, profile.ForwardAgent)}, "\x00")
}

func (c *Component) sync(input Input) {
	if c == nil {
		return
	}
	selected := findProfile(input.Items, c.selectedID)
	if selected == nil && input.ActiveID != "" {
		selected = findProfile(input.Items, input.ActiveID)
	}
	if selected == nil && len(input.Items) > 0 && c.selectedID == "" && !c.loaded {
		selected = &input.Items[0]
	}
	if selected == nil {
		if len(input.Items) == 0 && !c.loaded {
			c.selectedID = ""
			c.loaded = false
			c.draft = ProfileDraft{Port: 22, AuthMethod: "key", KeepAlive: true}
			c.loadedDraft = c.draft
			c.setEditors(c.draft)
		}
		return
	}
	if c.loaded && c.selectedID == selected.ID && c.loadedFingerprint == profileFingerprint(*selected) && !c.dirty {
		return
	}
	if c.dirty && c.loaded && c.selectedID == selected.ID {
		return
	}
	c.LoadProfile(*selected)
}

func findProfile(items []Profile, id string) *Profile {
	if id == "" {
		return nil
	}
	for index := range items {
		if items[index].ID == id {
			return &items[index]
		}
	}
	return nil
}

func (c *Component) currentDraft() ProfileDraft {
	port, _ := strconv.Atoi(strings.TrimSpace(c.portEditor.Text()))
	if port == 0 {
		port = 22
	}
	return ProfileDraft{
		ID:              c.draft.ID,
		Name:            strings.TrimSpace(c.nameEditor.Text()),
		Host:            strings.TrimSpace(c.hostEditor.Text()),
		Port:            port,
		User:            strings.TrimSpace(c.userEditor.Text()),
		AuthMethod:      c.draft.AuthMethod,
		PrivateKeyPath:  strings.TrimSpace(c.keyEditor.Text()),
		RemoteWorkspace: strings.TrimSpace(c.workspaceEditor.Text()),
		KeepAlive:       c.draft.KeepAlive,
		ForwardAgent:    c.draft.ForwardAgent,
		Password:        c.passwordEditor.Text(),
		Passphrase:      c.passphraseEditor.Text(),
	}
}

func draftsEqual(left, right ProfileDraft) bool {
	return left.ID == right.ID && left.Name == right.Name && left.Host == right.Host && left.Port == right.Port &&
		left.User == right.User && left.AuthMethod == right.AuthMethod && left.PrivateKeyPath == right.PrivateKeyPath &&
		left.RemoteWorkspace == right.RemoteWorkspace && left.KeepAlive == right.KeepAlive && left.ForwardAgent == right.ForwardAgent
}

func (c *Component) refreshDirty() {
	current := c.currentDraft()
	c.dirty = !draftsEqual(current, c.loadedDraft)
}

func (c *Component) Layout(gtx layout.Context, input Input) layout.Dimensions {
	if c == nil {
		return layout.Dimensions{}
	}
	c.sync(input)
	c.refreshDirty()
	if strings.TrimSpace(input.Error) != "" {
		c.localError = strings.TrimSpace(input.Error)
	}
	chrome := input.Chrome
	if chrome.Colors.Surface.A == 0 {
		chrome.Colors = uikit.ColorsForMode("mocha")
	}
	backdrop := func(gtx layout.Context) layout.Dimensions {
		bg := color.NRGBA{R: 8, G: 8, B: 16, A: 190}
		if chrome.Colors.Surface.R >= 0x80 {
			bg = color.NRGBA{R: 18, G: 20, B: 34, A: 118}
		}
		paint.FillShape(gtx.Ops, bg, clip.Rect{Max: gtx.Constraints.Max}.Op())
		return c.scrim.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: gtx.Constraints.Max}
		})
	}
	maxWidth := min(gtx.Constraints.Max.X-2*gtx.Dp(modalMarginDp), gtx.Dp(modalMaxWidthDp))
	maxHeight := min(gtx.Constraints.Max.Y-2*gtx.Dp(modalMarginDp), gtx.Dp(modalMaxHeightDp))
	if maxWidth < 360 {
		maxWidth = max(320, gtx.Constraints.Max.X-2*gtx.Dp(12))
	}
	if maxHeight < 320 {
		maxHeight = max(280, gtx.Constraints.Max.Y-2*gtx.Dp(12))
	}
	return layout.Stack{Alignment: layout.Center}.Layout(gtx,
		layout.Expanded(backdrop),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = image.Pt(maxWidth, maxHeight)
			gtx.Constraints.Max = image.Pt(maxWidth, maxHeight)
			return chrome.RoundedSurface(gtx, uikit.ShapeExtraLarge, chrome.Colors.Surface, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min = image.Pt(maxWidth, maxHeight)
				gtx.Constraints.Max = image.Pt(maxWidth, maxHeight)
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutSidebar(gtx, chrome, input) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						w := max(1, gtx.Dp(1))
						gtx.Constraints.Min = image.Pt(w, maxHeight)
						gtx.Constraints.Max = image.Pt(w, maxHeight)
						paint.FillShape(gtx.Ops, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.7), clip.Rect{Max: image.Pt(w, maxHeight)}.Op())
						return layout.Dimensions{Size: image.Pt(w, maxHeight)}
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return c.layoutMain(gtx, chrome, input)
					}),
				)
			})
		}),
	)
}

func (c *Component) layoutSidebar(gtx layout.Context, chrome uikit.Chrome, input Input) layout.Dimensions {
	width := gtx.Dp(modalSidebarWidthDp)
	height := gtx.Constraints.Max.Y
	gtx.Constraints.Min = image.Pt(width, height)
	gtx.Constraints.Max = image.Pt(width, height)
	paint.FillShape(gtx.Ops, chrome.Colors.SurfaceContainerLow, clip.Rect{Max: image.Pt(width, height)}.Op())
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 14, Bottom: 8, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if chrome.ActionIcon == nil {
							return layout.Dimensions{}
						}
						return chrome.ActionIcon(gtx, uikit.IconTerminal, 15, chrome.Colors.Primary)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "Remote connection", uikit.TextLabelMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
						})
					}),
				)
			})
		}),
	}
	if len(input.Items) > 0 {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.navList.Layout(gtx, len(input.Items), func(gtx layout.Context, index int) layout.Dimensions {
					profile := input.Items[index]
					btn := c.connectionButton(profile.ID)
					if btn.Clicked(gtx) {
						c.LoadProfile(profile)
						if input.OnSelect != nil {
							input.OnSelect(profile.ID)
						}
					}
					active := profile.ID == c.selectedID
					bg := color.NRGBA{}
					if active {
						bg = chrome.Colors.SurfaceContainerHigh
					}
					return uikit.Inset{Bottom: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.RoundedSurface(gtx, uikit.ShapeMedium, bg, func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min.X = gtx.Constraints.Max.X
								return uikit.Inset{Top: 7, Bottom: 7, Left: 9, Right: 9}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											dot := gtx.Dp(6)
											tint := uikit.WithAlpha(chrome.Colors.OnSurfaceVariant, 0.55)
											if profile.State == "connected" {
												tint = chrome.Colors.Primary
											}
											gtx.Constraints.Min = image.Pt(dot, dot)
											gtx.Constraints.Max = image.Pt(dot, dot)
											return chrome.RoundedSurface(gtx, uikit.ShapeFull, tint, func(gtx layout.Context) layout.Dimensions {
												return layout.Dimensions{Size: image.Pt(dot, dot)}
											})
										}),
										layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
											return uikit.Inset{Left: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
													layout.Rigid(func(gtx layout.Context) layout.Dimensions {
														return chrome.Label(gtx, profile.Name, uikit.TextLabelMedium, font.Medium, chrome.Colors.OnSurface, 1)
													}),
													layout.Rigid(func(gtx layout.Context) layout.Dimensions {
														return chrome.Label(gtx, targetLabel(profile), unit.Sp(10), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
													}),
												)
											})
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											if profile.State != "connected" {
												return layout.Dimensions{}
											}
											return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return chrome.RoundedSurface(gtx, uikit.ShapeFull, uikit.WithAlpha(chrome.Colors.Primary, 0.16), func(gtx layout.Context) layout.Dimensions {
													return uikit.Inset{Top: 2, Bottom: 2, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
														return chrome.Label(gtx, "Online", unit.Sp(9), font.Medium, chrome.Colors.Primary, 1)
													})
												})
											})
										}),
									)
								})
							})
						})
					})
				})
			})
		}))
	}
	children = append(children,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 4, Bottom: 4, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return actionButton(gtx, chrome, &c.newButton, "+ New connection", actionSecondary, func() {
					c.StartNew()
					if input.OnNew != nil {
						input.OnNew()
					}
				})
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(0, gtx.Constraints.Min.Y)}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 8, Bottom: 8, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, "SSH keys & known hosts", unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "~/.ssh/", unit.Sp(10), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
						})
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 8, Bottom: 8, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return actionButton(gtx, chrome, &c.backButton, "← Back to workspace", actionGhost, func() {
					if input.OnBack != nil {
						input.OnBack()
					}
				})
			})
		}),
	)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func targetLabel(profile Profile) string {
	host := profile.Host
	if host == "" {
		return "not configured"
	}
	port := profile.Port
	if port <= 0 {
		port = 22
	}
	return fmt.Sprintf("%s@%s:%d", profile.User, host, port)
}

func (c *Component) layoutMain(gtx layout.Context, chrome uikit.Chrome, input Input) layout.Dimensions {
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
	profile := findProfile(input.Items, c.selectedID)
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 20, Bottom: 14, Left: 24, Right: 18}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, "SSH Connect", unit.Sp(24), font.Medium, chrome.Colors.OnSurface, 1)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, "Connect to a remote host and open a project folder over SSH.", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 2)
								})
							}),
						)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return iconButton(gtx, chrome, &c.closeButton, uikit.IconClose, "Close SSH Connect", func() {
							if input.OnClose != nil {
								input.OnClose()
							}
						})
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return cardDivider(gtx, chrome) }),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
			return c.scroll.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return uikit.Inset{Top: 16, Bottom: 16, Left: 22, Right: 22}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					left := func(gtx layout.Context) layout.Dimensions {
						return c.layoutConnectionDetails(gtx, chrome, input, profile)
					}
					if profile == nil {
						return left(gtx)
					}
					right := func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return c.layoutStatusCard(gtx, chrome, input, *profile)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return c.layoutRemoteWorkspaceCard(gtx, chrome, input, *profile)
								})
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return c.layoutConnectionLog(gtx, chrome, *profile)
								})
							}),
						)
					}
					if gtx.Constraints.Max.X < gtx.Dp(720) {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(left),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 12}.Layout(gtx, right)
							}),
						)
					}
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx,
						layout.Flexed(135, left),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Spacer{Width: unit.Dp(14)}.Layout(gtx)
						}),
						layout.Flexed(100, right),
					)
				})
			})
		}), layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutFooter(gtx, chrome, input, profile) }),
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (c *Component) layoutConnectionDetails(gtx layout.Context, chrome uikit.Chrome, input Input, profile *Profile) layout.Dimensions {
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, chrome.Colors.SurfaceContainer, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.75), 1, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		children := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 9, Bottom: 9, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, "Connection details", uikit.TextLabelMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return cardDivider(gtx, chrome) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 10, Bottom: 8, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return fieldEditor(gtx, chrome, "Connection name", "staging-frontend", &c.nameEditor)
								}),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return fieldEditor(gtx, chrome, "Host", "staging.example.com", &c.hostEditor)
									})
								}),
							)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										gtx.Constraints.Min.X = gtx.Dp(110)
										gtx.Constraints.Max.X = gtx.Dp(110)
										return fieldEditor(gtx, chrome, "Port", "22", &c.portEditor)
									}),
									layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
										return uikit.Inset{Left: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return fieldEditor(gtx, chrome, "Username", "ubuntu", &c.userEditor)
										})
									}),
								)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return chrome.Label(gtx, "Authentication", unit.Sp(11), font.Medium, chrome.Colors.OnSurfaceVariant, 1)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return c.layoutAuthSegment(gtx, chrome)
										})
									}),
								)
							})
						}),
					)
				})
			}),
		}
		if c.draft.AuthMethod == "key" {
			children = append(children,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 0, Bottom: 6, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return c.fieldEditorWithBrowse(gtx, chrome, input, "Private key", "~/.ssh/id_ed25519", &c.keyEditor)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 0, Bottom: 6, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return fieldEditor(gtx, chrome, "Passphrase (requested on connect, never stored)", "", &c.passphraseEditor)
					})
				}),
			)
		} else if c.draft.AuthMethod == "password" {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 0, Bottom: 6, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return fieldEditor(gtx, chrome, "Password (ephemeral, never stored)", "", &c.passwordEditor)
				})
			}))
		}
		children = append(children,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 0, Bottom: 8, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return fieldEditor(gtx, chrome, "Remote workspace folder", "/srv/app/design-review", &c.workspaceEditor)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, "The remote folder becomes the session workspace for files, terminals, and tool calls.", unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 2)
							})
						}),
					)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return cardDivider(gtx, chrome) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return c.layoutSwitchRow(gtx, chrome, "Keep connection alive", "Send keepalive packets so long sessions stay attached.", "keep_alive", c.draft.KeepAlive, func(v bool) { c.draft.KeepAlive = v })
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return cardDivider(gtx, chrome) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return c.layoutSwitchRow(gtx, chrome, "Forward SSH agent", "Share local agent keys with commands run on the remote host.", "forward_agent", c.draft.ForwardAgent, func(v bool) { c.draft.ForwardAgent = v })
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return cardDivider(gtx, chrome) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 10, Bottom: 10, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return actionButton(gtx, chrome, &c.testButton, "Test connection", actionSecondary, func() {
								draft := c.currentDraft()
								id := c.selectedID
								if id == "" {
									if savedID, err := c.saveDraft(input, draft); err != nil {
										c.localError = err.Error()
										return
									} else {
										id = savedID
									}
								}
								if input.OnTest != nil {
									if err := input.OnTest(id, draft.Password, draft.Passphrase); err != nil {
										c.localError = err.Error()
									} else {
										c.localError = ""
									}
								}
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return actionButton(gtx, chrome, &c.connectButton, "Connect", actionPrimary, func() {
									draft := c.currentDraft()
									id := c.selectedID
									if id == "" {
										if savedID, err := c.saveDraft(input, draft); err != nil {
											c.localError = err.Error()
											return
										} else {
											id = savedID
										}
									}
									if input.OnConnect != nil {
										if err := input.OnConnect(id, draft.Password, draft.Passphrase); err != nil {
											c.localError = err.Error()
										} else {
											c.localError = ""
										}
									}
								})
							})
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Dimensions{Size: image.Pt(gtx.Constraints.Min.X, 0)}
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if profile == nil || profile.ID == "" || input.OnDelete == nil {
								return layout.Dimensions{}
							}
							return actionButton(gtx, chrome, &c.deleteButton, "Delete", actionDanger, func() {
								_ = input.OnDelete(profile.ID)
							})
						}),
					)
				})
			}),
		)
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func (c *Component) layoutAuthSegment(gtx layout.Context, chrome uikit.Chrome) layout.Dimensions {
	return chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.Surface, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.9), 1, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = gtx.Dp(32)
		return uikit.Inset{Top: 2, Bottom: 2, Left: 2, Right: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			options := []struct{ value, label string }{{"key", "Key"}, {"agent", "Agent"}, {"password", "Password"}}
			children := make([]layout.FlexChild, 0, len(options)*2)
			for index, option := range options {
				option := option
				btn := c.AuthButton(option.value)
				if btn.Clicked(gtx) {
					c.draft.AuthMethod = option.value
					if option.value != "key" {
						c.draft.PrivateKeyPath = ""
					}
				}
				active := c.draft.AuthMethod == option.value
				children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					bg := color.NRGBA{}
					fg := chrome.Colors.OnSurfaceVariant
					if active {
						bg = chrome.Colors.PrimaryContainer
						fg = chrome.Colors.OnPrimaryContainer
					}
					return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chrome.RoundedSurface(gtx, uikit.ShapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 5, Bottom: 5, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, option.label, unit.Sp(11), font.Medium, fg, 1)
								})
							})
						})
					})
				}))
				if index+1 < len(options) {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Spacer{Width: unit.Dp(2)}.Layout(gtx) }))
				}
			}
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, children...)
		})
	})
}

func (c *Component) fieldEditorWithBrowse(gtx layout.Context, chrome uikit.Chrome, input Input, label, hint string, editor *widget.Editor) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, label, unit.Sp(11), font.Medium, chrome.Colors.OnSurfaceVariant, 1)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					height := gtx.Dp(34)
					gtx.Constraints.Min.Y = height
					if gtx.Constraints.Max.X > 0 {
						gtx.Constraints.Min.X = gtx.Constraints.Max.X
					}
					return chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.Surface, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.9), 1, func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.Y = height
						return uikit.Inset{Top: 7, Bottom: 7, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							ed := material.Editor(chrome.Material, editor, hint)
							ed.TextSize = uikit.TextLabelMedium
							ed.Color = chrome.Colors.OnSurface
							ed.HintColor = chrome.Colors.OnSurfaceVariant
							ed.SelectionColor = chrome.Colors.PrimaryContainer
							return ed.Layout(gtx)
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if input.OnBrowseKey == nil {
						return layout.Dimensions{}
					}
					return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return actionButton(gtx, chrome, &c.browseButton, "Browse…", actionSecondary, func() {
							if path, err := input.OnBrowseKey(); err != nil {
								c.localError = err.Error()
							} else if strings.TrimSpace(path) != "" {
								editor.SetText(strings.TrimSpace(path))
								c.draft.PrivateKeyPath = strings.TrimSpace(path)
								c.localError = ""
							}
						})
					})
				}),
			)
		}),
	)
}

func fieldEditor(gtx layout.Context, chrome uikit.Chrome, label, hint string, editor *widget.Editor) layout.Dimensions {
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, label, unit.Sp(11), font.Medium, chrome.Colors.OnSurfaceVariant, 1)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			height := gtx.Dp(34)
			gtx.Constraints.Min.Y = height
			if gtx.Constraints.Max.X > 0 {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
			}
			return chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.Surface, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.9), 1, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.Y = height
				return uikit.Inset{Top: 7, Bottom: 7, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					ed := material.Editor(chrome.Material, editor, hint)
					ed.TextSize = uikit.TextLabelMedium
					ed.Color = chrome.Colors.OnSurface
					ed.HintColor = chrome.Colors.OnSurfaceVariant
					ed.SelectionColor = chrome.Colors.PrimaryContainer
					return ed.Layout(gtx)
				})
			})
		}),
	)
}

func (c *Component) layoutSwitchRow(gtx layout.Context, chrome uikit.Chrome, title, desc, key string, value bool, onChange func(bool)) layout.Dimensions {
	btn := c.SwitchButton(key)
	if btn.Clicked(gtx) && onChange != nil {
		onChange(!value)
	}
	return uikit.Inset{Top: 9, Bottom: 9, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, title, uikit.TextLabelMedium, font.Medium, chrome.Colors.OnSurface, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, desc, unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 2)
						})
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return toggleSwitch(gtx, chrome, btn, value, title)
				})
			}),
		)
	})
}

func toggleSwitch(gtx layout.Context, chrome uikit.Chrome, btn *widget.Clickable, on bool, description string) layout.Dimensions {
	width, height := gtx.Dp(34), gtx.Dp(20)
	gtx.Constraints.Min = image.Pt(width, height)
	gtx.Constraints.Max = image.Pt(width, height)
	bg := chrome.Colors.SurfaceContainerHigh
	knob := chrome.Colors.OnSurfaceVariant
	knobX := gtx.Dp(3)
	if on {
		bg = uikit.InterpolateColor(chrome.Colors.PrimaryContainer, chrome.Colors.Primary, 0.35)
		knob = chrome.Colors.Primary
		knobX = width - gtx.Dp(17)
	}
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp(description).Add(gtx.Ops)
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(width, height)
		gtx.Constraints.Max = image.Pt(width, height)
		chrome.RoundedSurface(gtx, uikit.ShapeFull, bg, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(width, height)}
		})
		dot := gtx.Dp(14)
		offset := op.Offset(image.Pt(knobX, (height-dot)/2)).Push(gtx.Ops)
		chrome.RoundedSurface(gtx, uikit.ShapeFull, knob, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(dot, dot)}
		})
		offset.Pop()
		return layout.Dimensions{Size: image.Pt(width, height)}
	})
}

func (c *Component) layoutStatusCard(gtx layout.Context, chrome uikit.Chrome, input Input, profile Profile) layout.Dimensions {
	connected := profile.State == "connected"
	bg := chrome.Colors.SurfaceContainer
	border := uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.75)
	if connected {
		bg = uikit.InterpolateColor(chrome.Colors.SurfaceContainer, chrome.Colors.Primary, 0.08)
		border = uikit.WithAlpha(chrome.Colors.Primary, 0.28)
	}
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, bg, border, 1, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		state := profile.State
		if state == "" {
			state = "disconnected"
		}
		title := strings.ToUpper(state[:1]) + state[1:]
		target := targetLabel(profile)
		remoteDir := defaultText(profile.RemoteWorkspace, "/srv/app")
		return uikit.Inset{Top: 12, Bottom: 12, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, title, uikit.TextLabelMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return layout.Dimensions{Size: image.Pt(gtx.Constraints.Min.X, 0)}
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if !connected {
								return layout.Dimensions{}
							}
							return chrome.RoundedSurface(gtx, uikit.ShapeFull, uikit.WithAlpha(chrome.Colors.Primary, 0.16), func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 2, Bottom: 2, Left: 7, Right: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, "Active", unit.Sp(10), font.Medium, chrome.Colors.Primary, 1)
								})
							})
						}),
					)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return monoLabel(gtx, chrome, target, unit.Sp(11), chrome.Colors.OnSurfaceVariant, 1)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return monoLabel(gtx, chrome, remoteDir, unit.Sp(11), chrome.Colors.OnSurfaceVariant, 1)
								})
							}),
						)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return statusCell(gtx, chrome, "Latency", latencyLabel(profile.LatencyMs), false)
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return statusCell(gtx, chrome, "Auth", defaultText(profile.AuthMethodLabel, defaultText(profile.AuthMethod, "—")), false)
								})
							}),
						)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return statusCell(gtx, chrome, "Host key", defaultText(profile.HostKey, "—"), true)
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return statusCell(gtx, chrome, "Connected", uptimeLabel(profile.ConnectedAt), false)
								})
							}),
						)
					})
				}),
				func() layout.FlexChild {
					if strings.TrimSpace(profile.Error) == "" {
						return layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} })
					}
					return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, profile.Error, unit.Sp(11), font.Normal, chrome.Colors.OnErrorContainer, 2)
						})
					})
				}(),
			)
		})
	})
}

func statusCell(gtx layout.Context, chrome uikit.Chrome, label, value string, mono bool) layout.Dimensions {
	return chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.SurfaceContainer, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.75), 1, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return uikit.Inset{Top: 7, Bottom: 7, Left: 9, Right: 9}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, label, unit.Sp(10), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						if mono {
							return monoLabel(gtx, chrome, value, unit.Sp(10), chrome.Colors.OnSurface, 1)
						}
						return chrome.Label(gtx, value, unit.Sp(11), font.Medium, chrome.Colors.OnSurface, 1)
					})
				}),
			)
		})
	})
}

func latencyLabel(ms int64) string {
	if ms <= 0 {
		return "—"
	}
	return fmt.Sprintf("%d ms", ms)
}

func uptimeLabel(connectedAt time.Time) string {
	if connectedAt.IsZero() {
		return "—"
	}
	duration := time.Since(connectedAt)
	if duration < 0 {
		duration = 0
	}
	total := int64(duration / time.Second)
	return fmt.Sprintf("%02d:%02d:%02d", total/3600, (total%3600)/60, total%60)
}

func (c *Component) layoutRemoteWorkspaceCard(gtx layout.Context, chrome uikit.Chrome, input Input, profile Profile) layout.Dimensions {
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, chrome.Colors.SurfaceContainer, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.75), 1, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return uikit.Inset{Top: 12, Bottom: 12, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, "Remote workspace", uikit.TextLabelMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.Surface, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.75), 1, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return uikit.Inset{Top: 9, Bottom: 9, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return monoLabel(gtx, chrome, defaultText(profile.RemoteWorkspace, "/srv/app"), unit.Sp(11), chrome.Colors.OnSurface, 2)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return uikit.Inset{Top: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return chrome.Label(gtx, "Remote host · "+targetLabel(profile), unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
										})
									}),
								)
							})
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return actionButton(gtx, chrome, &c.disconnectButton, "Disconnect", actionSecondary, func() {
									if input.OnDisconnect != nil {
										if err := input.OnDisconnect(profile.ID); err != nil {
											c.localError = err.Error()
										} else {
											c.localError = ""
										}
									}
								})
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return actionButton(gtx, chrome, &c.openButton, "Open remote session", actionPrimary, func() {
										if input.OnOpenSession != nil {
											if err := input.OnOpenSession(profile.ID); err != nil {
												c.localError = err.Error()
											} else {
												c.localError = ""
											}
										}
									})
								})
							}),
						)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 9}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, "Terminal and tool processes run on the remote host. File tools stay confined to the remote workspace folder.", unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 2)
					})
				}),
			)
		})
	})
}

func (c *Component) layoutConnectionLog(gtx layout.Context, chrome uikit.Chrome, profile Profile) layout.Dimensions {
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, chrome.Colors.SurfaceContainer, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.75), 1, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		rows := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 10, Bottom: 8, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, "Connection log", uikit.TextLabelMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.SurfaceContainerLowest, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.75), 1, func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					logs := profile.Logs
					if len(logs) > 8 {
						logs = logs[len(logs)-8:]
					}
					line := func(gtx layout.Context, text string, success bool) layout.Dimensions {
						prefix := "$ "
						tint := chrome.Colors.OnSurfaceVariant
						if success {
							prefix = "✓ "
							tint = chrome.Colors.Primary
						}
						return uikit.Inset{Top: 2, Bottom: 2, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return monoLabel(gtx, chrome, prefix+text, unit.Sp(10), tint, 1)
						})
					}
					children := []layout.FlexChild{
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							port := profile.Port
							if port <= 0 {
								port = 22
							}
							return line(gtx, fmt.Sprintf("ssh %s@%s -p %d", defaultText(profile.User, "user"), defaultText(profile.Host, "host"), port), false)
						}),
					}
					if len(logs) == 0 {
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return line(gtx, "Not connected · port forwards: none", false)
						}))
					} else {
						for _, entry := range logs {
							entry := entry
							success := strings.HasPrefix(entry.Text, "Connected") || strings.HasPrefix(entry.Text, "Host key") || strings.HasPrefix(entry.Text, "Authenticated")
							children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return line(gtx, entry.Text, success)
							}))
						}
					}
					return uikit.Inset{Top: 7, Bottom: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Spacer{Height: unit.Dp(10)}.Layout(gtx)
			}),
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
	})
}

func (c *Component) layoutFooter(gtx layout.Context, chrome uikit.Chrome, input Input, profile *Profile) layout.Dimensions {
	errorText := strings.TrimSpace(c.localError)
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return cardDivider(gtx, chrome) }),
	}
	if errorText != "" {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 6, Left: 22, Right: 22}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, errorText, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnErrorContainer, 2)
			})
		}))
	}
	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 9, Bottom: 9, Left: 22, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, "SSH connections are stored per user and can be reused by projects on this machine.", unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return actionButton(gtx, chrome, &c.cancelButton, "Cancel", actionGhost, func() {
						c.localError = ""
						c.dirty = false
						c.draft = c.loadedDraft
						c.setEditors(c.loadedDraft)
						if input.OnClose != nil {
							input.OnClose()
						}
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return actionButton(gtx, chrome, &c.saveButton, "Save connection", actionSecondary, func() {
							draft := c.currentDraft()
							if _, err := c.saveDraft(input, draft); err != nil {
								c.localError = err.Error()
							} else {
								c.localError = ""
							}
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return actionButton(gtx, chrome, &c.footerConnectButton, "Connect & Open", actionPrimary, func() {
							draft := c.currentDraft()
							if _, err := c.saveDraft(input, draft); err != nil {
								c.localError = err.Error()
								return
							}
							id := c.selectedID
							if id == "" && profile != nil {
								id = profile.ID
							}
							if id == "" {
								return
							}
							if input.OnConnect != nil && !(profile != nil && profile.State == "connected") {
								if err := input.OnConnect(id, draft.Password, draft.Passphrase); err != nil {
									c.localError = err.Error()
									return
								}
							}
							if input.OnOpenSession != nil {
								if err := input.OnOpenSession(id); err != nil {
									c.localError = err.Error()
								} else {
									c.localError = ""
								}
							}
						})
					})
				}),
			)
		})
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (c *Component) saveDraft(input Input, draft ProfileDraft) (string, error) {
	if input.OnSave == nil {
		return draft.ID, nil
	}
	// Connection profiles persist without credential material; ephemeral
	// passwords/passphrases stay in the draft for this connect/test action.
	persisted := draft
	persisted.Password = ""
	persisted.Passphrase = ""
	savedID, err := input.OnSave(persisted)
	if err != nil {
		return "", err
	}
	if savedID != "" {
		c.selectedID = savedID
		c.draft.ID = savedID
		c.loadedDraft = c.currentDraft()
		c.loadedFingerprint = ""
		c.loaded = true
		c.dirty = false
	}
	return savedID, nil
}

func cardDivider(gtx layout.Context, chrome uikit.Chrome) layout.Dimensions {
	h := max(1, gtx.Dp(1))
	w := gtx.Constraints.Max.X
	if w <= 0 {
		w = gtx.Constraints.Min.X
	}
	gtx.Constraints.Min = image.Pt(w, h)
	gtx.Constraints.Max = image.Pt(w, h)
	paint.FillShape(gtx.Ops, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.6), clip.Rect{Max: image.Pt(w, h)}.Op())
	return layout.Dimensions{Size: image.Pt(w, h)}
}

type actionVariant uint8

const (
	actionSecondary actionVariant = iota
	actionPrimary
	actionGhost
	actionDanger
)

func actionButton(gtx layout.Context, chrome uikit.Chrome, btn *widget.Clickable, label string, variant actionVariant, action func()) layout.Dimensions {
	if btn.Clicked(gtx) && action != nil {
		action()
		gtx.Execute(op.InvalidateCmd{})
	}
	h := gtx.Dp(30)
	gtx.Constraints.Min.Y = h
	bg := chrome.Colors.SurfaceContainerHigh
	fg := chrome.Colors.OnSurface
	border := uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.9)
	switch variant {
	case actionPrimary:
		bg = chrome.Colors.Primary
		fg = chrome.Colors.OnPrimary
		border = color.NRGBA{}
	case actionGhost:
		bg = color.NRGBA{}
		fg = chrome.Colors.OnSurfaceVariant
		border = color.NRGBA{}
	case actionDanger:
		bg = chrome.Colors.ErrorContainer
		fg = chrome.Colors.OnErrorContainer
		border = color.NRGBA{}
	}
	if variant != actionPrimary && btn.Hovered() {
		bg = chrome.Colors.SurfaceContainerHighest
		fg = chrome.Colors.OnSurface
	}
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp(label).Add(gtx.Ops)
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = h
		borderWidth := 1
		if border.A == 0 {
			borderWidth = 0
		}
		return chrome.BorderSurface(gtx, uikit.ShapeMedium, bg, border, borderWidth, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = h
			return uikit.Inset{Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, label, unit.Sp(11), font.SemiBold, fg, 1)
				})
			})
		})
	})
}

func iconButton(gtx layout.Context, chrome uikit.Chrome, btn *widget.Clickable, icon uikit.Icon, description string, action func()) layout.Dimensions {
	if btn.Clicked(gtx) && action != nil {
		action()
	}
	size := gtx.Dp(28)
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = image.Pt(size, size)
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp(description).Add(gtx.Ops)
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(size, size)
		gtx.Constraints.Max = image.Pt(size, size)
		return chrome.RoundedSurface(gtx, uikit.ShapeMedium, color.NRGBA{}, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if chrome.ActionIcon == nil {
					return layout.Dimensions{}
				}
				return chrome.ActionIcon(gtx, icon, 15, chrome.Colors.OnSurfaceVariant)
			})
		})
	})
}

func monoLabel(gtx layout.Context, chrome uikit.Chrome, value string, size unit.Sp, tint color.NRGBA, maxLines int) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	paint.ColorOp{Color: tint}.Add(gtx.Ops)
	face := font.Font{Weight: font.Normal}
	if chrome.MonoFont != nil {
		face = chrome.MonoFont(font.Normal)
	}
	shaper := material.NewTheme().Shaper
	if chrome.Material != nil && chrome.Material.Shaper != nil {
		shaper = chrome.Material.Shaper
	}
	return widget.Label{MaxLines: maxLines}.Layout(gtx, shaper, face, size, value, macro.Stop())
}

func defaultText(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
