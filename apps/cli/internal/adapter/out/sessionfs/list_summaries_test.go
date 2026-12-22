package sessionfs

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/session"
)

func TestListSummariesFiltersWorkspaceBeforeReadingMessages(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sessions")
	store, err := NewFileStore(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	// A mismatched workspace_key followed by malformed JSON must be skipped by
	// the early filter without decoding the rest of the state document.
	mismatchDir := filepath.Join(root, "workspace-other-malformed")
	if err := os.MkdirAll(mismatchDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mismatchDir, session.StateFileName),
		[]byte(`{"workspace_key":"other","messages":[`), 0o600); err != nil {
		t.Fatal(err)
	}

	for index, workspace := range []string{"target", "other", "target", "other", "target"} {
		id := "session-" + string(rune('a'+index))
		if err := store.Save(ctx, id, State{
			PermissionMode: permission.ModeAsk.String(),
			WorkspaceKey:   workspace,
			WorkspaceName:  "workspace-" + workspace,
			Messages: []session.Message{{
				Role:    "user",
				Content: "preview " + workspace,
			}},
		}); err != nil {
			t.Fatal(err)
		}
	}

	summaries, err := store.ListSummaries(ctx, ListOptions{WorkspaceKey: "target", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(summaries) != 3 {
		t.Fatalf("summaries = %d, want 3: %#v", len(summaries), summaries)
	}
	for _, summary := range summaries {
		if summary.WorkspaceKey != "target" || summary.Preview != "preview target" || summary.MessageCount != 1 {
			t.Fatalf("summary = %#v, want target workspace summary", summary)
		}
	}
}
