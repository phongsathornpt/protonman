//go:build desktop_mygo

package mygoui

import (
	"regexp"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/syntax"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview"
)

var ansiEscapeRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

func buildMarkdownOptions(st *appStore, tok CatppuccinTokens) *markdown.Options {
	codeColors := &markdown.CodeColors{Text: tok.FG}
	codeColors.Tokens[syntax.TokenKeyword] = markdown.TokenStyle{Color: tok.SynKW}
	codeColors.Tokens[syntax.TokenString] = markdown.TokenStyle{Color: tok.SynStr}
	codeColors.Tokens[syntax.TokenEscape] = markdown.TokenStyle{Color: tok.SynNum}
	codeColors.Tokens[syntax.TokenComment] = markdown.TokenStyle{Color: tok.SynCmt, Italic: true}
	codeColors.Tokens[syntax.TokenNumber] = markdown.TokenStyle{Color: tok.SynNum}
	codeColors.Tokens[syntax.TokenConstant] = markdown.TokenStyle{Color: tok.SynNum}
	codeColors.Tokens[syntax.TokenType] = markdown.TokenStyle{Color: tok.SynType}
	codeColors.Tokens[syntax.TokenFunction] = markdown.TokenStyle{Color: tok.SynFn}
	codeColors.Tokens[syntax.TokenInserted] = markdown.TokenStyle{Color: tok.Success}
	codeColors.Tokens[syntax.TokenDeleted] = markdown.TokenStyle{Color: tok.Danger}
	return &markdown.Options{
		PreserveLineBreaks: true,
		WrapCode:           true,
		Theme: &markdown.Theme{
			FontSize:            13,
			LineHeight:          1.52,
			Text:                tok.FG,
			Muted:               tok.Muted,
			Link:                tok.Info,
			Strong:              tok.FG,
			Code:                tok.Primary,
			CodeBackground:      tok.SurfaceHigh,
			CodeBlockBackground: tok.SurfaceLowest,
			CodeBlockBorder:     tok.OutlineVar,
			CodeBlockRadius:     radiusMD,
			CodeBlockPadding:    0.75,
			CodeColors:          codeColors,
			QuoteBar:            tok.Primary,
			QuoteText:           tok.Muted,
			Rule:                tok.OutlineVar,
			TableBorder:         tok.OutlineVar,
			TableHeader:         tok.SurfaceHigh,
			TableStripe:         tok.ZebraRow,
			Checkbox:            tok.Primary,
		},
		OnLink: func(raw string) bool {
			if st.openURL != nil && (strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "mailto:")) {
				st.openURL(raw)
				return true
			}
			return false
		},
		CodeBlock: func(b *markdown.CodeBlockView) {
			markdown.DefaultCodeBlock(b)
		},
		Code: map[string]func(b *markdown.CodeBlockView){
			"diff": func(b *markdown.CodeBlockView) {
				ui.Dynamic(func() {
					renderUnifiedDiffBlock(st, tok, b.Code())
				})
			},
			"patch": func(b *markdown.CodeBlockView) {
				ui.Dynamic(func() {
					renderUnifiedDiffBlock(st, tok, b.Code())
				})
			},
		},
	}
}

func renderUnifiedDiffBlock(st *appStore, tok CatppuccinTokens, diffText string) {
	if strings.TrimSpace(diffText) == "" {
		return
	}
	capped := desktopview.TruncateDisplayText(diffText, desktopview.MaxDiffDisplayLines, 64<<10)
	patches, err := editor.ParsePatch(capped)
	if err == nil && len(patches) > 0 && len(patches[0].Hunks) > 0 {
		ds := &editor.DiffState{
			Layout:        editor.DiffUnified,
			FitContent:    true,
			Wrap:          true,
			NoScrollbars:  true,
			NoLineNumbers: false,
			Indicators:    editor.DiffClassic,
			ContextLines:  3,
			LineHeight:    1.38,
			Font:          editor.Font{Size: 11.5},
			Theme:         diffThemeForTokens(tok),
		}
		ds.SetPatch(patches[0])
		ui.Box().Style(
			s.Width(s.Fill),
			s.Radius(radiusSM),
			s.BorderWidth(1),
			s.BorderColor(tok.OutlineVar),
			s.Background(tok.SurfaceLowest),
			s.Overflow(s.Clip),
		).Children(func() {
			editor.DiffView(ds).Style(s.Width(s.Fill))
		})
		return
	}
	renderStyledDiffLines(tok, capped)
}

func diffThemeForTokens(tok CatppuccinTokens) *editor.Theme {
	return &editor.Theme{
		Background: tok.SurfaceLowest,
		Text:       tok.FG,
		LineNumber: tok.Faint,
		Selection:  tok.PrimaryContainer,
		Added:      tok.Success,
		Deleted:    tok.Danger,
		Modified:   tok.Info,
		Info:       tok.Info,
		Warning:    tok.Warn,
		Error:      tok.Danger,
	}
}

