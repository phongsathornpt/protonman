//go:build desktop || desktop_gio

package settings

import (
	"fmt"
	"image"
	"image/color"
	"path"
	"path/filepath"
	"sort"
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

const (
	permSubPolicy = iota
	permSubRules
	permSubSafety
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

	// Redesigned v2 state: sub-tabs, Policy Tester, search/filters, Add drawer, Undo, Reset confirm.
	activeSubTab        int
	subTabButtons       [3]widget.Clickable
	reviewDenyButton    widget.Clickable
	testerExpanded      bool
	testerToggleButton  widget.Clickable
	testerTool          string
	testerToolButtons   map[string]*widget.Clickable
	testerInputEditor   widget.Editor
	testerSampleButtons [4]widget.Clickable
	ruleSearchEditor    widget.Editor
	effectFilter        string
	effectFilterButtons map[string]*widget.Clickable
	clearFilterButton   widget.Clickable
	showAddRule         bool
	addRuleToggleButton widget.Clickable
	addRuleCancelButton widget.Clickable
	newScope            string
	newScopeButtons     map[string]*widget.Clickable
	ruleFieldError      string
	pathFieldError      string
	undoMsg             string
	undoFn              func()
	undoButton          widget.Clickable
	undoDismissButton   widget.Clickable
	confirmReset        bool
	resetAskButton      widget.Clickable
	resetConfirmButton  widget.Clickable
	resetCancelButton   widget.Clickable

	loaded            bool
	loadedFingerprint string
	inputFingerprint  string
	loadedDraft       PermissionsDraft
	draft             PermissionsDraft
	dirty             bool
	localError        string
	lastInputError    string
	dismissedError    string
	saveStatus        string
	saveSeq           uint64
	savePending       bool
	saveResult        chan permissionSaveResult
}

func newPermissionWidgets() PermissionWidgets {
	w := PermissionWidgets{
		ModeButtons:            make(map[string]*widget.Clickable),
		RuleRemoveButtons:      make(map[string]*widget.Clickable),
		NewActionButtons:       make(map[string]*widget.Clickable),
		ProtectedRemoveButtons: make(map[string]*widget.Clickable),
		SwitchButtons:          make(map[string]*widget.Clickable),
		testerToolButtons:      make(map[string]*widget.Clickable),
		effectFilterButtons:    make(map[string]*widget.Clickable),
		newScopeButtons:        make(map[string]*widget.Clickable),
		NewToolEditor:          widget.Editor{SingleLine: true, MaxLen: 64},
		NewPatternEditor:       widget.Editor{SingleLine: true, MaxLen: 2048},
		ProtectedEditor:        widget.Editor{SingleLine: true, MaxLen: 2048},
		testerInputEditor:      widget.Editor{SingleLine: true, MaxLen: 2048},
		ruleSearchEditor:       widget.Editor{SingleLine: true, MaxLen: 256},
		List:                   layout.List{Axis: layout.Vertical},
		NewTool:                "bash",
		NewAction:              "deny",
		newScope:               "all",
		effectFilter:           "all",
		testerTool:             "bash",
	}
	w.NewToolEditor.SetText("bash")
	w.testerInputEditor.SetText("rm -rf dist")
	return w
}

func (w *PermissionWidgets) ensureClickable(m *map[string]*widget.Clickable, key string) *widget.Clickable {
	if *m == nil {
		*m = make(map[string]*widget.Clickable)
	}
	btn := (*m)[key]
	if btn == nil {
		btn = new(widget.Clickable)
		(*m)[key] = btn
	}
	return btn
}

func (w *PermissionWidgets) modeButton(mode string) *widget.Clickable {
	return w.ensureClickable(&w.ModeButtons, mode)
}

func (w *PermissionWidgets) ruleRemoveButton(key string) *widget.Clickable {
	return w.ensureClickable(&w.RuleRemoveButtons, key)
}

func (w *PermissionWidgets) newActionButton(action string) *widget.Clickable {
	return w.ensureClickable(&w.NewActionButtons, action)
}

func (w *PermissionWidgets) protectedRemoveButton(p string) *widget.Clickable {
	return w.ensureClickable(&w.ProtectedRemoveButtons, p)
}

func (w *PermissionWidgets) switchButton(key string) *widget.Clickable {
	return w.ensureClickable(&w.SwitchButtons, key)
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
	for _, p := range draft.ProtectedPaths {
		b.WriteByte('\x1d')
		b.WriteString(p)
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

// SetPermissionsSubTab switches the active Permissions sub-tab (0=Policy, 1=Rules, 2=Safety).
func (c *Component) SetPermissionsSubTab(tab int) {
	if c == nil {
		return
	}
	c.permissions.activeSubTab = max(permSubPolicy, min(tab, permSubSafety))
	c.permissions.List.Position = layout.Position{}
}

func (c *Component) permissionsDirty() bool { return c != nil && c.permissions.dirty }

func (w *PermissionWidgets) hasPendingInput() bool {
	if strings.TrimSpace(w.NewPatternEditor.Text()) != "" {
		return true
	}
	return strings.TrimSpace(w.ProtectedEditor.Text()) != ""
}

func (w *PermissionWidgets) markDirty() {
	w.dirty = true
	w.localError = ""
	w.saveStatus = ""
	w.dismissedError = w.lastInputError
}

func (w *PermissionWidgets) pushUndo(msg string, restore func()) {
	w.undoMsg = msg
	w.undoFn = restore
}

func (w *PermissionWidgets) clearUndo() {
	w.undoMsg = ""
	w.undoFn = nil
}

func (c *Component) discardPermissionsDraft() {
	p := &c.permissions
	p.clearUndo()
	p.confirmReset = false
	p.showAddRule = false
	p.ruleFieldError = ""
	p.pathFieldError = ""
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
	p.NewAction = "deny"
	p.newScope = "all"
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
		p.clearUndo()
		p.loadedDraft = clonePermissionsDraft(res.draft)
		p.loadedFingerprint = permissionsFingerprint(res.draft)
		p.dismissedError = p.lastInputError
	default:
	}
}

// LayoutPermissions renders the redesigned Permissions page with 3 progressive
// sub-tabs (Policy, Rules, Safety), KPI summary, interactive Policy Tester,
// searchable/filtered rules sorted by precedence, inline Undo, Danger Zone reset,
// and a single bottom dock.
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
		p.clearUndo()
	}
	chrome := input.Chrome
	if p.NewAction == "" {
		p.NewAction = "deny"
	}
	if p.NewTool == "" {
		p.NewTool = "bash"
	}
	if p.effectFilter == "" {
		p.effectFilter = "all"
	}
	if p.newScope == "" {
		p.newScope = "all"
	}
	if p.testerTool == "" {
		p.testerTool = "bash"
	}
	compact := gtx.Constraints.Max.X < gtx.Dp(640)

	subTabBar := layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return c.layoutPermissionsSubTabs(gtx, chrome)
	})
	body := layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		gtx = fillSettingsConstraints(gtx)
		return p.List.Layout(gtx, 1, func(gtx layout.Context, _ int) layout.Dimensions {
			if gtx.Constraints.Max.X > 0 {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
			}
			return uikit.Inset{Top: 14, Bottom: 18, Left: 20, Right: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				sections := make([]layout.FlexChild, 0, 2)
				if input.Unsupported || input.RemoteSessionActive {
					sections = append(sections, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Bottom: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layoutPermissionScopeBanner(gtx, chrome, input.Unsupported, input.RemoteSessionActive, &p.openRemoteButton, input.OnOpenRemote)
						})
					}))
				}
				sections = append(sections, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					switch p.activeSubTab {
					case permSubRules:
						return c.layoutRulesSubTab(gtx, chrome, input, compact)
					case permSubSafety:
						return c.layoutSafetySubTab(gtx, chrome, input, compact)
					default:
						return c.layoutPolicySubTab(gtx, chrome, compact)
					}
				}))
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, sections...)
			})
		})
	})
	footer := layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return c.layoutPermissionsFooter(gtx, chrome, input)
	})
	children := make([]layout.FlexChild, 0, 5)
	children = append(children, subTabBar, body)
	if c.guardActive {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutGuardBar(gtx, chrome)
		}))
	}
	if p.undoFn != nil {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutPermissionsUndoBar(gtx, chrome)
		}))
	}
	children = append(children, footer)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (c *Component) layoutPermissionsSubTabs(gtx layout.Context, chrome Chrome) layout.Dimensions {
	p := &c.permissions
	tabs := [...]struct {
		id    int
		label string
		count string
	}{
		{permSubPolicy, "Policy", ""},
		{permSubRules, "Rules", fmt.Sprintf("%d", len(p.draft.Rules))},
		{permSubSafety, "Safety", fmt.Sprintf("%d", len(p.draft.ProtectedPaths))},
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if gtx.Constraints.Max.X > 0 {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
			}
			return uikit.Inset{Left: 20, Right: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				items := make([]layout.FlexChild, 0, len(tabs))
				for i, t := range tabs {
					t := t
					btn := &p.subTabButtons[i]
					if btn.Clicked(gtx) {
						c.SetPermissionsSubTab(t.id)
					}
					active := p.activeSubTab == t.id
					fg := chrome.Colors.OnSurfaceVariant
					weight := font.Medium
					if active {
						fg = chrome.Colors.OnSurface
						weight = font.SemiBold
					} else if btn.Hovered() {
						fg = chrome.Colors.OnSurface
					}
					items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						semantic.Button.Add(gtx.Ops)
						semantic.SelectedOp(active).Add(gtx.Ops)
						semantic.DescriptionOp(t.label + " section").Add(gtx.Ops)
						dims := btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							rowGtx := gtx
							rowGtx.Constraints.Min.X = 0
							macro := op.Record(rowGtx.Ops)
							labelDims := uikit.Inset{Top: 10, Bottom: 9, Left: 10, Right: 10}.Layout(rowGtx, func(gtx layout.Context) layout.Dimensions {
								row := []layout.FlexChild{
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return chrome.Label(gtx, t.label, uikit.TextLabelMedium, weight, fg, 1)
									}),
								}
								if t.count != "" {
									badgeBg := chrome.Colors.SurfaceContainerHigh
									badgeFg := chrome.Colors.OnSurfaceVariant
									if active {
										badgeBg = chrome.Colors.PrimaryContainer
										badgeFg = chrome.Colors.OnPrimaryContainer
									}
									row = append(row, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return chrome.RoundedSurface(gtx, uikit.ShapeFull, badgeBg, func(gtx layout.Context) layout.Dimensions {
												return uikit.Inset{Top: 2, Bottom: 2, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
													return chrome.Label(gtx, t.count, unit.Sp(10.5), font.SemiBold, badgeFg, 1)
												})
											})
										})
									}))
								}
								return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, row...)
							})
							call := macro.Stop()
							call.Add(gtx.Ops)
							h := max(2, gtx.Dp(2))
							w := labelDims.Size.X
							if active && w > 0 {
								pad := gtx.Dp(8)
								offset := op.Offset(image.Pt(pad, labelDims.Size.Y-h)).Push(gtx.Ops)
								paint.FillShape(gtx.Ops, chrome.Colors.Primary, clip.Rect{Max: image.Pt(max(1, w-2*pad), h)}.Op())
								offset.Pop()
							}
							return labelDims
						})
						if gtx.Focused(btn) {
							widget.Border{Color: uikit.WithAlpha(chrome.Colors.Primary, 0.8), CornerRadius: uikit.ShapeSmall, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Dimensions{Size: dims.Size}
							})
						}
						return dims
					}))
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, items...)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutSettingsCardDivider(gtx, chrome) }),
	)
}

