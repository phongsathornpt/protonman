package acp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/phongsathornpt/protonman/apps/cli/internal/core/permission"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/tool"
	"github.com/phongsathornpt/protonman/apps/cli/internal/core/workspace"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

type memProjectRepo struct {
	items map[string]userstores.ProjectWorkspaceSettings
}

func (m *memProjectRepo) Load(context.Context) (map[string]userstores.ProjectWorkspaceSettings, error) {
	return userstores.CloneProjectSettings(m.items), nil
}

func (m *memProjectRepo) Save(_ context.Context, items map[string]userstores.ProjectWorkspaceSettings) error {
	m.items = userstores.CloneProjectSettings(items)
	return nil
}

func newTestACPServerForProjects(t *testing.T, repo *memProjectRepo) *Server {
	t.Helper()
	reg := acpRegistry{handler: acpHandler{definition: tool.Definition{Name: "read", Description: "read", Kind: tool.KindRead}}}
	policy, _ := permission.NewPolicy(permission.Config{})
	svc, err := toolcall.NewService(reg, policy, toolcall.WithMode(permission.ModeAsk))
	if err != nil {
		t.Fatal(err)
	}
	srv, err := New(svc, reg, nil, WithProjectSettings(userstores.NewProjectSettings(repo)))
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

func TestParseAuthorizedFoldersAndWritableRoots(t *testing.T) {
	be := t.TempDir()
	fe := t.TempDir()
	shared := t.TempDir()
	beJSON, _ := json.Marshal(be)
	feJSON, _ := json.Marshal(fe)
	meta := Meta{
		"protonman": json.RawMessage(`{"folders":[` +
			`{"path":` + string(beJSON) + `,"label":"Backend","access":"read_write","primary":true},` +
			`{"path":` + string(feJSON) + `,"label":"Frontend","access":"read_only"}` +
			`]}`),
	}
	folders, err := parseAuthorizedFolders(filepath.Clean(be), []string{filepath.Clean(fe), filepath.Clean(shared)}, meta)
	if err != nil {
		t.Fatalf("parseAuthorizedFolders: %v", err)
	}
	if len(folders) != 3 {
		t.Fatalf("folders len = %d, want 3", len(folders))
	}
	if folders[1].Access != userstores.FolderAccessReadOnly || folders[1].Label != "Frontend" {
		t.Fatalf("frontend folder = %+v, want read_only Frontend", folders[1])
	}
	// Unspecified folder defaults to read_write for ACP v1 compatibility.
	if folders[2].Access != userstores.FolderAccessReadWrite {
		t.Fatalf("shared folder access = %q, want read_write", folders[2].Access)
	}
	primary, extra := writableRootsFromFolders(filepath.Clean(be), folders)
	if primary != filepath.Clean(be) {
		t.Fatalf("primary writable = %q, want %q", primary, filepath.Clean(be))
	}
	if len(extra) != 1 || extra[0] != filepath.Clean(shared) {
		t.Fatalf("extra writable = %v, want [%s]", extra, filepath.Clean(shared))
	}
}

func TestDispatchProjectsCRUDAndListDirs(t *testing.T) {
	repo := &memProjectRepo{}
	srv := newTestACPServerForProjects(t, repo)
	root := t.TempDir()
	be := filepath.Join(root, "backend")
	fe := filepath.Join(root, "frontend")
	if err := os.MkdirAll(filepath.Join(be, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(fe, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".hidden"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}

	savePayload, _ := json.Marshal(userstores.ProjectWorkspaceSettings{
		WorkspaceKey: "proj-1",
		Name:         "Commerce",
		Folders: []userstores.ProjectFolderSettings{
			{Path: be, Label: "Backend", Primary: true, Access: userstores.FolderAccessReadWrite},
			{Path: fe, Label: "Frontend", Access: userstores.FolderAccessReadOnly},
		},
	})
	if _, handled, err := srv.dispatchProjects(context.Background(), RPCRequest{Method: methodProjectSave, Params: savePayload}); !handled || err != nil {
		t.Fatalf("save failed: handled=%v err=%v", handled, err)
	}
	rawList, handled, err := srv.dispatchProjects(context.Background(), RPCRequest{Method: methodProjectList})
	if !handled || err != nil {
		t.Fatalf("list failed: handled=%v err=%v", handled, err)
	}
	list := rawList.(ProjectListResult)
	if len(list.Projects) != 1 || len(list.Projects[0].Folders) != 2 || list.Projects[0].Folders[1].Access != userstores.FolderAccessReadOnly {
		t.Fatalf("unexpected project list: %+v", list.Projects)
	}

	listDirParams, _ := json.Marshal(map[string]string{"path": root})
	rawDirs, handled, err := srv.dispatchProjects(context.Background(), RPCRequest{Method: methodFSListDirs, Params: listDirParams})
	if !handled || err != nil {
		t.Fatalf("list_dirs failed: handled=%v err=%v", handled, err)
	}
	dirs := rawDirs.(ListDirsResult)
	if len(dirs.Entries) != 2 || dirs.Entries[0].Name != "backend" || !dirs.Entries[0].IsGit || dirs.Entries[1].Name != "frontend" {
		t.Fatalf("unexpected dir entries: %+v", dirs.Entries)
	}

	rmParams, _ := json.Marshal(map[string]string{"workspaceKey": "proj-1"})
	if _, handled, err := srv.dispatchProjects(context.Background(), RPCRequest{Method: methodProjectRemove, Params: rmParams}); !handled || err != nil {
		t.Fatalf("remove failed: handled=%v err=%v", handled, err)
	}
	rawList, _, _ = srv.dispatchProjects(context.Background(), RPCRequest{Method: methodProjectList})
	if len(rawList.(ProjectListResult).Projects) != 0 {
		t.Fatalf("expected 0 projects after remove")
	}
}

func TestWorkspacePrimaryReadOnlyBlocksWritesAllowsReads(t *testing.T) {
	ctx := context.Background()
	primary := t.TempDir()
	extra := t.TempDir()
	file := filepath.Join(primary, "main.go")
	if err := os.WriteFile(file, []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.New(primary, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.AddRoot(extra); err != nil {
		t.Fatal(err)
	}
	ws.SetPrimaryReadOnly(true)

	if _, err := ws.ResolveExistingRead(ctx, file); err != nil {
		t.Fatalf("read on read-only primary should succeed: %v", err)
	}
	if _, err := ws.Resolve(ctx, file); !errors.Is(err, workspace.ErrOutsideWorkspace) {
		t.Fatalf("write Resolve on read-only primary = %v, want ErrOutsideWorkspace", err)
	}
	if ws.IsWithinAuthorizedRoot(file) {
		t.Fatal("IsWithinAuthorizedRoot should be false for read-only primary")
	}
	if !ws.IsWithinAuthorizedRoot(filepath.Join(extra, "a.go")) {
		t.Fatal("IsWithinAuthorizedRoot should remain true for read/write extra root")
	}
}
