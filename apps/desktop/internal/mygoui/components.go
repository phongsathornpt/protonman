//go:build desktop_mygo

package mygoui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func ghostIconBtn(st *appStore, iconID, label string, onClick func()) ui.Element {
	btn := ui.Row().
		Label(label).
		Role(ui.RoleButton).
		Style(s.Dynamic(func() s.Attr {
			tok := st.tokens.Get()
			return s.Of(
				s.Width(28), s.Height(28),
				s.Align(s.Center), s.Justify(s.Center),
				s.Radius(radiusSM),
				s.NoShrink(true),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(tok.SurfaceHigh)),
				s.Pressed(s.Background(tok.SurfaceHighest)),
			)
		})).
		Tooltip(label).
		OnClick(onClick)
	btn.Children(func() {
		ui.Dynamic(func() {
			icon(iconID, 15, st.tokens.Get().Muted)
		})
	})
	return btn
}

func pillButton(st *appStore, label string, active bool, onClick func()) ui.Element {
	btn := ui.Row().
		Label(label).
		Role(ui.RoleButton).
		Style(s.Dynamic(func() s.Attr {
			tok := st.tokens.Get()
			bg := tok.SurfaceContainer
			fg := tok.Muted
			border := tok.OutlineVar
			if active {
				bg = tok.PrimaryContainer
				fg = tok.OnPrimaryContainer
				border = tok.Primary
			}
			return s.Of(
				s.Padding(4, 10),
				s.Radius(radiusSM),
				s.BorderWidth(1),
				s.BorderColor(border),
				s.Background(bg),
				s.TextColor(fg),
				s.FontSize(11.5),
				s.FontWeight(s.Medium),
				s.Align(s.Center),
				s.Gap(5),
				s.NoShrink(true),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(tok.SurfaceHigh)),
			)
		})).
		OnClick(onClick)
	btn.Children(func() {
		ui.Text(label).Style(s.NoWrap(true))
	})
	return btn
}

func actionButton(st *appStore, label, tone string, onClick func()) ui.Element {
	return actionButtonOpts(st, label, tone, false, false, onClick)
}

func actionButtonOpts(st *appStore, label, tone string, disabled, loading bool, onClick func()) ui.Element {
	isDisabled := disabled || loading
	btn := ui.Row().
		Label(label).
		Role(ui.RoleButton).
		Disabled(isDisabled).
		Style(s.Dynamic(func() s.Attr {
			tok := st.tokens.Get()
			bg := tok.SurfaceHigh
			hoverBG := tok.SurfaceHighest
			fg := tok.FG
			border := tok.OutlineVar
			switch tone {
			case "primary":
				bg = tok.Primary
				hoverBG = colorMix(tok.Primary, tok.FG, 0.14)
				fg = tok.OnPrimary
				border = tok.Primary
			case "danger":
				bg = tok.DangerContainer
				hoverBG = tok.DangerContainer
				fg = tok.Danger
				border = tok.Danger
			case "ghost":
				bg = s.Transparent
				hoverBG = tok.SurfaceHigh
				fg = tok.Muted
				border = s.Transparent
			case "link":
				bg = s.Transparent
				hoverBG = s.Transparent
				fg = tok.Primary
				border = s.Transparent
			}
			cur := s.CursorPointer
			op := float32(1)
			if isDisabled {
				cur = s.CursorDefault
				op = 0.55
			}
			return s.Of(
				s.Padding(5, 11),
				s.Radius(radiusSM),
				s.BorderWidth(1),
				s.BorderColor(border),
				s.Background(bg),
				s.TextColor(fg),
				s.FontSize(12),
				s.FontWeight(s.Medium),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Gap(6),
				s.NoShrink(true),
				s.Opacity(op),
				s.Cursor(cur),
				s.Hover(s.Background(hoverBG), s.TextColor(fg)),
				s.Pressed(s.Opacity(0.84)),
			)
		})).
		OnClick(func() {
			if !isDisabled && onClick != nil {
				onClick()
			}
		})
	btn.Children(func() {
		if loading {
			ui.Spinner().Style(s.Width(11), s.Height(11), s.AlignSelf(s.Center))
		}
		ui.Text(label).Style(s.NoWrap(true))
	})
	return btn
}

