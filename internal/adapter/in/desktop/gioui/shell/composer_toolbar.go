//go:build desktop || desktop_gio

package shell

import (
	"fmt"
	"image/color"
	"strings"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

type composerToolbarStyle struct {
	modelLimit     int
	modelPrefix    bool
	reasoningLabel string
	modeLabel      string
	skillsMinimal  bool
	padding        unit.Dp
	gap            unit.Dp
	iconSize       unit.Dp
	iconInset      unit.Dp
}

func selectComposerToolbarStyle(budget unit.Dp) composerToolbarStyle {
	switch {
	case budget >= 520:
		return composerToolbarStyle{
			modelLimit: 24, modelPrefix: true,
			reasoningLabel: "Reasoning: ", modeLabel: "Mode: ",
			padding: 8, gap: 8, iconSize: 11, iconInset: 5,
		}
	case budget >= 420:
		return composerToolbarStyle{
			modelLimit: 22, modelPrefix: true,
			reasoningLabel: "Effort: ", modeLabel: "Mode: ",
			padding: 7, gap: 7, iconSize: 11, iconInset: 5,
		}
	case budget >= 320:
		return composerToolbarStyle{
			modelLimit: 16, modelPrefix: false,
			reasoningLabel: "Effort: ", modeLabel: "",
			padding: 6, gap: 4, iconSize: 9, iconInset: 3,
		}
	case budget >= 295:
		return composerToolbarStyle{
			modelLimit: 12, modelPrefix: false,
			reasoningLabel: "", modeLabel: "",
			padding: 5, gap: 3, iconSize: 9, iconInset: 3,
		}
	case budget >= 250:
		return composerToolbarStyle{
			modelLimit: 9, modelPrefix: false,
			reasoningLabel: "", modeLabel: "",
			padding: 5, gap: 3, iconSize: 9, iconInset: 3,
		}
	default:
		return composerToolbarStyle{
			modelLimit: 6, modelPrefix: false,
			reasoningLabel: "", modeLabel: "", skillsMinimal: true,
			padding: 3, gap: 2, iconSize: 8, iconInset: 2,
		}
	}
}

type composerOptionChip struct {
	button       *widget.Clickable
	prefix       string
	label        string
	tooltip      string
	background   color.NRGBA
	foreground   color.NRGBA
	leadingIcon  uikit.IconKind
	leadingColor color.NRGBA
	hasLeading   bool
	ghost        bool
	active       bool
	enabled      bool
	style        composerToolbarStyle
	onClick      func(layout.Context)
}

func (s *Shell) layoutComposerOptionChip(gtx layout.Context, cfg composerOptionChip) layout.Dimensions {
	if cfg.enabled && cfg.button.Clicked(gtx) && cfg.onClick != nil {
		cfg.onClick(gtx)
	}
	bg := cfg.background
	fg := cfg.foreground
	if cfg.ghost {
		bg = color.NRGBA{}
		switch {
		case cfg.active:
			bg = s.theme.Colors.SurfaceContainerHigh
			fg = s.theme.Colors.OnSurface
		case !cfg.enabled:
			fg = s.theme.Colors.OutlineVariant
		case cfg.button.Pressed():
			bg = s.theme.Colors.SurfaceContainerHighest
		case cfg.button.Hovered():
			bg = s.theme.Colors.SurfaceContainerHigh
		}
	} else {
		switch {
		case cfg.active:
			bg = s.theme.Colors.PrimaryContainer
			fg = s.theme.Colors.OnPrimaryContainer
		case !cfg.enabled:
			fg = s.theme.Colors.OutlineVariant
		case cfg.button.Pressed():
			bg = uikit.Darken(bg, 0.12)
		case cfg.button.Hovered():
			bg = s.theme.Colors.SurfaceContainerHighest
			fg = s.theme.Colors.OnSurface
		}
	}
	chevron := uikit.KindChevronDown
	if cfg.active {
		chevron = uikit.KindChevronUp
	}
	chipGtx := gtx
	if !cfg.enabled {
		chipGtx = chipGtx.Disabled()
	}
	iconSize := cfg.style.iconSize
	if iconSize <= 0 {
		iconSize = 10
	}
	iconInset := cfg.style.iconInset
	if iconInset <= 0 {
		iconInset = 4
	}
	padding := cfg.style.padding
	if padding <= 0 {
		padding = 8
	}
	gap := cfg.style.gap
	if gap <= 0 {
		gap = 6
	}
	return uikit.Inset{Right: gap}.Layout(chipGtx, func(gtx layout.Context) layout.Dimensions {
		return cfg.button.Layout(chipGtx, func(gtx layout.Context) layout.Dimensions {
			semantic.Button.Add(gtx.Ops)
			semantic.EnabledOp(cfg.enabled).Add(gtx.Ops)
			semantic.DescriptionOp(cfg.tooltip).Add(gtx.Ops)
			prefixFG := fg
			if cfg.enabled && !cfg.active && bg.A > 0 {
				prefixFG = uikit.InterpolateColor(fg, bg, 0.34)
			}
			content := func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 3, Bottom: 3, Left: padding, Right: padding}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					children := make([]layout.FlexChild, 0, 4)
					if cfg.hasLeading {
						leadingColor := cfg.leadingColor
						if !cfg.enabled || leadingColor.A == 0 {
							leadingColor = fg
						}
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return uikit.LayoutActionIcon(gtx, cfg.leadingIcon, 15, leadingColor)
							})
						}))
					}
					if cfg.prefix != "" {
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return s.layoutLabel(gtx, cfg.prefix, textLabelMedium, font.Normal, prefixFG, 1)
						}))
						if cfg.label != "" {
							children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return s.layoutLabel(gtx, cfg.label, textLabelMedium, font.Normal, fg, 1)
								})
							}))
						}
					} else {
						children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return s.layoutLabel(gtx, cfg.label, textLabelMedium, font.Normal, fg, 1)
						}))
					}
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: iconInset}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return uikit.LayoutActionIcon(gtx, chevron, iconSize, fg)
						})
					}))
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
				})
			}
			var dims layout.Dimensions
			if bg.A > 0 {
				dims = s.roundedSurface(gtx, shapeFull, bg, content)
			} else {
				dims = content(gtx)
			}
			if cfg.active && !cfg.ghost {
				widget.Border{Color: s.theme.Colors.Primary, CornerRadius: shapeFull, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{Size: dims.Size}
				})
			}
			return dims
		})
	})
}

