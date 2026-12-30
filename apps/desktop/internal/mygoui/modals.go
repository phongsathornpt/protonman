//go:build desktop_mygo

package mygoui

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/lobehub/lobe-mygo/pkg/motion"
	"github.com/lobehub/lobe-mygo/pkg/theme"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

func renderModals(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	if !st.modalOpen {
		return
	}
	tk := theme.TokensOf(c)

	width := float32(980)
	height := float32(720)
	switch st.modal {
	case "image":
		width = 900
		height = 680
	case "project":
		width = 680
		height = 640
	case "remote-picker":
		width = 600
		height = 480
	}

	wasOpen := st.modalOpen
	ui.DialogBase(c, &st.modalOpen, func(backdrop, panel ui.Element) {
		backdrop.Background(tok.Scrim).Padding(20).AlignItems(ui.Center).Justify(ui.Center).Transition(motion.Backdrop())
		panel.
			Width(width).MaxWidthPercent(100).
			Height(height).MaxHeightPercent(100).
			Background(tok.Surface).
			Border(1, tok.Outline).
			Radius(radiusLG).
			Clip().
			Transition(motion.Modal())
		if tk != nil {
			tk.Elevate(panel, theme.BoxShadow)
		}
		panel.Children(func() {
			switch st.modal {
			case "settings":
				renderSettingsModal(c, st, tok)
			case "image":
				renderImageViewerModal(c, st, tok)
			case "project":
				renderProjectModal(c, st, tok)
			case "remote-picker":
				renderRemotePickerModal(c, st, tok)
			}
		})
	})

	// Refuse outside-click / Escape dismissal when Settings has unsaved changes.
	if wasOpen && !st.modalOpen {
		if st.modal == "settings" && st.settingsDirty {
			st.modalOpen = true
			st.settingsPendingNav = "__close__"
			st.settingsDirtyBar = true
		} else {
			st.modal = ""
		}
	}
}

func rotateImage(src image.Image, deg int) image.Image {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	switch ((deg % 360) + 360) % 360 {
	case 90:
		dst := image.NewRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(h-1-y, x, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	case 180:
		dst := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(w-1-x, h-1-y, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	case 270:
		dst := image.NewRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(y, w-1-x, src.At(b.Min.X+x, b.Min.Y+y))
			}
		}
		return dst
	default:
		return src
	}
}

func loadViewerBitmap(st *appStore, id, path string, rot int) (ui.ImageSource, float32, float32) {
	normRot := ((rot % 360) + 360) % 360
	key := fmt.Sprintf("%s:%d", id, normRot)
	st.mu.Lock()
	if cached, ok := st.imageCache[key]; ok {
		st.mu.Unlock()
		return cached.src, cached.w, cached.h
	}
	st.mu.Unlock()
	if path == "" {
		return nil, 0, 0
	}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return nil, 0, 0
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		if decoded, dErr := ui.DecodeImage(raw); dErr == nil {
			w, h := ui.ImageSize(decoded)
			return decoded, w, h
		}
		return nil, 0, 0
	}
	rotated := rotateImage(img, normRot)
	bmp := ui.NewBitmap(rotated)
	b := rotated.Bounds()
	w, h := float32(b.Dx()), float32(b.Dy())
	st.mu.Lock()
	if len(st.imageCache) > 24 {
		clear(st.imageCache)
	}
	st.imageCache[key] = cachedBitmap{src: bmp, w: w, h: h}
	st.mu.Unlock()
	return bmp, w, h
}

