package modelsetup

import (
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/reasoningpolicy"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelcatalog"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

func ReasoningChoices(providerName string, md modelcatalog.RemoteModel) []domain.ReasoningEffort {
	profile := modelcatalog.ResolveModelProfile(providerName, md.ID, &md)
	choices := reasoningpolicy.Choices(profile)
	if len(choices) == 0 {
		return []domain.ReasoningEffort{domain.ReasoningDefault}
	}
	return choices
}

func CompatibleReasoning(providerName string, md modelcatalog.RemoteModel, desired domain.ReasoningEffort) domain.ReasoningEffort {
	for _, effort := range ReasoningChoices(providerName, md) {
		if effort == desired {
			return desired
		}
	}
	return domain.ReasoningDefault
}
