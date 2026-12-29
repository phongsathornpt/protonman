package history

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/toolview"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
)

// ExecPresentation holds pre-classified command metadata for rendering ExecCell.
type ExecPresentation struct {
	Title          string
	Summary        string
	SuccessSummary string
	Details        []string
	SuppressRaw    bool
}

// ExecCell gives shell execution a compact, command-oriented presentation.
type ExecCell struct {
	CallID          string
	Name            string
	Command         string
	Body            string
	Stdout          string
	Stderr          string
	Presentation    *ExecPresentation
	Running         bool
	ExitCode        *int
	Truncated       bool
	StdoutTruncated bool
	StderrTruncated bool
	Denied          bool
	FailureCode     tool.ErrorCode
	Spinner         string
	StartedAt       time.Time
	Duration        time.Duration
	Icons           tuistyle.IconSet
	Expanded        *bool // Explicit fold override, or nil for smart fold default
	Highlighted     bool  // Highlighted in transcript navigation mode
}

func (ExecCell) Kind() HistoryCellKind { return HistoryCellTool }

func (c *ExecCell) IsExpanded() bool {
	if c == nil {
		return false
	}
	if c.Expanded != nil {
		return *c.Expanded
	}
	return false
}

func (c *ExecCell) SetExpanded(expanded bool) {
	if c != nil {
		c.Expanded = &expanded
	}
}

func (c *ExecCell) ToggleExpanded() {
	if c != nil {
		expanded := !c.IsExpanded()
		c.Expanded = &expanded
	}
}

func (c *ExecCell) CanExpand() bool {
	if c == nil {
		return false
	}
	count := 0
	if c.Stdout != "" {
		count += countTextLines(c.Stdout)
	}
	if c.Stderr != "" {
		count += countTextLines(c.Stderr)
	}
	if count == 0 && c.Body != "" {
		count += countTextLines(c.Body)
	}
	return count > 3
}

func countTextLines(text string) int {
	if text == "" {
		return 0
	}
	return strings.Count(strings.TrimRight(text, "\n"), "\n") + 1
}
func (c ExecCell) RenderWidth(width int) []string {
	icons := tuistyle.OrUnicodeIcons(c.Icons)
	command := strings.TrimSpace(c.Command)
	if command == "" {
		command = c.Name
	}
	presentation := c.presentation(command)
	failed := c.FailureCode != "" || (c.ExitCode != nil && *c.ExitCode != 0)
	if !failed && !c.Denied && presentation.Summary == "" && presentation.SuccessSummary != "" {
		presentation.Summary = presentation.SuccessSummary
	}

	width = max(1, width)
	var out []string
	if c.Running {
		indicator := " …"
		if c.Spinner != "" {
			indicator = " " + c.Spinner
		}
		header := tuistyle.ToolStyle.Render(icons.Exec) + tuistyle.CommandStyle.Render(sanitizeBubbleText(presentation.Title+indicator))
		out = append(out, wrapStyledLines(header, width)...)
	} else {
		title := sanitizeBubbleText(presentation.Title)
		if title == "" {
			title = "$ " + sanitizeBubbleText(command)
		}
		var glyph string
		switch {
		case c.Denied:
			glyph = tuistyle.WarningStyle.Render(icons.ToolDenied)
		case failed:
			glyph = tuistyle.ErrorStyle.Render(icons.ToolError)
		default:
			glyph = tuistyle.SuccessStyle.Render(icons.ToolSuccess)
		}
		header := glyph + tuistyle.CommandStyle.Render(title)
		if c.Highlighted {
			header = tuistyle.NavHighlightStyle.Render("» ") + header
		}
		summary := presentation.Summary
		if c.Denied {
			summary = "denied"
		} else if failed && summary == "" {
			switch {
			case c.ExitCode != nil:
				summary = fmt.Sprintf("exit %d", *c.ExitCode)
			case c.FailureCode != "":
				summary = toolview.FailureLabel(c.Name, tool.KindBash, c.FailureCode)
			default:
				summary = "failed"
			}
		}

		if !failed && !c.Denied {
			meta := strings.TrimSpace(summary)
			if duration := formatDuration(c.Duration); duration != "" {
				if meta != "" {
					meta += tuistyle.GlyphSep + duration
				} else {
					meta = duration
				}
			}
			if meta != "" {
				header += tuistyle.ToolSummaryStyle.Render(tuistyle.GlyphSep + meta)
			}
			out = append(out, wrapStyledLines(header, width)...)
		} else {
			out = append(out, wrapStyledLines(header, width)...)
			if summary != "" {
				out = append(out, renderExecMetaLine(summary, c.Duration, width))
			}
		}
	}

	if !c.Running {
		contentWidth := max(1, width-4)
		lines := c.renderOutputLines(presentation)
		isDiff := isDiffOutput(c.Command, lines)
		for _, line := range lines {
			style := tuistyle.BodyStyle
			if strings.TrimSpace(line) == "stderr:" {
				style = tuistyle.WarningStyle
			}
			clean := line
			plain := textview.Sanitize(clean)
			isFoldIndicator := strings.HasPrefix(plain, "… ") || strings.HasPrefix(plain, "… (")
			if isFoldIndicator {
				for _, wrapped := range wrapStyledLines(clean, max(1, width-2)) {
					out = append(out, "  "+wrapped)
				}
				continue
			}
			clean = textview.TruncateEllipsis(clean, contentWidth)
			if isDiff {
				if styled, isDiffLine := toolview.StyleDiffLine(clean); isDiffLine {
					for _, wrapped := range wrapStyledLines(styled, max(1, width-2)) {
						out = append(out, "  "+wrapped)
					}
					continue
				}
			}
			for _, wrapped := range safeWrappedLines(clean, max(1, width-2)) {
				out = append(out, style.Render("  "+wrapped))
			}
		}
	}
	return out
}

