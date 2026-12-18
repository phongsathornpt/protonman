//go:build desktop || desktop_gio

package shell

import (
	"fmt"
	"image"
	"image/color"
	"path/filepath"
	"strconv"
	"strings"

	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/x/richtext"

	conversationcomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/conversation"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

const defaultEditorPaneWidth unit.Dp = 608

type editorDocument struct {
	Path     string
	Name     string
	Lang     string
	Language string
	Content  string
}

func editorLangForPath(path string) (lang, label string) {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	switch ext {
	case "go":
		return "go", "Go"
	case "dart":
		return "dart", "Dart"
	case "js", "jsx", "mjs":
		return "js", "JavaScript"
	case "ts", "tsx":
		return "ts", "TypeScript"
	case "py":
		return "py", "Python"
	case "rs":
		return "rust", "Rust"
	case "md", "markdown":
		return "md", "Markdown"
	case "json":
		return "json", "JSON"
	case "yaml", "yml":
		return "yaml", "YAML"
	default:
		return "txt", "Plain Text"
	}
}

func makeEditorDocument(path, content string) editorDocument {
	path = strings.TrimSpace(path)
	name := filepath.Base(path)
	if name == "" || name == "." || name == "/" {
		name = path
	}
	lang, label := editorLangForPath(path)
	return editorDocument{Path: path, Name: name, Lang: lang, Language: label, Content: strings.TrimRight(content, "\n")}
}

func looksLikeEditorPath(target string) bool {
	target = strings.TrimSpace(target)
	if target == "" || strings.ContainsAny(target, " \t\n") || strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
		return false
	}
	base := filepath.Base(target)
	if base == "." || base == "/" || base == "" {
		return false
	}
	return strings.Contains(base, ".")
}

func (s *Shell) editorDocuments(session desktopstate.SessionState) []editorDocument {
	byPath := make(map[string]int)
	docs := make([]editorDocument, 0, 2)
	for _, item := range session.Timeline {
		if item.Kind != desktopstate.TimelineTool {
			continue
		}
		_, target := splitToolAction(item.Title)
		if !looksLikeEditorPath(target) {
			continue
		}
		content := strings.TrimSpace(item.Text)
		if content == "" {
			continue
		}
		doc := makeEditorDocument(target, content)
		if index, ok := byPath[doc.Path]; ok {
			docs[index] = doc
			continue
		}
		byPath[doc.Path] = len(docs)
		docs = append(docs, doc)
	}
	if len(docs) == 0 {
		title := strings.TrimSpace(session.Title)
		if title == "" {
			title = "Session"
		}
		workspace := strings.TrimSpace(session.Workspace)
		if workspace == "" {
			workspace = "unassigned"
		}
		goal := strings.TrimSpace(session.Context.Goal)
		if goal == "" {
			goal = "No active goal"
		}
		model := strings.TrimSpace(session.Runtime.Model)
		if model == "" {
			model = "default"
		}
		content := fmt.Sprintf("# %s\n\nproject: %s\nworkspace: %s\nmodel: %s\ngoal: %s", title, session.ProjectID, workspace, model, goal)
		docs = append(docs, makeEditorDocument("session.md", content))
	}
	if len(docs) > 2 {
		docs = docs[len(docs)-2:]
	}
	return docs
}

func (s *Shell) editorTabButton(path string) *widget.Clickable {
	if s.editorTabButtons == nil {
		s.editorTabButtons = make(map[string]*widget.Clickable)
	}
	btn := s.editorTabButtons[path]
	if btn == nil {
		if len(s.editorTabButtons) > 128 {
			clear(s.editorTabButtons)
		}
		btn = new(widget.Clickable)
		s.editorTabButtons[path] = btn
	}
	return btn
}

func (s *Shell) layoutEditorPane(gtx layout.Context, session desktopstate.SessionState, _ controller.Snapshot, compact bool) layout.Dimensions {
	return s.layoutEditorPaneContent(gtx, session)
}

func (s *Shell) layoutEditorPaneFixed(gtx layout.Context, session desktopstate.SessionState, _ controller.Snapshot, width unit.Dp) layout.Dimensions {
	if width <= 0 {
		width = defaultEditorPaneWidth
	}
	width = clampPaneWidth(width, uikit.InspectorMinWidth, uikit.InspectorMaxWidth)
	w := gtx.Dp(width)
	gtx.Constraints.Min.X = w
	gtx.Constraints.Max.X = w
	return s.layoutEditorPaneContent(gtx, session)
}