func (c *Component) layoutPolicySubTab(gtx layout.Context, chrome Chrome, compact bool) layout.Dimensions {
	p := &c.permissions
	alwaysApprove := strings.EqualFold(p.draft.Mode, "always-approve")
	sections := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutPermissionKPIStrip(gtx, chrome, compact)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.layoutPermissionModes(gtx, chrome, compact)
			})
		}),
	}
	if alwaysApprove {
		sections = append(sections, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.layoutAlwaysApproveWarning(gtx, chrome, compact)
			})
		}))
	}
	sections = append(sections,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layoutPermissionPrecedence(gtx, chrome, compact)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.layoutPolicyTesterCard(gtx, chrome)
			})
		}),
	)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, sections...)
}

func (c *Component) layoutPermissionKPIStrip(gtx layout.Context, chrome Chrome, compact bool) layout.Dimensions {
	p := &c.permissions
	modeLabel := "Ask"
	modeTint := chrome.Colors.Primary
	if strings.EqualFold(p.draft.Mode, "plan") || strings.EqualFold(p.draft.Mode, "deny") {
		modeLabel = "Plan"
	} else if strings.EqualFold(p.draft.Mode, "always-approve") {
		modeLabel = "Always"
		modeTint = chrome.Colors.OnWarningContainer
	}
	outsideLabel := "Always ask"
	outsideTint := chrome.Colors.OnSuccessContainer
	if !p.draft.Approval.OutsideWorkspaceWrites {
		outsideLabel = "Auto"
		outsideTint = chrome.Colors.OnWarningContainer
	}
	cell := func(label, value string, tint color.NRGBA) layout.FlexChild {
		return layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.SurfaceContainer, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.78), 1, func(gtx layout.Context) layout.Dimensions {
				if gtx.Constraints.Max.X > 0 {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
				}
				return uikit.Inset{Top: 8, Bottom: 8, Left: 11, Right: 11}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, label, unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, value, uikit.TextLabelMedium, font.SemiBold, tint, 1)
							})
						}),
					)
				})
			})
		})
	}
	gap := func() layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layout.Spacer{Width: unit.Dp(8)}.Layout(gtx) })
	}
	rulesVal := fmt.Sprintf("%d rule%s", len(p.draft.Rules), pluralS(len(p.draft.Rules)))
	pathsVal := fmt.Sprintf("%d glob%s", len(p.draft.ProtectedPaths), pluralS(len(p.draft.ProtectedPaths)))
	if compact {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
					cell("Active mode", modeLabel, modeTint), gap(), cell("Rules", rulesVal, chrome.Colors.OnSurface),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
						cell("Protected paths", pathsVal, chrome.Colors.OnSurface), gap(), cell("Outside writes", outsideLabel, outsideTint),
					)
				})
			}),
		)
	}
	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
		cell("Active mode", modeLabel, modeTint), gap(),
		cell("Rules", rulesVal, chrome.Colors.OnSurface), gap(),
		cell("Protected paths", pathsVal, chrome.Colors.OnSurface), gap(),
		cell("Outside writes", outsideLabel, outsideTint),
	)
}

