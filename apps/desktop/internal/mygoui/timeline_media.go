//go:build desktop_mygo

package mygoui

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	"github.com/phongsathornpt/protonman/packages/shared/imageprep"
	"github.com/phongsathornpt/protonman/packages/shared/safeio"
)

const (
	maxThumbDimension = 560
	maxThumbCacheSize = 48
	maxThumbWorkers   = 3
)

var thumbDecodeSem = make(chan struct{}, maxThumbWorkers)

func (s *appStore) touchThumbOrderLocked(id string) {
	for i, existing := range s.thumbOrder {
		if existing == id {
			copy(s.thumbOrder[i:], s.thumbOrder[i+1:])
			s.thumbOrder[len(s.thumbOrder)-1] = id
			return
		}
	}
	s.thumbOrder = append(s.thumbOrder, id)
}

func (s *appStore) putThumbCacheLocked(id string, bmp cachedBitmap) {
	if _, exists := s.thumbCache[id]; exists {
		s.thumbCache[id] = bmp
		s.touchThumbOrderLocked(id)
		return
	}
	for len(s.thumbCache) >= maxThumbCacheSize && len(s.thumbOrder) > 0 {
		oldest := s.thumbOrder[0]
		s.thumbOrder = s.thumbOrder[1:]
		delete(s.thumbCache, oldest)
	}
	s.thumbCache[id] = bmp
	s.thumbOrder = append(s.thumbOrder, id)
}

// stripAttachedMarker removes synthesized "[Attached: ...]" lines from user
// bubble presentation when structured attachment previews are already rendered.
func stripAttachedMarker(text string, atts []model.AttachmentView) string {
	if len(atts) == 0 || strings.TrimSpace(text) == "" {
		return text
	}
	names := make([]string, 0, len(atts))
	for _, a := range atts {
		if n := strings.TrimSpace(a.Name); n != "" {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return text
	}
	lines := strings.Split(text, "\n")
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[Attached: ") && strings.HasSuffix(trimmed, "]") {
			inner := trimmed[len("[Attached: ") : len(trimmed)-1]
			matched := false
			for _, n := range names {
				if strings.Contains(inner, n) {
					matched = true
					break
				}
			}
			if matched {
				continue
			}
		}
		kept = append(kept, line)
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

func formatBytesShort(n int64) string {
	switch {
	case n <= 0:
		return ""
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.0f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
}

func formatAttachmentMeta(att model.AttachmentView) string {
	var parts []string
	if att.Width > 0 && att.Height > 0 {
		parts = append(parts, fmt.Sprintf("%dx%d", att.Width, att.Height))
	}
	if sz := formatBytesShort(att.SizeBytes); sz != "" {
		parts = append(parts, sz)
	}
	return strings.Join(parts, " · ")
}

func singleThumbSize(att model.AttachmentView) (float32, float32) {
	const (
		maxW = float32(320)
		maxH = float32(220)
		minW = float32(160)
		minH = float32(96)
	)
	if att.Width <= 0 || att.Height <= 0 {
		return 240, 150
	}
	w, h := float32(att.Width), float32(att.Height)
	scale := min(maxW/w, maxH/h)
	if scale > 1 {
		scale = 1
	}
	w, h = w*scale, h*scale
	if w < minW && h < minH {
		up := max(minW/max(w, 1), minH/max(h, 1))
		w, h = min(maxW, w*up), min(maxH, h*up)
	}
	if w < minW {
		w = minW
	}
	if h < minH {
		h = minH
	}
	return w, h
}

func decodeThumbnail(path string) (cachedBitmap, error) {
	raw, err := safeio.ReadFileBounded(path, imageprep.MaxSnapshotBytes, safeio.ReadOptions{
		RejectSymlink:  true,
		RequireRegular: true,
	})
	if err != nil {
		return cachedBitmap{}, err
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return cachedBitmap{}, err
	}
	if err := imageprep.ValidateSourceDimensions(cfg.Width, cfg.Height); err != nil {
		return cachedBitmap{}, err
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		decoded, dErr := ui.DecodeImage(raw)
		if dErr != nil {
			return cachedBitmap{}, err
		}
		w, h := ui.ImageSize(decoded)
		return cachedBitmap{src: decoded, w: w, h: h}, nil
	}
	bounds := img.Bounds()
	bw, bh := bounds.Dx(), bounds.Dy()
	target := img
	if bw > maxThumbDimension || bh > maxThumbDimension {
		scale := float32(maxThumbDimension) / float32(max(bw, bh))
		nw := max(1, int(float32(bw)*scale))
		nh := max(1, int(float32(bh)*scale))
		dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
		xdraw.BiLinear.Scale(dst, dst.Bounds(), img, bounds, xdraw.Over, nil)
		target = dst
	}
	tb := target.Bounds()
	return cachedBitmap{
		src: ui.NewBitmap(target),
		w:   float32(tb.Dx()),
		h:   float32(tb.Dy()),
	}, nil
}

func requestThumbnail(st *appStore, id, path string) (cachedBitmap, bool, bool) {
	if id == "" {
		return cachedBitmap{}, false, true
	}
	st.mu.Lock()
	if bmp, ok := st.thumbCache[id]; ok {
		st.touchThumbOrderLocked(id)
		st.mu.Unlock()
		return bmp, true, false
	}
	if st.thumbFailed[id] {
		st.mu.Unlock()
		return cachedBitmap{}, false, true
	}
	if path == "" {
		st.thumbFailed[id] = true
		st.mu.Unlock()
		return cachedBitmap{}, false, true
	}
	if st.thumbLoading[id] {
		st.mu.Unlock()
		return cachedBitmap{}, false, false
	}
	st.thumbLoading[id] = true
	syncMode := st.ctx == nil
	st.mu.Unlock()

	storeResult := func(bmp cachedBitmap, err error) {
		st.mu.Lock()
		delete(st.thumbLoading, id)
		if err != nil {
			if len(st.thumbFailed) > maxThumbCacheSize {
				clear(st.thumbFailed)
			}
			st.thumbFailed[id] = true
			st.mu.Unlock()
			return
		}
		st.putThumbCacheLocked(id, bmp)
		st.mu.Unlock()
	}

	if syncMode {
		bmp, err := decodeThumbnail(path)
		storeResult(bmp, err)
		return bmp, err == nil, err != nil
	}

	go func() {
		thumbDecodeSem <- struct{}{}
		bmp, err := decodeThumbnail(path)
		<-thumbDecodeSem
		storeResult(bmp, err)
		st.post(func() {
			st.thumbRev.Update(func(n int) int { return n + 1 })
		})
	}()
	return cachedBitmap{}, false, false
}

func renderUserAttachmentGrid(st *appStore, tok CatppuccinTokens, atts []model.AttachmentView) {
	if len(atts) == 0 {
		return
	}
	single := len(atts) == 1
	if single {
		att := atts[0]
		w, h := singleThumbSize(att)
		ui.Dynamic(func() {
			_ = st.thumbRev.Get()
			renderAttachmentTile(st, tok, att, w, h, true)
		})
		return
	}
	ui.Dynamic(func() {
		_ = st.thumbRev.Get()
		ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
			for _, att := range atts {
				renderAttachmentTile(st, tok, att, 136, 96, true)
			}
		})
	})
}

