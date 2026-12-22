package memory

import (
	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/port"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/usecase"
)

var _ port.MetadataModel = (*memoryLanguageModel)(nil)

func (m *memoryLanguageModel) Metadata() domain.ModelMetadata {
	return usecase.ModelMetadataOf(m.base)
}