func (c *Component) layoutPermissionModes(gtx layout.Context, chrome Chrome, compact bool) layout.Dimensions {
	p := &c.permissions
	modes := []struct {
		mode, title, badge, desc, example string
		risk                              bool
	}{
		{"ask", "Ask", "Recommended", "Prompt before mutating or sensitive actions. Read-only calls follow workspace rules.", "Default · safest balance", false},
		{"plan", "Plan", "Read-only", "Temporary call guard blocks edits and shell commands. Best for audits.", "Inspect and propose only", false},
		{"always-approve", "Always Approve", "High trust", "Run allowed actions automatically. Explicit deny rules and protected paths still block.", "Autonomous runs", true},
	}
	columns := 3
	if compact {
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
					border := uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.78)
					if selected {
						if mode.risk {
							background = uikit.InterpolateColor(chrome.Colors.SurfaceContainer, chrome.Colors.WarningContainer, 0.25)
							border = uikit.WithAlpha(chrome.Colors.OnWarningContainer, 0.65)
						} else {
							background = uikit.InterpolateColor(chrome.Colors.SurfaceContainer, chrome.Colors.PrimaryContainer, 0.24)
							border = uikit.WithAlpha(chrome.Colors.Primary, 0.72)
						}
					} else if btn.Hovered() {
						background = chrome.Colors.SurfaceContainerHigh
					}
					semantic.Button.Add(gtx.Ops)
					semantic.SelectedOp(selected).Add(gtx.Ops)
					semantic.DescriptionOp("Permission mode " + mode.title).Add(gtx.Ops)
					dims := btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						if gtx.Constraints.Max.X > 0 {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
						}
						if !compact {
							gtx.Constraints.Min.Y = gtx.Dp(114)
						}
						return chrome.BorderSurface(gtx, uikit.ShapeLarge, background, border, 1, func(gtx layout.Context) layout.Dimensions {
							if gtx.Constraints.Max.X > 0 {
								gtx.Constraints.Min.X = gtx.Constraints.Max.X
							}
							if !compact {
								gtx.Constraints.Min.Y = gtx.Dp(114)
							}
							return uikit.Inset{Top: 11, Bottom: 11, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												return permissionRadio(gtx, chrome, selected, mode.risk)
											}),
											layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
												return uikit.Inset{Left: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
													return chrome.Label(gtx, mode.title, uikit.TextLabelMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
												})
											}),
											layout.Rigid(func(gtx layout.Context) layout.Dimensions {
												badgeBg := chrome.Colors.SurfaceContainerHigh
												badgeFg := chrome.Colors.OnSurfaceVariant
												if mode.mode == "ask" {
													badgeBg = chrome.Colors.SuccessContainer
													badgeFg = chrome.Colors.OnSuccessContainer
												} else if mode.risk {
													badgeBg = chrome.Colors.WarningContainer
													badgeFg = chrome.Colors.OnWarningContainer
												}
												return chrome.RoundedSurface(gtx, uikit.ShapeFull, badgeBg, func(gtx layout.Context) layout.Dimensions {
													return uikit.Inset{Top: 2, Bottom: 2, Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
														return chrome.Label(gtx, mode.badge, unit.Sp(10), font.SemiBold, badgeFg, 1)
													})
												})
											}),
										)
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return uikit.Inset{Top: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return chrome.Label(gtx, mode.desc, unit.Sp(11.5), font.Normal, chrome.Colors.OnSurfaceVariant, 3)
										})
									}),
									layout.Rigid(func(gtx layout.Context) layout.Dimensions {
										return uikit.Inset{Top: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return monoPermissionLabel(gtx, chrome, mode.example, unit.Sp(10.5), chrome.Colors.OnSurfaceVariant, 1)
										})
									}),
								)
							})
						})
					})
					if gtx.Focused(btn) {
						widget.Border{Color: uikit.WithAlpha(chrome.Colors.Primary, 0.8), CornerRadius: uikit.ShapeLarge, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Dimensions{Size: dims.Size}
						})
					}
					return dims
				}))
				if index+1 < end {
					cols = append(cols, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Spacer{Width: unit.Dp(10)}.Layout(gtx)
					}))
				}
			}
			return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx, cols...)
			})
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}

func (c *Component) layoutAlwaysApproveWarning(gtx layout.Context, chrome Chrome, compact bool) layout.Dimensions {
	p := &c.permissions
	return chrome.BorderSurface(gtx, uikit.ShapeMedium, uikit.WithAlpha(chrome.Colors.WarningContainer, 0.55), uikit.WithAlpha(chrome.Colors.OnWarningContainer, 0.45), 1, func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		return uikit.Inset{Top: 9, Bottom: 9, Left: 12, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			msg := func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if chrome.ActionIcon == nil {
							return layout.Dimensions{}
						}
						return chrome.ActionIcon(gtx, uikit.IconWarning, 14, chrome.Colors.OnWarningContainer)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "Elevated autonomy: mutating commands and edits run automatically unless blocked by a Deny rule or protected path.", unit.Sp(11.5), font.Medium, chrome.Colors.OnWarningContainer, 3)
						})
					}),
				)
			}
			reviewBtn := func(gtx layout.Context) layout.Dimensions {
				return layoutSettingsActionButton(gtx, chrome, &p.reviewDenyButton, "Review Deny rules", true, 28, settingsActionSecondary, func() {
					p.effectFilter = "deny"
					c.SetPermissionsSubTab(permSubRules)
				})
			}
			if compact {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(msg),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.Inset{Top: 8}.Layout(gtx, reviewBtn) }),
				)
			}
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, msg),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.Inset{Left: 10}.Layout(gtx, reviewBtn) }),
			)
		})
	})
}

func permissionRadio(gtx layout.Context, chrome Chrome, selected, risk bool) layout.Dimensions {
	size := gtx.Dp(14)
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = image.Pt(size, size)
	outer := chrome.Colors.OutlineVariant
	fill := chrome.Colors.Primary
	if risk {
		fill = chrome.Colors.OnWarningContainer
	}
	if selected {
		outer = fill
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
			layout.Stacked(func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{Size: image.Pt(size, size)} }),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				paint.FillShape(gtx.Ops, fill, clip.Ellipse{Max: image.Pt(dot, dot)}.Op(gtx.Ops))
				return layout.Dimensions{Size: image.Pt(dot, dot)}
			}),
		)
	}
	return dims
}

