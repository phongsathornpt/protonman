package agent

import (
	"errors"
	"strings"

	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/shared/failure"
)

// classifiedFailure describes a normalized application failure without exposing provider-specific enums.
type classifiedFailure struct {
	Code    failure.Code
	Message string
}

// classifyProviderFailure maps proton-sdk provider errors into the application failure catalog.
func classifyProviderFailure(err error) (classifiedFailure, bool) {
	var providerErr *domain.ProviderError
	if !errors.As(err, &providerErr) {
		return classifiedFailure{}, false
	}
	code := failure.CodeModelError
	switch providerErr.Kind {
	case domain.ErrorAuthentication:
		code = failure.CodeModelAuthentication
	case domain.ErrorPermission:
		code = failure.CodeModelPermission
	case domain.ErrorRateLimit:
		code = failure.CodeModelRateLimited
	case domain.ErrorQuota:
		code = failure.CodeModelQuotaExceeded
	case domain.ErrorModelNotFound:
		code = failure.CodeModelUnavailable
	case domain.ErrorContextLength:
		code = failure.CodeModelContextLimit
	case domain.ErrorOverloaded:
		code = failure.CodeModelOverloaded
	case domain.ErrorTransport:
		code = failure.CodeNetworkUnavailable
	case domain.ErrorProtocol:
		code = failure.CodeModelProtocol
	case domain.ErrorInvalidRequest:
		code = failure.CodeModelInvalidRequest
	}
	return classifiedFailure{Code: code, Message: strings.TrimSpace(providerErr.Message)}, true
}

// providerFailureSummary returns the stable short human-facing description for a known code.
func providerFailureSummary(code failure.Code) string {
	switch code {
	case failure.CodeModelAuthentication:
		return "authentication failed"
	case failure.CodeModelPermission:
		return "permission denied"
	case failure.CodeModelRateLimited:
		return "rate limited"
	case failure.CodeModelQuotaExceeded:
		return "quota exceeded"
	case failure.CodeModelUnavailable:
		return "model unavailable"
	case failure.CodeModelContextLimit:
		return "context limit exceeded"
	case failure.CodeModelOverloaded:
		return "provider overloaded"
	case failure.CodeNetworkUnavailable:
		return "network error"
	case failure.CodeModelProtocol:
		return "provider protocol error"
	case failure.CodeModelInvalidRequest:
		return "invalid model request"
	case failure.CodeModelError:
		return "model error"
	default:
		return string(code)
	}
}
