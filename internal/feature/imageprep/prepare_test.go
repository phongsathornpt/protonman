package imageprep

import (
	"bytes"
	"container/list"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"testing"

	domain "github.com/phongsathornpt/protonman/pkg/proton-sdk/domain"
)

func pngDataURLPayload(t *testing.T, width, height int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 90, A: 255})
		}
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buffer.Bytes())
}

func TestOutputDimensionsMatchesPatchPolicy(t *testing.T) {
	policy := DefaultPolicy()
	for _, tc := range []struct {
		width, height int
		wantW, wantH  int
	}{
		{800, 600, 800, 600},
		{4000, 2000, 2048, 1024},
		{2000, 2000, 1600, 1600},
	} {
		gotW, gotH := OutputDimensions(tc.width, tc.height, policy)
		if gotW != tc.wantW || gotH != tc.wantH {
			t.Fatalf("OutputDimensions(%d,%d)=(%d,%d), want (%d,%d)", tc.width, tc.height, gotW, gotH, tc.wantW, tc.wantH)
		}
	}
}

func TestPreparePreservesSmallPNGBytes(t *testing.T) {
	data := pngDataURLPayload(t, 64, 64)
	prepared, err := Prepare("image/png", data, DefaultPolicy())
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Data != data {
		t.Fatal("small PNG was re-encoded despite fitting the prompt budget")
	}
	if prepared.Width != 64 || prepared.Height != 64 || prepared.Resized() {
		t.Fatalf("prepared = %+v", prepared)
	}
}

func TestPrepareMessagesResizesRequestCopyOnly(t *testing.T) {
	data := pngDataURLPayload(t, 2000, 2000)
	messages := []domain.Message{{
		Role:  domain.RoleUser,
		Parts: []domain.ContentPart{{Type: domain.ContentPartImage, MIMEType: "image/png", Data: data}},
	}}
	prepared, err := PrepareMessages(messages, DefaultPolicy())
	if err != nil {
		t.Fatal(err)
	}
	if messages[0].Parts[0].Data != data {
		t.Fatal("canonical source message was mutated")
	}
	if prepared[0].Parts[0].Data == data {
		t.Fatal("oversized image request copy was not transformed")
	}
	decoded, err := base64.StdEncoding.DecodeString(prepared[0].Parts[0].Data)
	if err != nil {
		t.Fatal(err)
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(decoded))
	if err != nil {
		t.Fatal(err)
	}
	if config.Width != 1600 || config.Height != 1600 {
		t.Fatalf("prepared dimensions = %dx%d, want 1600x1600", config.Width, config.Height)
	}
}

func TestPrepareMessagesSharesImmutableToolArguments(t *testing.T) {
	arguments := []byte(`{"path":"README.md"}`)
	messages := []domain.Message{{
		Role:  domain.RoleAssistant,
		Parts: []domain.ContentPart{{Type: domain.ContentPartText, Text: "reading"}},
		ToolCalls: []domain.ToolCall{{
			ID:        "call-1",
			Name:      "read",
			Arguments: arguments,
		}},
	}}
	prepared, err := PrepareMessages(messages, DefaultPolicy())
	if err != nil {
		t.Fatal(err)
	}
	if len(prepared) != 1 || len(prepared[0].ToolCalls) != 1 {
		t.Fatalf("prepared messages = %+v", prepared)
	}
	if string(prepared[0].ToolCalls[0].Arguments) != string(arguments) {
		t.Fatalf("prepared tool arguments = %s, want %s", prepared[0].ToolCalls[0].Arguments, arguments)
	}
	if &prepared[0].ToolCalls[0].Arguments[0] != &messages[0].ToolCalls[0].Arguments[0] {
		t.Fatal("PrepareMessages copied immutable tool-call arguments")
	}
	if prepared[0].Parts[0].Text != "reading" {
		t.Fatalf("prepared text part = %+v", prepared[0].Parts[0])
	}
}

func TestPrepareMessagesNoImagesReturnsIndependentSlice(t *testing.T) {
	messages := []domain.Message{{Role: domain.RoleUser, Content: "hi"}}
	prepared, err := PrepareMessages(messages, DefaultPolicy())
	if err != nil {
		t.Fatal(err)
	}
	prepared[0].Content = "changed"
	if messages[0].Content != "hi" {
		t.Fatal("prepared message slice aliases canonical history")
	}
}

func TestImagePrepareCacheEvictsBeyondEntryBudget(t *testing.T) {
	cache := imagePrepareCache{items: make(map[prepareCacheKey]*list.Element)}
	for index := 0; index < maxCacheEntries+4; index++ {
		key := prepareCacheKey{Digest: [32]byte{byte(index + 1)}}
		cache.put(key, Prepared{Data: "a"})
	}
	if len(cache.items) != maxCacheEntries || cache.lru.Len() != maxCacheEntries {
		t.Fatalf("cache entries = %d/%d, want %d", len(cache.items), cache.lru.Len(), maxCacheEntries)
	}
	if cache.bytes > maxCacheBytes {
		t.Fatalf("cache bytes = %d, want <= %d", cache.bytes, maxCacheBytes)
	}
}