func layoutPermissionScopeBanner(gtx layout.Context, chrome Chrome, unsupported, remoteSession bool, openRemoteBtn *widget.Clickable, onOpenRemote func()) layout.Dimensions {
	msg := "Editing local runtime permissions. Active remote SSH sessions keep their host policy."
	border := uikit.WithAlpha(chrome.Colors.Primary, 0.45)
	bg := uikit.WithAlpha(chrome.Colors.PrimaryContainer, 0.45)
	fg := chrome.Colors.OnSurface
	icon := uikit.IconInfo
	iconColor := chrome.Colors.Primary
	if unsupported {
		msg = "Connected runtime does not support editing permission settings. Changes are read-only."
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

func layoutPermissionPrecedence(gtx layout.Context, chrome Chrome, compact bool) layout.Dimensions {
	step := func(title, desc string, tint color.NRGBA, icon uikit.Icon) layout.FlexChild {
		return layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.Surface, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.72), 1, func(gtx layout.Context) layout.Dimensions {
				if gtx.Constraints.Max.X > 0 {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
				}
				return uikit.Inset{Top: 8, Bottom: 8, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									if chrome.ActionIcon == nil {
										return layout.Dimensions{}
									}
									return chrome.ActionIcon(gtx, icon, 12, tint)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return chrome.Label(gtx, title, uikit.TextLabelSmall, font.SemiBold, tint, 1)
									})
								}),
							)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, desc, unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 2)
							})
						}),
					)
				})
			})
		})
	}
	arrow := func() layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 6, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if chrome.ActionIcon == nil {
					return layout.Dimensions{}
				}
				return chrome.ActionIcon(gtx, uikit.IconChevronRight, 13, chrome.Colors.OnSurfaceVariant)
			})
		})
	}
	return permissionCard(gtx, chrome, func(children *[]layout.FlexChild) {
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return permissionCardHeader(gtx, chrome, "How decisions are resolved", func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, "Most specific match wins", unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
			})
		}))
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutSettingsCardDivider(gtx, chrome) }))
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 10, Bottom: 10, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if compact {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, step("1. Deny", "Always blocks, even in Always Approve.", chrome.Colors.OnErrorContainer, uikit.IconWarning))
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, step("2. Ask", "Pauses and prompts before running.", chrome.Colors.OnWarningContainer, uikit.IconQuestion))
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, step("3. Allow", "Runs automatically without asking.", chrome.Colors.OnSuccessContainer, uikit.IconCheck))
							})
						}),
					)
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					step("1. Deny", "Always blocks, even in Always Approve.", chrome.Colors.OnErrorContainer, uikit.IconWarning),
					arrow(),
					step("2. Ask", "Pauses and prompts before running.", chrome.Colors.OnWarningContainer, uikit.IconQuestion),
					arrow(),
					step("3. Allow", "Runs automatically without asking.", chrome.Colors.OnSuccessContainer, uikit.IconCheck),
				)
			})
		}))
	})
}

func (c *Component) layoutPolicyTesterCard(gtx layout.Context, chrome Chrome) layout.Dimensions {
	p := &c.permissions
	if p.testerToggleButton.Clicked(gtx) {
		p.testerExpanded = !p.testerExpanded
	}
	toggleLabel := "Open tester"
	if p.testerExpanded {
		toggleLabel = "Hide tester"
	}
	return permissionCard(gtx, chrome, func(children *[]layout.FlexChild) {
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 9, Bottom: 9, Left: 14, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, "Test a tool call", uikit.TextLabelMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 10, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							if p.testerExpanded {
								return layout.Dimensions{}
							}
							return chrome.Label(gtx, "Simulate how your mode, rules, and protected paths evaluate a call.", unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutSettingsActionButton(gtx, chrome, &p.testerToggleButton, toggleLabel, true, 26, settingsActionGhost, nil)
					}),
				)
			})
		}))
		if !p.testerExpanded {
			return
		}
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutSettingsCardDivider(gtx, chrome) }))
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 10, Bottom: 12, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				tools := [...]string{"bash", "read", "edit", "web"}
				samples := [...]struct{ tool, val, label string }{
					{"bash", "rm -rf dist", "rm -rf dist"},
					{"bash", "git push origin main", "git push"},
					{"read", "secrets/prod.env", "secrets/prod.env"},
					{"read", "docs/README.md", "docs/README.md"},
				}
				effect, message, tag := evaluatePermissionCall(p.draft, p.testerTool, p.testerInputEditor.Text())
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						toolRow := make([]layout.FlexChild, 0, len(tools))
						for i, tool := range tools {
							tool := tool
							btn := p.ensureClickable(&p.testerToolButtons, tool)
							if btn.Clicked(gtx) {
								p.testerTool = tool
							}
							active := p.testerTool == tool
							variant := settingsActionSecondary
							if active {
								variant = settingsActionTonal
							}
							left := unit.Dp(0)
							if i > 0 {
								left = 5
							}
							toolRow = append(toolRow, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: left}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return layoutSettingsActionButton(gtx, chrome, btn, tool, true, 26, variant, nil)
								})
							}))
						}
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, toolRow...)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layoutSettingsEditor(gtx, chrome, "", "Command or workspace path…", &p.testerInputEditor, true, 32, "")
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							chips := make([]layout.FlexChild, 0, len(samples))
							for i, s := range samples {
								s := s
								left := unit.Dp(0)
								if i > 0 {
									left = 5
								}
								chips = append(chips, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: left}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return layoutSettingsActionButton(gtx, chrome, &p.testerSampleButtons[i], s.label, true, 24, settingsActionGhostAccent, func() {
											p.testerTool = s.tool
											p.testerInputEditor.SetText(s.val)
										})
									})
								}))
							}
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, chips...)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						bg := permissionActionBg(chrome, effect)
						fg := permissionActionFg(chrome, effect)
						icon := uikit.IconQuestion
						if effect == "deny" {
							icon = uikit.IconWarning
						} else if effect == "allow" {
							icon = uikit.IconCheck
						}
						return uikit.Inset{Top: 9}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.BorderSurface(gtx, uikit.ShapeMedium, bg, uikit.WithAlpha(fg, 0.4), 1, func(gtx layout.Context) layout.Dimensions {
								if gtx.Constraints.Max.X > 0 {
									gtx.Constraints.Min.X = gtx.Constraints.Max.X
								}
								return uikit.Inset{Top: 8, Bottom: 8, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											if chrome.ActionIcon == nil {
												return layout.Dimensions{}
											}
											return chrome.ActionIcon(gtx, icon, 13, fg)
										}),
										layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
											return uikit.Inset{Left: 7, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return chrome.Label(gtx, message, unit.Sp(11.5), font.SemiBold, fg, 2)
											})
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return permissionNeutralBadge(gtx, chrome, tag)
										}),
									)
								})
							})
						})
					}),
				)
			})
		}))
	})
}

