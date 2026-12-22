//go:build desktop_wails

package controller

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

func writeTestPNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 24, 18))
	img.Set(2, 3, color.NRGBA{R: 200, G: 120, B: 220, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPromptAttachmentsFromPathsExtractsMetadata(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mocha.png")
	writeTestPNG(t, path)
	attachments := PromptAttachmentsFromPaths([]string{path, path, "  "})
	if len(attachments) != 1 {
		t.Fatalf("attachments = %#v", attachments)
	}
	att := attachments[0]
	if att.Name != "mocha.png" || att.Path != path || att.Width != 24 || att.Height != 18 || att.SizeBytes <= 0 {
		t.Fatalf("attachment metadata = %#v", att)
	}
	if att.MIME != "image/png" || att.Format != "PNG" || att.Source != "Composer attachment" {
		t.Fatalf("attachment format metadata = %#v", att)
	}
	if att.ID == "" || att.ID == path || strings.ContainsAny(att.ID, "/\\") || strings.Contains(att.ID, "..") {
		t.Fatalf("attachment ID must be opaque and path-safe, got %q", att.ID)
	}
	again := PromptAttachmentsFromPaths([]string{filepath.Join(filepath.Dir(path), ".", filepath.Base(path))})
	if len(again) != 1 || again[0].ID != att.ID {
		t.Fatalf("attachment ID not deterministic: got %#v, want %q", again, att.ID)
	}
}

func TestAttachmentFromImageContentMaterializesBoundedCache(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.png")
	writeTestPNG(t, path)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	content, _ := json.Marshal(map[string]any{
		"type": "image", "mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(raw),
	})
	att, ok := attachmentFromImageContent(content)
	if !ok {
		t.Fatal("expected replay image content to materialize")
	}
	if att.Width != 24 || att.Height != 18 || att.Format != "PNG" || att.MIME != "image/png" {
		t.Fatalf("attachment = %#v", att)
	}
	if att.Path == "" || att.SizeBytes != int64(len(raw)) {
		t.Fatalf("cached attachment path/size = %#v", att)
	}
	cached, err := os.ReadFile(att.Path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(cached, raw) {
		t.Fatal("cached attachment bytes differ from source")
	}
	if _, ok := attachmentFromImageContent(json.RawMessage(`{"type":"text","text":"hello"}`)); ok {
		t.Fatal("text block must not become an image attachment")
	}
}

func TestUserMessageImageChunkBecomesAttachmentTimelineItem(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shot.png")
	writeTestPNG(t, path)
	raw, _ := os.ReadFile(path)
	content, _ := json.Marshal(map[string]any{
		"type": "image", "mimeType": "image/png", "data": base64.StdEncoding.EncodeToString(raw),
	})
	ctrl := newTestController()
	payload := sessionUpdatePayload{
		SessionID: "session-1",
		Update: sessionUpdatePayloadUpdate{
			Kind:    "user_message_chunk",
			Content: content,
		},
	}
	event, ok := ctrl.eventsForSessionUpdateLocked(payload, desktopstate.SessionUpdate{
		AgentID: ProtonmanAgentID, SessionID: "session-1", Kind: "user_message_chunk",
	})
	if !ok {
		t.Fatal("image user_message_chunk was dropped")
	}
	if event.Item.Kind != desktopstate.TimelineUser || len(event.Item.Attachments) != 1 {
		t.Fatalf("event item = %#v", event.Item)
	}
	if event.Item.Attachments[0].Name == "" || event.Item.Attachments[0].Path == "" {
		t.Fatalf("attachment = %#v", event.Item.Attachments[0])
	}
}

func TestAttachmentsFromImageContentSupportsMultipleAndBoundedDecode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shot.png")
	writeTestPNG(t, path)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	encoded := base64.StdEncoding.EncodeToString(raw)
	content, _ := json.Marshal([]map[string]any{
		{"type": "text", "text": "ignore"},
		{"type": "image", "name": "one.png", "mimeType": "image/png", "data": encoded},
		{"type": "image", "name": "two.png", "mimeType": "image/png", "data": encoded},
	})
	attachments := attachmentsFromImageContent(content)
	if len(attachments) != 2 || attachments[0].Name != "one.png" || attachments[1].Name != "two.png" {
		t.Fatalf("attachments = %#v", attachments)
	}
	if _, err := decodeBase64Bounded(encoded, len(raw)-1); err == nil {
		t.Fatal("expected bounded base64 decode failure")
	}
}

func TestPruneAttachmentCachePreservesNewestAndEvictsExpiredAndOverLimit(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	oldFile := filepath.Join(dir, "old.png")
	midFile := filepath.Join(dir, "mid.png")
	keepFile := filepath.Join(dir, "keep.png")
	for _, spec := range []struct {
		path string
		age  time.Duration
	}{
		{oldFile, 20 * 24 * time.Hour},
		{midFile, 2 * time.Hour},
		{keepFile, 1 * time.Second},
	} {
		if err := os.WriteFile(spec.path, []byte("123456"), 0o600); err != nil {
			t.Fatal(err)
		}
		mod := now.Add(-spec.age)
		if err := os.Chtimes(spec.path, mod, mod); err != nil {
			t.Fatal(err)
		}
	}
	pruneAttachmentCache(dir, keepFile, 1, 100, 14*24*time.Hour, now)
	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Fatalf("expired file was not removed: %v", err)
	}
	if _, err := os.Stat(midFile); !os.IsNotExist(err) {
		t.Fatalf("over-limit older file was not removed: %v", err)
	}
	if _, err := os.Stat(keepFile); err != nil {
		t.Fatalf("keepFile should be preserved: %v", err)
	}
}
