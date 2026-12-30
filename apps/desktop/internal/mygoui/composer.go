//go:build desktop_mygo

package mygoui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/choice"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/field"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/lobehub/lobe-mygo/pkg/overlay"
	"github.com/lobehub/lobe-mygo/pkg/theme"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

func renderComposer(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	vm := st.vm
	ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(4, 20, 12, 20).Shrink(0).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(820).Gap(5).Children(func() {
			// Mention / slash suggest popover above composer (keyed so toggling it
			// never shifts positional identity or drops focus from the composer card).
			if st.suggestOpen {
				renderSuggestList(c.Key("composer-suggest"), st, tok)
			}

			// Error line (attachment or send failure).
			if st.composerError != "" {
				closed := false
				feedback.Alert(c.Key("composer-error"), st.composerError, feedback.AlertProps{
					Type:    feedback.Error,
					Variant: feedback.Soft,
					Closed:  &closed,
				}).FillWidth()
				if closed {
					st.composerError = ""
				}
			}

			// Composer card with drag-over highlight.
			border := tok.OutlineVar
			bg := tok.SurfaceContainer
			if st.composerDragOver {
				border = tok.Primary
				bg = tok.PrimaryContainer
			}
			card := ui.Column(c.Key("composer-card")).
				FillWidth().
				Padding(10, 12, 8, 12).
				Radius(radiusLG).
				Background(bg).
				Border(1, border).
				Gap(6)

			if card.FileDragOver() {
				st.composerDragOver = true
			}
			if files := card.DroppedFiles(); len(files) > 0 {
				st.composerDragOver = false
				st.addDraftAttachmentPaths(files)
			}

			card.Children(func() {
				if st.composerDragOver {
					ui.Row(c).FillWidth().Justify(ui.Center).AlignItems(ui.Center).Gap(6).Padding(4, 0).Children(func() {
						icon(c, "i-image", 15, tok.Primary)
						ui.Text(c, "Drop images to attach").FontSize(12).FontWeight(600).TextColor(tok.Primary)
					})
				}

				// Removable subagent chips + image attachment chips.
				if len(st.requestedSubagents) > 0 || len(vm.DraftAttachments) > 0 {
					ui.Row(c).FillWidth().Gap(6).Wrap().Children(func() {
						for _, sub := range st.requestedSubagents {
							sub := sub
							chip := ui.Row(c).
								Padding(3, 8).Radius(radiusSM).
								Background(tok.PrimaryContainer).
								Border(1, tok.Primary).
								AlignItems(ui.Center).Gap(5)
							chip.Children(func() {
								ui.Text(c, "@"+strings.ToUpper(sub)).FontSize(11).FontWeight(600).TextColor(tok.OnPrimaryContainer)
								rm := ui.Text(c, "×").Label("Remove " + sub).FontSize(12).TextColor(tok.OnPrimaryContainer).Cursor(ui.CursorPointer)
								if rm.Clicked() {
									removeSubagentChip(st, sub)
								}
							})
						}
						for _, att := range vm.DraftAttachments {
							att := att
							chip := ui.Row(c).
								Padding(3, 8).Radius(radiusSM).
								Background(tok.SurfaceHigh).
								Border(1, tok.OutlineVar).
								AlignItems(ui.Center).Gap(5)
							chip.Children(func() {
								icon(c, "i-image", 11, tok.Primary)
								ui.Text(c, att.Name).FontSize(11).TextColor(tok.FG)
								if att.Width > 0 && att.Height > 0 {
									ui.Textf(c, "%dx%d", att.Width, att.Height).FontSize(10.5).TextColor(tok.Faint)
								}
								rm := ui.Text(c, "×").Label("Remove " + att.Name).FontSize(12).TextColor(tok.Muted).Cursor(ui.CursorPointer)
								if rm.Clicked() {
									st.removeDraftAttachment(att.ID)
								}
							})
						}
					})
				}

				// Multi-line composer editor using lobe-mygo field.TextArea.
				ed := field.TextArea(c, &st.composerText, field.TextAreaProps{
					Variant:     field.InputBorderless,
					Placeholder: "Ask Protonman anything… (@ file/agent, / command)",
					MinRows:     2,
					MaxRows:     7,
				}).FillWidth().Label("Message composer")
				if ed.Changed() {
					updateSuggestState(st, st.composerText)
				}
				// OnPaste runs before text insertion so image/file pastes attach
				// while plain-text pastes fall through cleanly.
				svc := c.Services()
				ed.OnPaste(func(string) bool {
					return tryPasteClipboardImages(st, svc)
				})
				// OnTextKey intercepts Enter/suggest navigation synchronously before
				// the multiline TextArea inserts a newline or moves the caret.
				ed.OnTextKey(func(k ui.TextKey) bool {
					if st.suggestOpen {
						switch k.Key {
						case ui.KeyDown:
							if k.Mods == 0 {
								items := currentSuggestions(st)
								if len(items) > 0 {
									st.suggestIndex = (st.suggestIndex + 1) % len(items)
								}
								return true
							}
						case ui.KeyUp:
							if k.Mods == 0 {
								items := currentSuggestions(st)
								if len(items) > 0 {
									st.suggestIndex = (st.suggestIndex - 1 + len(items)) % len(items)
								}
								return true
							}
						case ui.KeyEscape:
							st.suggestOpen = false
							return true
						case ui.KeyEnter:
							if k.Mods == 0 {
								items := currentSuggestions(st)
								if len(items) > 0 {
									idx := st.suggestIndex
									if idx < 0 || idx >= len(items) {
										idx = 0
									}
									st.composerText = k.Text()
									applySuggestion(st, items[idx])
									k.SetText(st.composerText)
									return true
								}
							}
						}
					}
					if k.Key == ui.KeyEnter && k.Mods == 0 {
						st.composerText = k.Text()
						st.sendPrompt()
						if st.composerText == "" {
							k.SetText("")
						}
						return true
					}
					return false
				})

				// Single-row compact options toolbar + context meter + round send/stop button.
				ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(6).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(5).Wrap().Grow(1).MinWidth(0).Children(func() {
						ghostIconBtn(c, "i-image", "Attach images", func() {
							if st.pickImages == nil {
								return
							}
							go func() {
								paths, err := st.pickImages()
								if err != nil {
									st.post(func() {
										st.composerError = err.Error()
										st.requestInvalidate()
									})
									return
								}
								if len(paths) > 0 {
									st.post(func() { st.addDraftAttachmentPaths(paths) })
								}
							}()
						})

						// Model selector with concise label so toolbar fits on 1 row.
						if len(vm.Runtime.AvailableModels) > 0 {
							opts := make([]field.SelectOption, 0, len(vm.Runtime.AvailableModels))
							curFull := vm.Runtime.Model
							if vm.Runtime.Provider != "" && curFull != "" && !strings.Contains(curFull, "/") {
								curFull = vm.Runtime.Provider + "/" + curFull
							}
							selected := curFull
							seenShort := make(map[string]int, len(vm.Runtime.AvailableModels))
							for _, full := range vm.Runtime.AvailableModels {
								short := full
								if _, m, ok := strings.Cut(full, "/"); ok {
									short = m
								}
								seenShort[short]++
							}
							for _, full := range vm.Runtime.AvailableModels {
								label := full
								if _, m, ok := strings.Cut(full, "/"); ok && seenShort[m] == 1 {
									label = m
								}
								opts = append(opts, field.SelectOption{Value: full, Label: label})
								if full == curFull || full == vm.Runtime.Model {
									selected = full
								}
							}
							prev := selected
							field.Select(c, &selected, field.SelectProps{
								Options: opts,
								Variant: field.InputFilled,
								Size:    theme.Small,
							}).MaxWidth(185).Label("Model")
							if selected != prev && st.ctrl != nil {
								if p, m, ok := strings.Cut(selected, "/"); ok {
									st.ctrl.SetRuntimeModel(p, m)
								} else {
									st.ctrl.SetRuntimeModel(vm.Runtime.Provider, selected)
								}
								st.syncNow()
							}
						}

						// Reasoning selector.
						rVal := model.NonEmpty(vm.Runtime.Reasoning, "auto")
						prevR := rVal
						field.Select(c, &rVal, field.SelectProps{
							Options: []field.SelectOption{
								{Value: "auto", Label: "auto"},
								{Value: "low", Label: "low"},
								{Value: "medium", Label: "medium"},
								{Value: "high", Label: "high"},
							},
							Variant: field.InputFilled,
							Size:    theme.Small,
						}).Label("Reasoning")
						if rVal != prevR && st.ctrl != nil {
							st.ctrl.SetRuntimeReasoning(rVal)
							st.syncNow()
						}

						// Permission mode selector.
						pVal := model.NonEmpty(vm.Runtime.PermissionMode, "ask")
						prevP := pVal
						field.Select(c, &pVal, field.SelectProps{
							Options: []field.SelectOption{
								{Value: "ask", Label: "ask"},
								{Value: "plan", Label: "plan"},
								{Value: "always-approve", Label: "always-approve"},
							},
							Variant: field.InputFilled,
							Size:    theme.Small,
						}).Label("Permission mode")
						if pVal != prevP && st.ctrl != nil {
							st.ctrl.SetRuntimePermissionMode(pVal)
							st.syncNow()
						}

						// Skills picker popover.
						activeSkills := 0
						for _, sk := range vm.Inspector.Skills {
							if sk.Active {
								activeSkills++
							}
						}
						skillLabel := "Skills"
						if activeSkills > 0 {
							skillLabel = fmt.Sprintf("Skills (%d)", activeSkills)
						}
						activeSID := ""
						if vm.ActiveSession != nil {
							activeSID = vm.ActiveSession.ID
						}
						btn := pillButton(c, tok, skillLabel, st.skillMenuOpen, func() {
							st.skillMenuOpen = !st.skillMenuOpen
						})
						overlay.Popover(c, btn, &st.skillMenuOpen, overlay.PopoverProps{
							Placement: overlay.Top,
						}, func() {
							ui.Column(c).Width(260).Gap(6).Children(func() {
								if len(vm.Inspector.Skills) == 0 {
									ui.Text(c, "No skills discovered").FontSize(12).TextColor(tok.Faint)
									return
								}
								for _, sk := range vm.Inspector.Skills {
									sk := sk
									checked := sk.Active
									cb := choice.Checkbox(c, &checked, sk.Name, choice.CheckboxProps{})
									if cb.Changed() && st.ctrl != nil {
										st.ctrl.ToggleSkill(activeSID, sk.Name)
										st.syncNow()
									}
								}
							})
						})
					})

					// Right: Context window meter + round Send / Stop button.
					ui.Row(c).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
						if vm.Inspector.ContextLimit > 0 {
							pct := float32(min(100, int((vm.Inspector.ContextUsed*100)/max(1, vm.Inspector.ContextLimit))))
							fillColor := tok.Primary
							if pct >= 92 {
								fillColor = tok.Danger
							} else if pct >= 80 {
								fillColor = tok.Warn
							}
							ui.Row(c).AlignItems(ui.Center).Gap(6).Shrink(0).Children(func() {
								feedback.Progress(c, pct, feedback.ProgressProps{
									Size:  theme.Small,
									Color: fillColor,
								}).Width(46)
								ui.Textf(c, "%d%%", int(pct)).FontSize(10.5).TextColor(tok.Faint).NoWrap().Shrink(0)
							})
						}
						if vm.SessionBusy {
							roundIconBtn(c, tok, "i-stop", "Stop", "danger", func() {
								if st.ctrl != nil {
									st.ctrl.CancelPrompt()
								}
								st.syncNow()
							})
						} else {
							roundIconBtn(c, tok, "i-send", "Send", "primary", func() {
								st.sendPrompt()
							})
						}
					})
				})
			})

			// Shortcut / busy hint footer line.
			ui.Row(c).FillWidth().Padding(0, 4).AlignItems(ui.Center).Gap(6).Children(func() {
				if vm.SessionBusy {
					statusDot(c, tok, "online", 6)
					if vm.CanSteer {
						ui.Text(c, "Running… ⏎ steer active turn · Stop to cancel").FontSize(10.5).TextColor(tok.Muted)
					} else {
						ui.Text(c, "Running… use Stop to cancel the active turn").FontSize(10.5).TextColor(tok.Muted)
					}
				} else {
					ui.Text(c, "⏎ send · ⇧⏎ newline · / commands · @ files or agents").FontSize(10.5).TextColor(tok.Faint)
				}
			})
		})
	})
}