func evaluatePermissionCall(draft PermissionsDraft, tool, rawInput string) (effect, message, tag string) {
	tool = strings.ToLower(strings.TrimSpace(tool))
	val := strings.TrimSpace(rawInput)
	if val == "" {
		return "ask", "Enter a command or workspace path to simulate.", "Ready"
	}
	if tool == "read" || tool == "edit" || tool == "grep" || tool == "find" {
		for _, p := range draft.ProtectedPaths {
			if matchPermissionGlob(p, val) {
				return "deny", fmt.Sprintf("BLOCKED by protected path %s", p), "Fail-closed"
			}
		}
	}
	bestLen := -1
	bestOrder := 99
	var matched *PermissionRuleItem
	for i := range draft.Rules {
		r := &draft.Rules[i]
		if !strings.EqualFold(r.Tool, "any") && !strings.EqualFold(r.Tool, tool) {
			continue
		}
		if !matchPermissionGlob(r.Pattern, val) {
			continue
		}
		order := permissionActionOrder(r.Action)
		if order < bestOrder || (order == bestOrder && len(r.Pattern) > bestLen) {
			bestOrder = order
			bestLen = len(r.Pattern)
			matched = r
		}
	}
	if matched != nil {
		eff := strings.ToLower(strings.TrimSpace(matched.Action))
		return eff, fmt.Sprintf("%s matched %s · %s", strings.ToUpper(eff), matched.Tool, matched.Pattern), titleAction(eff) + " rule"
	}
	mode := strings.ToLower(strings.TrimSpace(draft.Mode))
	if (mode == "plan" || mode == "deny") && (tool == "bash" || tool == "edit") {
		return "deny", "BLOCKED by Plan mode read-only guard", "Plan"
	}
	if mode == "always-approve" {
		return "allow", "ALLOWED automatically by Always Approve", "No rule match"
	}
	return "ask", "ASKS for confirmation (Ask mode fallback)", "Default"
}

func matchPermissionGlob(pattern, value string) bool {
	pat := strings.ToLower(strings.TrimSpace(pattern))
	val := strings.ToLower(strings.TrimSpace(value))
	if pat == "" || pat == "*" {
		return true
	}
	if strings.HasSuffix(pat, "/**") {
		prefix := strings.TrimSuffix(pat, "/**")
		if val == prefix || strings.HasPrefix(val, prefix+"/") {
			return true
		}
	}
	if strings.HasPrefix(pat, "**/") {
		sub := strings.TrimPrefix(pat, "**/")
		if ok, _ := path.Match(sub, path.Base(val)); ok {
			return true
		}
		if ok, _ := path.Match(sub, val); ok {
			return true
		}
	}
	if strings.HasSuffix(pat, "*") && !strings.ContainsAny(strings.TrimSuffix(pat, "*"), "*?[") {
		return strings.HasPrefix(val, strings.TrimSuffix(pat, "*"))
	}
	ok, _ := path.Match(pat, val)
	return ok
}

func permissionActionOrder(action string) int {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "deny":
		return 0
	case "ask":
		return 1
	case "allow":
		return 2
	default:
		return 3
	}
}

func (c *Component) layoutRulesSubTab(gtx layout.Context, chrome Chrome, input PermissionsInput, compact bool) layout.Dimensions {
	p := &c.permissions
	enabled := !input.Unsupported
	counts := map[string]int{"all": len(p.draft.Rules), "deny": 0, "ask": 0, "allow": 0}
	for _, r := range p.draft.Rules {
		counts[strings.ToLower(strings.TrimSpace(r.Action))]++
	}
	children := make([]layout.FlexChild, 0, 3)
	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return c.layoutRulesFilterBar(gtx, chrome, counts, enabled, compact)
	}))
	if p.showAddRule {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.layoutAddRuleDrawer(gtx, chrome, compact)
			})
		}))
	}
	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return c.layoutPermissionRules(gtx, chrome, enabled)
		})
	}))
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (c *Component) layoutRulesFilterBar(gtx layout.Context, chrome Chrome, counts map[string]int, enabled, compact bool) layout.Dimensions {
	p := &c.permissions
	search := func(gtx layout.Context) layout.Dimensions {
		return layoutSettingsEditor(gtx, chrome, "", "Search tool or pattern…", &p.ruleSearchEditor, true, 32, "")
	}
	filters := func(gtx layout.Context) layout.Dimensions {
		keys := [...]struct{ key, label string }{
			{"all", "All"},
			{"deny", "Deny"},
			{"ask", "Ask"},
			{"allow", "Allow"},
		}
		items := make([]layout.FlexChild, 0, len(keys))
		for i, item := range keys {
			item := item
			btn := p.ensureClickable(&p.effectFilterButtons, item.key)
			if btn.Clicked(gtx) {
				p.effectFilter = item.key
			}
			active := p.effectFilter == item.key
			variant := settingsActionSecondary
			if active {
				variant = settingsActionTonal
			}
			left := unit.Dp(0)
			if i > 0 {
				left = 4
			}
			label := fmt.Sprintf("%s (%d)", item.label, counts[item.key])
			items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: left}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layoutSettingsActionButton(gtx, chrome, btn, label, true, 30, variant, nil)
				})
			}))
		}
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, items...)
	}
	newBtn := func(gtx layout.Context) layout.Dimensions {
		label := "+ New rule"
		if p.showAddRule {
			label = "Close builder"
		}
		return layoutSettingsActionButton(gtx, chrome, &p.addRuleToggleButton, label, enabled, 30, settingsActionSecondary, func() {
			p.showAddRule = !p.showAddRule
			p.ruleFieldError = ""
		})
	}
	if compact {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(search),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.Inset{Top: 8}.Layout(gtx, filters) }),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.Inset{Top: 8}.Layout(gtx, newBtn) }),
		)
	}
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, search),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.Inset{Left: 8}.Layout(gtx, filters) }),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.Inset{Left: 8}.Layout(gtx, newBtn) }),
	)
}

func (c *Component) layoutAddRuleDrawer(gtx layout.Context, chrome Chrome, compact bool) layout.Dimensions {
	p := &c.permissions
	bg := uikit.InterpolateColor(chrome.Colors.SurfaceContainer, chrome.Colors.PrimaryContainer, 0.22)
	border := uikit.WithAlpha(chrome.Colors.Primary, 0.45)
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, bg, border, 1, func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		return uikit.Inset{Top: 12, Bottom: 12, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			effectCol := func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Bottom: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "Effect *", uikit.TextLabelSmall, font.Medium, chrome.Colors.OnSurfaceVariant, 1)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return c.layoutNewActionSegment(gtx, chrome) }),
				)
			}
			toolCol := func(gtx layout.Context) layout.Dimensions {
				return layoutSettingsEditor(gtx, chrome, "Tool *", "bash", &p.NewToolEditor, true, 32, "")
			}
			patternCol := func(gtx layout.Context) layout.Dimensions {
				return layoutSettingsEditor(gtx, chrome, "Pattern *", "e.g. docker compose * or **/*.md", &p.NewPatternEditor, true, 32, "")
			}
			var fields layout.Widget
			if compact {
				fields = func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(effectCol),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.Inset{Top: 8}.Layout(gtx, toolCol) }),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.Inset{Top: 8}.Layout(gtx, patternCol) }),
					)
				}
			} else {
				fields = func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Start}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min.X = gtx.Dp(168)
							gtx.Constraints.Max.X = gtx.Dp(168)
							return effectCol(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min.X = gtx.Dp(108)
								gtx.Constraints.Max.X = gtx.Dp(108)
								return toolCol(gtx)
							})
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 8}.Layout(gtx, patternCol)
						}),
					)
				}
			}
			rows := []layout.FlexChild{
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "Add permission rule", uikit.TextLabelMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "* Required", unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
						}),
					)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.Inset{Top: 10}.Layout(gtx, fields) }),
			}
			if p.ruleFieldError != "" {
				rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return inlineWarningText(gtx, chrome, p.ruleFieldError)
					})
				}))
			}
			rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "Evaluated in order: Deny > Ask > Allow", unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layoutSettingsActionButton(gtx, chrome, &p.addRuleCancelButton, "Cancel", true, 28, settingsActionGhost, func() {
								p.showAddRule = false
								p.ruleFieldError = ""
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layoutSettingsActionButton(gtx, chrome, &p.AddRuleButton, "Add rule", true, 28, settingsActionSecondary, func() {
									if c.addPermissionRule() {
										p.showAddRule = false
									}
								})
							})
						}),
					)
				})
			}))
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
		})
	})
}

