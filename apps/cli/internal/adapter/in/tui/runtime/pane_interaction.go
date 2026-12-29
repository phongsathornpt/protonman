package runtime

import (
	"context"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/paneutil"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/questionbridge"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/state/runtimeui"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/mentionview"
	panecommon "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/common"
	questionpane "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/question"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
	questiontool "github.com/phongsathornpt/protonman/apps/cli/internal/core/question"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
	tododomain "github.com/phongsathornpt/protonman/apps/cli/internal/feature/todo"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

type paneActionKind uint8

const (
	paneActionNone paneActionKind = iota
	paneActionClose
	paneActionAcceptSlash
	paneActionAcceptMention
	paneActionToggleSkill
	paneActionReloadModels
	paneActionApplyModelSetup
	paneActionOpenProviderSelect
	paneActionOpenProviderEditor
	paneActionPermissionActivity
	paneActionPermissionResolve
	paneActionSetPermissionMode
	paneActionOpenPermissionRules
	paneActionSetLowConcurrency
	paneActionResumeSession
	paneActionReloadSessions
	paneActionScrollLines
	paneActionScrollPage
	paneActionProviderDelete
	paneActionProviderActivate
	paneActionProviderModels
	paneActionProviderEdit
	paneActionProviderFetch
	paneActionProviderSave
	paneActionQuestionResolve
)

type paneAction struct {
	kind             paneActionKind
	paneID           string
	sessionID        string
	reasoning        domain.ReasoningEffort
	runSlash         bool
	skillName        string
	providerName     string
	modelID          string
	activity         string
	permission       permissionOption
	permissionMode   permissionModeChoice
	lowConcurrency   modelconfig.LowConcurrencySetting
	scrollLines      int
	key              tea.KeyPressMsg
	providerItem     providerSelectItem
	providerSave     providerSaveRequest
	questionResponse questiontool.Response
}

type paneKeyResult struct {
	handled bool
	cmd     tea.Cmd
	action  paneAction
}

type isolatedPaneKeyHandler interface {
	HandlePaneKey(paneRenderContext, tea.KeyPressMsg) paneKeyResult
}

type isolatedPanePasteHandler interface {
	HandlePanePaste(paneRenderContext, tea.PasteMsg) paneKeyResult
}

type isolatedPaneMsgHandler interface {
	HandlePaneMsg(paneRenderContext, tea.Msg) paneKeyResult
}

func (m *bubbleModel) applyPaneAction(action paneAction) tea.Cmd {
	switch action.kind {
	case paneActionClose:
		m.panes.bottom.remove(action.paneID)
	case paneActionAcceptSlash:
		_, cmd := m.acceptSlash(action.runSlash)
		return cmd
	case paneActionAcceptMention:
		_, cmd := m.acceptMention()
		return cmd
	case paneActionToggleSkill:
		if m.skills == nil {
			return nil
		}
		active, err := m.skills.Toggle(action.skillName)
		if err != nil {
			m.appendError(err.Error())
			m.refreshViewport()
			return nil
		}
		m.persistActiveSkills()
		state := "Deactivated"
		if active {
			state = "Activated"
		}
		noticeCmd := m.showTransientNotice(fmt.Sprintf("%s skill %q", state, action.skillName))
		if view, _ := m.panes.bottom.find(skillsViewID).(*skillsPaneView); view != nil {
			refreshCmd := view.refreshItems(newPaneRenderContext(m))
			return tea.Batch(noticeCmd, refreshCmd)
		}
		return noticeCmd
	case paneActionReloadModels:
		if view, _ := m.panes.bottom.find(modelSetupViewID).(*modelSetupPaneView); view != nil {
			return view.loadProvider(m, action.runSlash)
		}
	case paneActionApplyModelSetup:
		m.panes.bottom.remove(modelSetupViewID)
		return m.beginModelSetupSelect(action.providerName, action.modelID, action.reasoning, false)
	case paneActionOpenProviderSelect:
		m.panes.bottom.remove(modelSetupViewID)
		if !m.panes.bottom.has(providerSelectViewID) {
			m.panes.bottom.push(newProviderSelectPaneView(m))
		}
	case paneActionOpenProviderEditor:
		m.panes.bottom.remove(modelSetupViewID)
		m.panes.bottom.remove(providerSelectViewID)
		if !m.panes.bottom.has(providerViewID) {
			m.pushProviderPane(newProviderPaneView())
		}
	case paneActionPermissionActivity:
		m.activity = action.activity
	case paneActionPermissionResolve:
		return m.resolvePermission(action.permission)
	case paneActionQuestionResolve:
		return m.resolveQuestion(action.questionResponse)
	case paneActionSetPermissionMode:
		m.panes.bottom.remove(permissionModeViewID)
		m.applyPermissionModeChoice(action.permissionMode)
	case paneActionOpenPermissionRules:
		m.panes.bottom.remove(permissionModeViewID)
		m.openPermissionRulesPane()
	case paneActionSetLowConcurrency:
		m.panes.bottom.remove(lowConcurrencyViewID)
		return m.applyLowConcurrencySetting(action.lowConcurrency)
	case paneActionResumeSession:
		m.panes.bottom.remove(sessionResumeViewID)
		return m.resumeSession(action.sessionID)
	case paneActionReloadSessions:
		m.reloadSessionResumePane()
	case paneActionScrollLines:
		m.scrollConversationLines(action.scrollLines)
	case paneActionScrollPage:
		return m.updateConversationViewport(action.key)
	case paneActionProviderDelete:
		m.panes.bottom.remove(providerSelectViewID)
		return m.beginProviderDelete(action.providerItem.name)
	case paneActionProviderActivate:
		m.panes.bottom.remove(providerSelectViewID)
		return m.beginProviderSelect(action.providerItem.name)
	case paneActionProviderModels:
		m.panes.bottom.remove(providerSelectViewID)
		if !m.panes.bottom.has(modelSetupViewID) {
			mv := newModelSetupPaneViewForProvider(m, action.providerItem.name)
			m.panes.bottom.push(mv)
			if _, ok := m.providers[strings.ToLower(action.providerItem.name)]; ok {
				return mv.loadProvider(m, false)
			}
		}
	case paneActionProviderEdit:
		m.panes.bottom.remove(providerSelectViewID)
		if !m.panes.bottom.has(providerViewID) {
			item := action.providerItem
			if item.isConfigured {
				if cfg, ok := m.providers[strings.ToLower(item.name)]; ok {
					pv := newProviderPaneViewWithConfig(cfg)
					pv.activateOnSave = item.isActive
					m.pushProviderPane(pv)
				} else {
					pv := newProviderPaneViewWithPreset(item.name)
					pv.activateOnSave = item.isActive
					m.pushProviderPane(pv)
				}
			} else if item.kind == providerItemPreset {
				m.pushProviderPane(newProviderPaneViewWithPreset(item.presetID))
			} else {
				m.pushProviderPane(newProviderPaneView())
			}
		}
	case paneActionProviderFetch:
		if view, _ := m.panes.bottom.find(providerViewID).(*providerPaneView); view != nil {
			return view.beginFetch(m.ctx, m.application.Models, m.runtimeConfig.ModelDiscoveryTimeout)
		}
	case paneActionProviderSave:
		return m.beginProviderSave(action.providerSave)
	}
	return nil
}

type paneRenderContext struct {
	width              int
	height             int
	activeModel        string
	spinner            string
	projectTrusted     bool
	hasWorkDir         bool
	workDir            string
	skillItems         []skillListItem
	todos              []tododomain.Item
	todoRevision       uint64
	activeGoal         string
	slashMatches       []slashCommand
	mentionMatches     []mentionview.Item
	agentSnapshot      []agent.AgentStatus
	agentActivity      map[string]string
	subagentsEnabled   bool
	keyboardCapability keyboardCapability
	providers          map[string]modelconfig.Provider
}

// basePaneRenderContext builds the cheap scalar part of a render context.
// Collections are attached only by the context builder for the pane that
// actually reads them; slices/maps are shared read-only rather than cloned.
func (m *bubbleModel) basePaneRenderContext() paneRenderContext {
	ctx := paneRenderContext{width: defaultBubbleWidth, height: defaultBubbleHeight}
	if m == nil {
		return ctx
	}
	ctx.width = m.layout.width
	ctx.height = m.layout.height
	ctx.activeModel = m.activeModel
	ctx.activeGoal = strings.TrimSpace(m.activeGoal)
	ctx.todoRevision = m.todoRevision
	ctx.spinner = m.spinnerIndicator()
	ctx.projectTrusted = m.projectTrusted
	ctx.hasWorkDir = m.workDir != ""
	ctx.workDir = m.workDir
	ctx.subagentsEnabled = m.subagentsEnabled
	ctx.keyboardCapability = m.keyboardCapability
	return ctx
}

func (m *bubbleModel) skillListSnapshot() []skillListItem {
	if m == nil || m.skills == nil {
		return nil
	}
	skills := m.skills.List()
	if len(skills) == 0 {
		return nil
	}
	items := make([]skillListItem, 0, len(skills))
	for _, item := range skills {
		items = append(items, skillListItem{
			name:        item.Name,
			description: item.Description,
			scope:       string(item.Scope),
			active:      m.skills.IsActivated(item.Name),
		})
	}
	return items
}

func (m *bubbleModel) agentActivityStrings() map[string]string {
	if m == nil || len(m.agentActivity) == 0 {
		return nil
	}
	activity := make(map[string]string, len(m.agentActivity))
	for id, state := range m.agentActivity {
		activity[id] = state.String()
	}
	return activity
}

// paneRenderContextForRender builds only what the pane being rendered reads.
func (m *bubbleModel) paneRenderContextForRender(top bottomPaneView) paneRenderContext {
	ctx := m.basePaneRenderContext()
	switch top.(type) {
	case *skillsPaneView:
		ctx.skillItems = m.skillListSnapshot()
	case *todoPaneView:
		ctx.todos = m.todo
	case *agentsPaneView:
		if m != nil {
			ctx.agentSnapshot = m.agentSnapshot
			ctx.agentActivity = m.agentActivityStrings()
		}
	}
	return ctx
}

// paneRenderContextForHandler builds only what the pane handling input reads.
// Model setup and most list panes ignore the context entirely.
func (m *bubbleModel) paneRenderContextForHandler(top bottomPaneView) paneRenderContext {
	ctx := m.basePaneRenderContext()
	switch view := top.(type) {
	case *providerPaneView:
		if m != nil {
			ctx.providers = m.providers
		}
	case *skillsPaneView:
		ctx.skillItems = m.skillListSnapshot()
	case *todoPaneView:
		if m != nil {
			ctx.todos = m.todo
		}
	case *slashPaneView:
		if m != nil && !view.ready {
			ctx.slashMatches = m.slashMatches()
		}
	case *mentionPaneView:
		if m != nil && !view.ready {
			ctx.mentionMatches = m.mentionMatches()
		}
	}
	return ctx
}

// newPaneRenderContext is the full context used by tests and rare non-hot
// paths. Collections are shared read-only instead of cloned per call.
func newPaneRenderContext(m *bubbleModel) paneRenderContext {
	ctx := m.basePaneRenderContext()
	if m == nil {
		return ctx
	}
	ctx.todos = m.todo
	ctx.slashMatches = m.slashMatches()
	ctx.mentionMatches = m.mentionMatches()
	ctx.agentSnapshot = m.agentSnapshot
	ctx.providers = m.providers
	ctx.agentActivity = m.agentActivityStrings()
	ctx.skillItems = m.skillListSnapshot()
	return ctx
}

// --- Question Pane ---

const questionViewID = "question"

type questionRequest = questionbridge.Request
type questionRequestMsg = questionbridge.RequestMsg

type questionPaneView struct {
	pending         questionRequest
	items           []questiontool.QuestionItem
	currentQuestion int
	answers         []questiontool.AnswerItem
	index           int
	selected        map[int]bool
	writeInMode     bool
	writeInText     string
	tone            panecommon.Tone
}

func (*questionPaneView) ID() string                             { return questionViewID }
func (*questionPaneView) PresentationMode() panePresentationMode { return paneBlocking }

func (v *questionPaneView) Render(ctx paneRenderContext) string {
	return v.card(ctx)
}

func orderedQuestionOptions(item questiontool.QuestionItem) []string {
	options := append([]string(nil), item.Options...)
	if item.Recommended == "" || len(options) == 0 {
		return options
	}
	index := -1
	for i, opt := range options {
		if opt == item.Recommended || strings.EqualFold(opt, item.Recommended) {
			index = i
			break
		}
	}
	if index <= 0 {
		return options
	}
	ordered := make([]string, 0, len(options))
	ordered = append(ordered, options[index])
	ordered = append(ordered, options[:index]...)
	ordered = append(ordered, options[index+1:]...)
	return ordered
}

func (v *questionPaneView) initQuestionState() {
	v.index = 0
	v.selected = make(map[int]bool)
	v.writeInMode = false
	v.writeInText = ""
	if v.currentQuestion < len(v.items) {
		item := v.items[v.currentQuestion]
		for i, opt := range orderedQuestionOptions(item) {
			if (item.Recommended != "" && (opt == item.Recommended || strings.EqualFold(opt, item.Recommended))) ||
				strings.Contains(opt, "(Recommended)") {
				v.index = i
				break
			}
		}
	}
}

func (v *questionPaneView) card(ctx paneRenderContext) string {
	if len(v.items) == 0 {
		return ""
	}
	item := v.items[v.currentQuestion]
	result := questionpane.QuestionView(questionpane.QuestionSnapshot{
		Width:          ctx.width,
		Height:         ctx.height,
		Question:       item.Question,
		Options:        orderedQuestionOptions(item),
		Multiple:       item.Multiple,
		Recommended:    item.Recommended,
		QuestionIndex:  v.currentQuestion,
		TotalQuestions: len(v.items),
		Index:          v.index,
		Selected:       v.selected,
		WriteInMode:    v.writeInMode,
		WriteInText:    v.writeInText,
		Tone:           v.tone,
	})

	return renderWideSettingsCard(ctx, paneToneColor(result.Tone), result.Rows)
}

func (v *questionPaneView) HandlePaneKey(_ paneRenderContext, message tea.KeyPressMsg) paneKeyResult {
	if len(v.items) == 0 {
		return paneKeyResult{handled: true}
	}
	item := v.items[v.currentQuestion]
	options := orderedQuestionOptions(item)
	hasOptions := len(options) > 0

	resolveDeclined := func() paneKeyResult {
		return paneKeyResult{
			handled: true,
			action: paneAction{
				kind: paneActionQuestionResolve,
				questionResponse: questiontool.Response{
					Status: questiontool.StatusDeclined,
					Answer: "User declined to answer",
				},
			},
		}
	}

	recordAnswerAndAdvance := func(ans string, selected []string) paneKeyResult {
		ansItem := questiontool.AnswerItem{
			Question:        item.Question,
			Answer:          ans,
			SelectedOptions: selected,
		}
		if v.currentQuestion < len(v.answers) {
			v.answers[v.currentQuestion] = ansItem
		} else {
			v.answers = append(v.answers, ansItem)
		}

		if v.currentQuestion < len(v.items)-1 {
			v.currentQuestion++
			v.initQuestionState()
			return paneKeyResult{handled: true}
		}

		var finalAnswer string
		if len(v.answers) == 1 {
			finalAnswer = v.answers[0].Answer
		} else {
			var sb strings.Builder
			for i, a := range v.answers {
				if i > 0 {
					sb.WriteString("\n")
				}
				sb.WriteString(fmt.Sprintf("%d. %s: %s", i+1, a.Question, a.Answer))
			}
			finalAnswer = sb.String()
		}
		primarySelected := selected
		if len(v.answers) > 0 {
			primarySelected = v.answers[0].SelectedOptions
		}
		return paneKeyResult{
			handled: true,
			action: paneAction{
				kind: paneActionQuestionResolve,
				questionResponse: questiontool.Response{
					Status:          questiontool.StatusAnswered,
					Answer:          finalAnswer,
					SelectedOptions: primarySelected,
					Answers:         v.answers,
				},
			},
		}
	}

	backtrack := func() paneKeyResult {
		if v.currentQuestion > 0 {
			v.currentQuestion--
			v.initQuestionState()
			return paneKeyResult{handled: true}
		}
		return resolveDeclined()
	}

	if v.writeInMode || !hasOptions {
		switch {
		case key.Matches(message, paneutil.Keys.Escape):
			if hasOptions {
				v.writeInMode = false
				v.index = len(options)
				return paneKeyResult{handled: true}
			}
			return backtrack()
		case key.Matches(message, paneutil.Keys.Confirm):
			text := strings.TrimSpace(v.writeInText)
			if text == "" {
				if hasOptions {
					v.writeInMode = false
					v.index = len(options)
					return paneKeyResult{handled: true}
				}
				return backtrack()
			}
			if item.Multiple {
				selected := make([]string, 0, len(options)+1)
				for i, opt := range options {
					if v.selected != nil && v.selected[i] {
						selected = append(selected, opt)
					}
				}
				selected = append(selected, text)
				return recordAnswerAndAdvance(strings.Join(selected, ", "), selected)
			}
			return recordAnswerAndAdvance(text, nil)
		case message.String() == "backspace":
			if len(v.writeInText) > 0 {
				r := []rune(v.writeInText)
				v.writeInText = string(r[:len(r)-1])
			}
			return paneKeyResult{handled: true}
		case message.Code == ' ' || message.Text == " ":
			v.writeInText += " "
			return paneKeyResult{handled: true}
		default:
			if text := message.Text; len(text) > 0 {
				v.writeInText += paneutil.SanitizeSingleLinePaste(text)
				return paneKeyResult{handled: true}
			}
			return paneKeyResult{handled: true}
		}
	}

	// Normal numbered options mode with the inline Other row as the final entry.
	totalItems := len(options) + 1
	if v.index >= totalItems {
		v.index = totalItems - 1
	}
	if v.index < 0 {
		v.index = 0
	}

	switch {
	case key.Matches(message, paneutil.Keys.Escape) || message.String() == "left":
		return backtrack()
	case key.Matches(message, paneutil.Keys.Up):
		if v.index > 0 {
			v.index--
		}
		return paneKeyResult{handled: true}
	case key.Matches(message, paneutil.Keys.Down):
		if v.index < totalItems-1 {
			v.index++
		}
		return paneKeyResult{handled: true}
	case message.Text == "w" || message.Text == "W":
		v.writeInMode = true
		v.index = len(options)
		return paneKeyResult{handled: true}
	case message.Text >= "1" && message.Text <= "9":
		idx := int(message.Text[0] - '1')
		if idx < len(options) {
			if item.Multiple {
				if v.selected == nil {
					v.selected = make(map[int]bool)
				}
				v.selected[idx] = !v.selected[idx]
				v.index = idx
				return paneKeyResult{handled: true}
			}
			opt := options[idx]
			return recordAnswerAndAdvance(opt, []string{opt})
		}
		if idx == len(options) {
			v.index = len(options)
			v.writeInMode = true
		}
		return paneKeyResult{handled: true}
	case message.Text == " ":
		if item.Multiple && v.index < len(options) {
			if v.selected == nil {
				v.selected = make(map[int]bool)
			}
			v.selected[v.index] = !v.selected[v.index]
			return paneKeyResult{handled: true}
		}
		return paneKeyResult{handled: true}
	case key.Matches(message, paneutil.Keys.Confirm):
		if v.index == len(options) {
			v.writeInMode = true
			return paneKeyResult{handled: true}
		}
		if item.Multiple {
			selected := make([]string, 0)
			for i, opt := range options {
				if v.selected != nil && v.selected[i] {
					selected = append(selected, opt)
				}
			}
			if len(selected) == 0 && v.index < len(options) {
				selected = append(selected, options[v.index])
			}
			ans := strings.Join(selected, ", ")
			return recordAnswerAndAdvance(ans, selected)
		}
		opt := options[v.index]
		return recordAnswerAndAdvance(opt, []string{opt})
	default:
		return paneKeyResult{handled: true}
	}
}

func (v *questionPaneView) HandlePanePaste(_ paneRenderContext, message tea.PasteMsg) paneKeyResult {
	if !v.writeInMode {
		return paneKeyResult{}
	}
	paneutil.AppendSingleLinePaste(&v.writeInText, message)
	return paneKeyResult{handled: true}
}

func (m *bubbleModel) questionView() *questionPaneView {
	if m.panes.bottom == nil {
		return nil
	}
	view, _ := m.panes.bottom.find(questionViewID).(*questionPaneView)
	return view
}

func (m *bubbleModel) openQuestion(request questionRequest) {
	if m.panes.bottom == nil {
		request.Respond(questiontool.Response{Status: questiontool.StatusDeclined, Answer: "UI unavailable"}, context.Canceled)
		return
	}
	if m.questionView() != nil {
		m.pendingQuestions = append(m.pendingQuestions, request)
		return
	}
	items := request.Request.NormalizedItems()
	view := &questionPaneView{
		pending:         request,
		items:           items,
		currentQuestion: 0,
		answers:         make([]questiontool.AnswerItem, 0, len(items)),
		selected:        make(map[int]bool),
		tone:            panecommon.ToneUser,
	}
	view.initQuestionState()
	m.panes.bottom.push(view)
	m.requestRelayout()
	m.reconcileLayout()
	if !runtimeui.IsWaitingForQuestion(m.activity) && !runtimeui.IsWaitingForPermission(m.activity) {
		m.pendingActivity = m.activity
	}
	m.activity = runtimeui.ActivityWaitingForQuestion
}

func (m *bubbleModel) cancelAllQuestions(reason string) {
	if m == nil {
		return
	}
	res := questiontool.Response{Status: questiontool.StatusDeclined, Answer: reason}
	if view := m.questionView(); view != nil {
		view.pending.Respond(res, context.Canceled)
		m.panes.bottom.remove(questionViewID)
	}
	for i := range m.pendingQuestions {
		m.pendingQuestions[i].Respond(res, context.Canceled)
	}
	m.pendingQuestions = nil
}

func (m *bubbleModel) resolveQuestion(response questiontool.Response) tea.Cmd {
	view := m.questionView()
	if view == nil {
		return nil
	}
	view.pending.Respond(response)
	m.panes.bottom.remove(questionViewID)
	if len(m.pendingQuestions) > 0 && m.busy {
		next := m.pendingQuestions[0]
		m.pendingQuestions = m.pendingQuestions[1:]
		m.openQuestion(next)
		return nil
	}
	m.cancelAllQuestions("turn is no longer active")
	m.requestRelayout()
	m.reconcileLayout()
	if m.hasPermissionView() {
		m.activity = runtimeui.ActivityWaitingForPermission
	} else {
		m.activity = m.pendingActivity
		if m.activity == "" || runtimeui.IsWaitingForQuestion(m.activity) {
			if m.busy {
				m.activity = "running tool"
			} else {
				m.activity = runtimeui.ActivityReady
			}
		}
	}
	return nil
}
