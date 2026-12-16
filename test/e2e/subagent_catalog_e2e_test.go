package e2e_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestE2ECustomAgentDefinitionIsSpawnableSubagent(t *testing.T) {
	ws := newTestWorkspace(t)
	home := newTestHome(t)
	server := newMockLLMServer(t)
	server.SetupWorkspaceConfig(t, home)

	projectConfig := `{
  "agent": {
    "definitions": {
      "reviewer": {
        "mode": "subagent",
        "description": "Reviews patches",
        "system_prompt": "You review patches.",
        "mutating": false
      },
      "planner": {
        "mode": "primary",
        "description": "Plans work"
      }
    }
  }
}`
	projectDir := filepath.Join(ws, ".protonman")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "config.json"), []byte(projectConfig), 0o644); err != nil {
		t.Fatal(err)
	}

	res := runProton(t, runOptions{
		args: []string{"-y", "-p", `/call subagent {"agent":"reviewer","description":"Review patch","prompt":"Review the change"}`},
		dir:  ws,
		env:  []string{"PROTONMAN_HOME=" + home, "PROTONMAN_TRUST_PROJECT=1"},
	})
	if res.exitCode != 0 {
		t.Fatalf("custom agent spawn failed: %s %s", res.stdout, res.stderr)
	}
	if !strings.Contains(res.stdout, "sessionID: reviewer-") {
		t.Fatalf("custom agent spawn output = %s", res.stdout)
	}

	primary := runProton(t, runOptions{
		args: []string{"-y", "-p", `/call subagent {"agent":"planner","description":"Plan work","prompt":"Plan the change"}`},
		dir:  ws,
		env:  []string{"PROTONMAN_HOME=" + home, "PROTONMAN_TRUST_PROJECT=1"},
	})
	if primary.exitCode == 0 || !strings.Contains(primary.stdout+primary.stderr, "cannot run as a subagent") {
		t.Fatalf("primary custom agent should not be spawnable: %s %s", primary.stdout, primary.stderr)
	}
}
