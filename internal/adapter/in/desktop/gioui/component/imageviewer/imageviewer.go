//go:build desktop || desktop_gio

// Package imageviewer owns the attachment lightbox presentation: a top file
// bar with zoom controls, a centered image stage, metadata/actions panel, and
// a filmstrip. Application actions and image decoding stay in the shell.
package imageviewer

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
)

type Item struct {
	ID          string
	Name        string
	Path        string
	Width       int
	Height      int
	SizeBytes   int64
	MIME        string
	Format      string
	Source      string
	SessionName string
	Image       paint.ImageOp
	HasImage    bool
}

type Input struct {
	Chrome     uikit.Chrome
	Items      []Item
	Index      int
	Zoom       float64
	Fit        bool
	Rotation   int
	CanRemove  bool
	OnClose    func()
	OnPrev     func()
	OnNext     func()
	OnSelect   func(int)
	OnZoomIn   func()
	OnZoomOut  func()
	OnFit      func()
	OnRotate   func()
	OnOpen     func()
	OnCopyPath func()
	OnRemove   func()
}

type Component struct {
	scrim          widget.Clickable
	closeButton    widget.Clickable
	zoomOutButton  widget.Clickable
	zoomInButton   widget.Clickable
	fitButton      widget.Clickable
	rotateButton   widget.Clickable
	prevButton     widget.Clickable
	nextButton     widget.Clickable
	openButton     widget.Clickable
	copyPathButton widget.Clickable
	removeButton   widget.Clickable
	filmButtons    map[int]*widget.Clickable
}

func New() *Component {
	return &Component{filmButtons: make(map[int]*widget.Clickable)}
}

func (c *Component) filmButton(index int) *widget.Clickable {
	if c.filmButtons == nil {
		c.filmButtons = make(map[int]*widget.Clickable)
	}
	btn := c.filmButtons[index]
	if btn == nil {
		btn = new(widget.Clickable)
		c.filmButtons[index] = btn
	}
	return btn
}

func (c *Component) Layout(gtx layout.Context, input Input) layout.Dimensions {
	if c == nil {
		return layout.Dimensions{}
	}
	if gtx.Constraints.Max.X > 0 && gtx.Constraints.Max.Y > 0 {
		gtx.Constraints.Min = gtx.Constraints.Max
	}
	chrome := input.Chrome
	items := input.Items
	index := input.Index
	if index < 0 {
		index = 0
	}
	if index >= len(items) {
		index = len(items) - 1
	}
	var item Item
	if index >= 0 && index < len(items) {
		item = items[index]
	}

	// Backdrop and pointer-blocking scrim.
	paint.FillShape(gtx.Ops, viewerBackdrop(chrome), clip.Rect{Max: gtx.Constraints.Max}.Op())
	c.scrim.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: gtx.Constraints.Max}
	})

	children := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutTopBar(gtx, chrome, input, item, index, len(items))
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return c.layoutStage(gtx, chrome, input, item, index, len(items))
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return c.layoutInfoPanel(gtx, chrome, input, item)
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return c.layoutFilmstrip(gtx, chrome, input, index)
		}),
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func viewerBackdrop(chrome uikit.Chrome) color.NRGBA {
	if chrome.Colors.Surface.R < 0x80 {
		return color.NRGBA{R: 8, G: 8, B: 16, A: 248}
	}
	return color.NRGBA{R: 18, G: 20, B: 34, A: 242}
}

