//go:build desktop_mygo

package mygoui

import (
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
)

func TestSubagentChipMergesIntoPromptAndDeduplicates(t *testing.T) {
	fc := newFakeController(t.TempDir())
	st := newAppStore(fc, "mocha", nil)
	st.activeView.Set("session")
	st.syncNow()

	// Autocomplete chip @strength + typed text "fix this".
	applySuggestion(st, model.ComposerSuggestItem{Kind: "agent", Label: "@strength", InsertValue: "@strength "})
	st.composerText.Set("fix this")
	st.sendPrompt()

	fc.mu.Lock()
	if len(fc.sentPrompts) != 1 {
		t.Fatalf("expected 1 prompt, got %d", len(fc.sentPrompts))
	}
	sent := fc.sentPrompts[0]
	fc.mu.Unlock()
	if sent.DisplayText != "@strength fix this" || !strings.Contains(sent.TurnPrompt, "@strength fix this") || !strings.Contains(sent.TurnPrompt, "[Requested Subagent: strength]") {
		t.Fatalf("expected @strength expanded into display and turn prompts, got display=%q turn=%q", sent.DisplayText, sent.TurnPrompt)
	}
	route, ok := controller.ParseLeadingMentionRoute(sent.DisplayText, nil)
	if !ok || route.Profile != "strength" || route.Task != "fix this" {
		t.Fatalf("expected leading route strength/'fix this', got ok=%v route=%+v", ok, route)
	}

	// Duplicate chip + manually typed mention must not double-prefix.
	st.requestedSubagents.Set([]string{"strength"})
	st.composerText.Set("@strength check auth")
	st.sendPrompt()

	fc.mu.Lock()
	dupSent := fc.sentPrompts[1]
	fc.mu.Unlock()
	if dupSent.DisplayText != "@strength check auth" {
		t.Fatalf("expected single @strength prefix, got %q", dupSent.DisplayText)
	}
	if len(dupSent.MentionedAgents) != 1 || dupSent.MentionedAgents[0] != "strength" {
		t.Fatalf("expected deduplicated MentionedAgents [strength], got %v", dupSent.MentionedAgents)
	}

	// Multiple chips preserve both in MentionedAgents and keep text intact.
	st.requestedSubagents.Set([]string{"strength", "agility"})
	st.composerText.Set("audit cache")
	st.sendPrompt()

	fc.mu.Lock()
	multiSent := fc.sentPrompts[2]
	fc.mu.Unlock()
	if !strings.HasPrefix(multiSent.DisplayText, "@strength @agility audit cache") {
		t.Fatalf("expected multiple chips preserved in prompt, got %q", multiSent.DisplayText)
	}
	if len(multiSent.MentionedAgents) != 2 {
		t.Fatalf("expected 2 MentionedAgents, got %v", multiSent.MentionedAgents)
	}
}

func TestExternalAgentModelPickerPreservesFullID(t *testing.T) {
	base := newFakeController(t.TempDir())
	base.snap.State.ActiveAgentID = "claude"
	base.snap.State.Sessions[0].AgentID = "claude"
	base.snap.State.Sessions[0].Runtime.Provider = ""
	base.snap.State.Sessions[0].Runtime.Model = "vendor/base-v1"
	base.snap.State.Sessions[0].AvailableModels = []string{"vendor/base-v1", "vendor/chat-v1"}
	rc := &recordingModelController{fakeController: base}
	st := newAppStore(rc, "mocha", nil)
	st.activeView.Set("session")
	st.syncNow()

	selectComposerModel(st, false, "vendor", modelOption{Full: "vendor/chat-v1", Provider: "vendor", Name: "chat-v1"})
	rc.mu.Lock()
	gotP, gotM := rc.setProvider, rc.setModel
	rc.mu.Unlock()
	if gotP != "" || gotM != "vendor/chat-v1" {
		t.Fatalf("expected external model preserved verbatim (\"\", \"vendor/chat-v1\"), got (%q, %q)", gotP, gotM)
	}
}
