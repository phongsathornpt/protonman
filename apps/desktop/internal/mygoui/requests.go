//go:build desktop_mygo

package mygoui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/display"
	"github.com/lobehub/lobe-mygo/pkg/field"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/lobehub/lobe-mygo/pkg/nav"
	"github.com/lobehub/lobe-mygo/pkg/theme"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

func renderRequests(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	vm := st.vm
	if len(vm.Permissions) == 0 && len(vm.Questions) == 0 {
		return
	}
	allowKeys := !st.modalOpen && !st.suggestOpen && !st.searchOpen && !st.terminalFocused && !c.FocusTakesText()
	ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(0, 20, 8, 20).Gap(8).Shrink(0).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(820).Gap(8).Children(func() {
			for i, perm := range vm.Permissions {
				renderPermissionCard(c, st, tok, perm, allowKeys && i == 0)
			}
			for i, q := range vm.Questions {
				renderQuestionCard(c, st, tok, q, allowKeys && len(vm.Permissions) == 0 && i == 0)
			}
		})
	})
}

func skipQuestionRequest(st *appStore, requestID string) {
	st.mu.Lock()
	delete(st.questionDrafts, requestID)
	st.mu.Unlock()
	if st.ctrl != nil {
		st.ctrl.ResolveQuestion(requestID, desktopstate.QuestionResponse{Status: "declined"})
	}
	st.syncNow()
}

func renderPermissionCard(c *ui.Context, st *appStore, tok CatppuccinTokens, p model.PermissionCard, handleKeys bool) {
	allowOnceID := ""
	for _, opt := range p.Options {
		low := strings.ToLower(opt.Kind)
		if allowOnceID == "" && low == "allow_once" {
			allowOnceID = opt.ID
		}
	}

	if handleKeys && allowOnceID != "" && c.Shortcut(0, ui.KeyEnter) {
		if st.ctrl != nil {
			st.ctrl.ResolvePermission(p.RequestID, allowOnceID)
		}
		st.syncNow()
	}

	layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).
		FillWidth().
		Padding(12, 14).
		Border(1, tok.Warn).
		Gap(8).
		Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(8).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(6).Grow(1).MinWidth(0).Children(func() {
					icon(c, "i-shield", 14, tok.Warn)
					ui.Text(c, model.NonEmpty(p.Title, "Permission required")).FontSize(12.5).FontWeight(600).TextColor(tok.FG).NoWrap()
				})
				ui.Row(c).AlignItems(ui.Center).Gap(6).Shrink(0).Children(func() {
					if model.IsMCPToolName(p.ToolName) {
						badgePill(c, "MCP", "mcp")
					}
					if p.Risk != "" {
						badgePill(c, strings.ToLower(p.Risk), strings.ToLower(p.Risk))
					}
					if p.AgentID != "" && p.AgentID != "protonman" && p.AgentName != "" {
						badgePill(c, p.AgentName, "info")
					}
				})
			})
			if p.Command != "" {
				renderCommandSnippet(c, p.Command)
			} else if p.Detail != "" && !(p.RawJSON != "" && strings.HasPrefix(p.Detail, "Tool request:\n")) {
				ui.Text(c, p.Detail).FontSize(12).TextColor(tok.Muted)
			}
			if p.RawJSON != "" {
				key := "perm-raw:" + p.RequestID
				openMap := map[string]bool{key: st.isToolOpen(key, false)}
				display.Accordion(c, openMap, display.AccordionProps{
					Variant:   display.AccordionBorderless,
					Indicator: display.AccordionIndicatorStart,
					Items:     []display.AccordionItem{{Key: key, Title: "Show raw parameters (JSON)"}},
				}, func(_ string) {
					renderToolTextOutput(c, tok, p.RawJSON)
				})
				st.mu.Lock()
				st.openToolIDs[key] = openMap[key]
				st.mu.Unlock()
			}
			ui.Row(c).Gap(8).Justify(ui.End).Wrap().Children(func() {
				for _, opt := range p.Options {
					opt := opt
					low := strings.ToLower(opt.Kind)
					tone := "default"
					hint := ""
					if strings.Contains(low, "allow") {
						tone = "primary"
						if low == "allow_once" {
							hint = "Enter"
						}
					} else if strings.Contains(low, "reject") || strings.Contains(low, "deny") {
						tone = "danger"
						hint = "Esc"
					}
					ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
						actionButton(c, tok, opt.Name, tone, func() {
							if st.ctrl != nil {
								st.ctrl.ResolvePermission(p.RequestID, opt.ID)
							}
							st.syncNow()
						})
						if hint != "" {
							kbdCap(c, hint)
						}
					})
				}
			})
		})
}

