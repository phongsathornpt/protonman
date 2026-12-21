//go:build desktop || desktop_gio

package shell

import (
	"image"
	"image/color"
	"path"
	"strings"

	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	sidebarcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/sidebar"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	"github.com/phongsathornpt/protonman/internal/core/sshconnection"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

type sidebarHostOption struct {
	agentID      string // "" / ProtonmanAgentID for local, "ssh:<id>" for remote
	connectionID string
	label        string
	target       string
	state        string // "online", "failed", "connecting", "disconnected"
	latencyMs    int64
	errorText    string
	remote       bool
}

func sidebarHosts(snapshot controller.Snapshot) []sidebarHostOption {
	localState := "online"
	if snapshot.Connection != controller.ConnectionConnected && snapshot.Connection != "" {
		localState = "disconnected"
	}
	hosts := make([]sidebarHostOption, 0, 1+len(snapshot.SSHConnections))
	hosts = append(hosts, sidebarHostOption{
		agentID: controller.ProtonmanAgentID,
		label:   "This Mac",
		target:  "Local runtime",
		state:   localState,
		remote:  false,
	})
	for _, conn := range snapshot.SSHConnections {
		state := "disconnected"
		switch conn.State {
		case string(sshconnection.StateConnected):
			state = "online"
		case string(sshconnection.StateFailed):
			state = "failed"
		case string(sshconnection.StateConnecting):
			state = "connecting"
		}
		name := strings.TrimSpace(conn.Profile.Name)
		if name == "" {
			name = conn.Profile.Host
		}
		hosts = append(hosts, sidebarHostOption{
			agentID:      "ssh:" + strings.TrimSpace(conn.Profile.ID),
			connectionID: conn.Profile.ID,
			label:        name,
			target:       conn.Profile.Target(),
			state:        state,
			latencyMs:    conn.LatencyMs,
			errorText:    conn.Error,
			remote:       true,
		})
	}
	return hosts
}

func (s *Shell) isRemotePickerOpen() bool {
	s.remotePickerMu.Lock()
	open := s.remotePickerOpen
	s.remotePickerMu.Unlock()
	return open
}

func (s *Shell) consumePendingHostFilter() {
	s.remotePickerMu.Lock()
	pending := s.remotePickerPendingHost
	s.remotePickerPendingHost = ""
	s.remotePickerMu.Unlock()
	if pending != "" {
		s.shellHostFilter = pending
	}
}

func (s *Shell) activeSidebarHost(snapshot controller.Snapshot) sidebarHostOption {
	s.consumePendingHostFilter()
	hosts := sidebarHosts(snapshot)
	wanted := strings.TrimSpace(s.shellHostFilter)
	if wanted == "" {
		if active := strings.TrimSpace(snapshot.State.ActiveAgentID); strings.HasPrefix(active, "ssh:") {
			wanted = active
		} else {
			wanted = controller.ProtonmanAgentID
		}
	}
	for _, h := range hosts {
		if h.agentID == wanted {
			return h
		}
	}
	return hosts[0]
}

func projectBelongsToHost(project desktopstate.ProjectState, host sidebarHostOption) bool {
	if !host.remote {
		if strings.HasPrefix(strings.TrimSpace(project.DefaultAgentID), "ssh:") {
			return false
		}
		for _, id := range project.AgentIDs {
			if strings.HasPrefix(strings.TrimSpace(id), "ssh:") {
				return false
			}
		}
		return true
	}
	if strings.TrimSpace(project.DefaultAgentID) == host.agentID {
		return true
	}
	for _, id := range project.AgentIDs {
		if strings.TrimSpace(id) == host.agentID {
			return true
		}
	}
	return false
}

func (s *Shell) shellHostButton(id string) *widget.Clickable {
	if s.shellHostButtons == nil {
		s.shellHostButtons = make(map[string]*widget.Clickable)
	}
	btn := s.shellHostButtons[id]
	if btn == nil {
		btn = new(widget.Clickable)
		s.shellHostButtons[id] = btn
	}
	return btn
}

func (s *Shell) remotePickerRowButton(dirPath string) *widget.Clickable {
	if s.remotePickerRowBtns == nil {
		s.remotePickerRowBtns = make(map[string]*widget.Clickable)
	}
	btn := s.remotePickerRowBtns[dirPath]
	if btn == nil {
		btn = new(widget.Clickable)
		s.remotePickerRowBtns[dirPath] = btn
	}
	return btn
}

func (s *Shell) hostDotColor(state string) color.NRGBA {
	switch state {
	case "online":
		return s.theme.Colors.OnSuccessContainer
	case "failed":
		return s.theme.Colors.OnErrorContainer
	case "connecting":
		return s.theme.Colors.OnWarningContainer
	default:
		return s.theme.Colors.Outline
	}
}

func (s *Shell) layoutHostTriggerPill(gtx layout.Context, host sidebarHostOption) layout.Dimensions {
	btn := &s.shellHostTriggerButton
	if btn.Clicked(gtx) {
		s.shellHostMenuOpen = !s.shellHostMenuOpen
	}
	bg := color.NRGBA{}
	fg := s.theme.Colors.OnSurfaceVariant
	if s.shellHostMenuOpen || btn.Hovered() || btn.Pressed() {
		bg = s.theme.Colors.SurfaceContainerHigh
		fg = s.theme.Colors.OnSurface
	}
	semantic.Button.Add(gtx.Ops)
	semantic.SelectedOp(s.shellHostMenuOpen).Add(gtx.Ops)
	semantic.DescriptionOp("Switch host, current: " + host.label).Add(gtx.Ops)
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		height := gtx.Dp(26)
		gtx.Constraints.Min.Y = height
		return s.roundedSurface(gtx, shapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Left: 7, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return centerRowVertically(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							dot := gtx.Dp(6)
							gtx.Constraints.Min = image.Pt(dot, dot)
							gtx.Constraints.Max = image.Pt(dot, dot)
							return s.roundedSurface(gtx, shapeFull, s.hostDotColor(host.state), func(gtx layout.Context) layout.Dimensions {
								return layout.Dimensions{Size: image.Pt(dot, dot)}
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 5, Right: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, compactInspectorText(host.label, 18), textLabelSmall, font.Medium, fg, 1)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.LayoutActionIcon(gtx, uikit.KindChevronDown, 11, fg)
						}),
					)
				})
			})
		})
	})
}

