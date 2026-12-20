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

	"golang.design/x/clipboard"
	xdraw "golang.org/x/image/draw"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/controller"
	"github.com/phongsathornpt/protonman/internal/base/pathutil"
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
	Path      string
	Name      string
	Width     int
	Height    int
	SizeBytes int64
	MIME      string
	Format    string
	Temp      bool
	Thumb     image.Image
	ThumbOp   paint.ImageOp
}

const maxQueuedComposerImageJobs = 8

type composerImageFailure struct {
	Name string
	Err  error
}

type composerImageTaskResult struct {
	sessionKey  string
	attachments []composerImageAttachment
	failures    []composerImageFailure
	err         error
	text        string
	hasText     bool
}

type composerImageJob struct {
	sessionKey string
	run        func() composerImageTaskResult
}

type composerImageCandidate struct {
	Path string
	Temp bool
}

type composerClipboardContentKind uint8

const (
	composerClipboardEmpty composerClipboardContentKind = iota
	composerClipboardFiles
	composerClipboardImageTemp
	composerClipboardText
	composerClipboardFailures
)

type composerClipboardContent struct {
	kind     composerClipboardContentKind
	paths    []string
	tempPath string
	temp     bool
	text     string
	failures []composerImageFailure
	err      error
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
	return pathutil.IsSupportedImage(path)
}

func imageFormatLabel(mime string, path string) string {
	value := strings.ToLower(strings.TrimSpace(mime))
	switch {
	case strings.Contains(value, "png") || strings.EqualFold(filepath.Ext(path), ".png"):
		return "PNG"
	case strings.Contains(value, "jpeg") || strings.Contains(value, "jpg") || strings.EqualFold(filepath.Ext(path), ".jpg") || strings.EqualFold(filepath.Ext(path), ".jpeg"):
		return "JPEG"
	case strings.Contains(value, "gif") || strings.EqualFold(filepath.Ext(path), ".gif"):
		return "GIF"
	case strings.Contains(value, "webp") || strings.EqualFold(filepath.Ext(path), ".webp"):
		return "WEBP"
	default:
		return strings.ToUpper(strings.TrimPrefix(filepath.Ext(path), "."))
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
		Path:      path,
		Name:      filepath.Base(path),
		Width:     snapshot.Width,
		Height:    snapshot.Height,
		SizeBytes: int64(len(snapshot.Bytes)),
		MIME:      snapshot.MIMEType,
		Format:    imageFormatLabel(snapshot.MIMEType, path),
		Temp:      temp,
		Thumb:     thumb,
		ThumbOp:   thumbOp,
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
		return fmt.Errorf("attach up to %d images", maxComposerImages)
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

func prepareComposerCandidates(candidates []composerImageCandidate) composerImageTaskResult {
	var result composerImageTaskResult
	seen := make(map[string]bool, len(candidates))
	for _, candidate := range candidates {
		path := strings.TrimSpace(candidate.Path)
		if path == "" {
			continue
		}
		clean := filepath.Clean(path)
		if seen[clean] {
			if candidate.Temp {
				_ = os.Remove(path)
			}
			continue
		}
		seen[clean] = true
		attachment, err := prepareComposerImage(path, candidate.Temp)
		if err != nil {
			if candidate.Temp {
				_ = os.Remove(path)
			}
			result.failures = append(result.failures, composerImageFailure{
				Name: filepath.Base(path),
				Err:  err,
			})
			continue
		}
		result.attachments = append(result.attachments, attachment)
	}
	return result
}

func prepareComposerImagePathBatch(paths []string, temp bool) composerImageTaskResult {
	candidates := make([]composerImageCandidate, 0, len(paths))
	for _, raw := range paths {
		if path := strings.TrimSpace(raw); path != "" {
			candidates = append(candidates, composerImageCandidate{Path: path, Temp: temp})
		}
	}
	return prepareComposerCandidates(candidates)
}

func summarizeComposerImageFailures(added int, failures []composerImageFailure) string {
	if len(failures) == 0 {
		return ""
	}
	first := "image failed"
	if err := failures[0].Err; err != nil {
		first = err.Error()
	}
	switch {
	case len(failures) == 1 && added == 0:
		return first
	case len(failures) == 1:
		return fmt.Sprintf("attached %d; skipped: %s", added, first)
	case added == 0:
		return fmt.Sprintf("%d images failed: %s", len(failures), first)
	default:
		return fmt.Sprintf("attached %d; %d images failed: %s", added, len(failures), first)
	}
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
		return prepareComposerImagePathBatch(paths, false)
	})
}