func (c *Component) layoutPermissionRules(gtx layout.Context, chrome Chrome, enabled bool) layout.Dimensions {
	p := &c.permissions
	liveKeys := make(map[string]struct{}, len(p.draft.Rules))
	query := strings.ToLower(strings.TrimSpace(p.ruleSearchEditor.Text()))
	type indexedRule struct {
		index int
		rule  PermissionRuleItem
	}
	filtered := make([]indexedRule, 0, len(p.draft.Rules))
	for i, r := range p.draft.Rules {
		if p.effectFilter != "all" && !strings.EqualFold(r.Action, p.effectFilter) {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(r.Tool), query) && !strings.Contains(strings.ToLower(r.Pattern), query) {
			continue
		}
		filtered = append(filtered, indexedRule{index: i, rule: r})
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		return permissionActionOrder(filtered[i].rule.Action) < permissionActionOrder(filtered[j].rule.Action)
	})

	removeIdx := -1
	dims := chrome.BorderSurface(gtx, uikit.ShapeLarge, chrome.Colors.SurfaceContainer, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.78), 1, func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		children := make([]layout.FlexChild, 0, len(filtered)+2)
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return permissionCardHeader(gtx, chrome, "Active rules (sorted by precedence)", func(gtx layout.Context) layout.Dimensions {
				return permissionNeutralBadge(gtx, chrome, fmt.Sprintf("%d rule%s", len(filtered), pluralS(len(filtered))))
			})
		}))
		if len(filtered) == 0 {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutSettingsCardDivider(gtx, chrome) }))
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 22, Bottom: 22, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					hasFilter := query != "" || p.effectFilter != "all"
					msg := "No permission rules yet. Use + New rule to override the default mode."
					if hasFilter {
						msg = "No rules match your current search or filter."
					}
					items := []layout.FlexChild{
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, msg, uikit.TextLabelSmall, font.Normal, chrome.Colors.OnSurfaceVariant, 2)
						}),
					}
					if hasFilter {
						items = append(items, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layoutSettingsActionButton(gtx, chrome, &p.clearFilterButton, "Clear filters", true, 28, settingsActionSecondary, func() {
									p.ruleSearchEditor.SetText("")
									p.effectFilter = "all"
								})
							})
						}))
					}
					return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx, items...)
				})
			}))
		}
		for _, item := range filtered {
			item := item
			rule := item.rule
			key := fmt.Sprintf("%d:%s:%s:%s:%s", item.index, rule.Action, rule.Tool, rule.Pattern, rule.PatternMode)
			liveKeys[key] = struct{}{}
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutSettingsCardDivider(gtx, chrome) }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 9, Bottom: 9, Left: 14, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return permissionEffectBadge(gtx, chrome, titleAction(rule.Action), rule.Action)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										gtx.Constraints.Min.X = gtx.Dp(80)
										gtx.Constraints.Max.X = gtx.Dp(80)
										return monoPermissionLabel(gtx, chrome, rule.Tool, uikit.TextLabelSmall, chrome.Colors.OnSurface, 1)
									})
								}),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										pat := strings.TrimSpace(rule.Pattern)
										if pat == "" {
											pat = "*"
										}
										return monoPermissionLabel(gtx, chrome, pat, uikit.TextLabelSmall, chrome.Colors.OnSurface, 1)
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
									if enabled && removeIdx < 0 && btn.Clicked(gtx) {
										removeIdx = item.index
									}
									return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return layoutSettingsIconButton(gtx, chrome, btn, uikit.IconTrash, unit.Dp(26), "Remove permission rule", enabled)
									})
								}),
							)
						})
					}),
				)
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
	if removeIdx >= 0 && removeIdx < len(p.draft.Rules) {
		removed := p.draft.Rules[removeIdx]
		idx := removeIdx
		p.draft.Rules = append(p.draft.Rules[:removeIdx], p.draft.Rules[removeIdx+1:]...)
		p.pushUndo(fmt.Sprintf("Removed %s rule: %s · %s", strings.ToUpper(removed.Action), removed.Tool, removed.Pattern), func() {
			pos := min(idx, len(p.draft.Rules))
			p.draft.Rules = append(p.draft.Rules[:pos], append([]PermissionRuleItem{removed}, p.draft.Rules[pos:]...)...)
			p.markDirty()
		})
		p.markDirty()
	}
	for key := range p.RuleRemoveButtons {
		if _, ok := liveKeys[key]; !ok {
			delete(p.RuleRemoveButtons, key)
		}
	}
	return dims
}

func (c *Component) layoutNewActionSegment(gtx layout.Context, chrome Chrome) layout.Dimensions {
	p := &c.permissions
	actions := []struct{ value, label string }{{"deny", "Deny"}, {"ask", "Ask"}, {"allow", "Allow"}}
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
									return chrome.Label(gtx, action.label, unit.Sp(11), font.SemiBold, fg, 1)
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

func (c *Component) addPermissionRule() bool {
	p := &c.permissions
	tool := strings.ToLower(strings.TrimSpace(p.NewToolEditor.Text()))
	if tool == "" {
		tool = "any"
	}
	if !validPermissionTool(tool) {
		msg := "Unknown permission tool " + tool
		p.ruleFieldError = msg
		p.localError = msg
		return false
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
	p.NewAction = "deny"
	p.ruleFieldError = ""
	p.markDirty()
	return true
}

func validPermissionTool(tool string) bool {
	switch tool {
	case "any", "read", "edit", "bash", "grep", "git", "mcp", "web", "task", "agent", "compute", "question":
		return true
	default:
		return false
	}
}

func (c *Component) layoutSafetySubTab(gtx layout.Context, chrome Chrome, input PermissionsInput, compact bool) layout.Dimensions {
	enabled := !input.Unsupported
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutProtectedPathsCard(gtx, chrome, enabled)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.layoutApprovalBehaviorCard(gtx, chrome, enabled)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return c.layoutResetDangerZone(gtx, chrome, enabled, compact)
			})
		}),
	)
}

