package agenttool

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/model"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/turn"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
	domain "github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	port "github.com/phongsathornpt/protonman/packages/proton-sdk/port"
)

type recordingRunner struct {
	mu      sync.Mutex
	calls   [][]model.Message
	replies []string
	release <-chan struct{}
	onCall  func(callIndex int)
}

func (r *recordingRunner) Run(ctx context.Context, messages []model.Message, _ turn.Sink) (turn.Result, error) {
	r.mu.Lock()
	index := len(r.calls)
	r.calls = append(r.calls, append([]model.Message(nil), messages...))
	release := r.release
	r.mu.Unlock()
	if r.onCall != nil {
		r.onCall(index)
	}
	if index == 0 && release != nil {
		select {
		case <-release:
		case <-ctx.Done():
			return turn.Result{}, ctx.Err()
		}
	}
	reply := "child result"
	if index < len(r.replies) {
		reply = r.replies[index]
	}
	return turn.Result{Message: model.Message{Role: model.RoleAssistant, Content: reply}, Rounds: 1}, nil
}

func (r *recordingRunner) callMessages() [][]model.Message {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([][]model.Message, len(r.calls))
	for i := range r.calls {
		out[i] = append([]model.Message(nil), r.calls[i]...)
	}
	return out
}

func TestOpenCodeSubagentToolSurface(t *testing.T) {
	coord := agent.NewCoordinator(nil, nil, nil, nil)
	defer coord.Close()
	def := NewSubagent(coord).Definition()
	if def.Name != tool.NameSubagent {
		t.Fatalf("name = %q", def.Name)
	}
	props, _ := def.InputSchema["properties"].(map[string]any)
	for _, key := range []string{"agent", "description", "prompt", "model", "sessionID"} {
		if _, ok := props[key]; !ok {
			t.Fatalf("input schema missing %q: %#v", key, props)
		}
	}
	if _, ok := props["action"]; ok {
		t.Fatal("input schema must not expose legacy action discriminator")
	}
	required, _ := def.InputSchema["required"].([]string)
	if len(required) != 3 || required[0] != "agent" || required[1] != "description" || required[2] != "prompt" {
		t.Fatalf("required = %#v", required)
	}
	for _, want := range []string{"Available subagents:", "- explore:", "- general:", "- agility:", "- intelligence:", "- strength:", "(alias: agi)", "(alias: int)", "(alias: str)", "<background-result kind=\"subagent\">", "sessionID"} {
		if !strings.Contains(def.Description, want) {
			t.Fatalf("description missing %q:\n%s", want, def.Description)
		}
	}
	waitDef := NewWaitTool(coord).Definition()
	if waitDef.Name != tool.NameWait || waitDef.ExecutionTimeoutPolicy != tool.ExecutionTimeoutCallerBounded {
		t.Fatalf("wait definition = %+v", waitDef)
	}
	if props, ok := waitDef.InputSchema["properties"].(map[string]any); !ok || len(props) != 0 {
		t.Fatalf("wait input schema = %#v", waitDef.InputSchema)
	}
	cancelDef := NewCancelTool(coord).Definition()
	if cancelDef.Name != tool.NameCancel {
		t.Fatalf("cancel definition name = %q", cancelDef.Name)
	}
	if _, ok := cancelDef.InputSchema["properties"].(map[string]any)["ids"]; !ok {
		t.Fatalf("cancel input schema missing ids: %#v", cancelDef.InputSchema)
	}
}