func currentSuggestions(st *appStore) []model.ComposerSuggestItem {
	if st.ctrl == nil {
		return nil
	}
	snap := st.ctrl.Snapshot()
	workDir, _, isLocal, commands, skills := desktopview.ActiveSessionContext(snap)
	if st.suggestMode == "/" {
		if strings.HasPrefix(strings.ToLower(st.suggestQuery), "skill ") {
			return desktopview.BuildSkillSuggestions(skills, strings.TrimSpace(st.suggestQuery[6:]))
		}
		return desktopview.BuildSlashSuggestions(commands, st.suggestQuery)
	}
	return desktopview.BuildMentionSuggestions(workDir, isLocal, st.suggestQuery)
}

func renderSuggestList(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	items := currentSuggestions(st)
	if len(items) == 0 {
		return
	}
	selIdx := st.suggestIndex
	if selIdx < 0 || selIdx >= len(items) {
		selIdx = 0
	}
	layout.Block(c, layout.BlockProps{
		Variant: layout.BlockOutlined,
		Shadow:  true,
	}).FillWidth().MaxHeight(216).Padding(4).Children(func() {
		layout.ScrollArea(c, layout.ScrollAreaProps{}, func() {
			ui.Column(c).FillWidth().Gap(2).Children(func() {
				for i, it := range items {
					it := it
					row := ui.Row(c).
						FillWidth().
						Height(28).
						PaddingX(8).
						Radius(radiusSM).
						AlignItems(ui.Center).
						Justify(ui.SpaceBetween).
						Gap(8).
						Cursor(ui.CursorPointer)
					if i == selIdx {
						row.Background(tok.PrimaryContainer)
					} else if row.Hovered() {
						row.Background(tok.SurfaceHigh)
					}
					row.Children(func() {
						ui.Row(c).AlignItems(ui.Center).Gap(6).Grow(1).MinWidth(0).Children(func() {
							icon(c, model.NonEmpty(it.Icon, "i-file"), 12, tok.Primary)
							ui.Text(c, it.Label).FontSize(12).FontWeight(500).TextColor(tok.FG).NoWrap()
							if it.Description != "" {
								ui.Text(c, it.Description).Grow(1).MinWidth(0).FontSize(11).TextColor(tok.Faint).SingleLine().Ellipsis("…")
							}
						})
						if it.Badge != "" {
							badgePill(c, it.Badge, "")
						}
					})
					if row.Clicked() {
						applySuggestion(st, it)
					}
				}
			})
		}).FillWidth().MaxHeight(208)
	})
}