func (s *Shell) layoutHostSwitcherPopover(gtx layout.Context, snapshot controller.Snapshot, activeHost sidebarHostOption) layout.Dimensions {
	hosts := sidebarHosts(snapshot)
	rows := make([]layout.FlexChild, 0, len(hosts)+3)
	rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 4, Bottom: 2, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return s.layoutLabel(gtx, "HOST", unit.Sp(11), font.SemiBold, s.theme.Colors.OnSurfaceVariant, 1)
		})
	}))
	for _, h := range hosts {
		h := h
		btn := s.shellHostButton(h.agentID)
		if btn.Clicked(gtx) {
			s.shellHostFilter = h.agentID
			s.shellHostMenuOpen = false
			s.shellShowAllSessions = false
			s.shellExpandedProjectID = ""
			if h.remote && h.state != "online" && h.connectionID != "" {
				s.openSSHConnect()
			} else {
				for _, p := range snapshot.State.Projects {
					if projectBelongsToHost(p, h) {
						s.shellExpandedProjectID = p.ID
						if s.bind.SelectProject != nil {
							s.bind.SelectProject(p.ID)
						}
						break
					}
				}
			}
			gtx.Execute(op.InvalidateCmd{})
		}
		selected := h.agentID == activeHost.agentID
		bg := color.NRGBA{}
		fg := s.theme.Colors.OnSurfaceVariant
		if selected || btn.Hovered() || btn.Pressed() {
			bg = s.theme.Colors.SurfaceContainerHigh
			fg = s.theme.Colors.OnSurface
		}
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			semantic.Button.Add(gtx.Ops)
			semantic.SelectedOp(selected).Add(gtx.Ops)
			semantic.DescriptionOp("Switch to host " + h.label).Add(gtx.Ops)
			return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return s.roundedSurface(gtx, shapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 6, Bottom: 6, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								dot := gtx.Dp(6)
								gtx.Constraints.Min = image.Pt(dot, dot)
								gtx.Constraints.Max = image.Pt(dot, dot)
								return s.roundedSurface(gtx, shapeFull, s.hostDotColor(h.state), func(gtx layout.Context) layout.Dimensions {
									return layout.Dimensions{Size: image.Pt(dot, dot)}
								})
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 8, Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									sub := h.target
									if h.state == "failed" && strings.TrimSpace(h.errorText) != "" {
										sub = h.errorText
									}
									return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return s.layoutLabel(gtx, h.label, textLabelSmall, font.Medium, fg, 1)
										}),
										layout.Rigid(func(gtx layout.Context) layout.Dimensions {
											return s.layoutLabel(gtx, sub, unit.Sp(11), font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
										}),
									)
								})
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if !selected {
									return layout.Dimensions{}
								}
								return uikit.LayoutActionIcon(gtx, uikit.KindCheck, 12, s.theme.Colors.Primary)
							}),
						)
					})
				})
			})
		}))
	}
	rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		return uikit.Inset{Top: 3, Bottom: 3, Left: 4, Right: 4}.Layout(gtx, s.layoutHorizontalDivider)
	}))
	rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		btn := &s.shellHostManageButton
		if btn.Clicked(gtx) {
			s.shellHostMenuOpen = false
			s.openSSHConnect()
		}
		bg := color.NRGBA{}
		if btn.Hovered() || btn.Pressed() {
			bg = s.theme.Colors.SurfaceContainerHigh
		}
		return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return s.roundedSurface(gtx, shapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 6, Bottom: 6, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.LayoutActionIcon(gtx, uikit.KindSettings, 13, s.theme.Colors.OnSurfaceVariant)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, "Manage SSH hosts…", textLabelSmall, font.Normal, s.theme.Colors.OnSurface, 1)
							})
						}),
					)
				})
			})
		})
	}))
	return uikit.Inset{Top: 0, Bottom: 0}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Stack{Alignment: layout.NW}.Layout(gtx,
			layout.Expanded(func(gtx layout.Context) layout.Dimensions {
				defer op.Offset(image.Pt(0, gtx.Dp(4))).Push(gtx.Ops).Pop()
				paint.FillShape(gtx.Ops, color.NRGBA{R: 0, G: 0, B: 0, A: 68}, clip.RRect{
					Rect: image.Rectangle{Max: gtx.Constraints.Min},
					SE:   gtx.Dp(shapeMedium), SW: gtx.Dp(shapeMedium), NW: gtx.Dp(shapeMedium), NE: gtx.Dp(shapeMedium),
				}.Op(gtx.Ops))
				return layout.Dimensions{}
			}),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return s.roundedBorderSurface(gtx, shapeMedium, s.theme.Colors.SurfaceContainer, uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.95), 1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Top: 4, Bottom: 4, Left: 4, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
					})
				})
			}),
		)
	})
}

