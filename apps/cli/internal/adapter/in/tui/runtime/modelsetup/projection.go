package modelsetup

import (
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/modelpicker"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/runtime/reasoningpolicy"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/modelcatalog"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

type Projection struct {
	Model        modelcatalog.RemoteModel
	ProviderName string
	Current      bool
}

// Presentation holds every rendered/filtered string and reasoning choice for
// one model, computed once when the picker items are built. List filtering
// and rendering then never re-resolve model profiles per keystroke.
type Presentation struct {
	Title            string
	FilterValue      string
	Description      string
	Metadata         []string
	ReasoningChoices []domain.ReasoningEffort
}

// Present builds the immutable presentation for one discovered model with a
// single profile resolution.
func Present(providerName, activeProvider, activeModel string, md modelcatalog.RemoteModel) Presentation {
	resolved := modelcatalog.ResolveRemoteMetadata(providerName, md)
	reasoning := reasoningpolicy.SummaryForProfile(resolved.Profile, true)
	title := modelpicker.DisplayName(md)
	current := strings.EqualFold(providerName, activeProvider) && strings.EqualFold(md.ID, activeModel)

	filterParts := make([]string, 0, 9)
	if id := strings.TrimSpace(md.ID); id != "" {
		filterParts = append(filterParts, id)
	}
	if name := strings.TrimSpace(md.Name); name != "" && !strings.EqualFold(name, md.ID) {
		filterParts = append(filterParts, name)
	}
	if display := strings.TrimSpace(title); display != "" && !strings.EqualFold(display, md.ID) && !strings.EqualFold(display, md.Name) {
		filterParts = append(filterParts, display)
	}
	if prov := strings.TrimSpace(providerName); prov != "" {
		filterParts = append(filterParts, prov)
	}
	if vendor := strings.TrimSpace(md.Provider); vendor != "" && !strings.EqualFold(vendor, providerName) {
		filterParts = append(filterParts, vendor)
	}
	if modelcatalog.IsFreeModel(md.ID) {
		filterParts = append(filterParts, "free")
	}
	if len(md.Features) > 0 {
		filterParts = append(filterParts, strings.Join(md.Features, " "))
	}
	limits := modelpicker.FormatTokenLimits(resolved.Profile.ContextWindow, resolved.Profile.MaxInputTokens, resolved.Profile.MaxOutputTokens)
	if limits != "" {
		filterParts = append(filterParts, limits)
	}
	if reasoning != "" {
		filterParts = append(filterParts, "reasoning thinking "+reasoning)
	}

	descParts := make([]string, 0, 4)
	if name := strings.TrimSpace(md.Name); name != "" && !strings.EqualFold(name, md.ID) {
		descParts = append(descParts, md.ID)
	}
	if limits != "" {
		descParts = append(descParts, limits)
	}
	if len(resolved.Features) > 0 {
		descParts = append(descParts, strings.Join(resolved.Features, ", "))
	}
	if reasoning != "" {
		descParts = append(descParts, reasoning)
	}

	metadata := make([]string, 0, 2)
	if modelcatalog.IsFreeModel(md.ID) {
		metadata = append(metadata, "FREE")
	}
	if current {
		metadata = append(metadata, "(current)")
	}
	return Presentation{
		Title:            title,
		FilterValue:      strings.Join(filterParts, " "),
		Description:      strings.Join(descParts, " · "),
		Metadata:         metadata,
		ReasoningChoices: reasoningpolicy.Choices(resolved.Profile),
	}
}

func Project(models []modelcatalog.RemoteModel, providerName, activeProvider, activeModel string) []Projection {
	currentProvider := strings.EqualFold(providerName, activeProvider)
	out := make([]Projection, 0, len(models))
	for _, md := range models {
		out = append(out, Projection{Model: md, ProviderName: providerName, Current: currentProvider && strings.EqualFold(md.ID, activeModel)})
	}
	return out
}

func FilterValue(item Projection) string {
	parts := make([]string, 0, 9)
	if id := strings.TrimSpace(item.Model.ID); id != "" {
		parts = append(parts, id)
	}
	if name := strings.TrimSpace(item.Model.Name); name != "" && !strings.EqualFold(name, item.Model.ID) {
		parts = append(parts, name)
	}
	if display := strings.TrimSpace(modelpicker.DisplayName(item.Model)); display != "" && !strings.EqualFold(display, item.Model.ID) && !strings.EqualFold(display, item.Model.Name) {
		parts = append(parts, display)
	}
	if prov := strings.TrimSpace(item.ProviderName); prov != "" {
		parts = append(parts, prov)
	}
	if vendor := strings.TrimSpace(item.Model.Provider); vendor != "" && !strings.EqualFold(vendor, item.ProviderName) {
		parts = append(parts, vendor)
	}
	if modelcatalog.IsFreeModel(item.Model.ID) {
		parts = append(parts, "free")
	}
	if len(item.Model.Features) > 0 {
		parts = append(parts, strings.Join(item.Model.Features, " "))
	}
	resolved := modelcatalog.ResolveRemoteMetadata(item.ProviderName, item.Model)
	if limits := modelpicker.FormatTokenLimits(resolved.Profile.ContextWindow, resolved.Profile.MaxInputTokens, resolved.Profile.MaxOutputTokens); limits != "" {
		parts = append(parts, limits)
	}
	if reasoning := reasoningpolicy.Summary(item.ProviderName, item.Model, true); reasoning != "" {
		parts = append(parts, "reasoning thinking "+reasoning)
	}
	return strings.Join(parts, " ")
}
func Title(item Projection) string {
	return modelpicker.DisplayName(item.Model)
}

func Metadata(item Projection) []string {
	metadata := make([]string, 0, 2)
	if modelcatalog.IsFreeModel(item.Model.ID) {
		metadata = append(metadata, "FREE")
	}
	if item.Current {
		metadata = append(metadata, "(current)")
	}
	return metadata
}

func Description(item Projection) string {
	parts := make([]string, 0, 4)
	if name := strings.TrimSpace(item.Model.Name); name != "" && !strings.EqualFold(name, item.Model.ID) {
		parts = append(parts, item.Model.ID)
	}
	resolved := modelcatalog.ResolveRemoteMetadata(item.ProviderName, item.Model)
	if limits := modelpicker.FormatTokenLimits(resolved.Profile.ContextWindow, resolved.Profile.MaxInputTokens, resolved.Profile.MaxOutputTokens); limits != "" {
		parts = append(parts, limits)
	}
	if len(resolved.Features) > 0 {
		parts = append(parts, strings.Join(resolved.Features, ", "))
	}
	if reasoning := reasoningpolicy.Summary(item.ProviderName, item.Model, true); reasoning != "" {
		parts = append(parts, reasoning)
	}
	return strings.Join(parts, " · ")
}
