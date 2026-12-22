// Package secretredact scrubs common credentials and tokens from text.
package secretredact

import (
	"regexp"
	"strings"
)

// Marker is substituted for redacted secret material.
const Marker = "[REDACTED_SECRET]"

var (
	authSchemeRedactedPattern = regexp.MustCompile(`(?i)^(bearer|basic)\s+\[REDACTED_SECRET\]$`)
	secretPatterns            = []*regexp.Regexp{
		// PEM private key blocks first so inner headers/base64 are fully redacted.
		regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`),
		// Auth schemes before generic key=value matching so "Authorization: Bearer <tok>"
		// does not turn into "Authorization: [REDACTED_SECRET] <tok>".
		regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+\-/]+=*`),
		// Double- and single-quoted key/value secrets (may contain spaces and escaped quotes).
		regexp.MustCompile(`(?i)((?:^|[^A-Za-z0-9])["']?(?:[A-Za-z0-9_.-]*(?:api[_ -]?key|access[_ -]?token|refresh[_ -]?token|client[_ -]?secret|private[_ -]?key|authorization|password|passwd|secret|token)[A-Za-z0-9_.-]*)["']?\s*[:=]\s*")((?:\\.|[^"\\])*)(")`),
		regexp.MustCompile(`(?i)((?:^|[^A-Za-z0-9])["']?(?:[A-Za-z0-9_.-]*(?:api[_ -]?key|access[_ -]?token|refresh[_ -]?token|client[_ -]?secret|private[_ -]?key|authorization|password|passwd|secret|token)[A-Za-z0-9_.-]*)["']?\s*[:=]\s*')((?:\\.|[^'\\])*)(')`),
		// Unquoted key/value secrets.
		regexp.MustCompile(`(?i)((?:^|[^A-Za-z0-9])(?:[A-Za-z0-9_.-]*(?:api[_ -]?key|access[_ -]?token|refresh[_ -]?token|client[_ -]?secret|private[_ -]?key|authorization|password|passwd|secret|token)[A-Za-z0-9_.-]*)\s*[:=]\s*)([^"'\s,;}]+)`),
		regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{16,}\b`),
		regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{32,}\b`),
		regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,}\b`),
		regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
		regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{20,}\b`),
		regexp.MustCompile(`\b(?:npm|pypi|glpat)-[A-Za-z0-9_-]{16,}\b`),
	}
)

// Redact replaces recognized secret patterns in value with Marker.
func Redact(value string) string {
	for index, pattern := range secretPatterns {
		switch index {
		case 1:
			value = pattern.ReplaceAllString(value, "$1 "+Marker)
		case 2, 3:
			value = replaceQuotedSecret(pattern, value)
		case 4:
			value = replaceUnquotedSecret(pattern, value)
		default:
			value = pattern.ReplaceAllString(value, Marker)
		}
	}
	return value
}

func replaceQuotedSecret(pattern *regexp.Regexp, input string) string {
	matches := pattern.FindAllStringSubmatchIndex(input, -1)
	if len(matches) == 0 {
		return input
	}
	var out strings.Builder
	last := 0
	for _, m := range matches {
		out.WriteString(input[last:m[0]])
		val := input[m[4]:m[5]]
		if authSchemeRedactedPattern.MatchString(val) {
			out.WriteString(input[m[0]:m[1]])
		} else {
			out.WriteString(input[m[2]:m[3]])
			out.WriteString(Marker)
			out.WriteString(input[m[6]:m[7]])
		}
		last = m[1]
	}
	out.WriteString(input[last:])
	return out.String()
}

func replaceUnquotedSecret(pattern *regexp.Regexp, input string) string {
	matches := pattern.FindAllStringSubmatchIndex(input, -1)
	if len(matches) == 0 {
		return input
	}
	var out strings.Builder
	last := 0
	for _, m := range matches {
		out.WriteString(input[last:m[0]])
		val := input[m[4]:m[5]]
		if (strings.EqualFold(val, "bearer") || strings.EqualFold(val, "basic")) &&
			strings.HasPrefix(input[m[5]:], " "+Marker) {
			out.WriteString(input[m[0]:m[1]])
		} else {
			out.WriteString(input[m[2]:m[3]])
			out.WriteString(Marker)
		}
		last = m[1]
	}
	out.WriteString(input[last:])
	return out.String()
}
