//go:build desktop || desktop_gio

package shell

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gioui.org/io/clipboard"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"

	imageviewercomponent "github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/imageviewer"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
	"github.com/phongsathornpt/protonman/internal/feature/imageprep"
)

const (
	maxViewerImageCacheEntries = 64
	maxViewerImageCacheBytes   = 32 << 20
	maxViewerAttachmentKeys    = 1024
)

type viewerImageCacheEntry struct {
	path    string
	modTime time.Time
	size    int64
	bytes   int64
	op      paint.ImageOp
	ok      bool
}

func isAllowedViewerImageExtension(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".tif", ".tiff":
		return true
	default:
		return false
	}
}

func defaultOpenSystemPath(path string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		slog.Debug("resolve attachment path failed", "err", err)
		return
	}
	info, err := os.Stat(abs)
	if err != nil || !info.Mode().IsRegular() || !isAllowedViewerImageExtension(abs) {
		slog.Debug("refusing to open non-image attachment path", "path", abs, "err", err)
		return
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", "--", abs)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", abs)
	default:
		cmd = exec.Command("xdg-open", abs)
	}
	if cmd != nil {
		if err := cmd.Start(); err != nil {
			slog.Debug("open attachment failed", "path", abs, "err", err)
		}
	}
}

func (s *Shell) loadViewerImage(path string) (paint.ImageOp, bool) {
	path = strings.TrimSpace(path)
	if path == "" {
		return paint.ImageOp{}, false
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return paint.ImageOp{}, false
	}
	if s.imageViewerImageCache == nil {
		s.imageViewerImageCache = make(map[string]viewerImageCacheEntry)
	}
	if entry, ok := s.imageViewerImageCache[path]; ok && entry.modTime.Equal(info.ModTime()) && entry.size == info.Size() {
		s.touchViewerImageOrder(path)
		return entry.op, entry.ok
	}
	snapshot, err := imageprep.SnapshotLocal(path)
	if err != nil {
		s.rememberViewerImage(path, info.ModTime(), info.Size(), 0, paint.ImageOp{}, false)
		return paint.ImageOp{}, false
	}
	decoded, _, err := image.Decode(bytes.NewReader(snapshot.Bytes))
	if err != nil {
		s.rememberViewerImage(path, info.ModTime(), info.Size(), 0, paint.ImageOp{}, false)
		return paint.ImageOp{}, false
	}
	// Convert to an owned RGBA surface so the decoded image does not alias
	// decoder-owned buffers before Gio uploads it.
	bounds := decoded.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(rgba, rgba.Bounds(), decoded, bounds.Min, draw.Src)
	op := paint.NewImageOp(rgba)
	entryBytes := int64(bounds.Dx()) * int64(bounds.Dy()) * 4
	s.rememberViewerImage(path, info.ModTime(), info.Size(), entryBytes, op, true)
	return op, true
}

func (s *Shell) touchViewerImageOrder(path string) {
	for index, key := range s.imageViewerImageOrder {
		if key == path {
			if index == len(s.imageViewerImageOrder)-1 {
				return
			}
			s.imageViewerImageOrder = append(s.imageViewerImageOrder[:index], s.imageViewerImageOrder[index+1:]...)
			s.imageViewerImageOrder = append(s.imageViewerImageOrder, path)
			return
		}
	}
	s.imageViewerImageOrder = append(s.imageViewerImageOrder, path)
}

func (s *Shell) rememberViewerImage(path string, modTime time.Time, size, entryBytes int64, op paint.ImageOp, ok bool) {
	if s.imageViewerImageCache == nil {
		s.imageViewerImageCache = make(map[string]viewerImageCacheEntry)
	}
	if prev, exists := s.imageViewerImageCache[path]; exists {
		s.imageViewerImageCacheBytes -= prev.bytes
		s.touchViewerImageOrder(path)
		s.imageViewerImageCache[path] = viewerImageCacheEntry{path: path, modTime: modTime, size: size, bytes: entryBytes, op: op, ok: ok}
		s.imageViewerImageCacheBytes += entryBytes
		s.evictViewerImageCacheLocked(path)
		return
	}
	s.imageViewerImageOrder = append(s.imageViewerImageOrder, path)
	s.imageViewerImageCache[path] = viewerImageCacheEntry{path: path, modTime: modTime, size: size, bytes: entryBytes, op: op, ok: ok}
	s.imageViewerImageCacheBytes += entryBytes
	s.evictViewerImageCacheLocked(path)
}

func (s *Shell) evictViewerImageCacheLocked(keepPath string) {
	for len(s.imageViewerImageOrder) > 0 && (len(s.imageViewerImageCache) > maxViewerImageCacheEntries || s.imageViewerImageCacheBytes > maxViewerImageCacheBytes) {
		oldest := s.imageViewerImageOrder[0]
		if oldest == keepPath && len(s.imageViewerImageOrder) == 1 {
			// Always retain the newly inserted image even if it exceeds the byte budget alone.
			return
		}
		s.imageViewerImageOrder = s.imageViewerImageOrder[1:]
		if entry, exists := s.imageViewerImageCache[oldest]; exists {
			s.imageViewerImageCacheBytes -= entry.bytes
			delete(s.imageViewerImageCache, oldest)
		}
	}
	if s.imageViewerImageCacheBytes < 0 {
		s.imageViewerImageCacheBytes = 0
	}
}

