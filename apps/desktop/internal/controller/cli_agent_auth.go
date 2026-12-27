//go:build desktop_wails

package controller

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync/atomic"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/codexbridge"
	"strings"
)

func (c *controller) superviseCLIAgent(agentCtx context.Context, agentID string, gen uint64, profile ACPAgentProfile) {
	var startedClient atomic.Pointer[agentTransport]
	spec := CommandSpecForACPAgent(profile)
	onEvent := func(event acpclient.Event) {
		if current := startedClient.Load(); current != nil {
			c.handleACPEventFrom(*current, event)
		}
	}
	var (
		client agentTransport
		err    error
	)
	if usesNativeCodexAppServer(profile) {
		client, err = codexbridge.Start(agentCtx, spec, onEvent)
	} else {
		client, err = acpclient.StartCommand(agentCtx, spec, onEvent)
	}
	if err != nil {
		c.setCLIAgentFailure(agentID, gen, err)
		return
	}
	startedClient.Store(&client)

	features, version, protocolVersion, err := initializeACPWithInfo(agentCtx, client, initializeExternalACPParams())
	if err != nil {
		_ = client.Close()
		if agentCtx.Err() != nil {
			return
		}
		c.setCLIAgentFailure(agentID, gen, err)
		return
	}

	c.attachAgentRequestHandlers(client)

	c.mu.Lock()
	rt := c.cliAgents[agentID]
	if rt == nil || rt.gen != gen || agentCtx.Err() != nil {
		c.mu.Unlock()
		_ = client.Close()
		return
	}
	c.registerAgentClientLocked(agentID, features, client, "")
	rt.state = "connected"
	rt.status = "Connected"
	rt.errText = ""
	rt.version = version
	rt.protocolVersion = protocolVersion
	if features.SupportsAuthStatus {
		rt.authState = "unknown"
	}
	c.revision++
	c.snapshotCache = SnapshotCache{}
	refreshAuth := features.SupportsAuthStatus
	supportsList := features.SupportsSessionList
	c.mu.Unlock()
	c.notify()

	if refreshAuth {
		c.spawn(func() { c.queryAgentAuthStatus(agentID, client) })
	}
	if supportsList {
		c.spawn(func() {
			if err := c.refreshSessionsForAgent(client, agentID); err != nil && !isACPMethodNotFound(err) && agentCtx.Err() == nil {
				log.Printf("desktop controller: session list failed for %s: %v", agentID, err)
			}
		})
	}
	c.spawn(func() { c.RefreshAgentModels(agentID) })

	select {
	case <-agentCtx.Done():
		_ = client.Close()
		return
	case <-client.Done():
	}

	c.markDisconnected(client)
}

func (c *controller) setCLIAgentFailure(agentID string, gen uint64, err error) {
	msg := compactError(err)
	if strings.Contains(strings.ToLower(msg), "signal: killed") {
		msg += " (on macOS, try ad-hoc signing the CLI binary with codesign -s - -f)"
	}
	c.mu.Lock()
	if rt := c.cliAgents[agentID]; rt != nil && rt.gen == gen {
		rt.cancel = nil
		rt.state = "failed"
		rt.status = "Connection failed"
		rt.errText = msg
		c.revision++
		c.snapshotCache = SnapshotCache{}
	}
	c.mu.Unlock()
	c.notify()
}

func (c *controller) attachAgentRequestHandlers(client agentTransport) {
	client.SetRequestHandler(func(requestCtx context.Context, request acpclient.Request) (any, error) {
		switch request.Method {
		case requestPermissionMethod:
			return c.handlePermissionRequestFrom(client, requestCtx, request)
		case requestQuestionMethod, legacyRequestQuestionMethod:
			return c.handleQuestionRequestFrom(client, requestCtx, request)
		case methodElicitationCreate:
			return c.handleElicitationRequestFrom(client, requestCtx, request)
		case methodFSReadTextFile:
			return c.handleReadTextFileRequest(client, requestCtx, request)
		case methodFSWriteTextFile:
			return c.handleWriteTextFileRequest(client, requestCtx, request)
		case methodTerminalCreate:
			return c.handleTerminalCreateRequest(client, requestCtx, request)
		case methodTerminalOutput:
			return c.handleTerminalOutputRequest(client, requestCtx, request)
		case methodTerminalWait:
			return c.handleTerminalWaitForExitRequest(client, requestCtx, request)
		case methodTerminalKill:
			return c.handleTerminalKillRequest(client, requestCtx, request)
		case methodTerminalRelease:
			return c.handleTerminalReleaseRequest(client, requestCtx, request)
		case methodSubagentDelegate:
			return c.handleSubagentDelegateRequest(client, requestCtx, request)
		default:
			return nil, fmt.Errorf("%w: %s", acpclient.ErrMethodNotHandled, request.Method)
		}
	})
}

