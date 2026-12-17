//go:build desktop || desktop_gio

package shell

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/semantic"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	xdraw "golang.org/x/image/draw"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
	"github.com/phongsathornpt/protonman/internal/feature/imageprep"
)

const (
	maxComposerImages        = 4
	composerThumbnailMaxPx   = 48
	composerImageChipWidthDp = 168
	composerImageChipCompact = 132
)

type composerImageAttachment struct {
	Path    string
	Name    string
	Width   int
	Height  int
	Temp    bool
	Thumb   image.Image
	ThumbOp paint.ImageOp
}

type composerImageTaskResult struct {
	sessionKey  string
	attachments []composerImageAttachment
	err         error
}

func cloneComposerImages(items []composerImageAttachment) []composerImageAttachment {
	if len(items) == 0 {
		return nil
	}
	return append([]composerImageAttachment(nil), items...)
}

func cleanupComposerImages(items []composerImageAttachment, deleteTemp bool) {
	if !deleteTemp {
		return
	}
	for _, item := range items {
		if item.Temp && strings.TrimSpace(item.Path) != "" {
			_ = os.Remove(item.Path)
		}
	}
}

func supportedComposerImagePath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return true
	default:
		return false
	}
}

func prepareComposerImage(path string, temp bool) (composerImageAttachment, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return composerImageAttachment{}, fmt.Errorf("image path is empty")
	}
	if !supportedComposerImagePath(path) {
		return composerImageAttachment{}, fmt.Errorf("unsupported image: %s", filepath.Base(path))
	}
	snapshot, err := imageprep.SnapshotLocal(path)
	if err != nil {
		return composerImageAttachment{}, err
	}
	img, _, err := image.Decode(bytes.NewReader(snapshot.Bytes))
	if err != nil {
		return composerImageAttachment{}, fmt.Errorf("decode image %q: %w", filepath.Base(path), err)
	}
	thumb := makeComposerThumbnail(img, composerThumbnailMaxPx)
	var thumbOp paint.ImageOp
	if thumb != nil {
		thumbOp = paint.NewImageOp(thumb)
	}
	return composerImageAttachment{
		Path:    path,
		Name:    filepath.Base(path),
		Width:   snapshot.Width,
		Height:  snapshot.Height,
		Temp:    temp,
		Thumb:   thumb,
		ThumbOp: thumbOp,
	}, nil
}

func makeComposerThumbnail(src image.Image, maxPx int) image.Image {
	if src == nil {
		return nil
	}
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 || maxPx <= 0 {
		return nil
	}
	scale := float64(maxPx) / float64(max(width, height))
	if scale > 1 {
		scale = 1
	}
	tw := max(1, int(float64(width)*scale+0.5))
	th := max(1, int(float64(height)*scale+0.5))
	dst := image.NewRGBA(image.Rect(0, 0, tw, th))
	xdraw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, bounds, xdraw.Over, nil)
	return dst
}

func (s *Shell) activeComposerSessionKey() string {
	if strings.TrimSpace(s.activeSessionID) == "" && strings.TrimSpace(s.activeSessionAgentID) == "" {
		return ""
	}
	return controller.SessionRefStorageKey(desktopstate.SessionRef{
		AgentID: s.activeSessionAgentID, SessionID: s.activeSessionID,
	})
}

func (s *Shell) composerImagePaths() []string {
	paths := make([]string, 0, len(s.composerImages))
	for _, item := range s.composerImages {
		paths = append(paths, item.Path)
	}
	return paths
}

func (s *Shell) addComposerImages(attachments []composerImageAttachment) error {
	if len(attachments) == 0 {
		return nil
	}
	existing := make(map[string]bool, len(s.composerImages)+len(attachments))
	for _, item := range s.composerImages {
		existing[filepath.Clean(item.Path)] = true
	}
	var toAdd []composerImageAttachment
	for _, item := range attachments {
		key := filepath.Clean(item.Path)
		if existing[key] {
			if item.Temp {
				_ = os.Remove(item.Path)
			}
			continue
		}
		existing[key] = true
		toAdd = append(toAdd, item)
	}
	if len(s.composerImages)+len(toAdd) > maxComposerImages {
		cleanupComposerImages(toAdd, true)
		return fmt.Errorf("Attach up to %d images", maxComposerImages)
	}
	s.composerImages = append(s.composerImages, toAdd...)
	return nil
}

