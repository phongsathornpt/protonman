//go:build desktop_mygo

package mygoui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

func renderComposer(st *appStore) {
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(4, 20, 12, 20), s.NoShrink(true)).Children(func() {
		composerStack := ui.Column().Style(s.Width(s.Fill), s.MaxWidth(820), s.Gap(5))
		composerStack.Children(func() {
			// Error line (attachment or send failure)
			ui.Show(func() bool { return st.composerError.Get() != "" }, func() {
				ui.Row().Style(s.Dynamic(func() s.Attr {
					tok := st.tokens.Get()
					return s.Of(s.Width(s.Fill), s.Padding(5, 10), s.Radius(radiusSM), s.Background(tok.DangerContainer), s.Align(s.Center), s.Justify(s.SpaceBetween))
				})).Children(func() {
					ui.Text(st.composerError).Style(s.Dynamic(func() s.Attr {
						return s.Of(s.FontSize(11.5), s.TextColor(st.tokens.Get().Danger))
					}))
					ghostIconBtn(st, "i-close", "Dismiss error", func() {
						st.clearComposerError()
					})
				})
			})

			// Warning when attached images cannot be sent to the active agent
			ui.Dynamic(func() {
				vm := st.vm.Get()
				if len(vm.DraftAttachments) == 0 || vm.Runtime.SupportsImages {
					return
				}
				alertBanner(st, "Active agent does not advertise image support — attached images will be omitted.", "warn")
			})

			// Composer card with drag-over and focus highlight
			card := ui.Column().
				Style(s.Dynamic(func() s.Attr {
					tok := st.tokens.Get()
					border := tok.OutlineVar
					bg := tok.SurfaceContainer
					if st.composerDragOver.Get() {
						border = tok.Primary
						bg = tok.PrimaryContainer
					} else if st.composerFocused.Get() {
						border = tok.Primary
					}
					return s.Of(
						s.Width(s.Fill),
						s.Padding(0, 0, 8, 0),
						s.Radius(radiusLG),
						s.Background(bg),
						s.BorderWidth(1),
						s.BorderColor(border),
						s.Gap(6),
					)
				})).
				OnFileDragOver(func(over bool) { st.composerDragOver.Set(over) }).
				OnFileDrop(func(files []string) {
					st.composerDragOver.Set(false)
					if st.ctrl == nil {
						return
					}
					targetKey := st.activeDraftKey(st.ctrl.Snapshot())
					st.addDraftAttachmentPathsAsync(targetKey, files)
				})

			// Floating @mention / /command suggest popover anchored above composer stack (zero layout jump or banner overlap)
			ui.PopoverBase(composerStack, st.suggestOpen, func(panel ui.Element) {
				renderSuggestList(st, panel)
			}, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: 8, EdgeMargin: 8})

			card.Children(func() {
				// Overlay drag hint inside card without shifting layout
				ui.Show(st.composerDragOver, func() {
					ui.Row().Style(s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Right(0), s.Justify(s.Center), s.Align(s.Center), s.Gap(6), s.Radius(radiusLG)).Children(func() {
						ui.Dynamic(func() {
							tok := st.tokens.Get()
							ui.Row().Style(s.Padding(6, 12), s.Radius(radiusSM), s.Background(tok.SurfaceContainer), s.BorderWidth(1), s.BorderColor(tok.Primary), s.Align(s.Center), s.Gap(6)).Children(func() {
								icon("i-image", 15, tok.Primary)
								ui.Text("Drop images to attach").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(tok.Primary))
							})
						})
					})
				})

				// Removable subagent chips + image attachment chips
				ui.Dynamic(func() {
					vm := st.vm.Get()
					tok := st.tokens.Get()
					subs := st.requestedSubagents.Get()
					if len(subs) == 0 && len(vm.DraftAttachments) == 0 {
						return
					}
					ui.Row().Style(s.Width(s.Fill), s.Padding(10, 12, 0, 12), s.Gap(6), s.Wrap(true)).Children(func() {
						for _, sub := range subs {
							sub := sub
							ui.Row().
								Style(s.Padding(3, 8), s.Radius(radiusSM), s.Background(tok.PrimaryContainer), s.BorderWidth(1), s.BorderColor(tok.Primary), s.Align(s.Center), s.Gap(5)).
								Children(func() {
									ui.Text("@"+strings.ToUpper(sub)).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(tok.OnPrimaryContainer))
									ui.Text("×").Label("Remove "+sub).Role(ui.RoleButton).Style(s.FontSize(12), s.TextColor(tok.OnPrimaryContainer), s.Cursor(s.CursorPointer)).OnClick(func() {
										removeSubagentChip(st, sub)
									})
								})
						}
						for _, att := range vm.DraftAttachments {
							att := att
							ui.Row().
								Style(s.Padding(3, 8), s.Radius(radiusSM), s.Background(tok.SurfaceHigh), s.BorderWidth(1), s.BorderColor(tok.OutlineVar), s.Align(s.Center), s.Gap(5)).
								Children(func() {
									ui.Row().
										Label("Preview "+att.Name).
										Role(ui.RoleButton).
										Style(s.Align(s.Center), s.Gap(5), s.Cursor(s.CursorPointer)).
										OnClick(func() { st.openImageViewer(att.ID) }).
										Children(func() {
											icon("i-image", 11, tok.Primary)
											ui.Text(att.Name).Style(s.FontSize(11), s.TextColor(tok.FG))
											if att.Width > 0 && att.Height > 0 {
												ui.Textf("%dx%d", att.Width, att.Height).Style(s.FontSize(11), s.Font(fontMono), s.TextColor(tok.Faint))
											}
										})
									ui.Text("×").
										Label("Remove "+att.Name).
										Role(ui.RoleButton).
										Style(s.FontSize(12), s.TextColor(tok.Muted), s.Cursor(s.CursorPointer)).
										OnClick(func() { st.removeDraftAttachment(att.ID) })
								})
						}
					})
				})

				// Multi-line flush composer editor (click anywhere in card padding to focus)
				var ed *ui.TextAreaElement
				ui.Column().
					Style(s.Width(s.Fill), s.Padding(10, 12, 2, 12), s.Cursor(s.CursorText)).
					OnClick(func() {
						if ed != nil {
							ed.Focus()
						}
					}).
					Children(func() {
						ed = ui.TextAreaBase(st.composerText).
							Lines(2, 8).
							OnChange(func() {
								updateSuggestState(st, st.composerText.Peek())
							}).
							OnSubmit(func() {
								st.sendPrompt()
							}).
							OnTextKey(func(ev ui.TextKey) bool {
								return handleComposerTextKey(st, ev)
							})
						ed.Placeholder(func() string {
							vm := st.vm.Get()
							name := "Protonman"
							if vm.ActiveAgent != nil && strings.TrimSpace(vm.ActiveAgent.DisplayName) != "" {
								name = vm.ActiveAgent.DisplayName
							}
							return "Ask " + name + " anything… (@ file/agent, / command)"
						}).
							Label("Message composer").
							OnFocus(func(focused bool) { st.composerFocused.Set(focused) }).
							Style(s.Dynamic(func() s.Attr {
								tok := st.tokens.Get()
								return s.Of(
									s.Width(s.Fill),
									s.MinHeight(46),
									s.MaxHeight(180),
									s.Padding(2, 2),
									s.Background(s.Transparent),
									s.BorderWidth(0),
									s.TextColor(tok.FG),
									s.FontSize(13),
									s.LineHeight(1.48),
								)
							}))
						ui.Watch(st.composerFocusPending.Get, func(pending, _ bool) {
							if pending {
								st.composerFocusPending.Set(false)
								ed.Focus()
							}
						})
					})

				// Single-row compact options toolbar + context meter + round send/stop button
				ui.Row().Style(s.Width(s.Fill), s.Padding(0, 12, 0, 12), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(6)).Children(func() {
					ui.Dynamic(func() {
						vm := st.vm.Get()
						tok := st.tokens.Get()

						// Left: attach image, compact model, reasoning, permission mode, skills
						ui.Row().Style(s.Align(s.Center), s.Gap(5), s.Wrap(true), s.Grow(1), s.MinWidth(0)).Children(func() {
							if !vm.Runtime.SupportsImages {
								ui.Row().
									Role(ui.RoleButton).
									Label("Images not supported by active agent").
									Tooltip("Active agent does not advertise image support").
									Disabled(true).
									Style(s.Width(28), s.Height(28), s.Align(s.Center), s.Justify(s.Center), s.Radius(radiusSM), s.Opacity(0.45), s.Cursor(s.CursorDefault)).
									Children(func() {
										icon("i-image", 15, tok.Faint)
									})
							} else {
								ghostIconBtn(st, "i-image", "Attach images", func() {
									if st.pickImages == nil || st.ctrl == nil {
										return
									}
									targetKey := st.activeDraftKey(st.ctrl.Snapshot())
									st.mu.Lock()
									remaining := maxDraftAttachments - len(st.draftAttachmentsBySession[targetKey])
									st.mu.Unlock()
									go func() {
										paths, err := st.pickImages()
										if err != nil {
											st.post(func() {
												if st.ctrl != nil && st.activeDraftKey(st.ctrl.Snapshot()) == targetKey {
													st.composerError.Set(err.Error())
												}
												st.mu.Lock()
												st.draftErrorBySession[targetKey] = err.Error()
												st.mu.Unlock()
											})
											return
										}
										if len(paths) > 0 {
											if remaining <= 0 {
												st.post(func() {
													st.commitDraftAttachments(targetKey, nil, []string{fmt.Sprintf("Maximum %d images per prompt.", maxDraftAttachments)})
												})
												return
											}
											shots, errs := prepareDraftSnapshots(paths, remaining)
											st.post(func() { st.commitDraftAttachments(targetKey, shots, errs) })
										}
									}()
								})
							}

							// ACP agent picker popover (starts a new session on switch, preserving draft)
							renderComposerAgentPicker(st, tok, vm, composerStack)

							// Searchable, provider-grouped model picker popover
							activeAgentID := ""
							if vm.ActiveSession != nil {
								activeAgentID = vm.ActiveSession.AgentID
							}
							renderComposerModelPicker(st, tok, activeAgentID, vm.Runtime, composerStack)

							// Reasoning selector (unified 28px dark-theme control with friendly labels)
							rSig := ui.NewSignal(model.NonEmpty(vm.Runtime.Reasoning, "auto"))
							ui.SelectNamed(rSig, []string{"auto", "low", "medium", "high"}, func(v string) string {
								switch v {
								case "low":
									return "Low"
								case "medium":
									return "Medium"
								case "high":
									return "High"
								default:
									return "Auto"
								}
							}).Label("Reasoning").Tooltip("Reasoning effort").OnChange(func() {
								if st.ctrl != nil {
									st.ctrl.SetRuntimeReasoning(rSig.Peek())
								}
								st.syncNow()
							}).Style(s.Height(28), s.MinWidth(0), s.NoShrink(true), s.Padding(0, 8), s.Gap(6), s.Radius(radiusSM), s.Background(tok.SurfaceLow), s.BorderWidth(1), s.BorderColor(tok.OutlineVar), s.TextColor(tok.FG), s.FontSize(11.5))

							// Permission mode selector
							pSig := ui.NewSignal(model.NonEmpty(vm.Runtime.PermissionMode, "ask"))
							ui.SelectNamed(pSig, []string{"ask", "plan", "always-approve"}, func(v string) string {
								switch v {
								case "plan":
									return "Plan"
								case "always-approve":
									return "Auto-approve"
								default:
									return "Ask"
								}
							}).Label("Permission mode").Tooltip("Permission mode").OnChange(func() {
								if st.ctrl != nil {
									st.ctrl.SetRuntimePermissionMode(pSig.Peek())
								}
								st.syncNow()
							}).Style(s.Height(28), s.MinWidth(0), s.NoShrink(true), s.Padding(0, 8), s.Gap(6), s.Radius(radiusSM), s.Background(tok.SurfaceLow), s.BorderWidth(1), s.BorderColor(tok.OutlineVar), s.TextColor(tok.FG), s.FontSize(11.5))

							// Skills picker toggle button
							skillLabel := "Skills"
							activeSkills := 0
							for _, sk := range vm.Inspector.Skills {
								if sk.Active {
									activeSkills++
								}
							}
							if activeSkills > 0 {
								skillLabel = fmt.Sprintf("Skills (%d)", activeSkills)
							}
							activeSID := ""
							if vm.ActiveSession != nil {
								activeSID = vm.ActiveSession.ID
							}
							skillsOpen := ui.NewSignal(st.composerMenu.Peek() == "skills")
							btn := pillButton(st, skillLabel, skillsOpen.Peek(), func() {
								if st.composerMenu.Peek() == "skills" {
									st.composerMenu.Set("")
									skillsOpen.Set(false)
								} else {
									st.agentPickerOpen.Set(false)
									st.modelPickerOpen.Set(false)
									st.composerMenu.Set("skills")
									skillsOpen.Set(true)
								}
							}).Style(s.Height(28))
							ui.Popover(btn, skillsOpen, func(panel ui.Element) {
								panel.Style(s.Width(280), s.Padding(8), s.Gap(4), s.Background(tok.SurfaceContainer), s.BorderWidth(1), s.BorderColor(tok.Outline), s.Radius(radiusMD))
								if len(vm.Inspector.Skills) == 0 {
									ui.Text("No skills discovered").Style(s.FontSize(12), s.TextColor(tok.Faint), s.Padding(4))
									return
								}
								for _, sk := range vm.Inspector.Skills {
									sk := sk
									checked := ui.NewSignal(sk.Active)
									ui.Checkbox(checked, sk.Name).OnChange(func() {
										if st.ctrl != nil {
											st.ctrl.ToggleSkill(activeSID, sk.Name)
										}
										st.syncNow()
									})
								}
							})
						})

						// Right: Context window meter + round Send / Stop button
						ui.Row().Style(s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
							if vm.Inspector.ContextLimit > 0 {
								pct := min(100, int((vm.Inspector.ContextUsed*100)/max(1, vm.Inspector.ContextLimit)))
								fillColor := tok.Primary
								if pct >= 92 {
									fillColor = tok.Danger
								} else if pct >= 80 {
									fillColor = tok.Warn
								}
								tip := fmt.Sprintf("Context window: %s / %s tokens (%d%%)", formatCompactTokens(vm.Inspector.ContextUsed), formatCompactTokens(vm.Inspector.ContextLimit), pct)
								ui.Row().Tooltip(tip).Style(s.Align(s.Center), s.Gap(5), s.NoShrink(true)).Children(func() {
									ui.Box().Style(s.Width(36), s.Height(4), s.Radius(2), s.Background(tok.SurfaceHigh), s.Overflow(s.Clip)).Children(func() {
										ui.Box().Style(s.Width(float32(36*pct)/100), s.Height(4), s.Background(fillColor))
									})
									ui.Textf("%d%%", pct).Style(s.FontSize(11), s.Font(fontMono), s.TextColor(tok.Muted), s.NoWrap(true))
								})
							}
							if vm.SessionBusy {
								roundIconBtn(st, "i-stop", "Stop", "danger", func() {
									if st.ctrl != nil {
										st.ctrl.CancelPrompt()
									}
									st.syncNow()
								})
							} else {
								canSend := strings.TrimSpace(st.composerText.Get()) != "" || len(vm.DraftAttachments) > 0
								btn := roundIconBtn(st, "i-send", "Send", "primary", func() {
									st.sendPrompt()
								})
								if !canSend {
									btn.Disabled(true).Style(s.Opacity(0.42), s.Cursor(s.CursorDefault))
								}
							}
						})
					})
				})
			})

			// Shortcut / busy hint footer line matching Wails ComposerBusyHint
			ui.Dynamic(func() {
				vm := st.vm.Get()
				tok := st.tokens.Get()
				ui.Row().Style(s.Width(s.Fill), s.Padding(0, 4), s.Align(s.Center), s.Gap(6)).Children(func() {
					if vm.SessionBusy {
						statusDot(st, "online", 6)
						if vm.CanSteer {
							ui.Text("Running… ⏎ steer active turn · Stop to cancel").Style(s.FontSize(11), s.TextColor(tok.Muted))
						} else {
							ui.Text("Running… use Stop to cancel the active turn").Style(s.FontSize(11), s.TextColor(tok.Muted))
						}
					} else {
						ui.Text("⏎ send · ⇧⏎ newline · / commands · @ files or agents").Style(s.FontSize(11), s.TextColor(tok.Faint))
					}
				})
			})
		})
	})
}

