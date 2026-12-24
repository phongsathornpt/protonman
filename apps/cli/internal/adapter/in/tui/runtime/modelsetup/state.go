package modelsetup

import (
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelconfig"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

func ResolveProviderName(provider string) string {
	trimmed := strings.TrimSpace(provider)
	if trimmed == "" {
		return modelconfig.DefaultOpenCodeName
	}
	return trimmed
}

func ReasoningIndex(choices []domain.ReasoningEffort, desired domain.ReasoningEffort) int {
	for i, effort := range choices {
		if effort == desired {
			return i
		}
	}
	return 0
}

func SelectedReasoning(choices []domain.ReasoningEffort, index int) domain.ReasoningEffort {
	if index < 0 || index >= len(choices) {
		return domain.ReasoningDefault
	}
	return choices[index]
}

func MoveReasoning(choices []domain.ReasoningEffort, index, delta int) (int, domain.ReasoningEffort) {
	if len(choices) == 0 {
		return 0, domain.ReasoningDefault
	}
	index = (index + delta + len(choices)) % len(choices)
	return index, choices[index]
}
