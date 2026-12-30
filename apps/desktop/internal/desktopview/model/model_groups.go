package model

import (
	"slices"
	"strings"
)

// ModelProviderGroup groups model IDs under a normalized provider/vendor label.
type ModelProviderGroup struct {
	Provider string
	Models   []string
}

var providerSlugLabels = map[string]string{
	"openai":     "OpenAI",
	"anthropic":  "Anthropic",
	"google":     "Google",
	"vertex":     "Google",
	"deepseek":   "DeepSeek",
	"meta":       "Meta",
	"meta-llama": "Meta",
	"x-ai":       "xAI",
	"xai":        "xAI",
	"qwen":       "Qwen",
	"alibaba":    "Qwen",
	"mistral":    "Mistral",
	"mistralai":  "Mistral",
	"zhipu":      "Zhipu / GLM",
	"z-ai":       "Zhipu / GLM",
	"bigmodel":   "Zhipu / GLM",
	"glm":        "Zhipu / GLM",
	"minimax":    "MiniMax",
	"moonshot":   "Moonshot / Kimi",
	"moonshotai": "Moonshot / Kimi",
	"kimi":       "Moonshot / Kimi",
	"cohere":     "Cohere",
	"nvidia":     "Nvidia",
	"amazon":     "Amazon",
	"microsoft":  "Microsoft",
	"perplexity": "Perplexity",
	"stepfun":    "StepFun",
	"bytedance":  "ByteDance",
	"doubao":     "ByteDance",
	"opencode":   "OpenCode",
	"xiaomi":     "Xiaomi",
	"inception":  "Inception",
	"tencent":    "Tencent",
	"arcee":      "Arcee",
}

// ModelProviderLabel infers a display provider/vendor name from a model ID.
func ModelProviderLabel(modelID string) string {
	raw := strings.TrimSpace(modelID)
	if raw == "" {
		return "Other"
	}
	if prefix, _, ok := strings.Cut(raw, "/"); ok {
		slug := strings.ToLower(strings.TrimSpace(prefix))
		if label, found := providerSlugLabels[slug]; found {
			return label
		}
		if slug != "" {
			return strings.ToUpper(slug[:1]) + slug[1:]
		}
	}
	low := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(low, "gpt"),
		strings.HasPrefix(low, "codex"),
		strings.HasPrefix(low, "chatgpt"),
		hasReasoningPrefix(low, "o1"),
		hasReasoningPrefix(low, "o3"),
		hasReasoningPrefix(low, "o4"):
		return "OpenAI"
	case strings.HasPrefix(low, "claude"),
		strings.HasPrefix(low, "sonnet"),
		strings.HasPrefix(low, "opus"),
		strings.HasPrefix(low, "haiku"):
		return "Anthropic"
	case strings.HasPrefix(low, "gemini"),
		strings.HasPrefix(low, "gemma"),
		strings.HasPrefix(low, "palm"),
		strings.HasPrefix(low, "imagen"):
		return "Google"
	case strings.HasPrefix(low, "deepseek"):
		return "DeepSeek"
	case strings.HasPrefix(low, "qwen"), strings.HasPrefix(low, "qwq"):
		return "Qwen"
	case strings.HasPrefix(low, "llama"):
		return "Meta"
	case strings.HasPrefix(low, "mistral"),
		strings.HasPrefix(low, "mixtral"),
		strings.HasPrefix(low, "codestral"),
		strings.HasPrefix(low, "devstral"),
		strings.HasPrefix(low, "pixtral"),
		strings.HasPrefix(low, "magistral"):
		return "Mistral"
	case strings.HasPrefix(low, "grok"):
		return "xAI"
	case strings.HasPrefix(low, "glm"), strings.HasPrefix(low, "chatglm"):
		return "Zhipu / GLM"
	case strings.HasPrefix(low, "kimi"), strings.HasPrefix(low, "moonshot"):
		return "Moonshot / Kimi"
	case strings.HasPrefix(low, "minimax"), strings.HasPrefix(low, "abab"):
		return "MiniMax"
	case strings.HasPrefix(low, "nemotron"):
		return "Nvidia"
	case strings.HasPrefix(low, "nova"):
		return "Amazon"
	case strings.HasPrefix(low, "phi-"), strings.HasPrefix(low, "phi3"), strings.HasPrefix(low, "phi4"):
		return "Microsoft"
	case strings.HasPrefix(low, "command"):
		return "Cohere"
	case strings.HasPrefix(low, "sonar"):
		return "Perplexity"
	case strings.HasPrefix(low, "mimo"):
		return "Xiaomi"
	case strings.HasPrefix(low, "step-"):
		return "StepFun"
	case strings.HasPrefix(low, "trinity"):
		return "Arcee"
	default:
		return "Other"
	}
}

func hasReasoningPrefix(low, prefix string) bool {
	if low == prefix {
		return true
	}
	if !strings.HasPrefix(low, prefix) || len(low) <= len(prefix) {
		return false
	}
	next := low[len(prefix)]
	return next == '-' || next == '_' || next == '.' || next == '['
}

// GroupModelsByProvider buckets model IDs by inferred provider name, sorting
// providers alphabetically with "Other" last while preserving intra-group order.
func GroupModelsByProvider(models []string) []ModelProviderGroup {
	if len(models) == 0 {
		return nil
	}
	buckets := make(map[string][]string)
	order := make([]string, 0, 6)
	seen := make(map[string]struct{}, len(models))
	for _, raw := range models {
		m := strings.TrimSpace(raw)
		if m == "" {
			continue
		}
		if _, dup := seen[m]; dup {
			continue
		}
		seen[m] = struct{}{}
		provider := ModelProviderLabel(m)
		if _, exists := buckets[provider]; !exists {
			order = append(order, provider)
		}
		buckets[provider] = append(buckets[provider], m)
	}
	slices.SortFunc(order, func(a, b string) int {
		if a == b {
			return 0
		}
		if a == "Other" {
			return 1
		}
		if b == "Other" {
			return -1
		}
		return strings.Compare(strings.ToLower(a), strings.ToLower(b))
	})
	groups := make([]ModelProviderGroup, 0, len(order))
	for _, provider := range order {
		groups = append(groups, ModelProviderGroup{
			Provider: provider,
			Models:   buckets[provider],
		})
	}
	return groups
}
