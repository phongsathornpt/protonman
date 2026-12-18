package permission

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	tuistyle "github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/style"
	"github.com/phongsathornpt/protonman/internal/adapter/in/tui/view/textview"
	coreperm "github.com/phongsathornpt/protonman/internal/core/permission"
	"github.com/phongsathornpt/protonman/internal/platform/appdirs"
)

type RulesSnapshot struct {
	Width        int
	Height       int
	Scope        string
	ScopeDetail  string
	ActiveTab    coreperm.Action
	Rules        []coreperm.Rule
	Selected     int
	ScrollOffset int
	Adding       bool
	Editing      bool
	AddDraft     string
	StatusNote   string
	ErrorNote    string
}

func RulesByAction(rules []coreperm.Rule, action coreperm.Action) []coreperm.Rule {
	out := make([]coreperm.Rule, 0)
	for _, r := range rules {
		if r.Action == action {
			out = append(out, r)
		}
	}
	return out
}

func joinRuleHeader(left, right string, width int) string {
	if right == "" {
		return textview.TruncateEllipsis(left, width)
	}
	gap := width - textview.Width(left) - textview.Width(right)
	if gap < 2 {
		return textview.TruncateEllipsis(left, width)
	}
	return left + strings.Repeat(" ", gap) + right
}

func actionColor(action coreperm.Action) lipgloss.Style {
	switch action {
	case coreperm.ActionAllow:
		return tuistyle.SuccessStyle
	case coreperm.ActionDeny:
		return tuistyle.ErrorStyle
	default:
		return tuistyle.WarningStyle
	}
}

