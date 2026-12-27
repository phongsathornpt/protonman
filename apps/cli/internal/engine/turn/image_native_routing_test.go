package turn

import (
	"context"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/model"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/prompt"
	domain "github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

type visionScriptedClient struct {
	*scriptedClient
}

func (*visionScriptedClient) Capabilities() domain.ModelCapabilities {
	return domain.ModelCapabilities{Streaming: true, Tools: true, Vision: true}
}

func TestLoopRoutesAttachedImageAsNativeMultimodalInput(t *testing.T) {
	base := &scriptedClient{streams: []scriptedStreamSpec{{events: []domain.Event{
		{Kind: domain.EventTextDelta, Text: "done"},
		{Kind: domain.EventFinish, FinishReason: domain.FinishStop},
	}}}}
	client := &visionScriptedClient{scriptedClient: base}
	loop, _ := newTestLoop(t, client, permission.ActionAllow, WithSystemPromptSpec(prompt.Spec{}))

	imageData := encodedBlankPNG(t, 32, 32)
	_, err := loop.Run(context.Background(), []model.Message{{
		Role:    model.RoleUser,
		Content: "inspect this screenshot",
		Parts: []model.ContentPart{
			{Type: model.ContentPartImage, MIMEType: "image/png", Data: imageData},
			{Type: model.ContentPartText, Text: "inspect this screenshot"},
		},
	}}, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(base.requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(base.requests))
	}

	request := base.requests[0]
	if len(request.Messages) < 2 || request.Messages[0].Role != model.RoleSystem {
		t.Fatalf("request messages = %#v, want managed system prompt followed by user input", request.Messages)
	}
	systemPrompt := request.Messages[0].Content
	for _, want := range []string{
		"native multimodal input",
		"Do not use read, bash, Python, OCR, or another tool merely to inspect an image",
		"Never convert an attached image into text through Python",
	} {
		if !strings.Contains(systemPrompt, want) {
			t.Fatalf("system prompt missing %q:\n%s", want, systemPrompt)
		}
	}
	if roleIdx, imgIdx := strings.Index(systemPrompt, "# Role"), strings.Index(systemPrompt, "# Attached Images"); roleIdx >= 0 && imgIdx >= 0 && imgIdx < roleIdx {
		t.Fatalf("# Attached Images appeared before # Role:\n%s", systemPrompt)
	}

	// Verify attaching an image does not shift bytes before # Attached Images.
	spec := prompt.Spec{
		Role:       "bounded role",
		ActiveGoal: "stable goal",
	}
	prefixBase := &scriptedClient{streams: []scriptedStreamSpec{
		{events: []domain.Event{
			{Kind: domain.EventTextDelta, Text: "text done"},
			{Kind: domain.EventFinish, FinishReason: domain.FinishStop},
		}},
		{events: []domain.Event{
			{Kind: domain.EventTextDelta, Text: "image done"},
			{Kind: domain.EventFinish, FinishReason: domain.FinishStop},
		}},
	}}
	prefixClient := &visionScriptedClient{scriptedClient: prefixBase}
	loopWithSpec, _ := newTestLoop(t, prefixClient, permission.ActionAllow, WithSystemPromptSpec(spec))
	if _, err := loopWithSpec.Run(context.Background(), []model.Message{{Role: model.RoleUser, Content: "text only"}}, nil); err != nil {
		t.Fatalf("text Run() error = %v", err)
	}
	if _, err := loopWithSpec.Run(context.Background(), []model.Message{{
		Role:    model.RoleUser,
		Content: "with image",
		Parts: []model.ContentPart{
			{Type: model.ContentPartImage, MIMEType: "image/png", Data: imageData},
			{Type: model.ContentPartText, Text: "with image"},
		},
	}}, nil); err != nil {
		t.Fatalf("image Run() error = %v", err)
	}
	if len(prefixBase.requests) != 2 {
		t.Fatalf("spec requests = %d, want 2", len(prefixBase.requests))
	}
	withoutImg := prefixBase.requests[0].Messages[0].Content
	withImg := prefixBase.requests[1].Messages[0].Content
	withoutBody := strings.TrimSuffix(withoutImg, "\n</proton-system-prompt>")
	boundary := strings.Index(withImg, "# Attached Images")
	if boundary < 0 {
		t.Fatalf("image request missing # Attached Images:\n%s", withImg)
	}
	if goalIdx := strings.Index(withImg, "# Active Goal"); goalIdx < 0 || boundary < goalIdx {
		t.Fatalf("# Attached Images (%d) must appear after # Active Goal (%d):\n%s", boundary, goalIdx, withImg)
	}
	if !strings.HasPrefix(withImg, withoutBody+"\n\n# Attached Images") {
		t.Fatalf("# Attached Images shifted earlier sections:\n--- without ---\n%s\n--- with ---\n%s", withoutImg, withImg)
	}

	foundImage := false
	for _, message := range request.Messages {
		for _, part := range message.Parts {
			if part.Type == model.ContentPartImage && part.MIMEType == "image/png" && part.Data != "" {
				foundImage = true
			}
		}
	}
	if !foundImage {
		t.Fatalf("native image content part was not preserved in model request: %#v", request.Messages)
	}
}

func TestTextOnlyTurnDoesNotInjectAttachedImagePolicy(t *testing.T) {
	base := &scriptedClient{streams: []scriptedStreamSpec{{events: []domain.Event{
		{Kind: domain.EventTextDelta, Text: "done"},
		{Kind: domain.EventFinish, FinishReason: domain.FinishStop},
	}}}}
	client := &visionScriptedClient{scriptedClient: base}
	loop, _ := newTestLoop(t, client, permission.ActionAllow, WithSystemPromptSpec(prompt.Spec{}))

	_, err := loop.Run(context.Background(), []model.Message{{Role: model.RoleUser, Content: "inspect the repository"}}, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(base.requests) != 1 || len(base.requests[0].Messages) == 0 {
		t.Fatalf("requests = %#v", base.requests)
	}
	if strings.Contains(base.requests[0].Messages[0].Content, "# Attached Images") {
		t.Fatalf("text-only prompt unexpectedly contains attached-image policy: %s", base.requests[0].Messages[0].Content)
	}
}

func TestHistoricalImageDoesNotInjectAttachedImagePolicyIntoCurrentTextTurn(t *testing.T) {
	base := &scriptedClient{streams: []scriptedStreamSpec{{events: []domain.Event{
		{Kind: domain.EventTextDelta, Text: "done"},
		{Kind: domain.EventFinish, FinishReason: domain.FinishStop},
	}}}}
	client := &visionScriptedClient{scriptedClient: base}
	loop, _ := newTestLoop(t, client, permission.ActionAllow, WithSystemPromptSpec(prompt.Spec{}))

	imageData := encodedBlankPNG(t, 32, 32)
	_, err := loop.Run(context.Background(), []model.Message{
		{
			Role:    model.RoleUser,
			Content: "inspect this screenshot",
			Parts: []model.ContentPart{
				{Type: model.ContentPartImage, MIMEType: "image/png", Data: imageData},
				{Type: model.ContentPartText, Text: "inspect this screenshot"},
			},
		},
		{Role: model.RoleAssistant, Content: "the screenshot contains a toolbar"},
		{Role: model.RoleUser, Content: "now inspect the repository"},
	}, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(base.requests) != 1 || len(base.requests[0].Messages) == 0 {
		t.Fatalf("requests = %#v", base.requests)
	}
	if strings.Contains(base.requests[0].Messages[0].Content, "# Attached Images") {
		t.Fatalf("historical image leaked attached-image policy into current text turn: %s", base.requests[0].Messages[0].Content)
	}
}
