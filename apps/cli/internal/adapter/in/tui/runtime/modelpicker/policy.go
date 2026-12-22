package modelpicker

import (
	"fmt"
	"strings"
)

func FormatTokens(tokens int) string {
	if tokens >= 1000000 {
		return fmt.Sprintf("%.1fM", float64(tokens)/1000000.0)
	}
	if tokens >= 1000 {
		return fmt.Sprintf("%dK", tokens/1000)
	}
	return fmt.Sprintf("%d", tokens)
}

func FormatTokenLimits(contextWindow, maxInput, maxOutput int) string {
	parts := make([]string, 0, 3)
	if contextWindow > 0 {
		parts = append(parts, FormatTokens(contextWindow)+" context")
	}
	if maxInput > 0 {
		parts = append(parts, FormatTokens(maxInput)+" input")
	}
	if maxOutput > 0 {
		parts = append(parts, FormatTokens(maxOutput)+" output")
	}
	return strings.Join(parts, " · ")
}
