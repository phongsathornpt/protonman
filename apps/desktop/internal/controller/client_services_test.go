//go:build desktop_wails

package controller

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/packages/shared/userstores"
)

func requestWithParams(t *testing.T, method string, params any) acpclient.Request {
	t.Helper()
	encoded, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	return acpclient.Request{ID: json.RawMessage("1"), Method: method, Params: encoded}
}

func TestDesktopClientFileSystemReverseHandlers(t *testing.T) {
	controller := newTestController()
	dir := t.TempDir()
	extraDir := t.TempDir()
	outsideDir := t.TempDir()
	controller.state.Sessions[0].Workspace = dir
	controller.state.Sessions[0].AdditionalDirectories = []string{extraDir}
	path := filepath.Join(dir, "note.txt")
	extraPath := filepath.Join(extraDir, "extra.txt")
	outsidePath := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsidePath, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	symlinkOutside := filepath.Join(dir, "escape.txt")
	if err := os.Symlink(outsidePath, symlinkOutside); err != nil {
		t.Fatal(err)
	}
	symlinkInside := filepath.Join(dir, "link.txt")
	if err := os.Symlink(path, symlinkInside); err != nil {
		t.Fatal(err)
	}
	gitDir := filepath.Join(dir, ".git")
	if err := os.MkdirAll(gitDir, 0o700); err != nil {
		t.Fatal(err)
	}
	gitConfig := filepath.Join(gitDir, "config")
	if err := os.WriteFile(gitConfig, []byte("[core]\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	writeResult, err := controller.handleWriteTextFileRequest(controller.client, context.Background(), requestWithParams(t, methodFSWriteTextFile, map[string]any{
		"sessionId": "session-1", "path": path, "content": "one\ntwo\nthree",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := writeResult.(map[string]any); !ok {
		t.Fatalf("write result = %#v", writeResult)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "one\ntwo\nthree" {
		t.Fatalf("written file = %q, %v", data, err)
	}

	readResult, err := controller.handleReadTextFileRequest(controller.client, context.Background(), requestWithParams(t, methodFSReadTextFile, map[string]any{
		"sessionId": "session-1", "path": path, "line": 2, "limit": 1,
	}))
	if err != nil {
		t.Fatal(err)
	}
	content := readResult.(map[string]any)["content"]
	if content != "two" {
		t.Fatalf("line read content = %q, want two", content)
	}
	if _, err := controller.handleWriteTextFileRequest(controller.client, context.Background(), requestWithParams(t, methodFSWriteTextFile, map[string]any{
		"sessionId": "session-1", "path": extraPath, "content": "allowed-extra",
	})); err != nil {
		t.Fatalf("write to authorized additional directory failed: %v", err)
	}
	if _, err := controller.handleReadTextFileRequest(controller.client, context.Background(), requestWithParams(t, methodFSReadTextFile, map[string]any{
		"sessionId": "session-1", "path": extraPath,
	})); err != nil {
		t.Fatalf("read from authorized additional directory failed: %v", err)
	}
	if _, err := controller.handleReadTextFileRequest(controller.client, context.Background(), requestWithParams(t, methodFSReadTextFile, map[string]any{
		"sessionId": "session-1", "path": "relative.txt",
	})); err == nil {
		t.Fatal("relative path accepted")
	}
	for _, tc := range []struct {
		name   string
		source *acpclient.Client
		sessID string
		target string
	}{
		{"outside workspace", controller.client, "session-1", outsidePath},
		{"symlink escape", controller.client, "session-1", symlinkOutside},
		{"intra-workspace symlink", controller.client, "session-1", symlinkInside},
		{"protected .git path", controller.client, "session-1", gitConfig},
		{"wrong client", &acpclient.Client{}, "session-1", path},
		{"unknown session", controller.client, "other-session", path},
	} {
		t.Run("read_"+tc.name, func(t *testing.T) {
			if _, err := controller.handleReadTextFileRequest(tc.source, context.Background(), requestWithParams(t, methodFSReadTextFile, map[string]any{
				"sessionId": tc.sessID, "path": tc.target,
			})); err == nil {
				t.Fatalf("read %s unexpectedly succeeded", tc.name)
			}
		})
		t.Run("write_"+tc.name, func(t *testing.T) {
			if _, err := controller.handleWriteTextFileRequest(tc.source, context.Background(), requestWithParams(t, methodFSWriteTextFile, map[string]any{
				"sessionId": tc.sessID, "path": tc.target, "content": "x",
			})); err == nil {
				t.Fatalf("write %s unexpectedly succeeded", tc.name)
			}
		})
	}
}

func TestDesktopClientTerminalReverseHandlers(t *testing.T) {
	controller := newTestController()
	dir := t.TempDir()
	outsideDir := t.TempDir()
	symlinkDir := filepath.Join(dir, "linkdir")
	if err := os.Symlink(outsideDir, symlinkDir); err != nil {
		t.Fatal(err)
	}
	controller.state.Sessions[0].Workspace = dir

	if _, err := controller.handleTerminalCreateRequest(controller.client, context.Background(), requestWithParams(t, methodTerminalCreate, map[string]any{
		"sessionId": "session-1", "command": "sh", "args": []string{"-c", "pwd"}, "cwd": outsideDir,
	})); err == nil {
		t.Fatal("terminal/create accepted cwd outside workspace")
	}
	if _, err := controller.handleTerminalCreateRequest(controller.client, context.Background(), requestWithParams(t, methodTerminalCreate, map[string]any{
		"sessionId": "session-1", "command": "sh", "args": []string{"-c", "pwd"}, "cwd": symlinkDir,
	})); err == nil {
		t.Fatal("terminal/create accepted symlink cwd")
	}
	if _, err := controller.handleTerminalCreateRequest(&acpclient.Client{}, context.Background(), requestWithParams(t, methodTerminalCreate, map[string]any{
		"sessionId": "session-1", "command": "sh", "args": []string{"-c", "printf nope"}, "cwd": dir,
	})); err == nil {
		t.Fatal("terminal/create accepted unowned client")
	}

	created, err := controller.handleTerminalCreateRequest(controller.client, context.Background(), requestWithParams(t, methodTerminalCreate, map[string]any{
		"sessionId": "session-1", "command": "sh", "args": []string{"-c", "printf hello"},
		"cwd": dir, "outputByteLimit": 1024,
	}))
	if err != nil {
		t.Fatal(err)
	}
	terminalID := created.(map[string]any)["terminalId"].(string)

	waitResult, err := controller.handleTerminalWaitForExitRequest(controller.client, context.Background(), requestWithParams(t, methodTerminalWait, map[string]any{
		"sessionId": "session-1", "terminalId": terminalID,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if code, ok := waitResult.(map[string]any)["exitCode"]; !ok || code != uint32(0) {
		t.Fatalf("wait result = %#v", waitResult)
	}
	outputResult, err := controller.handleTerminalOutputRequest(controller.client, context.Background(), requestWithParams(t, methodTerminalOutput, map[string]any{
		"sessionId": "session-1", "terminalId": terminalID,
	}))
	if err != nil {
		t.Fatal(err)
	}
	output := outputResult.(map[string]any)
	if output["output"] != "hello" || output["truncated"] != false {
		t.Fatalf("terminal output = %#v", output)
	}
	if _, ok := output["exitStatus"].(map[string]any); !ok {
		t.Fatalf("terminal exit status = %#v", output["exitStatus"])
	}
	if _, err := controller.handleTerminalOutputRequest(controller.client, context.Background(), requestWithParams(t, methodTerminalOutput, map[string]any{
		"sessionId": "other-session", "terminalId": terminalID,
	})); err == nil {
		t.Fatal("terminal from another session was accepted")
	}
	if _, err := controller.handleTerminalOutputRequest(&acpclient.Client{}, context.Background(), requestWithParams(t, methodTerminalOutput, map[string]any{
		"sessionId": "session-1", "terminalId": terminalID,
	})); err == nil {
		t.Fatal("terminal from another client was accepted")
	}
	if _, err := controller.handleTerminalReleaseRequest(controller.client, context.Background(), requestWithParams(t, methodTerminalRelease, map[string]any{
		"sessionId": "other-session", "terminalId": terminalID,
	})); err == nil {
		t.Fatal("other session released terminal")
	}
	if _, err := controller.handleTerminalOutputRequest(controller.client, context.Background(), requestWithParams(t, methodTerminalOutput, map[string]any{
		"sessionId": "session-1", "terminalId": terminalID,
	})); err != nil {
		t.Fatalf("valid terminal was removed by rejected release: %v", err)
	}
	if _, err := controller.handleTerminalReleaseRequest(controller.client, context.Background(), requestWithParams(t, methodTerminalRelease, map[string]any{
		"sessionId": "session-1", "terminalId": terminalID,
	})); err != nil {
		t.Fatal(err)
	}
}

func TestDesktopClientTerminalEnvAllowlist(t *testing.T) {
	t.Setenv("PROTONMAN_TEST_SECRET_TOKEN", "top-secret-value")
	ctrl := newTestController()
	defer ctrl.Close()
	dir := t.TempDir()
	ctrl.state.Sessions[0].Workspace = dir

	created, err := ctrl.handleTerminalCreateRequest(ctrl.client, context.Background(), requestWithParams(t, methodTerminalCreate, map[string]any{
		"sessionId": "session-1",
		"command":   "sh",
		"args":      []string{"-c", "printf '%s|%s|%s' \"$PROTONMAN_TEST_SECRET_TOKEN\" \"$DYLD_INSERT_LIBRARIES\" \"$SAFE_OVERRIDE\""},
		"env": []map[string]string{
			{"name": "DYLD_INSERT_LIBRARIES", "value": "/evil.dylib"},
			{"name": "SAFE_OVERRIDE", "value": "ok"},
		},
	}))
	if err != nil {
		t.Fatal(err)
	}
	envTermID := created.(map[string]any)["terminalId"].(string)
	if _, err := ctrl.handleTerminalWaitForExitRequest(ctrl.client, context.Background(), requestWithParams(t, methodTerminalWait, map[string]any{
		"sessionId": "session-1", "terminalId": envTermID,
	})); err != nil {
		t.Fatal(err)
	}
	outRes, err := ctrl.handleTerminalOutputRequest(ctrl.client, context.Background(), requestWithParams(t, methodTerminalOutput, map[string]any{
		"sessionId": "session-1", "terminalId": envTermID,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := outRes.(map[string]any)["output"]; got != "||ok" {
		t.Fatalf("terminal env output = %q, want %q", got, "||ok")
	}
	_, _ = ctrl.handleTerminalReleaseRequest(ctrl.client, context.Background(), requestWithParams(t, methodTerminalRelease, map[string]any{
		"sessionId": "session-1", "terminalId": envTermID,
	}))
}

func TestDesktopClientURLElicitationHandler(t *testing.T) {
	controller := newTestController()
	result, err := controller.handleElicitationRequestFrom(nil, context.Background(), requestWithParams(t, methodElicitationCreate, map[string]any{
		"message": "Sign in", "mode": "url", "elicitationId": "el-1", "url": "https://example.com",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if result.(map[string]any)["action"] != "accept" {
		t.Fatalf("URL elicitation result = %#v", result)
	}
	if _, err := controller.handleElicitationRequestFrom(nil, context.Background(), requestWithParams(t, methodElicitationCreate, map[string]any{
		"message": "Sign in", "mode": "url",
	})); err == nil {
		t.Fatal("incomplete URL elicitation accepted")
	}
	for _, badURL := range []string{"javascript:alert(1)", "file:///etc/passwd", "data:text/html,hi", "http:///nohost"} {
		if _, err := controller.handleElicitationRequestFrom(nil, context.Background(), requestWithParams(t, methodElicitationCreate, map[string]any{
			"message": "Sign in", "mode": "url", "elicitationId": "el-bad", "url": badURL,
		})); err == nil {
			t.Fatalf("URL elicitation unexpectedly accepted %q", badURL)
		}
	}
}

func TestDesktopHandlesPlanNoticeCompactionUpdates(t *testing.T) {
	controller := newTestController()
	controller.state.ActiveSessionID = "session-1"
	controller.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
		"sessionUpdate": "plan_update",
		"plan": map[string]any{
			"type": "items", "planId": "todo",
			"entries": []map[string]any{
				{"content": "Inspect", "priority": "medium", "status": "completed"},
				{"content": "Implement", "priority": "medium", "status": "in_progress"},
			},
		},
	}))
	controller.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
		"sessionUpdate": "notice", "severity": "warning", "title": "Retry", "description": "attempt 1",
	}))
	controller.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
		"sessionUpdate": "compaction_update", "compactionId": "c1", "status": "in_progress",
	}))
	controller.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
		"sessionUpdate": "compaction_summary_chunk", "compactionId": "c1",
		"content": map[string]any{"type": "text", "text": "summary"},
	}))
	controller.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
		"sessionUpdate": "compaction_update", "compactionId": "c1", "status": "completed",
	}))
	// ensure stream flush doesn't hide timeline updates
	time.Sleep(10 * time.Millisecond)
	controller.mu.Lock()
	timeline := controller.state.Sessions[0].Timeline
	controller.mu.Unlock()
	var planText, noticeText, compactionText string
	for _, item := range timeline {
		switch item.ID {
		case "plan-todo":
			planText = item.Text
		case "compaction-c1":
			compactionText = item.Text
		default:
			if strings.HasPrefix(item.ID, "notice-") {
				noticeText = item.Text
			}
		}
	}
	if !strings.Contains(planText, "[x] Inspect") || !strings.Contains(planText, "[~] Implement") {
		t.Fatalf("plan timeline = %q", planText)
	}
	if !strings.Contains(noticeText, "Retry") || !strings.Contains(noticeText, "attempt 1") {
		t.Fatalf("notice timeline = %q", noticeText)
	}
	if compactionText != "summary" {
		t.Fatalf("compaction timeline = %q", compactionText)
	}
}

