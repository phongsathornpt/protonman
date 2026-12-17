//go:build desktop || desktop_gio

package shell

import (
	"slices"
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
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.LayoutActionIcon(gtx, icon, 13, accentColor)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Left: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return s.layoutLabel(gtx, item.Title, textLabelSmall, font.Medium, s.theme.Colors.OnSurface, 1)
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if strings.TrimSpace(item.Text) == "" {
					return layout.Dimensions{}
				}
				return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return s.layoutLabel(gtx, item.Text, textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
				})
			}),
		)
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

type questionItemInteractionState struct {
	selectedOptions map[string]bool
	customAnswer    widget.Editor
	optionButtons   map[string]*widget.Clickable
}

type questionInteractionState struct {
	items          []questionItemInteractionState
	activeQuestion int
	collapsed      bool
	submitButton   widget.Clickable
	skipButton     widget.Clickable
	nextButton     widget.Clickable
	backButton     widget.Clickable
	collapseButton widget.Clickable
	closeButton    widget.Clickable
}

func newQuestionInteractionState(request desktopstate.QuestionRequest) *questionInteractionState {
	qs := &questionInteractionState{items: make([]questionItemInteractionState, len(request.Questions))}
	for i, q := range request.Questions {
		item := questionItemInteractionState{
			selectedOptions: make(map[string]bool),
			customAnswer:    widget.Editor{MaxLen: 4096},
			optionButtons:   make(map[string]*widget.Clickable),
		}
		if q.Recommended != "" {
			item.selectedOptions[q.Recommended] = true
		}
		qs.items[i] = item
	}
	return qs
}

func orderedQuestionOptions(question desktopstate.QuestionItemState) []string {
	options := slices.Clone(question.Options)
	if question.Recommended == "" || len(options) == 0 {
		return options
	}
	index := slices.Index(options, question.Recommended)
	if index <= 0 {
		return options
	}
	ordered := make([]string, 0, len(options))
	ordered = append(ordered, options[index])
	ordered = append(ordered, options[:index]...)
	ordered = append(ordered, options[index+1:]...)
	return ordered
}

func (qs *questionInteractionState) clampActive(count int) {
	if len(qs.items) == 0 {
		qs.activeQuestion = 0
		return
	}
	if qs.activeQuestion < 0 {
		qs.activeQuestion = 0
	}
	if qs.activeQuestion >= count {
		qs.activeQuestion = max(0, count-1)
	}
}

func (qs *questionInteractionState) previous() {
	if qs.activeQuestion > 0 {
		qs.activeQuestion--
	}
}

func (qs *questionInteractionState) next(count int) {
	if qs.activeQuestion < count-1 {
		qs.activeQuestion++
	}
}

func (item *questionItemInteractionState) answer(options []string) (string, []string, bool) {
	selected := make([]string, 0, len(options))
	for _, option := range options {
		if item.selectedOptions[option] {
			selected = append(selected, option)
		}
	}
	answer := strings.Join(selected, ", ")
	custom := strings.TrimSpace(item.customAnswer.Text())
	if custom != "" {
		if answer != "" {
			answer += "\n" + custom
		} else {
			answer = custom
		}
	}
	return answer, selected, answer != ""
}

func (qs *questionInteractionState) itemAnswered(index int, question desktopstate.QuestionItemState) bool {
	if index < 0 || index >= len(qs.items) {
		return false
	}
	_, _, answered := qs.items[index].answer(question.Options)
	return answered
}

func (qs *questionInteractionState) allAnswered(questions []desktopstate.QuestionItemState) bool {
	if len(questions) == 0 || len(questions) != len(qs.items) {
		return false
	}
	for i, q := range questions {
		if !qs.itemAnswered(i, q) {
			return false
		}
	}
	return true
}

func (qs *questionInteractionState) answeredCount(questions []desktopstate.QuestionItemState) int {
	count := 0
	for i, q := range questions {
		if qs.itemAnswered(i, q) {
			count++
		}
	}
	return count
}

func (qs *questionInteractionState) selectOption(question desktopstate.QuestionItemState, questionIndex int, option string) {
	if questionIndex < 0 || questionIndex >= len(qs.items) {
		return
	}
	item := &qs.items[questionIndex]
	if !question.Multiple {
		for existing := range item.selectedOptions {
			delete(item.selectedOptions, existing)
		}
		item.selectedOptions[option] = true
		return
	}
	if item.selectedOptions[option] {
		delete(item.selectedOptions, option)
	} else {
		item.selectedOptions[option] = true
	}
}

func (qs *questionInteractionState) selectOptionByNumber(question desktopstate.QuestionItemState, questionIndex, number int) bool {
	options := orderedQuestionOptions(question)
	if number < 0 || number >= len(options) {
		return false
	}
	qs.selectOption(question, questionIndex, options[number])
	return true
}

