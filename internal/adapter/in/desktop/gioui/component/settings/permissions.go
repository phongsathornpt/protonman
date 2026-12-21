//go:build desktop || desktop_gio

package settings

import (
	"fmt"
	"image"
	"image/color"
	"path/filepath"
	"strings"
	"unicode"

	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

type PermissionRuleItem struct {
	Action      string
	Tool        string
	Pattern     string
	PatternMode string
}

type PermissionApprovalInput struct {
	SessionGrants          bool
	InteractiveReview      bool
	OutsideWorkspaceWrites bool
}

type PermissionsDraft struct {
	Mode           string
	DefaultAction  string
	Rules          []PermissionRuleItem
	ProtectedPaths []string
	Approval       PermissionApprovalInput
}

type permissionSaveResult struct {
	seq   uint64
	draft PermissionsDraft
	err   error
}

type PermissionsInput struct {
	Chrome              Chrome
	Draft               PermissionsDraft
	Error               string
	Saving              bool
	Loading             bool
	Unsupported         bool
	RemoteSessionActive bool
	OnSave              func(PermissionsDraft, func(error))
	OnOpenRemote        func()
}

type PermissionWidgets struct {
	ModeButtons            map[string]*widget.Clickable
	RuleRemoveButtons      map[string]*widget.Clickable
	NewActionButtons       map[string]*widget.Clickable
	ProtectedRemoveButtons map[string]*widget.Clickable
	SwitchButtons          map[string]*widget.Clickable
	NewToolEditor          widget.Editor
	NewPatternEditor       widget.Editor
	ProtectedEditor        widget.Editor
	AddRuleButton          widget.Clickable
	AddProtectedButton     widget.Clickable
	ProtectedAddButton     widget.Clickable
	ProtectedCancelButton  widget.Clickable
	SaveButton             widget.Clickable
	CancelButton           widget.Clickable
	openRemoteButton       widget.Clickable
	List                   layout.List
	NewTool                string
	NewAction              string
	ShowAddProtected       bool
	loaded                 bool
	loadedFingerprint      string
	inputFingerprint       string
	loadedDraft            PermissionsDraft
	draft                  PermissionsDraft
	dirty                  bool
	localError             string
	lastInputError         string
	dismissedError         string
	saveStatus             string
	saveSeq                uint64
	savePending            bool
	saveResult             chan permissionSaveResult
}

func newPermissionWidgets() PermissionWidgets {
	return PermissionWidgets{
		ModeButtons:            make(map[string]*widget.Clickable),
		RuleRemoveButtons:      make(map[string]*widget.Clickable),
		NewActionButtons:       make(map[string]*widget.Clickable),
		ProtectedRemoveButtons: make(map[string]*widget.Clickable),
		SwitchButtons:          make(map[string]*widget.Clickable),
		NewToolEditor:          widget.Editor{SingleLine: true, MaxLen: 64},
		NewPatternEditor:       widget.Editor{SingleLine: true, MaxLen: 2048},
		ProtectedEditor:        widget.Editor{SingleLine: true, MaxLen: 2048},
		List:                   layout.List{Axis: layout.Vertical},
		NewTool:                "bash",
		NewAction:              "allow",
	}
}

func (w *PermissionWidgets) modeButton(mode string) *widget.Clickable {
	if w.ModeButtons == nil {
		w.ModeButtons = make(map[string]*widget.Clickable)
	}
	btn := w.ModeButtons[mode]
	if btn == nil {
		btn = new(widget.Clickable)
		w.ModeButtons[mode] = btn
	}
	return btn
}

func (w *PermissionWidgets) ruleRemoveButton(key string) *widget.Clickable {
	if w.RuleRemoveButtons == nil {
		w.RuleRemoveButtons = make(map[string]*widget.Clickable)
	}
	btn := w.RuleRemoveButtons[key]
	if btn == nil {
		btn = new(widget.Clickable)
		w.RuleRemoveButtons[key] = btn
	}
	return btn
}

func (w *PermissionWidgets) newActionButton(action string) *widget.Clickable {
	if w.NewActionButtons == nil {
		w.NewActionButtons = make(map[string]*widget.Clickable)
	}
	btn := w.NewActionButtons[action]
	if btn == nil {
		btn = new(widget.Clickable)
		w.NewActionButtons[action] = btn
	}
	return btn
}

func (w *PermissionWidgets) protectedRemoveButton(path string) *widget.Clickable {
	if w.ProtectedRemoveButtons == nil {
		w.ProtectedRemoveButtons = make(map[string]*widget.Clickable)
	}
	btn := w.ProtectedRemoveButtons[path]
	if btn == nil {
		btn = new(widget.Clickable)
		w.ProtectedRemoveButtons[path] = btn
	}
	return btn
}

func (w *PermissionWidgets) switchButton(key string) *widget.Clickable {
	if w.SwitchButtons == nil {
		w.SwitchButtons = make(map[string]*widget.Clickable)
	}
	btn := w.SwitchButtons[key]
	if btn == nil {
		btn = new(widget.Clickable)
		w.SwitchButtons[key] = btn
	}
	return btn
}

func clonePermissionsDraft(draft PermissionsDraft) PermissionsDraft {
	draft.Rules = append([]PermissionRuleItem(nil), draft.Rules...)
	draft.ProtectedPaths = append([]string(nil), draft.ProtectedPaths...)
	return draft
}

func permissionsFingerprint(draft PermissionsDraft) string {
	var b strings.Builder
	b.WriteString(draft.Mode)
	b.WriteByte('\x00')
	b.WriteString(draft.DefaultAction)
	for _, rule := range draft.Rules {
		b.WriteByte('\x1e')
		b.WriteString(rule.Action)
		b.WriteByte('\x1f')
		b.WriteString(rule.Tool)
		b.WriteByte('\x1f')
		b.WriteString(rule.Pattern)
		b.WriteByte('\x1f')
		b.WriteString(rule.PatternMode)
	}
	for _, path := range draft.ProtectedPaths {
		b.WriteByte('\x1d')
		b.WriteString(path)
	}
	if draft.Approval.SessionGrants {
		b.WriteString("\x1fG")
	}
	if draft.Approval.InteractiveReview {
		b.WriteString("\x1fI")
	}
	if draft.Approval.OutsideWorkspaceWrites {
		b.WriteString("\x1fO")
	}
	return b.String()
}

// PermissionWidgets returns the permission-page widget state for tests and
// host focus management.
func (c *Component) PermissionWidgets() *PermissionWidgets { return &c.permissions }

func (c *Component) permissionsDirty() bool { return c != nil && c.permissions.dirty }

func (w *PermissionWidgets) hasPendingInput() bool {
	if strings.TrimSpace(w.NewPatternEditor.Text()) != "" {
		return true
	}
	return w.ShowAddProtected && strings.TrimSpace(w.ProtectedEditor.Text()) != ""
}

func (w *PermissionWidgets) markDirty() {
	w.dirty = true
	w.localError = ""
	w.saveStatus = ""
	w.dismissedError = w.lastInputError
}

func (c *Component) discardPermissionsDraft() {
	p := &c.permissions
	if !p.loaded {
		p.dirty = false
		p.localError = ""
		p.saveStatus = ""
		p.dismissedError = p.lastInputError
		return
	}
	p.draft = clonePermissionsDraft(p.loadedDraft)
	p.dirty = false
	p.localError = ""
	p.saveStatus = ""
	p.dismissedError = p.lastInputError
	p.ShowAddProtected = false
	p.ProtectedEditor.SetText("")
	p.NewPatternEditor.SetText("")
	p.NewToolEditor.SetText("bash")
	p.NewTool = "bash"
	p.NewAction = "allow"
}

func (c *Component) submitPermissionSave(input PermissionsInput) {
	p := &c.permissions
	if input.OnSave == nil || p.savePending || input.Saving || input.Unsupported {
		return
	}
	if p.hasPendingInput() {
		p.localError = "Add or clear the pending rule or protected path before saving."
		p.saveStatus = ""
		return
	}
	draft := clonePermissionsDraft(p.draft)
	p.saveSeq++
	seq := p.saveSeq
	result := make(chan permissionSaveResult, 1)
	p.saveResult = result
	p.savePending = true
	p.saveStatus = ""
	p.localError = ""
	p.dismissedError = p.lastInputError
	input.OnSave(draft, func(err error) {
		select {
		case result <- permissionSaveResult{seq: seq, draft: draft, err: err}:
		default:
		}
	})
}

func (c *Component) drainPermissionSaveResult() {
	p := &c.permissions
	if !p.savePending || p.saveResult == nil {
		return
	}
	select {
	case res := <-p.saveResult:
		if res.seq != p.saveSeq {
			return
		}
		p.savePending = false
		p.saveResult = nil
		if res.err != nil {
			p.saveStatus = ""
			p.localError = res.err.Error()
			return
		}
		p.saveStatus = "Saved"
		p.localError = ""
		p.dirty = false
		p.loadedDraft = clonePermissionsDraft(res.draft)
		p.loadedFingerprint = permissionsFingerprint(res.draft)
		p.dismissedError = p.lastInputError
	default:
	}
}

// LayoutPermissions renders the dedicated permission settings page. It owns a
// local draft and calls input.OnSave asynchronously when the user saves.
func (c *Component) LayoutPermissions(gtx layout.Context, input PermissionsInput) layout.Dimensions {
	if c == nil {
		return layout.Dimensions{}
	}
	gtx = fillSettingsConstraints(gtx)
	p := &c.permissions
	p.lastInputError = strings.TrimSpace(input.Error)
	if p.dismissedError != "" && p.lastInputError != p.dismissedError {
		p.dismissedError = ""
	}
	c.drainPermissionSaveResult()
	fingerprint := permissionsFingerprint(input.Draft)
	if !p.loaded || (p.inputFingerprint != fingerprint && !p.dirty && !p.savePending) {
		p.draft = clonePermissionsDraft(input.Draft)
		p.loadedDraft = clonePermissionsDraft(input.Draft)
		p.loadedFingerprint = fingerprint
		p.inputFingerprint = fingerprint
		p.loaded = true
		p.dirty = false
		p.localError = ""
	}
	chrome := input.Chrome
	if p.NewAction == "" {
		p.NewAction = "allow"
	}
	if p.NewTool == "" {
		p.NewTool = "bash"
	}
	body := layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		gtx = fillSettingsConstraints(gtx)
		return p.List.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
			if gtx.Constraints.Max.X > 0 {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
			}
			return uikit.Inset{Top: 16, Bottom: 18, Left: 20, Right: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				sections := make([]layout.FlexChild, 0, 5)
				if input.Unsupported || input.RemoteSessionActive {
					sections = append(sections, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layoutPermissionScopeBanner(gtx, chrome, input.Unsupported, input.RemoteSessionActive, &p.openRemoteButton, input.OnOpenRemote)
						})
					}))
				}
				sections = append(sections,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutPermissionModes(gtx, chrome) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layoutPermissionPrecedence(gtx, chrome)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return c.layoutPermissionRules(gtx, chrome)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return c.layoutPermissionSplitRow(gtx, chrome)
						})
					}),
				)
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, sections...)
			})
		})
	})
	footer := layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return c.layoutPermissionsFooter(gtx, chrome, input)
	})
	if c.guardActive {
		guard := layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutGuardBar(gtx, chrome)
		})
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, body, guard, footer)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, body, footer)
}