func ghostLinkBtn(st *appStore, label string, onClick func()) ui.Element {
	btn := ui.Row().
		Label(label).
		Role(ui.RoleButton).
		Style(s.Dynamic(func() s.Attr {
			tok := st.tokens.Get()
			return s.Of(
				s.Padding(3, 6),
				s.Margin(0, 0, 0, -6),
				s.Radius(radiusSM),
				s.Background(s.Transparent),
				s.TextColor(tok.Muted),
				s.FontSize(12),
				s.FontWeight(s.Medium),
				s.Align(s.Center),
				s.NoShrink(true),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(tok.SurfaceHigh), s.TextColor(tok.FG)),
			)
		})).
		OnClick(onClick)
	btn.Children(func() {
		ui.Text(label).Style(s.NoWrap(true))
	})
	return btn
}

func roundIconBtn(st *appStore, iconID, label, tone string, onClick func()) ui.Element {
	btn := ui.Row().
		Label(label).
		Role(ui.RoleButton).
		Tooltip(label).
		Style(s.Dynamic(func() s.Attr {
			tok := st.tokens.Get()
			bg := tok.Primary
			border := tok.Primary
			switch tone {
			case "danger":
				bg = tok.Danger
				border = tok.Danger
			case "neutral":
				bg = tok.SurfaceHigh
				border = tok.OutlineVar
			}
			return s.Of(
				s.Width(30), s.Height(30),
				s.Radius(15),
				s.BorderWidth(1),
				s.BorderColor(border),
				s.Background(bg),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.NoShrink(true),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Opacity(0.9)),
				s.Pressed(s.Opacity(0.8)),
			)
		})).
		OnClick(onClick)
	btn.Children(func() {
		ui.Dynamic(func() {
			tok := st.tokens.Get()
			icColor := tok.OnPrimary
			if tone == "neutral" {
				icColor = tok.FG
			}
			icon(iconID, 14, icColor)
		})
	})
	return btn
}

func copyButton(st *appStore, text, label string) ui.Element {
	copied := ui.NewSignal(false)
	btn := ui.Row().
		Label(label).
		Role(ui.RoleButton).
		Tooltip(label).
		Style(s.Dynamic(func() s.Attr {
			tok := st.tokens.Get()
			return s.Of(
				s.Width(24), s.Height(24),
				s.Radius(radiusSM),
				s.Align(s.Center), s.Justify(s.Center),
				s.NoShrink(true),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(tok.SurfaceHigh)),
			)
		})).
		OnClick(func() {
			st.copyText(text, "")
			copied.Set(true)
		})
	btn.Children(func() {
		ui.Dynamic(func() {
			tok := st.tokens.Get()
			if copied.Get() {
				icon("i-check", 12, tok.Success)
			} else {
				icon("i-copy", 12, tok.Muted)
			}
		})
	})
	return btn
}

func kbdCap(st *appStore, key string) ui.Element {
	return ui.Box().Style(s.Dynamic(func() s.Attr {
		tok := st.tokens.Get()
		return s.Of(
			s.Padding(1, 5),
			s.Radius(4),
			s.Background(tok.SurfaceHigh),
			s.BorderWidth(1),
			s.BorderColor(tok.OutlineVar),
			s.NoShrink(true),
		)
	})).Children(func() {
		ui.Text(key).Style(s.Dynamic(func() s.Attr {
			return s.Of(s.FontSize(10), s.FontWeight(s.Medium), s.TextColor(st.tokens.Get().Faint), s.NoWrap(true))
		}))
	})
}

func badgePill(st *appStore, text, tone string) ui.Element {
	return ui.Box().Style(s.Dynamic(func() s.Attr {
		tok := st.tokens.Get()
		bg := tok.SurfaceHigh
		switch tone {
		case "accent", "mcp":
			bg = tok.PrimaryContainer
		case "ok", "allow", "low":
			bg = tok.SuccessContainer
		case "warn", "ask", "medium":
			bg = tok.WarnContainer
		case "danger", "deny", "high", "critical", "err":
			bg = tok.DangerContainer
		case "info":
			bg = tok.InfoContainer
		}
		return s.Of(
			s.Padding(2, 7),
			s.Radius(99),
			s.Background(bg),
			s.NoShrink(true),
		)
	})).Children(func() {
		ui.Text(text).Style(s.Dynamic(func() s.Attr {
			tok := st.tokens.Get()
			fg := tok.Muted
			switch tone {
			case "accent", "mcp":
				fg = tok.OnPrimaryContainer
			case "ok", "allow", "low":
				fg = tok.Success
			case "warn", "ask", "medium":
				fg = tok.Warn
			case "danger", "deny", "high", "critical", "err":
				fg = tok.Danger
			case "info":
				fg = tok.Info
			}
			return s.Of(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(fg), s.NoWrap(true))
		}))
	})
}