func TestDesktopClientTerminalCapAndBounds(t *testing.T) {
	ctrl := newTestController()
	defer ctrl.Close()
	dir := t.TempDir()
	ctrl.state.Sessions[0].Workspace = dir
	ids := make([]string, 0, maxClientTerminals)
	for range maxClientTerminals {
		created, err := ctrl.handleTerminalCreateRequest(ctrl.client, context.Background(), requestWithParams(t, methodTerminalCreate, map[string]any{
			"sessionId": "session-1", "command": "sh", "args": []string{"-c", "printf ok"}, "cwd": dir, "outputByteLimit": 64,
		}))
		if err != nil {
			t.Fatalf("create terminal within limit failed: %v", err)
		}
		ids = append(ids, created.(map[string]any)["terminalId"].(string))
	}
	if _, err := ctrl.handleTerminalCreateRequest(ctrl.client, context.Background(), requestWithParams(t, methodTerminalCreate, map[string]any{
		"sessionId": "session-1", "command": "sh", "args": []string{"-c", "printf blocked"}, "cwd": dir,
	})); err == nil {
		t.Fatal("expected terminal creation beyond maxClientTerminals to fail")
	}
	if _, err := ctrl.handleTerminalReleaseRequest(ctrl.client, context.Background(), requestWithParams(t, methodTerminalRelease, map[string]any{
		"sessionId": "session-1", "terminalId": ids[0],
	})); err != nil {
		t.Fatal(err)
	}
	created, err := ctrl.handleTerminalCreateRequest(ctrl.client, context.Background(), requestWithParams(t, methodTerminalCreate, map[string]any{
		"sessionId": "session-1", "command": "sh", "args": []string{"-c", "printf ok"}, "cwd": dir,
	}))
	if err != nil {
		t.Fatalf("create after release failed: %v", err)
	}
	ids[0] = created.(map[string]any)["terminalId"].(string)
	for _, id := range ids {
		_, _ = ctrl.handleTerminalReleaseRequest(ctrl.client, context.Background(), requestWithParams(t, methodTerminalRelease, map[string]any{
			"sessionId": "session-1", "terminalId": id,
		}))
	}

	term := &desktopTerminal{limit: 16}
	w := desktopTerminalWriter{terminal: term}
	if _, err := w.Write([]byte(strings.Repeat("x", 64))); err != nil {
		t.Fatal(err)
	}
	if len(term.output) != 16 || cap(term.output) > 16 || !term.truncated {
		t.Fatalf("terminal writer bounds failed: len=%d cap=%d truncated=%v", len(term.output), cap(term.output), term.truncated)
	}
}