func (c *Component) layoutTopBar(gtx layout.Context, chrome uikit.Chrome, input Input, item Item, index, count int) layout.Dimensions {
	height := gtx.Dp(58)
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Max.Y = height
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			gtx.Constraints.Min.Y = height
			gtx.Constraints.Max.Y = height
			paint.FillShape(gtx.Ops, chrome.Colors.SurfaceContainer, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, height)}.Op())
			return uikit.Inset{Left: 18, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						size := gtx.Dp(28)
						gtx.Constraints.Min = image.Pt(size, size)
						gtx.Constraints.Max = image.Pt(size, size)
						return chrome.RoundedSurface(gtx, uikit.ShapeMedium, chrome.Colors.PrimaryContainer, func(gtx layout.Context) layout.Dimensions {
							gtx.Constraints.Min = image.Pt(size, size)
							gtx.Constraints.Max = image.Pt(size, size)
							return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								if chrome.ActionIcon == nil {
									return layout.Dimensions{}
								}
								return chrome.ActionIcon(gtx, uikit.IconImage, 15, chrome.Colors.Primary)
							})
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Left: 9, Right: 16}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, defaultString(item.Name, "Image"), uikit.TextLabelMedium, font.Medium, chrome.Colors.OnSurface, 1)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									source := strings.TrimSpace(item.Source)
									if source == "" {
										source = "attachment"
									}
									meta := fmt.Sprintf("Image %d of %d · %s", index+1, count, source)
									return chrome.Label(gtx, meta, unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
								}),
							)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						zoomLabel := fmt.Sprintf("%d%%", int(math.Round(normalizedZoom(input.Zoom)*100)))
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return viewerButton(gtx, chrome, &c.zoomOutButton, "-", "Zoom out", false, true, input.OnZoomOut)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min.X = gtx.Dp(42)
								return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return chrome.Label(gtx, zoomLabel, unit.Sp(11), font.Medium, chrome.Colors.OnSurfaceVariant, 1)
								})
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return viewerButton(gtx, chrome, &c.zoomInButton, "+", "Zoom in", false, true, input.OnZoomIn)
								})
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return viewerButton(gtx, chrome, &c.fitButton, "Fit", "Fit to window", input.Fit, true, input.OnFit)
								})
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return viewerButton(gtx, chrome, &c.rotateButton, "Rotate", "Rotate image", input.Rotation%360 != 0, true, input.OnRotate)
								})
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return uikit.Inset{Left: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return viewerIconButton(gtx, chrome, &c.closeButton, uikit.IconClose, "Close viewer", input.OnClose)
								})
							}),
						)
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			h := max(1, gtx.Dp(1))
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			paint.FillShape(gtx.Ops, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.5), clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, h)}.Op())
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
		}),
	)
}

func (c *Component) layoutStage(gtx layout.Context, chrome uikit.Chrome, input Input, item Item, index, count int) layout.Dimensions {
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
	stageW, stageH := gtx.Constraints.Max.X, gtx.Constraints.Max.Y
	clipStack := clip.Rect{Max: image.Pt(stageW, stageH)}.Push(gtx.Ops)
	defer clipStack.Pop()
	return layout.Stack{Alignment: layout.Center}.Layout(gtx,
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			return c.layoutStageImage(gtx, chrome, input, item, stageW, stageH)
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			if count <= 1 {
				return layout.Dimensions{Size: image.Pt(stageW, stageH)}
			}
			gtx.Constraints.Min = image.Pt(stageW, stageH)
			gtx.Constraints.Max = image.Pt(stageW, stageH)
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if index <= 0 {
						return layout.Dimensions{Size: image.Pt(gtx.Dp(44), gtx.Dp(44))}
					}
					return uikit.Inset{Left: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return viewerNavButton(gtx, chrome, &c.prevButton, uikit.IconChevronLeft, "Previous image", input.OnPrev)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{Size: image.Pt(44, 44)}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if index+1 >= count {
						return layout.Dimensions{Size: image.Pt(gtx.Dp(44), gtx.Dp(44))}
					}
					return uikit.Inset{Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return viewerNavButton(gtx, chrome, &c.nextButton, uikit.IconChevronRight, "Next image", input.OnNext)
					})
				}),
			)
		}),
	)
}

func f32AffineRotate(center image.Point, radians float32) f32.Affine2D {
	return f32.Affine2D{}.Rotate(f32.Pt(float32(center.X), float32(center.Y)), radians)
}

