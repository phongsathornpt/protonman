//go:build desktop_wails

package controller

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshconnection"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshservice"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
)

type sshTestRepo struct {
	profiles []sshconnection.Profile
}

func (r *sshTestRepo) Load(context.Context) ([]sshconnection.Profile, error) {
	return sshconnection.CloneProfiles(r.profiles), nil
}

func (r *sshTestRepo) Save(_ context.Context, profiles []sshconnection.Profile) error {
	r.profiles = sshconnection.CloneProfiles(profiles)
	return nil
}

type sshTestTerminal struct {
	closed   chan struct{}
	once     sync.Once
	mu       sync.Mutex
	resizes  [][2]int
	written  []byte
	finished bool
}

func newSSHTestTerminal() *sshTestTerminal {
	return &sshTestTerminal{closed: make(chan struct{})}
}

func (t *sshTestTerminal) Read([]byte) (int, error) {
	<-t.closed
	return 0, io.EOF
}

func (t *sshTestTerminal) Write(p []byte) (int, error) {
	t.mu.Lock()
	t.written = append(t.written, p...)
	t.mu.Unlock()
	return len(p), nil
}

func (t *sshTestTerminal) Resize(cols, rows int) error {
	t.mu.Lock()
	t.resizes = append(t.resizes, [2]int{cols, rows})
	t.mu.Unlock()
	return nil
}

func (t *sshTestTerminal) Kill() error {
	t.close()
	return nil
}

func (t *sshTestTerminal) Close() error {
	t.close()
	return nil
}

func (t *sshTestTerminal) close() {
	t.once.Do(func() { close(t.closed) })
}

func (t *sshTestTerminal) Wait() (int, error) {
	<-t.closed
	t.mu.Lock()
	t.finished = true
	t.mu.Unlock()
	return 0, nil
}

func (t *sshTestTerminal) Command() string { return "ssh ubuntu@staging.example.com:22" }

type sshTestRemoteClient struct {
	mu       sync.Mutex
	stream   io.ReadWriteCloser
	terminal *sshTestTerminal
	opened   int
	disc     int
}

func (c *sshTestRemoteClient) Status() sshconnection.ConnectionStatus {
	return sshconnection.ConnectionStatus{
		State: sshconnection.StateConnected, AuthMethod: "publickey", HostKey: "SHA256:test", Latency: 42 * time.Millisecond,
		ConnectedAt: time.Now().UTC(),
	}
}

func (c *sshTestRemoteClient) OpenACPStream(context.Context) (io.ReadWriteCloser, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.opened++
	return c.stream, nil
}

func (c *sshTestRemoteClient) OpenTerminal(context.Context, int, int, string) (terminalservice.TerminalProcess, error) {
	return c.terminal, nil
}

func (c *sshTestRemoteClient) Disconnect() error {
	c.mu.Lock()
	c.disc++
	c.mu.Unlock()
	return nil
}

type sshTestConnector struct {
	remote *sshTestRemoteClient
}

func (c *sshTestConnector) Test(context.Context, sshconnection.Profile, sshservice.SSHSecrets) (sshconnection.ConnectionStatus, []sshconnection.LogEntry, error) {
	return c.remote.Status(), []sshconnection.LogEntry{{At: time.Now().UTC(), Text: "Connected to test"}}, nil
}

func (c *sshTestConnector) Connect(context.Context, sshconnection.Profile, sshservice.SSHSecrets, func(sshconnection.LogEntry)) (sshservice.SSHRemoteClient, error) {
	return c.remote, nil
}

func startFakeRemoteACPServer(t *testing.T, conn net.Conn) <-chan string {
	t.Helper()
	prompts := make(chan string, 8)
	go func() {
		defer conn.Close()
		reader := bufio.NewReader(conn)
		for {
			line, err := reader.ReadBytes('\n')
			if err != nil {
				return
			}
			var request struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			if json.Unmarshal(line, &request) != nil {
				continue
			}
			result := any(map[string]any{})
			switch request.Method {
			case "initialize":
				result = map[string]any{
					"protocolVersion": 1,
					"agentCapabilities": map[string]any{
						"loadSession":        true,
						"promptCapabilities": map[string]any{"image": true},
						"sessionCapabilities": map[string]any{
							"list":                  map[string]any{},
							"delete":                map[string]any{},
							"close":                 map[string]any{},
							"resume":                map[string]any{},
							"title":                 map[string]any{},
							"options":               map[string]any{},
							"additionalDirectories": map[string]any{},
						},
					},
					"authMethods": []any{},
				}
			case "session/new":
				result = map[string]any{"sessionId": "remote-1"}
			case "session/list":
				result = map[string]any{"sessions": []any{map[string]any{
					"sessionId": "remote-1", "title": "Remote session", "cwd": "/srv/app",
					"updatedAt": "2026-12-20T00:00:00Z",
				}}}
			case "session/prompt":
				var params struct {
					Prompt []struct {
						Text string `json:"text"`
					} `json:"prompt"`
				}
				_ = json.Unmarshal(request.Params, &params)
				text := ""
				if len(params.Prompt) > 0 {
					text = params.Prompt[0].Text
				}
				select {
				case prompts <- text:
				default:
				}
				notification, _ := json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"method":  "session/update",
					"params": map[string]any{
						"sessionId": "remote-1",
						"update": map[string]any{
							"sessionUpdate": "agent_message_chunk",
							"content":       map[string]any{"type": "text", "text": "remote hello"},
						},
					},
				})
				_, _ = conn.Write(append(notification, '\n'))
				result = map[string]any{"stopReason": "end_turn"}
			default:
				if strings.HasPrefix(request.Method, "_protonman/") || request.Method == "session/options" {
					result = map[string]any{"sessionId": "remote-1"}
				}
			}
			response, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      request.ID,
				"result":  result,
			})
			_, _ = conn.Write(append(response, '\n'))
		}
	}()
	return prompts
}

