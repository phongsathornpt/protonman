package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
)

const InternalRuntimeID = "protonman"

// RuntimeResolver holds immutable per-profile ACP runtime overrides.
// Empty or "protonman" entries execute using the built-in internal loop.
type RuntimeResolver struct {
	overrides map[Profile]string
}

// NewRuntimeResolver validates and snapshots explicit subagent runtime overrides.
func NewRuntimeResolver(overrides map[Profile]string) (*RuntimeResolver, error) {
	cloned := make(map[Profile]string, len(overrides))
	for profile, raw := range overrides {
		if !profile.IsSubagent() {
			return nil, fmt.Errorf("runtime override profile %q is not delegable", profile)
		}
		runtimeID := strings.ToLower(strings.TrimSpace(raw))
		if runtimeID == "" || runtimeID == InternalRuntimeID {
			continue
		}
		cloned[profile] = runtimeID
	}
	if len(cloned) == 0 {
		return nil, nil
	}
	return &RuntimeResolver{overrides: cloned}, nil
}

// Resolve returns the external ACP runtime ID configured for profile, or ""
// when the built-in Protonman runtime should execute the subagent.
func (r *RuntimeResolver) Resolve(profile Profile) string {
	if r == nil {
		return ""
	}
	return r.overrides[profile]
}

// ExternalRequest is the runtime-neutral delegation payload passed to an
// ExternalExecutor (for example, an ACP client forwarding to agy acp).
type ExternalRequest struct {
	SessionID       string
	AgentID         string
	ParentID        string
	Profile         Profile
	Agent           string
	Runtime         string
	Task            string
	Context         string
	Cwd             string
	Mutating        bool
	ReasoningEffort domain.ReasoningEffort
	Timeout         time.Duration
}

// ExternalProgress represents one streamed update from an external runtime.
type ExternalProgress struct {
	Kind       string // "thought" | "text" | "tool_call" | "tool_result"
	Text       string
	ToolCallID string
	ToolName   string
	ToolTitle  string
	ToolStatus string
	ToolOutput string
}

// ExternalResult is the terminal output returned by an ExternalExecutor.
type ExternalResult struct {
	FinalText      string
	Model          string
	Evidence       []EvidenceRef
	ChangedTargets []string
	Err            error
}

// ExternalExecutor runs a delegated subagent on an external runtime.
// The coordinator never learns transport protocols, binaries, or credentials.
type ExternalExecutor interface {
	Execute(ctx context.Context, req ExternalRequest, onProgress func(ExternalProgress)) (ExternalResult, error)
}
