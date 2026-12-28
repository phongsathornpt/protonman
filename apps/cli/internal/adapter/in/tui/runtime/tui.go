// Package runtime provides the Bubble Tea fullscreen terminal adapter for Protonman.
package runtime

import (
	"context"
	"errors"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/permissionbridge"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/questionbridge"
	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/appconfig"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/skill"
	tododomain "github.com/phongsathornpt/protonman/apps/cli/internal/feature/todo"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

// BubbleTeaUI is the Bubble Tea terminal adapter over Protonman services.
type BubbleTeaUI struct {
	service                 app.ToolService
	registry                tool.Registry
	skills                  *skill.Registry
	todoStore               tododomain.Repository
	todoHandlerFactory      TodoHandlerFactory
	runner                  app.Conversation
	application             app.Services
	bridge                  *permissionbridge.Bridge
	questionBridge          *questionbridge.Bridge
	agents                  app.Agents
	workDir                 string
	readResolver            ReadResolver
	initialMessages         []domain.Message
	activeGoal              string
	finalActiveGoal         string
	finalMessages           []domain.Message
	finalAgentProfile       string
	finalReasoningEffort    domain.ReasoningEffort
	lowConcurrencyMode      modelconfig.LowConcurrencySetting
	modelConfig             modelconfig.Selection
	agentConfig             appconfig.AgentConfig
	hasAgentConfig          bool
	runtimeConfig           appconfig.RuntimeConfig
	hasRuntimeConfig        bool
	providers               map[string]modelconfig.Provider
	sessionID               string
	sessions                *app.Sessions
	workspaceKey            string
	projectTrusted          bool
	projectConfigSources    []string
	projectConfigProvenance map[string]appconfig.ValueSource
}

// NewBubbleTea creates the component-based fullscreen TUI.
func NewBubbleTea(
	service app.ToolService,
	registry tool.Registry,
	todoStore tododomain.Repository,
	options ...BubbleTeaOption,
) (*BubbleTeaUI, error) {
	if service == nil {
		return nil, errors.New("bubble tea UI service is required")
	}
	if registry == nil {
		return nil, errors.New("bubble tea UI registry is required")
	}
	ui := &BubbleTeaUI{
		service:        service,
		registry:       registry,
		todoStore:      todoStore,
		bridge:         permissionbridge.New(),
		questionBridge: questionbridge.New(),
	}
	for _, option := range options {
		if option == nil {
			continue
		}
		if err := option(ui); err != nil {
			return nil, err
		}
	}
	ui.finalMessages = domain.SnapshotMessages(ui.initialMessages)
	ui.finalActiveGoal = ui.activeGoal
	ui.finalAgentProfile = ui.agentConfig.Profile
	ui.finalReasoningEffort = ui.agentConfig.ReasoningEffort
	return ui, nil
}

// PermissionPrompt adapts a synchronous service permission request into a
// Bubble Tea modal request/response exchange.
func (ui *BubbleTeaUI) PermissionPrompt(
	ctx context.Context,
	request permission.Request,
) (permission.Resolution, error) {
	return ui.bridge.Prompt(ctx, request)
}

// SessionState returns the latest provider-neutral conversation state owned by
// the TUI. The returned slice can be persisted without sharing mutable backing
// storage with the live Bubble Tea model.
func (ui *BubbleTeaUI) SessionState() []domain.Message {
	return domain.CloneMessages(ui.finalMessages)
}

// SessionID returns the active session ID owned by the TUI (updated after /resume).
func (ui *BubbleTeaUI) SessionID() string {
	return ui.sessionID
}

// ActiveGoal returns the latest persistent objective selected by the TUI.
func (ui *BubbleTeaUI) ActiveGoal() string {
	return ui.finalActiveGoal
}

// AgentProfile returns the latest named profile selected by the TUI.
func (ui *BubbleTeaUI) AgentProfile() string {
	return ui.finalAgentProfile
}

// ReasoningEffort returns the latest explicit session reasoning override.
func (ui *BubbleTeaUI) ReasoningEffort() domain.ReasoningEffort {
	return ui.finalReasoningEffort
}

// LowConcurrencyMode returns the latest session-local low-concurrency override.
func (ui *BubbleTeaUI) LowConcurrencyMode() string {
	return ui.lowConcurrencyMode.String()
}

// Run starts Bubble Tea with raw input, alternate-screen rendering, and mouse
// cell motion. Bubble Tea owns terminal restoration even on program failure.
