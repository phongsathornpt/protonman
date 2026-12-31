//go:build desktop_mygo

package mygoui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

func renderRequests(st *appStore) {
	ui.Dynamic(func() {
		vm := st.vm.Get()
		tok := st.tokens.Get()
		if len(vm.Permissions) == 0 && len(vm.Questions) == 0 {
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(0, 20, 8, 20), s.Gap(8), s.NoShrink(true)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(820), s.Gap(8)).Children(func() {
				for _, perm := range vm.Permissions {
					renderPermissionCard(st, tok, perm)
				}
				for _, q := range vm.Questions {
					renderQuestionCard(st, tok, q)
				}
			})
		})
	})
}

func renderPermissionCard(st *appStore, tok CatppuccinTokens, p model.PermissionCard) {
	allowOnceID := ""
	denyID := ""
	for _, opt := range p.Options {
		low := strings.ToLower(opt.Kind)
		if allowOnceID == "" && low == "allow_once" {
			allowOnceID = opt.ID
		} else if denyID == "" && (low == "reject_once" || low == "reject_always") {
			denyID = opt.ID
		}
	}

	ui.Column().
		Focusable().
		Label(model.NonEmpty(p.Title, "Permission required")).
		Style(
			s.Width(s.Fill),
			s.Padding(12, 14),
			s.Radius(radiusMD),
			s.Background(tok.SurfaceContainer),
			s.BorderWidth(1),
			s.BorderColor(tok.Warn),
			s.Gap(8),
		).
		OnKey(func(ev ui.KeyEvent) bool {
			if ev.Key == ui.KeyEnter && allowOnceID != "" && st.ctrl != nil {
				st.ctrl.ResolvePermission(p.RequestID, allowOnceID)
				st.syncNow()
				return true
			}
			if ev.Key == ui.KeyEscape && denyID != "" && st.ctrl != nil {
				st.ctrl.ResolvePermission(p.RequestID, denyID)
				st.syncNow()
				return true
			}
			return false
		}).
		Children(func() {
			ui.Row().Style(styleRowBetween, s.Gap(8)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Grow(1), s.MinWidth(0)).Children(func() {
					icon("i-shield", 14, tok.Warn)
					ui.Text(model.NonEmpty(p.Title, "Permission required")).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(tok.FG), styleTruncate)
				})
				ui.Row().Style(s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
					if model.IsMCPToolName(p.ToolName) {
						badgePill(st, "MCP", "mcp")
					}
					if p.Risk != "" {
						badgePill(st, strings.ToLower(p.Risk), strings.ToLower(p.Risk))
					}
					if p.AgentID != "" && p.AgentID != "protonman" && p.AgentName != "" {
						badgePill(st, p.AgentName, "info")
					}
				})
			})
			if p.Command != "" {
				ui.Row().Style(s.Width(s.Fill), s.Padding(6, 10), s.Radius(radiusSM), s.Background(tok.SurfaceLowest), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Text(p.Command).Style(s.Font(fontMono), s.FontSize(11.5), s.TextColor(tok.FG), s.Grow(1)).Selectable()
					copyButton(st, p.Command, "Copy permission command")
				})
			} else if p.Detail != "" && !(p.RawJSON != "" && strings.HasPrefix(p.Detail, "Tool request:\n")) {
				ui.Text(p.Detail).Style(s.FontSize(12), s.TextColor(tok.Muted))
			}
			if p.RawJSON != "" {
				ui.Dynamic(func() {
					_ = st.toolRev.Get()
					key := "perm-raw:" + p.RequestID
					rawOpen := st.isToolOpen(key, false)
					chev := "i-chev-right"
					if rawOpen {
						chev = "i-chev-down"
					}
					ui.Row().
						Label("Show raw parameters (JSON)").
						Role(ui.RoleButton).
						Style(s.Gap(4), s.Align(s.Center), s.Cursor(s.CursorPointer)).
						OnClick(func() { st.toggleToolOpen(key, rawOpen) }).
						Children(func() {
							icon(chev, 10, tok.Faint)
							ui.Text("Show raw parameters (JSON)").Style(s.FontSize(11), s.TextColor(tok.Faint))
						})
					if rawOpen {
						renderToolTextOutput(tok, p.RawJSON)
					}
				})
			}
			ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Wrap(true)).Children(func() {
				for _, opt := range p.Options {
					opt := opt
					low := strings.ToLower(opt.Kind)
					bg := tok.SurfaceHigh
					fg := tok.FG
					border := tok.OutlineVar
					hint := ""
					if strings.Contains(low, "allow") {
						bg = tok.Primary
						fg = tok.OnPrimary
						border = tok.Primary
						if low == "allow_once" {
							hint = "Enter"
						}
					} else if strings.Contains(low, "reject") || strings.Contains(low, "deny") {
						bg = tok.DangerContainer
						fg = tok.Danger
						border = tok.Danger
						if opt.ID == denyID {
							hint = "Esc"
						}
					}
					ui.Row().
						Label(opt.Name).
						Role(ui.RoleButton).
						Style(
							s.Padding(6, 12), s.Radius(radiusSM),
							s.BorderWidth(1), s.BorderColor(border),
							s.Background(bg), s.Align(s.Center), s.Gap(6),
							s.Cursor(s.CursorPointer), s.Hover(s.Opacity(0.92)),
						).
						OnClick(func() {
							if st.ctrl != nil {
								st.ctrl.ResolvePermission(p.RequestID, opt.ID)
							}
							st.syncNow()
						}).
						Children(func() {
							ui.Text(opt.Name).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(fg), s.NoWrap(true))
							if hint != "" {
								ui.Text(hint).Style(s.FontSize(11), s.Font(fontMono), s.TextColor(fg), s.NoWrap(true))
							}
						})
				}
			})
		})
}

