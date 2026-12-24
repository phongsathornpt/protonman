package history

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/feature/agent"
)

func TestTranscriptRhythmKeepsActivityGroupsDense(t *testing.T) {
	state := NewHistoryState(1000)
	state.Append(&UserCell{Text: "refactor session runtime"})
	state.Append(&ReasoningCell{Duration: 1200 * time.Millisecond, Content: "plan"})
	state.Append(&ToolCell{Name: "read", Target: "session.go", ToolKind: tool.KindRead, Summary: "84 lines", ShowDetail: true})
	state.Append(&ExecCell{Command: "go test ./...", Stdout: "ok  example/pkg  0.1s", Duration: time.Second, Presentation: &ExecPresentation{Title: "Go test ./...", Summary: "1 package passed", SuppressRaw: true}})
	state.Append(&AgentRunCell{AgentID: "str-1", Profile: agent.ProfileStrength, Task: "trace", State: agent.StateRunning, Activity: "Farming"})
	state.Append(&AgentRunCell{AgentID: "agi-1", Profile: agent.ProfileAgility, Task: "inspect", State: agent.StateRunning, Activity: "Ganking"})
	state.Append(&ToolCell{Name: "todo", Summary: "updated"})
	state.Append(&AssistantCell{Text: "Summary\n\n- done"})

	lines := state.RenderLines()
	joined := ansi.Strip(strings.Join(lines, "\n"))
	for _, want := range []string{
		"refactor session runtime\n\n▶ Thought",
		"Thought for 1.2s\n✓ Read",
		"✓ Read session.go · 84 lines\n✓ Go test ./... · 1 package passed · 1.0s",
		"1 package passed · 1.0s\n\n→ ▶ STR trace",
		"Farming\n→ ▶ AGI inspect",
		"Ganking\n\n✓ Tasks · updated",
		"updated\n\n● Summary",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("transcript rhythm missing %q:\n%s", want, joined)
		}
	}
}

func TestTranscriptRhythmSurvivesIncrementalWidthRebuild(t *testing.T) {
	state := NewHistoryState(1000)
	state.SetWidth(60)
	state.Append(&ReasoningCell{Duration: 1200 * time.Millisecond})
	state.Append(&ToolCell{Name: "read", Target: "session.go", ToolKind: tool.KindRead, Summary: "84 lines", ShowDetail: true})
	state.Append(&ExecCell{Command: "go test ./...", Stdout: "ok  example/pkg  0.1s", Duration: time.Second, Presentation: &ExecPresentation{Title: "Go test ./...", Summary: "1 package passed", SuppressRaw: true}})
	first := state.RenderContentLines()

	state.SetWidth(80)
	state.Append(&AssistantCell{Text: "done"})
	lines := state.RenderContentLines()
	if len(lines) == 0 || len(first) == 0 {
		t.Fatal("empty transcript render")
	}
	// Dense activity lines still have no blank separator after the width rebuild.
	joined := ansi.Strip(strings.Join(lines, "\n"))
	if !strings.Contains(joined, "84 lines\n✓ Go test ./...") {
		t.Fatalf("dense activity grouping lost after rebuild:\n%s", joined)
	}
	if !strings.Contains(joined, "1 package passed · 1.0s\n\n● done") {
		t.Fatalf("assistant separator lost after rebuild:\n%s", joined)
	}
}