func waitForSSHCondition(t *testing.T, timeout time.Duration, description string, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if check() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", description)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestSSHRemoteSessionMulticlientLifecycle(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := newTestController()
	c.ctx = ctx
	c.cancel = cancel
	c.state = desktopstate.State{
		ActiveProjectID: "workspace:/tmp/local",
		ActiveSessionID: "local-1",
		ActiveAgentID:   ProtonmanAgentID,
		Sessions: []desktopstate.SessionState{{
			ID: "local-1", AgentID: ProtonmanAgentID, ProjectID: "workspace:/tmp/local",
			Title: "Local session", Workspace: "/tmp/local", WorkspaceKey: "workspace:/tmp/local",
			WorkspaceName: "local", Status: desktopstate.TaskIdle,
		}},
	}
	localClient := c.client
	c.mu.Lock()
	c.registerAgentClientLocked(ProtonmanAgentID, acpAgentFeatures{}, localClient, "")
	c.mu.Unlock()

	clientConn, serverConn := net.Pipe()
	prompts := startFakeRemoteACPServer(t, serverConn)
	remote := &sshTestRemoteClient{stream: clientConn, terminal: newSSHTestTerminal()}
	service := sshservice.NewSSHConnections(&sshTestRepo{profiles: []sshconnection.Profile{{
		ID: "staging", Name: "staging-frontend", Host: "staging.example.com", Port: 22, User: "ubuntu",
		AuthMethod: sshconnection.AuthPassword, RemoteWorkspace: "/srv/app", KeepAlive: true,
	}}}, &sshTestConnector{remote: remote})
	c.SetSSHConnections(service)

	terms := terminalservice.NewTerminals(&noopTerminalFactory{}, terminalservice.TerminalPolicy{
		MaxInstances: 4, DefaultCols: 80, DefaultRows: 24, MinCols: 10, MinRows: 4, MaxCols: 400, MaxRows: 160,
		ScrollbackLines: 50, ReadBufferBytes: 1024,
	})
	c.userTerminals = terms
	defer terms.CloseAll()

	if err := c.ConnectSSH("staging", "secret", ""); err != nil {
		t.Fatalf("ConnectSSH: %v", err)
	}
	if err := c.OpenSSHRemoteSession("staging"); err != nil {
		t.Fatalf("OpenSSHRemoteSession: %v", err)
	}

	remoteAgent := "ssh:staging"
	c.mu.RLock()
	activeSessionID := c.state.ActiveSessionID
	activeAgentID := c.state.ActiveAgentID
	remoteClient := c.clientForAgentLocked(remoteAgent)
	localStillThere := c.client == localClient
	var remoteSession desktopstate.SessionState
	for _, session := range c.state.Sessions {
		if session.ID == "remote-1" && session.AgentID == remoteAgent {
			remoteSession = session
		}
	}
	localCount := 0
	for _, session := range c.state.Sessions {
		if session.ID == "local-1" && session.AgentID == ProtonmanAgentID {
			localCount++
		}
	}
	c.mu.RUnlock()

	if remoteClient == nil || !localStillThere || activeSessionID != "remote-1" || activeAgentID != remoteAgent {
		t.Fatalf("multi-client state active=(%q,%q) remoteClientNil=%v localPreserved=%v", activeSessionID, activeAgentID, remoteClient == nil, localStillThere)
	}
	if localCount != 1 {
		t.Fatalf("local sessions = %d, want 1", localCount)
	}
	if remoteSession.Workspace != "/srv/app" || remoteSession.AgentID != remoteAgent {
		t.Fatalf("remote session = %#v", remoteSession)
	}

	// Prompt the remote session and verify a streamed remote update lands in
	// the remote session timeline while the local client remains intact.
	if errText := c.SendExpandedPrompt(ExpandedPrompt{DisplayText: "hello remote", TurnPrompt: "hello remote"}); errText != "" {
		t.Fatalf("SendExpandedPrompt: %s", errText)
	}
	select {
	case text := <-prompts:
		if text != "hello remote" {
			t.Fatalf("remote prompt = %q", text)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("remote client did not receive prompt")
	}
	waitForSSHCondition(t, 2*time.Second, "remote timeline reply", func() bool {
		c.mu.RLock()
		defer c.mu.RUnlock()
		for _, item := range c.state.Sessions {
			if item.ID != "remote-1" || item.AgentID != remoteAgent {
				continue
			}
			for _, entry := range item.Timeline {
				if strings.Contains(entry.Text, "remote hello") {
					return true
				}
			}
		}
		return false
	})

	// StartTerminal must route through the SSH PTY rather than the local PTY.
	c.StartTerminal()
	if errText := c.snapshotTerminalError(); errText != "" {
		t.Fatalf("StartTerminal error: %s", errText)
	}
	waitForSSHCondition(t, 2*time.Second, "remote terminal snapshot", func() bool {
		c.mu.RLock()
		key := desktopSessionStorageKey(c.state, desktopstate.SessionRef{AgentID: remoteAgent, SessionID: "remote-1"})
		c.mu.RUnlock()
		return len(terms.Snapshot(key)) == 1
	})
	remote.mu.Lock()
	opened := remote.opened
	remote.mu.Unlock()
	if opened != 1 {
		t.Fatalf("remote ACP stream opens = %d, want 1", opened)
	}

	if err := c.DisconnectSSH("staging"); err != nil {
		t.Fatalf("DisconnectSSH: %v", err)
	}
	waitForSSHCondition(t, 2*time.Second, "remote disconnect cleanup", func() bool {
		c.mu.RLock()
		defer c.mu.RUnlock()
		if c.clientForAgentLocked(remoteAgent) != nil {
			return false
		}
		for _, session := range c.state.Sessions {
			if session.ID == "remote-1" && session.AgentID == remoteAgent {
				return true
			}
		}
		return false
	})
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.client != localClient || c.connection != ConnectionConnected {
		t.Fatalf("local client disturbed by remote disconnect: same=%v connection=%q", c.client == localClient, c.connection)
	}
	if len(c.state.Sessions) == 0 || c.state.Sessions[0].ID != "local-1" || c.state.Sessions[0].Status != desktopstate.TaskIdle {
		t.Fatalf("local session changed: %#v", c.state.Sessions)
	}
}

func (c *controller) snapshotTerminalError() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.terminalError
}

