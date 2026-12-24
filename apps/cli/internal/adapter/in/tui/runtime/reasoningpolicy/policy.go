package reasoningpolicy

import (
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelcatalog"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelprofile"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

func Choices(profile modelprofile.Resolved) []domain.ReasoningEffort {
	choices := []domain.ReasoningEffort{domain.ReasoningDefault}
	for _, level := range profile.Reasoning.Levels {
		if level != domain.ReasoningDefault {
			choices = append(choices, level)
		}
	}
	return choices
}

func EffortLabel(effort domain.ReasoningEffort) string {
	if effort == domain.ReasoningDefault {
		return "auto"
	}
	return string(effort)
}

func Summary(providerName string, md modelcatalog.RemoteModel, includeDefault bool) string {
	return SummaryForProfile(modelcatalog.ResolveModelProfile(providerName, md.ID, &md), includeDefault)
}

// SummaryForProfile formats reasoning metadata from an already-resolved
// profile so callers that also need other profile-derived text do not
// resolve the same model twice.
func SummaryForProfile(profile modelprofile.Resolved, includeDefault bool) string {
	supported, known := profile.Reasoning.Support.Bool()
	if !known || !supported {
		return ""
	}
	if len(profile.Reasoning.Levels) == 0 {
		return "reasoning"
	}
	levels := make([]string, 0, len(profile.Reasoning.Levels))
	for _, level := range profile.Reasoning.Levels {
		levels = append(levels, string(level))
	}
	summary := "reasoning " + strings.Join(levels, "/")
	if includeDefault && profile.Reasoning.Default != domain.ReasoningDefault {
		summary += " (default " + string(profile.Reasoning.Default) + ")"
	}
	return summary
}