func (s *Shell) viewerItemsFromComposer() []imageviewercomponent.Item {
	items := make([]imageviewercomponent.Item, 0, len(s.composerImages))
	for _, attachment := range s.composerImages {
		op, ok := s.loadViewerImage(attachment.Path)
		items = append(items, imageviewercomponent.Item{
			ID:          attachment.Path,
			Name:        attachment.Name,
			Path:        attachment.Path,
			Width:       attachment.Width,
			Height:      attachment.Height,
			SizeBytes:   attachment.SizeBytes,
			MIME:        attachment.MIME,
			Format:      attachment.Format,
			Source:      "Composer attachment",
			SessionName: s.activeSessionTitle,
			Image:       op,
			HasImage:    ok,
		})
	}
	return items
}

func (s *Shell) viewerItemsFromAttachments(attachments []desktopstate.AttachmentState) []imageviewercomponent.Item {
	items := make([]imageviewercomponent.Item, 0, len(attachments))
	for _, attachment := range attachments {
		op, ok := s.loadViewerImage(attachment.Path)
		items = append(items, imageviewercomponent.Item{
			ID:          attachment.ID,
			Name:        attachment.Name,
			Path:        attachment.Path,
			Width:       attachment.Width,
			Height:      attachment.Height,
			SizeBytes:   attachment.SizeBytes,
			MIME:        attachment.MIME,
			Format:      attachment.Format,
			Source:      attachment.Source,
			SessionName: s.activeSessionTitle,
			Image:       op,
			HasImage:    ok,
		})
	}
	return items
}

func (s *Shell) openComposerImageViewer(index int) {
	items := s.viewerItemsFromComposer()
	if len(items) == 0 {
		return
	}
	index = max(0, min(index, len(items)-1))
	s.imageViewerOwner = "composer"
	s.openImageViewer(items, index)
}

func (s *Shell) openTimelineImageViewer(attachments []desktopstate.AttachmentState, index int) {
	items := s.viewerItemsFromAttachments(attachments)
	if len(items) == 0 {
		return
	}
	index = max(0, min(index, len(items)-1))
	s.imageViewerOwner = "timeline"
	s.openImageViewer(items, index)
}

func (s *Shell) openImageViewer(items []imageviewercomponent.Item, index int) {
	s.imageViewerOpen = true
	s.imageViewerItems = items
	s.imageViewerIndex = index
	s.imageViewerZoom = 1
	s.imageViewerFit = false
	s.imageViewerRotation = 0
	if s.imageViewerComponent == nil {
		s.imageViewerComponent = imageviewercomponent.New()
	}
	s.closePopovers()
	s.settingsComponent.Close()
	if s.projectSettingsOpen {
		s.closeProjectSettings()
	}
	if s.sshConnectOpen {
		s.closeSSHConnect()
	}
}

func (s *Shell) closeImageViewer() {
	s.imageViewerOpen = false
	s.imageViewerOwner = ""
	s.imageViewerItems = nil
	s.imageViewerIndex = 0
	s.imageViewerZoom = 1
	s.imageViewerFit = false
	s.imageViewerRotation = 0
}

func (s *Shell) imageViewerPrev() {
	if !s.imageViewerOpen || len(s.imageViewerItems) == 0 {
		return
	}
	if s.imageViewerIndex > 0 {
		s.imageViewerIndex--
	}
}

func (s *Shell) imageViewerNext() {
	if !s.imageViewerOpen {
		return
	}
	if s.imageViewerIndex+1 < len(s.imageViewerItems) {
		s.imageViewerIndex++
	}
}

func (s *Shell) zoomImageViewer(delta float64) {
	if !s.imageViewerOpen {
		return
	}
	s.imageViewerFit = false
	s.imageViewerZoom = clampViewerZoom(s.imageViewerZoom + delta)
}

func clampViewerZoom(zoom float64) float64 {
	if zoom < 0.25 {
		return 0.25
	}
	if zoom > 4 {
		return 4
	}
	return zoom
}

func (s *Shell) removeViewerPromptImage(gtx layout.Context) {
	if !s.imageViewerOpen || s.imageViewerOwner != "composer" {
		return
	}
	index := s.imageViewerIndex
	if index < 0 || index >= len(s.composerImages) {
		return
	}
	s.removeComposerImage(index)
	items := s.viewerItemsFromComposer()
	if len(items) == 0 {
		s.closeImageViewer()
		return
	}
	s.imageViewerItems = items
	if index >= len(items) {
		index = len(items) - 1
	}
	s.imageViewerIndex = index
}