func (c *Component) layoutPermissionModes(gtx layout.Context, chrome Chrome) layout.Dimensions {
	p := &c.permissions
	modes := []struct {
		mode, title, desc, example string
	}{
		{"ask", "Ask", "Prompt before mutating or sensitive actions. Read-only calls follow workspace rules.", "Default · safest"},
		{"plan", "Plan", "Read-only exploration with a temporary call guard. Edits and shell commands stay blocked.", "Inspect and propose only"},
		{"always-approve", "Always Approve", "Run allowed actions automatically. Explicit deny rules still stop a call.", "Autonomous runs"},
	}
	columns := 3
	if gtx.Constraints.Max.X < gtx.Dp(620) {
		columns = 1
	}
	rows := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutSettingsSectionLabel(gtx, chrome, "DEFAULT MODE")
		}),
	}
	for start := 0; start < len(modes); start += columns {
		start := start
		end := min(start+columns, len(modes))
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			cols := make([]layout.FlexChild, 0, columns*2)
			for index := start; index < end; index++ {
				mode := modes[index]
				cols = append(cols, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					btn := p.modeButton(mode.mode)
					if btn.Clicked(gtx) {
						p.draft.Mode = mode.mode
						p.markDirty()
					}
					selected := strings.EqualFold(p.draft.Mode, mode.mode) || mode.mode == "plan" && strings.EqualFold(p.draft.Mode, "deny")
					background := chrome.Colors.SurfaceContainer
					border := uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.75)
					if selected {
						background = uikit.InterpolateColor(chrome.Colors.SurfaceContainer, chrome.Colors.PrimaryContainer, 0.22)
						border = uikit.WithAlpha(chrome.Colors.Primary, 0.7)
					} else if btn.Hovered() {
						background = chrome.Colors.SurfaceContainerHigh
					}
					semantic.Button.Add(gtx.Ops)
					semantic.SelectedOp(selected).Add(gtx.Ops)
					semantic.DescriptionOp("Permission mode " + mode.title).Add(gtx.Ops)
					return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						if gtx.Constraints.Max.X > 0 {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
						}
						return chrome.BorderSurface(gtx, uikit.ShapeLarge, background, border, 1, func(gtx layout.Context) layout.Dimensions {
							if gtx.Constraints.Max.X > 0 {
								gtx.Constraints.Min.X = gtx.Constraints.Max.X
							}
							return uikit.Inset{Top: 10, Bottom: 10, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												return permissionRadio(gtx, chrome, selected)
											}),
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												return uikit.Inset{Left: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
													return chrome.Label(gtx, mode.title, uikit.TextLabelMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
												})
											}),
										)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return chrome.Label(gtx, mode.desc, unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 3)
										})
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return monoPermissionLabel(gtx, chrome, mode.example, unit.Sp(10), chrome.Colors.OnSurfaceVariant, 1)
										})
									}),
								)
							})
						})
					})
				}))
				if index+1 < end {
					cols = append(cols, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Spacer{Width: unit.Dp(10)}.Layout(gtx)
					}))
				}
			}
			for index := end; index < start+columns; index++ {
				cols = append(cols, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Spacer{Width: unit.Dp(10)}.Layout(gtx) }),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} }))
			}
			return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx, cols...)
			})
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}

