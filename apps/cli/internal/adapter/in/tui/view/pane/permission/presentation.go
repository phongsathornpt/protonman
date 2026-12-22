package permission

import (
	"fmt"
	"strings"

	panecommon "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/pane/common"
	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/toolview"
)

type PermissionSnapshot struct {
	Width        int
	Height       int
	Parked       bool
	Index        int
	Title        string
	Tone         panecommon.Tone
	ToolName     string
	ToolKind     string
	Detail       string
	DetailExtras []string
	DiffPreview  []string
	DiffOmitted  int
	Options      []string
	OptionKeys   []string
	ShortcutHint string
	ScopeNote    string
	PolicyNote   string
}

type PermissionRender struct {
	Inline string
	Rows   []string
	Tone   panecommon.Tone
}

func PermissionView(snapshot PermissionSnapshot) PermissionRender {
	if snapshot.Parked {
		line := fmt.Sprintf("! Permission pending · %s · tab review · %s", snapshot.ToolName, snapshot.ShortcutHint)
		return PermissionRender{Inline: tuistyle.MutedStyle.Render(textview.TruncateEllipsis(line, max(1, snapshot.Width-2))), Tone: snapshot.Tone}
	}
	index := snapshot.Index
	if index < 0 {
		index = 0
	}
	if len(snapshot.Options) > 0 && index >= len(snapshot.Options) {
		index = len(snapshot.Options) - 1
	}
	titleStyle := tuistyle.WarningStyle
	switch snapshot.Tone {
	case panecommon.ToneUser:
		titleStyle = tuistyle.UserStyle
	case panecommon.ToneError:
		titleStyle = tuistyle.ErrorStyle
	}
	mode := panecommon.ModeForSize(snapshot.Width, snapshot.Height)
	if mode == panecommon.LayoutTiny {
		contentWidth := max(1, snapshot.Width-8)
		selected := ""
		if len(snapshot.Options) > 0 {
			selected = snapshot.Options[index]
		}
		selected = textview.TruncateEllipsis(selected, max(1, snapshot.Width-textview.Width(tuistyle.GlyphPrompt)))
		return PermissionRender{Rows: []string{
			titleStyle.Render(textview.TruncateEllipsis(snapshot.Title, contentWidth)),
			tuistyle.MutedStyle.Render(textview.TruncateEllipsis(snapshot.ToolName+" · "+snapshot.Detail, contentWidth)),
			tuistyle.SelectionStyle.Render(tuistyle.GlyphPrompt + selected),
		}, Tone: snapshot.Tone}
	}
	maxWidth := max(1, snapshot.Width-8)
	rows := make([]string, 0, 10)
	titleText := textview.TruncateEllipsis(snapshot.Title, maxWidth)
	metaRight := fmt.Sprintf("%s (%s)", snapshot.ToolName, snapshot.ToolKind)
	if mode == panecommon.LayoutNormal && textview.Width(titleText)+textview.Width(metaRight)+2 <= maxWidth {
		gap := strings.Repeat(" ", max(2, maxWidth-textview.Width(titleText)-textview.Width(metaRight)))
		rows = append(rows, titleStyle.Render(titleText)+gap+tuistyle.MutedStyle.Render(metaRight))
	} else {
		rows = append(rows, titleStyle.Render(titleText))
		rows = append(rows, textview.TruncateEllipsis(metaRight, maxWidth))
	}
	detailLines := textview.WrapLines("Target: "+snapshot.Detail, max(1, maxWidth-6))
	for _, extra := range snapshot.DetailExtras {
		detailLines = append(detailLines, textview.WrapLines(extra, max(1, maxWidth-6))...)
	}
	maxDetailLines := 6
	if mode == panecommon.LayoutCompact {
		maxDetailLines = 2
	}
	if len(detailLines) > maxDetailLines {
		omitted := len(detailLines) - maxDetailLines
		detailLines = append(detailLines[:maxDetailLines], fmt.Sprintf("… (%d more lines truncated)", omitted))
	}
	rows = append(rows, tuistyle.MutedStyle.Render(strings.Join(detailLines, "\n")))
	if mode != panecommon.LayoutTiny && len(snapshot.DiffPreview) > 0 {
		maxDiffLines := 5
		if mode == panecommon.LayoutCompact {
			maxDiffLines = 2
		}
		visible := snapshot.DiffPreview
		omitted := snapshot.DiffOmitted
		if len(visible) > maxDiffLines {
			omitted += len(visible) - maxDiffLines
			visible = visible[:maxDiffLines]
		}
		for _, line := range visible {
			styled, isDiff := toolview.StyleDiffLine(line)
			if !isDiff {
				styled = tuistyle.MutedStyle.Render(line)
			}
			clamped := textview.TruncateEllipsis(styled, max(1, maxWidth-4))
			rows = append(rows, "  "+clamped)
		}
		if omitted > 0 {
			fold := fmt.Sprintf("  … (%d more diff lines truncated)", omitted)
			rows = append(rows, tuistyle.ToolFoldStyle.Render(textview.TruncateEllipsis(fold, maxWidth)))
		}
	}
	if snapshot.ScopeNote != "" && mode == panecommon.LayoutNormal {
		rows = append(rows, "", tuistyle.MutedStyle.Render(textview.TruncateEllipsis(snapshot.ScopeNote, maxWidth)), "")
	} else if mode == panecommon.LayoutNormal {
		rows = append(rows, "")
	}
	for i, option := range snapshot.Options {
		marker := "  "
		keySuffix := ""
		keyPlain := ""
		if i < len(snapshot.OptionKeys) && snapshot.OptionKeys[i] != "" {
			keyPlain = snapshot.OptionKeys[i]
			keySuffix = tuistyle.FocusStyle.Bold(true).Render(keyPlain)
		}
		keyReserve := 0
		if keyPlain != "" {
			keyReserve = textview.Width(keyPlain) + 2
		}
		if i == index {
			optText := textview.TruncateEllipsis(option, max(1, maxWidth-textview.Width(tuistyle.GlyphPrompt)-keyReserve))
			line := tuistyle.SelectionStyle.Render(tuistyle.GlyphPrompt + optText)
			if keySuffix != "" {
				gap := strings.Repeat(" ", max(2, maxWidth-textview.Width(tuistyle.GlyphPrompt+optText)-textview.Width(keyPlain)))
				line += gap + keySuffix
			}
			rows = append(rows, line)
			continue
		}
		optText := textview.TruncateEllipsis(option, max(1, maxWidth-textview.Width(marker)-keyReserve))
		line := tuistyle.MutedStyle.Render(marker + optText)
		if keySuffix != "" {
			gap := strings.Repeat(" ", max(2, maxWidth-textview.Width(marker+optText)-textview.Width(keyPlain)))
			line += gap + keySuffix
		}
		rows = append(rows, line)
	}
	if snapshot.PolicyNote != "" && mode == panecommon.LayoutNormal {
		rows = append(rows, "", tuistyle.MutedStyle.Render(textview.TruncateEllipsis(snapshot.PolicyNote, maxWidth)))
	}
	if mode == panecommon.LayoutCompact {
		rows = panecommon.CompactRows(rows)
	}
	return PermissionRender{Rows: rows, Tone: snapshot.Tone}
}
