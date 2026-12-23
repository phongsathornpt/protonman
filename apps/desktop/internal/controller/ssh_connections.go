//go:build desktop_wails

package controller

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/runtimepolicy"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshconnection"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/sshservice"
	desktopstate "github.com/phongsathornpt/protonman/apps/desktop/internal/state"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
)

type SSHLogSnapshot struct {
	At   time.Time
	Text string
}

type SSHConnectionSnapshot struct {
	Profile     sshconnection.Profile
	State       string
	LatencyMs   int64
	AuthMethod  string
	HostKey     string
	ConnectedAt time.Time
	Error       string
	Logs        []SSHLogSnapshot
}

const sshActionTimeout = 25 * time.Second

// SetSSHConnections installs the desktop SSH connection service and loads
// persisted profiles. It is safe to call after controller.New.
func (c *controller) SetSSHConnections(service *sshservice.SSHConnections) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.sshConnections = service
	c.mu.Unlock()
	if service == nil {
		return
	}
	service.SetOnChange(func() {
		c.mu.Lock()
		c.revision++
		c.snapshotCache = SnapshotCache{}
		c.mu.Unlock()
		c.notify()
	})
	ctx, cancel := context.WithTimeout(c.context(), 5*time.Second)
	defer cancel()
	if err := service.Load(ctx); err != nil {
		c.mu.Lock()
		c.status = "SSH connections unavailable · " + compactError(err)
		c.revision++
		c.mu.Unlock()
		c.notify()
	}
}

func (c *controller) sshConnectionSnapshotsLocked() []SSHConnectionSnapshot {
	if c.sshConnections == nil {
		return nil
	}
	states := c.sshConnections.Snapshot()
	if len(states) == 0 {
		return nil
	}
	out := make([]SSHConnectionSnapshot, 0, len(states))
	for _, state := range states {
		logs := make([]SSHLogSnapshot, 0, len(state.Logs))
		for _, entry := range state.Logs {
			logs = append(logs, SSHLogSnapshot{At: entry.At, Text: entry.Text})
		}
		out = append(out, SSHConnectionSnapshot{
			Profile:     state.Profile,
			State:       state.Status.State,
			LatencyMs:   state.Status.LatencyMs,
			AuthMethod:  state.Status.AuthMethod,
			HostKey:     state.Status.HostKey,
			ConnectedAt: state.Status.ConnectedAt,
			Error:       state.Status.Error,
			Logs:        logs,
		})
	}
	return out
}

func (c *controller) SaveSSHConnection(profile sshconnection.Profile) (sshconnection.Profile, error) {
	c.mu.RLock()
	service := c.sshConnections
	c.mu.RUnlock()
	if service == nil {
		return sshconnection.Profile{}, errors.New("SSH connections are unavailable")
	}
	prev, prevErr := service.Profile(strings.TrimSpace(profile.ID))
	saved, err := service.SaveProfile(profile)
	if err == nil && prevErr == nil && !sshconnection.TransportEqual(prev, saved) {
		c.closeRemoteAgent(sshAgentID(saved.ID))
	}
	return saved, err
}

func (c *controller) ListSSHConfigHosts() []sshconnection.ConfigHostEntry {
	c.mu.RLock()
	service := c.sshConnections
	c.mu.RUnlock()
	if service == nil {
		return nil
	}
	return service.ListConfigHosts()
}

func (c *controller) DeleteSSHConnection(id string) error {
	id = strings.TrimSpace(id)
	c.mu.RLock()
	service := c.sshConnections
	c.mu.RUnlock()
	if service == nil {
		return errors.New("SSH connections are unavailable")
	}
	if err := service.DeleteProfile(id); err != nil {
		return err
	}
	c.closeRemoteAgent(sshAgentID(id))
	return nil
}

func (c *controller) TestSSHConnection(id, password, passphrase string) error {
	c.mu.RLock()
	service := c.sshConnections
	c.mu.RUnlock()
	if service == nil {
		return errors.New("SSH connections are unavailable")
	}
	ctx, cancel := context.WithTimeout(c.context(), sshActionTimeout)
	defer cancel()
	_, err := service.TestConnection(ctx, id, sshservice.SSHSecrets{Password: password, Passphrase: passphrase})
	return err
}

