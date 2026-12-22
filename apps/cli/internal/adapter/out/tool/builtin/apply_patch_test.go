package builtin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/workspace"
)

func TestApplyPatchRollbackRestoresWorkspaceOnMidPatchFailure(t *testing.T) {
	ws := newTestWorkspace(t, nil)
	writeTestFile(t, ws.Root(), "update.txt", "old\n")
	writeTestFile(t, ws.Root(), "delete.txt", "keep me\n")
	if err := os.Chmod(filepath.Join(ws.Root(), "delete.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, ws.Root(), "move-src.txt", "move source\n")

	injected := errors.New("disk full on final write")
	failPath := filepath.Join(ws.Root(), "fail.txt")
	handler := applyPatchHandler{
		workspace:   ws,
		checkpoints: &recordingCheckpointStore{id: "chk-rollback"},
		writeFile: func(ctx context.Context, w *workspace.Workspace, path string, data []byte) error {
			if path == failPath {
				return injected
			}
			return atomicWrite(ctx, w, path, data)
		},
	}

	patch := "*** Begin Patch\n" +
		"*** Add File: add.txt\n" +
		"+new file\n" +
		"*** Update File: update.txt\n" +
		"@@\n" +
		"-old\n" +
		"+new\n" +
		"*** Delete File: delete.txt\n" +
		"*** Update File: move-src.txt\n" +
		"*** Move to: move-dst.txt\n" +
		"@@\n" +
		" move source\n" +
		"+moved\n" +
		"*** Add File: fail.txt\n" +
		"+never persisted\n" +
		"*** End Patch"

	res, err := handler.Execute(context.Background(), newJSONCall(t, "patch-rb", "edit", map[string]any{"patch": patch}))
	if !errors.Is(err, injected) {
		t.Fatalf("Execute() error = %v, want injected error", err)
	}
	if _, statErr := os.Stat(filepath.Join(ws.Root(), "add.txt")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("add.txt should have been rolled back, stat err = %v", statErr)
	}
	if _, statErr := os.Stat(filepath.Join(ws.Root(), "move-dst.txt")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("move-dst.txt should have been rolled back, stat err = %v", statErr)
	}
	if got := string(readTestFile(t, ws.Root(), "update.txt")); got != "old\n" {
		t.Fatalf("update.txt = %q, want old", got)
	}
	if got := string(readTestFile(t, ws.Root(), "delete.txt")); got != "keep me\n" {
		t.Fatalf("delete.txt = %q, want keep me", got)
	}
	if info, statErr := os.Stat(filepath.Join(ws.Root(), "delete.txt")); statErr != nil || info.Mode().Perm() != 0o755 {
		t.Fatalf("delete.txt mode = %v (err=%v), want 0755", info.Mode().Perm(), statErr)
	}
	if got := string(readTestFile(t, ws.Root(), "move-src.txt")); got != "move source\n" {
		t.Fatalf("move-src.txt = %q, want move source", got)
	}
	if !strings.Contains(res.Output, "Rolled back") {
		t.Fatalf("result.Output = %q, want rollback summary", res.Output)
	}
	if len(res.AffectedPaths) != 0 {
		t.Fatalf("result.AffectedPaths = %#v, want empty on clean rollback", res.AffectedPaths)
	}
}

func TestApplyPatchRollbackFailureReportsExactPaths(t *testing.T) {
	ws := newTestWorkspace(t, nil)
	writeTestFile(t, ws.Root(), "update.txt", "old\n")
	writeTestFile(t, ws.Root(), "delete.txt", "keep me\n")

	applyBoom := errors.New("write boom")
	rollbackBoom := errors.New("restore boom")
	failPath := filepath.Join(ws.Root(), "fail.txt")
	deletePath := filepath.Join(ws.Root(), "delete.txt")

	handler := applyPatchHandler{
		workspace:   ws,
		checkpoints: &recordingCheckpointStore{id: "chk-rb-fail"},
		writeFile: func(ctx context.Context, w *workspace.Workspace, path string, data []byte) error {
			if path == failPath {
				return applyBoom
			}
			if path == deletePath {
				return rollbackBoom
			}
			return atomicWrite(ctx, w, path, data)
		},
	}

	patch := "*** Begin Patch\n" +
		"*** Update File: update.txt\n" +
		"@@\n" +
		"-old\n" +
		"+new\n" +
		"*** Delete File: delete.txt\n" +
		"*** Add File: fail.txt\n" +
		"+never persisted\n" +
		"*** End Patch"

	res, err := handler.Execute(context.Background(), newJSONCall(t, "patch-rb-fail", "edit", map[string]any{"patch": patch}))
	if !errors.Is(err, applyBoom) || !errors.Is(err, rollbackBoom) {
		t.Fatalf("Execute() error = %v, want both apply and rollback errors", err)
	}
	if got, want := res.AffectedPaths, []string{"delete.txt"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("AffectedPaths = %#v, want %#v", got, want)
	}
	if !strings.Contains(res.Output, "Failed to roll back") || !strings.Contains(res.Output, "! delete.txt") {
		t.Fatalf("Output missing failed rollback path: %q", res.Output)
	}
	if !strings.Contains(res.Output, "R update.txt") {
		t.Fatalf("Output missing rolled-back path: %q", res.Output)
	}
	if got := string(readTestFile(t, ws.Root(), "update.txt")); got != "old\n" {
		t.Fatalf("update.txt = %q, want old", got)
	}
}

func TestApplyPatchRollbackRunsWhenContextCanceled(t *testing.T) {
	ws := newTestWorkspace(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	firstPath := filepath.Join(ws.Root(), "first.txt")
	handler := applyPatchHandler{
		workspace:   ws,
		checkpoints: &recordingCheckpointStore{id: "chk-cancel"},
		writeFile: func(c context.Context, w *workspace.Workspace, path string, data []byte) error {
			err := atomicWrite(c, w, path, data)
			if path == firstPath && err == nil {
				cancel()
			}
			return err
		},
	}

	patch := "*** Begin Patch\n" +
		"*** Add File: first.txt\n" +
		"+written then canceled\n" +
		"*** Add File: second.txt\n" +
		"+not written\n" +
		"*** End Patch"

	_, err := handler.Execute(ctx, newJSONCall(t, "patch-cancel", "edit", map[string]any{"patch": patch}))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Execute() error = %v, want context.Canceled", err)
	}
	if _, statErr := os.Stat(firstPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("first.txt survived canceled-context rollback, stat err = %v", statErr)
	}
}
