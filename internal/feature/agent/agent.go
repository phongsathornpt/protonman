// Package agent coordinates specialized subagents running concurrently
// in background goroutines with capability scoping and context cancellation.
package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/internal/adapter/out/model"
	agentprofile "github.com/phongsathornpt/protonman/internal/core/agentprofile"
	"github.com/phongsathornpt/protonman/internal/core/tool"
	"github.com/phongsathornpt/protonman/internal/engine/turn"
	"github.com/phongsathornpt/protonman/pkg/proton-sdk/domain"
)

// Profile is the core-owned agent-profile vocabulary (strict clean
// architecture: profile policy lives in internal/core/agentprofile, not in
// feature execution). The alias keeps coordinator/lifecycle/tool-call sites
// compiling while the dependency points inward.
type Profile = agentprofile.Profile

const (
	// ProfileUniversal is the adaptive primary software engineering orchestrator.
	ProfileUniversal = agentprofile.ProfileUniversal
	// ProfileStrength executes substantial implementation, fixes, and refactors.
	ProfileStrength = agentprofile.ProfileStrength
	// ProfileAgility performs fast, bounded, read-only exploration and tracing.
	ProfileAgility = agentprofile.ProfileAgility
	// ProfileIntelligence handles deep reasoning, difficult debugging, and high-risk engineering work.
	ProfileIntelligence = agentprofile.ProfileIntelligence
)

// State describes the lifecycle of a persistent subagent.
type State string

const (
	StateQueued      State = "queued"
	StateRunning     State = "running"
	StateCanceling   State = "canceling"
	StateCompleted   State = "completed"
	StateFailed      State = "failed"
	StateCanceled    State = "canceled"
	StateInterrupted State = "interrupted"
	StateResuming    State = "resuming"
	StateResumed     State = "resumed"
)

func (s State) Terminal() bool {
	return s == StateCompleted || s == StateFailed || s == StateCanceled || s == StateInterrupted || s == StateResumed
}

// Handle identifies a spawned subagent without coupling its lifetime to a caller wait.
type Handle struct {
	SessionID string  `json:"session_id,omitempty"`
	ID        string  `json:"agent_id"`
	Profile   Profile `json:"profile"`
}

// WaitResult reports the current state after a bounded wait.
type WaitResult struct {
	State    State   `json:"state"`
	Result   *Result `json:"result,omitempty"`
	TimedOut bool    `json:"timed_out"`
}

// ActivityWaitResult reports the next session-scoped subagent mailbox activity.
// A timeout is a successful observation with TimedOut=true, not an agent failure.
type ActivityWaitResult struct {
	Event     *Event        `json:"event,omitempty"`
	Events    []Event       `json:"events"`
	Cursor    uint64        `json:"cursor"`
	Truncated bool          `json:"truncated"`
	Agents    []AgentStatus `json:"agents"`
	TimedOut  bool          `json:"timed_out"`
}

// Request is the invocation payload for a delegated subagent.
const MaxAgentDependencies = 64

type Request struct {
	SessionID       string                 `json:"session_id,omitempty"`
	ID              string                 `json:"id,omitempty"`
	ParentID        string                 `json:"parent_id,omitempty"`
	Profile         Profile                `json:"profile"`
	Agent           string                 `json:"agent,omitempty"`
	Description     string                 `json:"description,omitempty"`
	SystemPrompt    string                 `json:"-"`
	Model           string                 `json:"model,omitempty"`
	ReasoningEffort domain.ReasoningEffort `json:"reasoning_effort,omitempty"`
	Depth           int                    `json:"depth,omitempty"`
	Task            string                 `json:"task"`
	TaskID          string                 `json:"task_id,omitempty"`
	Context         string                 `json:"context,omitempty"`
	DependsOn       []string               `json:"depends_on,omitempty"`
	Optional        bool                   `json:"optional,omitempty"`
	Timeout         time.Duration          `json:"timeout,omitempty"`
	QueueTimeout    time.Duration          `json:"queue_timeout,omitempty"`
	ResumedFrom     string                 `json:"resumed_from,omitempty"`
	History         []model.Message        `json:"-"`
}

// Validate checks request invariants before dispatch.
func (r Request) Validate() error {
	if !r.Profile.IsSubagent() {
		return fmt.Errorf("invalid subagent profile %q", r.Profile)
	}
	if strings.TrimSpace(r.Task) == "" {
		return errors.New("subagent task is required")
	}
	if r.Timeout < 0 {
		return errors.New("subagent timeout cannot be negative")
	}
	if r.QueueTimeout < 0 {
		return errors.New("subagent queue timeout cannot be negative")
	}
	if len(r.DependsOn) > MaxAgentDependencies {
		return fmt.Errorf("subagent dependencies exceed limit %d", MaxAgentDependencies)
	}
	return nil
}