func ensureQuestionDraftLocked(st *appStore, reqID string, total int) *questionDraft {
	d, ok := st.questionDrafts[reqID]
	if !ok {
		d = &questionDraft{
			Answers:   make([]string, total),
			Questions: make([]string, total),
			OtherText: ui.NewSignal(""),
		}
		st.questionDrafts[reqID] = d
	}
	if d.OtherText == nil {
		d.OtherText = ui.NewSignal("")
	}
	return d
}

func resolveQuestionTexts(st *appStore, reqID string, d *questionDraft, fallback string) []string {
	total := len(d.Answers)
	out := make([]string, total)
	copy(out, d.Questions)
	if st.ctrl != nil {
		for _, req := range st.ctrl.Snapshot().State.QuestionInbox {
			if req.RequestID != reqID {
				continue
			}
			for i := 0; i < len(out) && i < len(req.Questions); i++ {
				if strings.TrimSpace(out[i]) == "" {
					out[i] = req.Questions[i].Question
				}
			}
			break
		}
	}
	for i := range out {
		if strings.TrimSpace(out[i]) == "" {
			out[i] = fallback
		}
	}
	return out
}

func renderQuestionCard(st *appStore, tok CatppuccinTokens, q model.QuestionCard) {
	if strings.TrimSpace(q.Question) == "" {
		return
	}
	stepIdx := q.StepIndex
	total := max(1, q.TotalCount)
	isLast := stepIdx+1 >= total
	st.mu.Lock()
	draft := ensureQuestionDraftLocked(st, q.RequestID, total)
	if stepIdx >= 0 {
		for len(draft.Questions) <= stepIdx {
			draft.Questions = append(draft.Questions, "")
		}
		draft.Questions[stepIdx] = q.Question
	}
	collapsed := draft.Collapsed
	otherText := draft.OtherText
	st.mu.Unlock()

	submitAnswer := func(ans string) {
		st.mu.Lock()
		d := ensureQuestionDraftLocked(st, q.RequestID, total)
		for len(d.Answers) <= stepIdx {
			d.Answers = append(d.Answers, "")
		}
		for len(d.Questions) <= stepIdx {
			d.Questions = append(d.Questions, "")
		}
		d.Answers[stepIdx] = ans
		d.Questions[stepIdx] = q.Question
		if !isLast {
			d.Step = stepIdx + 1
			d.OtherText.Set("")
			st.mu.Unlock()
			st.syncNow()
			return
		}
		qCopy := &questionDraft{
			Answers:   append([]string(nil), d.Answers...),
			Questions: append([]string(nil), d.Questions...),
		}
		delete(st.questionDrafts, q.RequestID)
		st.mu.Unlock()
		qTexts := resolveQuestionTexts(st, q.RequestID, qCopy, q.Question)
		answers := make([]desktopstate.QuestionAnswerItem, 0, len(qCopy.Answers))
		lastAnswer := ""
		for i, a := range qCopy.Answers {
			answers = append(answers, desktopstate.QuestionAnswerItem{
				Question: qTexts[i],
				Answer:   a,
			})
			lastAnswer = a
		}
		if st.ctrl != nil {
			st.ctrl.ResolveQuestion(q.RequestID, desktopstate.QuestionResponse{
				Status:  "answered",
				Answer:  lastAnswer,
				Answers: answers,
			})
		}
		st.syncNow()
	}

	skipAll := func() {
		st.mu.Lock()
		delete(st.questionDrafts, q.RequestID)
		st.mu.Unlock()
		if st.ctrl != nil {
			st.ctrl.ResolveQuestion(q.RequestID, desktopstate.QuestionResponse{Status: "declined"})
		}
		st.syncNow()
	}

	card := ui.Column().
		Focusable().
		Label(q.Question).
		Style(
			s.Width(s.Fill),
			s.Padding(12, 14),
			s.Radius(radiusMD),
			s.Background(tok.SurfaceContainer),
			s.BorderWidth(1),
			s.BorderColor(tok.Primary),
			s.Gap(8),
		).OnKey(func(ev ui.KeyEvent) bool {
		if ev.Key == ui.KeyEscape {
			skipAll()
			return true
		}
		if ev.Key >= ui.Key1 && ev.Key <= ui.Key9 {
			idx := int(ev.Key - ui.Key1)
			if idx < len(q.Options) {
				submitAnswer(q.Options[idx])
				return true
			}
		}
		if ev.Key == ui.KeyRight && !isLast {
			st.mu.Lock()
			d, ok := st.questionDrafts[q.RequestID]
			if !ok {
				d = &questionDraft{Answers: make([]string, total)}
				st.questionDrafts[q.RequestID] = d
			}
			d.Step = stepIdx + 1
			st.mu.Unlock()
			st.syncNow()
			return true
		}
		if ev.Key == ui.KeyLeft && stepIdx > 0 {
			st.mu.Lock()
			if d, ok := st.questionDrafts[q.RequestID]; ok {
				d.Step = stepIdx - 1
			}
			st.mu.Unlock()
			st.syncNow()
			return true
		}
		return false
	})

	card.Children(func() {
		ui.Row().Style(styleRowBetween).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Grow(1), s.MinWidth(0)).Children(func() {
				icon("i-help", 14, tok.Primary)
				ui.Text(q.Question).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(tok.FG), styleTruncate)
				if q.AgentID != "" && q.AgentID != "protonman" && q.AgentName != "" {
					badgePill(st, q.AgentName, "info")
				}
			})
			ui.Row().Style(s.Align(s.Center), s.Gap(4), s.NoShrink(true)).Children(func() {
				qChev := "i-chev-down"
				qLabel := "Collapse question"
				if collapsed {
					qChev = "i-chev-right"
					qLabel = "Expand question"
				}
				ghostIconBtn(st, qChev, qLabel, func() {
					st.mu.Lock()
					d := ensureQuestionDraftLocked(st, q.RequestID, total)
					d.Collapsed = !d.Collapsed
					st.mu.Unlock()
					st.revision.Update(func(n int) int { return n + 1 })
					st.syncNow()
				})
				ghostIconBtn(st, "i-close", "Cancel questionnaire", skipAll)
			})
		})

		if collapsed {
			return
		}

		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			for i, opt := range q.Options {
				opt := opt
				rec := q.IsRecommended(opt, i)
				numBG := tok.SurfaceHigh
				numFG := tok.Muted
				if rec {
					numBG = tok.PrimaryContainer
					numFG = tok.Primary
				}
				ui.Row().
					Label(opt).
					Role(ui.RoleButton).
					Style(
						s.Width(s.Fill),
						s.Padding(7, 10),
						s.Radius(radiusSM),
						s.Background(tok.SurfaceLow),
						s.BorderWidth(1),
						s.BorderColor(tok.OutlineVar),
						s.Align(s.Center),
						s.Gap(8),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(tok.SurfaceHigh)),
					).
					OnClick(func() { submitAnswer(opt) }).
					Children(func() {
						ui.Box().Style(s.Width(20), s.Height(20), s.Radius(radiusXS), s.Background(numBG), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
							ui.Text(fmt.Sprintf("%d", i+1)).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(numFG))
						})
						ui.Text(opt).Style(s.FontSize(12), s.TextColor(tok.FG), s.Grow(1))
						if rec {
							badgePill(st, "Recommended", "accent")
						}
					})
			}

			submitLabel := "Submit"
			if !isLast {
				submitLabel = "Next"
			}
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.PaddingTop(2)).Children(func() {
				ui.Box().Style(s.Width(20), s.Height(20), s.Radius(radiusXS), s.Background(tok.SurfaceHigh), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
					ui.Text(fmt.Sprintf("%d", len(q.Options)+1)).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(tok.Muted))
				})
				ui.TextInput(otherText).
					OnSubmit(func() {
						if v := strings.TrimSpace(otherText.Peek()); v != "" {
							submitAnswer(v)
						}
					}).
					Placeholder("Other (write your answer)…").
					Label("Other answer").
					Style(s.Grow(1), s.FontSize(12))
				actionButton(st, submitLabel, "primary", func() {
					if v := strings.TrimSpace(otherText.Peek()); v != "" {
						submitAnswer(v)
					}
				})
			})
		})

		// Segmented progress bar + Back / Skip footer
		ui.Row().Style(styleRowBetween).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				for seg := 0; seg < total; seg++ {
					bg := tok.SurfaceHigh
					if seg <= stepIdx {
						bg = tok.Primary
					}
					ui.Box().Style(s.Width(22), s.Height(4), s.Radius(2), s.Background(bg))
				}
				if total > 1 {
					ui.Textf("Question %d of %d", stepIdx+1, total).Style(s.FontSize(11), s.TextColor(tok.Faint))
				}
			})
			ui.Row().Style(s.Gap(6)).Children(func() {
				if stepIdx > 0 {
					actionButton(st, "Back", "ghost", func() {
						st.mu.Lock()
						if d, ok := st.questionDrafts[q.RequestID]; ok {
							d.Step = stepIdx - 1
							d.OtherText.Set("")
						}
						st.mu.Unlock()
						st.syncNow()
					})
				}
				actionButton(st, "Skip", "ghost", skipAll)
			})
		})
	})
}
