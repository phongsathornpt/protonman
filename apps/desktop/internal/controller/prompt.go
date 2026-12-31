//go:build desktop_mygo

package controller

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/pathutil"
	"github.com/phongsathornpt/protonman/packages/shared/workspacepath"
)

// Bounds on inlining @-mentioned content into the turn prompt. Mentions stay a
// context hint; the model still has to read the file itself for the rest.
const (
	maxMentionInlinedLines = 500
	maxMentionInlinedBytes = 50 * 1024 // 50 KB
	maxDirectoryListItems  = 100
)

// ExpandedPrompt holds the processed prompt for both presentation and execution.
type ExpandedPrompt struct {
	DisplayText     string
	TurnPrompt      string
	ImagePaths      []string
	Attachments     []desktopstate.AttachmentState
	MentionedAgents []string
	MentionedFiles  []string
}

// mentionToken records where one raw @token sits in the source text so the
// display copy can be rewritten without re-tokenizing.
type mentionToken struct {
	raw         string
	token       string
	startOffset int
	endOffset   int
}

// FormatMentionToken formats a workspace-relative path for composer @-mention
// insertion, quoting paths that contain whitespace, quotes, or backslashes so
// extractMentionTokens round-trips them intact.
func FormatMentionToken(rel string, isDir bool) string {
	suffix := " "
	if isDir {
		rel = strings.TrimRight(rel, "/") + "/"
		suffix = ""
	}
	if !strings.ContainsAny(rel, " \t\n\r\"'`;()[]{}\\") {
		return "@" + rel + suffix
	}
	escaped := strings.ReplaceAll(rel, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `@"` + escaped + `"` + suffix
}

// extractMentionTokens finds each @token (including quoted @"path with spaces")
// in the raw prompt.
func extractMentionTokens(text string) []mentionToken {
	runes := []rune(text)
	var tokens []mentionToken

	idx := 0
	for idx < len(runes) {
		if runes[idx] != '@' {
			idx++
			continue
		}

		if idx > 0 && !unicode.IsSpace(runes[idx-1]) {
			idx++
			continue
		}

		atIdx := idx
		idx++

		if idx < len(runes) && runes[idx] == '"' {
			idx++
			var decoded strings.Builder
			closed := false
			for idx < len(runes) {
				ch := runes[idx]
				if ch == '\\' && idx+1 < len(runes) && (runes[idx+1] == '"' || runes[idx+1] == '\\') {
					decoded.WriteRune(runes[idx+1])
					idx += 2
					continue
				}
				if ch == '"' {
					idx++
					closed = true
					break
				}
				decoded.WriteRune(ch)
				idx++
			}
			val := decoded.String()
			if closed && strings.TrimSpace(val) != "" {
				tokens = append(tokens, mentionToken{
					raw:         string(runes[atIdx:idx]),
					token:       val,
					startOffset: atIdx,
					endOffset:   idx,
				})
				continue
			}
			if !closed {
				break
			}
			continue
		}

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
		tokens = append(tokens, mentionToken{
			raw:         string(runes[atIdx:trimmedEnd]),
			token:       trimmedToken,
			startOffset: atIdx,
			endOffset:   trimmedEnd,
		})
	}

	return tokens
}

// isAgentMention reports whether the token names a delegatable agent profile.
// Universal is the root orchestrator and is never a valid child profile.
func isAgentMention(token string) (string, bool) {
	canonical := strings.ToLower(strings.TrimPrefix(token, "agent:"))
	switch canonical {
	case "strength", "agility", "intelligence":
		return canonical, true
	default:
		return "", false
	}
}

// isImageFile returns true if the path has a supported image extension.
func isImageFile(path string) bool {
	return pathutil.IsSupportedImage(path)
}

// detectImageMIME returns the MIME type corresponding to the image path's extension.
func detectImageMIME(path string) string {
	if mime := pathutil.ImageMIMEForPath(path); mime != "" {
		return mime
	}
	return "image/png"
}

// ExpandPrompt expands @mentions and appends explicitly attached image paths,
// deduplicating images already referenced in the prompt text.
func ExpandPrompt(text string, workDir string, attachmentPaths []string) (ExpandedPrompt, error) {
	expanded, err := expandMentionsOnly(text, workDir)
	if err != nil {
		return ExpandedPrompt{}, err
	}
	expanded, err = appendPromptAttachments(expanded, workDir, attachmentPaths)
	if err != nil {
		return ExpandedPrompt{}, err
	}
	if len(expanded.ImagePaths) > 0 {
		expanded.Attachments = PromptAttachmentsFromPaths(expanded.ImagePaths)
	}
	return expanded, nil
}

// ExpandPromptWithAttachments expands @mentions and appends pre-validated
// attachments while preserving sniffed metadata (MIME, dimensions, size,
// source) and allowing extensionless images when MIME is already known.
func ExpandPromptWithAttachments(text string, workDir string, attachments []desktopstate.AttachmentState) (ExpandedPrompt, error) {
	expanded, err := expandMentionsOnly(text, workDir)
	if err != nil {
		return ExpandedPrompt{}, err
	}
	if len(attachments) == 0 {
		if len(expanded.ImagePaths) > 0 {
			expanded.Attachments = PromptAttachmentsFromPaths(expanded.ImagePaths)
		}
		return expanded, nil
	}
	seen := make(map[string]int, len(expanded.ImagePaths)+len(attachments))
	resultAtts := make([]desktopstate.AttachmentState, 0, len(expanded.ImagePaths)+len(attachments))
	for _, p := range expanded.ImagePaths {
		clean := filepath.Clean(p)
		if _, exists := seen[clean]; exists {
			continue
		}
		seen[clean] = len(resultAtts)
		resultAtts = append(resultAtts, attachmentFromPath(clean, "Composer attachment"))
	}
	var addedNames []string
	for _, att := range attachments {
		raw := strings.TrimSpace(att.Path)
		if raw == "" {
			continue
		}
		fullPath := filepath.Clean(raw)
		if !filepath.IsAbs(fullPath) && workDir != "" {
			fullPath = filepath.Join(workDir, fullPath)
		}
		mime := strings.TrimSpace(att.MIME)
		if mime == "" && !isImageFile(fullPath) {
			return ExpandedPrompt{}, fmt.Errorf("unsupported image: %s", filepath.Base(fullPath))
		}
		info, err := os.Stat(fullPath)
		if err != nil {
			if os.IsNotExist(err) {
				return ExpandedPrompt{}, fmt.Errorf("image not found: %s", filepath.Base(fullPath))
			}
			return ExpandedPrompt{}, fmt.Errorf("cannot access image %s: %w", filepath.Base(fullPath), err)
		}
		if info.IsDir() {
			return ExpandedPrompt{}, fmt.Errorf("image is a directory: %s", filepath.Base(fullPath))
		}
		att.Path = fullPath
		if att.Name == "" {
			att.Name = filepath.Base(fullPath)
		}
		if att.MIME == "" {
			att.MIME = detectImageMIME(fullPath)
		}
		if att.Format == "" {
			att.Format = formatForMIME(att.MIME, filepath.Ext(fullPath))
		}
		if att.ID == "" {
			att.ID = localAttachmentID(fullPath)
		}
		if idx, exists := seen[fullPath]; exists {
			// Enrich mention-discovered entry with sniffed metadata.
			resultAtts[idx] = att
			continue
		}
		seen[fullPath] = len(resultAtts)
		resultAtts = append(resultAtts, att)
		expanded.ImagePaths = append(expanded.ImagePaths, fullPath)
		addedNames = append(addedNames, att.Name)
	}
	expanded.Attachments = resultAtts
	expanded = appendAttachmentMarker(expanded, addedNames)
	return expanded, nil
}

func appendAttachmentMarker(expanded ExpandedPrompt, addedNames []string) ExpandedPrompt {
	if len(addedNames) == 0 {
		return expanded
	}
	marker := "[Attached: " + strings.Join(addedNames, ", ") + "]"
	if strings.TrimSpace(expanded.DisplayText) == "" {
		expanded.DisplayText = marker
	} else {
		expanded.DisplayText = strings.TrimRight(expanded.DisplayText, " \t\r\n") + "\n" + marker
	}
	if strings.TrimSpace(expanded.TurnPrompt) == "" {
		expanded.TurnPrompt = marker
	} else {
		expanded.TurnPrompt = strings.TrimRight(expanded.TurnPrompt, " \t\r\n") + "\n\n" + marker
	}
	return expanded
}

func appendPromptAttachments(expanded ExpandedPrompt, workDir string, attachmentPaths []string) (ExpandedPrompt, error) {
	if len(attachmentPaths) == 0 {
		return expanded, nil
	}
	seen := make(map[string]bool, len(expanded.ImagePaths)+len(attachmentPaths))
	for _, path := range expanded.ImagePaths {
		seen[filepath.Clean(path)] = true
	}
	var addedPaths []string
	var addedNames []string
	for _, raw := range attachmentPaths {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		fullPath := filepath.Clean(raw)
		if !filepath.IsAbs(fullPath) && workDir != "" {
			fullPath = filepath.Join(workDir, fullPath)
		}
		if !isImageFile(fullPath) {
			return ExpandedPrompt{}, fmt.Errorf("unsupported image: %s", filepath.Base(fullPath))
		}
		info, err := os.Stat(fullPath)
		if err != nil {
			if os.IsNotExist(err) {
				return ExpandedPrompt{}, fmt.Errorf("image not found: %s", raw)
			}
			return ExpandedPrompt{}, fmt.Errorf("cannot access image %s: %w", raw, err)
		}
		if info.IsDir() {
			return ExpandedPrompt{}, fmt.Errorf("image is a directory: %s", raw)
		}
		if seen[fullPath] {
			continue
		}
		seen[fullPath] = true
		addedPaths = append(addedPaths, fullPath)
		addedNames = append(addedNames, filepath.Base(fullPath))
	}
	if len(addedPaths) == 0 {
		return expanded, nil
	}
	expanded.ImagePaths = append(expanded.ImagePaths, addedPaths...)
	return appendAttachmentMarker(expanded, addedNames), nil
}

func expandMentionsOnly(text string, workDir string) (ExpandedPrompt, error) {
	tokens := extractMentionTokens(text)
	if len(tokens) == 0 {
		return ExpandedPrompt{
			DisplayText: text,
			TurnPrompt:  text,
		}, nil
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

	resolveMentionPath := func(input string) (string, error) {
		if strings.TrimSpace(workDir) == "" {
			return "", fmt.Errorf("workspace directory unavailable for mention %s", input)
		}
		return workspacepath.ResolveExistingRead(workDir, input)
	}

	var canonWorkDir string
	var wsRoot *os.Root
	ensureWorkspaceRoot := func() (*os.Root, string, error) {
		if wsRoot != nil {
			return wsRoot, canonWorkDir, nil
		}
		root, canon, openErr := workspacepath.OpenCanonicalRoot(workDir)
		if openErr != nil {
			return nil, "", openErr
		}
		canonWorkDir = canon
		wsRoot = root
		return wsRoot, canonWorkDir, nil
	}
	defer func() {
		if wsRoot != nil {
			_ = wsRoot.Close()
		}
	}()

	for _, m := range tokens {
		if agentName, ok := isAgentMention(m.token); ok {
			mentionedAgents = append(mentionedAgents, agentName)
			continue
		}

		fullPath, err := resolveMentionPath(m.token)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return ExpandedPrompt{}, fmt.Errorf("file not found: %s", m.token)
			}
			return ExpandedPrompt{}, fmt.Errorf("cannot access %s: %w", m.token, err)
		}
		root, rootDir, err := ensureWorkspaceRoot()
		if err != nil {
			return ExpandedPrompt{}, fmt.Errorf("cannot access %s: %w", m.token, err)
		}
		rootRel, err := filepath.Rel(rootDir, fullPath)
		if err != nil || rootRel == ".." || strings.HasPrefix(rootRel, ".."+string(filepath.Separator)) {
			return ExpandedPrompt{}, fmt.Errorf("cannot access %s: %w", m.token, workspacepath.ErrOutsideWorkspace)
		}
		relPath := filepath.Clean(m.token)
		if filepath.IsAbs(relPath) {
			if rel, relErr := filepath.Rel(workDir, fullPath); relErr == nil {
				relPath = rel
			}
		}

		info, err := root.Stat(rootRel)
		if err != nil {
			if os.IsNotExist(err) {
				return ExpandedPrompt{}, fmt.Errorf("file not found: %s", m.token)
			}
			return ExpandedPrompt{}, fmt.Errorf("cannot access %s: %w", m.token, err)
		}

		mentionedFiles = append(mentionedFiles, relPath)

		if info.IsDir() {
			dirBlock, count, err := readDirectoryListing(root, rootRel, relPath)
			if err != nil {
				return ExpandedPrompt{}, fmt.Errorf("read directory %s: %w", m.token, err)
			}
			fileContextBlocks = append(fileContextBlocks, dirBlock)
			displayReplacements = append(displayReplacements, replacement{
				start: m.startOffset,
				end:   m.endOffset,
				text:  fmt.Sprintf("@%s (%d items)", relPath, count),
			})
			continue
		}

		if isImageFile(fullPath) {
			imagePaths = append(imagePaths, fullPath)
			continue
		}

		fileBlock, lineCount, err := readFileContentBounded(root, rootRel, relPath)
		if err != nil {
			return ExpandedPrompt{}, fmt.Errorf("read file %s: %w", m.token, err)
		}

		fileContextBlocks = append(fileContextBlocks, fileBlock)
		displayReplacements = append(displayReplacements, replacement{
			start: m.startOffset,
			end:   m.endOffset,
			text:  fmt.Sprintf("@%s (%d lines)", relPath, lineCount),
		})
	}

	runes := []rune(displayText)
	for i := len(displayReplacements) - 1; i >= 0; i-- {
		r := displayReplacements[i]
		if r.start >= 0 && r.end <= len(runes) && r.start <= r.end {
			before := runes[:r.start]
			after := runes[r.end:]
			runes = append(before, append([]rune(r.text), after...)...)
		}
	}
	displayText = string(runes)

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

// readFileContentBounded wraps a mentioned file in a <file> context block, bounded
// by line count and byte budget.
func readFileContentBounded(root *os.Root, rootRel, relPath string) (string, int, error) {
	file, err := root.Open(rootRel)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = file.Close() }()

	reader := bufio.NewReaderSize(file, 64*1024)
	var body strings.Builder
	linesIncluded := 0
	totalLines := 0
	totalBytes := 0
	truncated := false
	lineHasContent := false
	isContinuation := false

	for {
		chunk, readErr := reader.ReadSlice('\n')
		if len(chunk) > 0 {
			isLineEnd := readErr != bufio.ErrBufferFull
			part := chunk
			if isLineEnd {
				part = bytesTrimRightLineEnd(part)
			}
			lineHasContent = true
			if !truncated {
				if linesIncluded == maxMentionInlinedLines {
					truncated = true
				} else {
					needNewline := 0
					if linesIncluded > 0 && !isContinuation {
						needNewline = 1
					}
					remaining := maxMentionInlinedBytes - totalBytes - needNewline
					if remaining <= 0 {
						truncated = true
					} else {
						if needNewline > 0 {
							body.WriteByte('\n')
							totalBytes++
						}
						if len(part) > remaining {
							body.Write(part[:remaining])
							totalBytes += remaining
							truncated = true
						} else {
							body.Write(part)
							totalBytes += len(part)
						}
					}
				}
			}
			if isLineEnd {
				totalLines++
				if !truncated {
					linesIncluded++
				}
				lineHasContent = false
				isContinuation = false
			} else {
				isContinuation = true
			}
		} else if readErr == nil || (readErr == io.EOF && lineHasContent) {
			totalLines++
			lineHasContent = false
			isContinuation = false
		}
		if readErr == bufio.ErrBufferFull {
			continue
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", 0, readErr
		}
	}

	var contentBuilder strings.Builder
	contentBuilder.WriteString(fmt.Sprintf("<file path=\"%s\">\n", relPath))
	contentBuilder.WriteString(body.String())
	if truncated {
		contentBuilder.WriteString(fmt.Sprintf("\n[... truncated at %d lines; %d total lines. Use the 'read' tool to inspect the rest if needed ...]", linesIncluded, totalLines))
	}
	contentBuilder.WriteString("\n</file>")

	return contentBuilder.String(), totalLines, nil
}

func bytesTrimRightLineEnd(b []byte) []byte {
	if len(b) > 0 && b[len(b)-1] == '\n' {
		b = b[:len(b)-1]
	}
	if len(b) > 0 && b[len(b)-1] == '\r' {
		b = b[:len(b)-1]
	}
	return b
}

// readDirectoryListing wraps a mentioned directory in a <directory> context block,
// bounded by entry count.
func readDirectoryListing(root *os.Root, rootRel, relPath string) (string, int, error) {
	dir, err := root.Open(rootRel)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = dir.Close() }()
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return "", 0, err
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if entry.IsDir() {
			name += "/"
		}
		names = append(names, name)
		if len(names) >= maxDirectoryListItems {
			break
		}
	}

	var builder strings.Builder
	builder.WriteString(fmt.Sprintf("<directory path=\"%s\">\n", relPath))
	builder.WriteString(strings.Join(names, "\n"))
	if len(entries) > maxDirectoryListItems {
		builder.WriteString(fmt.Sprintf("\n[... truncated at %d items; %d total items ...]", maxDirectoryListItems, len(entries)))
	}
	builder.WriteString("\n</directory>")

	return builder.String(), len(names), nil
}
