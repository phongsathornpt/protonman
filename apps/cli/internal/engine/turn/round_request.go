package turn

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelprofile"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/prompt"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/port"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/usecase"
	"github.com/phongsathornpt/protonman/packages/shared/imageprep"
)

type resolvedModelState struct {
	profile modelprofile.Resolved
	has     bool
}

func resolvedModelStateFor(languageModel port.LanguageModel) resolvedModelState {
	profile, ok := modelprofile.ResolvedFromModel(languageModel)
	return resolvedModelState{profile: profile, has: ok}
}

func (l *Loop) prepareTurnInput(ctx context.Context, messages []domain.Message) ([]domain.Message, []string, string) {
	history := domain.EnsureMessageIDs(messages)
	var promptExtras []string
	if l.promptSpec != nil {
		filtered := make([]domain.Message, 0, len(history))
		for _, message := range history {
			if message.Role == domain.RoleSystem {
				if text := strings.TrimSpace(message.Content); text != "" && !prompt.IsManaged(text) {
					promptExtras = append(promptExtras, text)
				}
				continue
			}
			filtered = append(filtered, message)
		}
		history = filtered
	}
	projectInstructions := ""
	if l.promptSpec != nil {
		loaded, err := prompt.LoadProjectInstructionsWithPolicy(ctx, l.workspacePolicy, l.promptSpec.Workspace)
		if err != nil {
			slog.WarnContext(ctx, "project instructions unavailable", "error", err)
		} else {
			projectInstructions = loaded
		}
	}
	if l.promptSpec == nil {
		history = l.injectLegacySkillPrompt(history)
	}
	return history, promptExtras, projectInstructions
}

func (l *Loop) injectLegacySkillPrompt(history []domain.Message) []domain.Message {
	section := l.currentSkillPromptSection()
	if section == "" {
		return history
	}
	if len(history) > 0 && history[0].Role == domain.RoleSystem {
		base := history[0].Content
		if marker := strings.Index(base, skillPromptMarker); marker >= 0 {
			base = base[:marker]
		}
		history[0].Content = strings.TrimSpace(base + "\n\n" + skillPromptMarker + "\n" + section)
		return history
	}
	return append([]domain.Message{{Role: domain.RoleSystem, Content: skillPromptMarker + "\n" + section}}, history...)
}

