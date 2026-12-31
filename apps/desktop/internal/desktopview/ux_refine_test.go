//go:build desktop_mygo

package desktopview

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/controller"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/desktopview/model"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
)

func TestActiveSessionContextLocalForNonSSHAgents(t *testing.T) {
	ws := t.TempDir()
	snap := controller.Snapshot{
		State: desktopstate.State{
			ActiveSessionID: "s1",
			ActiveAgentID:   controller.AntigravityAgentID,
			Sessions: []desktopstate.SessionState{
				{ID: "s1", AgentID: controller.AntigravityAgentID, Workspace: ws},
			},
		},
	}
	gotWS, gotAgent, isLocal, _, _ := ActiveSessionContext(snap)
	if !isLocal || gotWS != ws || gotAgent != controller.AntigravityAgentID {
		t.Fatalf("expected antigravity session local, got ws=%q agent=%q local=%v", gotWS, gotAgent, isLocal)
	}

	snap.State.ActiveAgentID = "ssh:prod"
	snap.State.Sessions[0].AgentID = "ssh:prod"
	_, _, isLocalSSH, _, _ := ActiveSessionContext(snap)
	if isLocalSSH {
		t.Fatal("expected ssh:prod session to be non-local")
	}
}

func TestBuildMentionSuggestionsWithAgentsFiltersProtonmanAgents(t *testing.T) {
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "README.md"), []byte("# demo"), 0o600); err != nil {
		t.Fatal(err)
	}
	items := BuildMentionSuggestionsWithAgents(ws, true, false, "")
	if len(items) == 0 {
		t.Fatal("expected workspace file suggestions for local external ACP agent")
	}
	for _, it := range items {
		if it.Kind == "agent" {
			t.Fatalf("must not include Protonman specialist agent %q when includeAgents=false", it.Label)
		}
	}
	foundReadme := false
	for _, it := range items {
		if it.Label == "README.md" {
			foundReadme = true
			break
		}
	}
	if !foundReadme {
		t.Fatalf("expected README.md in suggestions, got %+v", items)
	}
}

func TestCleanToolTargetStripsFilePrefixAndWorkspace(t *testing.T) {
	ws := "/Users/gg/Documents/projectTHORN/protonman-rs"
	cases := []struct {
		verb, target, want string
	}{
		{"Read", "File Users/gg/Documents/projectTHORN/protonman-rs/docs/RULES.md", "docs/RULES.md"},
		{"Read", "File /Users/gg/Documents/projectTHORN/protonman-rs/docs/RULES.md", "docs/RULES.md"},
		{"Edited", "file /Users/gg/Documents/projectTHORN/protonman-rs/worker/src/lib.rs", "worker/src/lib.rs"},
		{"Ran", "cargo test", "cargo test"},
	}
	for _, tc := range cases {
		if got := CleanToolTarget(tc.verb, tc.target, ws); got != tc.want {
			t.Errorf("CleanToolTarget(%q, %q, %q) = %q, want %q", tc.verb, tc.target, ws, got, tc.want)
		}
	}
}

func TestNormalizePermissionModeValueDefaultMapsToAsk(t *testing.T) {
	if got := model.NormalizePermissionModeValue("default"); got != "ask" {
		t.Fatalf("expected default -> ask, got %q", got)
	}
	if got := model.NormalizePermissionModeValue("always-approve"); got != "always-approve" {
		t.Fatalf("expected always-approve preserved, got %q", got)
	}
}
