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
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

func renderModals(st *appStore) {
	// Refuse outside-click / Escape dismissal when Settings has unsaved changes.
	ui.Watch(st.modalOpen.Get, func(open, prev bool) {
		if prev && !open && st.modal.Peek() == "settings" && st.settingsDirty.Peek() {
			st.settingsPendingNav.Set("__close__")
			st.settingsDirtyBar.Set(true)
			st.modalOpen.Set(true)
		} else if prev && !open && st.modal.Peek() != "" {
			st.modal.Set("")
		}
	})

	ui.DialogBase(st.modalOpen, func(backdrop, panel ui.Element) {
		backdrop.
			Style(s.Dynamic(func() s.Attr {
				return s.Of(s.Background(st.tokens.Get().Scrim), s.Align(s.Center), s.Justify(s.Center), s.Padding(20))
			}))

		panel.Style(s.Dynamic(func() s.Attr {
			tok := st.tokens.Get()
			w := float32(980)
			h := float32(720)
			switch st.modal.Get() {
			case "image":
				w = 900
				h = 680
			case "project":
				w = 620
				h = 520
			case "remote-picker":
				w = 600
				h = 480
			}
			return s.Of(
				s.Width(w), s.MaxWidth(s.Fill),
				s.Height(h), s.MaxHeight(s.Fill),
				s.Background(tok.Surface),
				s.BorderWidth(1),
				s.BorderColor(tok.Outline),
				s.Radius(radiusLG),
				s.Overflow(s.Clip),
			)
		}))

		panel.Children(func() {
			ui.Dynamic(func() {
				switch st.modal.Get() {
				case "settings":
					renderSettingsModal(st)
				case "image":
					renderImageViewerModal(st)
				case "project":
					renderProjectModal(st)
				case "remote-picker":
					renderRemotePickerModal(st)
				}
			})
		})
	})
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

func renderImageViewerModal(st *appStore) {
	tok := st.tokens.Get()
	zoom := st.imageZoom.Get()
	rot := st.imageRotate.Get()
	id := st.imageID.Get()
	vm := st.vm.Get()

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

	ui.Column().Style(styleFull).Children(func() {
		ui.Row().Style(styleRowBetween, s.Padding(12, 16), s.BorderWidth(0, 0, 1, 0), s.BorderColor(tok.BorderSubtle), s.NoShrink(true)).Children(func() {
			ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(tok.FG), styleTruncate)
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				pillButton(st, "-", false, func() {
					st.imageZoom.Update(func(z int) int { return max(25, z-25) })
				})
				ui.Textf("%d%%", zoom).Style(s.FontSize(11.5), s.TextColor(tok.Muted))
				pillButton(st, "+", false, func() {
					st.imageZoom.Update(func(z int) int { return min(400, z+25) })
				})
				pillButton(st, fmt.Sprintf("Rotate %d°", rot), false, func() {
					st.imageRotate.Update(func(r int) int { return (r + 90) % 360 })
				})
				if zoom != 100 || rot != 0 {
					pillButton(st, "Reset", false, func() {
						st.imageZoom.Set(100)
						st.imageRotate.Set(0)
					})
				}
				ghostIconBtn(st, "i-close", "Close image viewer", func() { st.closeModal(true) })
			})
		})
		ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Overflow(s.ScrollBoth), s.Background(tok.SurfaceLowest), s.Padding(16)).Children(func() {
			ui.Box().Style(s.MinWidth(s.Fill), s.MinHeight(s.Fill), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				if imgSrc != nil {
					src := imgSrc
					scale := float32(zoom) / 100.0
					if imgW > 0 && imgH > 0 {
						ui.Image(func() ui.ImageSource { return src }).
							Style(s.Width(imgW*scale), s.Height(imgH*scale), s.NoShrink(true))
					} else {
						ui.Image(func() ui.ImageSource { return src }).Style(s.MaxWidth(s.Fill), s.MaxHeight(s.Fill))
					}
				} else {
					ui.Text("Preview unavailable").Style(s.FontSize(13), s.TextColor(tok.Faint))
				}
			})
		})
	})
}