func isDiffOutput(command string, lines []string) bool {
	if isDiffCommand(command) {
		return true
	}
	for _, l := range lines {
		trimmed := strings.TrimSpace(l)
		if strings.HasPrefix(trimmed, "diff --git ") || strings.HasPrefix(trimmed, "@@") {
			return true
		}
	}
	return false
}

func isDiffCommand(command string) bool {
	segments := strings.FieldsFunc(command, func(r rune) bool {
		return r == '|' || r == ';' || r == '&'
	})
	for _, seg := range segments {
		fields := strings.Fields(strings.ToLower(seg))
		if len(fields) == 0 {
			continue
		}
		cmd := filepath.Base(fields[0])
		if cmd == "diff" || cmd == "colordiff" || cmd == "patch" {
			return true
		}
		if cmd == "git" && len(fields) > 1 {
			sub := ""
			subIdx := -1
			skipNext := false
			for i := 1; i < len(fields); i++ {
				if skipNext {
					skipNext = false
					continue
				}
				arg := fields[i]
				if arg == "-c" || arg == "--git-dir" || arg == "--work-tree" {
					skipNext = true
					continue
				}
				if strings.HasPrefix(arg, "-") {
					continue
				}
				sub = arg
				subIdx = i
				break
			}
			if sub == "diff" || sub == "show" {
				return true
			}
			if sub == "log" && subIdx >= 0 {
				for _, arg := range fields[subIdx+1:] {
					if arg == "-p" || arg == "--patch" || arg == "-u" {
						return true
					}
				}
			}
		}
		if (cmd == "svn" || cmd == "hg") && len(fields) > 1 && fields[1] == "diff" {
			return true
		}
	}
	return false
}

func renderExecMetaLine(summary string, duration time.Duration, width int) string {
	text := sanitizeBubbleText(strings.TrimSpace(summary))
	durationText := ""
	if duration > 0 {
		durationText = formatDuration(duration)
	}
	if durationText == "" {
		maxTextWidth := max(1, width-2)
		if textview.Width(text) > maxTextWidth {
			text = textview.TruncateEllipsis(text, maxTextWidth)
		}
		return tuistyle.ToolSummaryStyle.Render("  " + text)
	}
	maxSummaryWidth := max(1, width-2-textview.Width(durationText)-2)
	if textview.Width(text) > maxSummaryWidth {
		text = textview.TruncateEllipsis(text, maxSummaryWidth)
	}
	left := "  " + text
	gap := width - textview.Width(left) - textview.Width(durationText)
	if gap < 2 {
		gap = 2
	}
	return tuistyle.ToolSummaryStyle.Render(left) + strings.Repeat(" ", gap) + tuistyle.ToolSummaryStyle.Render(durationText)
}