func updateSuggestState(st *appStore, val string) {
	if val == "" {
		st.suggestOpen = false
		return
	}
	if strings.HasPrefix(val, "/") && !strings.Contains(val, "\n") {
		st.suggestMode = "/"
		st.suggestQuery = strings.TrimPrefix(val, "/")
		st.suggestIndex = 0
		st.suggestOpen = true
		return
	}
	if idx := strings.LastIndexByte(val, '@'); idx >= 0 {
		if idx == 0 || val[idx-1] == ' ' || val[idx-1] == '\n' || val[idx-1] == '\t' {
			token := val[idx+1:]
			if !strings.ContainsAny(token, " \t\n") {
				st.suggestMode = "@"
				st.suggestQuery = token
				st.suggestIndex = 0
				st.suggestOpen = true
				return
			}
		}
	}
	st.suggestOpen = false
}

func applySuggestion(st *appStore, it model.ComposerSuggestItem) {
	cur := st.composerText
	if it.Kind == "agent" {
		name := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(it.InsertValue), "@"))
		name = strings.TrimSpace(name)
		if name != "" && name != "universal" {
			found := false
			for _, sName := range st.requestedSubagents {
				if sName == name {
					found = true
					break
				}
			}
			if !found {
				st.requestedSubagents = append(st.requestedSubagents, name)
			}
		}
		if idx := strings.LastIndexByte(cur, '@'); idx >= 0 {
			st.composerText = cur[:idx]
		}
		st.suggestOpen = false
		return
	}
	if st.suggestMode == "/" {
		st.composerText = it.InsertValue
	} else if idx := strings.LastIndexByte(cur, '@'); idx >= 0 {
		st.composerText = cur[:idx] + it.InsertValue
	}
	st.suggestOpen = false
}

func removeSubagentChip(st *appStore, name string) {
	out := make([]string, 0, len(st.requestedSubagents))
	for _, sName := range st.requestedSubagents {
		if sName != name {
			out = append(out, sName)
		}
	}
	st.requestedSubagents = out
}

func tryPasteClipboardImages(st *appStore, svc ui.Services) bool {
	data := svc.ReadClipboardData(transfer.FileList, transfer.URIList, transfer.PNG)
	if files, err := data.Files(); err == nil && len(files) > 0 {
		var imgFiles []string
		for _, f := range files {
			low := strings.ToLower(f)
			if strings.HasSuffix(low, ".png") ||
				strings.HasSuffix(low, ".jpg") ||
				strings.HasSuffix(low, ".jpeg") ||
				strings.HasSuffix(low, ".webp") ||
				strings.HasSuffix(low, ".gif") {
				imgFiles = append(imgFiles, f)
			}
		}
		if len(imgFiles) > 0 {
			st.addDraftAttachmentPaths(imgFiles)
			return true
		}
	}
	if raw, err := data.Read(transfer.PNG); err == nil && len(raw) > 0 {
		st.addDraftAttachmentBytes("clipboard.png", raw, "image/png")
		return true
	}
	return false
}
