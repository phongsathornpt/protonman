//go:build desktop_mygo

package mygoui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

type modelOption struct {
	Full     string
	Provider string
	Name     string
	Active   bool
}

type modelGroup struct {
	Provider string
	Items    []modelOption
}

func isProtonmanModelAgent(agentID string) bool {
	id := strings.TrimSpace(agentID)
	return id == "" || id == controller.ProtonmanAgentID
}

func resolveCurrentModel(activeProvider, activeModel string, isProtonman bool) (full, short string) {
	activeProvider = strings.TrimSpace(activeProvider)
	activeModel = strings.TrimSpace(activeModel)
	full = activeModel
	if isProtonman && activeProvider != "" && full != "" && !strings.Contains(full, "/") {
		full = activeProvider + "/" + full
	}
	short = activeModel
	if _, m, ok := strings.Cut(short, "/"); ok {
		short = m
	}
	if short == "" {
		short = "Select model"
	}
	return full, short
}

func buildModelGroups(activeProvider, activeModel string, available []string, query string, isProtonman bool) ([]modelGroup, []modelOption) {
	activeProvider = strings.TrimSpace(activeProvider)
	activeFull, _ := resolveCurrentModel(activeProvider, activeModel, isProtonman)
	activeModelTrim := strings.TrimSpace(activeModel)
	q := strings.ToLower(strings.TrimSpace(query))

	byProv := make(map[string][]modelOption)
	var order []string
	seen := make(map[string]struct {
		prov string
		idx  int
	}, len(available))
	for _, raw := range available {
		val := strings.TrimSpace(raw)
		if val == "" {
			continue
		}

		prov := activeProvider
		name := val
		hasPrefix := false
		if p, m, ok := strings.Cut(val, "/"); ok {
			prov = strings.TrimSpace(p)
			name = strings.TrimSpace(m)
			hasPrefix = true
		}
		if prov == "" {
			prov = "models"
		}
		dedupKey := val
		if isProtonman {
			dedupKey = strings.ToLower(prov + "/" + name)
		}
		if prev, dup := seen[dedupKey]; dup {
			// Prefer the explicit "provider/model" form for Protonman when both bare and prefixed exist.
			if isProtonman && hasPrefix && !strings.Contains(byProv[prev.prov][prev.idx].Full, "/") {
				byProv[prev.prov][prev.idx].Full = val
			}
			continue
		}
		if q != "" {
			if !strings.Contains(strings.ToLower(val), q) &&
				!strings.Contains(strings.ToLower(name), q) &&
				!strings.Contains(strings.ToLower(prov), q) {
				continue
			}
		}
		active := val == activeFull || val == activeModelTrim
		if isProtonman {
			active = active || strings.ToLower(prov+"/"+name) == strings.ToLower(activeFull)
		}
		if _, exists := byProv[prov]; !exists {
			order = append(order, prov)
		}
		seen[dedupKey] = struct {
			prov string
			idx  int
		}{prov: prov, idx: len(byProv[prov])}
		byProv[prov] = append(byProv[prov], modelOption{
			Full:     val,
			Provider: prov,
			Name:     name,
			Active:   active,
		})
	}

	// Place active provider first while keeping deterministic order for others.
	if activeProvider != "" {
		for i, p := range order {
			if strings.EqualFold(p, activeProvider) && i > 0 {
				copy(order[1:i+1], order[:i])
				order[0] = p
				break
			}
		}
	}

	groups := make([]modelGroup, 0, len(order))
	var flat []modelOption
	for _, p := range order {
		items := byProv[p]
		groups = append(groups, modelGroup{Provider: p, Items: items})
		flat = append(flat, items...)
	}
	return groups, flat
}

func selectComposerModel(st *appStore, isProtonman bool, activeProvider string, opt modelOption) {
	st.modelPickerOpen.Set(false)
	st.modelPickerQuery.Set("")
	if st.ctrl == nil {
		return
	}
	if !isProtonman {
		// External ACP agents expect the exact advertised model ID verbatim.
		st.ctrl.SetRuntimeModel("", opt.Full)
		st.syncNow()
		return
	}
	if p, m, ok := strings.Cut(opt.Full, "/"); ok {
		st.ctrl.SetRuntimeModel(p, m)
	} else {
		st.ctrl.SetRuntimeModel(activeProvider, opt.Full)
	}
	st.syncNow()
}