func permissionRadio(gtx layout.Context, chrome Chrome, selected bool) layout.Dimensions {
	size := gtx.Dp(14)
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = image.Pt(size, size)
	outer := chrome.Colors.OutlineVariant
	if selected {
		outer = chrome.Colors.Primary
	}
	dims := chrome.RoundedSurface(gtx, uikit.ShapeFull, chrome.Colors.Surface, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(size, size)
		gtx.Constraints.Max = image.Pt(size, size)
		return layout.Dimensions{Size: image.Pt(size, size)}
	})
	widget.Border{Color: outer, CornerRadius: unit.Dp(size / 2), Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: dims.Size}
	})
	if selected {
		dot := max(6, gtx.Dp(7))
		return layout.Stack{Alignment: layout.Center}.Layout(gtx,
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(size, size)}
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min = image.Pt(dot, dot)
				gtx.Constraints.Max = image.Pt(dot, dot)
				paint.FillShape(gtx.Ops, chrome.Colors.Primary, clip.Ellipse{Max: image.Pt(dot, dot)}.Op(gtx.Ops))
				return layout.Dimensions{Size: image.Pt(dot, dot)}
			}),
		)
	}
	return dims
}

func layoutPermissionScopeBanner(gtx layout.Context, chrome Chrome, unsupported, remoteSession bool, openRemoteBtn *widget.Clickable, onOpenRemote func()) layout.Dimensions {
	msg := "Editing local runtime permissions. Active remote SSH sessions use their own host policy."
	border := uikit.WithAlpha(chrome.Colors.Primary, 0.45)
	bg := uikit.WithAlpha(chrome.Colors.PrimaryContainer, 0.45)
	fg := chrome.Colors.OnSurface
	icon := uikit.IconInfo
	iconColor := chrome.Colors.Primary
	if unsupported {
		msg = "Connected runtime does not support editing permission settings."
		border = uikit.WithAlpha(chrome.Colors.WarningContainer, 0.9)
		bg = uikit.WithAlpha(chrome.Colors.WarningContainer, 0.45)
		fg = chrome.Colors.OnWarningContainer
		icon = uikit.IconWarning
		iconColor = chrome.Colors.OnWarningContainer
	}
	showOpenRemote := !unsupported && remoteSession && openRemoteBtn != nil && onOpenRemote != nil
	return chrome.BorderSurface(gtx, uikit.ShapeMedium, bg, border, 1, func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		return uikit.Inset{Top: 8, Bottom: 8, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if gtx.Constraints.Max.X > 0 {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
			}
			children := []layout.FlexChild{
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if chrome.ActionIcon == nil {
						return layout.Dimensions{}
					}
					return chrome.ActionIcon(gtx, icon, 13, iconColor)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, msg, uikit.TextLabelSmall, font.Medium, fg, 2)
					})
				}),
			}
			if showOpenRemote {
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layoutSettingsActionButton(gtx, chrome, openRemoteBtn, "Open Remote", true, 26, settingsActionSecondary, onOpenRemote)
					})
				}))
			}
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
		})
	})
}