func currentSuggestions(st *appStore) []model.ComposerSuggestItem {
	if st.ctrl == nil {
		return nil
	}
	mode := st.suggestMode.Peek()
	query := st.suggestQuery.Peek()
	snap := st.ctrl.Snapshot()
	workDir, agentID, isLocal, commands, skills := desktopview.ActiveSessionContext(snap)
	if mode == "/" {
		if strings.HasPrefix(strings.ToLower(query), "skill ") {
			return desktopview.BuildSkillSuggestions(skills, strings.TrimSpace(query[6:]))
		}
		return desktopview.BuildSlashSuggestions(commands, query)
	}
	includeAgents := agentID == "" || agentID == "protonman"
	return desktopview.BuildMentionSuggestionsWithAgents(workDir, isLocal, includeAgents, query)
}

func renderSuggestList(st *appStore, panel ui.Element) {
	panel.Style(s.Dynamic(func() s.Attr {
		tok := st.tokens.Get()
		return s.Of(
			s.Width(500),
			s.MaxWidth(760),
			s.Radius(radiusMD),
			s.Background(tok.SurfaceContainer),
			s.BorderWidth(1),
			s.BorderColor(tok.Outline),
			s.Overflow(s.Clip),
		)
	}))
	ui.Dynamic(func() {
		tok := st.tokens.Get()
		_ = st.suggestMode.Get()
		_ = st.suggestQuery.Get()
		selIdx := st.suggestIndex.Get()
		items := currentSuggestions(st)
		if len(items) == 0 {
			ui.Row().Style(s.Width(s.Fill), s.Padding(12, 14), s.Justify(s.Center)).Children(func() {
				ui.Text("No matching suggestions").Style(s.FontSize(12), s.TextColor(tok.Faint))
			})
			return
		}
		if selIdx < 0 || selIdx >= len(items) {
			selIdx = 0
		}
		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(252)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(6), s.Gap(2)).Children(func() {
				for i, it := range items {
					it := it
					desc := strings.Join(strings.Fields(it.Description), " ")
					bg := s.Transparent
					if i == selIdx {
						bg = tok.PrimaryContainer
					}
					ui.Row().
						Label(it.Label).
						Role(ui.RoleButton).
						Tooltip(model.NonEmpty(desc, it.Label)).
						Style(s.Width(s.Fill), s.Padding(6, 8), s.Radius(radiusSM), s.Background(bg), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8), s.Cursor(s.CursorPointer), s.Hover(s.Background(tok.SurfaceHigh))).
						OnClick(func() { applySuggestion(st, it) }).
						Children(func() {
							ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Grow(1), s.MinWidth(0)).Children(func() {
								icon(model.NonEmpty(it.Icon, "i-file"), 12, tok.Primary)
								ui.Text(it.Label).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tok.FG), s.NoWrap(true), s.NoShrink(true))
								if desc != "" {
									ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
										ui.Text(desc).Style(s.Width(s.Fill), s.FontSize(11), s.TextColor(tok.Faint), styleTruncate)
									})
								}
							})
							if it.Badge != "" {
								ui.Text(it.Badge).Style(s.FontSize(11), s.TextColor(tok.Muted), s.NoShrink(true))
							}
						})
				}
			})
		})
		pickerFooter(tok, nil, func() {
			ui.Box()
			ui.Text("↑↓ navigate · ⏎ insert · esc").Style(s.FontSize(11), s.TextColor(tok.Faint))
		})
	})
}

