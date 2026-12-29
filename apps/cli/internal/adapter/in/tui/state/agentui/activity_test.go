package agentui

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
)

func TestActivityForStateUsesDotaPresentationVocabulary(t *testing.T) {
	cases := []struct {
		profile agent.Profile
		state   agent.State
		want    string
	}{
		{agent.ProfileAgility, agent.StateQueued, "W8"},
		{agent.ProfileAgility, agent.StateRunning, "Roaming"},
		{agent.ProfileIntelligence, agent.StateRunning, "Skilling"},
		{agent.ProfileStrength, agent.StateRunning, "Pushing"},
		{agent.ProfileStrength, agent.StateCanceling, "B"},
		{agent.ProfileAgility, agent.StateFailed, "Care"},
		{agent.ProfileAgility, agent.StateCompleted, "Ready"},
	}
	for _, tc := range cases {
		if got := ActivityForState(tc.profile, tc.state).String(); got != tc.want {
			t.Fatalf("activity(%s,%s)=%q, want %q", tc.profile, tc.state, got, tc.want)
		}
	}
}

func testTargetExtractor(name string, _ tool.Kind, args json.RawMessage) (string, tool.Kind) {
	var m map[string]any
	_ = json.Unmarshal(args, &m)
	switch name {
	case "read":
		t, _ := m["path"].(string)
		return t, tool.KindRead
	case "grep":
		t, _ := m["pattern"].(string)
		return t, tool.KindGrep
	case "edit":
		t, _ := m["file_path"].(string)
		return t, tool.KindEdit
	case "bash":
		t, _ := m["command"].(string)
		return t, tool.KindBash
	default:
		return "", tool.Kind("")
	}
}

func TestActivityFromEventProjectsToolSemantics(t *testing.T) {
	call := func(name, args string) *tool.Call {
		c, err := tool.NewCall("call-1", name, json.RawMessage(args))
		if err != nil {
			t.Fatal(err)
		}
		return &c
	}
	cases := []struct {
		event agent.Event
		want  ActivityIntent
	}{
		{agent.Event{Kind: agent.EventAgentProgress, Profile: agent.ProfileAgility, Call: call("read", `{"path":"session.go"}`)}, ActivityFarming},
		{agent.Event{Kind: agent.EventAgentProgress, Profile: agent.ProfileAgility, Call: call("grep", `{"pattern":"race"}`)}, ActivityGanking},
		{agent.Event{Kind: agent.EventAgentProgress, Profile: agent.ProfileStrength, Call: call("edit", `{"action":"write","file_path":"session.go","content":"x"}`)}, ActivityPushing},
		{agent.Event{Kind: agent.EventAgentProgress, Profile: agent.ProfileStrength, Call: call("bash", `{"command":"go test -race ./..."}`)}, ActivityDefending},
		{agent.Event{Kind: agent.EventAgentProgress, Profile: agent.ProfileStrength, Call: call("bash", `{"command":"make lint"}`)}, ActivityDefending},
		{agent.Event{Kind: agent.EventAgentProgress, Profile: agent.ProfileStrength, Call: call("bash", `{"command":"npx eslint ."}`)}, ActivityDefending},
		{agent.Event{Kind: agent.EventAgentProgress, Profile: agent.ProfileStrength, Call: call("bash", `{"command":"echo go test ./..."}`)}, ActivityPushing},
		{agent.Event{Kind: agent.EventAgentProgress, Profile: agent.ProfileStrength, Call: call("bash", `{"command":"git status"}`)}, ActivityPushing},
		{agent.Event{Kind: agent.EventAgentResultAvailable, Profile: agent.ProfileAgility}, ActivitySticking},
		{agent.Event{Kind: agent.EventAgentResultConsumed, Profile: agent.ProfileAgility}, ActivityIntegrated},
		{agent.Event{Kind: agent.EventAgentResultConsumed, Profile: agent.ProfileAgility, Err: context.Canceled}, ActivityRetreating},
		{agent.Event{Kind: agent.EventAgentFailed, Profile: agent.ProfileAgility, Err: context.Canceled}, ActivityRetreating},
	}
	for _, tc := range cases {
		if got := ActivityFromEvent(tc.event, testTargetExtractor).Intent; got != tc.want {
			t.Fatalf("event %s activity=%q, want %q", tc.event.Kind, got, tc.want)
		}
	}
}

func TestLegendCompactCoversKeyIntents(t *testing.T) {
	compact := LegendCompact()
	if !strings.Contains(compact, "W8 queued") || !strings.Contains(compact, "Ready done") {
		t.Fatalf("LegendCompact() missing expected phrases: %q", compact)
	}
	if w := utf8.RuneCountInString("Status: " + compact); w > 116 {
		t.Fatalf("Status legend overflows 120-col content width (%d > 116): %q", w, compact)
	}
}