func renderProjectModal(st *appStore) {
	vm := st.vm.Get()
	tok := st.tokens.Get()
	proj := vm.ModalProject
	if proj == nil {
		ui.Column().Style(styleFull, s.Padding(20), s.Gap(12)).Children(func() {
			ui.Text("Project not found").Style(s.FontSize(14), s.TextColor(tok.FG))
			actionButton(st, "Close", "default", func() { st.closeModal(true) })
		})
		return
	}
	nameSig := ui.NewSignal(proj.Name)
	foldersSig := ui.NewSignal(strings.Join(proj.Folders, "\n"))

	ui.Column().Style(styleFull).Children(func() {
		ui.Row().Style(styleRowBetween, s.Padding(14, 18), s.BorderWidth(0, 0, 1, 0), s.BorderColor(tok.BorderSubtle), s.NoShrink(true)).Children(func() {
			ui.Text("Project Settings").Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(tok.FG))
			ghostIconBtn(st, "i-close", "Close project settings", func() { st.closeModal(true) })
		})
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(18), s.Gap(14)).Children(func() {
				if msg := st.modalError.Get(); msg != "" {
					ui.Text(msg).Style(s.FontSize(12), s.TextColor(tok.Danger), s.Padding(8), s.Background(tok.DangerContainer), s.Radius(radiusSM))
				}
				if msg := st.modalNotice.Get(); msg != "" {
					ui.Text(msg).Style(s.FontSize(12), s.TextColor(tok.Success), s.Padding(8), s.Background(tok.SuccessContainer), s.Radius(radiusSM))
				}
				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.Text("Name").Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tok.Muted))
					ui.TextInput(nameSig).Label("Project name").Style(s.Width(s.Fill))
				})
				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.Text("Folders (one path per line; first is primary cwd)").Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(tok.Muted))
					ui.TextArea(foldersSig).Label("Project folders").Style(s.Width(s.Fill), s.MinHeight(110))
				})
			})
		})
		ui.Row().Style(styleRowBetween, s.Padding(12, 18), s.BorderWidth(1, 0, 0, 0), s.BorderColor(tok.BorderSubtle), s.NoShrink(true)).Children(func() {
			actionButton(st, "Remove project", "danger", func() {
				if st.ctrl != nil {
					if err := st.ctrl.RemoveProject(proj.WorkspaceKey); err != nil {
						st.modalError.Set(err.Error())
						return
					}
				}
				st.closeModal(true)
			})
			ui.Row().Style(s.Gap(8)).Children(func() {
				actionButton(st, "Cancel", "ghost", func() { st.closeModal(true) })
				actionButton(st, "Save", "primary", func() {
					var folders []string
					for _, line := range strings.Split(foldersSig.Peek(), "\n") {
						if trimmed := strings.TrimSpace(line); trimmed != "" {
							folders = append(folders, trimmed)
						}
					}
					if len(folders) == 0 {
						st.modalError.Set("At least one folder path is required.")
						return
					}
					folderSettings := make([]userstores.ProjectFolderSettings, 0, len(folders))
					for i, p := range folders {
						folderSettings = append(folderSettings, userstores.ProjectFolderSettings{
							Path:    p,
							Primary: i == 0,
							Access:  "read_write",
						})
					}
					if st.ctrl != nil {
						err := st.ctrl.SaveProjectSettings(userstores.ProjectWorkspaceSettings{
							WorkspaceKey: proj.WorkspaceKey,
							Name:         strings.TrimSpace(nameSig.Peek()),
							Folders:      folderSettings,
						})
						if err != nil {
							st.modalError.Set(err.Error())
							return
						}
					}
					st.modalNotice.Set("Saved project settings.")
					st.syncNow()
				})
			})
		})
	})
}

