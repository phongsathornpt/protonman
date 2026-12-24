// Package runtimeui projects mutable TUI runtime signals into one deterministic
// presentation state. It deliberately owns wording/priority, while the runtime
// package remains responsible for collecting raw execution signals.
package runtimeui

import (
	"fmt"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

// Phase is the user-visible lifecycle state of the active TUI operation.
type Phase uint8

const (
	PhaseIdle Phase = iota
	PhaseWorking
	PhaseStreaming
	PhaseToolRunning
	PhaseDelegating
	PhaseRetryWaiting
	PhaseWaitingForInput
	PhaseCanceling
)

func (p Phase) String() string {
	switch p {
	case PhaseWorking:
		return "working"
	case PhaseStreaming:
		return "streaming"
	case PhaseToolRunning:
		return "tool"
	case PhaseDelegating:
		return "delegating"
	case PhaseRetryWaiting:
		return "retry"
	case PhaseWaitingForInput:
		return "waiting-input"
	case PhaseCanceling:
		return "canceling"
	default:
		return "idle"
	}
}

// Activity sentinels form the raw-activity contract between the runtime
// collector (which writes the activity string) and this projection. Writers
// and readers must use these constants or the predicates below, never bare
// string literals, so the protocol cannot drift across packages.
const (
	// ActivityReady marks an idle runtime with no explicit operation.
	ActivityReady = "ready"
	// ActivityCanceling marks an in-flight turn cancellation.
	ActivityCanceling = "canceling"
	// ActivityWaitingForPermission marks a blocking permission prompt.
	ActivityWaitingForPermission = "waiting for permission"
	// ActivityWaitingForQuestion marks an interactive question prompt.
	ActivityWaitingForQuestion = "waiting for user input"
)

// IsReady reports whether a raw activity is the ready sentinel. An empty
// activity counts as ready for compatibility with fresh runtime state.
func IsReady(activity string) bool {
	a := strings.TrimSpace(activity)
	return a == "" || a == ActivityReady
}

// IsCanceling reports whether a raw activity is the cancellation sentinel.
func IsCanceling(activity string) bool {
	return strings.TrimSpace(activity) == ActivityCanceling
}

// IsWaitingForPermission reports whether a raw activity is the blocking
// permission sentinel.
func IsWaitingForPermission(activity string) bool {
	return strings.TrimSpace(activity) == ActivityWaitingForPermission
}

// IsWaitingForQuestion reports whether a raw activity is the question prompt sentinel.
func IsWaitingForQuestion(activity string) bool {
	return strings.TrimSpace(activity) == ActivityWaitingForQuestion
}

// Input contains runtime facts already known by the TUI. The projection does
// not mutate execution state and therefore cannot drift from the turn engine.
type Input struct {
	Busy              bool
	PermissionPending bool
	QuestionPending   bool
	Canceling         bool
	Streaming         bool
	Retry             domain.RetryEvent
	Round             int
	RunningTool       string
	ExplicitActivity  string
	FallbackActivity  string
	AgentActivity     string
	ActiveAgents      int
	ToolCalls         int
	StartedAt         time.Time
	Now               time.Time
}

// State is the normalized status-bar model. Meta values contain no separators
// so renderers can degrade or reorder them without parsing presentation text.
type State struct {
	Phase    Phase
	Activity string
	Meta     []string
}

func (s State) MetaText() string {
	return strings.Join(s.Meta, " · ")
}

// Project applies the single status priority used by the TUI. Blocking user
// input outranks execution, then cancellation/retry, then delegated/tool work,
// then streaming and generic work.
func Project(input Input) State {
	now := input.Now
	if now.IsZero() {
		now = time.Now()
	}

	if input.PermissionPending {
		state := State{Phase: PhaseWaitingForInput, Activity: "action required", Meta: []string{"permission"}}
		return appendElapsed(state, input.Busy, input.StartedAt, now)
	}
	if input.QuestionPending {
		state := State{Phase: PhaseWaitingForInput, Activity: "action required", Meta: []string{"question"}}
		return appendElapsed(state, input.Busy, input.StartedAt, now)
	}
	if !input.Busy {
		return State{Phase: PhaseIdle}
	}

	if input.Canceling {
		activity := ActivityCanceling
		state := State{Phase: PhaseCanceling, Activity: activity}
		if input.ActiveAgents > 0 {
			if strings.TrimSpace(input.AgentActivity) != "" {
				state.Activity = strings.TrimSpace(input.AgentActivity)
			}
			state.Meta = append(state.Meta, agentCount(input.ActiveAgents))
		}
		return appendElapsed(state, true, input.StartedAt, now)
	}

	if activity, retryMeta, ok := RetryStatus(input.Retry, now); ok {
		state := State{Phase: PhaseRetryWaiting, Activity: activity, Meta: retryMeta}
		return appendElapsed(state, true, input.StartedAt, now)
	}

	if input.ActiveAgents > 0 {
		activity := strings.TrimSpace(input.AgentActivity)
		if activity == "" {
			activity = "delegating"
		}
		state := State{Phase: PhaseDelegating, Activity: activity, Meta: []string{agentCount(input.ActiveAgents)}}
		state.Meta = appendRoundCount(state.Meta, input.Round)
		return appendElapsed(state, true, input.StartedAt, now)
	}

	explicit := strings.TrimSpace(input.ExplicitActivity)
	runningTool := strings.TrimSpace(input.RunningTool)
	if runningTool != "" {
		activity := runningTool
		if explicit != "" && explicit != ActivityReady {
			activity = explicit
		}
		if !strings.HasPrefix(strings.ToLower(activity), "running ") {
			activity = "running " + activity
		}
		state := State{Phase: PhaseToolRunning, Activity: activity}
		state.Meta = appendRoundCount(state.Meta, input.Round)
		state.Meta = appendToolCount(state.Meta, input.ToolCalls)
		return appendElapsed(state, true, input.StartedAt, now)
	}

	if input.Streaming {
		state := State{Phase: PhaseStreaming, Activity: "responding"}
		state.Meta = appendRoundCount(state.Meta, input.Round)
		state.Meta = appendToolCount(state.Meta, input.ToolCalls)
		return appendElapsed(state, true, input.StartedAt, now)
	}

	activity := explicit
	if IsReady(activity) {
		activity = strings.TrimSpace(input.FallbackActivity)
	}
	if activity == "" {
		activity = "thinking"
	}
	state := State{Phase: PhaseWorking, Activity: activity}
	state.Meta = appendRoundCount(state.Meta, input.Round)
	state.Meta = appendToolCount(state.Meta, input.ToolCalls)
	return appendElapsed(state, true, input.StartedAt, now)
}

func appendRoundCount(meta []string, round int) []string {
	if round >= 2 {
		return append(meta, fmt.Sprintf("round %d", round))
	}
	return meta
}

func appendToolCount(meta []string, count int) []string {
	if count <= 0 {
		return meta
	}
	label := "tool"
	if count != 1 {
		label = "tools"
	}
	return append(meta, fmt.Sprintf("%d %s", count, label))
}

func appendElapsed(state State, active bool, startedAt, now time.Time) State {
	if !active || startedAt.IsZero() || now.Before(startedAt) {
		return state
	}
	duration := now.Sub(startedAt)
	if duration < time.Second {
		state.Meta = append(state.Meta, "0s")
		return state
	}
	state.Meta = append(state.Meta, duration.Truncate(time.Second).String())
	return state
}

func agentCount(count int) string {
	label := "agent"
	if count != 1 {
		label = "agents"
	}
	return fmt.Sprintf("%d %s", count, label)
}

// RetryStatus normalizes retry countdown and reason copy for every TUI surface.
func RetryStatus(retry domain.RetryEvent, now time.Time) (string, []string, bool) {
	if retry.Attempt <= 0 || retry.RetryAt.IsZero() {
		return "", nil, false
	}
	remaining := retry.RetryAt.Sub(now)
	wait := "now"
	if remaining > 0 {
		if remaining < time.Second {
			wait = "<1s"
		} else {
			seconds := int((remaining + time.Second - 1) / time.Second)
			wait = fmt.Sprintf("%ds", seconds)
		}
	}
	activity := "retrying " + wait
	if retry.Phase == domain.RetryPhaseCooldown {
		if wait == "now" {
			activity = "cooldown complete"
		} else {
			activity = "cooling down " + wait
		}
	} else if wait != "now" {
		activity = "retrying in " + wait
	}
	attempt := fmt.Sprintf("retry %d", retry.Attempt)
	if retry.MaxRetries > 0 {
		attempt += fmt.Sprintf("/%d", retry.MaxRetries)
	}
	meta := []string{attempt}
	if reason := retryReasonLabel(retry.Reason); reason != "" {
		meta = append(meta, reason)
	}
	return activity, meta, true
}

func retryReasonLabel(reason string) string {
	switch strings.TrimSpace(reason) {
	case "incomplete_stream":
		return "stream interrupted"
	case "first_event_timeout":
		return "provider slow"
	case "idle_event_timeout":
		return "stream stalled"
	case "max_stream_duration":
		return "stream limit"
	case "rate_limit":
		return "rate limited"
	case "overloaded":
		return "provider busy"
	case "transport":
		return "connection interrupted"
	}
	return strings.ReplaceAll(strings.TrimSpace(reason), "_", " ")
}
