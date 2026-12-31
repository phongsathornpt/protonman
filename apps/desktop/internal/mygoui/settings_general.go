//go:build desktop_mygo

package mygoui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type themeOption struct {
	id      string
	label   string
	desc    string
	preview s.Color
	accent  s.Color
}

var themeOptions = []themeOption{
	{id: "system", label: "System", desc: "Follow OS (Latte / Mocha)", preview: mochaTokens.Surface, accent: mochaTokens.Primary},
	{id: "latte", label: "Latte", desc: "Light Catppuccin palette", preview: latteTokens.Surface, accent: latteTokens.Primary},
	{id: "frappe", label: "Frappe", desc: "Muted cool dark palette", preview: frappeTokens.Surface, accent: frappeTokens.Primary},
	{id: "macchiato", label: "Macchiato", desc: "Balanced deep dark palette", preview: macchiatoTokens.Surface, accent: macchiatoTokens.Primary},
	{id: "mocha", label: "Mocha", desc: "High-contrast dark palette", preview: mochaTokens.Surface, accent: mochaTokens.Primary},
}

func renderSettingsGeneral(st *appStore) {
	ui.ScrollView().Style(styleFull).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(20), s.Gap(18)).Children(func() {
			tok := st.tokens.Get()
			current := st.themeName.Get()

			ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				sectionLabel(st, "APPEARANCE")
				ui.Text("Choose the Catppuccin appearance palette for the workspace and embedded terminal.").Style(s.FontSize(12), s.TextColor(tok.Muted))
				ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Stretch), s.Wrap(true)).Children(func() {
					for _, opt := range themeOptions {
						opt := opt
						selected := current == opt.id
						border := tok.OutlineVar
						if selected {
							border = tok.Primary
						}
						ui.Column().
							Label(opt.label+" theme").
							Role(ui.RoleButton).
							Style(
								s.Grow(1),
								s.MinWidth(118),
								s.MaxWidth(156),
								s.MinHeight(114),
								s.Padding(10),
								s.Gap(8),
								s.Radius(radiusMD),
								s.Background(tok.SurfaceContainer),
								s.BorderWidth(1.5),
								s.BorderColor(border),
								s.Cursor(s.CursorPointer),
								s.Hover(s.Background(tok.SurfaceHigh)),
							).
							OnClick(func() { st.setTheme(opt.id) }).
							Children(func() {
								if opt.id == "system" {
									ui.Row().Style(s.Width(s.Fill), s.Height(36), s.Radius(radiusSM), s.Overflow(s.Clip), s.BorderWidth(1), s.BorderColor(tok.OutlineVar)).Children(func() {
										ui.Box().Style(s.Grow(1), s.Height(s.Fill), s.Background(latteTokens.Surface))
										ui.Row().Style(s.Grow(1), s.Height(s.Fill), s.Background(mochaTokens.Surface), s.Padding(6), s.Align(s.End), s.Justify(s.End)).Children(func() {
											ui.Box().Style(s.Width(12), s.Height(12), s.Radius(6), s.Background(opt.accent))
										})
									})
								} else {
									ui.Row().Style(s.Width(s.Fill), s.Height(36), s.Radius(radiusSM), s.Background(opt.preview), s.BorderWidth(1), s.BorderColor(tok.OutlineVar), s.Padding(6), s.Align(s.End), s.Justify(s.End)).Children(func() {
										ui.Box().Style(s.Width(12), s.Height(12), s.Radius(6), s.Background(opt.accent))
									})
								}
								ui.Row().Style(styleRowBetween).Children(func() {
									ui.Text(opt.label).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(tok.FG))
									if selected {
										icon("i-check", 12, tok.Primary)
									}
								})
								ui.Text(opt.desc).Style(s.FontSize(11), s.TextColor(tok.Faint))
							})
					}
				})
			})
		})
	})
}