func TestOpenCodeSubagentSpawnAndCatalogValidation(t *testing.T) {
	runner := &recordingRunner{}
	coord := agent.NewCoordinator(nil, nil, nil, nil, agent.WithRunnerFactory(func(agent.Profile, *toolcall.Service) (turn.Runner, error) {
		return runner, nil
	}))
	defer coord.Close()
	handler := NewSubagent(coord)

	call := func(args map[string]any) tool.Result {
		t.Helper()
		raw, _ := json.Marshal(args)
		c, err := tool.NewCall("call-1", tool.NameSubagent, raw)
		if err != nil {
			t.Fatal(err)
		}
		result, err := handler.Execute(context.Background(), c)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}

	result := call(map[string]any{
		"agent":       "general",
		"description": "Inspect repository",
		"prompt":      "Inspect hello.txt",
	})
	var payload struct {
		SessionID string `json:"sessionID"`
		Status    string `json:"status"`
		Output    string `json:"output"`
	}
	if err := json.Unmarshal(result.StructuredOutput, &payload); err != nil {
		t.Fatalf("structured output=%s err=%v", result.StructuredOutput, err)
	}
	if payload.SessionID == "" || payload.Status != "running" || !strings.Contains(payload.Output, "background") {
		t.Fatalf("payload = %+v output=%q", payload, payload.Output)
	}
	waitResult, err := coord.Wait(context.Background(), payload.SessionID, time.Second)
	if err != nil || waitResult.Result == nil {
		t.Fatalf("wait = %+v err=%v", waitResult, err)
	}
	status, ok := coord.Get(payload.SessionID)
	if !ok || status.Agent != "general" || status.Description != "Inspect repository" || status.Profile != agent.ProfileStrength {
		t.Fatalf("status = %+v ok=%v", status, ok)
	}
	calls := runner.callMessages()
	if len(calls) != 1 || !strings.Contains(calls[0][0].Content, "Task: Inspect hello.txt") {
		t.Fatalf("child messages = %#v", calls)
	}

	for alias, profile := range map[string]agent.Profile{
		"agi": agent.ProfileAgility, "int": agent.ProfileIntelligence, "str": agent.ProfileStrength,
	} {
		result := call(map[string]any{"agent": alias, "description": "Inspect repository", "prompt": "Inspect hello.txt"})
		var child struct {
			SessionID string `json:"sessionID"`
		}
		if err := json.Unmarshal(result.StructuredOutput, &child); err != nil {
			t.Fatal(err)
		}
		if done, err := coord.Wait(context.Background(), child.SessionID, time.Second); err != nil || done.Result == nil {
			t.Fatalf("%s wait = %+v err=%v", alias, done, err)
		}
		if status, ok := coord.Get(child.SessionID); !ok || status.Agent != string(profile) || status.Profile != profile {
			t.Fatalf("%s status = %+v ok=%v", alias, status, ok)
		}
	}

	raw, _ := json.Marshal(map[string]any{"agent": "universal", "description": "bad", "prompt": "x"})
	c, _ := tool.NewCall("call-primary", tool.NameSubagent, raw)
	if _, err := handler.Execute(context.Background(), c); err == nil || !strings.Contains(err.Error(), "cannot run as a subagent") {
		t.Fatalf("primary error = %v", err)
	}
	raw, _ = json.Marshal(map[string]any{"agent": "missing", "description": "bad", "prompt": "x"})
	c, _ = tool.NewCall("call-unknown", tool.NameSubagent, raw)
	if _, err := handler.Execute(context.Background(), c); err == nil || !strings.Contains(err.Error(), "unknown agent") {
		t.Fatalf("unknown error = %v", err)
	}
	raw, _ = json.Marshal(map[string]any{"agent": "explore", "description": "search", "prompt": "find it"})
	c, _ = tool.NewCall("call-explore", tool.NameSubagent, raw)
	if _, err := handler.Execute(context.Background(), c); err != nil {
		t.Fatalf("explore spawn error = %v", err)
	}
}