func updateSuggestState(st *appStore, val string) {
	if val == "" {
		st.suggestOpen.Set(false)
		return
	}
	if strings.HasPrefix(val, "/") && !strings.Contains(val, "\n") {
		st.suggestMode.Set("/")
		st.suggestQuery.Set(strings.TrimPrefix(val, "/"))
		st.suggestIndex.Set(0)
		st.suggestOpen.Set(true)
		return
	}
	// Check trailing @token (including quoted @"path with spaces)
	if idx := strings.LastIndexByte(val, '@'); idx >= 0 {
		if idx == 0 || val[idx-1] == ' ' || val[idx-1] == '\n' || val[idx-1] == '\t' {
			token := val[idx+1:]
			if strings.HasPrefix(token, `"`) {
				inner := token[1:]
				if !strings.ContainsAny(inner, "\n\t") && !strings.HasSuffix(inner, `"`) {
					st.suggestMode.Set("@")
					st.suggestQuery.Set(inner)
					st.suggestIndex.Set(0)
					st.suggestOpen.Set(true)
					return
				}
			} else if !strings.ContainsAny(token, " \t\n") {
				st.suggestMode.Set("@")
				st.suggestQuery.Set(token)
				st.suggestIndex.Set(0)
				st.suggestOpen.Set(true)
				return
			}
		}
	}
	st.suggestOpen.Set(false)
}

