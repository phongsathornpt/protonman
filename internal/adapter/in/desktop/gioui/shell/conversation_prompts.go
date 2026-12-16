//go:build desktop || desktop_gio

package shell

import (
	"strings"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

// Permission, question, and audit panels: the interactive request surfaces
// rendered inline in the transcript.
func (s *Shell) layoutPermissionAuditItem(gtx layout.Context, item desktopstate.TimelineItem) layout.Dimensions {
	isAllow := strings.HasPrefix(item.Status, "Allowed") || item.Status == "answered"
	isDeny := strings.HasPrefix(item.Status, "Denied") || item.Status == "declined"

	accentColor := s.theme.Colors.Primary
	icon := uikit.KindCheck
	if isAllow {
		accentColor = s.theme.Colors.OnSuccessContainer
		icon = uikit.KindCheck
	} else if isDeny {
		accentColor = s.theme.Colors.OnErrorContainer
		icon = uikit.KindClose
	}

	return uikit.Inset{Top: 4, Bottom: 4, Left: 16, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return s.roundedBorderSurface(gtx, shapeSmall, s.theme.Colors.SurfaceContainerLow, s.theme.Colors.OutlineVariant, 1, func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 6, Bottom: 6, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.LayoutActionIcon(gtx, icon, 14, accentColor)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return s.layoutLabel(gtx, item.Title, textLabelMedium, font.SemiBold, s.theme.Colors.OnSurface, 1)
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						if strings.TrimSpace(item.Text) == "" {
							return layout.Dimensions{}
						}
						return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return s.layoutLabel(gtx, item.Text, textBodySmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
						})
					}),
				)
			})
		})
	})
}

func (s *Shell) layoutPermissionPanel(gtx layout.Context, state desktopstate.State, request desktopstate.PermissionRequest) layout.Dimensions {
	if s.permissionButtons[request.RequestID] == nil {
		s.permissionButtons[request.RequestID] = make(map[string]*widget.Clickable)
	}
	for _, option := range request.Options {
		if s.permissionButtons[request.RequestID][option.ID] == nil {
			s.permissionButtons[request.RequestID][option.ID] = new(widget.Clickable)
		}
	}

	for {
		evt, ok := gtx.Event(
			key.Filter{Name: key.NameReturn},
			key.Filter{Name: key.NameEscape},
		)
		if !ok {
			break
		}
		if e, ok := evt.(key.Event); ok && e.State == key.Press {
			if e.Name == key.NameReturn {
				for _, opt := range request.Options {
					optLower := strings.ToLower(opt.ID)
					if strings.Contains(optLower, "once") || strings.Contains(optLower, "allow") {
						s.bind.ResolvePermission(request.RequestID, opt.ID)
						break
					}
				}
			} else if e.Name == key.NameEscape {
				for _, opt := range request.Options {
					optLower := strings.ToLower(opt.ID)
					if strings.Contains(optLower, "reject") || strings.Contains(optLower, "deny") {
						s.bind.ResolvePermission(request.RequestID, opt.ID)
						break
					}
				}
			}
		}
	}

	return s.layoutPermissionRequestCard(gtx, state, request)
}

type questionInteractionState struct {
	selectedOptions map[string]bool
	customAnswer    widget.Editor
	submitButton    widget.Clickable
	declineButton   widget.Clickable
	optionButtons   map[string]*widget.Clickable
}