func layoutPermissionPrecedence(gtx layout.Context, chrome Chrome) layout.Dimensions {
	return chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.SurfaceContainer, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.75), 1, func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		return uikit.Inset{Top: 8, Bottom: 8, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if gtx.Constraints.Max.X > 0 {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
			}
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, "Rule precedence", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return permissionEffectBadge(gtx, chrome, "Deny", "deny")
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, "›", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return permissionEffectBadge(gtx, chrome, "Ask", "ask")
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, "›", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return permissionEffectBadge(gtx, chrome, "Allow", "allow")
					})
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{Size: image.Pt(gtx.Constraints.Min.X, 0)}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, "Most specific match wins within the same effect.", unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
				}),
			)
		})
	})
}

func (c *Component) layoutPermissionRules(gtx layout.Context, chrome Chrome) layout.Dimensions {
	p := &c.permissions
	liveKeys := make(map[string]struct{}, len(p.draft.Rules))
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, chrome.Colors.SurfaceContainer, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.75), 1, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		children := make([]layout.FlexChild, 0, len(p.draft.Rules)+4)
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 11, Bottom: 11, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, "Permission rules", uikit.TextLabelMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						label := fmt.Sprintf("%d rule%s", len(p.draft.Rules), pluralS(len(p.draft.Rules)))
						return permissionNeutralBadge(gtx, chrome, label)
					}),
				)
			})
		}))
		if len(p.draft.Rules) == 0 {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layoutSettingsCardDivider(gtx, chrome)
			}))
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 12, Bottom: 12, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, "No permission rules yet.", uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 1)
				})
			}))
		}
		for index := range p.draft.Rules {
			index := index
			rule := p.draft.Rules[index]
			key := fmt.Sprintf("%d:%s:%s:%s:%s", index, rule.Action, rule.Tool, rule.Pattern, rule.PatternMode)
			liveKeys[key] = struct{}{}
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutSettingsCardDivider(gtx, chrome) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 8, Bottom: 8, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return permissionEffectBadge(gtx, chrome, titleAction(rule.Action), rule.Action)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										gtx.Constraints.Min.X = gtx.Dp(84)
										gtx.Constraints.Max.X = gtx.Dp(84)
										return monoPermissionLabel(gtx, chrome, rule.Tool, uikit.TextLabelSmall, chrome.Colors.OnSurface, 1)
									})
								}),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										pattern := strings.TrimSpace(rule.Pattern)
										if pattern == "" {
											pattern = "*"
										}
										return monoPermissionLabel(gtx, chrome, pattern, uikit.TextLabelSmall, chrome.Colors.OnSurface, 1)
									})
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									scopeLabel := "all scopes"
									if strings.EqualFold(strings.TrimSpace(rule.PatternMode), "domain") {
										scopeLabel = "domain"
									}
									return chrome.Label(gtx, scopeLabel, unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									btn := p.ruleRemoveButton(key)
									if btn.Clicked(gtx) {
										p.draft.Rules = append(p.draft.Rules[:index], p.draft.Rules[index+1:]...)
										p.markDirty()
									}
									return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return layoutSettingsIconButton(gtx, chrome, btn, uikit.IconTrash, unit.Dp(24), "Remove permission rule", true)
									})
								}),
							)
						})
					}),
				)
			}))
		}
		for key := range p.RuleRemoveButtons {
			if _, ok := liveKeys[key]; !ok {
				delete(p.RuleRemoveButtons, key)
			}
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutSettingsCardDivider(gtx, chrome) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutAddRuleRow(gtx, chrome) }),
			)
		}))
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func (c *Component) layoutAddRuleRow(gtx layout.Context, chrome Chrome) layout.Dimensions {
	p := &c.permissions
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	return uikit.Inset{Top: 10, Bottom: 10, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X < gtx.Dp(560) {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layoutSettingsEditor(gtx, chrome, "Tool", "bash", &p.NewToolEditor, true, 32, "")
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layoutSettingsEditor(gtx, chrome, "Pattern", "command pattern, e.g. docker compose *", &p.NewPatternEditor, true, 32, "")
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return c.layoutNewRuleEffectAndButton(gtx, chrome)
					})
				}),
			)
		}
		toolWidth := gtx.Dp(112)
		effectWidth := gtx.Dp(160)
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = toolWidth
				gtx.Constraints.Max.X = toolWidth
				return layoutSettingsEditor(gtx, chrome, "Tool", "bash", &p.NewToolEditor, true, 32, "")
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layoutSettingsEditor(gtx, chrome, "Pattern", "command pattern, e.g. docker compose *", &p.NewPatternEditor, true, 32, "")
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = effectWidth
				gtx.Constraints.Max.X = effectWidth
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "Effect", uikit.TextLabelSmall, font.Medium, chrome.Colors.OnSurfaceVariant, 1)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return c.layoutNewActionSegment(gtx, chrome)
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 8, Top: 19}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layoutSettingsActionButton(gtx, chrome, &p.AddRuleButton, "Add rule", true, 32, settingsActionSecondary, func() {
						c.addPermissionRule()
					})
				})
			}),
		)
	})
}

