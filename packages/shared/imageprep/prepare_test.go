package imageprep

import (
	"bytes"
	"container/list"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"testing"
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