func (s *Shell) removeComposerImage(index int) {
	if index < 0 || index >= len(s.composerImages) {
		return
	}
	removed := s.composerImages[index]
	if removed.Temp && strings.TrimSpace(removed.Path) != "" {
		_ = os.Remove(removed.Path)
	}
	copy(s.composerImages[index:], s.composerImages[index+1:])
	s.composerImages[len(s.composerImages)-1] = composerImageAttachment{}
	s.composerImages = s.composerImages[:len(s.composerImages)-1]
}

// clearComposerImages drops attachment references after a successful send.
// Temp clipboard files stay on disk because the controller reads image paths
// asynchronously in the prompt worker.
func (s *Shell) clearComposerImages() {
	s.composerImages = nil
}

func (s *Shell) startComposerImagePicker() {
	if s.imageTaskPending {
		return
	}
	picker := s.pickImageFiles
	if picker == nil {
		s.composerError = "image picker unavailable"
		return
	}
	s.startComposerImageTask(func() composerImageTaskResult {
		paths, err := picker()
		if err != nil {
			return composerImageTaskResult{err: err}
		}
		if len(paths) == 0 {
			return composerImageTaskResult{}
		}
		attachments := make([]composerImageAttachment, 0, len(paths))
		for _, path := range paths {
			attachment, err := prepareComposerImage(path, false)
			if err != nil {
				return composerImageTaskResult{err: err}
			}
			attachments = append(attachments, attachment)
		}
		return composerImageTaskResult{attachments: attachments}
	})
}

func (s *Shell) startComposerClipboardImagePaste() {
	if s.imageTaskPending {
		return
	}
	loader := s.readClipboardImage
	if loader == nil {
		return
	}
	s.startComposerImageTask(func() composerImageTaskResult {
		path, temp, err := loader()
		if err != nil {
			return composerImageTaskResult{err: err}
		}
		if strings.TrimSpace(path) == "" {
			return composerImageTaskResult{}
		}
		attachment, err := prepareComposerImage(path, temp)
		if err != nil {
			if temp {
				_ = os.Remove(path)
			}
			return composerImageTaskResult{err: err}
		}
		return composerImageTaskResult{attachments: []composerImageAttachment{attachment}}
	})
}

func (s *Shell) startComposerImageTask(run func() composerImageTaskResult) {
	sessionKey := s.activeComposerSessionKey()
	ch := make(chan composerImageTaskResult, 1)
	s.imageTaskPending = true
	s.imageTaskResult = ch
	go func() {
		result := run()
		result.sessionKey = sessionKey
		ch <- result
	}()
}

func (s *Shell) pollComposerImageTasks(gtx layout.Context) {
	if s.imageTaskResult == nil {
		return
	}
	select {
	case result := <-s.imageTaskResult:
		s.imageTaskResult = nil
		s.imageTaskPending = false
		s.applyComposerImageTask(result)
		gtx.Execute(op.InvalidateCmd{})
	default:
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(30 * time.Millisecond)})
	}
}

func (s *Shell) applyComposerImageTask(result composerImageTaskResult) {
	if result.sessionKey != "" && result.sessionKey != s.activeComposerSessionKey() {
		cleanupComposerImages(result.attachments, true)
		return
	}
	if result.err != nil {
		s.composerError = result.err.Error()
		return
	}
	if len(result.attachments) == 0 {
		return
	}
	if err := s.addComposerImages(result.attachments); err != nil {
		s.composerError = err.Error()
		return
	}
	s.composerError = ""
}

func (s *Shell) rememberComposerImageDraft(key string, images []composerImageAttachment) {
	if key == "" || len(images) == 0 {
		return
	}
	s.forgetComposerImageDraft(key, false)
	if s.composerImageDrafts == nil {
		s.composerImageDrafts = make(map[string][]composerImageAttachment)
	}
	s.composerImageDrafts[key] = cloneComposerImages(images)
	s.composerImageDraftOrder = append(s.composerImageDraftOrder, key)
	for len(s.composerImageDraftOrder) > maxComposerDrafts {
		oldest := s.composerImageDraftOrder[0]
		s.composerImageDraftOrder[0] = ""
		s.composerImageDraftOrder = s.composerImageDraftOrder[1:]
		if evicted, ok := s.composerImageDrafts[oldest]; ok {
			delete(s.composerImageDrafts, oldest)
			cleanupComposerImages(evicted, true)
		}
	}
}