type noopTerminalFactory struct{}

func (f *noopTerminalFactory) StartTerminal(terminalservice.TerminalStartOptions) (terminalservice.TerminalProcess, error) {
	return nil, terminalservice.ErrTerminalsUnavailable
}

func TestControllerCloseClosesSSHAndWakesWaiters(t *testing.T) {
	remote := &sshTestRemoteClient{}
	repo := &sshTestRepo{profiles: []sshconnection.Profile{
		{ID: "staging", Name: "Staging", Host: "staging.example.com", Port: 22, User: "ubuntu", AuthMethod: sshconnection.AuthAgent, RemoteWorkspace: "/srv/app"},
	}}
	sshSvc := sshservice.NewSSHConnections(repo, &sshTestConnector{remote: remote})
	if err := sshSvc.Load(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := sshSvc.Connect(context.Background(), "staging", sshservice.SSHSecrets{}); err != nil {
		t.Fatal(err)
	}

	ctrl := newTestController()
	ctrl.SetSSHConnections(sshSvc)
	permWait := make(chan string, 1)
	qWait := make(chan desktopstate.QuestionResponse, 1)
	ctrl.mu.Lock()
	ctrl.permissionWait["p1"] = permWait
	ctrl.questionWait = map[string]chan desktopstate.QuestionResponse{"q1": qWait}
	ctrl.mu.Unlock()

	ctrl.Close()

	remote.mu.Lock()
	disc := remote.disc
	remote.mu.Unlock()
	if disc != 1 {
		t.Fatalf("SSH remote Disconnect calls = %d, want 1", disc)
	}
	select {
	case got := <-permWait:
		if got != "" {
			t.Fatalf("permission waiter got %q, want empty cancel", got)
		}
	default:
		t.Fatal("controller.Close did not wake permission waiter")
	}
	select {
	case got := <-qWait:
		if got.Status != "declined" {
			t.Fatalf("question waiter status = %q, want declined", got.Status)
		}
	default:
		t.Fatal("controller.Close did not wake question waiter")
	}
}