func (s *Shell) layoutComposerContextChips(gtx layout.Context, session desktopstate.SessionState, snapshot controller.Snapshot, enabled, compact bool) layout.Dimensions {
	reserve := gtx.Dp(118)
	if compact {
		reserve = gtx.Dp(72)
	}
	budget := gtx.Constraints.Max.X - reserve
	if budget < 0 {
		budget = 0
	}
	style := selectComposerToolbarStyle(gtx.Metric.PxToDp(budget))

	agentID := strings.TrimSpace(session.AgentID)
	if agentID == "" {
		agentID = strings.TrimSpace(snapshot.State.ActiveAgentID)
	}
	if agentID == "" {
		agentID = controller.ProtonmanAgentID
	}
	model := strings.TrimSpace(session.Runtime.Model)
	if model == "" && snapshot.AgentDefaultModels != nil {
		model = strings.TrimSpace(snapshot.AgentDefaultModels[agentID])
	}
	if model == "" {
		model = "default"
	}
	reasoning := strings.TrimSpace(session.Runtime.Reasoning)
	if reasoning == "" {
		reasoning = "auto"
	}
	mode := strings.TrimSpace(session.Runtime.PermissionMode)
	if mode == "" {
		mode = "ask"
	}
	displayMode := "Ask"
	switch mode {
	case "plan", "deny":
		displayMode = "Plan"
	case "always-approve", "auto":
		displayMode = "Always Approve"
	default:
		displayMode = strings.ToUpper(mode[:1]) + mode[1:]
	}

	modelLabel := compactInspectorText(model, style.modelLimit)
	modeFG := s.theme.Colors.OnSurfaceVariant
	switch mode {
	case "plan", "deny":
		modeFG = s.theme.Colors.Secondary
	case "always-approve", "auto":
		modeFG = s.theme.Colors.OnWarningContainer
	}

	semantic.DescriptionOp(fmt.Sprintf("Prompt options. Model: %s. Reasoning: %s. Mode: %s", model, reasoning, displayMode)).Add(gtx.Ops)
	widgets := s.runtimeComponent.Widgets()
	chips := make([]layout.FlexChild, 0, 4)
	chips = append(chips,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutComposerOptionChip(gtx, composerOptionChip{
				button: &widgets.ModelChipButton, label: modelLabel, tooltip: "Change model (Alt+M)",
				foreground: s.theme.Colors.Primary, ghost: true,
				hasLeading: true, leadingIcon: uikit.KindStar, leadingColor: s.theme.Colors.Primary,
				active: widgets.ModelPopoverVisible, enabled: enabled, style: style,
				onClick: func(ctx layout.Context) {
					if widgets.ModelPopoverVisible {
						s.closePopovers()
						ctx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
					} else {
						s.openModelPopover()
					}
					ctx.Execute(op.InvalidateCmd{})
				},
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutComposerOptionChip(gtx, composerOptionChip{
				button: &widgets.ReasoningChipButton, label: reasoning, tooltip: "Change reasoning effort (Alt+R)",
				foreground: s.theme.Colors.OnSurfaceVariant, ghost: true,
				active: widgets.ReasoningPopoverVisible, enabled: enabled, style: style,
				onClick: func(ctx layout.Context) {
					if widgets.ReasoningPopoverVisible {
						s.closePopovers()
					} else {
						s.openReasoningPopover()
					}
					ctx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
					ctx.Execute(op.InvalidateCmd{})
				},
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutComposerOptionChip(gtx, composerOptionChip{
				button: &widgets.PermissionModeChipButton, label: displayMode, tooltip: "Change permission mode (Alt+P)",
				foreground: modeFG, ghost: true,
				active: widgets.PermissionModePopoverVisible, enabled: enabled, style: style,
				onClick: func(ctx layout.Context) {
					if widgets.PermissionModePopoverVisible {
						s.closePopovers()
					} else {
						s.openPermissionModePopover()
					}
					ctx.Execute(key.FocusCmd{Tag: s.conversationUI.Editor()})
					ctx.Execute(op.InvalidateCmd{})
				},
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutComposerSkillChipWithStyle(gtx, session, enabled, style)
		}),
	)
	return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, chips...)
}

func (s *Shell) layoutComposerSkillChip(gtx layout.Context, session desktopstate.SessionState, enabled bool) layout.Dimensions {
	return s.layoutComposerSkillChipWithStyle(gtx, session, enabled, composerToolbarStyle{
		padding: 8, gap: 6, iconSize: 10, iconInset: 4,
	})
}

func (s *Shell) layoutComposerSkillChipWithStyle(gtx layout.Context, session desktopstate.SessionState, enabled bool, style composerToolbarStyle) layout.Dimensions {
	activeCount := 0
	for _, skill := range session.Skills {
		if skill.Active {
			activeCount++
		}
	}
	label := "Skills"
	if activeCount > 0 {
		label = fmt.Sprintf("Skills %d", activeCount)
	}
	if style.skillsMinimal {
		label = "Skills"
	}
	fg := s.theme.Colors.OnSurfaceVariant
	if activeCount > 0 {
		fg = s.theme.Colors.OnSurface
	}
	return s.layoutComposerOptionChip(gtx, composerOptionChip{
		button: &s.skillChipButton, label: label, tooltip: fmt.Sprintf("Choose skills (%d active)", activeCount),
		foreground: fg, ghost: true, active: s.skillPopoverVisible, enabled: enabled, style: style,
		onClick: func(ctx layout.Context) {
			s.toggleSkillPopover(session, enabled, ctx)
		},
	})
}
