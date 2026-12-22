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

	"github.com/phongsathornpt/protonman/internal/adapter/out/acpclient"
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
	path := filepath.Join(dir, "note.txt")

	writeResult, err := controller.handleWriteTextFileRequest(context.Background(), requestWithParams(t, methodFSWriteTextFile, map[string]any{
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

	readResult, err := controller.handleReadTextFileRequest(context.Background(), requestWithParams(t, methodFSReadTextFile, map[string]any{
		"sessionId": "session-1", "path": path, "line": 2, "limit": 1,
	}))
	if err != nil {
		t.Fatal(err)
	}
	content := readResult.(map[string]any)["content"]
	if content != "two" {
		t.Fatalf("line read content = %q, want two", content)
	}
	if _, err := controller.handleReadTextFileRequest(context.Background(), requestWithParams(t, methodFSReadTextFile, map[string]any{
		"sessionId": "session-1", "path": "relative.txt",
	})); err == nil {
		t.Fatal("relative path accepted")
	}
}

func TestDesktopClientTerminalReverseHandlers(t *testing.T) {
	controller := newTestController()
	dir := t.TempDir()
	created, err := controller.handleTerminalCreateRequest(context.Background(), requestWithParams(t, methodTerminalCreate, map[string]any{
		"sessionId": "session-1", "command": "sh", "args": []string{"-c", "printf hello"},
		"cwd": dir, "outputByteLimit": 1024,
	}))
	if err != nil {
		t.Fatal(err)
	}
	terminalID := created.(map[string]any)["terminalId"].(string)

	waitResult, err := controller.handleTerminalWaitForExitRequest(context.Background(), requestWithParams(t, methodTerminalWait, map[string]any{
		"sessionId": "session-1", "terminalId": terminalID,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if code, ok := waitResult.(map[string]any)["exitCode"]; !ok || code != uint32(0) {
		t.Fatalf("wait result = %#v", waitResult)
	}
	outputResult, err := controller.handleTerminalOutputRequest(context.Background(), requestWithParams(t, methodTerminalOutput, map[string]any{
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
	if _, err := controller.handleTerminalOutputRequest(context.Background(), requestWithParams(t, methodTerminalOutput, map[string]any{
		"sessionId": "other-session", "terminalId": terminalID,
	})); err == nil {
		t.Fatal("terminal from another session was accepted")
	}
	if _, err := controller.handleTerminalReleaseRequest(context.Background(), requestWithParams(t, methodTerminalRelease, map[string]any{
		"sessionId": "other-session", "terminalId": terminalID,
	})); err == nil {
		t.Fatal("other session released terminal")
	}
	if _, err := controller.handleTerminalOutputRequest(context.Background(), requestWithParams(t, methodTerminalOutput, map[string]any{
		"sessionId": "session-1", "terminalId": terminalID,
	})); err != nil {
		t.Fatalf("valid terminal was removed by rejected release: %v", err)
	}
	if _, err := controller.handleTerminalReleaseRequest(context.Background(), requestWithParams(t, methodTerminalRelease, map[string]any{
		"sessionId": "session-1", "terminalId": terminalID,
	})); err != nil {
		t.Fatal(err)
	}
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
	ids := make([]string, 0, maxClientTerminals)
	for range maxClientTerminals {
		created, err := ctrl.handleTerminalCreateRequest(context.Background(), requestWithParams(t, methodTerminalCreate, map[string]any{
			"sessionId": "session-1", "command": "sh", "args": []string{"-c", "printf ok"}, "cwd": dir, "outputByteLimit": 64,
		}))
		if err != nil {
			t.Fatalf("create terminal within limit failed: %v", err)
		}
		ids = append(ids, created.(map[string]any)["terminalId"].(string))
	}
	if _, err := ctrl.handleTerminalCreateRequest(context.Background(), requestWithParams(t, methodTerminalCreate, map[string]any{
		"sessionId": "session-1", "command": "sh", "args": []string{"-c", "printf blocked"}, "cwd": dir,
	})); err == nil {
		t.Fatal("expected terminal creation beyond maxClientTerminals to fail")
	}
	if _, err := ctrl.handleTerminalReleaseRequest(context.Background(), requestWithParams(t, methodTerminalRelease, map[string]any{
		"sessionId": "session-1", "terminalId": ids[0],
	})); err != nil {
		t.Fatal(err)
	}
	created, err := ctrl.handleTerminalCreateRequest(context.Background(), requestWithParams(t, methodTerminalCreate, map[string]any{
		"sessionId": "session-1", "command": "sh", "args": []string{"-c", "printf ok"}, "cwd": dir,
	}))
	if err != nil {
		t.Fatalf("create after release failed: %v", err)
	}
	ids[0] = created.(map[string]any)["terminalId"].(string)
	for _, id := range ids {
		_, _ = ctrl.handleTerminalReleaseRequest(context.Background(), requestWithParams(t, methodTerminalRelease, map[string]any{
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