func statusDot(st *appStore, state string, size float32) ui.Element {
	return ui.Box().Style(s.Dynamic(func() s.Attr {
		tok := st.tokens.Get()
		return s.Of(
			s.Width(size), s.Height(size),
			s.Radius(size/2),
			s.Background(statusDotColor(tok, state)),
			s.NoShrink(true),
		)
	}))
}

func sectionLabel(st *appStore, text string) ui.Element {
	return ui.Text(text).Style(s.Dynamic(func() s.Attr {
		tok := st.tokens.Get()
		return s.Of(
			s.FontSize(10.5),
			s.FontWeight(s.Semibold),
			s.LetterSpacing(0.6),
			s.TextColor(tok.Faint),
			s.NoWrap(true),
		)
	}))
}

func hDivider(st *appStore) ui.Element {
	return ui.Box().Style(s.Dynamic(func() s.Attr {
		return s.Of(s.Width(s.Fill), s.Height(1), s.Background(st.tokens.Get().BorderSubtle), s.NoShrink(true))
	}))
}

func cardBox(st *appStore, fn func()) ui.Element {
	return ui.Column().Style(s.Dynamic(func() s.Attr {
		tok := st.tokens.Get()
		return s.Of(
			s.Width(s.Fill),
			s.Radius(radiusMD),
			s.Background(tok.SurfaceContainer),
			s.BorderWidth(1),
			s.BorderColor(tok.OutlineVar),
		)
	})).Children(fn)
}

func alertBanner(st *appStore, msg, tone string) ui.Element {
	return ui.Row().Role(ui.RoleAlert).Style(s.Dynamic(func() s.Attr {
		tok := st.tokens.Get()
		bg := tok.InfoContainer
		border := tok.Info
		switch tone {
		case "error", "danger":
			bg = tok.DangerContainer
			border = tok.Danger
		case "warn", "warning":
			bg = tok.WarnContainer
			border = tok.Warn
		case "success", "ok":
			bg = tok.SuccessContainer
			border = tok.Success
		}
		return s.Of(
			s.Width(s.Fill),
			s.Padding(8, 12),
			s.Gap(8),
			s.Align(s.Center),
			s.Radius(radiusSM),
			s.Background(bg),
			s.BorderWidth(1),
			s.BorderColor(border),
		)
	})).Children(func() {
		ui.Dynamic(func() {
			tok := st.tokens.Get()
			ic := "i-info"
			fg := tok.Info
			switch tone {
			case "error", "danger":
				ic = "i-alert-circle"
				fg = tok.Danger
			case "warn", "warning":
				ic = "i-warn"
				fg = tok.Warn
			case "success", "ok":
				ic = "i-check-circle"
				fg = tok.Success
			}
			icon(ic, 14, fg)
		})
		ui.Text(msg).Style(s.Dynamic(func() s.Attr {
			tok := st.tokens.Get()
			fg := tok.FG
			switch tone {
			case "error", "danger":
				fg = tok.Danger
			case "warn", "warning":
				fg = tok.Warn
			case "success", "ok":
				fg = tok.Success
			}
			return s.Of(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.TextColor(fg), s.Wrap(true))
		}))
	})
}

func emptyState(st *appStore, iconID, title, desc string) ui.Element {
	return ui.Column().Style(s.Of(
		s.Width(s.Fill),
		s.Padding(24, 16),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Gap(6),
	)).Children(func() {
		if iconID != "" {
			ui.Dynamic(func() {
				icon(iconID, 22, st.tokens.Get().Faint)
			})
		}
		if title != "" {
			ui.Text(title).Style(s.Dynamic(func() s.Attr {
				return s.Of(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(st.tokens.Get().Muted))
			}))
		}
		if desc != "" {
			ui.Text(desc).Style(s.Dynamic(func() s.Attr {
				return s.Of(s.FontSize(11.5), s.TextColor(st.tokens.Get().Faint), s.Wrap(true))
			}))
		}
	})
}

func formFieldReq(st *appStore, label string, required bool, errText string, control func()) ui.Element {
	return ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(4))).Children(func() {
		ui.Row().Style(s.Of(s.Align(s.Center), s.Gap(3))).Children(func() {
			ui.Text(label).Style(s.Dynamic(func() s.Attr {
				return s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(st.tokens.Get().Muted))
			}))
			if required {
				ui.Text("*").Style(s.Dynamic(func() s.Attr {
					return s.Of(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(st.tokens.Get().Danger))
				}))
			}
		})
		control()
		if errText != "" {
			ui.Text(errText).Style(s.Dynamic(func() s.Attr {
				return s.Of(s.FontSize(11), s.TextColor(st.tokens.Get().Danger))
			}))
		}
	})
}