func (c *Component) layoutNewRuleEffectAndButton(gtx layout.Context, chrome Chrome) layout.Dimensions {
	p := &c.permissions
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.End}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, "Effect", uikit.TextLabelSmall, font.Medium, chrome.Colors.OnSurfaceVariant, 1)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutNewActionSegment(gtx, chrome) }),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layoutSettingsActionButton(gtx, chrome, &p.AddRuleButton, "Add rule", true, 32, settingsActionSecondary, func() {
					c.addPermissionRule()
				})
			})
		}),
	)
}

func (c *Component) layoutNewActionSegment(gtx layout.Context, chrome Chrome) layout.Dimensions {
	p := &c.permissions
	actions := []struct{ value, label string }{{"allow", "Allow"}, {"ask", "Ask"}, {"deny", "Deny"}}
	return chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.Surface, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.9), 1, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = gtx.Dp(32)
		return uikit.Inset{Top: 2, Bottom: 2, Left: 2, Right: 2}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			children := make([]layout.FlexChild, 0, len(actions)*2)
			for index, action := range actions {
				action := action
				btn := p.newActionButton(action.value)
				if btn.Clicked(gtx) {
					p.NewAction = action.value
				}
				active := strings.EqualFold(p.NewAction, action.value)
				children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					bg := color.NRGBA{}
					fg := chrome.Colors.OnSurfaceVariant
					if active {
						bg = permissionActionBg(chrome, action.value)
						fg = permissionActionFg(chrome, action.value)
					}
					return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chrome.RoundedSurface(gtx, uikit.ShapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 5, Bottom: 5, Left: 4, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, action.label, unit.Sp(10), font.SemiBold, fg, 1)
								})
							})
						})
					})
				}))
				if index+1 < len(actions) {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Spacer{Width: unit.Dp(2)}.Layout(gtx)
					}))
				}
			}
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, children...)
		})
	})
}

func (c *Component) addPermissionRule() {
	p := &c.permissions
	tool := strings.ToLower(strings.TrimSpace(p.NewToolEditor.Text()))
	if tool == "" {
		tool = "any"
	}
	if !validPermissionTool(tool) {
		p.localError = "Unknown permission tool " + tool
		return
	}
	action := strings.ToLower(strings.TrimSpace(p.NewAction))
	if action == "" {
		action = "allow"
	}
	pattern := strings.TrimSpace(p.NewPatternEditor.Text())
	if pattern == "" {
		pattern = "*"
	}
	patternMode := ""
	if tool == "web" && !strings.ContainsAny(pattern, "*?[") && pattern != "*" {
		patternMode = "domain"
	}
	p.draft.Rules = append(p.draft.Rules, PermissionRuleItem{
		Action: action, Tool: tool, Pattern: pattern, PatternMode: patternMode,
	})
	p.NewPatternEditor.SetText("")
	p.NewToolEditor.SetText("bash")
	p.NewTool = "bash"
	p.NewAction = "allow"
	p.markDirty()
}

func validPermissionTool(tool string) bool {
	switch tool {
	case "any", "read", "edit", "bash", "grep", "git", "mcp", "web", "task", "agent", "compute", "question":
		return true
	default:
		return false
	}
}

func (c *Component) layoutPermissionSplitRow(gtx layout.Context, chrome Chrome) layout.Dimensions {
	if gtx.Constraints.Max.X < gtx.Dp(680) {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutWorkspaceBoundariesCard(gtx, chrome) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return c.layoutApprovalBehaviorCard(gtx, chrome)
				})
			}),
		)
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return c.layoutWorkspaceBoundariesCard(gtx, chrome) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Spacer{Width: unit.Dp(12)}.Layout(gtx) }),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return c.layoutApprovalBehaviorCard(gtx, chrome) }),
	)
}