func TestOpenCodeSubagentFollowUpReusesSessionID(t *testing.T) {
	release := make(chan struct{})
	runner := &recordingRunner{release: release, replies: []string{"first", "second", "third"}}
	coord := agent.NewCoordinator(nil, nil, nil, nil,
		agent.WithMaxRuntime(2*time.Second),
		agent.WithRunnerFactory(func(agent.Profile, *toolcall.Service) (turn.Runner, error) {
			return runner, nil
		}),
	)
	defer coord.Close()
	handler := NewSubagent(coord)
	exec := func(args map[string]any) tool.Result {
		t.Helper()
		raw, _ := json.Marshal(args)
		c, _ := tool.NewCall("call", tool.NameSubagent, raw)
		res, err := handler.Execute(context.Background(), c)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	first := exec(map[string]any{"agent": "general", "description": "work", "prompt": "initial"})
	var firstPayload struct {
		SessionID string `json:"sessionID"`
	}
	_ = json.Unmarshal(first.StructuredOutput, &firstPayload)

	follow := exec(map[string]any{"agent": "general", "description": "work", "prompt": "follow up", "sessionID": firstPayload.SessionID})
	var followPayload struct {
		SessionID string `json:"sessionID"`
	}
	_ = json.Unmarshal(follow.StructuredOutput, &followPayload)
	if followPayload.SessionID != firstPayload.SessionID {
		t.Fatalf("running follow-up sessionID = %q, want %q", followPayload.SessionID, firstPayload.SessionID)
	}
	close(release)
	if _, err := coord.Wait(context.Background(), firstPayload.SessionID, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	calls := runner.callMessages()
	if len(calls) != 2 {
		t.Fatalf("calls = %d, want 2", len(calls))
	}
	if got := calls[1][len(calls[1])-1]; got.Role != model.RoleUser || got.Content != "follow up" {
		t.Fatalf("running follow-up messages = %#v", calls[1])
	}

	// Terminal follow-up continues the same sessionID with the retained transcript.
	third := exec(map[string]any{"agent": "general", "description": "work", "prompt": "after done", "sessionID": firstPayload.SessionID})
	var thirdPayload struct {
		SessionID string `json:"sessionID"`
	}
	_ = json.Unmarshal(third.StructuredOutput, &thirdPayload)
	if thirdPayload.SessionID != firstPayload.SessionID {
		t.Fatalf("finished follow-up sessionID = %q, want %q", thirdPayload.SessionID, firstPayload.SessionID)
	}
	if _, err := coord.Wait(context.Background(), firstPayload.SessionID, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	calls = runner.callMessages()
	if len(calls) != 3 {
		t.Fatalf("calls after terminal follow-up = %d, want 3", len(calls))
	}
	joined := ""
	for _, message := range calls[2] {
		joined += string(message.Role) + ":" + message.Content + "\n"
	}
	for _, want := range []string{"initial", "first", "after done"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("terminal follow-up lost %q from transcript:\n%s", want, joined)
		}
	}
}

func TestOpenCodeWaitAndCancelTools(t *testing.T) {
	release := make(chan struct{})
	runner := &recordingRunner{release: release, replies: []string{"done"}}
	coord := agent.NewCoordinator(nil, nil, nil, nil,
		agent.WithDefaultWaitTimeout(20*time.Millisecond),
		agent.WithRunnerFactory(func(agent.Profile, *toolcall.Service) (turn.Runner, error) {
			return runner, nil
		}),
	)
	defer coord.Close()
	handler := NewSubagent(coord)
	raw, _ := json.Marshal(map[string]any{"agent": "general", "description": "long task", "prompt": "wait"})
	c, _ := tool.NewCall("spawn", tool.NameSubagent, raw)
	res, err := handler.Execute(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		SessionID string `json:"sessionID"`
	}
	_ = json.Unmarshal(res.StructuredOutput, &payload)

	cancelCall, _ := tool.NewCall("cancel", tool.NameCancel, []byte(`{"ids":["`+payload.SessionID+`"]}`))
	cancelRes, err := NewCancelTool(coord).Execute(context.Background(), cancelCall)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cancelRes.Output, "Cancelled") || !strings.Contains(string(cancelRes.StructuredOutput), "cancelled") {
		t.Fatalf("cancel result = %s %s", cancelRes.Output, cancelRes.StructuredOutput)
	}
	waitCall, _ := tool.NewCall("wait", tool.NameWait, []byte(`{}`))
	waitRes, err := NewWaitTool(coord).Execute(context.Background(), waitCall)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(waitRes.StructuredOutput), "timed_out") {
		t.Fatalf("wait result = %s", waitRes.StructuredOutput)
	}
}

func TestOpenCodeWaitReturnsResultInlineWithoutBackgroundDuplicate(t *testing.T) {
	release := make(chan struct{})
	runner := &recordingRunner{release: release, replies: []string{"inline child result"}}
	coord := agent.NewCoordinator(nil, nil, nil, nil,
		agent.WithDefaultWaitTimeout(20*time.Millisecond),
		agent.WithMaxRuntime(2*time.Second),
		agent.WithRunnerFactory(func(agent.Profile, *toolcall.Service) (turn.Runner, error) {
			return runner, nil
		}),
	)
	defer coord.Close()
	ctx := agent.WithTurnRef(context.Background(), agent.TurnRef{SessionID: "session-wait", TurnID: "turn-1"})
	handler := NewSubagent(coord)
	spawnArgs, _ := json.Marshal(map[string]any{
		"agent": "general", "description": "Inline task", "prompt": "work inline",
	})
	spawnCall, _ := tool.NewCall("spawn-inline", tool.NameSubagent, spawnArgs)
	spawnResult, err := handler.Execute(ctx, spawnCall)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		SessionID string `json:"sessionID"`
	}
	_ = json.Unmarshal(spawnResult.StructuredOutput, &payload)
	if payload.SessionID == "" {
		t.Fatalf("spawn payload = %s", spawnResult.StructuredOutput)
	}

	waitCall, _ := tool.NewCall("wait-timeout", tool.NameWait, []byte(`{}`))
	firstWait, err := NewWaitTool(coord).Execute(ctx, waitCall)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(firstWait.StructuredOutput), `"timed_out":true`) {
		t.Fatalf("first wait = %s", firstWait.StructuredOutput)
	}
	close(release)
	secondWait, err := NewWaitTool(coord).Execute(ctx, waitCall)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(secondWait.StructuredOutput), `"timed_out":false`) {
		t.Fatalf("second wait = %s", secondWait.StructuredOutput)
	}
	if !strings.Contains(secondWait.Output, "<background-result") || !strings.Contains(secondWait.Output, "inline child result") {
		t.Fatalf("wait output = %s", secondWait.Output)
	}
	synthesis := agent.NewSynthesisCoordinator(coord)
	batch, err := synthesis.DrainReady(agent.TurnRef{SessionID: "session-wait"})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Results) != 0 {
		t.Fatalf("wait-returned result was also delivered as background result: %+v", batch.Results)
	}
}

