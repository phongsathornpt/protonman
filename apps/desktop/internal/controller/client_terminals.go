//go:build desktop_wails

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
)

const (
	methodTerminalCreate  = "terminal/create"
	methodTerminalOutput  = "terminal/output"
	methodTerminalWait    = "terminal/wait_for_exit"
	methodTerminalKill    = "terminal/kill"
	methodTerminalRelease = "terminal/release"
	maxClientTerminals    = 16
	defaultTerminalOutput = 1 << 20
	maxTerminalOutput     = 8 << 20
)

type desktopTerminal struct {
	agentID    string
	sessionID  string
	cmd        *exec.Cmd
	done       chan struct{}
	mu         sync.Mutex
	reaped     bool
	output     []byte
	truncated  bool
	limit      int
	exitCode   *uint32
	signalName string
}

func (t *desktopTerminal) kill() {
	if t == nil {
		return
	}
	t.mu.Lock()
	reaped := t.reaped
	cmd := t.cmd
	t.mu.Unlock()
	if reaped {
		return
	}
	select {
	case <-t.done:
		return
	default:
	}
	killProcessGroup(cmd)
}

var allowedHostEnvVars = []string{
	"PATH", "HOME", "USER", "LOGNAME", "SHELL",
	"TMPDIR", "TEMP", "TMP",
	"LANG", "LC_ALL", "LC_CTYPE",
	"TERM", "COLORTERM", "NO_COLOR",
	"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "XDG_RUNTIME_DIR",
}

func isValidEnvName(name string) bool {
	if name == "" {
		return false
	}
	for i := range len(name) {
		ch := name[i]
		if i == 0 {
			if !((ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') || ch == '_') {
				return false
			}
			continue
		}
		if !((ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '_') {
			return false
		}
	}
	return true
}

var immutableHostEnvVars = map[string]struct{}{
	"PATH":  {},
	"HOME":  {},
	"SHELL": {},
}

func isBlockedOverrideEnv(name string) bool {
	upper := strings.ToUpper(name)
	if _, immutable := immutableHostEnvVars[upper]; immutable {
		return true
	}
	if strings.HasPrefix(upper, "LD_") || strings.HasPrefix(upper, "DYLD_") ||
		strings.HasPrefix(upper, "GIT_CONFIG_KEY_") || strings.HasPrefix(upper, "GIT_CONFIG_VALUE_") {
		return true
	}
	switch upper {
	case "BASH_ENV", "ENV", "IFS", "SHELLOPTS", "PS4", "CDPATH",
		"NODE_OPTIONS", "PYTHONSTARTUP", "PYTHONPATH", "RUBYOPT",
		"PERL5OPT", "PERL5LIB", "GOFLAGS",
		"GIT_SSH_COMMAND", "GIT_EXEC_PATH",
		"GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_CONFIG_NOSYSTEM",
		"GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS":
		return true
	default:
		return false
	}
}

func buildTerminalEnv(overrides []struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}) []string {
	values := make(map[string]string, len(allowedHostEnvVars)+len(overrides))
	order := make([]string, 0, len(allowedHostEnvVars)+len(overrides))
	set := func(name, value string) {
		if _, exists := values[name]; !exists {
			order = append(order, name)
		}
		values[name] = value
	}
	for _, name := range allowedHostEnvVars {
		if val, ok := os.LookupEnv(name); ok {
			set(name, val)
		}
	}
	for _, env := range overrides {
		name := strings.TrimSpace(env.Name)
		if !isValidEnvName(name) || isBlockedOverrideEnv(name) {
			continue
		}
		set(name, env.Value)
	}
	out := make([]string, 0, len(order))
	for _, name := range order {
		out = append(out, name+"="+values[name])
	}
	return out
}

type desktopTerminalWriter struct{ terminal *desktopTerminal }

func (w desktopTerminalWriter) Write(p []byte) (int, error) {
	w.terminal.mu.Lock()
	defer w.terminal.mu.Unlock()
	if w.terminal.limit <= 0 {
		if len(p) > 0 {
			w.terminal.truncated = true
		}
		return len(p), nil
	}
	if len(p) >= w.terminal.limit {
		w.terminal.truncated = true
		start := len(p) - w.terminal.limit
		for start < len(p) && !utf8.RuneStart(p[start]) {
			start++
		}
		tail := p[start:]
		if cap(w.terminal.output) > w.terminal.limit {
			w.terminal.output = append(make([]byte, 0, len(tail)), tail...)
		} else {
			w.terminal.output = append(w.terminal.output[:0], tail...)
		}
		return len(p), nil
	}
	combined := append(w.terminal.output, p...)
	if len(combined) > w.terminal.limit {
		w.terminal.truncated = true
		start := len(combined) - w.terminal.limit
		for start < len(combined) && !utf8.RuneStart(combined[start]) {
			start++
		}
		combined = combined[start:]
	}
	if cap(w.terminal.output) > w.terminal.limit {
		w.terminal.output = append(make([]byte, 0, len(combined)), combined...)
	} else {
		w.terminal.output = append(w.terminal.output[:0], combined...)
	}
	return len(p), nil
}

func (c *controller) initTerminalsLocked() {
	if c.terminals == nil {
		c.terminals = make(map[string]*desktopTerminal)
	}
}

func (c *controller) closeClientTerminals() {
	c.servicesMu.Lock()
	terminals := c.terminals
	c.terminals = nil
	c.servicesMu.Unlock()
	for _, terminal := range terminals {
		terminal.kill()
	}
}

func (c *controller) closeSessionTerminals(sessionID string) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	c.servicesMu.Lock()
	var closing []*desktopTerminal
	for id, terminal := range c.terminals {
		if terminal != nil && terminal.sessionID == sessionID {
			closing = append(closing, terminal)
			delete(c.terminals, id)
		}
	}
	c.servicesMu.Unlock()
	for _, terminal := range closing {
		terminal.kill()
	}
}

