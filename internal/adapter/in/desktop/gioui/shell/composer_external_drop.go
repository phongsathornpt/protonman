//go:build desktop || desktop_gio

package shell

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"os"
	"strings"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"

	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"

	"github.com/phongsathornpt/protonman/internal/adapter/in/desktop/gioui/component/uikit"
	"github.com/phongsathornpt/protonman/internal/feature/imageprep"
)

var externalDropMIMEPreference = []string{
	"text/uri-list",
	"image/png",
	"image/tiff",
	"image/jpeg",
	"image/gif",
	"image/webp",
}

type externalDropZone uint8

const (
	externalDropZoneNone externalDropZone = iota
	externalDropZoneComposer
	externalDropZoneTimeline
)

// externalDropZoneSnapshot is the immutable hit-test state published after
// each frame. The native drop policy reads it synchronously from the platform
// event thread, while the event loop reads it to resolve hover feedback.
type externalDropZoneSnapshot struct {
	composer    image.Rectangle
	timeline    image.Rectangle
	hasComposer bool
	hasTimeline bool
	enabled     bool
}

func rectContainsPoint(bounds image.Rectangle, pos f32.Point) bool {
	return pos.X >= float32(bounds.Min.X) && pos.X < float32(bounds.Max.X) &&
		pos.Y >= float32(bounds.Min.Y) && pos.Y < float32(bounds.Max.Y)
}

func (snap *externalDropZoneSnapshot) zoneAt(pos f32.Point) externalDropZone {
	if snap == nil || !snap.enabled {
		return externalDropZoneNone
	}
	// The composer is the most specific target when both regions overlap at
	// their shared border, so check it first.
	if snap.hasComposer && rectContainsPoint(snap.composer, pos) {
		return externalDropZoneComposer
	}
	if snap.hasTimeline && rectContainsPoint(snap.timeline, pos) {
		return externalDropZoneTimeline
	}
	return externalDropZoneNone
}

// ExternalDropMIMEType is consulted synchronously by the native drop backend on
// the platform event thread. It only reads the immutable hit-test snapshot
// published by layout and must stay allocation-free enough for that thread.
func (s *Shell) ExternalDropMIMEType(pos f32.Point, offered []string) string {
	snap := s.externalDropSnapshot.Load()
	if snap.zoneAt(pos) == externalDropZoneNone {
		return ""
	}
	for _, preferred := range externalDropMIMEPreference {
		for _, mime := range offered {
			if strings.EqualFold(baseMIMEType(mime), preferred) {
				return mime
			}
		}
	}
	return ""
}

func baseMIMEType(mime string) string {
	mime = strings.TrimSpace(mime)
	if index := strings.IndexByte(mime, ';'); index >= 0 {
		mime = strings.TrimSpace(mime[:index])
	}
	return mime
}

// RefreshExternalDropZones republishes the hit-test snapshot after the frame's
// input ops have been processed by the router.
func (s *Shell) RefreshExternalDropZones(src input.Source) {
	s.publishExternalDropZones(src)
}

func (s *Shell) publishExternalDropZones(src input.Source) {
	composerBounds, composerOK := src.TagBounds(&s.composerDropTag)
	timelineBounds, timelineOK := src.TagBounds(&s.transcriptDropTag)
	hasComposer := composerOK && !composerBounds.Empty()
	hasTimeline := timelineOK && !timelineBounds.Empty()
	enabled := s.externalDropEnabled && (hasComposer || hasTimeline)
	prev := s.externalDropSnapshot.Load()
	if prev != nil &&
		prev.composer == composerBounds && prev.hasComposer == hasComposer &&
		prev.timeline == timelineBounds && prev.hasTimeline == hasTimeline &&
		prev.enabled == enabled {
		return
	}
	s.externalDropSnapshot.Store(&externalDropZoneSnapshot{
		composer:    composerBounds,
		timeline:    timelineBounds,
		hasComposer: hasComposer,
		hasTimeline: hasTimeline,
		enabled:     enabled,
	})
}

// SetExternalDropHover resolves the active hover zone from the last published
// hit-test snapshot. Native drop events carry window-pixel positions.
func (s *Shell) SetExternalDropHover(pos f32.Point) {
	snap := s.externalDropSnapshot.Load()
	zone := snap.zoneAt(pos)
	if zone == externalDropZoneNone {
		s.ClearExternalDropHover()
		return
	}
	s.externalDropActive = true
	s.externalDropHoverZone = zone
}

func (s *Shell) ClearExternalDropHover() {
	s.externalDropActive = false
	s.externalDropHoverZone = externalDropZoneNone
}

// SetExternalDropActive is retained for callers and tests that drive the
// composer highlight directly. Native events use SetExternalDropHover.
func (s *Shell) SetExternalDropActive(active bool) {
	if !active {
		s.ClearExternalDropHover()
		return
	}
	s.externalDropActive = true
	s.externalDropHoverZone = externalDropZoneComposer
}

func (s *Shell) ExternalDropActive() bool {
	return s.externalDropActive
}

func (s *Shell) ExternalDropHoverZone() externalDropZone {
	return s.externalDropHoverZone
}