func renderStyledDiffLines(tok CatppuccinTokens, source string) {
	ui.Box().Style(
		s.Width(s.Fill),
		s.Radius(radiusSM),
		s.Background(tok.SurfaceLowest),
		s.BorderWidth(1),
		s.BorderColor(tok.OutlineVar),
		s.Overflow(s.ScrollX),
	).Children(func() {
		ui.Column().Style(
			s.MinWidth(s.Fill),
			s.Padding(6, 0),
			s.Gap(1),
		).Children(func() {
			lines := strings.Split(source, "\n")
			if len(lines) > desktopview.MaxDiffDisplayLines {
				lines = lines[:desktopview.MaxDiffDisplayLines]
			}
			for _, line := range lines {
				fg := tok.Muted
				bg := s.Transparent
				switch {
				case strings.HasPrefix(line, "diff --git "), strings.HasPrefix(line, "index "), strings.HasPrefix(line, "--- "), strings.HasPrefix(line, "+++ "):
					fg = tok.Faint
				case strings.HasPrefix(line, "@@"):
					fg = tok.Info
					bg = tok.InfoContainer
				case strings.HasPrefix(line, "+"):
					fg = tok.Success
					bg = tok.SuccessContainer
				case strings.HasPrefix(line, "-"):
					fg = tok.Danger
					bg = tok.DangerContainer
				}
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(0, 10),
					s.Background(bg),
				).Children(func() {
					ui.Text(line).Style(
						s.FontSize(11.5),
						s.TextColor(fg),
						s.NoWrap(true),
					)
				})
			}
		})
	})
}

func renderToolOutputBox(st *appStore, tok CatppuccinTokens, label, raw string) {
	clean := ansiEscapeRe.ReplaceAllString(raw, "")
	capped := desktopview.TruncateDisplayText(clean, desktopview.MaxToolOutputLines, desktopview.MaxToolOutputBytes)
	lineCount := 0
	if trimmed := strings.TrimRight(capped, "\n"); trimmed != "" {
		lineCount = strings.Count(trimmed, "\n") + 1
	}
	headerLabel := label
	if headerLabel == "" {
		headerLabel = "Output"
	}
	ui.Column().Style(
		s.Width(s.Fill),
		s.Radius(radiusSM),
		s.Background(tok.SurfaceLowest),
		s.BorderWidth(1),
		s.BorderColor(tok.BorderSubtle),
		s.Overflow(s.Clip),
	).Children(func() {
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(4, 8, 4, 10),
			s.Background(tok.SurfaceLow),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(tok.BorderSubtle),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
			s.Gap(8),
		).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Box().Style(s.MinWidth(0), s.Overflow(s.Clip)).Children(func() {
					ui.Text(headerLabel).Style(s.FontSize(10.5), s.Font(fontMono), s.TextColor(tok.Faint), styleTruncate)
				})
				if lineCount > 0 {
					ui.Textf("%d %s", lineCount, func() string {
						if lineCount == 1 {
							return "line"
						}
						return "lines"
					}()).Style(s.FontSize(10.5), s.Font(fontMono), s.TextColor(tok.Faint), s.NoWrap(true), s.NoShrink(true))
				}
			})
			copyButton(st, clean, "Copy "+strings.ToLower(headerLabel))
		})
		body := func() {
			ui.Column().Style(s.MinWidth(s.Fill), s.Padding(7, 10), s.Gap(1)).Children(func() {
				for _, line := range strings.Split(capped, "\n") {
					fg := tok.Muted
					switch {
					case strings.HasPrefix(line, "PASS"):
						fg = tok.Success
					case strings.HasPrefix(line, "FAIL"), strings.HasPrefix(line, "--- FAIL"), strings.HasPrefix(line, "ERROR"):
						fg = tok.Danger
					case strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++"):
						fg = tok.Success
					case strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---"):
						fg = tok.Danger
					}
					ui.Text(line).Style(s.FontSize(11.5), s.Font(fontMono), s.TextColor(fg), s.NoWrap(true))
				}
			})
		}
		if lineCount > 14 {
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(280), s.Overflow(s.ScrollX)).Children(body)
		} else {
			ui.Box().Style(s.Width(s.Fill), s.Overflow(s.ScrollX)).Children(body)
		}
	})
}

func renderToolTextOutput(tok CatppuccinTokens, raw string) {
	clean := ansiEscapeRe.ReplaceAllString(raw, "")
	capped := desktopview.TruncateDisplayText(clean, desktopview.MaxToolOutputLines, desktopview.MaxToolOutputBytes)
	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(8, 10),
		s.Radius(radiusSM),
		s.Background(tok.SurfaceLowest),
		s.BorderWidth(1),
		s.BorderColor(tok.BorderSubtle),
		s.Overflow(s.ScrollX),
		s.Gap(1),
	).Children(func() {
		for _, line := range strings.Split(capped, "\n") {
			fg := tok.Muted
			switch {
			case strings.HasPrefix(line, "PASS"):
				fg = tok.Success
			case strings.HasPrefix(line, "FAIL"), strings.HasPrefix(line, "ERROR"):
				fg = tok.Danger
			case strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++"):
				fg = tok.Success
			case strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "---"):
				fg = tok.Danger
			}
			ui.Text(line).Style(s.FontSize(11.5), s.Font(fontMono), s.TextColor(fg), s.NoWrap(true))
		}
	})
}

func renderCommandSnippet(st *appStore, cmd string) ui.Element {
	return ui.Row().Style(s.Dynamic(func() s.Attr {
		tok := st.tokens.Get()
		return s.Of(
			s.Width(s.Fill),
			s.Padding(6, 10),
			s.Radius(radiusSM),
			s.Background(tok.SurfaceLowest),
			s.BorderWidth(1),
			s.BorderColor(tok.OutlineVar),
			s.Align(s.Center),
			s.Gap(8),
		)
	})).Children(func() {
		ui.Text("$").Style(s.Dynamic(func() s.Attr {
			return s.Of(s.FontSize(11.5), s.Font(fontMono), s.TextColor(st.tokens.Get().Faint), s.NoShrink(true))
		}))
		ui.Text(cmd).Style(s.Dynamic(func() s.Attr {
			return s.Of(s.Grow(1), s.MinWidth(0), s.FontSize(11.5), s.Font(fontMono), s.TextColor(st.tokens.Get().FG), s.NoWrap(true), s.Ellipsis("…"))
		}))
		copyButton(st, cmd, "Copy command")
	})
}
