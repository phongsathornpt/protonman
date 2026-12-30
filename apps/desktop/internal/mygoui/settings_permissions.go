//go:build desktop_mygo

package mygoui

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/choice"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/field"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/lobehub/lobe-mygo/pkg/theme"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
)

func renderSettingsPermissions(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	vm := st.vm
	sub := st.permSubTab
	ps := vm.PermissionSettings

	sigKey := fmt.Sprintf("%d:%s:%s", len(ps.Rules), ps.Mode, ps.DefaultAction)
	if !st.settingsDirty && st.permRulesInit != sigKey {
		seeded := make([]controller.PermissionRuleSnapshot, 0, len(ps.Rules))
		for _, r := range ps.Rules {
			seeded = append(seeded, controller.PermissionRuleSnapshot{
				Action:      r.Action,
				Tool:        r.Tool,
				Pattern:     r.Pattern,
				PatternMode: r.PatternMode,
			})
		}
		st.permRulesInit = sigKey
		st.permRulesDraft = seeded
		st.permModeDraft = ps.Mode
		st.permDefaultActionDraft = ps.DefaultAction
		st.permProtectedDraft = ps.ProtectedPaths
		st.permSessionGrantsDraft = ps.SessionGrants
		st.permInteractiveDraft = ps.InteractiveReview
		st.permOutsideWritesDraft = ps.OutsideWorkspaceWrites
	}

	ui.Column(c).Fill().Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(12, 20).BorderWidth(0, 0, 1, 0).BorderColor(tok.BorderSubtle).Shrink(0).Children(func() {
			subIdx := 0
			switch sub {
			case "rules":
				subIdx = 1
			case "safety":
				subIdx = 2
			}
			prevIdx := subIdx
			action.Segmented(c, &subIdx, []string{"Policy", "Rules", "Safety"}, action.SegmentedProps{
				Variant: action.SegmentedFilled,
				Size:    theme.Small,
			})
			if subIdx != prevIdx {
				tabs := []string{"policy", "rules", "safety"}
				st.permSubTab = tabs[subIdx]
			}
		})

		layout.ScrollArea(c, layout.ScrollAreaProps{}, func() {
			ui.Column(c).FillWidth().Padding(18, 20).Gap(14).Children(func() {
				if st.permErr != "" {
					feedback.Alert(c, st.permErr, feedback.AlertProps{Type: feedback.Error, Variant: feedback.Soft}).FillWidth()
				}
				switch sub {
				case "rules":
					sectionLabel(c, tok, "STATIC PERMISSION RULES (DENY > ASK > ALLOW)")
					if len(st.permRulesDraft) == 0 {
						ui.Text(c, "No static rules configured.").FontSize(12).TextColor(tok.Faint)
					}
					for i, r := range st.permRulesDraft {
						i := i
						tone := strings.ToLower(strings.TrimSpace(r.Action))
						layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).
							FillWidth().Padding(8, 12).Row().Gap(8).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
							ui.Row(c).Gap(8).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
								badgePill(c, strings.ToUpper(r.Action), tone)
								ui.Text(c, r.Tool).FontSize(12).FontWeight(500).TextColor(tok.FG).NoWrap()
								if r.Pattern != "" {
									ui.Text(c, r.Pattern).Grow(1).MinWidth(0).FontSize(11.5).TextColor(tok.Muted).NoWrap()
								}
							})
							ghostIconBtn(c, "i-trash", "Remove rule", func() {
								next := make([]controller.PermissionRuleSnapshot, 0, len(st.permRulesDraft)-1)
								for j, item := range st.permRulesDraft {
									if j != i {
										next = append(next, item)
									}
								}
								st.settingsDirty = true
								st.permRulesDraft = next
							})
						})
					}

					// Inline add-rule form.
					layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined}).
						FillWidth().Padding(12).Gap(8).Children(func() {
						sectionLabel(c, tok, "ADD RULE")
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
							field.Select(c, &st.permRuleAction, field.SelectProps{
								Options: []field.SelectOption{
									{Value: "deny", Label: "deny"},
									{Value: "ask", Label: "ask"},
									{Value: "allow", Label: "allow"},
								},
								Size: theme.Small,
							}).Label("Rule action")
							ui.Box(c).Width(140).Shrink(0).Children(func() {
								field.Input(c, &st.permRuleTool, field.InputProps{
									Placeholder: "tool (e.g. bash)",
									Size:        theme.Small,
								}).Label("Rule tool")
							})
							ui.Box(c).Grow(1).MinWidth(0).Children(func() {
								field.Input(c, &st.permRulePattern, field.InputProps{
									Placeholder: "pattern (e.g. rm -rf *)",
									Size:        theme.Small,
								}).Label("Rule pattern")
							})
							actionButton(c, tok, "Add", "default", func() {
								tool := strings.TrimSpace(st.permRuleTool)
								if tool == "" {
									st.permErr = "Rule tool name is required."
									return
								}
								st.permRulesDraft = append(st.permRulesDraft, controller.PermissionRuleSnapshot{
									Action:      st.permRuleAction,
									Tool:        tool,
									Pattern:     strings.TrimSpace(st.permRulePattern),
									PatternMode: "glob",
								})
								st.permRuleTool = ""
								st.permRulePattern = ""
								st.permErr = ""
								st.settingsDirty = true
							})
						})
					})

				case "safety":
					formField(c, tok, "Protected paths (one per line)", func() {
						ui.Box(c).FillWidth().Children(func() {
							if field.TextArea(c, &st.permProtectedDraft, field.TextAreaProps{MinRows: 5, MaxRows: 12}).Label("Protected paths").Changed() {
								st.settingsDirty = true
							}
						})
					})
					if choice.Checkbox(c, &st.permOutsideWritesDraft, "Allow writes outside authorized workspace", choice.CheckboxProps{}).Changed() {
						st.settingsDirty = true
					}
				default:
					formField(c, tok, "Permission mode", func() {
						prevM := st.permModeDraft
						field.Select(c, &st.permModeDraft, field.SelectProps{
							Options: []field.SelectOption{
								{Value: "ask", Label: "ask"},
								{Value: "plan", Label: "plan"},
								{Value: "always-approve", Label: "always-approve"},
							},
							Size: theme.Middle,
						}).Label("Permission mode")
						if st.permModeDraft != prevM {
							st.settingsDirty = true
						}
						ui.Text(c, "ask prompts before risky calls · plan stays read-only · always-approve runs autonomously.").FontSize(11).TextColor(tok.Faint)
					})
					formField(c, tok, "Default action", func() {
						prevD := st.permDefaultActionDraft
						field.Select(c, &st.permDefaultActionDraft, field.SelectProps{
							Options: []field.SelectOption{
								{Value: "ask", Label: "ask"},
								{Value: "allow", Label: "allow"},
								{Value: "deny", Label: "deny"},
							},
							Size: theme.Middle,
						}).Label("Default action")
						if st.permDefaultActionDraft != prevD {
							st.settingsDirty = true
						}
						ui.Text(c, "Fallback decision when no static rule matches a tool call.").FontSize(11).TextColor(tok.Faint)
					})
					hDivider(c)
					ui.Column(c).FillWidth().Gap(10).Padding(2, 0, 0, 0).Children(func() {
						if choice.Checkbox(c, &st.permSessionGrantsDraft, "Reuse narrow read-only session grants", choice.CheckboxProps{}).Changed() {
							st.settingsDirty = true
						}
						if choice.Checkbox(c, &st.permInteractiveDraft, "Interactive review for elevated operations", choice.CheckboxProps{}).Changed() {
							st.settingsDirty = true
						}
					})
				}
			})
		}).Grow(1).FillWidth().MinHeight(0)

		// Unified sticky bottom dock.
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(10, 20).Background(tok.SurfaceLowest).BorderWidth(1, 0, 0, 0).BorderColor(tok.BorderSubtle).Shrink(0).Gap(10).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Grow(1).MinWidth(0).Children(func() {
				icon(c, "i-shield", 12, tok.Faint)
				ui.Text(c, "Applies to new local tool calls. Deny > Ask > Allow.").FontSize(11).TextColor(tok.Faint).NoWrap()
			})
			ui.Row(c).Gap(8).Shrink(0).Children(func() {
				actionButton(c, tok, "Refresh", "default", func() {
					if st.ctrl != nil {
						st.permRulesInit = ""
						st.ctrl.RefreshPermissionSettingsAsync()
					}
				})
				actionButton(c, tok, "Save permissions", "primary", func() {
					if st.ctrl == nil {
						return
					}
					rules := append([]controller.PermissionRuleSnapshot(nil), st.permRulesDraft...)
					snap := controller.PermissionSettingsSnapshot{
						Mode:           st.permModeDraft,
						DefaultAction:  st.permDefaultActionDraft,
						Rules:          rules,
						ProtectedPaths: splitNonEmptyLines(st.permProtectedDraft),
						Approval: controller.PermissionApprovalSnapshot{
							SessionGrants:          st.permSessionGrantsDraft,
							InteractiveReview:      st.permInteractiveDraft,
							OutsideWorkspaceWrites: st.permOutsideWritesDraft,
						},
					}
					st.permSaving = true
					st.permErr = ""
					st.ctrl.SavePermissionSettingsAsync(snap, func(err error) {
						st.post(func() {
							st.permSaving = false
							if err != nil {
								st.permErr = err.Error()
								st.requestInvalidate()
								return
							}
							st.settingsDirty = false
							st.permRulesInit = ""
							st.showToast("Saved permissions")
							st.syncNow()
						})
					})
				})
			})
		})
	})
}
