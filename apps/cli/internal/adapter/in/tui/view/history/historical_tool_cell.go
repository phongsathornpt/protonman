package history

import (
	"strings"

	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/toolview"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/packages/shared/strutil"
)

// HistoricalToolCell renders a legacy persisted tool result as a compact
// disclosure row. The header is quiet and the collapsed state shows only the
// first output line; expanding reveals the full tab-aligned output inline.
type HistoricalToolCell struct {
	Name        string
	Text        string
	Status      string
	Expanded    bool
	Highlighted bool
	Icons       tuistyle.IconSet
}

func (*HistoricalToolCell) Kind() HistoryCellKind { return HistoryCellTool }

func (c *HistoricalToolCell) IsExpanded() bool {
	return c != nil && c.Expanded
}

func (c *HistoricalToolCell) SetExpanded(expanded bool) {
	if c != nil {
		c.Expanded = expanded
	}
}

func (c *HistoricalToolCell) ToggleExpanded() {
	if c != nil {
		c.Expanded = !c.Expanded
	}
}

func (c *HistoricalToolCell) CanExpand() bool {
	return c != nil && strings.TrimSpace(c.Text) != ""
}

func (c *HistoricalToolCell) normalizedStatus() string {
	switch strings.ToLower(strings.TrimSpace(c.Status)) {
	case "failed", "error":
		return "failed"
	default:
		return "completed"
	}
}

func (c *HistoricalToolCell) RenderWidth(width int) []string {
	if c == nil {
		return nil
	}
	width = max(1, width)
	icons := tuistyle.OrUnicodeIcons(c.Icons)
	name := strings.TrimSpace(c.Name)
	if name == "" {
		name = "tool"
	}
	kind := tool.KindForName(name)
	glyph := toolview.KindGlyphWithIcons(icons, kind, name)
	status := c.normalizedStatus()

	fold := "  "
	if c.CanExpand() {
		fold = icons.FoldCollapsed
		if c.Expanded {
			fold = icons.FoldExpanded
		}
	}
	statusStyle := tuistyle.SuccessStyle
	if status == "failed" {
		statusStyle = tuistyle.ErrorStyle
	}
	header := tuistyle.ToolSummaryStyle.Render(fold) +
		tuistyle.ToolStyle.Render(glyph) +
		tuistyle.ToolTargetStyle.Render(sanitizeBubbleText(name)) +
		tuistyle.ToolSummaryStyle.Render(tuistyle.GlyphSep) +
		statusStyle.Render(status)
	if c.Highlighted {
		header = tuistyle.NavHighlightStyle.Render("» ") + header
	}
	out := wrapStyledLines(header, width)

	const indent = "    "
	if !c.CanExpand() {
		return append(out, wrapStyledLines(tuistyle.ToolSummaryStyle.Render(indent+"no output"), width)...)
	}
	indentWidth := textview.Width(indent)
	if !c.Expanded {
		preview := textview.TruncateEllipsis(sanitizeBubbleText(historicalToolPreview(c.Text)), max(1, width-indentWidth))
		if preview != "" {
			out = append(out, tuistyle.ToolSummaryStyle.Render(indent+preview))
		}
		return out
	}
	text := strings.TrimRight(c.Text, "\n")
	for _, line := range strings.Split(text, "\n") {
		line = expandHistoricalTabs(line, 8)
		for _, wrapped := range safeWrappedLines(line, max(1, width-indentWidth)) {
			out = append(out, tuistyle.BodyStyle.Render(indent+wrapped))
		}
	}
	return out
}

func (c *HistoricalToolCell) RawLines() []string {
	if c == nil {
		return nil
	}
	name := strings.TrimSpace(c.Name)
	if name == "" {
		name = "tool"
	}
	out := []string{name + " " + c.normalizedStatus()}
	if text := strings.TrimRight(c.Text, "\n"); text != "" {
		out = append(out, rawTextLines(text)...)
	} else {
		out = append(out, "no output")
	}
	return out
}

func (c *HistoricalToolCell) LineCount() int {
	if c == nil {
		return 0
	}
	return len(c.RawLines())
}

func historicalToolPreview(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	line = expandHistoricalTabs(line, 8)
	preview := strings.Join(strings.Fields(line), " ")
	if preview == "" {
		return "no output"
	}
	return preview
}

func expandHistoricalTabs(text string, tabWidth int) string {
	return strutil.ExpandTabs(text, tabWidth)
}

var _ CollapsibleCell = (*HistoricalToolCell)(nil)