// ErrUnverifiedChanges indicates that a strict mutating profile reached a
// successful model completion without empirical verification after its final mutation.
var ErrUnverifiedChanges = errors.New("subagent completed with unverified changes")

// EvidenceRef identifies a successful tool observation made by a subagent.
type EvidenceRef struct {
	Tool   string `json:"tool"`
	Target string `json:"target,omitempty"`
}

// Finding is one semantic child conclusion tied to runtime-observed evidence.
type Finding struct {
	Claim      string        `json:"claim"`
	Confidence string        `json:"confidence,omitempty"`
	Evidence   []EvidenceRef `json:"evidence,omitempty"`
}

// Result is the bounded final output returned from a subagent to its caller.
type Result struct {
	SessionID      string                 `json:"session_id,omitempty"`
	AgentID        string                 `json:"agent_id"`
	Profile        Profile                `json:"profile"`
	Agent          string                 `json:"agent,omitempty"`
	Description    string                 `json:"description,omitempty"`
	Provider       string                 `json:"provider,omitempty"`
	Model          string                 `json:"model,omitempty"`
	Conclusion     string                 `json:"conclusion,omitempty"`
	Findings       []Finding              `json:"findings,omitempty"`
	Blockers       []string               `json:"blockers,omitempty"`
	Summary        string                 `json:"summary,omitempty"` // Deprecated compatibility alias for Conclusion.
	Rounds         int                    `json:"rounds"`
	Verification   turn.VerificationState `json:"verification"`
	Evidence       []EvidenceRef          `json:"evidence"`
	ChangedTargets []string               `json:"changed_targets"`
	QueueDuration  time.Duration          `json:"queue_duration"`
	Duration       time.Duration          `json:"duration"`
	TotalDuration  time.Duration          `json:"total_duration"`
	Conversation   []model.Message        `json:"-"`
	Err            error                  `json:"-"`
}

// EventKind classifies progress notifications from subagent execution.
type EventKind string

const (
	// EventAgentQueued marks a validated subagent waiting for execution capacity.
	EventAgentQueued EventKind = "agent_queued"
	// EventAgentStarted marks the launch of a subagent execution.
	EventAgentStarted EventKind = "agent_started"
	// EventAgentProgress forwards intermediate text or activity updates.
	EventAgentProgress EventKind = "agent_progress"
	// EventAgentResultAvailable announces that a versioned immutable result can be loaded.
	EventAgentResultAvailable EventKind = "agent_result_available"
	// EventAgentResultConsumed marks successful delivery of a versioned result to the parent runtime context.
	EventAgentResultConsumed EventKind = "agent_result_consumed"
	// EventAgentCompleted marks successful completion of a subagent run.
	EventAgentCompleted EventKind = "agent_completed"
	// EventAgentFailed marks a terminal failure or cancellation.
	EventAgentFailed EventKind = "agent_failed"
)

// Event is one lifecycle progress event emitted by an executing subagent.
type Event struct {
	Kind          EventKind     `json:"kind"`
	SessionID     string        `json:"session_id,omitempty"`
	AgentID       string        `json:"agent_id"`
	ParentID      string        `json:"parent_id,omitempty"`
	Profile       Profile       `json:"profile"`
	Agent         string        `json:"agent,omitempty"`
	Description   string        `json:"description,omitempty"`
	TaskID        string        `json:"task_id,omitempty"`
	Message       string        `json:"message,omitempty"`
	Call          *tool.Call    `json:"call,omitempty"`
	ProgressKind  string        `json:"progress_kind,omitempty"`
	Text          string        `json:"text,omitempty"`
	ToolStatus    string        `json:"tool_status,omitempty"`
	ToolOutput    string        `json:"tool_output,omitempty"`
	ResultVersion uint64        `json:"result_version,omitempty"`
	QueueDuration time.Duration `json:"queue_duration,omitempty"`
	Duration      time.Duration `json:"duration,omitempty"`
	TotalDuration time.Duration `json:"total_duration,omitempty"`
	Err           error         `json:"-"`
}

// EventSink receives lifecycle events emitted during subagent runs.
type EventSink func(context.Context, Event) error