type sidebarAccordionItem uint8

const (
	accProject sidebarAccordionItem = iota
	accSession
	accShowMore
	accEmptySessions
	accAddRemoteProject
)

type sidebarAccordionEntry struct {
	kind    sidebarAccordionItem
	project desktopstate.ProjectState
	row     sidebarRow
	active  bool
	label   string
	hostTag string
}

func hostTagForAgent(snapshot controller.Snapshot, agentID string) string {
	trimmed := strings.TrimSpace(agentID)
	if !strings.HasPrefix(trimmed, "ssh:") {
		return "Local"
	}
	connID := strings.TrimPrefix(trimmed, "ssh:")
	for _, conn := range snapshot.SSHConnections {
		if strings.TrimSpace(conn.Profile.ID) == connID {
			if name := strings.TrimSpace(conn.Profile.Name); name != "" {
				return name
			}
			if host := strings.TrimSpace(conn.Profile.Host); host != "" {
				return host
			}
		}
	}
	return connID
}

func (s *Shell) buildAccordionEntries(snapshot controller.Snapshot, host sidebarHostOption) []sidebarAccordionEntry {
	query := strings.ToLower(strings.TrimSpace(s.sidebarData.SearchQuery()))
	allRows := s.sidebarRows(snapshot)
	if query != "" {
		entries := make([]sidebarAccordionEntry, 0, len(allRows))
		for _, row := range allRows {
			if row.Kind != sidebarcomponent.SessionRow {
				continue
			}
			if !strings.Contains(strings.ToLower(row.Title), query) && !strings.Contains(strings.ToLower(row.ProjectName), query) {
				continue
			}
			entries = append(entries, sidebarAccordionEntry{
				kind:    accSession,
				row:     row,
				hostTag: hostTagForAgent(snapshot, row.AgentID),
			})
		}
		return entries
	}
	projects := make([]desktopstate.ProjectState, 0, len(snapshot.State.Projects))
	for _, p := range snapshot.State.Projects {
		if projectBelongsToHost(p, host) {
			projects = append(projects, p)
		}
	}
	expandedID := strings.TrimSpace(s.shellExpandedProjectID)
	if expandedID == "" {
		activeID := selectedProjectID(snapshot.State)
		for _, p := range projects {
			if p.ID == activeID {
				expandedID = activeID
				break
			}
		}
		if expandedID == "" && len(projects) > 0 {
			expandedID = projects[0].ID
		}
	}
	entries := make([]sidebarAccordionEntry, 0, len(projects)+8)
	for _, proj := range projects {
		expanded := proj.ID == expandedID
		entries = append(entries, sidebarAccordionEntry{kind: accProject, project: proj, active: expanded})
		if !expanded {
			continue
		}
		sessions := make([]sidebarRow, 0, 8)
		for _, row := range allRows {
			if row.Kind == sidebarcomponent.SessionRow && row.ProjectID == proj.ID {
				sessions = append(sessions, row)
			}
		}
		if len(sessions) == 0 {
			entries = append(entries, sidebarAccordionEntry{kind: accEmptySessions, label: "No sessions yet"})
			continue
		}
		limit := len(sessions)
		if !s.shellShowAllSessions && limit > 6 {
			limit = 6
		}
		for _, row := range sessions[:limit] {
			entries = append(entries, sidebarAccordionEntry{kind: accSession, row: row})
		}
		if len(sessions) > 6 {
			lbl := "Show Less"
			if !s.shellShowAllSessions {
				lbl = "Show More"
			}
			entries = append(entries, sidebarAccordionEntry{kind: accShowMore, label: lbl})
		}
	}
	if host.remote && host.state == "online" {
		entries = append(entries, sidebarAccordionEntry{kind: accAddRemoteProject, label: "Add project…"})
	}
	return entries
}