func (c *Component) layoutStageImage(gtx layout.Context, chrome uikit.Chrome, input Input, item Item, stageW, stageH int) layout.Dimensions {
	paddingX := gtx.Dp(60)
	paddingY := gtx.Dp(36)
	availW := max(120, stageW-paddingX*2)
	availH := max(120, stageH-paddingY*2)
	aspect := 16.0 / 10.0
	if item.Width > 0 && item.Height > 0 {
		aspect = float64(item.Width) / float64(item.Height)
	}
	fitW := float64(availW)
	fitH := fitW / aspect
	if fitH > float64(availH) {
		fitH = float64(availH)
		fitW = fitH * aspect
	}
	scale := 1.0
	if !input.Fit {
		scale = normalizedZoom(input.Zoom)
	}
	frameW := min(stageW, max(80, int(fitW*scale)))
	frameH := min(stageH, max(60, int(fitH*scale)))
	if frameW <= 0 || frameH <= 0 {
		return layout.Dimensions{}
	}
	radius := gtx.Dp(12)
	return chrome.BorderSurface(gtx, uikit.ShapeLarge, color.NRGBA{R: 16, G: 16, B: 16, A: 255}, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.55), 1, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(frameW, frameH)
		gtx.Constraints.Max = image.Pt(frameW, frameH)
		stack := clip.RRect{Rect: image.Rect(0, 0, frameW, frameH), NE: radius, NW: radius, SE: radius, SW: radius}.Push(gtx.Ops)
		defer stack.Pop()
		paint.Fill(gtx.Ops, color.NRGBA{R: 16, G: 16, B: 16, A: 255})
		if !item.HasImage {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return chrome.Label(gtx, defaultString(item.Name, "Image preview unavailable"), uikit.TextLabelMedium, font.Normal, chrome.Colors.OnSurfaceVariant, 2)
			})
		}
		rotation := input.Rotation % 360
		if rotation < 0 {
			rotation += 360
		}
		imageLayout := func(gtx layout.Context) layout.Dimensions {
			if rotation == 0 {
				return widget.Image{Src: item.Image, Fit: widget.Contain, Position: layout.Center}.Layout(gtx)
			}
			center := image.Pt(frameW/2, frameH/2)
			t := op.Affine(f32AffineRotate(center, float32(rotation)*math.Pi/180)).Push(gtx.Ops)
			defer t.Pop()
			return widget.Image{Src: item.Image, Fit: widget.Contain, Position: layout.Center}.Layout(gtx)
		}
		tagText := defaultString(item.Name, "Image")
		if item.Width > 0 && item.Height > 0 {
			tagText += " · " + dimensionsLabel(item)
		}
		return layout.Stack{Alignment: layout.NW}.Layout(gtx,
			layout.Stacked(imageLayout),
			layout.Stacked(func(gtx layout.Context) layout.Dimensions {
				return uikit.Inset{Top: 10, Left: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return chrome.RoundedSurface(gtx, uikit.ShapeMedium, color.NRGBA{R: 0, G: 0, B: 0, A: 150}, func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 3, Bottom: 3, Left: 7, Right: 7}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, tagText, unit.Sp(10), font.Normal, color.NRGBA{R: 255, G: 255, B: 255, A: 255}, 1)
						})
					})
				})
			}),
		)
	})
}

