package builtin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/phongsathornpt/protonman/apps/cli/internal/base/diffutil"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/workspace"
	"github.com/phongsathornpt/protonman/apps/cli/internal/platform/checkpoint"
)

type writeFileHandler struct {
	workspace   *workspace.Workspace
	checkpoints checkpoint.Store
}

type writeFileInput struct {
	FilePath       string `json:"filePath"`
	Content        string `json:"content"`
	ExpectedSHA256 string `json:"expectedSha256,omitempty"`
}

func (in *writeFileInput) UnmarshalJSON(data []byte) error {
	type alias writeFileInput
	var aux struct {
		alias
		PathAlias string `json:"path"`
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*in = writeFileInput(aux.alias)
	if in.FilePath == "" {
		in.FilePath = aux.PathAlias
	}
	return nil
}

// NewWriteFile returns the atomic whole-file write adapter.
func NewWriteFile(workspaceRoot *workspace.Workspace, stores ...checkpoint.Store) tool.Handler {
	return writeFileHandler{
		workspace:   workspaceRoot,
		checkpoints: selectCheckpointStore(stores),
	}
}

func (h writeFileHandler) PermissionDetail(arguments json.RawMessage) string {
	var input writeFileInput
	if err := json.Unmarshal(arguments, &input); err != nil {
		return ""
	}
	return managedFileDetail(input.FilePath, []byte(input.Content))
}

func (writeFileHandler) Definition() tool.Definition {
	return tool.Definition{
		Name:                tool.NameEdit,
		Description:         "Create or replace a UTF-8 text file atomically and return SHA-256 evidence for the written content. Prefer this over shell echo/printf/cat heredocs or output redirection used only to write a file.",
		Kind:                tool.KindEdit,
		Mutability:          tool.MutabilityMutating,
		Safety:              tool.SafetyContract{MutationDomain: tool.MutationDomainWorkspace, MutationSafety: tool.MutationSafetyWholeFile, CheckpointPolicy: tool.CheckpointPolicyRequired, Boundary: tool.BoundaryPolicyWorkspaceWrite},
		PermissionDetailKey: "filePath",
		InputAliases: map[string][]string{
			"filePath":       {"path", "filepath"},
			"expectedSha256": {"sha256"},
		},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"filePath": map[string]any{"type": "string"},
				"content":  map[string]any{"type": "string"},
				"expectedSha256": map[string]any{
					"type":        "string",
					"description": "SHA-256 from a complete read result; required when overwriting an existing file",
				},
			},
			"required":             []string{"filePath", "content"},
			"additionalProperties": false,
		},
	}
}

func (h writeFileHandler) Execute(ctx context.Context, call tool.Call) (tool.Result, error) {
	if h.workspace == nil {
		return tool.Result{}, fmt.Errorf("edit write workspace is required")
	}
	var input writeFileInput
	if err := json.Unmarshal(call.Arguments, &input); err != nil {
		return tool.Result{}, tool.WrapToolError(tool.ErrorCodeInvalidArguments, "decode edit write arguments", err)
	}
	input.FilePath = strings.TrimSpace(input.FilePath)
	if input.FilePath == "" {
		return tool.Result{}, tool.NewToolError(tool.ErrorCodeInvalidArguments, "edit write filePath is required")
	}
	resolvedPath, err := h.workspace.Resolve(ctx, input.FilePath)
	if err != nil {
		return tool.Result{}, err
	}
	if err := h.workspace.GuardWholeFileMutation(ctx, resolvedPath); err != nil {
		return tool.Result{}, err
	}
	existing, exists, err := readEditFile(ctx, h.workspace, resolvedPath)
	if err != nil {
		return tool.Result{}, err
	}
	if exists {
		expected := strings.ToLower(strings.TrimSpace(input.ExpectedSHA256))
		decoded, decodeErr := hex.DecodeString(expected)
		if expected == "" {
			recoveryArgs, _ := json.Marshal(map[string]any{"path": input.FilePath})
			return tool.Result{}, tool.NewToolError(tool.ErrorCodeInvalidArguments, "expectedSha256 is required when overwriting an existing file; call read first").WithRecovery(tool.Recovery{
				Action: tool.RecoveryRefreshResource, Tool: tool.NameRead, Arguments: recoveryArgs,
			})
		}
		if decodeErr != nil || len(decoded) != sha256.Size {
			return tool.Result{}, tool.NewToolError(tool.ErrorCodeInvalidArguments, "expectedSha256 must be a 64-character SHA-256 hex digest")
		}
		current := sha256.Sum256(existing)
		if expected != fmt.Sprintf("%x", current[:]) {
			recoveryArgs, _ := json.Marshal(map[string]any{"path": input.FilePath})
			return tool.Result{}, tool.NewToolError(tool.ErrorCodeConflict, "edit write target changed since it was read; refresh the file and retry").WithRecovery(tool.Recovery{
				Action: tool.RecoveryRefreshResource, Tool: "read", Arguments: recoveryArgs,
			})
		}
	}
	checkpointID, err := prepareWorkspaceMutation(ctx, h.workspace, h.checkpoints, h.Definition().Safety, nil, []string{resolvedPath})
	if err != nil {
		return tool.Result{}, err
	}
	displayPath := input.FilePath
	if rel, relErr := h.workspace.RelRead(resolvedPath); relErr == nil && rel != "" {
		displayPath = rel
	}
	if err := atomicWriteResolved(ctx, h.workspace, resolvedPath, []byte(input.Content)); err != nil {
		return tool.Result{
			CallID:       call.ID,
			ToolName:     call.Name,
			CheckpointID: checkpointID,
		}, fmt.Errorf("write %q: %w", input.FilePath, err)
	}
	h.workspace.MarkMutationOwned(ctx, resolvedPath)
	newDigest := sha256.Sum256([]byte(input.Content))
	diff := ""
	if exists {
		diff = diffutil.UnifiedDiff(string(existing), input.Content, displayPath, 3)
	} else {
		diff = diffutil.NewFileDiff(displayPath, input.Content, 3)
	}
	adds, dels := diffutil.DiffStats(diff)
	structured, _ := json.Marshal(map[string]any{
		"path":      displayPath,
		"action":    "write",
		"additions": adds,
		"deletions": dels,
		"diff":      diff,
	})
	return tool.Result{
		CallID:           call.ID,
		ToolName:         call.Name,
		Output:           fmt.Sprintf("Wrote file successfully to %s.", displayPath),
		SHA256:           fmt.Sprintf("%x", newDigest[:]),
		StructuredOutput: structured,
		CheckpointID:     checkpointID,
		MutationCoverage: tool.MutationCoverageFull,
		AffectedPaths:    []string{displayPath},
	}, nil
}