func TestOpenCodeFollowUpAfterTerminalDeliversFreshResultVersion(t *testing.T) {
	runner := &recordingRunner{replies: []string{"first conclusion", "second conclusion"}}
	coord := agent.NewCoordinator(nil, nil, nil, nil,
		agent.WithMaxRuntime(2*time.Second),
		agent.WithRunnerFactory(func(agent.Profile, *toolcall.Service) (turn.Runner, error) {
			return runner, nil
		}),
	)
	defer coord.Close()
	ctx := agent.WithTurnRef(context.Background(), agent.TurnRef{SessionID: "session-follow", TurnID: "turn-1"})
	handler := NewSubagent(coord)
	exec := func(args map[string]any) string {
		t.Helper()
		raw, _ := json.Marshal(args)
		call, _ := tool.NewCall("call", tool.NameSubagent, raw)
		result, err := handler.Execute(ctx, call)
		if err != nil {
			t.Fatal(err)
		}
		var payload struct {
			SessionID string `json:"sessionID"`
		}
		_ = json.Unmarshal(result.StructuredOutput, &payload)
		return payload.SessionID
	}
	firstID := exec(map[string]any{"agent": "general", "description": "Follow task", "prompt": "first"})
	if _, err := coord.Wait(context.Background(), firstID, time.Second); err != nil {
		t.Fatal(err)
	}
	synthesis := agent.NewSynthesisCoordinator(coord)
	firstBatch, err := synthesis.DrainReady(agent.TurnRef{SessionID: "session-follow"})
	if err != nil {
		t.Fatal(err)
	}
	if len(firstBatch.Results) != 1 || !strings.Contains(firstBatch.Results[0].Result.Conclusion, "first conclusion") {
		t.Fatalf("first batch = %+v", firstBatch.Results)
	}
	secondID := exec(map[string]any{"agent": "general", "description": "Follow task", "prompt": "second", "sessionID": firstID})
	if secondID != firstID {
		t.Fatalf("follow-up sessionID = %q, want %q", secondID, firstID)
	}
	if _, err := coord.Wait(context.Background(), firstID, time.Second); err != nil {
		t.Fatal(err)
	}
	secondBatch, err := synthesis.DrainReady(agent.TurnRef{SessionID: "session-follow"})
	if err != nil {
		t.Fatal(err)
	}
	if len(secondBatch.Results) != 1 || !strings.Contains(secondBatch.Results[0].Result.Conclusion, "second conclusion") {
		t.Fatalf("second batch = %+v", secondBatch.Results)
	}
	if secondBatch.Results[0].Ref.Version == firstBatch.Results[0].Ref.Version {
		t.Fatalf("follow-up reused result version %d", secondBatch.Results[0].Ref.Version)
	}
}

type catalogTestModel struct{ id string }

func (m catalogTestModel) Provider() string { return "test" }
func (m catalogTestModel) ModelID() string  { return m.id }
func (catalogTestModel) Capabilities() domain.ModelCapabilities {
	return domain.ModelCapabilities{Tools: true}
}
func (catalogTestModel) Stream(context.Context, domain.Request) (port.Stream, error) {
	return nil, nil
}