func RenderRulesRows(snap RulesSnapshot) []string {
	contentWidth := max(1, snap.Width-4)
	scope := strings.TrimSpace(snap.Scope)
	if scope == "" {
		scope = "user"
	}
	detail := strings.TrimSpace(snap.ScopeDetail)
	if detail == "" {
		detail = appdirs.UserConfigDisplay()
	}
	titleLeft := tuistyle.PaneTitleStyle.Render("Permission rules · " + scope)
	titleRow := joinRuleHeader(titleLeft, tuistyle.MutedStyle.Render(detail), contentWidth)

	tabs := []struct {
		action coreperm.Action
		label  string
	}{
		{coreperm.ActionAllow, "allow"},
		{coreperm.ActionAsk, "ask"},
		{coreperm.ActionDeny, "deny"},
	}
	activeTab := snap.ActiveTab
	if !activeTab.Valid() {
		activeTab = coreperm.ActionAllow
	}
	tabParts := make([]string, 0, len(tabs)+1)
	for _, tab := range tabs {
		count := len(RulesByAction(snap.Rules, tab.action))
		text := fmt.Sprintf("%s (%d)", tab.label, count)
		if tab.action == activeTab {
			tabParts = append(tabParts, tuistyle.FocusStyle.Bold(true).Underline(true).Render(text))
		} else {
			tabParts = append(tabParts, tuistyle.MutedStyle.Render(text))
		}
	}
	tabLine := " " + strings.Join(tabParts, "    ") + "   " + tuistyle.MutedStyle.Render("(←/→ switch view)")

	filtered := RulesByAction(snap.Rules, activeTab)
	body := make([]string, 0, max(4, len(filtered)))
	if len(filtered) == 0 {
		body = append(body, "  "+tuistyle.MutedStyle.Render(fmt.Sprintf("No %s rules configured.", activeTab.String())))
	} else {
		sel := min(max(0, snap.Selected), len(filtered)-1)
		for i, r := range filtered {
			isSel := i == sel
			marker := "  "
			actStyle := actionColor(r.Action)
			toolStyle := tuistyle.BodyStyle
			patStyle := tuistyle.BodyStyle
			if isSel {
				marker = tuistyle.SelectionStyle.Render("> ")
				actStyle = tuistyle.SelectionStyle
				toolStyle = tuistyle.SelectionStyle
			}
			pattern := r.Pattern
			if strings.TrimSpace(pattern) == "" {
				pattern = "*"
			}
			if r.PatternMode == coreperm.PatternModeDomain {
				pattern = "domain:" + pattern
			}
			line := marker +
				actStyle.Render(textview.PadRight(r.Action.String(), 7)) + " " +
				toolStyle.Render(textview.PadRight(string(r.Tool), 10)) + " " +
				patStyle.Render(pattern)
			body = append(body, textview.TruncateEllipsis(line, contentWidth))
		}
	}

	maxBodyRows := max(3, snap.Height-17)
	maxOffset := max(0, len(body)-maxBodyRows)
	offset := min(max(0, snap.ScrollOffset), maxOffset)
	visible := body
	if len(body) > maxBodyRows {
		end := min(len(body), offset+maxBodyRows)
		visible = body[offset:end]
	}

	rows := []string{titleRow, "", textview.TruncateEllipsis(tabLine, contentWidth), ""}
	rows = append(rows, visible...)

	if snap.Adding {
		prompt := "  Add " + activeTab.String() + " rule: "
		if snap.Editing {
			prompt = "  Edit " + activeTab.String() + " rule: "
		}
		rows = append(rows, "",
			tuistyle.FocusStyle.Bold(true).Render(prompt)+tuistyle.BodyStyle.Render(snap.AddDraft)+tuistyle.FocusStyle.Render("█"),
			"  "+tuistyle.MutedStyle.Render("Format: <tool> <pattern>  (e.g. bash go test ./... or read go.mod)  ·  enter save · esc cancel"),
		)
	}
	if errNote := strings.TrimSpace(snap.ErrorNote); errNote != "" {
		rows = append(rows, "", "  "+tuistyle.ErrorStyle.Render(textview.TruncateEllipsis(errNote, contentWidth-2)))
	} else if statusNote := strings.TrimSpace(snap.StatusNote); statusNote != "" {
		rows = append(rows, "", "  "+tuistyle.SuccessStyle.Render(textview.TruncateEllipsis(statusNote, contentWidth-2)))
	}

	rows = append(rows, "",
		"  "+tuistyle.MutedStyle.Render(textview.TruncateEllipsis("Static precedence is deny › ask › allow; rules match normalized tool semantics.", contentWidth-2)),
		"  "+tuistyle.MutedStyle.Render(textview.TruncateEllipsis("Session grants only reuse normal-risk read-only calls with matching semantics.", contentWidth-2)),
	)

	help := tuistyle.BodyStyle.Bold(true).Render("Keyboard: ") +
		tuistyle.FocusStyle.Render("↑/↓") + tuistyle.MutedStyle.Render(" navigate  ") +
		tuistyle.FocusStyle.Render("←/→") + tuistyle.MutedStyle.Render(" switch view  ") +
		tuistyle.FocusStyle.Render("a") + tuistyle.MutedStyle.Render(" add rule  ") +
		tuistyle.FocusStyle.Render("e") + tuistyle.MutedStyle.Render(" edit rule  ") +
		tuistyle.FocusStyle.Render("d") + tuistyle.MutedStyle.Render(" delete rule  ") +
		tuistyle.FocusStyle.Render("esc") + tuistyle.MutedStyle.Render(" close")
	if snap.Width < 76 {
		help = tuistyle.FocusStyle.Render("←/→") + tuistyle.MutedStyle.Render(" tab  ") +
			tuistyle.FocusStyle.Render("a") + tuistyle.MutedStyle.Render(" add  ") +
			tuistyle.FocusStyle.Render("d") + tuistyle.MutedStyle.Render(" del  ") +
			tuistyle.FocusStyle.Render("esc") + tuistyle.MutedStyle.Render(" close")
	}
	rows = append(rows, "", help)
	return strings.Split(textview.FitLines(strings.Join(rows, "\n"), contentWidth), "\n")
}
