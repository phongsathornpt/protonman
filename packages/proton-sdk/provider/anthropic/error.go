package anthropic

import (
	"encoding/json"
	"strings"

	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

func anthropicHTTPError(status int, body []byte) *domain.ProviderError {
	var payload struct {
		RequestID string `json:"request_id"`
		Error     struct {
			Type    string `json:"type"`
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	message := strings.TrimSpace(string(body))
	code := ""
	requestID := ""
	if json.Unmarshal(body, &payload) == nil {
		code = strings.TrimSpace(payload.Error.Type)
		if code == "" {
			code = strings.TrimSpace(payload.Error.Code)
		}
		if strings.TrimSpace(payload.Error.Message) != "" {
			message = payload.Error.Message
		}
		requestID = strings.TrimSpace(payload.RequestID)
	}
	err := domain.NewProviderError("anthropic", status, code, message)
	if requestID != "" {
		err.RequestID = requestID
	}
	return err
}
