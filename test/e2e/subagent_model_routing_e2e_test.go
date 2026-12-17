package e2e_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestE2ESubagentUsesConfiguredProjectModelRoute(t *testing.T) {
	ws := newTestWorkspace(t)
	home := newTestHome(t)
	primary := newMockLLMServer(t)
	child := newMockLLMServer(t)

	primary.AddToolCallResponse("delegate-1", "subagent", `{"agent":"explore","description":"Inspect hello.txt","prompt":"Inspect hello.txt"}`)
	primary.AddToolCallResponse("wait-1", "wait", `{}`)
	primary.AddTextResponse("Delegation complete from inline child result.")

	child.AddToolCallResponse("child-read-1", "read", `{"path":"hello.txt"}`)
	child.AddTextResponse(`Child inspected hello.txt.
<proton-subagent-result>{"conclusion":"Child inspected hello.txt.","findings":[{"claim":"hello.txt was inspected","confidence":"high","evidence":[{"tool":"read","target":"hello.txt"},{"tool":"read","target":"missing.txt"}]}],"blockers":[]}</proton-subagent-result>`)

	userConfig := fmt.Sprintf(`{
  "model": {
    "default": "universal-model",
    "provider": "primary"
  },
  "providers": {
    "primary": {
      "type": "openai",
      "base_url": %q,
      "api_key": "primary-key"
    },
    "fast": {
      "type": "openai",
      "base_url": %q,
      "api_key": "fast-key"
    }
  }
}`, primary.URL(), child.URL())
	if err := os.WriteFile(filepath.Join(home, ".protonman", "config.json"), []byte(userConfig), 0o644); err != nil {
		t.Fatalf("write user config: %v", err)
	}

	projectDir := filepath.Join(ws, ".protonman")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatalf("create project config dir: %v", err)
	}
	projectConfig := `{
  "agent": {
    "subagents": {
      "agility": {
        "provider": "fast",
        "model": "agility-model",
        "reasoning_effort": "low"
      }
    }
  }
}`
	if err := os.WriteFile(filepath.Join(projectDir, "config.json"), []byte(projectConfig), 0o644); err != nil {
		t.Fatalf("write project config: %v", err)
	}

	res := runProton(t, runOptions{
		args: []string{"-y", "-p", "Delegate inspection of hello.txt and report the result"},
		dir:  ws,
		env:  []string{"PROTONMAN_HOME=" + home, "PROTONMAN_TRUST_PROJECT=1"},
	})
	if res.exitCode != 0 {
		t.Fatalf("proton failed: stdout=%s stderr=%s", res.stdout, res.stderr)
	}

	childRequests := child.Requests()
	if len(childRequests) < 2 {
		t.Fatalf("child requests = %d, want at least 2", len(childRequests))
	}
	for i, request := range childRequests {
		if got, _ := request["model"].(string); got != "agility-model" {
			t.Fatalf("child request %d model = %q, want agility-model", i, got)
		}
		if got, _ := request["reasoning_effort"].(string); got != "low" {
			t.Fatalf("child request %d reasoning_effort = %q, want low", i, got)
		}
		if !requestMessagesContain(request, `<proton-system-prompt version="17">`) {
			t.Fatalf("child request %d missing Prompt ABI v16: %#v", i, request["messages"])
		}
	}

	primaryRequests := primary.Requests()
	if len(primaryRequests) != 3 {
		t.Fatalf("primary requests = %d, want 3 (spawn, wait, final)", len(primaryRequests))
	}
	finalRequest := primaryRequests[len(primaryRequests)-1]
	waitOutput := ""
	for _, message := range requestMessages(t, finalRequest) {
		if role, _ := message["role"].(string); role != "tool" {
			continue
		}
		content, _ := message["content"].(string)
		if strings.Contains(content, "Child inspected hello.txt") {
			waitOutput = content
			break
		}
	}
	if waitOutput == "" {
		t.Fatalf("final primary request missing wait inline child result: %#v", finalRequest["messages"])
	}
	for _, want := range []string{"background-result kind=", "Child inspected hello.txt", "hello.txt"} {
		if !strings.Contains(waitOutput, want) {
			t.Fatalf("wait result missing %q: %s", want, waitOutput)
		}
	}
	for _, forbidden := range []string{`<proton-subagent-result>`, "missing.txt"} {
		if strings.Contains(waitOutput, forbidden) {
			t.Fatalf("wait result leaked %q: %s", forbidden, waitOutput)
		}
	}
	for i, request := range primaryRequests {
		if got, _ := request["model"].(string); got != "universal-model" {
			t.Fatalf("primary request %d model = %q, want universal-model", i, got)
		}
		if got, exists := request["reasoning_effort"]; exists {
			t.Fatalf("primary request %d unexpectedly inherited child reasoning: %#v", i, got)
		}
	}
	for i, request := range primaryRequests {
		payload, err := json.Marshal(request["messages"])
		if err != nil {
			t.Fatalf("marshal primary request %d messages: %v", i, err)
		}
		for _, action := range []string{`\"action\":\"wait\"`, `\"action\":\"get\"`, `\"action\":\"list\"`} {
			if strings.Contains(string(payload), action) {
				t.Fatalf("primary request %d contains legacy lifecycle polling action %s: %s", i, action, payload)
			}
		}
	}
}