func TestOpenCodeFollowUpSwitchesAgentAndModel(t *testing.T) {
	runner := &recordingRunner{replies: []string{"first reply", "second reply"}}
	var mu sync.Mutex
	var refs []string
	coord := agent.NewCoordinator(nil, nil, nil, nil,
		agent.WithMaxRuntime(2*time.Second),
		agent.WithAgentModelResolver(func(ref string, fallback port.LanguageModel) (port.LanguageModel, error) {
			mu.Lock()
			refs = append(refs, ref)
			mu.Unlock()
			return catalogTestModel{id: "bound:" + ref}, nil
		}),
		agent.WithRunnerFactory(func(agent.Profile, *toolcall.Service) (turn.Runner, error) {
			return runner, nil
		}),
	)
	defer coord.Close()
	ctx := agent.WithTurnRef(context.Background(), agent.TurnRef{SessionID: "session-switch", TurnID: "turn-1"})
	handler := NewSubagent(coord)
	exec := func(args map[string]any) string {
		t.Helper()
		raw, _ := json.Marshal(args)
		call, _ := tool.NewCall("call", tool.NameSubagent, raw)
		result, err := handler.Execute(ctx, call)
		if err != nil {
			t.Fatal(err)
		}
		var payload struct {
			SessionID string `json:"sessionID"`
		}
		_ = json.Unmarshal(result.StructuredOutput, &payload)
		return payload.SessionID
	}
	firstID := exec(map[string]any{"agent": "explore", "description": "Initial inspect", "prompt": "inspect"})
	if _, err := coord.Wait(context.Background(), firstID, time.Second); err != nil {
		t.Fatal(err)
	}
	if status, _ := coord.Get(firstID); status.Agent != "explore" || status.Profile != agent.ProfileAgility || status.Description != "Initial inspect" {
		t.Fatalf("initial status = %+v", status)
	}

	secondID := exec(map[string]any{
		"agent": "general", "description": "Switched task", "prompt": "implement",
		"model": "prov/next-model#high", "sessionID": firstID,
	})
	if secondID != firstID {
		t.Fatalf("follow-up sessionID = %q, want %q", secondID, firstID)
	}
	if _, err := coord.Wait(context.Background(), firstID, time.Second); err != nil {
		t.Fatal(err)
	}
	status, ok := coord.Get(firstID)
	if !ok {
		t.Fatal("switched child status missing")
	}
	if status.Agent != "general" || status.Profile != agent.ProfileStrength || status.Description != "Switched task" {
		t.Fatalf("switched status = %+v", status)
	}
	if status.Model != "bound:prov/next-model#high" {
		t.Fatalf("switched model = %q, want bound explicit model", status.Model)
	}
	calls := runner.callMessages()
	if len(calls) != 2 {
		t.Fatalf("runner calls = %d, want 2", len(calls))
	}
	joined := ""
	for _, message := range calls[1] {
		joined += string(message.Role) + ":" + message.Content + "\n"
	}
	for _, want := range []string{"inspect", "first reply", "implement"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("switched follow-up lost %q from transcript:\n%s", want, joined)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(refs) != 1 || refs[0] != "prov/next-model#high" {
		t.Fatalf("resolved model refs = %v", refs)
	}
}

func TestOpenCodeActiveFollowUpRejectsAgentSwitch(t *testing.T) {
	release := make(chan struct{})
	runner := &recordingRunner{release: release, replies: []string{"done"}}
	coord := agent.NewCoordinator(nil, nil, nil, nil,
		agent.WithMaxRuntime(2*time.Second),
		agent.WithRunnerFactory(func(agent.Profile, *toolcall.Service) (turn.Runner, error) {
			return runner, nil
		}),
	)
	defer coord.Close()
	ctx := agent.WithTurnRef(context.Background(), agent.TurnRef{SessionID: "session-active-switch", TurnID: "turn-1"})
	handler := NewSubagent(coord)
	spawnArgs, _ := json.Marshal(map[string]any{
		"agent": "explore", "description": "Active task", "prompt": "long work",
	})
	spawnCall, _ := tool.NewCall("spawn", tool.NameSubagent, spawnArgs)
	spawnResult, err := handler.Execute(ctx, spawnCall)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		SessionID string `json:"sessionID"`
	}
	_ = json.Unmarshal(spawnResult.StructuredOutput, &payload)
	followArgs, _ := json.Marshal(map[string]any{
		"agent": "general", "description": "Switch", "prompt": "do more", "sessionID": payload.SessionID,
	})
	followCall, _ := tool.NewCall("follow", tool.NameSubagent, followArgs)
	if _, err := handler.Execute(ctx, followCall); err == nil || !strings.Contains(err.Error(), "running with agent") {
		t.Fatalf("active agent switch error = %v", err)
	}
	close(release)
	if _, err := coord.Wait(context.Background(), payload.SessionID, time.Second); err != nil {
		t.Fatal(err)
	}
	calls := runner.callMessages()
	if len(calls) != 1 {
		t.Fatalf("rejected switch still enqueued follow-up: calls=%d", len(calls))
	}
}
