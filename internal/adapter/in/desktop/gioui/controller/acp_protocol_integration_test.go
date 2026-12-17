//go:build desktop || desktop_gio

package controller

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/internal/adapter/out/acpclient"
	desktopstate "github.com/phongsathornpt/protonman/internal/feature/desktop"
)

// TestDesktopACPHelperProcess is a scripted ACP agent used by the controller
// integration tests. Normal test runs return immediately.
func TestDesktopACPHelperProcess(t *testing.T) {
	recordPath := os.Getenv("DESKTOP_ACP_HELPER_RECORD")
	if recordPath == "" {
		return
	}
	record, err := os.OpenFile(recordPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		os.Exit(2)
	}
	defer record.Close()
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 4<<20)
	for scanner.Scan() {
		line := scanner.Bytes()
		_, _ = record.Write(append(append([]byte(nil), line...), '\n'))
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(line, &request) != nil {
			continue
		}
		if len(request.ID) == 0 || string(request.ID) == "null" {
			continue
		}
		result := json.RawMessage(`{}`)
		switch request.Method {
		case "session/set_title":
			result = json.RawMessage(`{"title":"Normalized Title"}`)
		case "auth/status":
			result = json.RawMessage(`{"state":"unauthenticated","accounts":[{"label":"Work","active":true}]}`)
		case "session/options":
			result = json.RawMessage(`{"configOptions":[{"id":"model","name":"Model","type":"select","currentValue":"gpt-options","options":[{"value":"gpt-options","name":"GPT Options"}]},{"id":"autoApprove","name":"Auto approve","type":"boolean","currentValue":false}]}`)
		case "session/set_config_option":
			result = json.RawMessage(`{"configOptions":[{"id":"autoApprove","name":"Auto approve","type":"boolean","currentValue":true},{"id":"permissionMode","name":"Permission mode","type":"select","currentValue":"always-approve","options":[{"value":"always-approve","name":"Always approve"}]}]}`)
		}
		response, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      request.ID,
			"result":  result,
		})
		fmt.Fprintln(os.Stdout, string(response))
	}
}

