package mentionexpand

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/agentprofile"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/workspace"
	"github.com/phongsathornpt/protonman/packages/shared/pathutil"
)

const (
	maxMentionInlinedLines = 500
	maxMentionInlinedBytes = 50 * 1024 // 50 KB
	maxDirectoryListItems  = 100
)

// ReadResolver validates and resolves a user-mentioned path to an existing readable path.
type ReadResolver func(ctx context.Context, path string) (string, error)

// ExpandedPrompt holds the processed prompt for both presentation and execution.
type ExpandedPrompt struct {
	DisplayText     string
	TurnPrompt      string
	ImagePaths      []string
	MentionedAgents []string
	MentionedFiles  []string
}

// Token represents an extracted @token from user input.
type Token struct {
	Raw         string // e.g. "@main.go"
	Value       string // e.g. "main.go"
	StartOffset int
	EndOffset   int
}

// ExtractMentionTokens scans the text for @token occurrences.
func ExtractMentionTokens(text string) []Token {
	runes := []rune(text)
	var tokens []Token

	idx := 0
	for idx < len(runes) {
		if runes[idx] != '@' {
			idx++
			continue
		}

		// Must be start of string or preceded by whitespace
		if idx > 0 && !unicode.IsSpace(runes[idx-1]) {
			idx++
			continue
		}

		atIdx := idx
		idx++ // skip '@'

		tokenStart := idx
		for idx < len(runes) && !unicode.IsSpace(runes[idx]) && !strings.ContainsRune("\"'`;()[]{}", runes[idx]) {
			idx++
		}

		if idx == tokenStart {
			continue
		}

		rawToken := string(runes[tokenStart:idx])
		trimmedToken := strings.TrimRight(rawToken, ".,!?:;")
		if trimmedToken == "" {
			continue
		}

		trimmedEnd := tokenStart + len([]rune(trimmedToken))
		tokens = append(tokens, Token{
			Raw:         string(runes[atIdx:trimmedEnd]),
			Value:       trimmedToken,
			StartOffset: atIdx,
			EndOffset:   trimmedEnd,
		})
	}

	return tokens
}

func isAgentMention(token string) (agentprofile.Profile, bool) {
	canonical := strings.ToLower(strings.TrimPrefix(token, "agent:"))
	for _, p := range agentprofile.SupportedProfiles() {
		if p == agentprofile.ProfileUniversal {
			continue
		}
		if string(p) == canonical {
			return p, true
		}
	}
	return "", false
}

var xmlAttrEscaper = strings.NewReplacer(
	"&", "&amp;",
	`"`, "&quot;",
	"<", "&lt;",
	">", "&gt;",
)

func escapeClosingTag(text, tag string) string {
	needle := "</" + strings.ToLower(tag) + ">"
	lower := strings.ToLower(text)
	if !strings.Contains(lower, needle) {
		return text
	}
	var b strings.Builder
	b.Grow(len(text) + 8)
	pos := 0
	for {
		idx := strings.Index(lower[pos:], needle)
		if idx < 0 {
			b.WriteString(text[pos:])
			return b.String()
		}
		matchStart := pos + idx
		matchEnd := matchStart + len(needle)
		b.WriteString(text[pos:matchStart])
		b.WriteString("&lt;")
		b.WriteString(text[matchStart+1 : matchEnd-1])
		b.WriteString("&gt;")
		pos = matchEnd
	}
}

// IsImageFile returns true if the path has a supported image extension.
func IsImageFile(path string) bool {
	return pathutil.IsSupportedImage(path)
}

