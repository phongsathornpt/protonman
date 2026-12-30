//go:build desktop_mygo

package mygoui

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

func relLum(c ui.Color) float64 {
	ch := func(v uint8) float64 {
		s := float64(v) / 255.0
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(c.R) + 0.7152*ch(c.G) + 0.0722*ch(c.B)
}

func contrastRatio(a, b ui.Color) float64 {
	l1, l2 := relLum(a), relLum(b)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func compositeOver(top, base ui.Color) ui.Color {
	a := float64(top.A) / 255.0
	mix := func(t, b uint8) uint8 {
		return uint8(math.Round(float64(t)*a + float64(b)*(1-a)))
	}
	return ui.RGB(mix(top.R, base.R), mix(top.G, base.G), mix(top.B, base.B))
}

func TestThemeContrastAndLobeMappings(t *testing.T) {
	palettes := []CatppuccinTokens{mochaTokens, latteTokens, frappeTokens, macchiatoTokens}
	for _, tok := range palettes {
		t.Run(tok.Name, func(t *testing.T) {
			surfaces := map[string]ui.Color{
				"PageBG":           tok.PageBG,
				"SurfaceLowest":    tok.SurfaceLowest,
				"Surface":          tok.Surface,
				"SurfaceLow":       tok.SurfaceLow,
				"SurfaceContainer": tok.SurfaceContainer,
				"SurfaceHigh":      tok.SurfaceHigh,
				"SurfaceHighest":   tok.SurfaceHighest,
			}
			texts := map[string]ui.Color{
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

			lt := catppuccinToLobeTokens(tok)
			if lt.FillTertiary.A == 255 || lt.FillSecondary.A == 255 || lt.FillQuaternary.A == 255 {
				t.Errorf("Fill* tokens must be translucent overlays, got alphas (%d, %d, %d)",
					lt.FillSecondary.A, lt.FillTertiary.A, lt.FillQuaternary.A)
			}
			if lt.Purple != tok.Primary || lt.PurpleActive != tok.OnPrimaryContainer {
				t.Errorf("Purple tag tokens not mapped to Catppuccin palette")
			}
			if lt.Volcano != tok.Danger || lt.Geekblue != tok.SynFn || lt.Yellow != tok.WarnContainer {
				t.Errorf("code/highlight tokens (Volcano/Geekblue/Yellow) not mapped to Catppuccin palette")
			}
			if lt.TextDisabled != withAlpha(tok.Faint, 0.72) {
				t.Errorf("TextDisabled not mapped to Catppuccin Faint tint")
			}

			tagPairs := []struct {
				name   string
				fg, bg ui.Color
			}{
				{"OnPrimary/Primary", lt.PrimaryForeground, lt.Primary},
				{"OnPrimary/PrimaryHover", lt.PrimaryForeground, lt.PrimaryHover},
				{"OnPrimary/PrimaryActive", lt.PrimaryForeground, lt.PrimaryActive},
				{"OnPrimary/Danger", tok.OnPrimary, tok.Danger},
				{"TagPurple", lt.PurpleActive, compositeOver(lt.PurpleFillTertiary, lt.BgContainer)},
				{"TagSuccess", lt.Success, compositeOver(lt.SuccessFillTertiary, lt.BgContainer)},
				{"TagWarning", lt.Warning, compositeOver(lt.WarningFillTertiary, lt.BgContainer)},
				{"TagError", lt.Error, compositeOver(lt.ErrorFillTertiary, lt.BgContainer)},
				{"TagInfo", lt.Info, compositeOver(lt.InfoFillTertiary, lt.BgContainer)},
				{"TagDefault", lt.Text, compositeOver(lt.FillTertiary, lt.BgContainer)},
				{"Faint/PrimaryContainer@Cont", tok.Faint, compositeOver(tok.PrimaryContainer, tok.SurfaceContainer)},
				{"Primary/PrimaryBgHover@Cont", tok.Primary, compositeOver(lt.PrimaryBgHover, tok.SurfaceContainer)},
				{"Primary/PrimaryContainer@High", tok.Primary, compositeOver(tok.PrimaryContainer, tok.SurfaceHigh)},
				{"Danger/DangerContainer@High", tok.Danger, compositeOver(tok.DangerContainer, tok.SurfaceHigh)},
				{"Info/InfoContainer@High", tok.Info, compositeOver(tok.InfoContainer, tok.SurfaceHigh)},
				{"FG/Yellow@Cont", tok.FG, compositeOver(lt.Yellow, tok.SurfaceContainer)},
				{"Volcano/SurfaceCont", lt.Volcano, tok.SurfaceContainer},
				{"Geekblue/SurfaceCont", lt.Geekblue, tok.SurfaceContainer},
				{"TermFG/TermBG", tok.TermFG, tok.TermBG},
				{"TermANSI[8]/TermBG", tok.TermANSI[8], tok.TermBG},
			}
			for _, p := range tagPairs {
				if r := contrastRatio(p.fg, p.bg); r < 4.5 {
					t.Errorf("%s = %.2f:1 (< 4.5:1)", p.name, r)
				}
			}

			for sn, bg := range map[string]ui.Color{
				"Surface":          tok.Surface,
				"SurfaceContainer": tok.SurfaceContainer,
				"SurfaceHigh":      tok.SurfaceHigh,
			} {
				if r := contrastRatio(lt.Border, bg); r < 3.0 {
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