func startDesktopProtocolHelper(t *testing.T) (*acpclient.Client, string) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	recordPath := filepath.Join(t.TempDir(), "requests.ndjson")
	client, err := acpclient.StartCommand(context.Background(), acpclient.CommandSpec{
		Path: executable,
		Args: []string{"-test.run=TestDesktopACPHelperProcess"},
		Env:  []string{"DESKTOP_ACP_HELPER_RECORD=" + recordPath},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client, recordPath
}

func waitForRecordedMethod(t *testing.T, recordPath, method string) string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		data, _ := os.ReadFile(recordPath)
		text := string(data)
		if strings.Contains(text, `"method":"`+method+`"`) {
			return text
		}
		if time.Now().After(deadline) {
			t.Fatalf("method %q was not recorded; requests:\n%s", method, text)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestDesktopACPSessionTitleDeleteCloseAuthAndRuntimeMethods(t *testing.T) {
	client, recordPath := startDesktopProtocolHelper(t)
	controller := newTestController()
	controller.client = client
	controller.connection = ConnectionConnected
	controller.features = acpAgentFeatures{
		SupportsSessionTitle:   true,
		SupportsSessionClose:   true,
		SupportsSessionDelete:  true,
		SupportsSessionOptions: true,
		SupportsAuthStatus:     true,
		SupportsLogout:         true,
	}
	controller.state.Sessions = []desktopstate.SessionState{{
		ID: "session-1", AgentID: ProtonmanAgentID, Status: desktopstate.TaskIdle,
		Workspace: t.TempDir(), Runtime: desktopstate.RuntimeSettingsState{Provider: "protonman"},
		ConfigOptions: []desktopstate.ConfigOptionState{{ID: "autoApprove", Type: "boolean"}},
	}}
	controller.state.ActiveSessionID = "session-1"
	controller.state.ActiveAgentID = ProtonmanAgentID

	// session/set_title
	controller.RenameSession("session-1", "Requested title")
	record := waitForRecordedMethod(t, recordPath, "session/set_title")
	if !strings.Contains(record, `"title":"Requested title"`) {
		t.Fatalf("set_title params missing: %s", record)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		controller.mu.RLock()
		title := controller.state.Sessions[0].Title
		controller.mu.RUnlock()
		if title == "Normalized Title" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("session title = %q, want server-normalized title", title)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// session/options runtime refresh
	controller.refreshSessionRuntime("session-1", true, ProtonmanAgentID)
	record = waitForRecordedMethod(t, recordPath, "session/options")
	if !strings.Contains(record, `"sessionId":"session-1"`) || !strings.Contains(record, `"cwd":`) {
		t.Fatalf("session/options params missing: %s", record)
	}
	deadline = time.Now().Add(2 * time.Second)
	for {
		controller.mu.RLock()
		runtime := controller.state.Sessions[0].Runtime
		options := append([]desktopstate.ConfigOptionState(nil), controller.state.Sessions[0].ConfigOptions...)
		controller.mu.RUnlock()
		if runtime.Model == "gpt-options" && len(options) == 2 && options[1].Type == "boolean" && !options[1].BoolValue {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("runtime/config options after session/options = %+v / %#v", runtime, options)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// boolean session/set_config_option
	controller.SetSessionConfigBoolean("autoApprove", true)
	record = waitForRecordedMethod(t, recordPath, "session/set_config_option")
	if !strings.Contains(record, `"type":"boolean"`) || !strings.Contains(record, `"value":true`) || !strings.Contains(record, `"configId":"autoApprove"`) {
		t.Fatalf("boolean set_config_option params = %s", record)
	}
	deadline = time.Now().Add(2 * time.Second)
	for {
		controller.mu.RLock()
		mode := controller.state.Sessions[0].Runtime.PermissionMode
		controller.mu.RUnlock()
		if mode == "always-approve" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("runtime mode after boolean config = %q", mode)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// auth/status and logout
	controller.RefreshAuthStatus()
	waitForRecordedMethod(t, recordPath, "auth/status")
	deadline = time.Now().Add(2 * time.Second)
	for {
		if controller.Snapshot().AuthState == "unauthenticated" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("auth/status result was not projected")
		}
		time.Sleep(10 * time.Millisecond)
	}
	controller.Logout()
	waitForRecordedMethod(t, recordPath, "logout")

	// session/cancel is a notification, not a request with an ID.
	controller.mu.Lock()
	controller.state.Sessions[0].Status = desktopstate.TaskRunning
	controller.mu.Unlock()
	controller.CancelPrompt()
	record = waitForRecordedMethod(t, recordPath, "session/cancel")
	var foundCancelNotification bool
	for _, line := range strings.Split(record, "\n") {
		if !strings.Contains(line, `"method":"session/cancel"`) {
			continue
		}
		var envelope map[string]json.RawMessage
		if json.Unmarshal([]byte(line), &envelope) == nil {
			if _, hasID := envelope["id"]; !hasID {
				foundCancelNotification = true
			}
		}
	}
	if !foundCancelNotification {
		t.Fatalf("session/cancel was not sent as a notification: %s", record)
	}

	// session/close before session/delete when deleting a session.
	controller.mu.Lock()
	controller.state.Sessions[0].Status = desktopstate.TaskIdle
	controller.mu.Unlock()
	controller.DeleteSession("session-1")
	record = waitForRecordedMethod(t, recordPath, "session/delete")
	closeIndex := strings.Index(record, `"method":"session/close"`)
	deleteIndex := strings.Index(record, `"method":"session/delete"`)
	if closeIndex < 0 || deleteIndex < 0 || closeIndex > deleteIndex {
		t.Fatalf("expected session/close before session/delete:\n%s", record)
	}
	_ = controller
}

func TestDesktopACPSessionOptionsPreflightForNewSession(t *testing.T) {
	client, recordPath := startDesktopProtocolHelper(t)
	controller := newTestController()
	controller.client = client
	controller.connection = ConnectionConnected
	controller.features = acpAgentFeatures{SupportsSessionOptions: true, SupportsAdditionalDirectories: true, SupportsSessionList: false}
	controller.agentDefaultModels = map[string]string{ProtonmanAgentID: "gpt-options"}
	workspace := t.TempDir()
	t.Setenv("PROTONMAN_GIO_WORKSPACE", workspace)
	controller.state.ActiveProjectID = "project-1"
	controller.state.Projects = []desktopstate.ProjectState{{ID: "project-1", Name: "Test", Folders: []desktopstate.ProjectFolder{{Path: workspace, Primary: true}}}}
	controller.NewSession()
	record := waitForRecordedMethod(t, recordPath, "session/new")
	if !strings.Contains(record, `"method":"session/options"`) {
		t.Fatalf("session/options preflight was not called: %s", record)
	}
	if !strings.Contains(record, `"configOptions":[{"configId":"model","type":"select","value":"gpt-options"}]`) {
		t.Fatalf("session/new missing initial model configOptions: %s", record)
	}
}