func applySuggestion(st *appStore, it model.ComposerSuggestItem) {
	cur := st.composerText.Peek()
	if it.Kind == "agent" {
		name := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(it.InsertValue), "@"))
		name = strings.TrimSpace(name)
		if name != "" && name != "universal" {
			subs := append([]string(nil), st.requestedSubagents.Peek()...)
			found := false
			for _, sName := range subs {
				if sName == name {
					found = true
					break
				}
			}
			if !found {
				subs = append(subs, name)
				st.requestedSubagents.Set(subs)
			}
		}
		if idx := strings.LastIndexByte(cur, '@'); idx >= 0 {
			st.composerText.Set(cur[:idx])
		}
		st.suggestOpen.Set(false)
		return
	}
	if st.suggestMode.Peek() == "/" {
		st.composerText.Set(it.InsertValue)
	} else if idx := strings.LastIndexByte(cur, '@'); idx >= 0 {
		st.composerText.Set(cur[:idx] + it.InsertValue)
	}
	st.suggestOpen.Set(false)
}

func mergeSubagentChipsIntoPrompt(text string, chips []string) string {
	if len(chips) == 0 {
		return text
	}
	typed := make(map[string]struct{})
	for _, tok := range strings.Fields(text) {
		if !strings.HasPrefix(tok, "@") {
			continue
		}
		name := strings.TrimRight(strings.TrimPrefix(tok, "@"), ".,!?:;")
		name = strings.ToLower(strings.TrimPrefix(name, "agent:"))
		if name != "" {
			typed[name] = struct{}{}
		}
	}
	var prefix []string
	seen := make(map[string]struct{}, len(chips))
	for _, raw := range chips {
		name := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(raw), "@"))
		if name == "" || name == "universal" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		if _, exists := typed[name]; exists {
			continue
		}
		prefix = append(prefix, "@"+name)
	}
	if len(prefix) == 0 {
		return text
	}
	joined := strings.Join(prefix, " ")
	if strings.TrimSpace(text) == "" {
		return joined
	}
	return joined + " " + text
}

