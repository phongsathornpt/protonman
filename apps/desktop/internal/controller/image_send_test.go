//go:build desktop_mygo

package controller

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

type recordingTransport struct {
	mu      sync.Mutex
	calls   []recordedCall
	callCh  chan recordedCall
	failErr error
}

type recordedCall struct {
	method string
	params map[string]any
}

func (r *recordingTransport) Call(_ context.Context, method string, params any, result any) error {
	r.mu.Lock()
	var m map[string]any
	if pm, ok := params.(map[string]any); ok {
		m = pm
	}
	rec := recordedCall{method: method, params: m}
	r.calls = append(r.calls, rec)
	err := r.failErr
	r.mu.Unlock()
	if r.callCh != nil {
		r.callCh <- rec
	}
	if method == "session/prompt" && result != nil && err == nil {
		if res, ok := result.(*struct {
			StopReason string `json:"stopReason"`
		}); ok {
			res.StopReason = "end_turn"
		}
	}
	return err
}

func (r *recordingTransport) Notify(_ context.Context, _ string, _ any) error { return nil }
func (r *recordingTransport) SetRequestHandler(_ acpclient.RequestHandler)      {}
func (r *recordingTransport) Done() <-chan struct{}                             { return make(chan struct{}) }
func (r *recordingTransport) Close() error                                      { return nil }