func (c *Component) layoutInfoPanel(gtx layout.Context, chrome uikit.Chrome, input Input, item Item) layout.Dimensions {
	width := gtx.Dp(280)
	gtx.Constraints.Min.X = width
	gtx.Constraints.Max.X = width
	gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
	panelBg := chrome.Colors.SurfaceContainer
	paint.FillShape(gtx.Ops, panelBg, clip.Rect{Max: image.Pt(width, gtx.Constraints.Max.Y)}.Op())
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 16, Bottom: 8, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return sectionTitle(gtx, chrome, "IMAGE DETAILS")
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.BorderSurface(gtx, uikit.ShapeLarge, uikit.WithAlpha(chrome.Colors.SurfaceContainerHigh, 0.65), uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.55), 1, func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min.X = gtx.Constraints.Max.X
								rows := []layout.FlexChild{
									metaRow(gtx, chrome, "File name", defaultString(item.Name, "—"), true),
									metaRow(gtx, chrome, "Dimensions", dimensionsLabel(item), false),
									metaRow(gtx, chrome, "Size", sizeLabel(item.SizeBytes), false),
									metaRow(gtx, chrome, "Format", defaultString(item.Format, "—"), false),
									metaRow(gtx, chrome, "Source", defaultString(item.Source, "—"), false),
									metaRow(gtx, chrome, "Session", defaultString(item.SessionName, "—"), false),
								}
								return uikit.Inset{Top: 8, Bottom: 8, Left: 12, Right: 12}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
								})
							})
						})
					}),
				)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return uikit.Inset{Top: 2, Bottom: 8, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions { return sectionTitle(gtx, chrome, "PATH") }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return chrome.BorderSurface(gtx, uikit.ShapeLarge, uikit.WithAlpha(chrome.Colors.SurfaceContainerHigh, 0.65), uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.55), 1, func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min.X = gtx.Constraints.Max.X
								path := defaultString(item.Path, "—")
								return uikit.Inset{Top: 10, Bottom: 10, Left: 11, Right: 11}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									return monoText(gtx, chrome, path, unit.Sp(11), chrome.Colors.OnSurfaceVariant, 3)
								})
							})
						})
					}),
				)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(0, gtx.Constraints.Min.Y)}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			hasPath := strings.TrimSpace(item.Path) != ""
			return uikit.Inset{Top: 8, Bottom: 14, Left: 14, Right: 14}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return viewerActionButton(gtx, chrome, &c.openButton, "Open in system viewer", "Open in system viewer", hasPath, input.OnOpen)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return viewerActionButton(gtx, chrome, &c.copyPathButton, "Copy image path", "Copy image path", hasPath, input.OnCopyPath)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return viewerActionButton(gtx, chrome, &c.removeButton, "Remove from prompt", "Remove from prompt", input.CanRemove && input.OnRemove != nil, input.OnRemove)
						})
					}),
				)
			})
		}),
	)
}

func (c *Component) layoutFilmstrip(gtx layout.Context, chrome uikit.Chrome, input Input, index int) layout.Dimensions {
	height := gtx.Dp(94)
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Max.Y = height
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			h := max(1, gtx.Dp(1))
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			paint.FillShape(gtx.Ops, uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.5), clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, h)}.Op())
			return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, h)}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
			gtx.Constraints.Min.Y = height - gtx.Dp(1)
			gtx.Constraints.Max.Y = height - gtx.Dp(1)
			paint.FillShape(gtx.Ops, chrome.Colors.SurfaceContainer, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, gtx.Constraints.Max.Y)}.Op())
			return uikit.Inset{Top: 12, Bottom: 12, Left: 20, Right: 20}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				children := make([]layout.FlexChild, 0, len(input.Items)+1)
				for itemIndex := range input.Items {
					itemIndex := itemIndex
					item := input.Items[itemIndex]
					btn := c.filmButton(itemIndex)
					if btn.Clicked(gtx) && input.OnSelect != nil {
						input.OnSelect(itemIndex)
					}
					active := itemIndex == index
					children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return uikit.Inset{Right: 10}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								gtx.Constraints.Min = image.Pt(gtx.Dp(112), gtx.Dp(68))
								gtx.Constraints.Max = gtx.Constraints.Min
								return c.layoutFilmItem(gtx, chrome, item, active)
							})
						})
					}))
				}
				children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{Size: image.Pt(gtx.Constraints.Min.X, 0)}
				}))
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical, Alignment: layout.End}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "← → to switch images", unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return chrome.Label(gtx, "Esc to close viewer", unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
						}),
					)
				}))
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
			})
		}),
	)
}