func (s *Shell) layoutEditorPaneContent(gtx layout.Context, session desktopstate.SessionState) layout.Dimensions {
	docs := s.editorDocuments(session)
	if len(docs) == 0 {
		return layout.Dimensions{}
	}
	activeIndex := 0
	if s.editorActivePath != "" {
		found := false
		for i, doc := range docs {
			if doc.Path == s.editorActivePath {
				activeIndex, found = i, true
				break
			}
		}
		if !found {
			s.editorActivePath = ""
		}
	}
	if s.editorActivePath == "" {
		activeIndex = 0
		s.editorActivePath = docs[0].Path
	}
	active := docs[activeIndex]
	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutEditorTabs(gtx, docs, activeIndex)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutEditorBreadcrumbs(gtx, active.Path)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, s.theme.Colors.SurfaceContainerLowest, clip.Rect{Max: gtx.Constraints.Max}.Op())
			return s.layoutEditorCode(gtx, active)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return s.layoutEditorStatusBar(gtx, active)
		}),
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (s *Shell) layoutEditorTabs(gtx layout.Context, docs []editorDocument, activeIndex int) layout.Dimensions {
	height := gtx.Dp(36)
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Max.Y = height
	paint.FillShape(gtx.Ops, s.theme.Colors.Surface, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, height)}.Op())
	children := make([]layout.FlexChild, 0, len(docs)+1)
	for i, doc := range docs {
		index, doc := i, doc
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			btn := s.editorTabButton(doc.Path)
			if btn.Clicked(gtx) {
				s.editorActivePath = doc.Path
				s.editorCodeList.Position = layout.Position{}
			}
			active := index == activeIndex
			bg := color.NRGBA{}
			fg := s.theme.Colors.OnSurfaceVariant
			if active {
				bg = s.theme.Colors.SurfaceDim
				fg = s.theme.Colors.OnSurface
			} else if btn.Hovered() || btn.Pressed() {
				bg = s.theme.Colors.SurfaceContainerLow
				fg = s.theme.Colors.OnSurface
			}
			semantic.Button.Add(gtx.Ops)
			semantic.SelectedOp(active).Add(gtx.Ops)
			semantic.DescriptionOp("Editor tab " + doc.Name).Add(gtx.Ops)
			return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.Y = height
				return s.roundedSurface(gtx, shapeNone, bg, func(gtx layout.Context) layout.Dimensions {
					dims := uikit.Inset{Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return centerRowVertically(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									size := gtx.Dp(7)
									gtx.Constraints.Min = image.Pt(size, size)
									gtx.Constraints.Max = image.Pt(size, size)
									return s.roundedSurface(gtx, shapeFull, s.theme.Colors.Primary, func(gtx layout.Context) layout.Dimensions {
										return layout.Dimensions{Size: image.Pt(size, size)}
									})
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return uikit.Inset{Left: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return s.layoutLabel(gtx, doc.Name, textLabelSmall, font.Medium, fg, 1)
									})
								}),
							)
						})
					})
					if active {
						paint.FillShape(gtx.Ops, s.theme.Colors.Primary, clip.Rect{
							Min: image.Pt(0, dims.Size.Y-max(1, gtx.Dp(1))),
							Max: image.Pt(dims.Size.X, dims.Size.Y),
						}.Op())
					}
					paint.FillShape(gtx.Ops, uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.8), clip.Rect{
						Min: image.Pt(dims.Size.X-max(1, gtx.Dp(1)), 0),
						Max: image.Pt(dims.Size.X, dims.Size.Y),
					}.Op())
					return dims
				})
			})
		}))
	}
	children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
		divider := max(1, gtx.Dp(1))
		paint.FillShape(gtx.Ops, uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.72), clip.Rect{
			Min: image.Pt(0, height-divider),
			Max: image.Pt(gtx.Constraints.Max.X, height),
		}.Op())
		return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, height)}
	}))
	return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, children...)
}

func (s *Shell) layoutEditorBreadcrumbs(gtx layout.Context, path string) layout.Dimensions {
	height := gtx.Dp(32)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = height
			gtx.Constraints.Max.Y = height
			paint.FillShape(gtx.Ops, s.theme.Colors.Surface, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, height)}.Op())
			normalized := strings.ReplaceAll(strings.TrimSpace(path), "\\", "/")
			segments := make([]string, 0, 6)
			for _, segment := range strings.Split(normalized, "/") {
				if segment != "" && segment != "." {
					segments = append(segments, segment)
				}
			}
			if len(segments) > 5 {
				segments = append([]string{"…"}, segments[len(segments)-4:]...)
			}
			if len(segments) == 0 {
				segments = []string{"file"}
			}
			children := make([]layout.FlexChild, 0, len(segments)*2)
			for i, segment := range segments {
				index, segment := i, segment
				if index > 0 {
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 7, Right: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return s.layoutLabel(gtx, "›", textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
						})
					}))
				}
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					weight := font.Normal
					tint := s.theme.Colors.OnSurfaceVariant
					if index == len(segments)-1 {
						weight = font.Medium
						tint = s.theme.Colors.OnSurface
					}
					return s.layoutLabel(gtx, segment, textLabelSmall, weight, tint, 1)
				}))
			}
			return uikit.Inset{Left: 18, Right: 18}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return centerRowVertically(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			divider := max(1, gtx.Dp(1))
			paint.FillShape(gtx.Ops, uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.55), clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, divider)}.Op())
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, divider)}
		}),
	)
}