func (c *Component) layoutWorkspaceBoundariesCard(gtx layout.Context, chrome Chrome) layout.Dimensions {
	p := &c.permissions
	return permissionCard(gtx, chrome, func(children *[]layout.FlexChild) {
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return permissionCardHeader(gtx, chrome, "Workspace boundaries", func(gtx layout.Context) layout.Dimensions {
				return permissionNeutralBadge(gtx, chrome, "Protected")
			})
		}))
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutSettingsCardDivider(gtx, chrome) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 10, Bottom: 10, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, "Protected paths", uikit.TextLabelMedium, font.Medium, chrome.Colors.OnSurface, 1)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, "Workspace-relative paths and globs rejected across file tools even when a grant exists.", unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 2)
								})
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return c.layoutProtectedPathChips(gtx, chrome)
								})
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if p.ShowAddProtected {
									return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return c.layoutProtectedPathEditor(gtx, chrome)
									})
								}
								return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return layoutSettingsActionButton(gtx, chrome, &p.AddProtectedButton, "+ Add protected path", true, 26, settingsActionGhostAccent, func() {
										p.ShowAddProtected = true
										p.ProtectedEditor.SetText("")
									})
								})
							}),
						)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutSettingsCardDivider(gtx, chrome) }),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return c.layoutPermissionSwitchRow(gtx, chrome, "Session grants", "Allow reuse only for normal-risk, read-only calls with matching semantics.", "session_grants", p.draft.Approval.SessionGrants, func(next bool) {
						p.draft.Approval.SessionGrants = next
						p.markDirty()
					})
				}),
			)
		}))
	})
}

func (c *Component) layoutProtectedPathChips(gtx layout.Context, chrome Chrome) layout.Dimensions {
	p := &c.permissions
	if len(p.draft.ProtectedPaths) == 0 {
		clear(p.ProtectedRemoveButtons)
		return chrome.Label(gtx, "No protected paths configured.", unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
	}
	maxWidth := gtx.Constraints.Max.X
	live := make(map[string]struct{}, len(p.draft.ProtectedPaths))
	type measuredChip struct {
		call op.CallOp
		dims layout.Dimensions
	}
	rows := make([]layout.FlexChild, 0, 2)
	rowChips := make([]layout.FlexChild, 0, len(p.draft.ProtectedPaths))
	rowWidth := 0
	flushRow := func() {
		if len(rowChips) == 0 {
			return
		}
		chips := append([]layout.FlexChild(nil), rowChips...)
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, chips...)
		}))
		rowChips = rowChips[:0]
		rowWidth = 0
	}
	removeIndex := -1
	for index := range p.draft.ProtectedPaths {
		path := p.draft.ProtectedPaths[index]
		live[path] = struct{}{}
		btn := p.protectedRemoveButton(path)
		if removeIndex < 0 && btn.Clicked(gtx) {
			removeIndex = index
		}
		chipGtx := gtx
		chipGtx.Constraints.Min = image.Point{}
		macro := op.Record(chipGtx.Ops)
		dims := uikit.Inset{Right: 5, Bottom: 4}.Layout(chipGtx, func(gtx layout.Context) layout.Dimensions {
			return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.BorderSurface(gtx, uikit.ShapeFull, chrome.Colors.SurfaceContainerHigh, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.7), 1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 3, Bottom: 3, Left: 8, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return monoPermissionLabel(gtx, chrome, path, unit.Sp(10), chrome.Colors.OnSurfaceVariant, 1)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if chrome.ActionIcon == nil {
									return layout.Dimensions{}
								}
								return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.ActionIcon(gtx, uikit.IconClose, 9, chrome.Colors.OnSurfaceVariant)
								})
							}),
						)
					})
				})
			})
		})
		chip := measuredChip{call: macro.Stop(), dims: dims}
		if maxWidth > 0 && rowWidth > 0 && rowWidth+chip.dims.Size.X > maxWidth {
			flushRow()
		}
		rowWidth += chip.dims.Size.X
		rowChips = append(rowChips, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			chip.call.Add(gtx.Ops)
			return chip.dims
		}))
	}
	flushRow()
	if removeIndex >= 0 {
		p.draft.ProtectedPaths = append(p.draft.ProtectedPaths[:removeIndex], p.draft.ProtectedPaths[removeIndex+1:]...)
		p.markDirty()
	}
	for key := range p.ProtectedRemoveButtons {
		if _, ok := live[key]; !ok {
			delete(p.ProtectedRemoveButtons, key)
		}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}

func (c *Component) layoutProtectedPathEditor(gtx layout.Context, chrome Chrome) layout.Dimensions {
	p := &c.permissions
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layoutSettingsEditor(gtx, chrome, "", ".env or **/*.pem", &p.ProtectedEditor, true, 30, "")
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layoutSettingsActionButton(gtx, chrome, &p.ProtectedAddButton, "Add", true, 30, settingsActionSecondary, func() {
					if c.addProtectedPath() {
						p.ShowAddProtected = false
						p.ProtectedEditor.SetText("")
					}
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layoutSettingsActionButton(gtx, chrome, &p.ProtectedCancelButton, "Cancel", true, 30, settingsActionGhost, func() {
					p.ShowAddProtected = false
					p.ProtectedEditor.SetText("")
				})
			})
		}),
	)
}