func (s *Shell) externalDropHovered(zone externalDropZone) bool {
	if !s.externalDropActive {
		return false
	}
	// Once the drag hovers either drop target, illuminate the timeline and the
	// composer together so the whole conversation reads as ready to receive
	// images. The resolved zone still drives hit-testing and drop routing.
	return zone == externalDropZoneComposer || zone == externalDropZoneTimeline
}

// externalDropTransitionState interpolates the dual drop overlay between hidden
// and fully presented. Entering and exiting use separate durations so dismissal
// feels immediately responsive while appearance stays smooth.
type externalDropTransitionState struct {
	value  float32
	target float32
	from   float32
	start  time.Time
}

const (
	externalDropEnterDuration = 180 * time.Millisecond
	externalDropExitDuration  = 120 * time.Millisecond
)

// externalDropOverlayProgress advances the shared overlay transition for the
// current frame and requests another frame while it is still animating. Both
// the timeline and composer overlays read the same value so they stay in sync.
func (s *Shell) externalDropOverlayProgress(gtx layout.Context) float32 {
	target := float32(0)
	if s.externalDropActive {
		target = 1
	}
	t := &s.externalDropTransition
	if target != t.target {
		t.from = t.value
		t.target = target
		t.start = gtx.Now
	}
	if t.value == t.target {
		return t.value
	}
	duration := externalDropEnterDuration
	if t.target < t.from {
		duration = externalDropExitDuration
	}
	if gtx.Now.IsZero() || t.start.IsZero() || duration <= 0 {
		t.value = t.target
		t.from = t.target
		return t.value
	}
	elapsed := float32(gtx.Now.Sub(t.start)) / float32(duration)
	if elapsed < 0 {
		elapsed = 0
	}
	if elapsed >= 1 {
		t.value = t.target
		t.from = t.target
		return t.value
	}
	t.value = t.from + (t.target-t.from)*uikit.EaseOutCubic(elapsed)
	gtx.Execute(op.InvalidateCmd{})
	return t.value
}

// HandleExternalDrop routes a completed native external drop through the same
// bounded image pipeline used by the picker and clipboard paste.
func (s *Shell) HandleExternalDrop(mime string, data []byte, err error) {
	s.ClearExternalDropHover()
	if err != nil {
		s.composerError = err.Error()
		return
	}
	base := strings.ToLower(baseMIMEType(mime))
	switch base {
	case "text/uri-list":
		paths := parseURIListPaths(data)
		if len(paths) == 0 {
			s.composerError = "drop contains no local file paths"
			return
		}
		s.startComposerImageTask(func() composerImageTaskResult {
			return prepareComposerImagePathBatch(paths, false)
		})
	case "image/png", "image/tiff", "image/jpeg", "image/gif", "image/webp":
		if len(data) == 0 {
			s.composerError = "dropped image is empty"
			return
		}
		payload := append([]byte(nil), data...)
		s.startComposerImageTask(func() composerImageTaskResult {
			path, err := writeDroppedImageTemp(payload)
			if err != nil {
				return composerImageTaskResult{err: err}
			}
			return prepareComposerCandidates([]composerImageCandidate{{Path: path, Temp: true}})
		})
	default:
		if strings.TrimSpace(mime) == "" {
			s.composerError = "unsupported dropped content"
		} else {
			s.composerError = fmt.Sprintf("unsupported dropped content: %s", baseMIMEType(mime))
		}
	}
}

func writeDroppedImageTemp(raw []byte) (string, error) {
	if len(raw) == 0 {
		return "", fmt.Errorf("dropped image is empty")
	}
	if len(raw) > imageprep.MaxSnapshotBytes {
		return "", fmt.Errorf("dropped image exceeds %d byte limit", imageprep.MaxSnapshotBytes)
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return "", fmt.Errorf("decode dropped image: %w", err)
	}
	if err := imageprep.ValidateSourceDimensions(config.Width, config.Height); err != nil {
		return "", fmt.Errorf("dropped image: %w", err)
	}
	data := raw
	if format != "png" {
		img, _, err := image.Decode(bytes.NewReader(raw))
		if err != nil {
			return "", fmt.Errorf("decode dropped image: %w", err)
		}
		var buffer bytes.Buffer
		if err := png.Encode(&buffer, img); err != nil {
			return "", fmt.Errorf("encode dropped image: %w", err)
		}
		if buffer.Len() > imageprep.MaxSnapshotBytes {
			return "", fmt.Errorf("dropped image exceeds %d byte limit", imageprep.MaxSnapshotBytes)
		}
		data = buffer.Bytes()
	}
	file, err := os.CreateTemp("", "protonman-drop-*.png")
	if err != nil {
		return "", fmt.Errorf("create dropped image temp file: %w", err)
	}
	path := file.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(path)
		}
	}()
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return "", fmt.Errorf("protect dropped image temp file: %w", err)
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return "", fmt.Errorf("write dropped image temp file: %w", err)
	}
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("close dropped image temp file: %w", err)
	}
	cleanup = false
	return path, nil
}