func (s *Shell) takeComposerImageDraft(key string) []composerImageAttachment {
	if key == "" {
		return nil
	}
	images := s.composerImageDrafts[key]
	s.forgetComposerImageDraft(key, false)
	return images
}

func (s *Shell) forgetComposerImageDraft(key string, cleanup bool) {
	if key == "" {
		return
	}
	if existing, ok := s.composerImageDrafts[key]; ok {
		if cleanup {
			cleanupComposerImages(existing, true)
		}
		delete(s.composerImageDrafts, key)
	}
	for index, existing := range s.composerImageDraftOrder {
		if existing == key {
			copy(s.composerImageDraftOrder[index:], s.composerImageDraftOrder[index+1:])
			s.composerImageDraftOrder[len(s.composerImageDraftOrder)-1] = ""
			s.composerImageDraftOrder = s.composerImageDraftOrder[:len(s.composerImageDraftOrder)-1]
			return
		}
	}
}

func (s *Shell) layoutComposerImageChips(gtx layout.Context, enabled, compact bool) layout.Dimensions {
	for index := 0; index < len(s.composerImages) && index < maxComposerImages; index++ {
		if enabled && s.imageRemoveButtons[index].Clicked(gtx) {
			s.removeComposerImage(index)
			break
		}
	}
	if len(s.composerImages) == 0 {
		return layout.Dimensions{}
	}
	chipWidthDp := composerImageChipWidthDp
	if compact {
		chipWidthDp = composerImageChipCompact
	}
	chipWidth := gtx.Dp(unit.Dp(chipWidthDp))
	gap := gtx.Dp(6)
	available := gtx.Constraints.Max.X
	perRow := max(1, (available+gap)/(chipWidth+gap))
	rows := make([]layout.FlexChild, 0, (len(s.composerImages)+perRow-1)/perRow)
	for start := 0; start < len(s.composerImages); start += perRow {
		end := min(start+perRow, len(s.composerImages))
		rowStart := start
		rowEnd := end
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			chips := make([]layout.FlexChild, 0, rowEnd-rowStart)
			for index := rowStart; index < rowEnd; index++ {
				index := index
				chips = append(chips, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					gtx.Constraints.Min.X = chipWidth
					gtx.Constraints.Max.X = chipWidth
					return s.layoutComposerImageChip(gtx, index, chipWidthDp, enabled)
				}))
				if index+1 < rowEnd {
					chips = append(chips, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Spacer{Width: unit.Dp(6)}.Layout(gtx)
					}))
				}
			}
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, chips...)
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}

func (s *Shell) layoutComposerImageChip(gtx layout.Context, index int, widthDp int, enabled bool) layout.Dimensions {
	if index < 0 || index >= len(s.composerImages) {
		return layout.Dimensions{}
	}
	attachment := &s.composerImages[index]
	height := gtx.Dp(36)
	gtx.Constraints.Min.Y = height
	gtx.Constraints.Max.Y = height
	return s.roundedSurface(gtx, shapeMedium, s.theme.Colors.SurfaceContainerHigh, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = height
		gtx.Constraints.Max.Y = height
		return uikit.Inset{Top: 4, Bottom: 4, Left: 4, Right: 4}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return s.layoutComposerImageThumb(gtx, attachment)
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return uikit.Inset{Left: 8}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								return s.layoutLabel(gtx, attachment.Name, textLabelSmall, font.Medium, s.theme.Colors.OnSurface, 1)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								meta := fmt.Sprintf("%dx%d", attachment.Width, attachment.Height)
								return s.layoutLabel(gtx, meta, textLabelSmall, font.Normal, s.theme.Colors.OnSurfaceVariant, 1)
							}),
						)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					button := &s.imageRemoveButtons[index]
					background := color.NRGBA{}
					foreground := s.theme.Colors.OnSurfaceVariant
					if enabled && button.Pressed() {
						background = s.theme.Colors.SurfaceContainerHighest
						foreground = s.theme.Colors.OnSurface
					} else if enabled && button.Hovered() {
						background = s.theme.Colors.SurfaceContainerHighest
						foreground = s.theme.Colors.OnSurface
					}
					btnGtx := gtx
					if !enabled {
						btnGtx = gtx.Disabled()
					}
					semantic.Button.Add(btnGtx.Ops)
					semantic.EnabledOp(enabled).Add(btnGtx.Ops)
					semantic.DescriptionOp("Remove image " + attachment.Name).Add(btnGtx.Ops)
					return button.Layout(btnGtx, func(gtx layout.Context) layout.Dimensions {
						size := gtx.Dp(24)
						gtx.Constraints.Min = image.Pt(size, size)
						gtx.Constraints.Max = image.Pt(size, size)
						return s.roundedSurface(gtx, shapeSmall, background, func(gtx layout.Context) layout.Dimensions {
							return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								return uikit.LayoutActionIcon(gtx, uikit.KindClose, 12, foreground)
							})
						})
					})
				}),
			)
		})
	})
}