func (l *Loop) prepareRoundRequest(
	ctx context.Context,
	history []domain.Message,
	definitions []tool.Definition,
	promptExtras []string,
	projectInstructions string,
	reasoning modelprofile.ReasoningResolution,
	grounding groundingState,
	caps domain.ModelCapabilities,
	safetyBudget *progressSafetyBudget,
	forceNoProgressSynthesis bool,
	forceSafetyBudgetSynthesis bool,
	softToolBudgetWarned bool,
	resolved resolvedModelState,
	round int,
	sink Sink,
) (domain.Request, toolDispatchState, bool, error) {
	var tools []tool.Definition
	var promptTools []tool.Definition
	reqMessages := append([]domain.Message(nil), history...)
	hasCurrentTurnImage := latestUserMessageContainsImage(reqMessages)
	dispatch := toolDispatchState{reason: toolDispatchDisabledNoTools}

	if forceNoProgressSynthesis {
		dispatch.reason = toolDispatchDisabledNoProgress
		if caps.Tools {
			promptTools = definitions
		}
		reqMessages = append(reqMessages, domain.Message{Role: domain.RoleSystem, Content: NoProgressPrompt})
	} else if forceSafetyBudgetSynthesis || (safetyBudget != nil && safetyBudget.exhausted()) {
		dispatch.reason = toolDispatchDisabledSafetyBudget
		if caps.Tools {
			promptTools = definitions
		}
		reqMessages = append(reqMessages, domain.Message{Role: domain.RoleSystem, Content: SafetyBudgetPrompt})
	} else {
		tools = definitions
		if grounding.pending() {
			tools = grounding.filterDefinitions(tools)
		}
		switch {
		case len(tools) > 0 && !caps.Tools:
			tools = nil
			dispatch.reason = toolDispatchDisabledModelTools
		case len(tools) == 0:
			dispatch.reason = toolDispatchDisabledNoTools
		default:
			dispatch.reason = toolDispatchEnabled
			if safetyBudget != nil {
				dispatch.remainingSafetyCalls = safetyBudget.remainingHardLimit()
			}
		}
		promptTools = tools
	}
	if safetyBudget != nil && safetyBudget.shouldWarn(softToolBudgetWarned) && dispatch.enabled() {
		reqMessages = append(reqMessages, domain.Message{Role: domain.RoleSystem, Content: SoftToolBudgetPrompt})
		softToolBudgetWarned = true
	}
	if l.promptSpec != nil {
		spec := l.effectivePromptSpec(promptTools, promptExtras)
		if hasCurrentTurnImage {
			spec.TurnInstructions = append(spec.TurnInstructions, prompt.AttachedImageInstruction)
		}
		spec.GroundingEvidence = string(grounding.evidence)
		if projectInstructions != "" {
			if base := strings.TrimSpace(spec.ProjectInstructions); base != "" {
				spec.ProjectInstructions = base + "\n\n" + projectInstructions
			} else {
				spec.ProjectInstructions = projectInstructions
			}
		}
		spec.Skills = l.currentSkillPromptSection()
		systemPrompt := prompt.Render(spec)
		reqMessages = append([]domain.Message{{Role: domain.RoleSystem, Content: systemPrompt}}, reqMessages...)
		slog.DebugContext(ctx, "turn system prompt prepared",
			"prompt_version", prompt.Version,
			"prompt_bytes", len(systemPrompt),
			"tool_count", len(tools),
			"native_image_input", hasCurrentTurnImage,
		)
	} else if hasCurrentTurnImage {
		reqMessages = append([]domain.Message{{Role: domain.RoleSystem, Content: prompt.AttachedImageInstruction}}, reqMessages...)
	}

	slog.DebugContext(ctx, "turn tool dispatch state",
		"enabled", dispatch.enabled(),
		"reason", dispatch.reason,
		"published_tools", len(tools),
		"tool_calls_used", func() int {
			if safetyBudget != nil {
				return safetyBudget.totalCalls
			}
			return 0
		}(),
		"stagnant_tool_calls", func() int {
			if safetyBudget != nil {
				return safetyBudget.stagnantCalls
			}
			return 0
		}(),
		"remaining_safety_calls", dispatch.remainingSafetyCalls,
	)

	sdkTools := make([]domain.Tool, 0, len(tools))
	if dispatch.enabled() {
		dispatch.providerToCanonical = make(map[string]string, len(tools))
		dispatch.canonicalNames = make(map[string]struct{}, len(tools))
	}
	for _, definition := range tools {
		inputSchema := definition.InputSchema
		if resolved.has {
			inputSchema = modelprofile.PublishInputSchema(resolved.profile, definition.InputSchema)
		}
		publishedName := definition.Name
		if definition.Kind == tool.KindMCP {
			publishedName = tool.ProviderSafeName(definition.Name)
		}
		if dispatch.enabled() {
			if existing, exists := dispatch.providerToCanonical[publishedName]; exists && existing != definition.Name {
				return domain.Request{}, dispatch, softToolBudgetWarned, fmt.Errorf("provider tool alias collision %q for %q and %q", publishedName, existing, definition.Name)
			}
			dispatch.providerToCanonical[publishedName] = definition.Name
			dispatch.canonicalNames[definition.Name] = struct{}{}
		}
		sdkTools = append(sdkTools, domain.Tool{
			Name: publishedName, Description: definition.Description,
			InputSchema: inputSchema, OutputSchema: definition.OutputSchema,
			ProviderOptions: domain.ProviderOptions(definition.ProviderOptions),
			Dynamic:         definition.Kind == tool.KindMCP,
		})
	}

	limits := usecase.ModelTokenLimits(l.languageModel)
	effectiveProfile := modelprofile.Resolved{
		ContextWindow:   limits.ContextWindow,
		MaxInputTokens:  limits.MaxInputTokens,
		MaxOutputTokens: limits.MaxOutputTokens,
	}
	if resolved.has {
		effectiveProfile = resolved.profile
	}
	visionPolicy := modelprofile.EffectiveVisionPolicy(effectiveProfile)

	request := domain.Request{Messages: reqMessages, Tools: sdkTools}
	if preparer, ok := l.languageModel.(port.RequestPreparer); ok {
		prepared, prepareErr := preparer.PrepareRequest(ctx, request)
		if prepareErr != nil {
			return domain.Request{}, dispatch, softToolBudgetWarned, fmt.Errorf("prepare model request: %w", prepareErr)
		}
		request = prepared
	}
	if request.Requirements().Vision {
		if !caps.Vision {
			return domain.Request{}, dispatch, softToolBudgetWarned, fmt.Errorf("model %q does not support image input", l.languageModel.ModelID())
		}
		prepared, err := prepareMessagesImages(request.Messages, imageprep.Policy{
			MaxDimension:   visionPolicy.MaxDimension,
			MaxPatches:     visionPolicy.MaxPatches,
			PatchSize:      visionPolicy.PatchSize,
			MaxOutputBytes: visionPolicy.MaxOutputBytes,
		})
		if err != nil {
			return domain.Request{}, dispatch, softToolBudgetWarned, fmt.Errorf("prepare model images: %w", err)
		}
		request.Messages = prepared
		slog.DebugContext(ctx, "turn model images prepared",
			"token_scheme", visionPolicy.TokenScheme,
			"max_dimension", visionPolicy.MaxDimension,
			"max_patches", visionPolicy.MaxPatches,
		)
	}
	if grounding.pending() && dispatch.enabled() && len(sdkTools) > 0 && resolved.has &&
		resolved.profile.Capabilities.ToolChoiceRequired == modelprofile.SupportYes {
		request.Options.ToolChoice = domain.ToolChoiceRequired
	}
	request.Options.ReasoningEffort = reasoning.Effective
	compactionPolicy := modelprofile.EffectiveCompactionPolicy(effectiveProfile)
	compactedRequest, compaction, err := compactRequestToModelBudgetWithVisionPolicy(request, limits, compactionPolicy, visionPolicy)
	if err != nil {
		return domain.Request{}, dispatch, softToolBudgetWarned, fmt.Errorf("compact model context: %w", err)
	}
	request = compactedRequest
	if compaction.Required() {
		slog.DebugContext(ctx, "turn conversation compacted",
			"stage", compaction.Stage,
			"estimated_input_tokens", compaction.InputTokens,
			"input_budget_tokens", compaction.BudgetTokens,
			"target_tokens", compaction.TargetTokens,
			"message_count", len(request.Messages),
		)
		if err := emit(ctx, sink, Event{Kind: EventCompaction, Round: round, CompactionStage: string(compaction.Stage)}); err != nil {
			return domain.Request{}, dispatch, softToolBudgetWarned, err
		}
	}
	if err := request.Validate(); err != nil {
		return domain.Request{}, dispatch, softToolBudgetWarned, err
	}
	if err := validateContextBudgetWithVisionPolicy(l.languageModel, request, visionPolicy); err != nil {
		return domain.Request{}, dispatch, softToolBudgetWarned, err
	}
	return request, dispatch, softToolBudgetWarned, nil
}

func requestContainsImage(messages []domain.Message) bool {
	return (domain.Request{Messages: messages}).Requirements().Vision
}

func latestUserMessageContainsImage(messages []domain.Message) bool {
	for index := len(messages) - 1; index >= 0; index-- {
		if messages[index].Role != domain.RoleUser {
			continue
		}
		return requestContainsImage([]domain.Message{messages[index]})
	}
	return false
}