func (c *Component) layoutFilmItem(gtx layout.Context, chrome uikit.Chrome, item Item, active bool) layout.Dimensions {
	width, height := gtx.Constraints.Max.X, gtx.Constraints.Max.Y
	radius := gtx.Dp(9)
	border := uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.6)
	widthDp := unit.Dp(1)
	if active {
		border = chrome.Colors.Primary
		widthDp = 2
	}
	dims := chrome.BorderSurface(gtx, uikit.ShapeMedium, chrome.Colors.SurfaceContainerHigh, border, int(widthDp), func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(width, height)
		gtx.Constraints.Max = gtx.Constraints.Min
		stack := clip.RRect{Rect: image.Rect(0, 0, width, height), NE: radius, NW: radius, SE: radius, SW: radius}.Push(gtx.Ops)
		defer stack.Pop()
		if item.HasImage {
			widget.Image{Src: item.Image, Fit: widget.Contain, Position: layout.Center}.Layout(gtx)
		} else {
			paint.Fill(gtx.Ops, chrome.Colors.SurfaceContainerHigh)
			layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return monoText(gtx, chrome, firstRunes(defaultString(item.Name, "image"), 10), unit.Sp(10), chrome.Colors.Primary, 1)
			})
		}
		return layout.Dimensions{Size: image.Pt(width, height)}
	})
	_ = dims
	return dims
}

func viewerButton(gtx layout.Context, chrome uikit.Chrome, btn *widget.Clickable, label, description string, active, enabled bool, action func()) layout.Dimensions {
	if enabled && btn.Clicked(gtx) && action != nil {
		action()
	}
	gtx = enabledGtx(gtx, enabled)
	height := gtx.Dp(30)
	gtx.Constraints.Min.Y = height
	bg := uikit.WithAlpha(chrome.Colors.SurfaceContainerHigh, 0.6)
	fg := chrome.Colors.OnSurface
	border := uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.55)
	if active {
		bg = chrome.Colors.PrimaryContainer
		fg = chrome.Colors.OnPrimaryContainer
		border = uikit.WithAlpha(chrome.Colors.Primary, 0.65)
	}
	if !enabled {
		fg = chrome.Colors.Outline
	}
	semantic.Button.Add(gtx.Ops)
	semantic.EnabledOp(enabled).Add(gtx.Ops)
	semantic.DescriptionOp(description).Add(gtx.Ops)
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = height
		minX := gtx.Dp(30)
		if len([]rune(label)) > 1 {
			minX = gtx.Dp(44)
		}
		if gtx.Constraints.Min.X < minX {
			gtx.Constraints.Min.X = minX
		}
		return chrome.BorderSurface(gtx, uikit.ShapeMedium, bg, border, 1, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = height
			return uikit.Inset{Left: 9, Right: 9}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, label, unit.Sp(11), font.Medium, fg, 1)
				})
			})
		})
	})
}

func viewerIconButton(gtx layout.Context, chrome uikit.Chrome, btn *widget.Clickable, icon uikit.Icon, description string, action func()) layout.Dimensions {
	if btn.Clicked(gtx) && action != nil {
		action()
	}
	size := gtx.Dp(30)
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = image.Pt(size, size)
	bg := uikit.WithAlpha(chrome.Colors.SurfaceContainerHigh, 0.6)
	border := uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.55)
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp(description).Add(gtx.Ops)
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(size, size)
		gtx.Constraints.Max = image.Pt(size, size)
		return chrome.BorderSurface(gtx, uikit.ShapeMedium, bg, border, 1, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if chrome.ActionIcon == nil {
					return layout.Dimensions{}
				}
				return chrome.ActionIcon(gtx, icon, 14, chrome.Colors.OnSurface)
			})
		})
	})
}

func viewerActionButton(gtx layout.Context, chrome uikit.Chrome, btn *widget.Clickable, label, description string, enabled bool, action func()) layout.Dimensions {
	if enabled && btn.Clicked(gtx) && action != nil {
		action()
	}
	gtx = enabledGtx(gtx, enabled)
	height := gtx.Dp(32)
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	fg := chrome.Colors.OnSurface
	bg := uikit.WithAlpha(chrome.Colors.SurfaceContainerHigh, 0.65)
	border := uikit.WithAlpha(chrome.Colors.OutlineVariant, 0.55)
	if !enabled {
		fg = chrome.Colors.Outline
	}
	semantic.Button.Add(gtx.Ops)
	semantic.EnabledOp(enabled).Add(gtx.Ops)
	semantic.DescriptionOp(description).Add(gtx.Ops)
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = height
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return chrome.BorderSurface(gtx, uikit.ShapeMedium, bg, border, 1, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = height
			return uikit.Inset{Left: 10, Right: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						return chrome.Label(gtx, label, unit.Sp(11), font.Medium, fg, 1)
					}),
				)
			})
		})
	})
}