func (c ExecCell) presentation(command string) ExecPresentation {
	if c.Presentation != nil {
		return *c.Presentation
	}
	trimmed := strings.TrimSpace(command)
	if trimmed == "" {
		trimmed = "shell command"
	}
	return ExecPresentation{Title: "$ " + trimmed}
}

func (c ExecCell) RawLines() []string {
	command := strings.TrimSpace(c.Command)
	if command == "" {
		command = c.Name
	}
	out := []string{"$ " + sanitizeBubbleText(command)}
	out = append(out, c.outputLines(true)...)
	return out
}
func (c ExecCell) renderOutputLines(presentation ExecPresentation) []string {
	failed := c.Denied || c.FailureCode != "" || (c.ExitCode != nil && *c.ExitCode != 0)
	if !failed && presentation.SuppressRaw {
		return append([]string(nil), presentation.Details...)
	}
	limit := 3
	if c.IsExpanded() {
		limit = 10000
	}
	structured := c.Stdout != "" || c.Stderr != "" || c.StdoutTruncated || c.StderrTruncated
	if !structured {
		return toolview.FormatOutputFold(resultBodyLines(c.Body, nil, c.Truncated, false, ""), limit)
	}
	out := make([]string, 0, 8)
	stdoutLines := rawTextLines(strings.TrimRight(c.Stdout, "\n"))
	if c.StdoutTruncated {
		stdoutLines = append(stdoutLines, "stdout truncated")
	}
	out = append(out, toolview.FormatOutputFold(stdoutLines, limit)...)
	if c.Stderr != "" || c.StderrTruncated {
		out = append(out, "stderr:")
		stderrLines := rawTextLines(strings.TrimRight(c.Stderr, "\n"))
		if c.StderrTruncated {
			stderrLines = append(stderrLines, "stderr truncated")
		}
		out = append(out, toolview.FormatOutputFold(stderrLines, limit)...)
	}
	if c.Truncated && !c.StdoutTruncated && !c.StderrTruncated {
		out = append(out, "output truncated")
	}
	return out
}

func (c ExecCell) outputLines(includeStatus bool) []string {
	structured := c.Stdout != "" || c.Stderr != "" || c.StdoutTruncated || c.StderrTruncated
	if !structured {
		exitCode := c.ExitCode
		denied := c.Denied
		failureCode := c.FailureCode
		if !includeStatus {
			exitCode, denied, failureCode = nil, false, ""
		}
		return resultBodyLines(c.Body, exitCode, c.Truncated, denied, failureCode)
	}
	lines := make([]string, 0, strings.Count(c.Stdout, "\n")+strings.Count(c.Stderr, "\n")+6)
	if stdout := strings.TrimRight(c.Stdout, "\n"); stdout != "" {
		lines = append(lines, rawTextLines(stdout)...)
	}
	if c.StdoutTruncated {
		lines = append(lines, "stdout truncated")
	}
	if stderr := strings.TrimRight(c.Stderr, "\n"); stderr != "" {
		lines = append(lines, "stderr:")
		for _, line := range rawTextLines(stderr) {
			lines = append(lines, "  "+line)
		}
	}
	if c.StderrTruncated {
		lines = append(lines, "stderr truncated")
	}
	if c.Truncated && !c.StdoutTruncated && !c.StderrTruncated {
		lines = append(lines, "output truncated")
	}
	if includeStatus {
		if c.ExitCode != nil {
			lines = append(lines, fmt.Sprintf("exit %d", *c.ExitCode))
		}
		if c.Denied {
			lines = append(lines, "denied")
		}
		if c.FailureCode != "" && !(c.ExitCode != nil && c.FailureCode == tool.ErrorCodeCommandFailed) {
			// Raw diagnostics keep the structured code; rendered headers
			// humanize it through toolview.FailureLabel.
			lines = append(lines, "failure: "+string(c.FailureCode))
		}
	}
	return lines
}

func (c ExecCell) LineCount() int           { return len(c.RawLines()) }
func (c ExecCell) historyToolID() string    { return c.CallID }
func (c ExecCell) historyToolName() string  { return c.Name }
func (c ExecCell) historyToolRunning() bool { return c.Running }

var _ CollapsibleCell = (*ExecCell)(nil)