func (s *Shell) openRemoteFolderPicker(host sidebarHostOption) {
	s.openRemoteFolderPickerWithCallback(host, "Add project", nil)
}

func (s *Shell) openRemoteFolderPickerWithCallback(host sidebarHostOption, confirmText string, onSelect func(string)) {
	if !host.remote || host.state != "online" {
		return
	}
	if strings.TrimSpace(confirmText) == "" {
		confirmText = "Add project"
	}
	s.shellHostMenuOpen = false
	s.remotePickerMu.Lock()
	s.remotePickerOpen = true
	s.remotePickerAgentID = host.agentID
	s.remotePickerHostLabel = host.label
	s.remotePickerPath = ""
	s.remotePickerParent = ""
	s.remotePickerEntries = nil
	s.remotePickerSelected = ""
	s.remotePickerError = ""
	s.remotePickerCallback = onSelect
	s.remotePickerConfirmText = confirmText
	s.remotePickerMu.Unlock()
	s.loadRemotePickerDir(host.agentID, "")
}

func (s *Shell) loadRemotePickerDir(agentID, target string) {
	s.remotePickerMu.Lock()
	s.remotePickerLoading = true
	s.remotePickerError = ""
	s.remotePickerMu.Unlock()
	if s.bind.ListRemoteDirectories == nil {
		s.remotePickerMu.Lock()
		s.remotePickerLoading = false
		s.remotePickerError = "Remote directory browsing is unavailable"
		s.remotePickerMu.Unlock()
		return
	}
	go func() {
		res, err := s.bind.ListRemoteDirectories(agentID, target)
		s.remotePickerMu.Lock()
		if s.remotePickerAgentID == agentID && s.remotePickerOpen {
			s.remotePickerLoading = false
			if err != nil {
				s.remotePickerError = err.Error()
			} else {
				s.remotePickerPath = res.Path
				s.remotePickerParent = res.Parent
				s.remotePickerEntries = res.Entries
				s.remotePickerSelected = ""
			}
		}
		s.remotePickerMu.Unlock()
		if s.bind.RequestFrame != nil {
			s.bind.RequestFrame()
		}
	}()
}