func (c *controller) ConnectSSH(id, password, passphrase string) error {
	c.mu.RLock()
	service := c.sshConnections
	c.mu.RUnlock()
	if service == nil {
		return errors.New("SSH connections are unavailable")
	}
	ctx, cancel := context.WithTimeout(c.context(), sshActionTimeout)
	defer cancel()
	_, err := service.Connect(ctx, id, sshservice.SSHSecrets{Password: password, Passphrase: passphrase})
	return err
}

func (c *controller) DisconnectSSH(id string) error {
	id = strings.TrimSpace(id)
	c.mu.RLock()
	service := c.sshConnections
	c.mu.RUnlock()
	if service == nil {
		return errors.New("SSH connections are unavailable")
	}
	c.closeRemoteAgent(sshAgentID(id))
	return service.Disconnect(id)
}

func (c *controller) closeRemoteAgent(agentID string) {
	c.mu.RLock()
	client := c.clientForAgentLocked(agentID)
	c.mu.RUnlock()
	if client != nil {
		_ = client.Close()
	}
}

func (c *controller) sessionIDsForAgentLocked(agentID string) []string {
	out := make([]string, 0)
	for _, session := range c.state.Sessions {
		if session.AgentID != agentID {
			continue
		}
		out = append(out, desktopSessionStorageKey(c.state, session.Ref()))
	}
	return out
}

func (c *controller) closeAgentTerminals(storageKeys []string) {
	if c == nil || c.userTerminals == nil {
		return
	}
	for _, key := range storageKeys {
		c.userTerminals.CloseSession(key)
	}
}

type sshTerminalFactory struct {
	ctx          context.Context
	service      *sshservice.SSHConnections
	connectionID string
}

func (f sshTerminalFactory) StartTerminal(options terminalservice.TerminalStartOptions) (terminalservice.TerminalProcess, error) {
	if f.service == nil {
		return nil, errors.New("SSH connection service is unavailable")
	}
	parent := f.ctx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, runtimepolicy.SSHDialTimeout)
	defer cancel()
	return f.service.OpenTerminal(ctx, f.connectionID, options.Cols, options.Rows, options.Cwd)
}

// OpenSSHRemoteSession attaches a remote ACP runtime over the established SSH
// connection and opens the remote workspace as a session without disturbing
// the local Protonman runtime or its sessions.
func (c *controller) OpenSSHRemoteSession(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("connection id is required")
	}
	c.mu.RLock()
	service := c.sshConnections
	c.mu.RUnlock()
	if service == nil {
		return errors.New("SSH connections are unavailable")
	}
	profile, err := service.Profile(id)
	if err != nil {
		return err
	}
	unlock := c.lockAgentSession()
	defer unlock()

	agentID := sshAgentID(id)
	c.mu.RLock()
	existingClient := c.clientForAgentLocked(agentID)
	existingFeatures := c.featuresForAgentLocked(agentID)
	c.mu.RUnlock()

	client := existingClient
	features := existingFeatures
	if client == nil {
		openCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
		stream, openErr := service.OpenACPStream(openCtx, id)
		cancel()
		if openErr != nil {
			return fmt.Errorf("open remote ACP stream: %w", openErr)
		}
		var started atomic.Pointer[acpclient.Client]
		startedClient, startErr := acpclient.StartStream(c.context(), stream, func(event acpclient.Event) {
			if current := started.Load(); current != nil {
				c.handleACPEventFrom(current, event)
			}
		})
		if startErr != nil {
			_ = stream.Close()
			return fmt.Errorf("start remote ACP client: %w", startErr)
		}
		started.Store(startedClient)
		initCtx, initCancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
		remoteFeatures, initErr := initializeRemoteACP(initCtx, startedClient)
		initCancel()
		if initErr != nil {
			_ = startedClient.Close()
			return fmt.Errorf("initialize remote runtime: %w", initErr)
		}
		startedClient.SetRequestHandler(func(requestCtx context.Context, request acpclient.Request) (any, error) {
			switch request.Method {
			case requestPermissionMethod:
				return c.handlePermissionRequestFrom(startedClient, requestCtx, request)
			case requestQuestionMethod, legacyRequestQuestionMethod:
				return c.handleQuestionRequestFrom(startedClient, requestCtx, request)
			case methodElicitationCreate:
				return c.handleElicitationRequestFrom(startedClient, requestCtx, request)
			default:
				return nil, fmt.Errorf("%w: %s", acpclient.ErrMethodNotHandled, request.Method)
			}
		})
		c.mu.Lock()
		if current := c.clientForAgentLocked(agentID); current != nil && current != startedClient {
			client = current
			features = c.featuresForAgentLocked(agentID)
			c.mu.Unlock()
			_ = startedClient.Close()
		} else {
			c.registerAgentClientLocked(agentID, remoteFeatures, startedClient, id)
			c.revision++
			c.mu.Unlock()
			client = startedClient
			features = remoteFeatures
			c.notify()
			c.spawn(func() {
				select {
				case <-c.context().Done():
				case <-startedClient.Done():
					if c.context().Err() == nil {
						c.markDisconnected(startedClient)
					}
				}
			})
		}
	}

	if err := c.openOrSelectRemoteSession(client, agentID, profile, features); err != nil {
		return err
	}
	return nil
}