func writeDistinctTestPNG(t *testing.T, path string, seed byte) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 20, 14))
	for y := 0; y < 14; y++ {
		for x := 0; x < 20; x++ {
			img.Set(x, y, color.NRGBA{R: seed, G: byte(x * 10), B: byte(y * 15), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSendExpandedPromptImageOnlySynthesizesMarkerAndSendsImage(t *testing.T) {
	ws := t.TempDir()
	imgPath := filepath.Join(ws, "only.png")
	writeDistinctTestPNG(t, imgPath, 42)

	tr := &recordingTransport{callCh: make(chan recordedCall, 4)}
	ctrl := newTestController()
	ctrl.client = tr
	ctrl.connection = ConnectionConnected
	ctrl.state.Sessions[0].Workspace = ws
	ctrl.features = acpAgentFeatures{SupportsPromptImage: true}

	errMsg := ctrl.SendExpandedPrompt(ExpandedPrompt{
		DisplayText: "",
		TurnPrompt:  "",
		Attachments: []desktopstate.AttachmentState{
			{ID: "a1", Name: "only.png", Path: imgPath, MIME: "image/png", Width: 20, Height: 14, Source: "file"},
		},
	})
	if errMsg != "" {
		t.Fatalf("SendExpandedPrompt image-only error = %q", errMsg)
	}
	var promptCall *recordedCall
	deadline := time.After(5 * time.Second)
	for promptCall == nil {
		select {
		case rec := <-tr.callCh:
			if rec.method == "session/prompt" {
				c := rec
				promptCall = &c
			}
		case <-deadline:
			t.Fatal("timed out waiting for session/prompt RPC for image-only send")
		}
	}
	ctrl.Close()
	blocks, _ := promptCall.params["prompt"].([]map[string]any)
	if len(blocks) != 2 || blocks[0]["type"] != "text" || blocks[1]["type"] != "image" {
		t.Fatalf("unexpected prompt blocks: %#v", blocks)
	}
	if !strings.Contains(blocks[0]["text"].(string), "[Attached: only.png]") {
		t.Fatalf("expected [Attached: only.png] marker, got %q", blocks[0]["text"])
	}
}

func TestSendExpandedPromptBlockedDoesNotDeclineQuestion(t *testing.T) {
	ctrl := newTestController()
	ctrl.connection = ConnectionReconnecting
	ctrl.state.Sessions[0].Workspace = t.TempDir()
	waiter := make(chan desktopstate.QuestionResponse, 1)
	ctrl.state.QuestionInbox = []desktopstate.QuestionRequest{{RequestID: "q-1", SessionID: "session-1", AgentID: ProtonmanAgentID}}
	ctrl.questionWait = map[string]chan desktopstate.QuestionResponse{"q-1": waiter}

	if errMsg := ctrl.SendExpandedPrompt(ExpandedPrompt{DisplayText: "hi", TurnPrompt: "hi"}); errMsg == "" {
		t.Fatal("expected blocked error when disconnected")
	}
	select {
	case resp := <-waiter:
		t.Fatalf("blocked send must not decline open question, got %#v", resp)
	default:
	}
}

func TestPreparePromptImageBlocksUsesSniffedMIMEBudgetAndPromotesClipboard(t *testing.T) {
	dir := t.TempDir()
	// PNG bytes stored under misleading .jpg extension.
	mismatched := filepath.Join(dir, "fake.jpg")
	writeDistinctTestPNG(t, mismatched, 77)

	second := filepath.Join(dir, "second.png")
	writeDistinctTestPNG(t, second, 155)

	// Clipboard temp file should be promoted into attachment cache and removed.
	clipRaw := writeDistinctTestPNG(t, filepath.Join(dir, "seed.png"), 200)
	clipFile, err := os.CreateTemp(dir, "protonman-clipboard-*.png")
	if err != nil {
		t.Fatal(err)
	}
	clipPath := clipFile.Name()
	if _, err := clipFile.Write(clipRaw); err != nil {
		t.Fatal(err)
	}
	_ = clipFile.Close()

	ctrl := newTestController()
	firstPrepared := base64.StdEncoding.EncodeToString(clipRaw)
	res := ctrl.preparePromptImageBlocksWithLimit([]desktopstate.AttachmentState{
		{ID: "m1", Name: "fake.jpg", Path: mismatched, MIME: "image/png", Source: "file"},
		{ID: "c1", Name: "clipboard.png", Path: clipPath, MIME: "image/png", Source: "clipboard"},
		{ID: "s2", Name: "second.png", Path: second, MIME: "image/png", Source: "file"},
	}, nil, true, len(firstPrepared)+10)

	if len(res.imageBlocks) != 1 {
		t.Fatalf("expected 1 image within budget, got %d (%#v)", len(res.imageBlocks), res.imageBlocks)
	}
	if res.imageBlocks[0]["mimeType"] != "image/png" {
		t.Fatalf("expected sniffed image/png MIME, got %v", res.imageBlocks[0]["mimeType"])
	}
	if !strings.Contains(res.warning, "exceeded") || len(res.notes) == 0 {
		t.Fatalf("expected budget warning and system note, got warning=%q notes=%v", res.warning, res.notes)
	}
	if _, err := os.Stat(clipPath); !os.IsNotExist(err) {
		t.Fatalf("expected clipboard temp file removed after promote: %v", err)
	}
	cachedPath := res.promotedPaths[clipPath]
	if cachedPath == "" {
		t.Fatalf("expected promoted cache path recorded for %s", clipPath)
	}
	if _, err := os.Stat(cachedPath); err != nil {
		t.Fatalf("promoted cache file missing: %v", err)
	}
}

func TestSteerPromptChecksSupportsImageAndEmitsNotice(t *testing.T) {
	ws := t.TempDir()
	imgPath := filepath.Join(ws, "steer.png")
	writeDistinctTestPNG(t, imgPath, 99)

	tr := &recordingTransport{}
	ctrl := newTestController()
	ctrl.client = tr
	ctrl.connection = ConnectionConnected
	ctrl.state.Sessions[0].Workspace = ws
	ctrl.features = acpAgentFeatures{SupportsPromptImage: false, SupportsSessionSteer: true}

	ctrl.steerPrompt(tr, ctrl.state.Sessions[0], ExpandedPrompt{
		DisplayText: "[Attached: steer.png]",
		TurnPrompt:  "",
		Attachments: []desktopstate.AttachmentState{
			{ID: "st1", Name: "steer.png", Path: imgPath, MIME: "image/png", Source: "file"},
		},
	})

	tr.mu.Lock()
	calls := len(tr.calls)
	tr.mu.Unlock()
	if calls != 0 {
		t.Fatalf("expected empty unsupported image-only steer to skip RPC, got %d calls", calls)
	}
	foundNotice := false
	for _, item := range ctrl.state.Sessions[0].Timeline {
		if item.Kind == desktopstate.TimelineStatus && item.Title == "Image attachment omitted" && strings.Contains(item.Text, "does not support image prompts") {
			foundNotice = true
			break
		}
	}
	if !foundNotice {
		t.Fatalf("expected Image attachment omitted notice in timeline, got %#v", ctrl.state.Sessions[0].Timeline)
	}
}

func TestExpandPromptWithAttachmentsPreservesMetadataAndExtensionless(t *testing.T) {
	ws := t.TempDir()
	extless := filepath.Join(ws, "pasted-blob")
	raw := writeDistinctTestPNG(t, extless, 123)

	expanded, err := ExpandPromptWithAttachments("@strength inspect this", ws, []desktopstate.AttachmentState{
		{
			ID:        "draft-extless",
			Name:      "pasted-blob",
			Path:      extless,
			MIME:      "image/png",
			Width:     20,
			Height:    14,
			SizeBytes: int64(len(raw)),
			Source:    "file",
		},
	})
	if err != nil {
		t.Fatalf("ExpandPromptWithAttachments: %v", err)
	}
	if len(expanded.Attachments) != 1 || expanded.Attachments[0].MIME != "image/png" || expanded.Attachments[0].Width != 20 || expanded.Attachments[0].ID != "draft-extless" {
		t.Fatalf("attachment metadata lost: %#v", expanded.Attachments)
	}
	if !strings.Contains(expanded.DisplayText, "[Attached: pasted-blob]") {
		t.Fatalf("missing [Attached:] marker: %q", expanded.DisplayText)
	}
	if len(expanded.MentionedAgents) != 1 || expanded.MentionedAgents[0] != "strength" {
		t.Fatalf("expected @strength mention expanded, got %#v", expanded.MentionedAgents)
	}
}