func (s *Shell) closeRemoteFolderPicker() {
	s.remotePickerMu.Lock()
	s.remotePickerOpen = false
	s.remotePickerLoading = false
	s.remotePickerError = ""
	s.remotePickerSelected = ""
	s.remotePickerCallback = nil
	s.remotePickerConfirmText = ""
	s.remotePickerMu.Unlock()
}

func (s *Shell) layoutRemoteFolderPickerModal(gtx layout.Context) layout.Dimensions {
	s.remotePickerMu.Lock()
	open := s.remotePickerOpen
	agentID := s.remotePickerAgentID
	hostLabel := s.remotePickerHostLabel
	curPath := s.remotePickerPath
	parentPath := s.remotePickerParent
	entries := append([]controller.RemoteDirEntry(nil), s.remotePickerEntries...)
	selected := s.remotePickerSelected
	loading := s.remotePickerLoading
	errText := s.remotePickerError
	selectCb := s.remotePickerCallback
	confirmText := s.remotePickerConfirmText
	s.remotePickerMu.Unlock()
	if !open {
		return layout.Dimensions{}
	}
	if confirmText == "" {
		confirmText = "Add project"
	}

	if s.remotePickerCloseBtn.Clicked(gtx) || s.remotePickerCancelBtn.Clicked(gtx) {
		s.closeRemoteFolderPicker()
		return layout.Dimensions{}
	}
	if parentPath != "" && s.remotePickerUpBtn.Clicked(gtx) && !loading {
		s.loadRemotePickerDir(agentID, parentPath)
	}
	chosen := selected
	if chosen == "" {
		chosen = curPath
	}
	if chosen != "" && s.remotePickerConfirmBtn.Clicked(gtx) && !loading {
		if selectCb != nil {
			s.closeRemoteFolderPicker()
			selectCb(chosen)
			return layout.Dimensions{}
		}
		if s.bind.AddRemoteProject != nil {
			name := path.Base(path.Clean(chosen))
			s.remotePickerMu.Lock()
			s.remotePickerLoading = true
			s.remotePickerError = ""
			s.remotePickerMu.Unlock()
			go func(aid, dir, projName string) {
				err := s.bind.AddRemoteProject(aid, dir, projName)
				s.remotePickerMu.Lock()
				if err != nil {
					s.remotePickerLoading = false
					s.remotePickerError = err.Error()
				} else {
					s.remotePickerOpen = false
					s.remotePickerLoading = false
					s.remotePickerPendingHost = aid
				}
				s.remotePickerMu.Unlock()
				if s.bind.RequestFrame != nil {
					s.bind.RequestFrame()
				}
			}(agentID, chosen, name)
		}
	}

	scrim := color.NRGBA{R: 8, G: 8, B: 16, A: 185}
	backdrop := func(gtx layout.Context) layout.Dimensions {
		return s.remotePickerBackdrop.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, scrim, clip.Rect{Max: gtx.Constraints.Max}.Op())
			return layout.Dimensions{Size: gtx.Constraints.Max}
		})
	}
	return layout.Stack{Alignment: layout.Center}.Layout(gtx,
		layout.Stacked(backdrop),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			w := min(gtx.Constraints.Max.X-gtx.Dp(48), gtx.Dp(500))
			gtx.Constraints.Min.X = w
			gtx.Constraints.Max.X = w
			return s.roundedBorderSurface(gtx, shapeLarge, s.theme.Colors.SurfaceContainerLow, uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.9), 1, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 12, Bottom: 12, Left: 16, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.LayoutActionIcon(gtx, uikit.KindFolderPlus, 15, s.theme.Colors.Primary)
								}),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.layoutLabel(gtx, "Add project on "+hostLabel, textTitleMedium, font.SemiBold, s.theme.Colors.OnSurface, 1)
									})
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return s.layoutMiniIconButton(gtx, &s.remotePickerCloseBtn, "×", s.theme.Colors.OnSurfaceVariant)
								}),
							)
						})
					}),
					layout.Rigid(s.layoutHorizontalDivider),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 12, Bottom: 12, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							children := []layout.FlexChild{
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return s.roundedBorderSurface(gtx, shapeSmall, s.theme.Colors.Surface, uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.9), 1, func(gtx layout.Context) layout.Dimensions {
										return uikit.Inset{Top: 6, Bottom: 6, Left: 8, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
												layout.Rigid(func(gtx layout.Context) layout.Dimensions {
													return s.remotePickerUpBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
														return uikit.Inset{Right: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
															fg := s.theme.Colors.OnSurfaceVariant
															if parentPath == "" {
																fg = s.theme.Colors.Outline
															}
															return uikit.LayoutActionIcon(gtx, uikit.KindChevronUp, 13, fg)
														})
													})
												}),
												layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
													label := curPath
													if label == "" {
														label = "Loading…"
													}
													return s.layoutLabel(gtx, label, textLabelSmall, font.Normal, s.theme.Colors.OnSurface, 1)
												}),
											)
										})
									})
								}),
							}
							if errText != "" {
								children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.layoutLabel(gtx, errText, textLabelSmall, font.Normal, s.theme.Colors.OnErrorContainer, 2)
									})
								}))
							}
							children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Top: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									listH := gtx.Dp(260)
									gtx.Constraints.Min.Y = listH
									gtx.Constraints.Max.Y = listH
									return s.roundedBorderSurface(gtx, shapeSmall, s.theme.Colors.SurfaceContainer, uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.75), 1, func(gtx layout.Context) layout.Dimensions {
										if loading && len(entries) == 0 {
											return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return s.layoutLabel(gtx, "Loading remote directories…", textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
											})
										}
										if len(entries) == 0 {
											return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return s.layoutLabel(gtx, "No subdirectories found", textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
											})
										}
										s.remotePickerList.Axis = layout.Vertical
										return s.remotePickerList.Layout(gtx, len(entries), func(gtx layout.Context, i int) layout.Dimensions {
											entry := entries[i]
											btn := s.remotePickerRowButton(entry.Path)
											if btn.Clicked(gtx) {
												if selected == entry.Path {
													s.loadRemotePickerDir(agentID, entry.Path)
												} else {
													s.remotePickerMu.Lock()
													s.remotePickerSelected = entry.Path
													s.remotePickerMu.Unlock()
												}
											}
											bg := color.NRGBA{}
											if selected == entry.Path || btn.Hovered() {
												bg = s.theme.Colors.SurfaceContainerHigh
											}
											return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return s.roundedSurface(gtx, shapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
													return uikit.Inset{Top: 7, Bottom: 7, Left: 10, Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
														return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
															layout.Rigid(func(gtx layout.Context) layout.Dimensions {
																return uikit.LayoutActionIcon(gtx, uikit.KindFolder, 14, s.theme.Colors.OnSurfaceVariant)
															}),
															layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
																return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
																	return s.layoutLabel(gtx, entry.Name, textBodySmall, font.Normal, s.theme.Colors.OnSurface, 1)
																})
															}),
															layout.Rigid(func(gtx layout.Context) layout.Dimensions {
																if !entry.IsGit {
																	return layout.Dimensions{}
																}
																return s.layoutLabel(gtx, "git", unit.Sp(11), font.SemiBold, s.theme.Colors.OnSuccessContainer, 1)
															}),
														)
													})
												})
											})
										})
									})
								})
							}))
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
						})
					}),
					layout.Rigid(s.layoutHorizontalDivider),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 10, Bottom: 10, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									return s.layoutLabel(gtx, "Click once to select, twice to open", unit.Sp(11), font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return s.remotePickerCancelBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.roundedBorderSurface(gtx, shapeSmall, s.theme.Colors.SurfaceContainer, uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.8), 1, func(gtx layout.Context) layout.Dimensions {
											return uikit.Inset{Top: 6, Bottom: 6, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
												return s.layoutLabel(gtx, "Cancel", textLabelSmall, font.Medium, s.theme.Colors.OnSurface, 1)
											})
										})
									})
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										bg := s.theme.Colors.Primary
										fg := s.theme.Colors.OnPrimary
										if chosen == "" || loading {
											bg = s.theme.Colors.SurfaceContainerHigh
											fg = s.theme.Colors.Outline
										}
										return s.remotePickerConfirmBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
											return s.roundedSurface(gtx, shapeSmall, bg, func(gtx layout.Context) layout.Dimensions {
												return uikit.Inset{Top: 6, Bottom: 6, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
													return s.layoutLabel(gtx, confirmText, textLabelSmall, font.SemiBold, fg, 1)
												})
											})
										})
									})
								}),
							)
						})
					}),
				)
			})
		}),
	)
}