func (c *Component) addProtectedPath() bool {
	p := &c.permissions
	path := strings.TrimSpace(p.ProtectedEditor.Text())
	if path == "" {
		p.localError = "Protected path is required"
		return false
	}
	if path == "~" || strings.HasPrefix(path, "~/") || filepath.IsAbs(path) {
		p.localError = "Protected paths must be workspace-relative (e.g. .env or secrets/**)"
		return false
	}
	for _, existing := range p.draft.ProtectedPaths {
		if existing == path {
			p.localError = "Protected path already exists"
			return false
		}
	}
	p.draft.ProtectedPaths = append(p.draft.ProtectedPaths, path)
	p.markDirty()
	return true
}

func (c *Component) layoutApprovalBehaviorCard(gtx layout.Context, chrome Chrome) layout.Dimensions {
	p := &c.permissions
	return permissionCard(gtx, chrome, func(children *[]layout.FlexChild) {
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return permissionCardHeader(gtx, chrome, "Approval behavior", nil)
		}))
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutSettingsCardDivider(gtx, chrome) }))
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutPermissionSwitchRow(gtx, chrome, "Interactive review", "Show permission requests inline and in the cross-session inbox.", "interactive_review", p.draft.Approval.InteractiveReview, func(next bool) {
				p.draft.Approval.InteractiveReview = next
				p.markDirty()
			})
		}))
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutSettingsCardDivider(gtx, chrome) }))
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutPermissionSwitchRow(gtx, chrome, "Outside workspace writes", "Always ask before creating or editing files outside the project folders.", "outside_workspace_writes", p.draft.Approval.OutsideWorkspaceWrites, func(next bool) {
				p.draft.Approval.OutsideWorkspaceWrites = next
				p.markDirty()
			})
		}))
	})
}

func permissionCard(gtx layout.Context, chrome Chrome, build func(children *[]layout.FlexChild)) layout.Dimensions {
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, chrome.Colors.SurfaceContainer, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.75), 1, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		children := make([]layout.FlexChild, 0, 8)
		build(&children)
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func permissionCardHeader(gtx layout.Context, chrome Chrome, title string, trailing func(layout.Context) layout.Dimensions) layout.Dimensions {
	return uikit.Inset{Top: 11, Bottom: 11, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, title, uikit.TextLabelMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
			}),
		}
		if trailing != nil {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return trailing(gtx)
			}))
		}
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
	})
}

func (c *Component) layoutPermissionSwitchRow(gtx layout.Context, chrome Chrome, title, desc, key string, value bool, onChange func(bool)) layout.Dimensions {
	p := &c.permissions
	btn := p.switchButton(key)
	if btn.Clicked(gtx) && onChange != nil {
		onChange(!value)
	}
	return uikit.Inset{Top: 10, Bottom: 10, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, title, uikit.TextLabelMedium, font.Medium, chrome.Colors.OnSurface, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, desc, unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 2)
						})
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return permissionSwitch(gtx, chrome, btn, value, title)
				})
			}),
		)
	})
}

func permissionSwitch(gtx layout.Context, chrome Chrome, btn *widget.Clickable, on bool, description string) layout.Dimensions {
	width, height := gtx.Dp(34), gtx.Dp(20)
	gtx.Constraints.Min = image.Pt(width, height)
	gtx.Constraints.Max = image.Pt(width, height)
	bg := chrome.Colors.SurfaceContainerHigh
	border := chrome.Colors.OutlineVariant
	knob := chrome.Colors.OnSurfaceVariant
	knobX := gtx.Dp(3)
	if on {
		bg = uikit.InterpolateColor(chrome.Colors.PrimaryContainer, chrome.Colors.Primary, 0.35)
		border = uikit.WithAlpha(chrome.Colors.Primary, 0.65)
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
		widget.Border{Color: border, CornerRadius: unit.Dp(10), Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(width, height)}
		})
		dot := gtx.Dp(14)
		offset := op.Offset(image.Pt(knobX, (height-dot)/2)).Push(gtx.Ops)
		gtx.Constraints.Min = image.Pt(dot, dot)
		gtx.Constraints.Max = image.Pt(dot, dot)
		chrome.RoundedSurface(gtx, uikit.ShapeFull, knob, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(dot, dot)}
		})
		offset.Pop()
		return layout.Dimensions{Size: image.Pt(width, height)}
	})
}

