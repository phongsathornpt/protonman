//go:build desktop_mygo

package mygoui

import (
	"math"
	"testing"

	s "github.com/egoist/mygo/style"
)

func relLum(c s.Color) float64 {
	ch := func(v uint8) float64 {
		f := float64(v) / 255.0
		if f <= 0.03928 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
}

func contrastRatio(a, b s.Color) float64 {
	l1, l2 := relLum(a), relLum(b)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func compositeOver(top, base s.Color) s.Color {
	a := float64(top.A) / 255.0
	mix := func(t, b uint8) uint8 {
		return uint8(math.Round(float64(t)*a + float64(b)*(1-a)))
	}
	return s.RGB(mix(top.R, base.R), mix(top.G, base.G), mix(top.B, base.B))
}

func TestThemeContrastAndUIMappings(t *testing.T) {
	palettes := []CatppuccinTokens{mochaTokens, latteTokens, frappeTokens, macchiatoTokens}
	for _, tok := range palettes {
		t.Run(tok.Name, func(t *testing.T) {
			surfaces := map[string]s.Color{
				"PageBG":           tok.PageBG,
				"SurfaceLowest":    tok.SurfaceLowest,
				"Surface":          tok.Surface,
				"SurfaceLow":       tok.SurfaceLow,
				"SurfaceContainer": tok.SurfaceContainer,
				"SurfaceHigh":      tok.SurfaceHigh,
				"SurfaceHighest":   tok.SurfaceHighest,
			}
			texts := map[string]s.Color{
				"FG":      tok.FG,
				"Muted":   tok.Muted,
				"Faint":   tok.Faint,
				"Primary": tok.Primary,
				"Success": tok.Success,
				"Warn":    tok.Warn,
				"Danger":  tok.Danger,
				"Info":    tok.Info,
			}
			for fn, fg := range texts {
				for sn, bg := range surfaces {
					if r := contrastRatio(fg, bg); r < 4.5 {
						t.Errorf("%s on %s = %.2f:1 (< 4.5:1)", fn, sn, r)
					}
				}
			}

			ut := toUITheme(tok)
			if ut.Dark != tok.Dark || ut.Background != tok.Surface || ut.Border != tok.OutlineControl {
				t.Errorf("ui.Theme core mapping mismatch for %s", tok.Name)
			}
			if ut.Accent != tok.Primary || ut.AccentText != tok.OnPrimary {
				t.Errorf("ui.Theme accent mapping mismatch for %s", tok.Name)
			}

			pairs := []struct {
				name   string
				fg, bg s.Color
			}{
				{"AccentText/Accent", ut.AccentText, ut.Accent},
				{"AccentText/AccentHover", ut.AccentText, ut.AccentHover},
				{"AccentText/AccentPressed", ut.AccentText, ut.AccentPressed},
				{"OnPrimary/Danger", tok.OnPrimary, tok.Danger},
				{"BadgeAccent", tok.OnPrimaryContainer, compositeOver(tok.PrimaryContainer, tok.SurfaceContainer)},
				{"BadgeSuccess", tok.Success, compositeOver(tok.SuccessContainer, tok.SurfaceContainer)},
				{"BadgeWarn", tok.Warn, compositeOver(tok.WarnContainer, tok.SurfaceContainer)},
				{"BadgeDanger", tok.Danger, compositeOver(tok.DangerContainer, tok.SurfaceContainer)},
				{"BadgeInfo", tok.Info, compositeOver(tok.InfoContainer, tok.SurfaceContainer)},
				{"Faint/PrimaryContainer@Cont", tok.Faint, compositeOver(tok.PrimaryContainer, tok.SurfaceContainer)},
				{"Primary/PrimaryContainer@High", tok.Primary, compositeOver(tok.PrimaryContainer, tok.SurfaceHigh)},
				{"Danger/DangerContainer@High", tok.Danger, compositeOver(tok.DangerContainer, tok.SurfaceHigh)},
				{"Info/InfoContainer@High", tok.Info, compositeOver(tok.InfoContainer, tok.SurfaceHigh)},
				{"TermFG/TermBG", tok.TermFG, tok.TermBG},
				{"TermANSI[8]/TermBG", tok.TermANSI[8], tok.TermBG},
			}
			for _, p := range pairs {
				if r := contrastRatio(p.fg, p.bg); r < 4.5 {
					t.Errorf("%s = %.2f:1 (< 4.5:1)", p.name, r)
				}
			}

			for sn, bg := range map[string]s.Color{
				"Surface":          tok.Surface,
				"SurfaceContainer": tok.SurfaceContainer,
				"SurfaceHigh":      tok.SurfaceHigh,
			} {
				if r := contrastRatio(ut.Border, bg); r < 3.0 {
					t.Errorf("Border on %s = %.2f:1 (< 3.0:1)", sn, r)
				}
			}

			if !tok.Dark {
				if r := contrastRatio(tok.TermBG, tok.TermCursor); r < 4.5 {
					t.Errorf("latte TermBG on TermCursor = %.2f:1 (< 4.5:1)", r)
				}
				for idx := 1; idx <= 7; idx++ {
					if r := contrastRatio(tok.TermANSI[idx], tok.TermBG); r < 4.5 {
						t.Errorf("latte TermANSI[%d] on TermBG = %.2f:1 (< 4.5:1)", idx, r)
					}
				}
			}
		})
	}
}