func removeSubagentChip(st *appStore, name string) {
	cur := st.requestedSubagents.Peek()
	out := make([]string, 0, len(cur))
	for _, sName := range cur {
		if sName != name {
			out = append(out, sName)
		}
	}
	st.requestedSubagents.Set(out)
}

func handleComposerTextKey(st *appStore, ev ui.TextKey) bool {
	if ev.Key == ui.KeyV && ev.Mods == ui.Cmd {
		return tryPasteClipboardImages(st)
	}
	if st.suggestOpen.Peek() {
		switch ev.Key {
		case ui.KeyDown:
			items := currentSuggestions(st)
			if len(items) > 0 {
				st.suggestIndex.Update(func(i int) int { return (i + 1) % len(items) })
			}
			return true
		case ui.KeyUp:
			items := currentSuggestions(st)
			if len(items) > 0 {
				st.suggestIndex.Update(func(i int) int { return (i - 1 + len(items)) % len(items) })
			}
			return true
		case ui.KeyEnter:
			if ev.Mods == 0 {
				items := currentSuggestions(st)
				if len(items) > 0 {
					idx := st.suggestIndex.Peek()
					if idx < 0 || idx >= len(items) {
						idx = 0
					}
					applySuggestion(st, items[idx])
					return true
				}
			}
		case ui.KeyEscape:
			st.suggestOpen.Set(false)
			return true
		}
	}
	if ev.Key == ui.KeyEnter && ev.Mods == 0 && !st.suggestOpen.Peek() {
		st.sendPrompt()
		return true
	}
	return false
}