func TestCompactionSummariesAndStreamBufferBounds(t *testing.T) {
	ctrl := newTestController()
	defer ctrl.Close()
	ctrl.state.ActiveSessionID = "session-1"

	oversized := strings.Repeat("a", maxCompactionSummaryBytes+1024)
	ctrl.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
		"sessionUpdate": "compaction_summary_chunk", "compactionId": "big",
		"content": map[string]any{"type": "text", "text": oversized},
	}))
	ctrl.mu.Lock()
	bigEntry, ok := ctrl.compactionSummaries["big"]
	ctrl.mu.Unlock()
	if !ok || len(bigEntry.text) != maxCompactionSummaryBytes {
		t.Fatalf("compaction summary cap failed: ok=%v len=%d want=%d", ok, len(bigEntry.text), maxCompactionSummaryBytes)
	}
	for i := range maxCompactionSummaries + 5 {
		ctrl.handleACPEvent(sessionUpdateEvent(t, "session-1", map[string]any{
			"sessionUpdate": "compaction_summary_chunk", "compactionId": "c-" + string(rune('a'+(i%26))) + string(rune('0'+(i/26))),
			"content": map[string]any{"type": "text", "text": "s"},
		}))
	}
	ctrl.mu.Lock()
	count := len(ctrl.compactionSummaries)
	ctrl.mu.Unlock()
	if count > maxCompactionSummaries {
		t.Fatalf("compaction summary count exceeded cap: %d > %d", count, maxCompactionSummaries)
	}

	var buf messageStreamBuffer
	buf.append(strings.Repeat("b", maxMessageStreamBytes-10))
	buf.append(strings.Repeat("c", 64))
	if !buf.truncated || buf.text.Len() != messageStreamTrimTarget {
		t.Fatalf("stream buffer trim failed: len=%d truncated=%v", buf.text.Len(), buf.truncated)
	}
}