// markAgentAuthRequiredLocked transitions a third-party CLI agent into the
// auth_required state with pendingAuth=true when an RPC returns -32000 and
// advertised authMethods exist. Caller must hold c.mu.
func (c *controller) markAgentAuthRequiredLocked(agentID string, err error) bool {
	if !isCLIAgent(agentID) || err == nil {
		return false
	}
	var rpcErr *acpclient.RPCError
	if !errors.As(err, &rpcErr) || rpcErr.Code != acpErrorAuthRequired {
		return false
	}
	features := c.featuresForAgentLocked(agentID)
	if len(features.AuthMethods) == 0 {
		return false
	}
	rt := c.cliAgents[agentID]
	if rt == nil {
		return false
	}
	rt.pendingAuth = true
	rt.state = "auth_required"
	rt.status = "Sign in needed"
	rt.authError = ""
	return true
}

func (c *controller) DismissAgentAuthPrompt(agentID string) {
	id := normalizeAgentID(agentID)
	c.mu.Lock()
	if rt := c.cliAgents[id]; rt != nil {
		rt.pendingAuth = false
		if rt.state == "auth_required" && c.clientForAgentLocked(id) != nil {
			rt.state = "connected"
			rt.status = "Connected"
		}
		c.revision++
		c.snapshotCache = SnapshotCache{}
	}
	c.mu.Unlock()
	c.notify()
}

func (c *controller) queryAgentAuthStatus(agentID string, client agentTransport) error {
	if client == nil {
		return nil
	}
	c.mu.Lock()
	supported := c.featuresForAgentLocked(agentID).SupportsAuthStatus
	rt := c.cliAgents[agentID]
	if !supported || rt == nil || c.clientForAgentLocked(agentID) != client {
		c.mu.Unlock()
		return nil
	}
	rt.authSeq++
	seq := rt.authSeq
	c.mu.Unlock()

	callCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
	defer cancel()
	var status acpAuthStatus
	if err := client.Call(callCtx, "auth/status", map[string]any{}, &status); err != nil {
		return err
	}
	status.State = normalizeAuthState(status.State)
	c.mu.Lock()
	if cur := c.cliAgents[agentID]; cur == nil || c.clientForAgentLocked(agentID) != client || cur.authSeq != seq {
		c.mu.Unlock()
		return nil
	}
	c.applyCLIAgentAuthStatusLocked(agentID, status)
	c.mu.Unlock()
	c.notify()
	return nil
}

func (c *controller) RefreshAgentAuthStatus(agentID string) {
	id := normalizeAgentID(agentID)
	if id == "" || id == ProtonmanAgentID {
		c.RefreshAuthStatus()
		return
	}
	c.mu.Lock()
	client := c.clientForAgentLocked(id)
	rt := c.cliAgents[id]
	if client == nil || rt == nil || !c.featuresForAgentLocked(id).SupportsAuthStatus || rt.authBusy {
		c.mu.Unlock()
		return
	}
	rt.authBusy = true
	rt.authProgress = "Refreshing authentication status…"
	rt.authError = ""
	c.revision++
	c.mu.Unlock()
	c.notify()

	c.spawn(func() {
		err := c.queryAgentAuthStatus(id, client)
		c.mu.Lock()
		if cur := c.cliAgents[id]; cur != nil && c.clientForAgentLocked(id) == client {
			cur.authBusy = false
			cur.authProgress = ""
			if err != nil && c.context().Err() == nil {
				cur.authError = "Could not refresh authentication status · " + compactError(err)
			}
			c.revision++
			c.snapshotCache = SnapshotCache{}
		}
		c.mu.Unlock()
		c.notify()
	})
}

