//go:build desktop_mygo

package mygoui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
)

func renderSettingsPermissions(st *appStore) {
	vm := st.vm.Get()
	tok := st.tokens.Get()
	sub := st.permSubTab.Get()
	ps := vm.PermissionSettings

	// Seed mutable rules draft when snapshot changes (unless user already dirtied it).
	sigKey := fmt.Sprintf("%d:%s:%s", len(ps.Rules), ps.Mode, ps.DefaultAction)
	if !st.settingsDirty.Peek() && st.permRulesInit != sigKey {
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
		st.permRulesDraft.Set(seeded)
	}

	modeSig := ui.NewSignal(ps.Mode)
	defaultActionSig := ui.NewSignal(ps.DefaultAction)
	protectedSig := ui.NewSignal(ps.ProtectedPaths)
	sessionGrantsSig := ui.NewSignal(ps.SessionGrants)
	interactiveSig := ui.NewSignal(ps.InteractiveReview)
	outsideWritesSig := ui.NewSignal(ps.OutsideWorkspaceWrites)

	newRuleAction := ui.NewSignal("ask")
	newRuleTool := ui.NewSignal("")
	newRulePattern := ui.NewSignal("")

	ui.Column().Style(styleFull).Children(func() {
		ui.Row().Style(styleRowBetween, s.Padding(12, 20), s.BorderWidth(0, 0, 1, 0), s.BorderColor(tok.BorderSubtle), s.NoShrink(true)).Children(func() {
			ui.Row().Style(s.Gap(6)).Children(func() {
				for _, tab := range []struct{ id, label string }{
					{"policy", "Policy"},
					{"rules", "Rules"},
					{"safety", "Safety"},
				} {
					tab := tab
					pillButton(st, tab.label, sub == tab.id, func() {
						st.permSubTab.Set(tab.id)
					})
				}
			})
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(18, 20), s.Gap(14)).Children(func() {
				if errMsg := st.permErr.Get(); errMsg != "" {
					alertBanner(st, errMsg, "error")
				}
				switch sub {
				case "rules":
					sectionLabel(st, "STATIC PERMISSION RULES (DENY > ASK > ALLOW)")
					rules := st.permRulesDraft.Get()
					if len(rules) == 0 {
						ui.Text("No static rules configured.").Style(s.FontSize(12), s.TextColor(tok.Faint))
					}
					for i, r := range rules {
						i := i
						tone := strings.ToLower(strings.TrimSpace(r.Action))
						ui.Row().Style(s.Width(s.Fill), s.Padding(8, 12), s.Radius(radiusSM), s.Background(tok.SurfaceContainer), s.BorderWidth(1), s.BorderColor(tok.BorderSubtle), s.Gap(8), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
							ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Grow(1), s.MinWidth(0)).Children(func() {
								badgePill(st, strings.ToUpper(r.Action), tone)
								ui.Text(r.Tool).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tok.FG), s.NoWrap(true))
								if r.Pattern != "" {
									ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
										ui.Text(r.Pattern).Style(s.FontSize(11.5), s.TextColor(tok.Muted), styleTruncate)
									})
								}
							})
							ghostIconBtn(st, "i-trash", "Remove rule", func() {
								cur := st.permRulesDraft.Peek()
								next := make([]controller.PermissionRuleSnapshot, 0, len(cur)-1)
								for j, item := range cur {
									if j != i {
										next = append(next, item)
									}
								}
								st.settingsDirty.Set(true)
								st.permRulesDraft.Set(next)
							})
						})
					}

					// Inline add-rule form
					ui.Column().Style(s.Width(s.Fill), s.Padding(12), s.Radius(radiusMD), s.Background(tok.SurfaceLow), s.BorderWidth(1), s.BorderColor(tok.BorderSubtle), s.Gap(8)).Children(func() {
						sectionLabel(st, "ADD RULE")
						ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
							ui.SelectNamed(newRuleAction, []string{"deny", "ask", "allow"}, func(v string) string {
								switch v {
								case "allow":
									return "Allow"
								case "ask":
									return "Ask"
								default:
									return "Deny"
								}
							}).Label("Rule action").Style(s.FontSize(12))
							ui.TextInput(newRuleTool).Placeholder("tool (e.g. bash)").Label("Rule tool").Style(s.Width(140), s.FontSize(12))
							ui.TextInput(newRulePattern).Placeholder("pattern (e.g. rm -rf *)").Label("Rule pattern").Style(s.Grow(1), s.FontSize(12))
							actionButton(st, "Add", "default", func() {
								tool := strings.TrimSpace(newRuleTool.Peek())
								if tool == "" {
									st.permErr.Set("Rule tool name is required.")
									return
								}
								cur := append([]controller.PermissionRuleSnapshot(nil), st.permRulesDraft.Peek()...)
								cur = append(cur, controller.PermissionRuleSnapshot{
									Action:      newRuleAction.Peek(),
									Tool:        tool,
									Pattern:     strings.TrimSpace(newRulePattern.Peek()),
									PatternMode: "glob",
								})
								newRuleTool.Set("")
								newRulePattern.Set("")
								st.permErr.Set("")
								st.settingsDirty.Set(true)
								st.permRulesDraft.Set(cur)
							})
						})
					})

				case "safety":
					formField(st, "Protected paths (one per line)", func() {
						ui.TextArea(protectedSig).Label("Protected paths").Style(s.Width(s.Fill), s.MinHeight(120)).OnChange(func() { st.settingsDirty.Set(true) })
					})
					ui.Checkbox(outsideWritesSig, "Allow writes outside authorized workspace").OnChange(func() { st.settingsDirty.Set(true) })
				default:
					formField(st, "Permission mode", func() {
						ui.SelectNamed(modeSig, []string{"ask", "plan", "always-approve"}, func(v string) string {
							switch v {
							case "plan":
								return "Plan"
							case "always-approve":
								return "Auto-approve"
							default:
								return "Ask"
							}
						}).Label("Permission mode").OnChange(func() { st.settingsDirty.Set(true) })
						ui.Text("Ask prompts before risky calls · Plan stays read-only · Auto-approve runs autonomously.").Style(s.FontSize(11), s.TextColor(tok.Faint))
					})
					formField(st, "Default action", func() {
						ui.SelectNamed(defaultActionSig, []string{"ask", "allow", "deny"}, func(v string) string {
							switch v {
							case "allow":
								return "Allow"
							case "deny":
								return "Deny"
							default:
								return "Ask"
							}
						}).Label("Default action").OnChange(func() { st.settingsDirty.Set(true) })
						ui.Text("Fallback decision when no static rule matches a tool call.").Style(s.FontSize(11), s.TextColor(tok.Faint))
					})
					ui.Checkbox(sessionGrantsSig, "Reuse narrow read-only session grants").OnChange(func() { st.settingsDirty.Set(true) })
					ui.Checkbox(interactiveSig, "Interactive review for elevated operations").OnChange(func() { st.settingsDirty.Set(true) })
				}
			})
		})

		// Unified sticky bottom dock matching Wails
		settingsFooterDock(st, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Grow(1), s.MinWidth(0)).Children(func() {
				icon("i-shield", 12, tok.Faint)
				ui.Text("Applies to new local tool calls. Deny > Ask > Allow.").Style(s.FontSize(11), s.TextColor(tok.Faint), styleTruncate)
			})
		}, func() {
			ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
				actionButton(st, "Refresh", "default", func() {
					if st.ctrl != nil {
						st.permRulesInit = ""
						st.ctrl.RefreshPermissionSettingsAsync()
					}
				})
				actionButton(st, "Save permissions", "primary", func() {
					if st.ctrl == nil {
						return
					}
					rules := append([]controller.PermissionRuleSnapshot(nil), st.permRulesDraft.Peek()...)
					snap := controller.PermissionSettingsSnapshot{
						Mode:           modeSig.Peek(),
						DefaultAction:  defaultActionSig.Peek(),
						Rules:          rules,
						ProtectedPaths: splitNonEmptyLines(protectedSig.Peek()),
						Approval: controller.PermissionApprovalSnapshot{
							SessionGrants:          sessionGrantsSig.Peek(),
							InteractiveReview:      interactiveSig.Peek(),
							OutsideWorkspaceWrites: outsideWritesSig.Peek(),
						},
					}
					st.permSaving.Set(true)
					st.permErr.Set("")
					st.ctrl.SavePermissionSettingsAsync(snap, func(err error) {
						st.post(func() {
							st.permSaving.Set(false)
							if err != nil {
								st.permErr.Set(err.Error())
								return
							}
							st.settingsDirty.Set(false)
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
