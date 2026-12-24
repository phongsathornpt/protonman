package turn

import (
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/prompt"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/skill"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

func (l *Loop) currentSkillPromptSection() string {
	var catalogItems []skill.CatalogItem
	var activeSkills []skill.Skill
	if l.skillRegistry != nil {
		allSkills := l.skillRegistry.List()
		activeMap := make(map[string]bool)
		for _, name := range l.skillRegistry.ActivatedList() {
			activeMap[name] = true
		}
		for _, candidate := range allSkills {
			if activeMap[candidate.Name] {
				activeSkills = append(activeSkills, candidate)
			} else {
				catalogItems = append(catalogItems, candidate.ToCatalogItem())
			}
		}
	} else if len(l.skills) > 0 {
		catalogItems = append(catalogItems, l.skills...)
	}
	return skill.SystemPromptSection(catalogItems, activeSkills)
}

func (l *Loop) effectivePromptSpec(definitions []tool.Definition, extras []string) prompt.Spec {
	spec := *l.promptSpec
	spec.Capabilities = prompt.ToolCapabilities{}
	spec.Mutations = prompt.MutationCapabilities{}
	spec.AvailableTools = make([]string, 0, len(definitions))
	for _, definition := range definitions {
		spec.AvailableTools = append(spec.AvailableTools, definition.Name)
		switch definition.Kind {
		case tool.KindTask:
			spec.Capabilities.Tasks = true
		case tool.KindAgent:
			if definition.Name != tool.NameWait && definition.Name != tool.NameCancel && agentToolCanSpawn(definition) {
				spec.Capabilities.Agents = true
			}
		case tool.KindMCP:
			spec.Capabilities.MCP = true
		case tool.KindQuestion:
			spec.Capabilities.Questions = true
		}
		if tool.EffectiveMutability(definition) == tool.MutabilityMutating {
			switch definition.Safety.MutationDomain {
			case tool.MutationDomainWorkspace:
				spec.Mutations.Source = true
			case tool.MutationDomainWorkspacePolicy:
				spec.Mutations.Context = true
			case tool.MutationDomainTaskState:
				spec.Mutations.Task = true
			case tool.MutationDomainAgentState:
				spec.Mutations.Agent = true
			default:
				if definition.Kind == tool.KindMCP {
					spec.Mutations.External = true
				}
			}
		}
	}
	spec.ExtraInstructions = append(append([]string(nil), l.promptSpec.ExtraInstructions...), extras...)
	return spec
}

func agentToolCanSpawn(definition tool.Definition) bool {
	if definition.Name != tool.NameSubagent {
		return true
	}
	properties, ok := definition.InputSchema["properties"].(map[string]any)
	if !ok {
		return true
	}
	action, ok := properties["action"].(map[string]any)
	if !ok {
		return true
	}
	enum, constrained := action["enum"]
	if !constrained {
		return true
	}
	switch values := enum.(type) {
	case []string:
		for _, value := range values {
			if value == tool.ActionSpawn {
				return true
			}
		}
	case []any:
		for _, value := range values {
			if value == tool.ActionSpawn {
				return true
			}
		}
	}
	return false
}

func messagesContainImages(messages []domain.Message) bool {
	for _, message := range messages {
		for _, part := range message.Parts {
			if part.Type == domain.ContentPartImage {
				return true
			}
		}
	}
	return false
}
