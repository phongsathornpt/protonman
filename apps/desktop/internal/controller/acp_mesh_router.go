//go:build desktop_wails

package controller

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

// meshScheduler coordinates workspace read/write leases across delegated ACP
// mesh calls: readers run concurrently up to maxReaders, writers run
// exclusively, and waiting writers block new readers (writer fairness).
type meshScheduler struct {
	mu             sync.Mutex
	activeReaders  int
	activeWriter   bool
	waitingWriters int
	cond           *sync.Cond
}

func newMeshScheduler() *meshScheduler {
	s := &meshScheduler{}
	s.cond = sync.NewCond(&s.mu)
	return s
}

func (s *meshScheduler) acquire(ctx context.Context, mutating bool, maxReaders int) (func(), error) {
	if maxReaders <= 0 {
		maxReaders = defaultMaxParallelRead
	}
	stop := context.AfterFunc(ctx, func() {
		s.mu.Lock()
		s.cond.Broadcast()
		s.mu.Unlock()
	})
	defer stop()

	s.mu.Lock()
	if mutating {
		s.waitingWriters++
		for s.activeWriter || s.activeReaders > 0 {
			if err := ctx.Err(); err != nil {
				s.waitingWriters--
				s.cond.Broadcast()
				s.mu.Unlock()
				return nil, err
			}
			s.cond.Wait()
		}
		s.waitingWriters--
		s.activeWriter = true
		s.mu.Unlock()
		return func() {
			s.mu.Lock()
			s.activeWriter = false
			s.cond.Broadcast()
			s.mu.Unlock()
		}, nil
	}
	for s.activeWriter || s.waitingWriters > 0 || s.activeReaders >= maxReaders {
		if err := ctx.Err(); err != nil {
			s.mu.Unlock()
			return nil, err
		}
		s.cond.Wait()
	}
	s.activeReaders++
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		s.activeReaders--
		s.cond.Broadcast()
		s.mu.Unlock()
	}, nil
}

type meshTurnCollector struct {
	mu   sync.Mutex
	text strings.Builder
}

func (c *controller) ensureMeshStateLocked() {
	if c.meshSched == nil {
		c.meshSched = newMeshScheduler()
	}
	if c.meshCollectors == nil {
		c.meshCollectors = make(map[string]*meshTurnCollector)
	}
}

func (c *controller) startMeshTurnCollector(agentID, sessionID string) *meshTurnCollector {
	key := delegatedSessionKey(agentID, sessionID)
	col := &meshTurnCollector{}
	c.mu.Lock()
	c.ensureMeshStateLocked()
	c.meshCollectors[key] = col
	c.mu.Unlock()
	return col
}

func (c *controller) stopMeshTurnCollector(agentID, sessionID string) {
	key := delegatedSessionKey(agentID, sessionID)
	c.mu.Lock()
	delete(c.meshCollectors, key)
	c.mu.Unlock()
}

func (c *controller) recordMeshTurnTextLocked(agentID, sessionID, chunk string) {
	if chunk == "" || len(c.meshCollectors) == 0 {
		return
	}
	col := c.meshCollectors[delegatedSessionKey(agentID, sessionID)]
	if col == nil {
		return
	}
	col.mu.Lock()
	if col.text.Len() < defaultMaxResultBytes {
		rem := defaultMaxResultBytes - col.text.Len()
		if len(chunk) > rem {
			col.text.WriteString(chunk[:rem])
		} else {
			col.text.WriteString(chunk)
		}
	}
	col.mu.Unlock()
}

func (col *meshTurnCollector) takeText() string {
	if col == nil {
		return ""
	}
	col.mu.Lock()
	defer col.mu.Unlock()
	out := col.text.String()
	col.text.Reset()
	return out
}

func (c *controller) enabledMeshTargetsLocked() []string {
	targets := []string{ProtonmanAgentID}
	for _, id := range slices.Sorted(maps.Keys(c.cliAgents)) {
		if id == ProtonmanAgentID {
			continue
		}
		if rt := c.cliAgents[id]; rt != nil && rt.profile.Enabled && rt.installed {
			targets = append(targets, id)
		}
	}
	return targets
}

func (c *controller) resolveMeshTarget(profile, explicitTarget string) string {
	if target := normalizeAgentID(explicitTarget); target != "" {
		return target
	}
	c.mu.RLock()
	settings := EnsureProfileDefaults(c.profileSettings)
	c.mu.RUnlock()
	for _, sp := range settings.Subagents {
		if strings.EqualFold(sp.Profile, profile) {
			if rt := normalizeAgentID(sp.Runtime); rt != "" {
				return rt
			}
			break
		}
	}
	return ProtonmanAgentID
}

func (c *controller) meshDelegationEnabled() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.profileSettingsLoaded {
		return true
	}
	return c.profileSettings.SubagentsEnabled
}

var meshCallSeq atomic.Uint64

