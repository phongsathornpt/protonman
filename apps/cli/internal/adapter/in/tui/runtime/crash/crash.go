package crash

import (
	"context"
	"encoding/base64"
	"fmt"
	"image/color"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
	"github.com/phongsathornpt/protonman/packages/shared/buildinfo"
	"github.com/phongsathornpt/protonman/packages/shared/secretredact"
)

const (
	maxOSC52PayloadBytes = 64 * 1024
	clipboardToolTimeout = 2 * time.Second
)

// CopyState reports how the most recent copy request was delivered so the
// crash screen never claims clipboard success it cannot support.
type CopyState uint8

const (
	// CopyStatePending is the state before any copy was requested.
	CopyStatePending CopyState = iota
	// CopyStateConfirmed means a local clipboard tool accepted the report.
	CopyStateConfirmed
	// CopyStateTerminal means only a terminal escape sequence was written;
	// clipboard support depends on the terminal.
	CopyStateTerminal
	// CopyStateFailed means no delivery mechanism succeeded.
	CopyStateFailed
)

// CrashModel is a fullscreen terminal view shown when Protonman encounters a fatal panic or crash.
// Inspired by OpenCode's error-component.tsx.
type CrashModel struct {
	errMessage   string
	stackTrace   string
	report       string
	copyState    CopyState
	width        int
	height       int
	scrollOffset int
	restart      bool
}

// NewCrashModel creates a crash presentation model with secrets redacted.
func NewCrashModel(panicVal any, stack []byte) *CrashModel {
	msg := secretredact.Redact(fmt.Sprintf("%v", panicVal))
	if msg == "" {
		msg = "Unexpected runtime panic"
	}
	stackStr := secretredact.Redact(strings.TrimSpace(string(stack)))
	if stackStr == "" {
		stackStr = secretredact.Redact(strings.TrimSpace(string(debug.Stack())))
	}
	report := BuildCrashReport(msg, stackStr)
	return &CrashModel{errMessage: msg, stackTrace: stackStr, report: report, width: 80, height: 24}
}

// BuildCrashReport formats a GitHub issue bug report with redacted environment context.
func BuildCrashReport(message string, stack string) string {
	message = secretredact.Redact(message)
	stack = secretredact.Redact(stack)
	var sb strings.Builder
	sb.WriteString("### Protonman Crash Report\n\n")
	sb.WriteString("The Protonman TUI encountered an unexpected error.\n\n")
	sb.WriteString(fmt.Sprintf("**Error:** `%s`\n\n", message))
	sb.WriteString(fmt.Sprintf("**Protonman Version:** `%s`\n", buildinfo.Version()))
	sb.WriteString(fmt.Sprintf("**Platform:** `%s/%s`\n", runtime.GOOS, runtime.GOARCH))
	sb.WriteString(fmt.Sprintf("**Terminal:** `%s`\n\n", os.Getenv("TERM")))
	sb.WriteString("```\n")
	sb.WriteString(stack)
	sb.WriteString("\n```\n")
	return sb.String()
}

func (m *CrashModel) Init() tea.Cmd {
	return nil
}

func (m *CrashModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = max(1, msg.Width)
		m.height = max(1, msg.Height)
		return m, nil
	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c", "q", "esc":
			return m, tea.Quit
		case "r":
			m.restart = true
			return m, tea.Quit
		case "c":
			m.copyState = copyToClipboard(m.report)
			return m, nil
		case "up", "k":
			if m.scrollOffset > 0 {
				m.scrollOffset--
			}
			return m, nil
		case "down", "j":
			lines := strings.Split(m.stackTrace, "\n")
			maxScroll := max(0, len(lines)-4)
			if m.scrollOffset < maxScroll {
				m.scrollOffset++
			}
			return m, nil
		case "pgup":
			m.scrollOffset = max(0, m.scrollOffset-5)
			return m, nil
		case "pgdown":
			lines := strings.Split(m.stackTrace, "\n")
			maxScroll := max(0, len(lines)-4)
			m.scrollOffset = min(maxScroll, m.scrollOffset+5)
			return m, nil
		}
	}
	return m, nil
}

