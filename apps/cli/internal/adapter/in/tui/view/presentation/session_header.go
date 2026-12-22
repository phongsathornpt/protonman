package presentation

import (
	"strings"

	tuistyle "github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/in/tui/view/textview"
)

const (
	fullSessionHeaderWidth  = 40
	sessionHeaderTextColumn = tuistyle.CompactLogoTextColumn
)

type SessionHeaderModel struct {
	Width          int
	Version        string
	Profile        string
	Provider       string
	Model          string
	Vision         bool
	LowConcurrency bool
	GoalActive     bool
	Branch         string
	Workspace      string
	Compact        bool
	Minimal        bool
	Icons          tuistyle.IconSet
}

func RenderSessionHeader(model SessionHeaderModel) string {
	width := model.Width
	if width <= 0 {
		return ""
	}
	if model.Minimal {
		return tuistyle.CompactBrandWithIcons(width, model.Icons)
	}
	if model.Compact || width < fullSessionHeaderWidth {
		return renderCompactSessionHeader(model)
	}

	logo := tuistyle.CompactLogoLines()
	if len(logo) != 4 {
		return renderCompactSessionHeader(model)
	}
	availableCtx := max(1, width-sessionHeaderTextColumn)
	context := sessionHeaderContext(model.Workspace, model.Branch, availableCtx)
	lines := make([]string, len(logo))
	for i, mark := range logo {
		lines[i] = tuistyle.BrandLogoLineStyles[i].Render(mark)
		gap := max(0, sessionHeaderTextColumn-textview.Width(mark))
		available := max(1, width-sessionHeaderTextColumn)

		var text string
		switch i {
		case 0:
			title := tuistyle.ProductName
			if ver := strings.TrimSpace(model.Version); ver != "" {
				title += " " + ver
			}
			text = tuistyle.BrandStyle.Render(textview.Truncate(title, available))
		case 1:
			text = renderSessionHeaderMeta(model, available)
		case 2:
			text = renderSessionHeaderProvider(model, available)
		case 3:
			text = tuistyle.MutedStyle.Render(textview.TruncateEllipsis(context, available))
		}
		if text != "" {
			lines[i] += strings.Repeat(" ", gap) + text
		}
	}
	return strings.Join(lines, "\n")
}

func sessionHeaderContext(workspace, branch string, width int) string {
	ws := strings.TrimSpace(workspace)
	br := strings.TrimSpace(branch)
	if ws != "" && br != "" && ws != br {
		combined := ws + tuistyle.GlyphSep + br
		if width <= 0 || textview.Width(combined) <= width {
			return combined
		}
		// Keep git branch visible when workspace path is long.
		brBudget := min(textview.Width(br), max(1, width-textview.Width(tuistyle.GlyphSep)-1))
		brPart := textview.TruncateEllipsis(br, brBudget)
		wsBudget := width - textview.Width(tuistyle.GlyphSep) - textview.Width(brPart)
		if wsBudget <= 1 {
			return brPart
		}
		return textview.TruncateEllipsis(ws, wsBudget) + tuistyle.GlyphSep + brPart
	}
	if br != "" {
		return br
	}
	return ws
}

func renderSessionHeaderProvider(model SessionHeaderModel, width int) string {
	if width <= 0 {
		return ""
	}
	prov := strings.TrimSpace(model.Provider)
	if prov == "" {
		return ""
	}
	parts := []string{tuistyle.MutedStyle.Render("provider " + prov)}
	if model.LowConcurrency {
		parts = append(parts, tuistyle.MutedStyle.Render("low concurrency"))
	}
	return textview.TruncateEllipsis(strings.Join(parts, tuistyle.MutedStyle.Render(tuistyle.GlyphSep)), width)
}

func renderCompactSessionHeader(model SessionHeaderModel) string {
	brand := tuistyle.CompactBrandWithIcons(model.Width, model.Icons)
	if sessionHeaderMeta(model) == "" || model.Width < 12 {
		return brand
	}
	return brand + "\n" + renderSessionHeaderMeta(model, model.Width)
}

// renderSessionHeaderMeta keeps the model visually primary while operational
// flags stay quieter. The words remain meaningful without color, and ANSI-aware
// truncation keeps narrow layouts deterministic.
func renderSessionHeaderMeta(model SessionHeaderModel, width int) string {
	if width <= 0 {
		return ""
	}
	parts := make([]string, 0, 5)
	if prof := strings.TrimSpace(model.Profile); prof != "" {
		parts = append(parts, tuistyle.MutedStyle.Render(prof))
	}
	if name := strings.TrimSpace(model.Model); name != "" {
		parts = append(parts, tuistyle.SystemStyle.Render(name))
	}
	if model.Vision {
		visionGlyph := model.Icons.Vision
		if visionGlyph == "" {
			visionGlyph = tuistyle.ASCIIVision
		}
		parts = append(parts, tuistyle.MutedStyle.Render(strings.TrimSpace(visionGlyph)+" vision"))
	}
	if model.LowConcurrency && strings.TrimSpace(model.Provider) == "" {
		parts = append(parts, tuistyle.MutedStyle.Render("low"))
	}
	if model.GoalActive {
		parts = append(parts, tuistyle.FocusStyle.Render("goal active"))
	}
	if len(parts) == 0 {
		return ""
	}
	separator := tuistyle.MutedStyle.Render(tuistyle.GlyphSep)
	return textview.TruncateEllipsis(strings.Join(parts, separator), width)
}

func sessionHeaderMeta(model SessionHeaderModel) string {
	parts := make([]string, 0, 4)
	if name := strings.TrimSpace(model.Model); name != "" {
		parts = append(parts, name)
	}
	if model.Vision {
		visionGlyph := model.Icons.Vision
		if visionGlyph == "" {
			visionGlyph = tuistyle.ASCIIVision
		}
		parts = append(parts, strings.TrimSpace(visionGlyph)+" vision")
	}
	if model.LowConcurrency {
		parts = append(parts, "low")
	}
	if model.GoalActive {
		parts = append(parts, "goal active")
	}
	return strings.Join(parts, " · ")
}