func renderImageViewerModal(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	zoom := st.imageZoom
	rot := st.imageRotate
	id := st.imageID
	vm := st.vm

	var imgSrc ui.ImageSource
	var imgW, imgH float32
	title := "Image preview"
	if vm.ImageViewer != nil {
		title = model.NonEmpty(vm.ImageViewer.Name, title)
	}
	if st.ctrl != nil && id != "" {
		if att, ok := desktopview.FindAttachmentInSnapshot(st.ctrl.Snapshot(), id); ok {
			title = model.NonEmpty(att.Name, title)
			imgSrc, imgW, imgH = loadViewerBitmap(st, id, att.Path, rot)
		}
	}

	ui.Column(c).Fill().Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(12, 16).BorderWidth(0, 0, 1, 0).BorderColor(tok.BorderSubtle).Shrink(0).Children(func() {
			ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(tok.FG).NoWrap()
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				pillButton(c, tok, "-", false, func() {
					st.imageZoom = max(25, st.imageZoom-25)
				})
				ui.Textf(c, "%d%%", zoom).FontSize(11.5).TextColor(tok.Muted)
				pillButton(c, tok, "+", false, func() {
					st.imageZoom = min(400, st.imageZoom+25)
				})
				pillButton(c, tok, fmt.Sprintf("Rotate %d°", rot), false, func() {
					st.imageRotate = (st.imageRotate + 90) % 360
				})
				if zoom != 100 || rot != 0 {
					pillButton(c, tok, "Reset", false, func() {
						st.imageZoom = 100
						st.imageRotate = 0
					})
				}
				kbdCap(c, "Esc")
				ghostIconBtn(c, "i-close", "Close image viewer", func() { st.closeModal(true) })
			})
		})
		scroll := ui.ScrollBoth(c).Grow(1).FillWidth().Background(tok.SurfaceLowest).Padding(16)
		sb := scroll.Bounds()
		scroll.Children(func() {
			inner := ui.Column(c).Center()
			if sb.W > 32 {
				inner.MinWidth(sb.W - 32)
			}
			if sb.H > 32 {
				inner.MinHeight(sb.H - 32)
			}
			inner.Children(func() {
				if imgSrc != nil {
					scale := float32(zoom) / 100.0
					if imgW > 0 && imgH > 0 {
						ui.Image(c, imgSrc).Size(imgW*scale, imgH*scale).Shrink(0)
					} else {
						ui.Image(c, imgSrc).MaxWidthPercent(100).MaxHeightPercent(100)
					}
				} else {
					ui.Text(c, "Preview unavailable").FontSize(13).TextColor(tok.Faint)
				}
			})
		})
	})
}

func renderRemotePickerModal(c *ui.Context, st *appStore, tok CatppuccinTokens) {
	rp := st.remotePicker
	ui.Column(c).Fill().Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(14, 18).BorderWidth(0, 0, 1, 0).BorderColor(tok.BorderSubtle).Shrink(0).Children(func() {
			ui.Text(c, "Browse remote directory").FontSize(14).FontWeight(600).TextColor(tok.FG)
			ui.Row(c).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				kbdCap(c, "Esc")
				ghostIconBtn(c, "i-close", "Close remote picker", func() { st.closeModal(true) })
			})
		})
		if st.remotePickerErr != "" {
			feedback.Alert(c, st.remotePickerErr, feedback.AlertProps{Type: feedback.Error, Variant: feedback.Soft}).Margin(12, 16, 0, 16)
		}
		layout.ScrollArea(c, layout.ScrollAreaProps{}, func() {
			ui.Column(c).FillWidth().Padding(12, 16).Gap(4).Children(func() {
				if rp == nil {
					ui.Text(c, "Loading…").FontSize(12).TextColor(tok.Faint)
					return
				}
				ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(4, 0).Gap(8).Children(func() {
					ui.Text(c, rp.Path).Grow(1).FontSize(11.5).TextColor(tok.Muted).NoWrap()
					if rp.Parent != "" && rp.Parent != rp.Path {
						pillButton(c, tok, "↑ Up", false, func() { st.navigateRemotePicker(rp.AgentID, rp.Parent) })
					}
				})
				if rp.Parent != "" && rp.Parent != rp.Path {
					up := ui.Row(c).
						Label("Parent directory").
						FillWidth().Padding(6, 8).Radius(radiusSM).Gap(8).AlignItems(ui.Center).Cursor(ui.CursorPointer)
					if up.Hovered() {
						up.Background(tok.SurfaceHigh)
					}
					up.Children(func() {
						icon(c, "i-chev-left", 12, tok.Faint)
						ui.Text(c, "..").FontSize(12).TextColor(tok.Muted)
					})
					if up.Clicked() {
						st.navigateRemotePicker(rp.AgentID, rp.Parent)
					}
				}
				for _, entry := range rp.Entries {
					entry := entry
					row := ui.Row(c).
						FillWidth().Padding(6, 8).Radius(radiusSM).Gap(8).AlignItems(ui.Center).Cursor(ui.CursorPointer)
					if row.Hovered() {
						row.Background(tok.SurfaceHigh)
					}
					row.Children(func() {
						icon(c, "i-folder", 13, tok.Muted)
						ui.Text(c, entry.Name).FontSize(12).TextColor(tok.FG)
					})
					if row.Clicked() {
						st.navigateRemotePicker(rp.AgentID, entry.Path)
					}
				}
			})
		}).Grow(1).FillWidth().MinHeight(0)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Padding(12, 18).BorderWidth(1, 0, 0, 0).BorderColor(tok.BorderSubtle).Shrink(0).Children(func() {
			actionButton(c, tok, "Cancel", "ghost", func() { st.closeModal(true) })
			actionButton(c, tok, "Add project", "primary", func() {
				if rp != nil && st.ctrl != nil {
					if err := st.ctrl.AddRemoteProject(rp.AgentID, rp.Path, ""); err != nil {
						st.remotePickerErr = err.Error()
						return
					}
				}
				st.closeModal(true)
			})
		})
	})
}