type terminalCreateParams struct {
	SessionID string   `json:"sessionId"`
	Command   string   `json:"command"`
	Args      []string `json:"args"`
	Env       []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"env"`
	Cwd             string  `json:"cwd"`
	OutputByteLimit *uint64 `json:"outputByteLimit"`
}

func (c *controller) handleTerminalCreateRequest(source *acpclient.Client, ctx context.Context, request acpclient.Request) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var params terminalCreateParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return nil, fmt.Errorf("decode terminal/create: %w", err)
	}
	if strings.TrimSpace(params.SessionID) == "" || strings.TrimSpace(params.Command) == "" {
		return nil, errors.New("terminal/create requires sessionId and command")
	}
	auth, err := c.authorizeClientSession(source, params.SessionID)
	if err != nil {
		return nil, fmt.Errorf("terminal/create: %w", err)
	}
	cwd := params.Cwd
	if strings.TrimSpace(cwd) == "" {
		cwd = auth.workspace
	}
	if !filepath.IsAbs(cwd) {
		return nil, errors.New("terminal/create cwd must be absolute")
	}
	resolvedCwd, readOnly, err := resolveAuthorizedDir(auth.roots, cwd, auth.protectedPaths)
	if err != nil {
		return nil, fmt.Errorf("terminal/create cwd: %w", err)
	}
	if readOnly {
		return nil, fmt.Errorf("terminal/create cwd: folder is read-only for %q", cwd)
	}
	limit := defaultTerminalOutput
	if params.OutputByteLimit != nil {
		if *params.OutputByteLimit > maxTerminalOutput {
			limit = maxTerminalOutput
		} else {
			limit = int(*params.OutputByteLimit)
		}
	}
	c.servicesMu.Lock()
	c.initTerminalsLocked()
	if len(c.terminals) >= maxClientTerminals {
		c.servicesMu.Unlock()
		return nil, fmt.Errorf("too many active or unreleased terminals (limit %d); release unused terminals first", maxClientTerminals)
	}
	c.servicesMu.Unlock()
	cmd := exec.Command(params.Command, params.Args...)
	cmd.Dir = resolvedCwd
	cmd.Env = buildTerminalEnv(params.Env)
	configureProcessGroup(cmd)
	terminal := &desktopTerminal{agentID: auth.agentID, sessionID: strings.TrimSpace(params.SessionID), cmd: cmd, done: make(chan struct{}), limit: limit}
	cmd.Stdout = desktopTerminalWriter{terminal: terminal}
	cmd.Stderr = desktopTerminalWriter{terminal: terminal}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c.servicesMu.Lock()
	c.initTerminalsLocked()
	if len(c.terminals) >= maxClientTerminals {
		c.servicesMu.Unlock()
		killProcessGroup(cmd)
		_ = cmd.Wait()
		return nil, fmt.Errorf("too many active or unreleased terminals (limit %d); release unused terminals first", maxClientTerminals)
	}
	id := fmt.Sprintf("terminal-%d", c.terminalSeq.Add(1))
	c.terminals[id] = terminal
	c.servicesMu.Unlock()
	waitFn := func() {
		err := cmd.Wait()
		terminal.mu.Lock()
		terminal.reaped = true
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				code := exitErr.ExitCode()
				if code >= 0 {
					u := uint32(code)
					terminal.exitCode = &u
				} else {
					terminal.signalName = "terminated"
				}
			} else {
				terminal.signalName = err.Error()
			}
		} else {
			zero := uint32(0)
			terminal.exitCode = &zero
		}
		terminal.mu.Unlock()
		close(terminal.done)
	}
	if !c.trySpawn(waitFn) {
		c.servicesMu.Lock()
		delete(c.terminals, id)
		c.servicesMu.Unlock()
		killProcessGroup(cmd)
		waitFn()
		return nil, errors.New("desktop controller is closed")
	}
	return map[string]any{"terminalId": id}, nil
}

type terminalRefParams struct {
	SessionID  string `json:"sessionId"`
	TerminalID string `json:"terminalId"`
}

func (c *controller) lookupTerminal(source *acpclient.Client, params terminalRefParams) (*desktopTerminal, error) {
	if strings.TrimSpace(params.SessionID) == "" || strings.TrimSpace(params.TerminalID) == "" {
		return nil, errors.New("terminal request requires sessionId and terminalId")
	}
	auth, err := c.authorizeClientSession(source, params.SessionID)
	if err != nil {
		return nil, err
	}
	c.servicesMu.Lock()
	terminal := c.terminals[params.TerminalID]
	c.servicesMu.Unlock()
	if terminal == nil || terminal.sessionID != strings.TrimSpace(params.SessionID) || (terminal.agentID != "" && terminal.agentID != auth.agentID) {
		return nil, fmt.Errorf("unknown terminal %q for session %q", params.TerminalID, params.SessionID)
	}
	return terminal, nil
}

func (c *controller) handleTerminalOutputRequest(source *acpclient.Client, ctx context.Context, request acpclient.Request) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var params terminalRefParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return nil, fmt.Errorf("decode terminal/output: %w", err)
	}
	terminal, err := c.lookupTerminal(source, params)
	if err != nil {
		return nil, err
	}
	terminal.mu.Lock()
	defer terminal.mu.Unlock()
	result := map[string]any{
		"output":    string(terminal.output),
		"truncated": terminal.truncated,
	}
	select {
	case <-terminal.done:
		status := map[string]any{}
		if terminal.exitCode != nil {
			status["exitCode"] = *terminal.exitCode
		}
		if terminal.signalName != "" {
			status["signal"] = terminal.signalName
		}
		result["exitStatus"] = status
	default:
	}
	return result, nil
}

func (c *controller) handleTerminalWaitForExitRequest(source *acpclient.Client, ctx context.Context, request acpclient.Request) (any, error) {
	var params terminalRefParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return nil, fmt.Errorf("decode terminal/wait_for_exit: %w", err)
	}
	terminal, err := c.lookupTerminal(source, params)
	if err != nil {
		return nil, err
	}
	select {
	case <-terminal.done:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	terminal.mu.Lock()
	defer terminal.mu.Unlock()
	result := map[string]any{}
	if terminal.exitCode != nil {
		result["exitCode"] = *terminal.exitCode
	}
	if terminal.signalName != "" {
		result["signal"] = terminal.signalName
	}
	return result, nil
}

func (c *controller) handleTerminalKillRequest(source *acpclient.Client, ctx context.Context, request acpclient.Request) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var params terminalRefParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return nil, fmt.Errorf("decode terminal/kill: %w", err)
	}
	terminal, err := c.lookupTerminal(source, params)
	if err != nil {
		return nil, err
	}
	terminal.kill()
	return map[string]any{}, nil
}

func (c *controller) handleTerminalReleaseRequest(source *acpclient.Client, ctx context.Context, request acpclient.Request) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var params terminalRefParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return nil, fmt.Errorf("decode terminal/release: %w", err)
	}
	terminal, err := c.lookupTerminal(source, params)
	if err != nil {
		return nil, err
	}
	c.servicesMu.Lock()
	delete(c.terminals, params.TerminalID)
	c.servicesMu.Unlock()
	terminal.kill()
	// Give the wait goroutine a brief chance to publish exit state; release
	// does not require waiting for it.
	select {
	case <-terminal.done:
	case <-time.After(100 * time.Millisecond):
	}
	return map[string]any{}, nil
}