func (qs *questionInteractionState) response(questions []desktopstate.QuestionItemState) desktopstate.QuestionResponse {
	if len(questions) == 0 || len(qs.items) != len(questions) {
		return desktopstate.QuestionResponse{Status: "declined", Answer: "Question unavailable"}
	}
	if len(questions) == 1 {
		answer, selected, _ := qs.items[0].answer(questions[0].Options)
		return desktopstate.QuestionResponse{
			Status:          "answered",
			Answer:          answer,
			SelectedOptions: selected,
		}
	}
	answers := make([]desktopstate.QuestionAnswerItem, len(questions))
	for i, q := range questions {
		answer, selected, _ := qs.items[i].answer(q.Options)
		answers[i] = desktopstate.QuestionAnswerItem{
			Question:        q.Question,
			Answer:          answer,
			SelectedOptions: selected,
		}
	}
	return desktopstate.QuestionResponse{Status: "answered", Answers: answers}
}

func (s *Shell) ensureQuestionInteraction(request desktopstate.QuestionRequest) *questionInteractionState {
	qs := s.questionStates[request.RequestID]
	if qs == nil || len(qs.items) != len(request.Questions) {
		qs = newQuestionInteractionState(request)
		s.questionStates[request.RequestID] = qs
	}
	return qs
}

func (s *Shell) declineQuestion(request desktopstate.QuestionRequest) {
	delete(s.questionStates, request.RequestID)
	if s.bind.ResolveQuestion != nil {
		s.bind.ResolveQuestion(request.RequestID, desktopstate.QuestionResponse{
			Status: "declined",
			Answer: "User skipped question",
		})
	}
}

func (s *Shell) submitQuestion(request desktopstate.QuestionRequest, qs *questionInteractionState) {
	delete(s.questionStates, request.RequestID)
	if s.bind.ResolveQuestion != nil {
		s.bind.ResolveQuestion(request.RequestID, qs.response(request.Questions))
	}
}

func (s *Shell) layoutQuestionPanel(gtx layout.Context, state desktopstate.State, request desktopstate.QuestionRequest) layout.Dimensions {
	if len(request.Questions) == 0 {
		return layout.Dimensions{}
	}
	qs := s.ensureQuestionInteraction(request)
	qs.clampActive(len(request.Questions))
	for i := range request.Questions {
		for _, option := range request.Questions[i].Options {
			if qs.items[i].optionButtons[option] == nil {
				qs.items[i].optionButtons[option] = new(widget.Clickable)
			}
		}
	}

	for {
		evt, ok := gtx.Event(
			key.Filter{Name: key.NameReturn},
			key.Filter{Name: key.NameEscape},
			key.Filter{Name: key.NameLeftArrow},
			key.Filter{Name: key.NameRightArrow},
			key.Filter{Name: "1"}, key.Filter{Name: "2"}, key.Filter{Name: "3"},
			key.Filter{Name: "4"}, key.Filter{Name: "5"}, key.Filter{Name: "6"},
			key.Filter{Name: "7"}, key.Filter{Name: "8"}, key.Filter{Name: "9"},
		)
		if !ok {
			break
		}
		e, ok := evt.(key.Event)
		if !ok || e.State != key.Press {
			continue
		}
		if e.Name == key.NameEscape {
			s.declineQuestion(request)
			break
		}
		if qs.collapsed {
			continue
		}
		activeItem := &qs.items[qs.activeQuestion]
		if gtx.Focused(&activeItem.customAnswer) {
			continue
		}
		switch e.Name {
		case key.NameLeftArrow:
			qs.previous()
		case key.NameRightArrow:
			qs.next(len(request.Questions))
		case key.NameReturn:
			current := request.Questions[qs.activeQuestion]
			if !qs.itemAnswered(qs.activeQuestion, current) {
				continue
			}
			if qs.activeQuestion < len(request.Questions)-1 {
				qs.next(len(request.Questions))
			} else if qs.allAnswered(request.Questions) {
				s.submitQuestion(request, qs)
			}
		default:
			if len(e.Name) == 1 && e.Name[0] >= '1' && e.Name[0] <= '9' {
				number := int(e.Name[0] - '1')
				question := request.Questions[qs.activeQuestion]
				options := orderedQuestionOptions(question)
				if number == len(options) {
					gtx.Execute(key.FocusCmd{Tag: &activeItem.customAnswer})
				} else {
					qs.selectOptionByNumber(question, qs.activeQuestion, number)
				}
			}
		}
	}

	activeIndex := qs.activeQuestion
	activeQuestion := request.Questions[activeIndex]
	activeItem := &qs.items[activeIndex]
	for _, option := range activeQuestion.Options {
		if activeItem.optionButtons[option].Clicked(gtx) {
			qs.selectOption(activeQuestion, activeIndex, option)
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
