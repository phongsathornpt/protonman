//go:build desktop_mygo

package mygoui

import (
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/layout"
)

type themeOption struct {
	id      string
	label   string
	desc    string
	preview ui.Color
	accent  ui.Color
}

var themeOptions = []themeOption{
	{id: "system", label: "System", desc: "Follow OS appearance (Latte / Mocha)", preview: mochaTokens.Surface, accent: mochaTokens.Primary},
	{id: "latte", label: "Latte", desc: "Light Catppuccin palette", preview: latteTokens.Surface, accent: latteTokens.Primary},
	{id: "frappe", label: "Frappe", desc: "Muted cool dark palette", preview: frappeTokens.Surface, accent: frappeTokens.Primary},
	{id: "macchiato", label: "Macchiato", desc: "Balanced deep dark palette", preview: macchiatoTokens.Surface, accent: macchiatoTokens.Primary},
	{id: "mocha", label: "Mocha", desc: "High-contrast dark palette", preview: mochaTokens.Surface, accent: mochaTokens.Primary},
}

func renderSettingsGeneral(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	layout.ScrollArea(c, layout.ScrollAreaProps{}, func() {
		ui.Column(c).FillWidth().Padding(20).Gap(18).Children(func() {
			current := st.themeName

			ui.Column(c).FillWidth().Gap(10).Children(func() {
				sectionLabel(c, tok, "APPEARANCE")
				ui.Text(c, "Choose the Catppuccin appearance palette for the workspace and embedded terminal.").FontSize(12).TextColor(tok.Muted)
				ui.Row(c).FillWidth().Gap(10).Wrap().Children(func() {
					for _, opt := range themeOptions {
						opt := opt
						selected := current == opt.id
						border := tok.OutlineVar
						if selected {
							border = tok.Primary
						}
						card := ui.Column(c).
							Label(opt.label+" theme").
							Grow(1).
							MinWidth(118).
							MaxWidth(156).
							Padding(10).
							Gap(8).
							Radius(radiusMD).
							Background(tok.SurfaceContainer).
							Border(1.5, border).
							Cursor(ui.CursorPointer)
						if card.Hovered() && !selected {
							card.Background(tok.SurfaceHigh)
						}
						card.Children(func() {
							if opt.id == "system" {
								ui.Row(c).FillWidth().Height(36).Radius(radiusSM).Clip().Border(1, tok.OutlineVar).Children(func() {
									ui.Box(c).Grow(1).FillHeight().Background(latteTokens.Surface)
									ui.Row(c).Grow(1).FillHeight().Background(mochaTokens.Surface).Padding(6).AlignItems(ui.End).Justify(ui.End).Children(func() {
										ui.Box(c).Size(12, 12).Radius(6).Background(opt.accent)
									})
								})
							} else {
								ui.Row(c).FillWidth().Height(36).Radius(radiusSM).Background(opt.preview).Border(1, tok.OutlineVar).Padding(6).AlignItems(ui.End).Justify(ui.End).Children(func() {
									ui.Box(c).Size(12, 12).Radius(6).Background(opt.accent)
								})
							}
							ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
								ui.Text(c, opt.label).FontSize(12.5).FontWeight(600).TextColor(tok.FG)
								if selected {
									icon(c, "i-check", 12, tok.Primary)
								}
							})
							ui.Text(c, opt.desc).FontSize(10.5).TextColor(tok.Faint)
						})
						if card.Clicked() {
							st.setTheme(opt.id)
						}
					}
				})
			})
		})
	}).Fill()
}
