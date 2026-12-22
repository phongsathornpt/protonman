package turn

import (
	"fmt"

	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/shared/imageprep"
)

// prepareMessagesImages clones the message list and creates request-local copies of
// messages carrying image parts before preparing them for a model request.
// Conversation history retains the canonical source-quality snapshot.
func prepareMessagesImages(messages []domain.Message, policy imageprep.Policy) ([]domain.Message, error) {
	if len(messages) == 0 {
		return nil, nil
	}
	prepared := make([]domain.Message, len(messages))
	copy(prepared, messages)
	for messageIndex := range prepared {
		sourceParts := messages[messageIndex].Parts
		hasImage := false
		for _, part := range sourceParts {
			if part.Type == domain.ContentPartImage {
				hasImage = true
				break
			}
		}
		if !hasImage {
			// Tool-call arguments are immutable request payloads and can be
			// shared with the canonical conversation history.
			continue
		}
		prepared[messageIndex].Parts = append([]domain.ContentPart(nil), sourceParts...)
		for partIndex := range prepared[messageIndex].Parts {
			part := &prepared[messageIndex].Parts[partIndex]
			if part.Type != domain.ContentPartImage {
				continue
			}
			image, err := imageprep.Prepare(part.MIMEType, part.Data, policy)
			if err != nil {
				return nil, fmt.Errorf("prepare image part in message %d: %w", messageIndex, err)
			}
			part.MIMEType = image.MIMEType
			part.Data = image.Data
		}
	}
	return prepared, nil
}