func (m *CrashModel) View() tea.View {
	contentWidth := min(84, max(1, m.width-4))
	innerWidth := max(1, contentWidth-4)
	var parts []string
	headline := tuistyle.ErrorStyle.Bold(true).Render("Protonman crashed")
	subtext := tuistyle.MutedStyle.Render("An unexpected error stopped the session.")
	parts = append(parts, centerJoinLines(headline, subtext))
	errLines := textview.SafeWrappedLines(m.errMessage, innerWidth)
	errStyle := lipgloss.NewStyle().Foreground(tuistyle.AccentError).Bold(true)
	for i := range errLines {
		errLines[i] = errStyle.Render(errLines[i])
	}
	parts = append(parts, renderRoundedBox(errLines, contentWidth, tuistyle.AccentError))
	copyLabel := "[c] Copy report"
	copyStyle := lipgloss.NewStyle().Foreground(tuistyle.AccentUser)
	switch m.copyState {
	case CopyStateConfirmed:
		copyLabel = "[✓ Copied to clipboard]"
		copyStyle = lipgloss.NewStyle().Foreground(tuistyle.AccentSuccess).Bold(true)
	case CopyStateTerminal:
		copyLabel = "[~ Sent to terminal — clipboard support varies]"
	case CopyStateFailed:
		copyLabel = "[!] Copy failed — select the report text manually"
		copyStyle = tuistyle.ErrorStyle
	}
	actions := copyStyle.Render(copyLabel) + "   " + tuistyle.CommandStyle.Render("[r] Restart") + "   " + tuistyle.MutedStyle.Render("[q] Quit")
	actions = strings.Join(textview.SafeWrappedLines(actions, max(1, m.width-2)), "\n")
	parts = append(parts, actions)
	stackLines := strings.Split(m.stackTrace, "\n")
	chromeHeight := 0
	for _, part := range parts {
		chromeHeight += strings.Count(part, "\n") + 1
	}
	availableHeight := max(1, m.height-chromeHeight-4)
	visibleLines := make([]string, 0, availableHeight)
	start := min(len(stackLines), m.scrollOffset)
	end := min(len(stackLines), start+availableHeight)
	for i := start; i < end; i++ {
		visibleLines = append(visibleLines, stackLines[i])
	}
	stackHeader := fmt.Sprintf("Stack trace (lines %d-%d of %d, ↑/↓ scroll):", start+1, end, len(stackLines))
	headerLines := textview.SafeWrappedLines(stackHeader, innerWidth)
	bodyLines := textview.SafeWrappedLines(strings.Join(visibleLines, "\n"), innerWidth)
	stackContent := make([]string, 0, len(headerLines)+len(bodyLines))
	stackContent = append(stackContent, headerLines...)
	for _, line := range bodyLines {
		stackContent = append(stackContent, tuistyle.MutedStyle.Render(line))
	}
	parts = append(parts, renderRoundedBox(stackContent, contentWidth, tuistyle.ColorBorder))
	footer := tuistyle.MutedStyle.Render(fmt.Sprintf("Protonman %s · %s/%s", buildinfo.Version(), runtime.GOOS, runtime.GOARCH))
	parts = append(parts, footer)
	mainContent := strings.Join(parts, "\n")
	mainContent = centerJoinLines(strings.Split(mainContent, "\n")...)
	view := tea.NewView(placeCentered(mainContent, m.width, m.height))
	view.AltScreen = true
	return view
}

// centerJoinLines centers each line within the widest line using the active
// renderer width method, matching lipgloss.JoinVertical(center, ...) without
// its grapheme-only cell accounting.
func centerJoinLines(lines ...string) string {
	expanded := make([]string, 0, len(lines))
	maxWidth := 0
	for _, block := range lines {
		for _, line := range strings.Split(block, "\n") {
			expanded = append(expanded, line)
			if w := textview.Width(line); w > maxWidth {
				maxWidth = w
			}
		}
	}
	for i, line := range expanded {
		w := textview.Width(line)
		if w >= maxWidth {
			continue
		}
		diff := maxWidth - w
		left := (diff + 1) / 2
		right := diff - left
		expanded[i] = strings.Repeat(" ", left) + line + strings.Repeat(" ", right)
	}
	return strings.Join(expanded, "\n")
}

