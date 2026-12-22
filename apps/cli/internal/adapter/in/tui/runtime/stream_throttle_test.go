package runtime

import (
	"context"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/app"
)

func TestStreamRefreshCoalescesTextDeltas(t *testing.T) {
	m := newBubbleModel(context.Background(), nil, nil, nil, nil, newPermissionBridge(), "/tmp/proton")
	m.busy = true
	textBatch := []app.Event{{Kind: app.EventTextDelta, Text: "hello"}}

	if !m.streamRefreshDue(textBatch) {
		t.Fatal("first streaming batch must refresh")
	}
	if m.streamRefreshDue(textBatch) {
		t.Fatal("immediate second streaming batch must be coalesced")
	}
	if m.streamRefreshDue([]app.Event{{Kind: app.EventReasoningDelta, Text: "hmm"}}) {
		t.Fatal("reasoning deltas must coalesce like text deltas")
	}
	if !m.streamRefreshDue([]app.Event{{Kind: app.EventToolCall}}) {
		t.Fatal("non-streaming batches must always flush")
	}
	if !m.streamRefreshDue(nil) {
		t.Fatal("empty batches must flush (terminal safety)")
	}
}

func TestStreamRefreshDisabledWhenIdle(t *testing.T) {
	m := newBubbleModel(context.Background(), nil, nil, nil, nil, newPermissionBridge(), "/tmp/proton")
	m.busy = false
	if !m.streamRefreshDue([]app.Event{{Kind: app.EventTextDelta, Text: "hello"}}) {
		t.Fatal("idle model must always refresh")
	}
}
