//go:build desktop_mygo

package mygoui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func renderHome(st *appStore) {
	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(32, 24)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.MaxWidth(760), s.Gap(24)).Children(func() {
				ui.Dynamic(func() {
					vm := st.vm.Get()
					tok := st.tokens.Get()

					// Hero header
					ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
							icon("i-agent-protonman", 26, tok.Primary)
							ui.Text("Protonman").Style(s.FontSize(22), s.FontWeight(s.Bold), s.TextColor(tok.FG))
						})
						ui.Text("Autonomous coding agent running locally over ACP.").Style(s.FontSize(13), s.TextColor(tok.Muted))
						ui.Row().Style(s.Gap(8), s.PaddingTop(4)).Children(func() {
							actionButton(st, "New Conversation", "primary", func() {
								st.newSession()
							})
							actionButton(st, "Settings", "default", func() {
								st.openSettings("general")
							})
							actionButton(st, "Commands (⌘K)", "ghost", func() {
								st.cmdPalette.Open.Set(true)
							})
						})
					})

					// Recent sessions
					ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						sectionLabel(st, "RECENT CONVERSATIONS")
						if len(vm.Recent) == 0 {
							ui.Row().Style(s.Width(s.Fill), s.Padding(16), s.Radius(radiusMD), s.Background(tok.SurfaceLow), s.BorderWidth(1), s.BorderColor(tok.BorderSubtle)).Children(func() {
								ui.Text("No conversations yet. Start one above to begin.").Style(s.FontSize(12.5), s.TextColor(tok.Faint))
							})
						} else {
							for _, entry := range vm.Recent {
								entry := entry
								ui.Row().
									Key("recent:"+entry.Session.ID).
									Style(s.Of(
										s.Width(s.Fill),
										s.Padding(10, 14),
										s.Radius(radiusMD),
										s.Background(tok.SurfaceLow),
										s.BorderWidth(1),
										s.BorderColor(tok.BorderSubtle),
										s.Align(s.Center),
										s.Justify(s.SpaceBetween),
										s.Gap(10),
										s.Cursor(s.CursorPointer),
										s.Hover(s.Background(tok.SurfaceHigh)),
									)).
									OnClick(func() { st.selectSession(entry.Session.AgentID, entry.Session.ID) }).
									Children(func() {
										ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Grow(1), s.MinWidth(0)).Children(func() {
											icon(agentIconID(entry.Session.AgentID), 14, tok.Primary)
											ui.Column().Style(s.Gap(1), s.MinWidth(0), s.Grow(1)).Children(func() {
												ui.Text(entry.Session.Title).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tok.FG), styleTruncate)
												if entry.ProjectName != "" {
													ui.Text(entry.ProjectName).Style(s.FontSize(11), s.TextColor(tok.Faint), styleTruncate)
												}
											})
										})
										ui.Row().Style(s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
											if entry.Session.Running {
												statusDot(st, "working", 7)
											}
											if entry.Session.Time != "" {
												ui.Text(entry.Session.Time).Style(s.FontSize(11), s.TextColor(tok.Faint))
											}
										})
									})
							}
						}
					})

					// Projects overview
					if len(vm.Host.Projects) > 0 {
						ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
							sectionLabel(st, "PROJECTS")
							for _, proj := range vm.Host.Projects {
								proj := proj
								ui.Row().
									Key("home-proj:"+proj.ID).
									Style(s.Of(
										s.Width(s.Fill),
										s.Padding(10, 14),
										s.Radius(radiusMD),
										s.Background(tok.SurfaceLow),
										s.BorderWidth(1),
										s.BorderColor(tok.BorderSubtle),
										s.Align(s.Center),
										s.Justify(s.SpaceBetween),
										s.Gap(10),
									)).
									Children(func() {
										ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Grow(1), s.MinWidth(0)).Children(func() {
											icon("i-folder", 14, tok.Muted)
											ui.Column().Style(s.Gap(1), s.MinWidth(0), s.Grow(1)).Children(func() {
												ui.Text(proj.DisplayName).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(tok.FG), styleTruncate)
												ui.Text(proj.Path).Style(s.FontSize(11), s.TextColor(tok.Faint), styleTruncate)
											})
										})
										actionButton(st, "New Chat", "default", func() {
											st.newSessionInProject(proj.ID, "")
										})
									})
							}
						})
					}
				})
			})
		})
	})
}