func renderRoundedBox(lines []string, totalWidth int, borderColor color.Color) string {
	totalWidth = max(1, totalWidth)
	if len(lines) == 0 {
		lines = []string{""}
	}
	if totalWidth < 4 {
		return textview.TruncateLines(strings.Join(lines, "\n"), totalWidth)
	}
	innerWidth := totalWidth - 4
	borderStyle := lipgloss.NewStyle().Foreground(borderColor)
	border := borderStyle.Render("│")
	out := make([]string, 0, len(lines)+2)
	out = append(out, borderStyle.Render("╭"+strings.Repeat("─", max(0, totalWidth-2))+"╮"))
	for _, line := range lines {
		line = textview.PadRight(textview.Truncate(line, innerWidth), innerWidth)
		out = append(out, border+" "+line+" "+border)
	}
	out = append(out, borderStyle.Render("╰"+strings.Repeat("─", max(0, totalWidth-2))+"╯"))
	return strings.Join(out, "\n")
}

func placeCentered(content string, width, height int) string {
	width = max(1, width)
	height = max(1, height)
	lines := strings.Split(content, "\n")
	if len(lines) > height {
		lines = lines[:height]
	}
	for i, line := range lines {
		if textview.Width(line) > width {
			lines[i] = textview.TruncateEllipsis(line, width)
		}
	}
	top := max(0, (height-len(lines))/2)
	out := make([]string, 0, height)
	blank := strings.Repeat(" ", width)
	for i := 0; i < top; i++ {
		out = append(out, blank)
	}
	for _, line := range lines {
		w := textview.Width(line)
		diff := max(0, width-w)
		left := diff / 2
		right := diff - left
		out = append(out, strings.Repeat(" ", left)+line+strings.Repeat(" ", right))
	}
	for len(out) < height {
		out = append(out, blank)
	}
	return strings.Join(out, "\n")
}

// copyToClipboard attempts report delivery and reports how trustworthy the
// result is: a local clipboard tool confirmed success, only a terminal escape
// sequence was written, or nothing could be delivered.
func copyToClipboard(text string) CopyState {
	if runLocalClipboardTool(text) {
		return CopyStateConfirmed
	}
	if writeOSC52Clipboard(text) == nil {
		return CopyStateTerminal
	}
	return CopyStateFailed
}

// writeOSC52Clipboard emits a bounded OSC 52 escape sequence so oversized
// crash dumps cannot flood terminal buffers or hang terminal emulators.
func writeOSC52Clipboard(text string) error {
	if len(text) > maxOSC52PayloadBytes {
		return fmt.Errorf("crash report exceeds OSC 52 limit (%d bytes)", maxOSC52PayloadBytes)
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(text))
	osc52 := fmt.Sprintf("\x1b]52;c;%s\x07", encoded)
	_, err := os.Stdout.WriteString(osc52)
	return err
}

// runLocalClipboardTool reports whether a platform clipboard helper accepted
// the text. An absent helper is not a failure; the terminal escape remains.
func runLocalClipboardTool(text string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), clipboardToolTimeout)
	defer cancel()
	switch runtime.GOOS {
	case "darwin":
		cmd := exec.CommandContext(ctx, "pbcopy")
		cmd.Stdin = strings.NewReader(text)
		return cmd.Run() == nil
	case "linux":
		if _, err := exec.LookPath("wl-copy"); err == nil {
			cmd := exec.CommandContext(ctx, "wl-copy")
			cmd.Stdin = strings.NewReader(text)
			return cmd.Run() == nil
		}
		if _, err := exec.LookPath("xclip"); err == nil {
			cmd := exec.CommandContext(ctx, "xclip", "-selection", "clipboard")
			cmd.Stdin = strings.NewReader(text)
			return cmd.Run() == nil
		}
	}
	return false
}

// RestartRequested reports whether the crash screen requested a TUI restart.
func (m *CrashModel) RestartRequested() bool { return m != nil && m.restart }

// ScrollOffset reports the current stack trace scroll position.
func (m *CrashModel) ScrollOffset() int {
	if m == nil {
		return 0
	}
	return m.scrollOffset
}

// CopyState reports how the last copy request was delivered.
func (m *CrashModel) CopyState() CopyState {
	if m == nil {
		return CopyStatePending
	}
	return m.copyState
}