func renderComposerModelPicker(st *appStore, tok CatppuccinTokens, activeAgentID string, rt model.RuntimeView) {
	if len(rt.AvailableModels) == 0 {
		return
	}
	isProtonman := isProtonmanModelAgent(activeAgentID)
	curFull, curShort := resolveCurrentModel(rt.Provider, rt.Model, isProtonman)
	isOpen := st.modelPickerOpen.Get()
	bg := tok.SurfaceLow
	border := tok.OutlineVar
	if isOpen {
		bg = tok.SurfaceHigh
		border = tok.Primary
	}

	anchor := ui.Row().
		Label("Model: "+model.NonEmpty(curFull, curShort)).
		Role(ui.RoleButton).
		Style(s.Of(
			s.Height(26),
			s.MaxWidth(196),
			s.Padding(0, 8),
			s.Gap(5),
			s.Radius(radiusSM),
			s.Background(bg),
			s.BorderWidth(1),
			s.BorderColor(border),
			s.Align(s.Center),
			s.Cursor(s.CursorPointer),
			s.Hover(s.Background(tok.SurfaceHigh)),
		)).
		OnClick(func() {
			next := !st.modelPickerOpen.Peek()
			if next {
				st.composerMenu.Set("")
				st.modelPickerQuery.Set("")
				_, flat := buildModelGroups(rt.Provider, rt.Model, rt.AvailableModels, "", isProtonman)
				idx := 0
				for i, opt := range flat {
					if opt.Active {
						idx = i
						break
					}
				}
				st.modelPickerIndex.Set(idx)
			}
			st.modelPickerOpen.Set(next)
		})

	anchor.Children(func() {
		icon("i-cpu", 12, tok.Primary)
		ui.Text(curShort).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(tok.FG), s.Grow(1), s.MinWidth(0), styleTruncate)
		icon("i-chev-down", 11, tok.Faint)
	})

	ui.PopoverBase(anchor, st.modelPickerOpen, func(panel ui.Element) {
		panel.Style(
			s.Width(320),
			s.MaxHeight(360),
			s.Radius(radiusLG),
			s.Background(tok.SurfaceContainer),
			s.BorderWidth(1),
			s.BorderColor(tok.Outline),
			s.Overflow(s.Clip),
		)

		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			// Search bar header
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(8, 10),
				s.Gap(7),
				s.Align(s.Center),
				s.Background(tok.SurfaceLow),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(tok.BorderSubtle),
				s.NoShrink(true),
			).Children(func() {
				icon("i-search", 13, tok.Faint)
				inp := ui.TextInput(st.modelPickerQuery).
					OnChange(func() {
						st.modelPickerIndex.Set(0)
					}).
					OnTextKey(func(ev ui.TextKey) bool {
						_, flat := buildModelGroups(rt.Provider, rt.Model, rt.AvailableModels, st.modelPickerQuery.Peek(), isProtonman)
						switch ev.Key {
						case ui.KeyDown:
							if len(flat) > 0 {
								st.modelPickerIndex.Update(func(i int) int { return (i + 1) % len(flat) })
							}
							return true
						case ui.KeyUp:
							if len(flat) > 0 {
								st.modelPickerIndex.Update(func(i int) int { return (i - 1 + len(flat)) % len(flat) })
							}
							return true
						case ui.KeyEnter:
							if ev.Mods == 0 && len(flat) > 0 {
								idx := st.modelPickerIndex.Peek()
								if idx < 0 || idx >= len(flat) {
									idx = 0
								}
								selectComposerModel(st, isProtonman, rt.Provider, flat[idx])
								return true
							}
						case ui.KeyEscape:
							st.modelPickerOpen.Set(false)
							st.modelPickerQuery.Set("")
							return true
						}
						return false
					}).
					Placeholder("Filter models…").
					Label("Filter models").
					Style(s.Grow(1), s.MinWidth(0), s.FontSize(12), s.Background(s.Transparent), s.BorderWidth(0), s.TextColor(tok.FG))
				inp.Focus()
				ui.Show(func() bool { return st.modelPickerQuery.Get() != "" }, func() {
					ghostIconBtn(st, "i-close", "Clear model filter", func() {
						st.modelPickerQuery.Set("")
						st.modelPickerIndex.Set(0)
					})
				})
			})

			// Grouped scrollable model list
			ui.Dynamic(func() {
				q := st.modelPickerQuery.Get()
				hi := st.modelPickerIndex.Get()
				groups, flat := buildModelGroups(rt.Provider, rt.Model, rt.AvailableModels, q, isProtonman)
				_, allFlat := buildModelGroups(rt.Provider, rt.Model, rt.AvailableModels, "", isProtonman)
				total := len(allFlat)

				if len(flat) == 0 {
					ui.Column().Style(s.Width(s.Fill), s.Padding(24, 16), s.Align(s.Center), s.Gap(4)).Children(func() {
						ui.Text("No matching models").Style(s.FontSize(12), s.TextColor(tok.Faint))
						if q != "" {
							ui.Textf("Filter: %q", q).Style(s.FontSize(11), s.TextColor(tok.Muted))
						}
					})
				} else {
					ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(264)).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Padding(6), s.Gap(2)).Children(func() {
							flatIdx := 0
							showHeaders := len(groups) > 1 || (len(groups) == 1 && groups[0].Provider != "models")
							for _, grp := range groups {
								if showHeaders {
									ui.Row().Style(s.Width(s.Fill), s.Padding(6, 8, 3, 8), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
										ui.Text(strings.ToUpper(grp.Provider)).Style(s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(tok.Faint))
										ui.Textf("%d", len(grp.Items)).Style(s.FontSize(10), s.TextColor(tok.Faint))
									})
								}
								for _, opt := range grp.Items {
									opt := opt
									idx := flatIdx
									flatIdx++
									rowBG := s.Transparent
									textCol := tok.FG
									weight := s.Regular
									if opt.Active {
										rowBG = tok.PrimaryContainer
										textCol = tok.OnPrimaryContainer
										weight = s.Semibold
									} else if idx == hi {
										rowBG = tok.SurfaceHigh
									}
									ui.Row().
										Label(opt.Full).
										Role(ui.RoleButton).
										Style(s.Of(
											s.Width(s.Fill),
											s.Padding(7, 10),
											s.Radius(radiusSM),
											s.Background(rowBG),
											s.Align(s.Center),
											s.Justify(s.SpaceBetween),
											s.Gap(8),
											s.Cursor(s.CursorPointer),
											s.Hover(s.Background(tok.SurfaceHigh)),
										)).
										OnClick(func() {
											selectComposerModel(st, isProtonman, rt.Provider, opt)
										}).
										Children(func() {
											ui.Text(opt.Name).Style(s.FontSize(12), s.FontWeight(weight), s.TextColor(textCol), s.Grow(1), s.MinWidth(0), styleTruncate)
											if opt.Active {
												icon("i-check", 13, tok.Primary)
											}
										})
								}
							}
						})
					})
				}

				// Compact footer summary
				countText := model.Plural(total, "model", "models")
				if strings.TrimSpace(q) != "" {
					countText = model.Plural(len(flat), "match", "matches") + " of " + countText
				}
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(6, 10),
					s.Background(tok.SurfaceLowest),
					s.BorderWidth(1, 0, 0, 0),
					s.BorderColor(tok.BorderSubtle),
					s.Align(s.Center),
					s.Justify(s.SpaceBetween),
					s.Gap(8),
					s.NoShrink(true),
				).Children(func() {
					ui.Text(countText).Style(s.FontSize(10.5), s.TextColor(tok.Faint))
					ui.Text("↑↓ navigate · ⏎ select · esc").Style(s.FontSize(10), s.TextColor(tok.Faint))
				})
			})
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: 6, EdgeMargin: 8})
}