func renderRemotePickerModal(st *appStore) {
	tok := st.tokens.Get()
	rp := st.remotePicker.Get()
	ui.Column().Style(styleFull).Children(func() {
		ui.Row().Style(styleRowBetween, s.Padding(14, 18), s.BorderWidth(0, 0, 1, 0), s.BorderColor(tok.BorderSubtle), s.NoShrink(true)).Children(func() {
			ui.Text("Browse remote directory").Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(tok.FG))
			ghostIconBtn(st, "i-close", "Close remote picker", func() { st.closeModal(true) })
		})
		if errMsg := st.remotePickerErr.Get(); errMsg != "" {
			ui.Text(errMsg).Style(s.FontSize(12), s.TextColor(tok.Danger), s.Padding(14))
		}
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(4)).Children(func() {
				if rp == nil {
					ui.Text("Loading…").Style(s.FontSize(12), s.TextColor(tok.Faint))
					return
				}
				loadDir := func(targetPath string) {
					if st.ctrl == nil {
						return
					}
					go func() {
						next, err := st.ctrl.ListRemoteDirectories(rp.AgentID, targetPath)
						st.post(func() {
							if err != nil {
								st.remotePickerErr.Set(err.Error())
								return
							}
							entries := make([]model.RemoteDirItemView, 0, len(next.Entries))
							for _, e := range next.Entries {
								entries = append(entries, model.RemoteDirItemView{Name: e.Name, Path: e.Path})
							}
							st.remotePickerErr.Set("")
							st.remotePicker.Set(&model.RemotePickerView{
								AgentID: rp.AgentID,
								Path:    next.Path,
								Parent:  next.Parent,
								Entries: entries,
							})
						})
					}()
				}
				ui.Row().Style(styleRowBetween, s.Padding(4, 0), s.Gap(8)).Children(func() {
					ui.Text(rp.Path).Style(s.FontSize(11.5), s.TextColor(tok.Muted), styleTruncate, s.Grow(1))
					if rp.Parent != "" && rp.Parent != rp.Path {
						pillButton(st, "↑ Up", false, func() { loadDir(rp.Parent) })
					}
				})
				if rp.Parent != "" && rp.Parent != rp.Path {
					ui.Row().
						Label("Parent directory").
						Style(s.Width(s.Fill), s.Padding(6, 8), s.Radius(radiusSM), s.Gap(8), s.Align(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(tok.SurfaceHigh))).
						OnClick(func() { loadDir(rp.Parent) }).
						Children(func() {
							icon("i-chev-left", 12, tok.Faint)
							ui.Text("..").Style(s.FontSize(12), s.TextColor(tok.Muted))
						})
				}
				for _, entry := range rp.Entries {
					entry := entry
					ui.Row().
						Style(s.Width(s.Fill), s.Padding(6, 8), s.Radius(radiusSM), s.Gap(8), s.Align(s.Center), s.Cursor(s.CursorPointer), s.Hover(s.Background(tok.SurfaceHigh))).
						OnClick(func() { loadDir(entry.Path) }).
						Children(func() {
							icon("i-folder", 13, tok.Muted)
							ui.Text(entry.Name).Style(s.FontSize(12), s.TextColor(tok.FG))
						})
				}
			})
		})
		ui.Row().Style(styleRowBetween, s.Padding(12, 18), s.BorderWidth(1, 0, 0, 0), s.BorderColor(tok.BorderSubtle), s.NoShrink(true)).Children(func() {
			actionButton(st, "Cancel", "ghost", func() { st.closeModal(true) })
			actionButton(st, "Add project", "primary", func() {
				if rp != nil && st.ctrl != nil {
					if err := st.ctrl.AddRemoteProject(rp.AgentID, rp.Path, ""); err != nil {
						st.remotePickerErr.Set(err.Error())
						return
					}
				}
				st.closeModal(true)
			})
		})
	})
}
