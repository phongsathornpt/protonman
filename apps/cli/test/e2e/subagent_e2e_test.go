package e2e_test

import (
	"strings"
	"testing"
)

func TestE2ESubagentDelegationSuccess(t *testing.T) {
	ws := newTestWorkspace(t)
	home := newTestHome(t)

	server := newMockLLMServer(t)
	server.SetupWorkspaceConfig(t, home)

	res := runProton(t, runOptions{
		args: []string{"-y", "-p", `/call subagent {"agent":"explore","description":"Explore repository","prompt":"Explore repository structure"}`},
		dir:  ws,
		env:  []string{"PROTONMAN_HOME=" + home},
	})
	if res.exitCode != 0 {
		t.Fatalf("delegation failed: %s %s", res.stdout, res.stderr)
	}
	if !strings.Contains(res.stdout, "background") || !strings.Contains(res.stdout, "sessionID: explore-") {
		t.Fatalf("missing background subagent handle: %s", res.stdout)
	}
}

func TestE2ESubagentDelegationInvalidArguments(t *testing.T) {
	ws := newTestWorkspace(t)
	home := newTestHome(t)

	// 1. Missing prompt
	resMissing := runProton(t, runOptions{
		args: []string{"-y", "-p", `/call subagent {"agent":"explore","description":"Inspect"}`},
		dir:  ws,
		env:  []string{"PROTONMAN_HOME=" + home},
	})
	if resMissing.exitCode == 0 || !strings.Contains(resMissing.stdout+resMissing.stderr, "prompt") {
		t.Fatalf("expected prompt required error, got: %s %s", resMissing.stdout, resMissing.stderr)
	}

	// 2. Unknown agent
	resAgent := runProton(t, runOptions{
		args: []string{"-y", "-p", `/call subagent {"agent":"unknown_agent_xyz","description":"Do work","prompt":"Inspect"}`},
		dir:  ws,
		env:  []string{"PROTONMAN_HOME=" + home},
	})
	if resAgent.exitCode == 0 || !strings.Contains(resAgent.stdout+resAgent.stderr, "unknown agent") {
		t.Fatalf("expected unknown agent error, got: %s %s", resAgent.stdout, resAgent.stderr)
	}
}

func TestE2ESubagentDelegationRejectsPrimaryAndBadModel(t *testing.T) {
	ws := newTestWorkspace(t)
	home := newTestHome(t)
	resPrimary := runProton(t, runOptions{
		args: []string{"-y", "-p", `/call subagent {"agent":"universal","description":"Do work","prompt":"Inspect"}`},
		dir:  ws,
		env:  []string{"PROTONMAN_HOME=" + home},
	})
	if resPrimary.exitCode == 0 || !strings.Contains(resPrimary.stdout+resPrimary.stderr, "cannot run as a subagent") {
		t.Fatalf("expected primary agent rejection, got: %s %s", resPrimary.stdout, resPrimary.stderr)
	}
	resModel := runProton(t, runOptions{
		args: []string{"-y", "-p", `/call subagent {"agent":"explore","description":"Do work","prompt":"Inspect","model":"invalid-ref"}`},
		dir:  ws,
		env:  []string{"PROTONMAN_HOME=" + home},
	})
	if resModel.exitCode == 0 || !strings.Contains(resModel.stdout+resModel.stderr, "provider/model") {
		t.Fatalf("expected invalid model rejection, got: %s %s", resModel.stdout, resModel.stderr)
	}
}