func (c *controller) AuthenticateAgent(agentID, methodID string, remember bool) {
	id := normalizeAgentID(agentID)
	methodID = strings.TrimSpace(methodID)
	if id == "" || id == ProtonmanAgentID {
		c.Authenticate(methodID)
		return
	}
	if methodID == "" {
		return
	}
	c.mu.Lock()
	client := c.clientForAgentLocked(id)
	rt := c.cliAgents[id]
	if client == nil || rt == nil || rt.authBusy {
		c.mu.Unlock()
		return
	}
	features := c.featuresForAgentLocked(id)
	var method ACPAuthMethod
	found := false
	for _, candidate := range features.AuthMethods {
		if strings.TrimSpace(candidate.ID) == methodID {
			method = candidate
			found = true
			break
		}
	}
	if !found {
		rt.authError = "Unknown authentication method"
		c.revision++
		c.mu.Unlock()
		c.notify()
		return
	}
	if remember {
		rt.profile.PreferredAuthMethod = method.ID
		c.persistAgentsLocked()
	}
	name := authMethodDisplayName(method)
	rt.authBusy = true
	rt.authProgress = "Signing in with " + name + "…"
	rt.authError = ""
	profile := CloneACPAgentProfile(rt.profile)
	if rt.resolvedPath != "" {
		profile.Command = rt.resolvedPath
	}
	c.revision++
	c.snapshotCache = SnapshotCache{}
	c.mu.Unlock()
	c.notify()

	c.spawn(func() {
		var err error
		if method.isTerminal() {
			err = c.runTerminalAuthForProfile(client, id, profile, method)
		} else {
			authCtx, cancel := context.WithTimeout(c.context(), agentAuthenticationTimeout)
			err = client.Call(authCtx, "authenticate", map[string]any{"methodId": method.ID}, &struct{}{})
			cancel()
		}
		c.mu.Lock()
		cur := c.cliAgents[id]
		if cur == nil || c.clientForAgentLocked(id) != client {
			c.mu.Unlock()
			return
		}
		cur.authBusy = false
		cur.authProgress = ""
		if err != nil {
			cur.authError = "Sign in failed · " + compactError(err)
			cur.state = "auth_required"
			cur.status = "Sign in needed"
		} else {
			cur.authSeq++
			cur.authState = "authenticated"
			cur.authError = ""
			cur.pendingAuth = false
			cur.state = "connected"
			cur.status = "Connected"
		}
		c.revision++
		c.snapshotCache = SnapshotCache{}
		c.mu.Unlock()
		c.notify()
		if err == nil && features.SupportsAuthStatus {
			c.refreshAuthStatusAfterReauth(id, client)
		}
	})
}

func (c *controller) runTerminalAuthForProfile(client agentTransport, agentID string, profile ACPAgentProfile, method ACPAuthMethod) error {
	if !supportsTerminalAuthentication() {
		return errors.New("terminal authentication is not available on this platform")
	}
	c.mu.RLock()
	launcher := c.terminalAuthLauncher
	c.mu.RUnlock()
	if launcher == nil {
		launcher = launchTerminalAuthentication
	}
	authCtx, cancel := context.WithTimeout(c.context(), terminalAuthenticationLimit)
	defer cancel()
	exitCode, err := launcher(authCtx, profile, method)
	if err != nil {
		return err
	}
	if exitCode != 0 {
		return fmt.Errorf("terminal authentication exited with status %d", exitCode)
	}
	c.mu.RLock()
	stillCurrent := c.clientForAgentLocked(agentID) == client
	c.mu.RUnlock()
	if !stillCurrent {
		return errors.New("ACP connection changed during terminal authentication")
	}
	return nil
}

func (c *controller) LogoutAgent(agentID string) {
	id := normalizeAgentID(agentID)
	if id == "" || id == ProtonmanAgentID {
		c.Logout()
		return
	}
	c.mu.Lock()
	client := c.clientForAgentLocked(id)
	rt := c.cliAgents[id]
	features := c.featuresForAgentLocked(id)
	if client == nil || rt == nil || !features.SupportsLogout || rt.authBusy {
		c.mu.Unlock()
		return
	}
	rt.authBusy = true
	rt.authProgress = "Signing out…"
	rt.authError = ""
	c.revision++
	c.mu.Unlock()
	c.notify()

	c.spawn(func() {
		callCtx, cancel := context.WithTimeout(c.context(), reconnectRequestTimeout)
		err := client.Call(callCtx, "logout", map[string]any{}, &struct{}{})
		cancel()
		c.mu.Lock()
		cur := c.cliAgents[id]
		if cur == nil || c.clientForAgentLocked(id) != client {
			c.mu.Unlock()
			return
		}
		cur.authBusy = false
		cur.authProgress = ""
		if err != nil {
			cur.authError = "Sign out failed · " + compactError(err)
		} else {
			cur.authSeq++
			cur.authState = "unauthenticated"
			cur.authAccounts = nil
			cur.authError = ""
			if len(features.AuthMethods) > 0 {
				cur.state = "auth_required"
				cur.status = "Sign in needed"
			}
		}
		c.revision++
		c.snapshotCache = SnapshotCache{}
		c.mu.Unlock()
		c.notify()
	})
}

func (c *controller) NewSessionForAgent(agentID string) {
	id := normalizeAgentID(agentID)
	if id != "" {
		c.SetSelectedAgent(id)
	}
	c.NewSession()
}