func (s *Shell) layoutImageViewer(gtx layout.Context, snapshot controller.Snapshot) layout.Dimensions {
	if !s.imageViewerOpen || s.imageViewerComponent == nil {
		return layout.Dimensions{}
	}
	items := s.imageViewerItems
	index := s.imageViewerIndex
	onCopyPath := func() {
		if index < 0 || index >= len(items) {
			return
		}
		path := strings.TrimSpace(items[index].Path)
		if path == "" {
			return
		}
		gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(path))})
	}
	onOpen := func() {
		if index < 0 || index >= len(items) {
			return
		}
		path := strings.TrimSpace(items[index].Path)
		if path == "" {
			return
		}
		if s.openSystemPath != nil {
			s.openSystemPath(path)
		}
	}
	_ = snapshot
	return s.imageViewerComponent.Layout(gtx, imageviewercomponent.Input{
		Chrome:    s.baseChrome(),
		Items:     items,
		Index:     index,
		Zoom:      s.imageViewerZoom,
		Fit:       s.imageViewerFit,
		Rotation:  s.imageViewerRotation,
		CanRemove: s.imageViewerOwner == "composer",
		OnClose:   s.closeImageViewer,
		OnPrev:    s.imageViewerPrev,
		OnNext:    s.imageViewerNext,
		OnSelect:  func(next int) { s.imageViewerIndex = max(0, min(next, len(s.imageViewerItems)-1)) },
		OnZoomIn:  func() { s.zoomImageViewer(0.25) },
		OnZoomOut: func() { s.zoomImageViewer(-0.25) },
		OnFit: func() {
			s.imageViewerFit = !s.imageViewerFit
			if s.imageViewerFit {
				s.imageViewerZoom = 1
			}
		},
		OnRotate:   func() { s.imageViewerRotation = (s.imageViewerRotation + 90) % 360 },
		OnOpen:     onOpen,
		OnCopyPath: onCopyPath,
		OnRemove:   func() { s.removeViewerPromptImage(gtx) },
	})
}

func (s *Shell) viewerAttachmentButton(key string) *widget.Clickable {
	if s.viewerAttachmentButtons == nil {
		s.viewerAttachmentButtons = make(map[string]*widget.Clickable)
	}
	btn := s.viewerAttachmentButtons[key]
	if btn == nil {
		if len(s.viewerAttachmentButtons) > maxViewerAttachmentKeys {
			clear(s.viewerAttachmentButtons)
		}
		btn = new(widget.Clickable)
		s.viewerAttachmentButtons[key] = btn
	}
	return btn
}

func (s *Shell) layoutUserAttachmentStrip(gtx layout.Context, sessionID string, item desktopstate.TimelineItem, itemIndex int) layout.Dimensions {
	if len(item.Attachments) == 0 {
		return layout.Dimensions{}
	}
	children := make([]layout.FlexChild, 0, len(item.Attachments)*2)
	for index := range item.Attachments {
		index := index
		attachment := item.Attachments[index]
		itemKey := item.ID
		if itemKey == "" {
			itemKey = fmt.Sprintf("idx-%d", itemIndex)
		}
		btn := s.viewerAttachmentButton(fmt.Sprintf("%s:%s:%d", sessionID, itemKey, index))
		if btn.Clicked(gtx) {
			s.openTimelineImageViewer(item.Attachments, index)
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return s.layoutAttachmentThumbnail(gtx, attachment, 92, 62)
			})
		}))
		if index+1 < len(item.Attachments) {
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Spacer{Width: unit.Dp(8)}.Layout(gtx)
			}))
		}
	}
	return uikit.Inset{Top: 6}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.End}.Layout(gtx, children...)
	})
}

func (s *Shell) layoutAttachmentThumbnail(gtx layout.Context, attachment desktopstate.AttachmentState, widthDp, heightDp int) layout.Dimensions {
	width, height := gtx.Dp(unit.Dp(widthDp)), gtx.Dp(unit.Dp(heightDp))
	gtx.Constraints.Min = image.Pt(width, height)
	gtx.Constraints.Max = gtx.Constraints.Min
	op, ok := s.loadViewerImage(attachment.Path)
	radius := gtx.Dp(9)
	return s.roundedBorderSurface(gtx, shapeMedium, s.theme.Colors.SurfaceContainerHigh, uikit.WithAlpha(s.theme.Colors.OutlineVariant, 0.7), 1, func(gtx layout.Context) layout.Dimensions {
		stack := clip.RRect{Rect: image.Rect(0, 0, width, height), NE: radius, NW: radius, SE: radius, SW: radius}.Push(gtx.Ops)
		defer stack.Pop()
		if ok {
			widget.Image{Src: op, Fit: widget.Contain, Position: layout.Center}.Layout(gtx)
		} else {
			paint.Fill(gtx.Ops, s.theme.Colors.SurfaceContainerHigh)
		}
		return layout.Dimensions{Size: image.Pt(width, height)}
	})
}