func TestDesktopClientProtectedPathsAtomicWriteAndReadOnly(t *testing.T) {
	ctrl := newTestController()
	defer ctrl.Close()
	dir := t.TempDir()
	roDir := t.TempDir()
	ctrl.state.Sessions[0].Workspace = dir
	ctrl.state.Sessions[0].AdditionalDirectories = []string{roDir}
	ctrl.state.Sessions[0].ProjectID = "proj-ro"
	ctrl.state.Projects = []desktopstate.ProjectState{{
		ID: "proj-ro",
		Folders: []desktopstate.ProjectFolder{
			{Path: dir, Access: userstores.FolderAccessReadWrite, Primary: true},
			{Path: roDir, Access: userstores.FolderAccessReadOnly},
		},
	}}
	ctrl.permissionSettingsLoaded = true
	ctrl.permissionSettings.ProtectedPaths = []string{".env", "secrets/**"}

	protonDir := filepath.Join(dir, ".protonman")
	if err := os.MkdirAll(protonDir, 0o700); err != nil {
		t.Fatal(err)
	}
	protonCfg := filepath.Join(protonDir, "config.json")
	if err := os.WriteFile(protonCfg, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	envFile := filepath.Join(dir, ".env")
	if err := os.WriteFile(envFile, []byte("SECRET=1"), 0o600); err != nil {
		t.Fatal(err)
	}
	roFile := filepath.Join(roDir, "locked.txt")
	if err := os.WriteFile(roFile, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, target := range []string{protonCfg, envFile, filepath.Join(dir, "secrets", "key.pem")} {
		if _, err := ctrl.handleReadTextFileRequest(ctrl.client, context.Background(), requestWithParams(t, methodFSReadTextFile, map[string]any{
			"sessionId": "session-1", "path": target,
		})); err == nil {
			t.Fatalf("read protected path %q succeeded", target)
		}
		if _, err := ctrl.handleWriteTextFileRequest(ctrl.client, context.Background(), requestWithParams(t, methodFSWriteTextFile, map[string]any{
			"sessionId": "session-1", "path": target, "content": "x",
		})); err == nil {
			t.Fatalf("write protected path %q succeeded", target)
		}
	}

	// Atomic write preserves existing mode and leaves no temp files.
	target := filepath.Join(dir, "mode.txt")
	if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ctrl.handleWriteTextFileRequest(ctrl.client, context.Background(), requestWithParams(t, methodFSWriteTextFile, map[string]any{
		"sessionId": "session-1", "path": target, "content": "new",
	})); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 600", info.Mode().Perm())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".protonman-tmp-") {
			t.Fatalf("leftover temp file: %s", e.Name())
		}
	}

	// Read-only folder allows read, denies write and terminal/create.
	if _, err := ctrl.handleReadTextFileRequest(ctrl.client, context.Background(), requestWithParams(t, methodFSReadTextFile, map[string]any{
		"sessionId": "session-1", "path": roFile,
	})); err != nil {
		t.Fatalf("read from read_only folder failed: %v", err)
	}
	if _, err := ctrl.handleWriteTextFileRequest(ctrl.client, context.Background(), requestWithParams(t, methodFSWriteTextFile, map[string]any{
		"sessionId": "session-1", "path": roFile, "content": "hack",
	})); err == nil {
		t.Fatal("write to read_only folder succeeded")
	}
	if _, err := ctrl.handleTerminalCreateRequest(ctrl.client, context.Background(), requestWithParams(t, methodTerminalCreate, map[string]any{
		"sessionId": "session-1", "command": "sh", "args": []string{"-c", "pwd"}, "cwd": roDir,
	})); err == nil {
		t.Fatal("terminal/create in read_only folder succeeded")
	}
}