func (s *Shell) layoutQuestionPanel(gtx layout.Context, state desktopstate.State, request desktopstate.QuestionRequest) layout.Dimensions {
	if s.questionStates[request.RequestID] == nil {
		qs := &questionInteractionState{
			selectedOptions: make(map[string]bool),
			optionButtons:   make(map[string]*widget.Clickable),
		}
		for _, q := range request.Questions {
			if q.Recommended != "" {
				qs.selectedOptions[q.Recommended] = true
			}
		}
		s.questionStates[request.RequestID] = qs
	}
	qs := s.questionStates[request.RequestID]

	for {
		evt, ok := gtx.Event(
			key.Filter{Name: key.NameReturn},
			key.Filter{Name: key.NameEscape},
			key.Filter{Name: "1"}, key.Filter{Name: "2"}, key.Filter{Name: "3"},
			key.Filter{Name: "4"}, key.Filter{Name: "5"}, key.Filter{Name: "6"},
			key.Filter{Name: "7"}, key.Filter{Name: "8"}, key.Filter{Name: "9"},
		)
		if !ok {
			break
		}
		if e, ok := evt.(key.Event); ok && e.State == key.Press {
			if e.Name == key.NameEscape {
				delete(s.questionStates, request.RequestID)
				if s.bind.ResolveQuestion != nil {
					s.bind.ResolveQuestion(request.RequestID, desktopstate.QuestionResponse{
						Status: "declined",
						Answer: "User declined to answer",
					})
				}
				break
			}
			if e.Name == key.NameReturn && !gtx.Focused(&qs.customAnswer) {
				hasAnswer := len(qs.selectedOptions) > 0 || strings.TrimSpace(qs.customAnswer.Text()) != ""
				if hasAnswer {
					var selected []string
					for opt, sel := range qs.selectedOptions {
						if sel {
							selected = append(selected, opt)
						}
					}
					custom := strings.TrimSpace(qs.customAnswer.Text())
					answer := strings.Join(selected, ", ")
					if custom != "" {
						if answer != "" {
							answer += "\n" + custom
						} else {
							answer = custom
						}
					}
					delete(s.questionStates, request.RequestID)
					if s.bind.ResolveQuestion != nil {
						s.bind.ResolveQuestion(request.RequestID, desktopstate.QuestionResponse{
							Status:          "answered",
							Answer:          answer,
							SelectedOptions: selected,
						})
					}
				}
				break
			}
			if !gtx.Focused(&qs.customAnswer) && len(e.Name) == 1 && e.Name[0] >= '1' && e.Name[0] <= '9' {
				numIdx := int(e.Name[0] - '1')
				for _, q := range request.Questions {
					if numIdx < len(q.Options) {
						opt := q.Options[numIdx]
						if !q.Multiple {
							for _, otherOpt := range q.Options {
								delete(qs.selectedOptions, otherOpt)
							}
							qs.selectedOptions[opt] = true
						} else {
							if qs.selectedOptions[opt] {
								delete(qs.selectedOptions, opt)
							} else {
								qs.selectedOptions[opt] = true
							}
						}
					}
				}
			}
		}
	}

	for _, q := range request.Questions {
		for _, opt := range q.Options {
			if qs.optionButtons[opt] == nil {
				qs.optionButtons[opt] = new(widget.Clickable)
			}
			if qs.optionButtons[opt].Clicked(gtx) {
				if !q.Multiple {
					for _, otherOpt := range q.Options {
						delete(qs.selectedOptions, otherOpt)
					}
					qs.selectedOptions[opt] = true
				} else {
					if qs.selectedOptions[opt] {
						delete(qs.selectedOptions, opt)
					} else {
						qs.selectedOptions[opt] = true
					}
				}
			}
		}
	}

	return s.layoutQuestionRequestCard(gtx, request, qs)
}

func activePermission(state desktopstate.State, sessionID string, agentIDs ...string) *desktopstate.PermissionRequest {
	for _, request := range state.PermissionInbox {
		if request.SessionID == sessionID && (len(agentIDs) == 0 || agentIDs[0] == "" || request.AgentID == agentIDs[0]) {
			item := request
			item.Options = append([]desktopstate.PermissionOption(nil), request.Options...)
			return &item
		}
	}
	return nil
}

func activeQuestion(state desktopstate.State, sessionID string, agentIDs ...string) *desktopstate.QuestionRequest {
	for _, request := range state.QuestionInbox {
		if request.SessionID == sessionID && (len(agentIDs) == 0 || agentIDs[0] == "" || request.AgentID == agentIDs[0]) {
			item := request
			return &item
		}
	}
	return nil
}