func renderAttachmentTile(st *appStore, tok CatppuccinTokens, att model.AttachmentView, w, h float32, showMeta bool) {
	path := ""
	if st.ctrl != nil {
		if full, ok := desktopview.FindAttachmentInSnapshot(st.ctrl.Snapshot(), att.ID); ok {
			path = full.Path
		}
	}
	if path == "" {
		if draft, ok := st.findDraftAttachment(att.ID); ok {
			path = draft.Path
		}
	}
	bmp, ready, failed := requestThumbnail(st, att.ID, path)
	meta := formatAttachmentMeta(att)

	ui.Column().
		Label("View image "+att.Name).
		Tooltip(att.Name).
		Role(ui.RoleButton).
		Style(s.Width(w), s.Gap(5), s.Cursor(s.CursorPointer), s.NoShrink(true)).
		OnClick(func() { st.openImageViewer(att.ID) }).
		Children(func() {
			if ready && bmp.src != nil {
				src := bmp.src
				ui.Box().
					Style(
						s.Width(w), s.Height(h),
						s.Radius(radiusMD),
						s.Overflow(s.Clip),
						s.Background(tok.SurfaceLowest),
						s.BorderWidth(1), s.BorderColor(tok.OutlineVar),
						s.Hover(s.BorderColor(tok.Primary)),
					).
					Children(func() {
						ui.Image(func() ui.ImageSource { return src }).
							Fit(ui.Cover).
							Style(s.Width(s.Fill), s.Height(s.Fill))
					})
			} else if !failed {
				ui.Box().
					Style(
						s.Width(w), s.Height(h),
						s.Radius(radiusMD),
						s.Background(tok.SurfaceLowest),
						s.BorderWidth(1), s.BorderColor(tok.BorderSubtle),
						s.Align(s.Center), s.Justify(s.Center),
					).
					Children(func() {
						spinner(spinnerLG)
					})
			} else {
				ui.Row().
					Style(
						s.Width(s.Fill),
						s.Padding(8, 10),
						s.Radius(radiusMD),
						s.Background(tok.SurfaceContainer),
						s.BorderWidth(1), s.BorderColor(tok.OutlineVar),
						s.Align(s.Center), s.Gap(8),
						s.Hover(s.Background(tok.SurfaceHigh)),
					).
					Children(func() {
						ui.Box().
							Style(s.Width(28), s.Height(28), s.Radius(radiusSM), s.Background(tok.PrimaryContainer), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).
							Children(func() {
								icon("i-image", 14, tok.Primary)
							})
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip), s.Gap(1)).Children(func() {
							ui.Text(att.Name).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(tok.FG), styleTruncate)
							if meta != "" {
								ui.Text(meta).Style(s.FontSize(11), s.Font(fontMono), s.TextColor(tok.Faint), styleTruncate)
							}
						})
					})
				return
			}

			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8), s.Padding(1, 2, 0, 2)).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(4), s.Grow(1), s.MinWidth(0)).Children(func() {
					icon("i-image", 11, tok.Primary)
					ui.Text(att.Name).Style(s.FontSize(11), s.TextColor(tok.Muted), s.Grow(1), s.MinWidth(0), styleTruncate)
				})
				if showMeta && w >= 200 && meta != "" {
					ui.Text(meta).Style(s.FontSize(11), s.Font(fontMono), s.TextColor(tok.Faint), s.NoWrap(true), s.NoShrink(true))
				}
			})
		})
}