func (s *Shell) readClipboardImagePath() (string, bool, error) {
	if s.readClipboardImage != nil {
		return s.readClipboardImage()
	}
	return defaultReadClipboardImagePath()
}

func (s *Shell) readComposerClipboardContent() composerClipboardContent {
	if s.readClipboardContent != nil {
		return s.readClipboardContent()
	}
	return s.defaultReadComposerClipboardContent()
}

func (s *Shell) displayClipboardText() string {
	if s.readClipboardText != nil {
		return s.readClipboardText()
	}
	if err := clipboard.Init(); err != nil {
		return ""
	}
	raw := clipboard.Read(clipboard.FmtText)
	if len(raw) == 0 {
		return ""
	}
	return string(raw)
}

func (s *Shell) defaultReadComposerClipboardContent() composerClipboardContent {
	// Classification precedence for mixed clipboard payloads:
	// local image files > raw image data > plain text.
	var paths []string
	switch {
	case s.readClipboardFilePaths != nil:
		paths, _ = s.readClipboardFilePaths()
	case s.readClipboardImage == nil:
		// Only probe the host file list when tests have not injected an image
		// seam; injected seams keep clipboard classification deterministic.
		paths, _ = readClipboardFilePaths()
	}
	if len(paths) > 0 {
		for _, raw := range paths {
			if supportedComposerImagePath(strings.TrimSpace(raw)) {
				return composerClipboardContent{kind: composerClipboardFiles, paths: paths}
			}
		}
		// Unsupported file lists are not image candidates; fall through to raw
		// image data and then plain text.
	}
	if s.readClipboardImage != nil || s.readClipboardFilePaths == nil {
		path, temp, err := s.readClipboardImagePath()
		if err != nil {
			if temp && strings.TrimSpace(path) != "" {
				_ = os.Remove(path)
			}
			return composerClipboardContent{err: err}
		}
		if strings.TrimSpace(path) != "" {
			return composerClipboardContent{kind: composerClipboardImageTemp, tempPath: path, temp: temp}
		}
	}
	if text := s.displayClipboardText(); text != "" {
		return composerClipboardContent{kind: composerClipboardText, text: text}
	}
	return composerClipboardContent{kind: composerClipboardEmpty}
}

func composerImageTaskFromClipboard(content composerClipboardContent) composerImageTaskResult {
	if content.err != nil {
		return composerImageTaskResult{err: content.err}
	}
	switch content.kind {
	case composerClipboardFiles:
		return prepareComposerImagePathBatch(content.paths, false)
	case composerClipboardImageTemp:
		if strings.TrimSpace(content.tempPath) == "" {
			if content.temp {
				_ = os.Remove(content.tempPath)
			}
			return composerImageTaskResult{}
		}
		return prepareComposerCandidates([]composerImageCandidate{{Path: content.tempPath, Temp: content.temp}})
	case composerClipboardFailures:
		return composerImageTaskResult{failures: content.failures}
	case composerClipboardText:
		return composerImageTaskResult{text: content.text, hasText: true}
	default:
		return composerImageTaskResult{}
	}
}

func (s *Shell) startComposerClipboardPaste() {
	s.startComposerImageTask(func() composerImageTaskResult {
		return composerImageTaskFromClipboard(s.readComposerClipboardContent())
	})
}

// startComposerClipboardImagePaste is the paste alias retained for callers that
// probe clipboard images directly. It now flows through unified paste
// classification so local image files win over raw image data and text.
func (s *Shell) startComposerClipboardImagePaste() {
	s.startComposerClipboardPaste()
}