func (s *Shell) layoutComposerImageThumb(gtx layout.Context, attachment *composerImageAttachment) layout.Dimensions {
	size := gtx.Dp(26)
	gtx.Constraints.Min = image.Pt(size, size)
	gtx.Constraints.Max = image.Pt(size, size)
	if attachment == nil || attachment.Thumb == nil {
		return s.roundedSurface(gtx, shapeSmall, s.theme.Colors.SurfaceContainerHighest, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(size, size)}
		})
	}
	if attachment.ThumbOp.Size().X == 0 && attachment.ThumbOp.Size().Y == 0 {
		attachment.ThumbOp = paint.NewImageOp(attachment.Thumb)
	}
	radius := min(size/2, gtx.Dp(6))
	stack := clip.RRect{Rect: image.Rect(0, 0, size, size), NE: radius, NW: radius, SE: radius, SW: radius}.Push(gtx.Ops)
	dims := widget.Image{
		Src:      attachment.ThumbOp,
		Fit:      widget.Contain,
		Position: layout.Center,
		Scale:    1.0 / max(gtx.Metric.PxPerDp, 1),
	}.Layout(gtx)
	stack.Pop()
	return dims
}

func (s *Shell) layoutComposerAttachButton(gtx layout.Context, enabled, pending bool) layout.Dimensions {
	button := &s.attachImageButton
	if enabled && button.Clicked(gtx) {
		s.startComposerImagePicker()
	}
	btnGtx := gtx
	if !enabled {
		btnGtx = btnGtx.Disabled()
	}
	size := btnGtx.Dp(32)
	btnGtx.Constraints.Min = image.Pt(size, size)
	btnGtx.Constraints.Max = image.Pt(size, size)
	background := color.NRGBA{}
	foreground := s.theme.Colors.OnSurfaceVariant
	if !enabled {
		foreground = s.theme.Colors.OutlineVariant
	} else if button.Pressed() {
		background = s.theme.Colors.SurfaceContainerHighest
		foreground = s.theme.Colors.OnSurface
	} else if button.Hovered() {
		background = s.theme.Colors.SurfaceContainerHigh
		foreground = s.theme.Colors.OnSurface
	}
	description := "Attach image (up to 4)"
	if pending {
		description = "Choosing image..."
	} else if len(s.composerImages) >= maxComposerImages {
		description = "Image limit reached (4)"
	}
	semantic.Button.Add(btnGtx.Ops)
	semantic.EnabledOp(enabled).Add(btnGtx.Ops)
	semantic.DescriptionOp(description).Add(btnGtx.Ops)
	dims := button.Layout(btnGtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min = image.Pt(size, size)
		gtx.Constraints.Max = image.Pt(size, size)
		content := func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return uikit.LayoutActionIcon(gtx, uikit.KindAdd, 17, foreground)
			})
		}
		if background.A > 0 {
			return s.roundedSurface(gtx, shapeFull, background, content)
		}
		return content(gtx)
	})
	if enabled && btnGtx.Focused(button) {
		widget.Border{Color: uikit.WithAlpha(s.theme.Colors.Secondary, 0.65), CornerRadius: shapeFull, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: dims.Size}
		})
	}
	return dims
}
