//go:build desktop_wails

package controller

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

func TestDelegatedSubagentGuardsAndIsolation(t *testing.T) {
	c := &controller{
		ctx: context.Background(),
		state: desktopstate.State{
			ActiveProjectID: "p1",
			ActiveSessionID: "parent-s1",
			ActiveAgentID:   ProtonmanAgentID,
			Sessions: []desktopstate.SessionState{
				{ID: "parent-s1", AgentID: ProtonmanAgentID, ProjectID: "p1", Workspace: "/work/repo"},
			},
		},
		cliAgents: map[string]*cliAgentRuntime{
			AntigravityAgentID: {
				profile:   ACPAgentProfile{ID: AntigravityAgentID, DisplayName: "Antigravity", Command: "agy", Enabled: false},
				installed: false,
				state:     "missing",
			},
		},
		agentClients:  make(map[string]agentTransport),
		clientAgents:  make(map[agentTransport]string),
		agentFeatures: make(map[string]acpAgentFeatures),
	}

	// initializeExternalACPParams omits reverse delegation capability to prevent recursion.
	extParams := initializeExternalACPParams()
	extCaps := extParams["clientCapabilities"].(map[string]any)
	if _, hasMeta := extCaps["_meta"]; hasMeta {
		t.Fatal("external runtime initialize params must not advertise _meta delegation capability")
	}
	localParams := initializeACPParams()
	localCaps := localParams["clientCapabilities"].(map[string]any)
	if meta, ok := localCaps["_meta"].(map[string]any); !ok || meta["protonmanSubagentDelegate"] != true {
		t.Fatalf("local initialize params missing protonmanSubagentDelegate capability: %#v", localCaps)
	}

	// Disabled target runtime returns an actionable failed result.
	raw, _ := json.Marshal(delegatedSubagentRequest{
		SessionID: "parent-s1",
		AgentID:   "agility-1",
		Profile:   "agility",
		Runtime:   AntigravityAgentID,
		Task:      "inspect repo",
		Mutating:  false,
	})
	resp, err := c.handleSubagentDelegateRequest(nil, context.Background(), acpclient.Request{
		ID:     json.RawMessage("1"),
		Method: methodSubagentDelegate,
		Params: raw,
	})
	if err != nil {
		t.Fatalf("unexpected RPC error: %v", err)
	}
	res := resp.(delegatedSubagentResponse)
	if res.Status != "failed" || !strings.Contains(res.Error, "enable Antigravity") {
		t.Fatalf("expected disabled runtime error, got %+v", res)
	}

	// Read-only delegated session auto-denies mutating permission requests.
	run := &delegatedSubagentRun{
		agentID:         "agility-1",
		parentAgentID:   ProtonmanAgentID,
		parentSessionID: "parent-s1",
		targetAgentID:   AntigravityAgentID,
		childSessionID:  "child-agy-1",
		profile:         "agility",
		mutating:        false,
		seenEvidence:    make(map[string]struct{}),
		seenChanges:     make(map[string]struct{}),
	}
	c.ensureDelegatedMapsLocked()
	c.delegatedRuns[run.agentID] = run
	c.delegatedBySession[delegatedSessionKey(AntigravityAgentID, run.childSessionID)] = run.agentID

	permParams, _ := json.Marshal(map[string]any{
		"sessionId": "child-agy-1",
		"toolCall":  map[string]any{"title": "edit file", "name": "edit", "command": "rm -rf /tmp/x"},
		"options": []map[string]any{
			{"optionId": "allow", "name": "Allow", "kind": "allow_once"},
			{"optionId": "reject", "name": "Reject", "kind": "reject_once"},
		},
	})
	c.agentClients[AntigravityAgentID] = &acpclient.Client{}
	c.clientAgents[c.agentClients[AntigravityAgentID]] = AntigravityAgentID
	permResp, err := c.handlePermissionRequestFrom(c.agentClients[AntigravityAgentID], context.Background(), acpclient.Request{
		ID:     json.RawMessage("99"),
		Method: requestPermissionMethod,
		Params: permParams,
	})
	if err != nil {
		t.Fatalf("handlePermissionRequestFrom mutating: %v", err)
	}
	outcome := permResp.(map[string]any)["outcome"].(map[string]any)
	if outcome["outcome"] != "selected" || outcome["optionId"] != "reject" {
		t.Fatalf("expected auto-reject for read-only AGI mutating request, got %#v", permResp)
	}

	// Delegated session/update never creates a sidebar session and captures finalText + evidence.
	updateParams, _ := json.Marshal(map[string]any{
		"sessionId": "child-agy-1",
		"update": map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": "text", "text": "traced root cause"},
		},
	})
	c.handleACPEventFrom(c.agentClients[AntigravityAgentID], acpclient.Event{
		Method: "session/update",
		Params: updateParams,
	})
	if len(c.state.Sessions) != 1 || run.finalText.String() != "traced root cause" {
		t.Fatalf("isolation failed: sessions=%d text=%q", len(c.state.Sessions), run.finalText.String())
	}

	// External runtime cannot invoke _protonman/subagent/delegate recursively.
	_, err = c.handleSubagentDelegateRequest(c.agentClients[AntigravityAgentID], context.Background(), acpclient.Request{
		ID:     json.RawMessage("2"),
		Method: methodSubagentDelegate,
		Params: raw,
	})
	if err == nil || !strings.Contains(err.Error(), "nested subagent delegation") {
		t.Fatalf("expected nested delegation rejection, got %v", err)
	}
}

func TestAntigravityDelegatedReadPaths(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "dir with space"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"go.work", "dir with space/go.mod", "blocked.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("private content"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link.txt")); err != nil {
		t.Fatal(err)
	}
	c := &controller{state: desktopstate.State{ActiveSessionID: "other", Sessions: []desktopstate.SessionState{
		{ID: "other", Workspace: t.TempDir()}, {ID: "parent", Workspace: root},
	}}}
	c.permissionSettings.ProtectedPaths = []string{"blocked.txt"}
	params := delegatedSubagentRequest{Profile: "strength", Runtime: AntigravityAgentID, SessionID: "parent", Cwd: "/",
		Task:    "Read go.work, then `dir with space/go.mod`. Do not use shell.",
		Context: "go.work blocked.txt link.txt ../outside.txt /tmp/file.txt https://example.org/a.txt"}
	cwd, protected := c.delegatedWorkspace(ProtonmanAgentID, params.SessionID)
	if cwd != root {
		t.Fatalf("selected cwd = %q, want %q", cwd, root)
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range []string{"agility", "intelligence", "strength", "agi", "int", "str", "custom"} {
		t.Run(profile, func(t *testing.T) {
			req := params
			req.Profile = profile
			req.Mutating = profile != "agility" && profile != "agi"
			got := buildDelegatedPromptText(req, cwd, protected)
			for _, want := range []string{req.Task, req.Context, filepath.Join(canonical, "go.work"), filepath.Join(canonical, "dir with space/go.mod")} {
				if !strings.Contains(got, want) {
					t.Fatalf("missing %q in %s", want, got)
				}
			}
			if strings.Count(got, "For read_file") != 2 || strings.Contains(got, "private content") {
				t.Fatalf("unexpected path expansion: %s", got)
			}
			if strings.Contains(got, "Read-Only Investigation") != !req.Mutating {
				t.Fatalf("unexpected read-only policy: %s", got)
			}
			req.Runtime = ProtonmanAgentID
			if strings.Contains(buildDelegatedPromptText(req, cwd, protected), "For read_file") {
				t.Fatal("unexpected expansion for Protonman")
			}
		})
	}
}
