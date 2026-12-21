//go:build desktop || desktop_gio

package controller

import (
	"testing"

	"github.com/phongsathornpt/protonman/internal/app"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

func TestProjectIDForAgentSeparatesLocalAndRemote(t *testing.T) {
	localID := projectIDForAgent(ProtonmanAgentID, "/srv/app/api", "s1")
	remoteA := projectIDForAgent("ssh:staging", "/srv/app/api", "s2")
	remoteB := projectIDForAgent("ssh:prod", "/srv/app/api", "s3")
	if localID == remoteA || remoteA == remoteB {
		t.Fatalf("expected distinct project IDs, got local=%q staging=%q prod=%q", localID, remoteA, remoteB)
	}
	if localID != workspaceKey("/srv/app/api", "s1") {
		t.Fatalf("local project ID should preserve legacy workspaceKey, got %q", localID)
	}
}

func TestFolderAccessMetaPreservesReadOnlyAndPrimary(t *testing.T) {
	proj := desktopstate.ProjectState{
		ID: "ssh:staging:workspace:/srv/app/be",
		Folders: []desktopstate.ProjectFolder{
			{Path: "/srv/app/be", Label: "Backend", Primary: true, Access: app.FolderAccessReadWrite},
			{Path: "/srv/app/fe", Label: "Frontend", Access: app.FolderAccessReadOnly},
		},
	}
	meta := folderAccessMeta(proj, "/srv/app/be", []string{"/srv/app/fe", "/srv/app/shared"})
	if len(meta) != 3 {
		t.Fatalf("meta len = %d, want 3", len(meta))
	}
	if meta[0]["access"] != app.FolderAccessReadWrite || meta[0]["primary"] != true {
		t.Fatalf("primary meta = %+v", meta[0])
	}
	if meta[1]["access"] != app.FolderAccessReadOnly || meta[1]["label"] != "Frontend" {
		t.Fatalf("frontend meta = %+v", meta[1])
	}
	if meta[2]["access"] != app.FolderAccessReadWrite {
		t.Fatalf("unconfigured extra folder should default to read_write, got %+v", meta[2])
	}
}

func TestNewSessionWorkspaceForRemoteSkipsLocalStat(t *testing.T) {
	proj := desktopstate.ProjectState{
		ID:             "ssh:staging:workspace:/nonexistent/remote/api",
		DefaultAgentID: "ssh:staging",
		Folders: []desktopstate.ProjectFolder{
			{Path: "/nonexistent/remote/api", Primary: true, Access: app.FolderAccessReadWrite},
		},
	}
	ws, err := newSessionWorkspaceForAgent("ssh:staging", proj, true)
	if err != nil {
		t.Fatalf("expected remote posix path to be accepted without local stat: %v", err)
	}
	if ws != "/nonexistent/remote/api" {
		t.Fatalf("workspace = %q, want /nonexistent/remote/api", ws)
	}
	if _, err := newSessionWorkspaceForAgent("ssh:staging", desktopstate.ProjectState{
		Folders: []desktopstate.ProjectFolder{{Path: "relative/path", Primary: true}},
	}, true); err == nil {
		t.Fatal("expected relative remote path to be rejected")
	}
}
