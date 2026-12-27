package main

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
)

func TestCodexExecutorHelperProcess(t *testing.T) {
	if os.Getenv("PROTONMAN_CODEX_EXEC_HELPER") != "1" {
		return
	}
	sc := bufio.NewScanner(os.Stdin)
	var mu sync.Mutex
	send := func(v any) {
		b, _ := json.Marshal(v)
		mu.Lock()
		_, _ = os.Stdout.Write(append(b, '\n'))
		mu.Unlock()
	}
	pending := map[int]chan json.RawMessage{}
	var pendingMu sync.Mutex
	nextID := 1

	for sc.Scan() {
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
		}
		if json.Unmarshal(sc.Bytes(), &msg) != nil {
			continue
		}
		if msg.Method == "" && len(msg.ID) > 0 {
			var id int
			if json.Unmarshal(msg.ID, &id) == nil {
				pendingMu.Lock()
				ch := pending[id]
				delete(pending, id)
				pendingMu.Unlock()
				if ch != nil {
					ch <- msg.Result
				}
			}
			continue
		}
		switch msg.Method {
		case "initialize":
			send(map[string]any{"id": msg.ID, "result": map[string]any{"userAgent": "codex-cli/0.180.0"}})
		case "initialized":
		case "thread/start":
			var p struct {
				Sandbox   string `json:"sandbox"`
				Ephemeral bool   `json:"ephemeral"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			if !p.Ephemeral {
				send(map[string]any{"id": msg.ID, "error": map[string]any{"code": -32000, "message": "expected ephemeral thread"}})
				continue
			}
			send(map[string]any{"id": msg.ID, "result": map[string]any{"thread": map[string]any{"id": "thr-1"}, "model": "gpt-5.4-codex"}})
		case "turn/start":
			var p struct {
				ThreadID      string `json:"threadId"`
				SandboxPolicy struct {
					Type string `json:"type"`
				} `json:"sandboxPolicy"`
				ApprovalPolicy string `json:"approvalPolicy"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			send(map[string]any{"id": msg.ID, "result": map[string]any{"turn": map[string]any{"id": "turn-1"}}})
			go func() {
				send(map[string]any{"method": "turn/started", "params": map[string]any{"turn": map[string]any{"id": "turn-1"}}})
				// Verify non-interactive approvals fail closed (decline).
				pendingMu.Lock()
				id := nextID
				nextID++
				ch := make(chan json.RawMessage, 1)
				pending[id] = ch
				pendingMu.Unlock()
				send(map[string]any{
					"id":     id,
					"method": "item/commandExecution/requestApproval",
					"params": map[string]any{"threadId": p.ThreadID, "command": "rm -rf /"},
				})
				decRaw := <-ch
				var dec struct {
					Decision string `json:"decision"`
				}
				_ = json.Unmarshal(decRaw, &dec)
				send(map[string]any{"method": "item/started", "params": map[string]any{"item": map[string]any{"type": "commandExecution", "command": "go test ./..."}}})
				send(map[string]any{"method": "item/completed", "params": map[string]any{"item": map[string]any{"type": "commandExecution", "status": "completed", "aggregatedOutput": "ok"}}})
				send(map[string]any{"method": "item/completed", "params": map[string]any{"item": map[string]any{"type": "fileChange", "status": "completed", "changes": []map[string]any{{"path": "pkg/a.go"}}}}})
				send(map[string]any{"method": "item/agentMessage/delta", "params": map[string]any{"delta": p.ApprovalPolicy + "/" + p.SandboxPolicy.Type + "/dec=" + dec.Decision}})
				send(map[string]any{"method": "turn/completed", "params": map[string]any{"turn": map[string]any{"id": "turn-1", "status": "completed"}}})
			}()
		}
	}
	os.Exit(0)
}

func TestCodexExternalExecutorPoliciesFailClosedAndTargets(t *testing.T) {
	t.Setenv("PROTONMAN_CODEX_EXEC_HELPER", "1")
	exec := &codexExternalExecutor{
		command: os.Args[0],
		args:    []string{"-test.run=TestCodexExecutorHelperProcess"},
	}

	// Non-codex runtime gives actionable message.
	if _, err := exec.Execute(context.Background(), agent.ExternalRequest{Runtime: "claude", Profile: "strength"}, nil); err == nil || !strings.Contains(err.Error(), "Protonman Desktop") {
		t.Fatalf("expected actionable non-codex error, got %v", err)
	}

	var mu sync.Mutex
	var kinds []string
	onProgress := func(p agent.ExternalProgress) {
		mu.Lock()
		kinds = append(kinds, p.Kind)
		mu.Unlock()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Read-only maps to plan / readOnly and declines approval.
	roRes, err := exec.Execute(ctx, agent.ExternalRequest{Runtime: "codex", Mutating: false, Task: "inspect"}, onProgress)
	if err != nil {
		t.Fatalf("read-only Execute: %v", err)
	}
	if roRes.FinalText != "on-request/readOnly/dec=decline" {
		t.Fatalf("read-only FinalText = %q", roRes.FinalText)
	}
	if roRes.Model != "gpt-5.4-codex" || len(roRes.ChangedTargets) != 1 || roRes.ChangedTargets[0] != "pkg/a.go" {
		t.Fatalf("unexpected roRes: %+v", roRes)
	}
	mu.Lock()
	gotKinds := strings.Join(kinds, ",")
	mu.Unlock()
	for _, want := range []string{"tool_call", "tool_result", "text"} {
		if !strings.Contains(gotKinds, want) {
			t.Fatalf("progress kinds %q missing %q", gotKinds, want)
		}
	}

	// Mutating maps to ask / workspaceWrite and still declines approval non-interactively.
	rwRes, err := exec.Execute(ctx, agent.ExternalRequest{Runtime: "codex", Mutating: true, Task: "edit"}, nil)
	if err != nil {
		t.Fatalf("mutating Execute: %v", err)
	}
	if rwRes.FinalText != "on-request/workspaceWrite/dec=decline" {
		t.Fatalf("mutating FinalText = %q", rwRes.FinalText)
	}
}
