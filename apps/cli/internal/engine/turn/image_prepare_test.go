package turn

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"testing"

	domain "github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/shared/imageprep"
)

func testPNGPayload(t *testing.T, width, height int) string {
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

func TestPrepareMessagesImagesResizesRequestCopyOnly(t *testing.T) {
	data := testPNGPayload(t, 2000, 2000)
	messages := []domain.Message{{
		Role:  domain.RoleUser,
		Parts: []domain.ContentPart{{Type: domain.ContentPartImage, MIMEType: "image/png", Data: data}},
	}}
	prepared, err := prepareMessagesImages(messages, imageprep.DefaultPolicy())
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

func TestPrepareMessagesImagesSharesImmutableToolArguments(t *testing.T) {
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
	prepared, err := prepareMessagesImages(messages, imageprep.DefaultPolicy())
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
		t.Fatal("prepareMessagesImages copied immutable tool-call arguments")
	}
	if prepared[0].Parts[0].Text != "reading" {
		t.Fatalf("prepared text part = %+v", prepared[0].Parts[0])
	}
}

func TestPrepareMessagesImagesNoImagesReturnsIndependentSlice(t *testing.T) {
	messages := []domain.Message{{Role: domain.RoleUser, Content: "hi"}}
	prepared, err := prepareMessagesImages(messages, imageprep.DefaultPolicy())
	if err != nil {
		t.Fatal(err)
	}
	prepared[0].Content = "changed"
	if messages[0].Content != "hi" {
		t.Fatal("prepared message slice aliases canonical history")
	}
}