func (c *Component) layoutProtectedPathsCard(gtx layout.Context, chrome Chrome, enabled bool) layout.Dimensions {
	p := &c.permissions
	return permissionCard(gtx, chrome, func(children *[]layout.FlexChild) {
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return permissionCardHeader(gtx, chrome, "Protected paths", func(gtx layout.Context) layout.Dimensions {
				return permissionEffectBadge(gtx, chrome, "Fail-closed", "deny")
			})
		}))
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutSettingsCardDivider(gtx, chrome) }))
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 12, Bottom: 12, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				rows := []layout.FlexChild{
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, "Workspace-relative paths and globs rejected across read, grep, find, and edit tools — even with Always Approve or a session grant.", unit.Sp(11.5), font.Normal, chrome.Colors.OnSurfaceVariant, 2)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return layoutSettingsEditor(gtx, chrome, "", "Add glob, e.g. .env* or certs/**", &p.ProtectedEditor, enabled, 32, "")
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return layoutSettingsActionButton(gtx, chrome, &p.ProtectedAddButton, "+ Add path", enabled, 32, settingsActionSecondary, func() {
											if c.addProtectedPath() {
												p.ProtectedEditor.SetText("")
												p.ShowAddProtected = false
											}
										})
									})
								}),
							)
						})
					}),
				}
				if p.pathFieldError != "" {
					rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return inlineWarningText(gtx, chrome, p.pathFieldError)
						})
					}))
				}
				rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return c.layoutProtectedPathChips(gtx, chrome, enabled)
					})
				}))
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
			})
		}))
	})
}

func (c *Component) layoutProtectedPathChips(gtx layout.Context, chrome Chrome, enabled bool) layout.Dimensions {
	p := &c.permissions
	if len(p.draft.ProtectedPaths) == 0 {
		clear(p.ProtectedRemoveButtons)
		return chrome.Label(gtx, "No protected paths configured.", unit.Sp(11.5), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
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
		pathVal := p.draft.ProtectedPaths[index]
		live[pathVal] = struct{}{}
		btn := p.protectedRemoveButton(pathVal)
		if enabled && removeIndex < 0 && btn.Clicked(gtx) {
			removeIndex = index
		}
		chipGtx := gtx
		chipGtx.Constraints.Min = image.Point{}
		macro := op.Record(chipGtx.Ops)
		dims := uikit.Inset{Right: 6, Bottom: 6}.Layout(chipGtx, func(gtx layout.Context) layout.Dimensions {
			return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.BorderSurface(gtx, uikit.ShapeFull, chrome.Colors.Surface, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.8), 1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 4, Bottom: 4, Left: 9, Right: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return monoPermissionLabel(gtx, chrome, pathVal, unit.Sp(11), chrome.Colors.OnSurface, 1)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if chrome.ActionIcon == nil {
									return layout.Dimensions{}
								}
								return uikit.Inset{Left: 5}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.ActionIcon(gtx, uikit.IconClose, 10, chrome.Colors.OnSurfaceVariant)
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
		removed := p.draft.ProtectedPaths[removeIndex]
		idx := removeIndex
		p.draft.ProtectedPaths = append(p.draft.ProtectedPaths[:removeIndex], p.draft.ProtectedPaths[removeIndex+1:]...)
		p.pushUndo("Removed protected path: "+removed, func() {
			pos := min(idx, len(p.draft.ProtectedPaths))
			p.draft.ProtectedPaths = append(p.draft.ProtectedPaths[:pos], append([]string{removed}, p.draft.ProtectedPaths[pos:]...)...)
			p.markDirty()
		})
		p.markDirty()
	}
	for key := range p.ProtectedRemoveButtons {
		if _, ok := live[key]; !ok {
			delete(p.ProtectedRemoveButtons, key)
		}
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}

func (c *Component) addProtectedPath() bool {
	p := &c.permissions
	raw := strings.TrimSpace(p.ProtectedEditor.Text())
	fail := func(msg string) bool {
		p.pathFieldError = msg
		p.localError = msg
		return false
	}
	if raw == "" {
		return fail("Protected path is required")
	}
	if strings.HasPrefix(raw, "~/") || filepath.IsAbs(raw) || strings.HasPrefix(raw, "/") || strings.Contains(raw, "..") {
		return fail("Protected path must be workspace-relative without .. traversal")
	}
	for _, existing := range p.draft.ProtectedPaths {
		if existing == raw {
			return fail("Protected path already exists")
		}
	}
	p.draft.ProtectedPaths = append(p.draft.ProtectedPaths, raw)
	p.pathFieldError = ""
	p.markDirty()
	return true
}

func (c *Component) layoutApprovalBehaviorCard(gtx layout.Context, chrome Chrome, enabled bool) layout.Dimensions {
	p := &c.permissions
	return permissionCard(gtx, chrome, func(children *[]layout.FlexChild) {
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return permissionCardHeader(gtx, chrome, "Approval behavior", func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, "Local runtime", unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
			})
		}))
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutSettingsCardDivider(gtx, chrome) }))
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutPermissionSwitchRow(gtx, chrome, "Outside workspace writes", "Security boundary", "ask", "Always ask before creating or editing files outside authorized project folders.", "outside_workspace_writes", p.draft.Approval.OutsideWorkspaceWrites, enabled, func(next bool) {
				p.draft.Approval.OutsideWorkspaceWrites = next
				p.markDirty()
			})
		}))
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutSettingsCardDivider(gtx, chrome) }))
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutPermissionSwitchRow(gtx, chrome, "Interactive review", "Workflow", "", "Show permission requests inline inside the conversation and in the approval inbox.", "interactive_review", p.draft.Approval.InteractiveReview, enabled, func(next bool) {
				p.draft.Approval.InteractiveReview = next
				p.markDirty()
			})
		}))
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutSettingsCardDivider(gtx, chrome) }))
		*children = append(*children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutPermissionSwitchRow(gtx, chrome, "Session grants", "Convenience", "", "Reuse normal-risk, read-only approvals with matching normalized arguments in this session.", "session_grants", p.draft.Approval.SessionGrants, enabled, func(next bool) {
				p.draft.Approval.SessionGrants = next
				p.markDirty()
			})
		}))
	})
}