func tryPasteClipboardImages(st *appStore) bool {
	st.mu.Lock()
	c := st.ctx
	st.mu.Unlock()
	if c == nil {
		return false
	}
	cb := c.Clipboard()
	data := cb.Data(transfer.FileList, transfer.URIList, transfer.PNG)
	if files, err := data.Files(); err == nil && len(files) > 0 {
		var imgFiles []string
		for _, f := range files {
			if strings.HasSuffix(strings.ToLower(f), ".png") ||
				strings.HasSuffix(strings.ToLower(f), ".jpg") ||
				strings.HasSuffix(strings.ToLower(f), ".jpeg") ||
				strings.HasSuffix(strings.ToLower(f), ".webp") ||
				strings.HasSuffix(strings.ToLower(f), ".gif") {
				imgFiles = append(imgFiles, f)
			}
		}
		if len(imgFiles) > 0 {
			if st.ctrl != nil {
				targetKey := st.activeDraftKey(st.ctrl.Snapshot())
				st.addDraftAttachmentPathsAsync(targetKey, imgFiles)
			}
			return true
		}
	}
	if raw, err := data.Read(transfer.PNG); err == nil && len(raw) > 0 {
		st.addDraftAttachmentBytes("clipboard.png", raw, "image/png")
		return true
	}
	return false
}