func viewerNavButton(gtx layout.Context, chrome uikit.Chrome, btn *widget.Clickable, icon uikit.Icon, description string, action func()) layout.Dimensions {
	_ = icon
	if btn.Clicked(gtx) && action != nil {
		action()
	}
	size := gtx.Dp(36)
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = image.Pt(size, size)
	semantic.Button.Add(gtx.Ops)
	semantic.DescriptionOp(description).Add(gtx.Ops)
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(size, size)
		gtx.Constraints.Max = image.Pt(size, size)
		return chrome.RoundedSurface(gtx, uikit.ShapeFull, uikit.WithAlpha(chrome.Colors.SurfaceContainerHigh, 0.86), func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				if chrome.ActionIcon == nil {
					return layout.Dimensions{}
				}
				return chrome.ActionIcon(gtx, icon, 16, chrome.Colors.OnSurface)
				// icon is resolved by the host's ActionIcon implementation.
			})
		})
	})
}

func sectionTitle(gtx layout.Context, chrome uikit.Chrome, title string) layout.Dimensions {
	return chrome.Label(gtx, title, unit.Sp(11), font.SemiBold, chrome.Colors.OnSurfaceVariant, 1)
}

func metaRow(gtx layout.Context, chrome uikit.Chrome, label, value string, mono bool) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		if gtx.Constraints.Max.X > 0 {
			gtx.Constraints.Min.X = gtx.Constraints.Max.X
		}
		return uikit.Inset{Top: 3, Bottom: 3}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if gtx.Constraints.Max.X > 0 {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
			}
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return chrome.Label(gtx, label, unit.Sp(11), font.Normal, chrome.Colors.OnSurfaceVariant, 1)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if mono {
						gtx.Constraints.Max.X = gtx.Dp(150)
						return monoText(gtx, chrome, value, unit.Sp(11), chrome.Colors.OnSurface, 1)
					}
					return chrome.Label(gtx, value, unit.Sp(11), font.Medium, chrome.Colors.OnSurface, 1)
				}),
			)
		})
	})
}

func monoText(gtx layout.Context, chrome uikit.Chrome, value string, size unit.Sp, tint color.NRGBA, maxLines int) layout.Dimensions {
	macro := op.Record(gtx.Ops)
	paint.ColorOp{Color: tint}.Add(gtx.Ops)
	face := font.Font{Weight: font.Normal}
	if chrome.MonoFont != nil {
		face = chrome.MonoFont(font.Normal)
	}
	shaper := chrome.Material.Shaper
	return widget.Label{MaxLines: maxLines}.Layout(gtx, shaper, face, size, value, macro.Stop())
}

func enabledGtx(gtx layout.Context, enabled bool) layout.Context {
	if !enabled {
		return gtx.Disabled()
	}
	return gtx
}

func normalizedZoom(zoom float64) float64 {
	if zoom <= 0 || math.IsNaN(zoom) {
		return 1
	}
	return math.Max(0.25, math.Min(4, zoom))
}

func dimensionsLabel(item Item) string {
	if item.Width <= 0 || item.Height <= 0 {
		return "—"
	}
	return fmt.Sprintf("%d × %d", item.Width, item.Height)
}

func sizeLabel(size int64) string {
	if size <= 0 {
		return "—"
	}
	if size < 1024 {
		return fmt.Sprintf("%d B", size)
	}
	return fmt.Sprintf("%d KB", int64(math.Round(float64(size)/1024)))
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func firstRunes(value string, maxRunes int) string {
	runes := []rune(value)
	if len(runes) <= maxRunes {
		return value
	}
	return string(runes[:maxRunes]) + "…"
}