func (s *Shell) editorLineSpans(line, lang string) []richtext.SpanStyle {
	tokens := conversationcomponent.TokenizeLine(line, lang)
	face := s.theme.MonoFont(font.Normal)
	spans := make([]richtext.SpanStyle, 0, len(tokens))
	for _, token := range tokens {
		var tint color.NRGBA
		switch token.Type {
		case conversationcomponent.TokenKeyword:
			tint = s.theme.Colors.Primary
		case conversationcomponent.TokenTypeIdent:
			tint = s.theme.Colors.Secondary
		case conversationcomponent.TokenString:
			tint = s.theme.Colors.Strength
		case conversationcomponent.TokenComment:
			tint = s.theme.Colors.OnSurfaceVariant
		case conversationcomponent.TokenNumber:
			tint = s.theme.Colors.Agility
		case conversationcomponent.TokenOperator:
			tint = s.theme.Colors.OnSurfaceVariant
		default:
			tint = s.theme.Colors.OnSurface
		}
		spans = append(spans, richtext.SpanStyle{Font: face, Size: textBodySmall, Color: tint, Content: token.Text})
	}
	if len(spans) == 0 {
		spans = append(spans, richtext.SpanStyle{Font: face, Size: textBodySmall, Color: s.theme.Colors.OnSurface, Content: " "})
	}
	return spans
}

func (s *Shell) layoutEditorCode(gtx layout.Context, doc editorDocument) layout.Dimensions {
	lines := strings.Split(doc.Content, "\n")
	highlightLine := -1
	for i, line := range lines {
		if strings.Contains(line, "scope: 'conversation'") || strings.Contains(line, "scope: \"conversation\"") {
			highlightLine = i
			break
		}
	}
	if highlightLine < 0 {
		highlightLine = min(17, len(lines)-1)
	}
	return s.editorCodeList.Layout(gtx, len(lines), func(gtx layout.Context, index int) layout.Dimensions {
		lineHeight := gtx.Dp(21)
		gtx.Constraints.Min.Y = lineHeight
		gtx.Constraints.Max.Y = lineHeight
		if index == highlightLine {
			paint.FillShape(gtx.Ops, uikit.WithAlpha(s.theme.Colors.Primary, 0.12), clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, lineHeight)}.Op())
		}
		number := strconv.Itoa(index + 12)
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				width := gtx.Dp(44)
				gtx.Constraints.Min.X = width
				gtx.Constraints.Max.X = width
				return uikit.Inset{Left: 4, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Spacing: layout.SpaceEnd}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return s.layoutMonoLabel(gtx, number, unit.Sp(11), font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
						}),
					)
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				clipRect := clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, lineHeight)}.Push(gtx.Ops)
				defer clipRect.Pop()
				rich := richtext.Text(nil, s.theme.Material.Shaper, s.editorLineSpans(lines[index], doc.Lang)...)
				rich.LineHeight = unit.Sp(21)
				rich.LineHeightScale = 1
				dims := rich.Layout(gtx)
				return layout.Dimensions{Size: image.Pt(dims.Size.X, lineHeight)}
			}),
		)
	})
}

func (s *Shell) layoutEditorStatusBar(gtx layout.Context, doc editorDocument) layout.Dimensions {
	height := gtx.Dp(24)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			divider := max(1, gtx.Dp(1))
			paint.FillShape(gtx.Ops, uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.6), clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, divider)}.Op())
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, divider)}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = height
			gtx.Constraints.Max.Y = height
			paint.FillShape(gtx.Ops, s.theme.Colors.Surface, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, height)}.Op())
			return uikit.Inset{Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return centerRowVertically(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Spacing: layout.SpaceEnd}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return s.layoutLabel(gtx, "Ln 18, Col 13", unit.Sp(11), font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, "UTF-8", unit.Sp(11), font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return uikit.Inset{Left: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, doc.Language, unit.Sp(11), font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
							})
						}),
					)
				})
			})
		}),
	)
}