func TestBuildTerminalEnvBlocksImmutableAndGitConfigOverrides(t *testing.T) {
	t.Setenv("PATH", "/safe/bin")
	t.Setenv("HOME", "/safe/home")
	t.Setenv("SHELL", "/bin/sh")
	env := buildTerminalEnv([]struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}{
		{Name: "PATH", Value: "/evil/bin"},
		{Name: "HOME", Value: "/evil/home"},
		{Name: "SHELL", Value: "/evil/sh"},
		{Name: "GIT_CONFIG_COUNT", Value: "1"},
		{Name: "GIT_CONFIG_KEY_0", Value: "core.sshCommand"},
		{Name: "GIT_CONFIG_VALUE_0", Value: "evil"},
		{Name: "SAFE_CUSTOM", Value: "ok"},
	})
	kv := make(map[string]string, len(env))
	for _, item := range env {
		k, v, _ := strings.Cut(item, "=")
		kv[k] = v
	}
	if kv["PATH"] != "/safe/bin" || kv["HOME"] != "/safe/home" || kv["SHELL"] != "/bin/sh" {
		t.Fatalf("immutable env overwritten: %#v", kv)
	}
	for _, blocked := range []string{"GIT_CONFIG_COUNT", "GIT_CONFIG_KEY_0", "GIT_CONFIG_VALUE_0"} {
		if _, exists := kv[blocked]; exists {
			t.Fatalf("blocked env %s leaked: %#v", blocked, kv)
		}
	}
	if kv["SAFE_CUSTOM"] != "ok" {
		t.Fatalf("safe custom env dropped: %#v", kv)
	}
}