func (c *controller) openOrSelectRemoteSession(client *acpclient.Client, agentID string, profile sshconnection.Profile, features acpAgentFeatures) error {
	c.mu.Lock()
	for _, session := range c.state.Sessions {
		if session.AgentID != agentID || session.Workspace != profile.RemoteWorkspace {
			continue
		}
		c.state.ActiveSessionID = session.ID
		c.state.ActiveAgentID = agentID
		c.state.ActiveProjectID = session.ProjectID
		c.revision++
		c.snapshotCache = SnapshotCache{}
		c.mu.Unlock()
		c.notify()
		c.loadSessionHistory(session.ID)
		c.RefreshActiveSession(true)
		return nil
	}
	c.mu.Unlock()

	params := map[string]any{
		"cwd":        profile.RemoteWorkspace,
		"mcpServers": []map[string]any{},
	}
	var result struct {
		SessionID     string            `json:"sessionId"`
		Modes         *acpModeState     `json:"modes,omitempty"`
		ConfigOptions []acpConfigOption `json:"configOptions,omitempty"`
		Models        *acpModelsResult  `json:"models,omitempty"`
	}
	createCtx, cancel := context.WithTimeout(c.context(), newSessionTimeout)
	defer cancel()
	err := createACPSession(
		createCtx,
		client,
		ACPAgentProfile{ID: agentID, DisplayName: profile.Name},
		features.AuthMethods,
		params,
		&result,
		nil,
	)
	if err == nil && strings.TrimSpace(result.SessionID) == "" {
		err = errors.New("remote ACP returned an empty session ID")
	}
	if err != nil {
		return fmt.Errorf("create remote session: %w", err)
	}

	c.mu.Lock()
	if c.clientForAgentLocked(agentID) != client {
		c.mu.Unlock()
		return errors.New("remote connection changed while creating the session")
	}
	workspace := profile.RemoteWorkspace
	c.state = addLocalSession(c.state, result.SessionID, workspace, agentID)
	if sess := desktopstateSessionPointer(&c.state, result.SessionID, agentID); sess != nil {
		applySessionSetupLocked(c, sess, result.ConfigOptions, result.Models, result.Modes)
		sess.WorkspaceKey = workspaceKey(workspace, result.SessionID)
		sess.WorkspaceName = workspaceName(workspace, result.SessionID)
		sess.ProjectID = projectIDForAgent(agentID, workspace, result.SessionID)
	}
	c.state.ActiveSessionID = result.SessionID
	c.state.ActiveAgentID = agentID
	c.state.ActiveProjectID = projectIDForAgent(agentID, workspace, result.SessionID)
	storageKey := desktopSessionStorageKey(c.state, desktopstate.SessionRef{AgentID: agentID, SessionID: result.SessionID})
	c.histories[storageKey] = HistoryStateLoaded
	c.clearMessageStreamsLocked(result.SessionID, agentID)
	c.status = "Remote session · " + profile.Name
	c.revision++
	c.snapshotCache = SnapshotCache{}
	c.mu.Unlock()
	c.notify()
	c.RefreshActiveSession(true)
	c.spawn(func() {
		c.refreshProjectsForAgent(agentID)
		if err := c.refreshSessionsForAgent(client, agentID); err != nil && !errors.Is(err, errSessionHistoryClientChanged) && c.context().Err() == nil {
			slog.Debug("remote session list refresh failed", "agent_id", agentID, "err", err)
		}
	})
	return nil
}