// ExpandMentions processes all @file and @agent mentions in the prompt text.
// File and directory mentions are fail-closed against workspace boundaries and
// protected paths via resolve (or a default workspace.New(workDir, nil) policy).
func ExpandMentions(ctx context.Context, text string, workDir string, resolve ReadResolver) (ExpandedPrompt, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	tokens := ExtractMentionTokens(text)
	if len(tokens) == 0 {
		return ExpandedPrompt{
			DisplayText: text,
			TurnPrompt:  text,
		}, nil
	}

	var defaultWS *workspace.Workspace
	resolvePath := func(input string) (string, error) {
		if resolve != nil {
			return resolve(ctx, input)
		}
		if strings.TrimSpace(workDir) == "" {
			return "", fmt.Errorf("workspace directory unavailable for mention %s", input)
		}
		if defaultWS == nil {
			ws, err := workspace.New(workDir, nil)
			if err != nil {
				return "", fmt.Errorf("create workspace boundary: %w", err)
			}
			defaultWS = ws
		}
		return defaultWS.ResolveExistingRead(ctx, input)
	}

	var mentionedAgents []string
	var mentionedFiles []string
	var imagePaths []string
	var fileContextBlocks []string

	displayText := text
	type replacement struct {
		start int
		end   int
		text  string
	}
	var displayReplacements []replacement

	for _, m := range tokens {
		if profile, ok := isAgentMention(m.Value); ok {
			mentionedAgents = append(mentionedAgents, string(profile))
			continue
		}

		fullPath, err := resolvePath(m.Value)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return ExpandedPrompt{}, fmt.Errorf("file not found: %s", m.Value)
			}
			return ExpandedPrompt{}, fmt.Errorf("cannot access %s: %w", m.Value, err)
		}

		relPath := filepath.Clean(m.Value)
		info, err := os.Stat(fullPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return ExpandedPrompt{}, fmt.Errorf("file not found: %s", m.Value)
			}
			return ExpandedPrompt{}, fmt.Errorf("cannot access %s: %w", m.Value, err)
		}

		mentionedFiles = append(mentionedFiles, relPath)

		if info.IsDir() {
			dirBlock, count, err := readDirectoryListing(fullPath, relPath)
			if err != nil {
				return ExpandedPrompt{}, fmt.Errorf("read directory %s: %w", m.Value, err)
			}
			fileContextBlocks = append(fileContextBlocks, dirBlock)
			displayReplacements = append(displayReplacements, replacement{
				start: m.StartOffset,
				end:   m.EndOffset,
				text:  fmt.Sprintf("@%s (%d items)", relPath, count),
			})
			continue
		}

		if IsImageFile(fullPath) {
			imagePaths = append(imagePaths, fullPath)
			continue
		}

		fileBlock, lineCount, err := readFileContentBounded(fullPath, relPath)
		if err != nil {
			return ExpandedPrompt{}, fmt.Errorf("read file %s: %w", m.Value, err)
		}

		fileContextBlocks = append(fileContextBlocks, fileBlock)
		displayReplacements = append(displayReplacements, replacement{
			start: m.StartOffset,
			end:   m.EndOffset,
			text:  fmt.Sprintf("@%s (%d lines)", relPath, lineCount),
		})
	}

	if len(displayReplacements) > 0 {
		runes := []rune(displayText)
		out := make([]rune, 0, len(runes)+len(displayReplacements)*16)
		cursor := 0
		for _, r := range displayReplacements {
			if r.start < cursor || r.end < r.start || r.end > len(runes) {
				continue
			}
			out = append(out, runes[cursor:r.start]...)
			out = append(out, []rune(r.text)...)
			cursor = r.end
		}
		out = append(out, runes[cursor:]...)
		displayText = string(out)
	}

	var turnPromptParts []string
	if len(mentionedAgents) > 0 {
		if len(mentionedAgents) == 1 {
			turnPromptParts = append(turnPromptParts, fmt.Sprintf("[Requested Subagent: %s]", mentionedAgents[0]))
		} else {
			turnPromptParts = append(turnPromptParts, fmt.Sprintf("[Requested Subagents: %s]", strings.Join(mentionedAgents, ", ")))
		}
	}
	turnPromptParts = append(turnPromptParts, text)
	if len(fileContextBlocks) > 0 {
		turnPromptParts = append(turnPromptParts, strings.Join(fileContextBlocks, "\n\n"))
	}

	return ExpandedPrompt{
		DisplayText:     displayText,
		TurnPrompt:      strings.Join(turnPromptParts, "\n\n"),
		ImagePaths:      imagePaths,
		MentionedAgents: mentionedAgents,
		MentionedFiles:  mentionedFiles,
	}, nil
}

func readFileContentBounded(absPath, relPath string) (string, int, error) {
	file, err := os.Open(absPath)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = file.Close() }()

	var lines []string
	scanner := bufio.NewScanner(file)
	buf := make([]byte, 64*1024)
	scanner.Buffer(buf, 256*1024)

	totalLines := 0
	totalBytes := 0
	truncated := false

	for scanner.Scan() {
		totalLines++
		line := scanner.Text()
		lineBytes := len(line) + 1

		if !truncated {
			if len(lines) >= maxMentionInlinedLines || totalBytes+lineBytes > maxMentionInlinedBytes {
				truncated = true
			} else {
				lines = append(lines, line)
				totalBytes += lineBytes
			}
		}
	}

	if err := scanner.Err(); err != nil && err != io.EOF {
		return "", 0, err
	}

	var contentBuilder strings.Builder
	contentBuilder.WriteString(fmt.Sprintf("<file path=\"%s\">\n", xmlAttrEscaper.Replace(relPath)))
	contentBuilder.WriteString(escapeClosingTag(strings.Join(lines, "\n"), "file"))
	if truncated {
		contentBuilder.WriteString(fmt.Sprintf("\n[... truncated at %d lines; %d total lines. Use the 'read' tool to inspect the rest if needed ...]", len(lines), totalLines))
	}
	contentBuilder.WriteString("\n</file>")

	return contentBuilder.String(), totalLines, nil
}

func readDirectoryListing(absPath, relPath string) (string, int, error) {
	entries, err := os.ReadDir(absPath)
	if err != nil {
		return "", 0, err
	}

	var names []string
	totalVisible := 0
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		totalVisible++
		if len(names) >= maxDirectoryListItems {
			continue
		}
		if entry.IsDir() {
			name += "/"
		}
		names = append(names, escapeClosingTag(name, "directory"))
	}

	var builder strings.Builder
	builder.WriteString(fmt.Sprintf("<directory path=\"%s\">\n", xmlAttrEscaper.Replace(relPath)))
	builder.WriteString(strings.Join(names, "\n"))
	if totalVisible > maxDirectoryListItems {
		builder.WriteString(fmt.Sprintf("\n[... truncated at %d items; %d total items ...]", maxDirectoryListItems, totalVisible))
	}
	builder.WriteString("\n</directory>")

	return builder.String(), len(names), nil
}