func (c *Component) layoutPermissionsFooter(gtx layout.Context, chrome Chrome, input PermissionsInput) layout.Dimensions {
	p := &c.permissions
	saving := p.savePending || input.Saving
	hasPending := p.hasPendingInput()
	canSave := (p.dirty || hasPending) && !saving && !input.Unsupported
	canCancel := (p.dirty || hasPending) && !saving

	errorText := strings.TrimSpace(p.localError)
	if errorText == "" {
		rawInputErr := strings.TrimSpace(input.Error)
		if rawInputErr != "" && rawInputErr != p.dismissedError {
			errorText = rawInputErr
		}
	}
	saveLabel := "Save permissions"
	switch {
	case saving:
		saveLabel = "Saving…"
	case !p.dirty && !hasPending && p.saveStatus == "Saved":
		saveLabel = "Saved"
	}
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layoutSettingsCardDivider(gtx, chrome)
		}),
	}
	if errorText != "" {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 6, Bottom: 0, Left: 20, Right: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if chrome.ActionIcon == nil {
							return layout.Dimensions{}
						}
						return chrome.ActionIcon(gtx, uikit.IconWarning, 12, chrome.Colors.OnErrorContainer)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, errorText, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnErrorContainer, 4)
						})
					}),
				)
			})
		}))
	}
	status := func(gtx layout.Context) layout.Dimensions {
		switch {
		case saving:
			return chrome.Label(gtx, "Saving permission settings…", unit.Sp(11), font.Medium, chrome.Colors.OnSurfaceVariant, 2)
		case p.dirty || hasPending:
			text := "Unsaved changes · Changes apply to new tool calls."
			if !p.dirty && hasPending {
				text = "Pending input not yet added to the list."
			}
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if chrome.ActionIcon == nil {
						return layout.Dimensions{}
					}
					return chrome.ActionIcon(gtx, uikit.IconWarning, 12, chrome.Colors.OnWarningContainer)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, text, unit.Sp(11), font.Medium, chrome.Colors.OnWarningContainer, 2)
					})
				}),
			)
		case p.saveStatus == "Saved":
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if chrome.ActionIcon == nil {
						return layout.Dimensions{}
					}
					return chrome.ActionIcon(gtx, uikit.IconCheck, 12, chrome.Colors.OnSuccessContainer)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, "Saved · Changes apply to new tool calls.", unit.Sp(11), font.Medium, chrome.Colors.OnSuccessContainer, 2)
					})
				}),
			)
		case input.Unsupported:
			return chrome.Label(gtx, "Permission editing is unavailable on the connected runtime.", unit.Sp(11), font.Medium, chrome.Colors.OnWarningContainer, 2)
		case input.Loading:
			return chrome.Label(gtx, "Loading permission settings…", unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 2)
		default:
			return chrome.Label(gtx, "Applies to local runtime tool calls. Active requests keep their original decision options.", unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 2)
		}
	}
	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 9, Bottom: 9, Left: 20, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Right: 10}.Layout(gtx, status)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layoutSettingsActionButton(gtx, chrome, &p.CancelButton, "Cancel", canCancel, 30, settingsActionGhost, func() {
						c.discardPermissionsDraft()
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layoutSettingsActionButton(gtx, chrome, &p.SaveButton, saveLabel, canSave, 30, settingsActionPrimary, func() {
							c.submitPermissionSave(input)
						})
					})
				}),
			)
		})
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func permissionEffectBadge(gtx layout.Context, chrome Chrome, label, action string) layout.Dimensions {
	height := gtx.Dp(20)
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Max.Y = height
	return chrome.RoundedSurface(gtx, uikit.ShapeFull, permissionActionBg(chrome, action), func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = height
		return uikit.Inset{Left: 7, Right: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, label, unit.Sp(10), font.SemiBold, permissionActionFg(chrome, action), 1)
			})
		})
	})
}

func permissionNeutralBadge(gtx layout.Context, chrome Chrome, label string) layout.Dimensions {
	height := gtx.Dp(20)
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Max.Y = height
	return chrome.BorderSurface(gtx, uikit.ShapeFull, chrome.Colors.SurfaceContainerHigh, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.7), 1, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = height
		return uikit.Inset{Left: 7, Right: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, label, unit.Sp(10), font.SemiBold, chrome.Colors.OnSurfaceVariant, 1)
			})
		})
	})
}

func permissionActionBg(chrome Chrome, action string) color.NRGBA {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "deny":
		return chrome.Colors.ErrorContainer
	case "ask":
		return chrome.Colors.WarningContainer
	case "allow":
		return chrome.Colors.SuccessContainer
	default:
		return chrome.Colors.SurfaceContainerHigh
	}
}

func permissionActionFg(chrome Chrome, action string) color.NRGBA {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "deny":
		return chrome.Colors.OnErrorContainer
	case "ask":
		return chrome.Colors.OnWarningContainer
	case "allow":
		return chrome.Colors.OnSuccessContainer
	default:
		return chrome.Colors.OnSurfaceVariant
	}
}

func layoutSettingsCardDivider(gtx layout.Context, chrome Chrome) layout.Dimensions {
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

func monoPermissionLabel(gtx layout.Context, chrome Chrome, value string, size unit.Sp, tint color.NRGBA, maxLines int) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	paint.ColorOp{Color: tint}.Add(gtx.Ops)
	face := font.Font{Weight: font.Normal}
	if chrome.MonoFont != nil {
		face = chrome.MonoFont(font.Normal)
	}
	var shaper *text.Shaper
	if chrome.Material != nil {
		shaper = chrome.Material.Shaper
	}
	if shaper == nil {
		shaper = uikit.FallbackShaper()
	}
	return widget.Label{MaxLines: maxLines}.Layout(gtx, shaper, face, size, value, macro.Stop())
}

func titleAction(action string) string {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "deny":
		return "Deny"
	case "ask":
		return "Ask"
	case "allow":
		return "Allow"
	default:
		label := []rune(strings.TrimSpace(action))
		if len(label) == 0 {
			return "Allow"
		}
		label[0] = unicode.ToUpper(label[0])
		return string(label)
	}
}

func pluralS(count int) string {
	if count == 1 {
		return ""
	}
	return "s"
}