func (c *controller) executeMeshCall(ctx context.Context, call MeshCall) delegatedSubagentResponse {
	budget := defaultMeshBudget()
	caller := normalizeAgentID(call.CallerAgentID)
	target := normalizeAgentID(call.TargetAgentID)
	if caller == "" {
		caller = ProtonmanAgentID
	}
	if target == "" {
		target = c.resolveMeshTarget(call.Profile, "")
	}
	call.CallerAgentID = caller
	call.TargetAgentID = target
	if call.CallID == "" {
		call.CallID = fmt.Sprintf("mesh-%s-%d", call.Profile, meshCallSeq.Add(1))
	}
	if call.Depth <= 0 {
		call.Depth = 1
	}
	if call.Depth > budget.MaxDepth {
		return delegatedSubagentResponse{
			Status: "failed",
			Error:  fmt.Sprintf("delegation depth %d exceeds max depth %d", call.Depth, budget.MaxDepth),
		}
	}
	if target == caller || slices.Contains(call.Visited, target) {
		return delegatedSubagentResponse{
			Status: "failed",
			Error:  fmt.Sprintf("cycle blocked (%s -> %s)", caller, target),
		}
	}
	if call.Profile == "agility" {
		call.Mutating = false
	}
	if call.Timeout <= 0 {
		call.Timeout = budget.DefaultTimeout
	}

	c.mu.Lock()
	c.ensureMeshStateLocked()
	sched := c.meshSched
	c.mu.Unlock()
	release, err := sched.acquire(ctx, call.Mutating, budget.MaxParallelRead)
	if err != nil {
		return delegatedSubagentResponse{Status: "canceled", Error: "delegation canceled while waiting for workspace lock"}
	}
	defer release()

	visited := append(slices.Clone(call.Visited), target)
	return c.executeDelegatedRun(ctx, caller, nil, delegatedSubagentRequest{
		SessionID:  call.CallerSessionID,
		AgentID:    call.CallID,
		RootTurnID: call.RootTurnID,
		Profile:    call.Profile,
		Runtime:    target,
		Task:       call.Task,
		Context:    call.Context,
		Mutating:   call.Mutating,
		TimeoutMs:  call.Timeout.Milliseconds(),
		Depth:      call.Depth,
		Visited:    visited,
	})
}

func (c *controller) executeMeshBatch(ctx context.Context, calls []MeshCall) []string {
	if len(calls) == 0 {
		return nil
	}
	budget := defaultMeshBudget()
	results := make([]string, len(calls))
	sem := make(chan struct{}, budget.MaxParallelRead)
	var wg sync.WaitGroup
	for i := range calls {
		call := calls[i]
		if call.Mutating {
			res := c.executeMeshCall(ctx, call)
			results[i] = FormatDelegatedResultForParent(call, res, budget.MaxResultBytes)
			continue
		}
		wg.Add(1)
		go func(idx int, mc MeshCall) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[idx] = FormatDelegatedResultForParent(mc, delegatedSubagentResponse{
					Status: "canceled",
					Error:  "delegated run canceled",
				}, budget.MaxResultBytes)
				return
			}
			res := c.executeMeshCall(ctx, mc)
			results[idx] = FormatDelegatedResultForParent(mc, res, budget.MaxResultBytes)
		}(i, call)
	}
	wg.Wait()
	return results
}

func (c *controller) cancelDelegatedRunsForSession(parentAgentID, parentSessionID string) {
	parent := normalizeAgentID(parentAgentID)
	sessID := strings.TrimSpace(parentSessionID)
	if parent == "" || sessID == "" {
		return
	}
	c.mu.RLock()
	var toCancel []*delegatedSubagentRun
	for _, run := range c.delegatedRuns {
		if run != nil && run.parentAgentID == parent && run.parentSessionID == sessID {
			toCancel = append(toCancel, run)
		}
	}
	c.mu.RUnlock()
	for _, run := range toCancel {
		if run.cancel != nil {
			run.cancel()
		}
		if run.childClient != nil && run.childSessionID != "" {
			cancelCtx, cancel := context.WithTimeout(c.context(), delegateCloseTimeout)
			_ = run.childClient.Notify(cancelCtx, "session/cancel", map[string]any{"sessionId": run.childSessionID})
			cancel()
		}
	}
}

func (c *controller) buildMeshSystemPromptForAgent(agentID string) string {
	caller := normalizeAgentID(agentID)
	if !isCLIAgent(caller) {
		return ""
	}
	c.mu.RLock()
	if c.profileSettingsLoaded && !c.profileSettings.SubagentsEnabled {
		c.mu.RUnlock()
		return ""
	}
	if !c.featuresForAgentLocked(caller).SupportsAntigravitySystemPromptAppend {
		c.mu.RUnlock()
		return ""
	}
	settings := EnsureProfileDefaults(c.profileSettings)
	targets := c.enabledMeshTargetsLocked()
	c.mu.RUnlock()
	return BuildACPMeshSystemPrompt(caller, settings.Subagents, targets)
}
