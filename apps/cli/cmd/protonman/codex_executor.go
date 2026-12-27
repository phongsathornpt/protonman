package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
	"github.com/phongsathornpt/protonman/packages/shared/codexapp"
)

type codexExternalExecutor struct {
	command string
	args    []string
}

func newCodexExternalExecutor() *codexExternalExecutor {
	return &codexExternalExecutor{
		command: "codex",
		args:    []string{"app-server", "--listen", "stdio://"},
	}
}

func (e *codexExternalExecutor) Execute(ctx context.Context, req agent.ExternalRequest, onProgress func(agent.ExternalProgress)) (agent.ExternalResult, error) {
	if strings.ToLower(strings.TrimSpace(req.Runtime)) != "codex" {
		return agent.ExternalResult{}, fmt.Errorf("profile %s is configured to run on external ACP runtime %q, which requires Protonman Desktop (ACP mode); in TUI/headless mode, switch it to protonman, codex, or provider/model in ~/.protonman/config.json", req.Profile, req.Runtime)
	}
	bin, ok := codexapp.ResolveExecutable(e.command)
	if !ok {
		return agent.ExternalResult{}, fmt.Errorf("native codex executable %q not found on PATH (install with npm install -g @openai/codex)", e.command)
	}
	runCtx := ctx
	var cancel context.CancelFunc
	if req.Timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, req.Timeout)
		defer cancel()
	}

	var mu sync.Mutex
	var activeTurnID string
	var textBuf strings.Builder
	var changedSet = make(map[string]struct{})
	var doneCh = make(chan struct {
		status string
		errMsg string
	}, 1)

	client, err := codexapp.StartCommand(runCtx, codexapp.CommandSpec{
		Path: bin,
		Args: e.args,
		Dir:  strings.TrimSpace(req.Cwd),
	}, func(ev codexapp.Event) {
		switch ev.Method {
		case "turn/started":
			var p struct {
				Turn struct {
					ID string `json:"id"`
				} `json:"turn"`
			}
			if json.Unmarshal(ev.Params, &p) == nil && p.Turn.ID != "" {
				mu.Lock()
				activeTurnID = p.Turn.ID
				mu.Unlock()
			}
		case "item/agentMessage/delta":
			var p struct {
				Delta string `json:"delta"`
			}
			if json.Unmarshal(ev.Params, &p) == nil && p.Delta != "" {
				mu.Lock()
				if textBuf.Len() < 256<<10 {
					textBuf.WriteString(p.Delta)
				}
				mu.Unlock()
				if onProgress != nil {
					onProgress(agent.ExternalProgress{Kind: "text", Text: p.Delta})
				}
			}
		case "item/reasoning/summaryTextDelta", "item/reasoning/textDelta":
			var p struct {
				Delta string `json:"delta"`
			}
			if json.Unmarshal(ev.Params, &p) == nil && p.Delta != "" && onProgress != nil {
				onProgress(agent.ExternalProgress{Kind: "thought", Text: p.Delta})
			}
		case "item/started":
			var p struct {
				Item struct {
					Type    string `json:"type"`
					Command string `json:"command"`
					Tool    string `json:"tool"`
				} `json:"item"`
			}
			if json.Unmarshal(ev.Params, &p) == nil && onProgress != nil {
				title := p.Item.Type
				if p.Item.Command != "" {
					title = "bash " + codexapp.CompactTitle(p.Item.Command)
				} else if p.Item.Tool != "" {
					title = p.Item.Tool
				}
				onProgress(agent.ExternalProgress{Kind: "tool_call", ToolName: p.Item.Type, ToolTitle: title, ToolStatus: "in_progress"})
			}
		case "item/completed":
			var p struct {
				Item struct {
					Type             string                `json:"type"`
					Status           string                `json:"status"`
					AggregatedOutput string                `json:"aggregatedOutput"`
					Changes          []codexapp.FileChange `json:"changes"`
				} `json:"item"`
			}
			if json.Unmarshal(ev.Params, &p) != nil {
				return
			}
			if p.Item.Type == "fileChange" {
				mu.Lock()
				for _, ch := range p.Item.Changes {
					if path := strings.TrimSpace(ch.Path); path != "" {
						changedSet[path] = struct{}{}
					}
				}
				mu.Unlock()
			}
			if onProgress != nil && p.Item.Type != "agentMessage" && p.Item.Type != "reasoning" {
				onProgress(agent.ExternalProgress{
					Kind:       "tool_result",
					ToolName:   p.Item.Type,
					ToolStatus: p.Item.Status,
					ToolOutput: codexapp.TruncateUTF8(p.Item.AggregatedOutput, 4096),
				})
			}
		case "turn/completed":
			var p struct {
				Turn struct {
					Status string `json:"status"`
					Error  *struct {
						Message string `json:"message"`
					} `json:"error"`
				} `json:"turn"`
			}
			if json.Unmarshal(ev.Params, &p) == nil {
				msg := ""
				if p.Turn.Error != nil {
					msg = strings.TrimSpace(p.Turn.Error.Message)
				}
				select {
				case doneCh <- struct {
					status string
					errMsg string
				}{status: p.Turn.Status, errMsg: msg}:
				default:
				}
			}
		}
	})
	if err != nil {
		return agent.ExternalResult{}, err
	}
	defer client.Close()

	// Fail closed for non-interactive CLI subagent delegation.
	client.SetRequestHandler(func(_ context.Context, r codexapp.Request) (any, error) {
		switch r.Method {
		case "item/commandExecution/requestApproval", "item/fileChange/requestApproval", "execCommandApproval", "applyPatchApproval":
			return map[string]any{"decision": "decline"}, nil
		case "item/tool/requestUserInput":
			return map[string]any{"answers": map[string]any{}}, nil
		case "mcpServer/elicitation/request":
			return map[string]any{"action": "decline"}, nil
		default:
			return nil, codexapp.ErrMethodNotHandled
		}
	})

	if err := client.Call(runCtx, "initialize", map[string]any{
		"clientInfo":   map[string]any{"name": "protonman-cli", "title": "Protonman CLI", "version": "1"},
		"capabilities": map[string]any{"experimentalApi": true, "requiredHumanApproval": true},
	}, nil); err != nil {
		return agent.ExternalResult{}, err
	}
	if err := client.Notify(runCtx, "initialized", map[string]any{}); err != nil {
		return agent.ExternalResult{}, err
	}

	mode := codexapp.ModePlan
	if req.Mutating {
		mode = codexapp.ModeAsk
	}
	approvalPolicy, sandboxMode, sandboxPolicy := codexapp.PolicyForMode(mode)
	var startResp struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
		Model string `json:"model"`
	}
	threadReq := map[string]any{
		"approvalPolicy": approvalPolicy,
		"sandbox":        sandboxMode,
		"ephemeral":      true,
	}
	if cwd := strings.TrimSpace(req.Cwd); cwd != "" {
		threadReq["cwd"] = cwd
	}
	if err := client.Call(runCtx, "thread/start", threadReq, &startResp); err != nil {
		return agent.ExternalResult{}, err
	}
	threadID := strings.TrimSpace(startResp.Thread.ID)
	if threadID == "" {
		return agent.ExternalResult{}, errors.New("codex thread/start returned empty thread id")
	}

	promptText := strings.TrimSpace(req.Task)
	if ctxText := strings.TrimSpace(req.Context); ctxText != "" {
		promptText = ctxText + "\n\nTask:\n" + promptText
	}
	turnReq := map[string]any{
		"threadId":       threadID,
		"input":          codexapp.BuildUserInput([]codexapp.PromptBlock{{Type: "text", Text: promptText}}),
		"approvalPolicy": approvalPolicy,
		"sandboxPolicy":  sandboxPolicy,
	}
	if cwd := strings.TrimSpace(req.Cwd); cwd != "" {
		turnReq["cwd"] = cwd
	}
	if effort := strings.TrimSpace(string(req.ReasoningEffort)); effort != "" && effort != "auto" && effort != "default" {
		turnReq["effort"] = effort
	}
	var turnResp struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	if err := client.Call(runCtx, "turn/start", turnReq, &turnResp); err != nil {
		return agent.ExternalResult{}, err
	}
	if id := strings.TrimSpace(turnResp.Turn.ID); id != "" {
		mu.Lock()
		if activeTurnID == "" {
			activeTurnID = id
		}
		mu.Unlock()
	}

	select {
	case <-runCtx.Done():
		mu.Lock()
		tid := activeTurnID
		partial := textBuf.String()
		mu.Unlock()
		if tid != "" {
			intCtx, intCancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = client.Call(intCtx, "turn/interrupt", map[string]any{"threadId": threadID, "turnId": tid}, nil)
			intCancel()
		}
		return agent.ExternalResult{FinalText: partial, Model: startResp.Model, Err: runCtx.Err()}, runCtx.Err()
	case <-client.Done():
		mu.Lock()
		partial := textBuf.String()
		mu.Unlock()
		return agent.ExternalResult{FinalText: partial, Model: startResp.Model, Err: codexapp.ErrClosed}, codexapp.ErrClosed
	case res := <-doneCh:
		mu.Lock()
		changed := make([]string, 0, len(changedSet))
		for path := range changedSet {
			changed = append(changed, path)
		}
		final := textBuf.String()
		mu.Unlock()
		if strings.EqualFold(res.status, "failed") {
			errMsg := res.errMsg
			if errMsg == "" {
				errMsg = "codex turn failed"
			}
			return agent.ExternalResult{FinalText: final, Model: startResp.Model, ChangedTargets: changed, Err: errors.New(errMsg)}, errors.New(errMsg)
		}
		if strings.EqualFold(res.status, "interrupted") {
			return agent.ExternalResult{FinalText: final, Model: startResp.Model, ChangedTargets: changed, Err: context.Canceled}, context.Canceled
		}
		return agent.ExternalResult{FinalText: final, Model: startResp.Model, ChangedTargets: changed}, nil
	}
}
