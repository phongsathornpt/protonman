//go:build desktop || desktop_gio

// Package uikit holds the design tokens and layout primitives shared by every
// Gio desktop component package.
//
// It is a leaf: it must not import any other component package, the shell, or
// any internal project package. Components embed uikit.Chrome for the common
// visual surface and declare only their own extras alongside it, so a change to
// a shape, text size, or primitive implementation lands in exactly one place.
package uikit

import (
	"image/color"

	"gioui.org/layout"
	"gioui.org/unit"
)

// Shape tokens. Corner radii are the only radius vocabulary the desktop uses.
// Assignment rule:
//   - ShapeSmall: inline badges, compact row/icon actions
//   - ShapeMedium: inputs, buttons, sidebar rows, popover panels
//   - ShapeExtraLarge: cards and modals
//   - ShapeComposer: the composer outer chrome
//   - ShapeComposerInner: the composer inner surface (concentric with the outer ring)
//   - ShapeFull: interactive chips/pills and circular elements
const (
	ShapeNone          unit.Dp = 0
	ShapeSmall         unit.Dp = 6
	ShapeMedium        unit.Dp = 8
	ShapeLarge         unit.Dp = 12
	ShapeExtraLarge    unit.Dp = 16
	ShapeComposer      unit.Dp = 20
	ShapeComposerInner unit.Dp = 17
	ShapeFull          unit.Dp = 9999
)

// Layout tokens. Widths that more than one desktop package constrains against
// live here, so the sidebar, inspector dock decision, and conversation
// centering cannot silently disagree about the window geometry.
const (
	// SidebarWidth is the default sidebar allocation.
	SidebarWidth unit.Dp = 236
	// SidebarMinWidth is the narrowest interactive sidebar allocation.
	SidebarMinWidth unit.Dp = 180
	// SidebarMaxWidth is the widest sidebar allocation a user can drag to.
	SidebarMaxWidth unit.Dp = 360
	// SidebarWidthCompact is the sidebar allocation on narrow windows.
	SidebarWidthCompact unit.Dp = 220
	// SidebarCompactBreakpoint is the window width below which the sidebar
	// compacts.
	SidebarCompactBreakpoint unit.Dp = 900
	// ConversationContentMaxWidth caps centered conversation content
	// (banner, permission/question panels, composer).
	ConversationContentMaxWidth unit.Dp = 960
	// ConversationMinWidth is the minimum conversation-pane width that keeps
	// text usable when the inspector is docked.
	ConversationMinWidth unit.Dp = 420
	// InspectorMinWidth is the minimum inspector allocation when docked.
	InspectorMinWidth unit.Dp = 280
	// InspectorMaxWidth is the widest docked inspector allocation the user
	// can drag to.
	InspectorMaxWidth unit.Dp = 640
	// PaneResizerHitWidth is the invisible drag target centered on a pane
	// divider.
	PaneResizerHitWidth unit.Dp = 10
	// InspectorDividerWidth is the 1dp divider between the conversation pane
	// and the docked inspector. Docked is the divider between the sidebar and
	// the main pane.
	InspectorDividerWidth unit.Dp = 1
	// TimelineTextMaxWidth caps centered transcript text.
	TimelineTextMaxWidth unit.Dp = 820
	// ComposerMaxWidth caps the centered chatbox just beyond the transcript
	// column, matching Antigravity's aligned chat column rather than spanning
	// the entire conversation pane on wide windows.
	ComposerMaxWidth unit.Dp = 820
	// CenteredCardMaxWidth caps the empty-session centered card.
	CenteredCardMaxWidth unit.Dp = 680
	// EmptyStateMaxWidth caps the starter empty-state column.
	EmptyStateMaxWidth unit.Dp = 660
	// UserBubbleMaxWidth caps user message bubbles.
	UserBubbleMaxWidth unit.Dp = 680
	// UserBubbleMinWidth is the floor below which the bubble takes the full width.
	UserBubbleMinWidth unit.Dp = 260
)

// Text tokens, following the Material type scale names the desktop mirrors.
// LabelSmall stays at 12sp: it is the floor for readable metadata on desktop.
const (
	TextDisplaySmall  unit.Sp = 30
	TextHeadlineSmall unit.Sp = 20
	TextTitleLarge    unit.Sp = 18
	TextTitleMedium   unit.Sp = 16
	TextTitleSmall    unit.Sp = 14
	TextBodyLarge     unit.Sp = 16
	TextBodyMedium    unit.Sp = 14
	// TextChatBody is the transcript response size, slightly larger than the
	// dense desktop chrome labels to match Antigravity's chat hierarchy.
	TextChatBody    unit.Sp = 14
	TextBodySmall   unit.Sp = 12
	TextLabelLarge  unit.Sp = 14
	TextLabelMedium unit.Sp = 13
	TextLabelSmall  unit.Sp = 12
)

// Inset applies padding and relaxes the minimum constraints so padded content
// still fits inside a fixed allocation. Gio's layout.Inset only insets the
// maximum, which collapses nested flexible children, so components share this
// variant instead of reimplementing it.
type Inset layout.Inset

// Layout applies the inset and returns the resulting dimensions.
func (in Inset) Layout(gtx layout.Context, content layout.Widget) layout.Dimensions {
	left, right := gtx.Dp(in.Left), gtx.Dp(in.Right)
	top, bottom := gtx.Dp(in.Top), gtx.Dp(in.Bottom)
	gtx.Constraints.Min.X = max(0, gtx.Constraints.Min.X-left-right)
	gtx.Constraints.Min.Y = max(0, gtx.Constraints.Min.Y-top-bottom)
	return layout.Inset(in).Layout(gtx, content)
}

// UniformInset builds an Inset with the same padding on all four edges.
func UniformInset(padding unit.Dp) Inset {
	return Inset{Top: padding, Right: padding, Bottom: padding, Left: padding}
}

// InterpolateColor blends two NRGBA colors by factor t in [0.0, 1.0].
func InterpolateColor(c1, c2 color.NRGBA, t float32) color.NRGBA {
	if t <= 0 {
		return c1
	}
	if t >= 1 {
		return c2
	}
	inv := 1 - t
	return color.NRGBA{
		R: uint8(float32(c1.R)*inv + float32(c2.R)*t + 0.5),
		G: uint8(float32(c1.G)*inv + float32(c2.G)*t + 0.5),
		B: uint8(float32(c1.B)*inv + float32(c2.B)*t + 0.5),
		A: uint8(float32(c1.A)*inv + float32(c2.A)*t + 0.5),
	}
}

// Darken blends c toward black by amount in [0.0, 1.0] while preserving alpha.
// It gives pressed/active controls a tactile tint in both light and dark themes.
func Darken(c color.NRGBA, amount float32) color.NRGBA {
	return InterpolateColor(c, color.NRGBA{A: c.A}, amount)
}

// WithAlpha returns c with its alpha channel multiplied by factor in [0.0, 1.0].
func WithAlpha(c color.NRGBA, factor float32) color.NRGBA {
	if factor <= 0 {
		return color.NRGBA{R: c.R, G: c.G, B: c.B, A: 0}
	}
	if factor >= 1 {
		return c
	}
	c.A = uint8(float32(c.A)*factor + 0.5)
	return c
}

// EaseOutCubic implements f(t) = 1 - (1-t)^3 for smooth, snappy deceleration.
func EaseOutCubic(t float32) float32 {
	if t <= 0 {
		return 0
	}
	if t >= 1 {
		return 1
	}
	d := 1 - t
	return 1 - d*d*d
}
