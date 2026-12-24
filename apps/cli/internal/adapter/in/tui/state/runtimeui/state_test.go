package runtimeui

import (
	"strings"
	"testing"
	"time"

	domain "github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

func TestProjectRuntimeStatePriority(t *testing.T) {
	now := time.Date(2026, 9, 13, 1, 0, 0, 0, time.UTC)
	started := now.Add(-5 * time.Second)
	retry := domain.RetryEvent{Attempt: 2, MaxRetries: 4, Reason: "idle_event_timeout", RetryAt: now.Add(3 * time.Second)}

	tests := []struct {
		name     string
		input    Input
		phase    Phase
		activity string
		meta     []string
	}{
		{name: "idle", input: Input{}, phase: PhaseIdle},
		{name: "working", input: Input{Busy: true, FallbackActivity: "roaming", ToolCalls: 2, StartedAt: started, Now: now}, phase: PhaseWorking, activity: "roaming", meta: []string{"2 tools", "5s"}},
		{name: "thinking fallback", input: Input{Busy: true, StartedAt: started, Now: now}, phase: PhaseWorking, activity: "thinking", meta: []string{"5s"}},
		{name: "working round 2", input: Input{Busy: true, FallbackActivity: "roaming", Round: 2, ToolCalls: 2, StartedAt: started, Now: now}, phase: PhaseWorking, activity: "roaming", meta: []string{"round 2", "2 tools", "5s"}},
		{name: "streaming", input: Input{Busy: true, Streaming: true, FallbackActivity: "roaming", StartedAt: started, Now: now}, phase: PhaseStreaming, activity: "responding", meta: []string{"5s"}},
		{name: "streaming round 3", input: Input{Busy: true, Streaming: true, Round: 3, ToolCalls: 1, StartedAt: started, Now: now}, phase: PhaseStreaming, activity: "responding", meta: []string{"round 3", "1 tool", "5s"}},
		{name: "tool", input: Input{Busy: true, Streaming: true, RunningTool: "Read chrome.go", ToolCalls: 3, StartedAt: started, Now: now}, phase: PhaseToolRunning, activity: "running Read chrome.go", meta: []string{"3 tools", "5s"}},
		{name: "explicit tool activity", input: Input{Busy: true, Streaming: true, RunningTool: "Read chrome.go", ExplicitActivity: "running read", ToolCalls: 3, StartedAt: started, Now: now}, phase: PhaseToolRunning, activity: "running read", meta: []string{"3 tools", "5s"}},
		{name: "tool round 2", input: Input{Busy: true, RunningTool: "Read chrome.go", Round: 2, ToolCalls: 3, StartedAt: started, Now: now}, phase: PhaseToolRunning, activity: "running Read chrome.go", meta: []string{"round 2", "3 tools", "5s"}},
		{name: "agents", input: Input{Busy: true, RunningTool: "Read chrome.go", ActiveAgents: 2, AgentActivity: "pushing", StartedAt: started, Now: now}, phase: PhaseDelegating, activity: "pushing", meta: []string{"2 agents", "5s"}},
		{name: "retry", input: Input{Busy: true, ActiveAgents: 2, Retry: retry, StartedAt: started, Now: now}, phase: PhaseRetryWaiting, activity: "retrying in 3s", meta: []string{"retry 2/4", "stream stalled", "5s"}},
		{name: "cancel", input: Input{Busy: true, Canceling: true, Retry: retry, ActiveAgents: 2, AgentActivity: "retreating", StartedAt: started, Now: now}, phase: PhaseCanceling, activity: "retreating", meta: []string{"2 agents", "5s"}},
		{name: "permission", input: Input{Busy: true, PermissionPending: true, Canceling: true, Retry: retry, StartedAt: started, Now: now}, phase: PhaseWaitingForInput, activity: "action required", meta: []string{"permission", "5s"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Project(tt.input)
			if got.Phase != tt.phase {
				t.Fatalf("phase = %v, want %v", got.Phase, tt.phase)
			}
			if got.Activity != tt.activity {
				t.Fatalf("activity = %q, want %q", got.Activity, tt.activity)
			}
			if strings.Join(got.Meta, "|") != strings.Join(tt.meta, "|") {
				t.Fatalf("meta = %#v, want %#v", got.Meta, tt.meta)
			}
		})
	}
}

func TestProjectRetryCooldownCopy(t *testing.T) {
	now := time.Date(2026, 9, 13, 1, 0, 0, 0, time.UTC)
	state := Project(Input{
		Busy: true,
		Retry: domain.RetryEvent{
			Attempt:    1,
			MaxRetries: 3,
			Reason:     "overloaded",
			RetryAt:    now.Add(1500 * time.Millisecond),
			Phase:      domain.RetryPhaseCooldown,
		},
		Now: now,
	})
	if state.Phase != PhaseRetryWaiting || state.Activity != "cooling down 2s" {
		t.Fatalf("state = %#v", state)
	}
	if got := state.MetaText(); got != "retry 1/3 · provider busy" {
		t.Fatalf("meta = %q", got)
	}
}

func TestPhaseStringStable(t *testing.T) {
	want := map[Phase]string{
		PhaseIdle:            "idle",
		PhaseWorking:         "working",
		PhaseStreaming:       "streaming",
		PhaseToolRunning:     "tool",
		PhaseDelegating:      "delegating",
		PhaseRetryWaiting:    "retry",
		PhaseWaitingForInput: "waiting-input",
		PhaseCanceling:       "canceling",
	}
	for phase, label := range want {
		if got := phase.String(); got != label {
			t.Fatalf("%v string = %q, want %q", phase, got, label)
		}
	}
}

func TestActivitySentinelPredicates(t *testing.T) {
	cases := []struct {
		activity string
		ready    bool
		cancel   bool
		waiting  bool
	}{
		{activity: "", ready: true},
		{activity: "ready", ready: true},
		{activity: "  ready  ", ready: true},
		{activity: "canceling", cancel: true},
		{activity: " canceling ", cancel: true},
		{activity: "waiting for permission", waiting: true},
		{activity: "running tests"},
		{activity: "running tool"},
	}
	for _, tc := range cases {
		if got := IsReady(tc.activity); got != tc.ready {
			t.Errorf("IsReady(%q) = %v, want %v", tc.activity, got, tc.ready)
		}
		if got := IsCanceling(tc.activity); got != tc.cancel {
			t.Errorf("IsCanceling(%q) = %v, want %v", tc.activity, got, tc.cancel)
		}
		if got := IsWaitingForPermission(tc.activity); got != tc.waiting {
			t.Errorf("IsWaitingForPermission(%q) = %v, want %v", tc.activity, got, tc.waiting)
		}
	}
}
