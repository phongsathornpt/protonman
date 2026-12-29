//go:build desktop_mygo

package mygoui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func ghostIconBtn(st *appStore, iconID, label string, onClick func()) ui.Element {
	btn := ui.Row().
		Label(label).
		Style(s.Dynamic(func() s.Attr {
			tok := st.tokens.Get()
			return s.Of(
				s.Width(28), s.Height(28),
				s.Align(s.Center), s.Justify(s.Center),
				s.Radius(radiusSM),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(tok.SurfaceHigh)),
				s.Pressed(s.Background(tok.SurfaceHighest)),
			)
		})).
		OnClick(onClick)
	btn.Children(func() {
		ui.Dynamic(func() {
			tok := st.tokens.Get()
			icon(iconID, 15, tok.Muted)
		})
	})
	return btn
}

func pillButton(st *appStore, label string, active bool, onClick func()) ui.Element {
	btn := ui.Row().
		Label(label).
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

func actionButton(st *appStore, label string, tone string, onClick func()) ui.Element {
	btn := ui.Row().
		Label(label).
		Style(s.Dynamic(func() s.Attr {
			tok := st.tokens.Get()
			bg := tok.SurfaceHigh
			hoverBG := tok.SurfaceHighest
			fg := tok.FG
			border := tok.OutlineVar
			switch tone {
			case "primary":
				bg = tok.Primary
				hoverBG = tok.Primary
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
			}
			return s.Of(
				s.Padding(6, 12),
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
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(hoverBG), s.TextColor(fg)),
				s.Pressed(s.Opacity(0.84)),
			)
		})).
		OnClick(onClick)
	btn.Children(func() {
		ui.Text(label).Style(s.NoWrap(true))
	})
	return btn
}

func ghostLinkBtn(st *appStore, label string, onClick func()) ui.Element {
	btn := ui.Row().
		Label(label).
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
			s.Padding(1, 6),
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

func vDivider(st *appStore) ui.Element {
	return ui.Box().Style(s.Dynamic(func() s.Attr {
		return s.Of(s.Width(1), s.Height(s.Fill), s.Background(st.tokens.Get().OutlineVar), s.NoShrink(true))
	}))
}