func (c *Component) layoutResetDangerZone(gtx layout.Context, chrome Chrome, enabled, compact bool) layout.Dimensions {
	p := &c.permissions
	bg := uikit.InterpolateColor(chrome.Colors.SurfaceContainer, chrome.Colors.ErrorContainer, 0.14)
	border := uikit.WithAlpha(chrome.Colors.OnErrorContainer, 0.35)
	if p.confirmReset {
		bg = uikit.InterpolateColor(chrome.Colors.SurfaceContainer, chrome.Colors.ErrorContainer, 0.28)
		border = uikit.WithAlpha(chrome.Colors.OnErrorContainer, 0.65)
	}
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, bg, border, 1, func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		return uikit.Inset{Top: 12, Bottom: 12, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if p.confirmReset {
				msg := func(gtx layout.Context) layout.Dimensions {
					return inlineWarningText(gtx, chrome, "Replace all local rules and protected paths with defaults?")
				}
				btns := func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layoutSettingsActionButton(gtx, chrome, &p.resetCancelButton, "Cancel", true, 28, settingsActionSecondary, func() {
								p.confirmReset = false
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layoutSettingsActionButton(gtx, chrome, &p.resetConfirmButton, "Confirm reset", enabled, 28, settingsActionDangerSolid, func() {
									p.confirmReset = false
									p.draft = PermissionsDraft{
										Mode:          "ask",
										DefaultAction: "ask",
										ProtectedPaths: []string{
											".git/**", "secrets/**", "*.pem",
										},
										Approval: PermissionApprovalInput{
											SessionGrants: true, InteractiveReview: true, OutsideWorkspaceWrites: true,
										},
									}
									p.clearUndo()
									p.markDirty()
								})
							})
						}),
					)
				}
				if compact {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(msg),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.Inset{Top: 8}.Layout(gtx, btns) }),
					)
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, msg),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.Inset{Left: 10}.Layout(gtx, btns) }),
				)
			}
			textBlock := func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, "Reset policy to defaults", uikit.TextLabelMedium, font.SemiBold, chrome.Colors.OnErrorContainer, 1)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "Restores Ask mode, clears custom rules, and resets protected paths. Save to apply.", unit.Sp(11.5), font.Normal, chrome.Colors.OnSurfaceVariant, 2)
						})
					}),
				)
			}
			btn := func(gtx layout.Context) layout.Dimensions {
				return layoutSettingsActionButton(gtx, chrome, &p.resetAskButton, "Reset policy", enabled, 28, settingsActionDanger, func() {
					p.confirmReset = true
				})
			}
			if compact {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(textBlock),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.Inset{Top: 8}.Layout(gtx, btn) }),
				)
			}
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, textBlock),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions { return uikit.Inset{Left: 10}.Layout(gtx, btn) }),
			)
		})
	})
}

func (c *Component) layoutPermissionsUndoBar(gtx layout.Context, chrome Chrome) layout.Dimensions {
	p := &c.permissions
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(chrome.Divider),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return chrome.RoundedSurface(gtx, uikit.ShapeNone, chrome.Colors.SurfaceContainerHigh, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 7, Bottom: 7, Left: 20, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							if chrome.ActionIcon == nil {
								return layout.Dimensions{}
							}
							return chrome.ActionIcon(gtx, uikit.IconInfo, 13, chrome.Colors.Primary)
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 7, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, p.undoMsg, unit.Sp(11.5), font.Medium, chrome.Colors.OnSurface, 1)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layoutSettingsActionButton(gtx, chrome, &p.undoButton, "Undo", true, 26, settingsActionSecondary, func() {
								fn := p.undoFn
								p.clearUndo()
								if fn != nil {
									fn()
								}
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return layoutSettingsActionButton(gtx, chrome, &p.undoDismissButton, "Dismiss", true, 26, settingsActionGhost, func() {
									p.clearUndo()
								})
							})
						}),
					)
				})
			})
		}),
	)
}

func inlineWarningText(gtx layout.Context, chrome Chrome, msg string) layout.Dimensions {
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if chrome.ActionIcon == nil {
				return layout.Dimensions{}
			}
			return chrome.ActionIcon(gtx, uikit.IconWarning, 12, chrome.Colors.OnErrorContainer)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, msg, unit.Sp(11.5), font.Medium, chrome.Colors.OnErrorContainer, 2)
			})
		}),
	)
}

func permissionCard(gtx layout.Context, chrome Chrome, build func(children *[]layout.FlexChild)) layout.Dimensions {
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, chrome.Colors.SurfaceContainer, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.78), 1, func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		children := make([]layout.FlexChild, 0, 8)
		build(&children)
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
}

func permissionCardHeader(gtx layout.Context, chrome Chrome, title string, trailing func(layout.Context) layout.Dimensions) layout.Dimensions {
	return uikit.Inset{Top: 10, Bottom: 10, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		children := []layout.FlexChild{
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, title, uikit.TextLabelMedium, font.SemiBold, chrome.Colors.OnSurface, 1)
			}),
		}
		if trailing != nil {
			children = append(children, layout.Rigid(trailing))
		}
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
	})
}

func (c *Component) layoutPermissionSwitchRow(gtx layout.Context, chrome Chrome, title, riskBadge, riskAction, desc, key string, value, enabled bool, onChange func(bool)) layout.Dimensions {
	p := &c.permissions
	btn := p.switchButton(key)
	if enabled && btn.Clicked(gtx) && onChange != nil {
		onChange(!value)
	}
	return uikit.Inset{Top: 10, Bottom: 10, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						titleRow := []layout.FlexChild{
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return chrome.Label(gtx, title, uikit.TextLabelMedium, font.Medium, chrome.Colors.OnSurface, 1)
							}),
						}
						if riskBadge != "" {
							titleRow = append(titleRow, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									if riskAction != "" {
										return permissionEffectBadge(gtx, chrome, riskBadge, riskAction)
									}
									return permissionNeutralBadge(gtx, chrome, riskBadge)
								})
							}))
						}
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, titleRow...)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, desc, unit.Sp(11.5), font.Normal, chrome.Colors.OnSurfaceVariant, 2)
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
	width, height := gtx.Dp(36), gtx.Dp(20)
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
		layout.Rigid(func(gtx layout.Context) layout.Dimensions { return layoutSettingsCardDivider(gtx, chrome) }),
	}
	if errorText != "" {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 6, Bottom: 0, Left: 20, Right: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return inlineWarningText(gtx, chrome, errorText)
			})
		}))
	}
	status := func(gtx layout.Context) layout.Dimensions {
		switch {
		case saving:
			return chrome.Label(gtx, "Saving permission settings…", unit.Sp(11.5), font.Medium, chrome.Colors.OnSurfaceVariant, 2)
		case p.dirty || hasPending:
			text := "Unsaved changes · Applies to new local tool calls."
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
						return chrome.Label(gtx, text, unit.Sp(11.5), font.Medium, chrome.Colors.OnWarningContainer, 2)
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
						return chrome.Label(gtx, "Saved · Changes apply to new local tool calls.", unit.Sp(11.5), font.Medium, chrome.Colors.OnSuccessContainer, 2)
					})
				}),
			)
		case input.Unsupported:
			return chrome.Label(gtx, "Read-only: runtime does not support editing permissions.", unit.Sp(11.5), font.Medium, chrome.Colors.OnWarningContainer, 2)
		case input.Loading:
			return chrome.Label(gtx, "Loading permission settings…", unit.Sp(11.5), font.Normal, chrome.Colors.OnSurfaceVariant, 2)
		default:
			return chrome.Label(gtx, "No unsaved changes · Applies to new local tool calls.", unit.Sp(11.5), font.Normal, chrome.Colors.OnSurfaceVariant, 2)
		}
	}
	children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 9, Bottom: 9, Left: 20, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if gtx.Constraints.Max.X > 0 {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
			}
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Right: 10}.Layout(gtx, status)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layoutSettingsActionButton(gtx, chrome, &p.CancelButton, "Discard changes", canCancel, 30, settingsActionGhost, func() {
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
				return chrome.Label(gtx, label, unit.Sp(10.5), font.SemiBold, permissionActionFg(chrome, action), 1)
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
				return chrome.Label(gtx, label, unit.Sp(10.5), font.SemiBold, chrome.Colors.OnSurfaceVariant, 1)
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
