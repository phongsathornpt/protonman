//go:build desktop_mygo

package mygoui

import (
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/lobehub/lobe-mygo/pkg/code"
	"github.com/lobehub/lobe-mygo/pkg/markdown"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview"
)

var ansiEscapeRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

const maxCachedDiffs = 64

func renderMarkdown(c *ui.Context, st *appStore, tok CatppuccinTokens, id, src string, streaming bool) ui.Element {
	return ui.Box(c.Key("md:" + id + ":" + tok.Name)).FillWidth().Children(func() {
		markdown.Markdown(c, src, markdown.MarkdownProps{
			Variant:     markdown.Chat,
			FontSize:    13,
			LineHeight:  1.52,
			Animated:    streaming,
			Smoothing:   markdown.Balanced,
			Granularity: markdown.ByWord,
			OnLink: func(raw string) {
				if st.openURL != nil && (strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "mailto:")) {
					st.openURL(raw)
				}
			},
		})
	})
}

func renderUnifiedDiffBlock(c *ui.Context, st *appStore, tok CatppuccinTokens, key, diffText string) {
	if strings.TrimSpace(diffText) == "" {
		return
	}
	capped := desktopview.TruncateDisplayText(diffText, desktopview.MaxDiffDisplayLines, 64<<10)
	patches, err := editor.ParsePatch(capped)
	if err == nil && len(patches) > 0 && len(patches[0].Hunks) > 0 {
		cacheKey := key + ":" + tok.Name
		ds, ok := st.diffCache[cacheKey]
		if !ok {
			if len(st.diffCache) >= maxCachedDiffs {
				clear(st.diffCache)
			}
			ds = &editor.DiffState{
				Layout:        editor.DiffUnified,
				FitContent:    true,
				Wrap:          true,
				NoScrollbars:  true,
				NoLineNumbers: false,
				Indicators:    editor.DiffClassic,
				ContextLines:  3,
				LineHeight:    1.38,
				Font:          ui.Font{Size: 11.5},
				Theme:         diffThemeForTokens(tok),
			}
			ds.SetPatch(patches[0])
			st.diffCache[cacheKey] = ds
		}
		ui.Box(c).
			FillWidth().
			Radius(radiusSM).
			Border(1, tok.OutlineVar).
			Background(tok.SurfaceLowest).
			Clip().
			Children(func() {
				editor.DiffView(c, ds).FillWidth()
			})
		return
	}
	renderStyledDiffLines(c, tok, capped)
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

func renderStyledDiffLines(c *ui.Context, tok CatppuccinTokens, source string) {
	ui.ScrollHorizontal(c).
		FillWidth().
		Radius(radiusSM).
		Background(tok.SurfaceLowest).
		Border(1, tok.OutlineVar).
		Children(func() {
			ui.Column(c).MinWidthPercent(100).Padding(6, 0).Gap(1).Children(func() {
				lines := strings.Split(source, "\n")
				if len(lines) > desktopview.MaxDiffDisplayLines {
					lines = lines[:desktopview.MaxDiffDisplayLines]
				}
				for _, line := range lines {
					fg := tok.Muted
					bg := ui.Transparent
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
					ui.Row(c).FillWidth().Padding(0, 10).Background(bg).Children(func() {
						ui.Text(c, line).FontSize(11.5).TextColor(fg).NoWrap()
					})
				}
			})
		})
}

func renderToolTextOutput(c *ui.Context, tok CatppuccinTokens, raw string) {
	clean := ansiEscapeRe.ReplaceAllString(raw, "")
	capped := desktopview.TruncateDisplayText(clean, desktopview.MaxToolOutputLines, desktopview.MaxToolOutputBytes)
	ui.ScrollHorizontal(c).
		FillWidth().
		Padding(8, 10).
		Radius(radiusSM).
		Background(tok.SurfaceLowest).
		Border(1, tok.BorderSubtle).
		Children(func() {
			ui.Column(c).Gap(1).Children(func() {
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
					ui.Text(c, line).FontSize(11.5).TextColor(fg).NoWrap()
				}
			})
		})
}

func renderCommandSnippet(c *ui.Context, cmd string) ui.Element {
	return code.Snippet(c, cmd, code.SnippetProps{
		Language: "bash",
		Prefix:   "$",
		Variant:  code.Filled,
		FontSize: 11.5,
	}).FillWidth()
}
