//go:build desktop || desktop_gio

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
	"testing"

	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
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