func (s *Shell) startComposerImageTask(run func() composerImageTaskResult) {
	if len(s.imageJobs) >= maxQueuedComposerImageJobs {
		s.composerError = "too many image operations"
		return
	}
	job := composerImageJob{
		sessionKey: s.activeComposerSessionKey(),
		run:        run,
	}
	s.imageJobs = append(s.imageJobs, job)
	s.imageTaskPending = true
	s.pumpComposerImageJobs()
}

func (s *Shell) pumpComposerImageJobs() {
	if s.imageTaskResult != nil {
		return
	}
	if len(s.imageJobs) == 0 {
		s.imageTaskPending = false
		return
	}
	job := s.imageJobs[0]
	s.imageJobs[0] = composerImageJob{}
	s.imageJobs = s.imageJobs[1:]
	ch := make(chan composerImageTaskResult, 1)
	s.imageTaskResult = ch
	s.imageTaskPending = true
	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				ch <- composerImageTaskResult{
					sessionKey: job.sessionKey,
					err:        fmt.Errorf("image task failed: %v", recovered),
				}
			}
		}()
		result := job.run()
		result.sessionKey = job.sessionKey
		ch <- result
	}()
}

func (s *Shell) pollComposerImageTasks(gtx layout.Context) {
	if s.imageTaskResult == nil {
		if s.imageTaskPending {
			s.pumpComposerImageJobs()
			gtx.Execute(op.InvalidateCmd{})
		}
		return
	}
	select {
	case result := <-s.imageTaskResult:
		s.imageTaskResult = nil
		s.applyComposerImageTask(result)
		s.pumpComposerImageJobs()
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
	if result.hasText {
		if !s.conversationUI.Editor().ReadOnly && s.conversationUI.Editor().Insert(result.text) > 0 {
			s.invalidateComposerText()
			s.mentionStateDirty = true
			s.refreshMentionState(s.activeWorkspace)
			s.composerError = ""
		}
	}
	if result.err != nil && len(result.attachments) == 0 {
		s.composerError = result.err.Error()
		return
	}
	added := 0
	if len(result.attachments) > 0 {
		if err := s.addComposerImages(result.attachments); err != nil {
			s.composerError = err.Error()
			return
		}
		added = len(result.attachments)
	}
	if result.err != nil {
		s.composerError = result.err.Error()
		return
	}
	if len(result.failures) > 0 {
		s.composerError = summarizeComposerImageFailures(added, result.failures)
		return
	}
	if added > 0 || result.hasText {
		s.composerError = ""
	}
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
					btn := &s.composerImageOpenButtons[index]
					if btn.Clicked(gtx) {
						s.openComposerImageViewer(index)
					}
					semantic.Button.Add(gtx.Ops)
					semantic.DescriptionOp("Open image " + attachment.Name).Add(gtx.Ops)
					return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return s.layoutComposerImageThumb(gtx, attachment)
					})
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
	size := btnGtx.Dp(28)
	btnGtx.Constraints.Min = image.Pt(size, size)
	btnGtx.Constraints.Max = image.Pt(size, size)
	background := s.theme.Colors.SurfaceContainerHigh
	foreground := s.theme.Colors.OnSurface
	if !enabled {
		background = s.theme.Colors.SurfaceContainerLow
		foreground = s.theme.Colors.OutlineVariant
	} else if button.Pressed() {
		background = s.theme.Colors.SurfaceContainerHighest
		foreground = s.theme.Colors.OnSurface
	} else if button.Hovered() {
		background = s.theme.Colors.SurfaceContainerHighest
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
				return uikit.LayoutActionIcon(gtx, uikit.KindImage, 15, foreground)
			})
		}
		return s.roundedSurface(gtx, shapeFull, background, content)
	})
	if enabled && btnGtx.Focused(button) {
		widget.Border{Color: uikit.WithAlpha(s.theme.Colors.Secondary, 0.65), CornerRadius: shapeFull, Width: 1}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: dims.Size}
		})
	}
	return dims
}