func renderQuestionCard(c *ui.Context, st *appStore, tok CatppuccinTokens, q model.QuestionCard, handleKeys bool) {
	if strings.TrimSpace(q.Question) == "" {
		return
	}
	stepIdx := q.StepIndex
	total := max(1, q.TotalCount)
	isLast := stepIdx+1 >= total

	st.mu.Lock()
	d, ok := st.questionDrafts[q.RequestID]
	if !ok {
		d = &questionDraft{Answers: make([]string, total)}
		st.questionDrafts[q.RequestID] = d
	}
	for len(d.Answers) <= stepIdx {
		d.Answers = append(d.Answers, "")
	}
	otherVal := d.Answers[stepIdx]
	st.mu.Unlock()

	submitAnswer := func(ans string) {
		st.mu.Lock()
		dr, exists := st.questionDrafts[q.RequestID]
		if !exists {
			dr = &questionDraft{Answers: make([]string, total)}
			st.questionDrafts[q.RequestID] = dr
		}
		for len(dr.Answers) <= stepIdx {
			dr.Answers = append(dr.Answers, "")
		}
		dr.Answers[stepIdx] = ans
		if !isLast {
			dr.Step = stepIdx + 1
			st.mu.Unlock()
			st.syncNow()
			return
		}
		answers := make([]desktopstate.QuestionAnswerItem, 0, len(dr.Answers))
		lastAnswer := ""
		for _, a := range dr.Answers {
			answers = append(answers, desktopstate.QuestionAnswerItem{
				Question: q.Question,
				Answer:   a,
			})
			lastAnswer = a
		}
		delete(st.questionDrafts, q.RequestID)
		st.mu.Unlock()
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
		skipQuestionRequest(st, q.RequestID)
	}

	// Keyboard shortcuts (Esc is dispatched centrally in shell.go to avoid double-firing):
	// 1-9 answer, Left/Right navigate steps, Enter picks recommended or first option.
	if handleKeys {
		for k := ui.Key1; k <= ui.Key9; k++ {
			idx := int(k - ui.Key1)
			if idx < len(q.Options) && c.Shortcut(0, k) {
				submitAnswer(q.Options[idx])
				break
			}
		}
		if len(q.Options) > 0 && c.Shortcut(0, ui.KeyEnter) {
			chosen := q.Options[0]
			for i, opt := range q.Options {
				if q.IsRecommended(opt, i) {
					chosen = opt
					break
				}
			}
			submitAnswer(chosen)
		}
		if !isLast && c.Shortcut(0, ui.KeyRight) {
			st.mu.Lock()
			if dr, exists := st.questionDrafts[q.RequestID]; exists {
				dr.Step = stepIdx + 1
			}
			st.mu.Unlock()
			st.syncNow()
		}
		if stepIdx > 0 && c.Shortcut(0, ui.KeyLeft) {
			st.mu.Lock()
			if dr, exists := st.questionDrafts[q.RequestID]; exists {
				dr.Step = stepIdx - 1
			}
			st.mu.Unlock()
			st.syncNow()
		}
	}

	layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).
		FillWidth().
		Padding(12, 14).
		Border(1, tok.Primary).
		Gap(8).
		Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(6).Grow(1).MinWidth(0).Children(func() {
					icon(c, "i-help", 14, tok.Primary)
					ui.Text(c, q.Question).FontSize(12.5).FontWeight(600).TextColor(tok.FG).NoWrap()
					if q.AgentID != "" && q.AgentID != "protonman" && q.AgentName != "" {
						badgePill(c, q.AgentName, "info")
					}
				})
				ui.Row(c).AlignItems(ui.Center).Gap(4).Shrink(0).Children(func() {
					qChev := "i-chev-down"
					qLabel := "Collapse question"
					if st.questionCollapsed {
						qChev = "i-chev-right"
						qLabel = "Expand question"
					}
					ghostIconBtn(c, qChev, qLabel, func() {
						st.questionCollapsed = !st.questionCollapsed
					})
					ghostIconBtn(c, "i-close", "Cancel questionnaire", skipAll)
				})
			})

			if st.questionCollapsed {
				return
			}

			if total > 1 {
				items := make([]nav.StepItem, total)
				for i := 0; i < total; i++ {
					items[i] = nav.StepItem{Title: fmt.Sprintf("Q%d", i+1)}
				}
				nav.Steps(c, nav.StepsProps{
					Items:   items,
					Current: stepIdx,
					Dot:     true,
				})
			}

			ui.Column(c).FillWidth().Gap(4).Children(func() {
				for i, opt := range q.Options {
					opt := opt
					rec := q.IsRecommended(opt, i)
					row := ui.Row(c).
						Label(opt).
						FillWidth().
						Padding(7, 10).
						Radius(radiusSM).
						Background(tok.SurfaceLow).
						Border(1, tok.OutlineVar).
						AlignItems(ui.Center).
						Gap(8).
						Cursor(ui.CursorPointer)
					if row.Hovered() {
						row.Background(tok.SurfaceHigh)
					}
					row.Children(func() {
						kbdCap(c, fmt.Sprintf("%d", i+1))
						ui.Text(c, opt).FontSize(12).TextColor(tok.FG).Grow(1)
						if rec {
							badgePill(c, "Recommended", "accent")
						}
					})
					if row.Clicked() {
						submitAnswer(opt)
					}
				}

				submitLabel := "Submit"
				if !isLast {
					submitLabel = "Next"
				}
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Padding(2, 0, 0, 0).Children(func() {
					kbdCap(c, fmt.Sprintf("%d", len(q.Options)+1))
					inp := field.Input(c, &otherVal, field.InputProps{
						Placeholder: "Other (write your answer)…",
						Size:        theme.Small,
					}).Grow(1)
					if inp.Changed() {
						st.mu.Lock()
						if dr, exists := st.questionDrafts[q.RequestID]; exists && stepIdx < len(dr.Answers) {
							dr.Answers[stepIdx] = otherVal
						}
						st.mu.Unlock()
					}
					inp.OnSubmit(func() {
						if v := strings.TrimSpace(otherVal); v != "" {
							submitAnswer(v)
						}
					})
					actionButton(c, tok, submitLabel, "primary", func() {
						if v := strings.TrimSpace(otherVal); v != "" {
							submitAnswer(v)
						}
					})
				})
			})

			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				if total > 1 {
					ui.Textf(c, "Question %d of %d", stepIdx+1, total).FontSize(11).TextColor(tok.Faint)
				} else {
					ui.Box(c)
				}
				ui.Row(c).Gap(6).Children(func() {
					if stepIdx > 0 {
						actionButton(c, tok, "Back", "ghost", func() {
							st.mu.Lock()
							if dr, exists := st.questionDrafts[q.RequestID]; exists {
								dr.Step = stepIdx - 1
							}
							st.mu.Unlock()
							st.syncNow()
						})
					}
					actionButton(c, tok, "Skip", "ghost", skipAll)
				})
			})
		})
}
