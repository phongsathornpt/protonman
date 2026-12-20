//go:build desktop || desktop_gio

package shell

import (
	"image"
	"math"
	"testing"
	"time"

	"gioui.org/layout"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func TestParseAssistantThinking(t *testing.T) {
	tests := []struct {
		name         string
		input        string
		wantThinking bool
		wantDone     bool
		wantThink    string
		wantResp     string
	}{
		{
			name:         "plain text without thinking",
			input:        "Hello, how can I help you?",
			wantThinking: false,
			wantDone:     false,
			wantThink:    "",
			wantResp:     "Hello, how can I help you?",
		},
		{
			name:         "complete thinking block",
			input:        "<think>\nNeed to check the repo structure.\n</think>\nHere is the answer.",
			wantThinking: true,
			wantDone:     true,
			wantThink:    "Need to check the repo structure.",
			wantResp:     "Here is the answer.",
		},
		{
			name:         "streaming unclosed thinking",
			input:        "<think>\nStill reasoning about this difficult problem...",
			wantThinking: true,
			wantDone:     false,
			wantThink:    "Still reasoning about this difficult problem...",
			wantResp:     "",
		},
		{
			name:         "thinking with empty response",
			input:        "<think>Done reasoning</think>",
			wantThinking: true,
			wantDone:     true,
			wantThink:    "Done reasoning",
			wantResp:     "",
		},
		{
			name:         "text before and after thinking",
			input:        "Prefix<think>Middle thought</think>Suffix",
			wantThinking: true,
			wantDone:     true,
			wantThink:    "Middle thought",
			wantResp:     "Prefix\n\nSuffix",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := parseAssistantThinking(tc.input)
			if got.hasThinking != tc.wantThinking {
				t.Errorf("hasThinking = %v, want %v", got.hasThinking, tc.wantThinking)
			}
			if got.thinkingDone != tc.wantDone {
				t.Errorf("thinkingDone = %v, want %v", got.thinkingDone, tc.wantDone)
			}
			if got.thinkingText != tc.wantThink {
				t.Errorf("thinkingText = %q, want %q", got.thinkingText, tc.wantThink)
			}
			if got.responseText != tc.wantResp {
				t.Errorf("responseText = %q, want %q", got.responseText, tc.wantResp)
			}
		})
	}
}

func TestAnimPhaseIsMonotonicAndBounded(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	base := time.Unix(100, 0)
	period := 900 * time.Millisecond

	if got := view.animPhase(base, period); got != 0 {
		t.Fatalf("initial phase = %v, want 0", got)
	}
	if got := view.animPhase(base.Add(450*time.Millisecond), period); math.Abs(got-0.5) > 1e-6 {
		t.Fatalf("half-period phase = %v, want 0.5", got)
	}
	if got := view.animPhase(base.Add(1125*time.Millisecond), period); math.Abs(got-0.25) > 1e-6 {
		t.Fatalf("wrapped phase = %v, want 0.25", got)
	}
	// Earlier timestamp must wrap into [0, 1), never return a negative phase.
	earlier := view.animPhase(base.Add(-225*time.Millisecond), period)
	if earlier < 0 || earlier >= 1 || math.Abs(earlier-0.75) > 1e-6 {
		t.Fatalf("earlier timestamp phase = %v, want 0.75", earlier)
	}
}

func TestRequestAnimFrameDeduplicatesPerFrame(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	gtx, _, _ := layoutTestContext(400, 100)
	gtx.Now = time.Unix(10, 0)

	view.requestAnimFrame(gtx)
	if !view.animFrameScheduledFor.Equal(gtx.Now) {
		t.Fatalf("animFrameScheduledFor = %v, want %v", view.animFrameScheduledFor, gtx.Now)
	}
	// Calling again at the same timestamp must be a no-op; a later timestamp updates it.
	view.requestAnimFrame(gtx)
	if !view.animFrameScheduledFor.Equal(gtx.Now) {
		t.Fatalf("animFrameScheduledFor mutated = %v, want %v", view.animFrameScheduledFor, gtx.Now)
	}
	gtx.Now = gtx.Now.Add(shimmerFrameInterval)
	view.requestAnimFrame(gtx)
	if !view.animFrameScheduledFor.Equal(gtx.Now) {
		t.Fatalf("animFrameScheduledFor did not advance = %v, want %v", view.animFrameScheduledFor, gtx.Now)
	}
}

func TestCompletedUnclosedThinkingStopsShimmerAndSkipsOrphanCopy(t *testing.T) {
	view := New(NewTheme("mocha"), Bindings{})
	gtx, _, _ := layoutTestContext(700, 300)
	gtx.Constraints = layout.Constraints{Max: image.Pt(700, 300)}
	gtx.Now = time.Unix(20, 0)

	item := desktopstate.TimelineItem{
		ID:        "a-unclosed",
		Kind:      desktopstate.TimelineAssistant,
		Streaming: false,
		Text:      "<think>Reasoning cut off without closing tag",
	}
	dims := view.layoutTimelineItem(gtx, "s1", 0, item)
	if dims.Size.Y <= 0 {
		t.Fatal("expected non-empty layout for completed unclosed thinking item")
	}
	if !view.animFrameScheduledFor.IsZero() {
		t.Fatalf("completed unclosed thinking scheduled shimmer frame at %v", view.animFrameScheduledFor)
	}
	if len(view.messageCopyButtons) != 0 {
		t.Fatalf("messageCopyButtons = %d, want 0 (must not render orphan copy button for thinking-only message)", len(view.messageCopyButtons))
	}
}
