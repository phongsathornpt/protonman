//go:build desktop_wails

package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/acpclient"
	"github.com/phongsathornpt/protonman/packages/shared/workspacepath"
)

const (
	methodFSReadTextFile  = "fs/read_text_file"
	methodFSWriteTextFile = "fs/write_text_file"
	methodTerminalCreate  = "terminal/create"
	methodTerminalOutput  = "terminal/output"
	methodTerminalWait    = "terminal/wait_for_exit"
	methodTerminalKill    = "terminal/kill"
	methodTerminalRelease = "terminal/release"
	maxClientFileBytes    = 16 << 20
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

func isBlockedOverrideEnv(name string) bool {
	upper := strings.ToUpper(name)
	if strings.HasPrefix(upper, "LD_") || strings.HasPrefix(upper, "DYLD_") {
		return true
	}
	switch upper {
	case "BASH_ENV", "ENV", "IFS", "SHELLOPTS", "PS4", "CDPATH",
		"NODE_OPTIONS", "PYTHONSTARTUP", "PYTHONPATH", "RUBYOPT",
		"PERL5OPT", "PERL5LIB", "GOFLAGS", "GIT_SSH_COMMAND", "GIT_EXEC_PATH":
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

func (c *controller) authorizeClientSession(source *acpclient.Client, sessionID string) (agentID, workspace string, additionalDirs []string, err error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return "", "", nil, errors.New("request requires sessionId")
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	agentID = ProtonmanAgentID
	if source != nil {
		currentAgentID := c.agentIDForClientLocked(source)
		if currentAgentID == "" {
			return "", "", nil, errors.New("ACP client changed before request")
		}
		agentID = currentAgentID
	}
	session, ok := SessionByID(c.state, sessionID, agentID)
	if !ok {
		return "", "", nil, errors.New("request references an unknown session")
	}
	if session.AgentID != "" && session.AgentID != agentID {
		return "", "", nil, errors.New("ACP client does not own the session")
	}
	if strings.TrimSpace(session.Workspace) == "" {
		return "", "", nil, errors.New("session has no authorized workspace")
	}
	return agentID, session.Workspace, slices.Clone(session.AdditionalDirectories), nil
}

func sessionAuthorizedRoots(workspace string, additionalDirs []string) []string {
	roots := make([]string, 0, 1+len(additionalDirs))
	if strings.TrimSpace(workspace) != "" {
		roots = append(roots, workspace)
	}
	for _, dir := range additionalDirs {
		if strings.TrimSpace(dir) != "" {
			roots = append(roots, dir)
		}
	}
	return roots
}

func isWithinDir(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func hasClientProtectedSegment(rel string) bool {
	if rel == "" || rel == "." {
		return false
	}
	for _, seg := range strings.Split(rel, string(filepath.Separator)) {
		lower := strings.ToLower(seg)
		if lower == ".git" || lower == ".ssh" {
			return true
		}
	}
	return false
}

func matchAuthorizedRoot(roots []string, rawPath string) (canonRoot, rel string, err error) {
	if strings.ContainsRune(rawPath, '\x00') {
		return "", "", errors.New("path contains NUL byte")
	}
	if !filepath.IsAbs(rawPath) {
		return "", "", errors.New("path must be absolute")
	}
	clean := filepath.Clean(rawPath)
	for _, root := range roots {
		absRoot, absErr := filepath.Abs(root)
		if absErr != nil {
			continue
		}
		resolvedRoot, evalErr := filepath.EvalSymlinks(absRoot)
		if evalErr != nil {
			continue
		}
		var candidateRel string
		switch {
		case isWithinDir(absRoot, clean):
			candidateRel, err = filepath.Rel(absRoot, clean)
		case isWithinDir(resolvedRoot, clean):
			candidateRel, err = filepath.Rel(resolvedRoot, clean)
		default:
			continue
		}
		if err != nil || candidateRel == ".." || strings.HasPrefix(candidateRel, ".."+string(filepath.Separator)) {
			continue
		}
		if hasClientProtectedSegment(candidateRel) {
			return "", "", fmt.Errorf("%w: %q", workspacepath.ErrProtectedPath, rawPath)
		}
		return resolvedRoot, candidateRel, nil
	}
	return "", "", fmt.Errorf("%w: %q", workspacepath.ErrOutsideWorkspace, rawPath)
}

func openAuthorizedFile(roots []string, rawPath string, forWrite bool) (*os.File, os.FileInfo, error) {
	canonRoot, rel, err := matchAuthorizedRoot(roots, rawPath)
	if err != nil {
		return nil, nil, err
	}
	if rel == "." || rel == "" {
		return nil, nil, fmt.Errorf("path %q is a directory", rawPath)
	}
	if !forWrite {
		if _, err := workspacepath.ResolveExistingRead(canonRoot, filepath.Join(canonRoot, rel)); err != nil {
			return nil, nil, err
		}
	}
	rootFS, err := os.OpenRoot(canonRoot)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rootFS.Close() }()

	parts := strings.Split(rel, string(filepath.Separator))
	cur := ""
	var existingInfo os.FileInfo
	for i, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if cur == "" {
			cur = part
		} else {
			cur = filepath.Join(cur, part)
		}
		isLast := i == len(parts)-1
		info, lerr := rootFS.Lstat(cur)
		if lerr != nil {
			if errors.Is(lerr, os.ErrNotExist) && forWrite && isLast {
				break
			}
			return nil, nil, lerr
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, nil, fmt.Errorf("refusing symlink %q", rawPath)
		}
		if isLast {
			if !info.Mode().IsRegular() {
				return nil, nil, fmt.Errorf("path %q is not a regular file", rawPath)
			}
			existingInfo = info
		} else if !info.IsDir() {
			return nil, nil, fmt.Errorf("parent path %q is not a directory", cur)
		}
	}

	flags := os.O_RDONLY | openFlagsNoFollowNonBlock
	var perm os.FileMode
	if forWrite {
		flags = os.O_WRONLY | os.O_CREATE | openFlagsNoFollowNonBlock
		perm = 0o644
	}
	file, err := rootFS.OpenFile(rel, flags, perm)
	if err != nil {
		return nil, nil, err
	}
	finfo, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, nil, err
	}
	if !finfo.Mode().IsRegular() {
		_ = file.Close()
		return nil, nil, fmt.Errorf("path %q is not a regular file", rawPath)
	}
	if existingInfo != nil && !os.SameFile(existingInfo, finfo) {
		_ = file.Close()
		return nil, nil, fmt.Errorf("file %q changed during open", rawPath)
	}
	return file, finfo, nil
}

func resolveAuthorizedDir(roots []string, rawPath string) (string, error) {
	canonRoot, rel, err := matchAuthorizedRoot(roots, rawPath)
	if err != nil {
		return "", err
	}
	rootFS, err := os.OpenRoot(canonRoot)
	if err != nil {
		return "", err
	}
	defer func() { _ = rootFS.Close() }()

	if rel != "." && rel != "" {
		parts := strings.Split(rel, string(filepath.Separator))
		cur := ""
		for _, part := range parts {
			if part == "" || part == "." {
				continue
			}
			if cur == "" {
				cur = part
			} else {
				cur = filepath.Join(cur, part)
			}
			info, lerr := rootFS.Lstat(cur)
			if lerr != nil {
				return "", lerr
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return "", fmt.Errorf("refusing symlink directory %q", rawPath)
			}
			if !info.IsDir() {
				return "", fmt.Errorf("path %q is not a directory", rawPath)
			}
		}
		return filepath.Join(canonRoot, rel), nil
	}
	return canonRoot, nil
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

type fsReadTextFileParams struct {
	SessionID string `json:"sessionId"`
	Path      string `json:"path"`
	Line      *int   `json:"line"`
	Limit     *int   `json:"limit"`
}

func (c *controller) handleReadTextFileRequest(source *acpclient.Client, ctx context.Context, request acpclient.Request) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var params fsReadTextFileParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return nil, fmt.Errorf("decode fs/read_text_file: %w", err)
	}
	if strings.TrimSpace(params.SessionID) == "" || strings.TrimSpace(params.Path) == "" {
		return nil, errors.New("fs/read_text_file requires sessionId and path")
	}
	if !filepath.IsAbs(params.Path) {
		return nil, errors.New("fs/read_text_file path must be absolute")
	}
	_, workspace, additionalDirs, err := c.authorizeClientSession(source, params.SessionID)
	if err != nil {
		return nil, fmt.Errorf("fs/read_text_file: %w", err)
	}
	file, info, err := openAuthorizedFile(sessionAuthorizedRoots(workspace, additionalDirs), params.Path, false)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if info.Size() > maxClientFileBytes {
		return nil, fmt.Errorf("file exceeds %d bytes", maxClientFileBytes)
	}
	data, err := io.ReadAll(io.LimitReader(file, maxClientFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxClientFileBytes {
		return nil, fmt.Errorf("file exceeds %d bytes", maxClientFileBytes)
	}
	content := string(data)
	if params.Line != nil || params.Limit != nil {
		lines := strings.Split(content, "\n")
		start := 0
		if params.Line != nil && *params.Line > 1 {
			start = *params.Line - 1
		}
		if start > len(lines) {
			start = len(lines)
		}
		end := len(lines)
		if params.Limit != nil {
			if *params.Limit == 0 {
				end = start
			} else if *params.Limit > 0 && start+*params.Limit < end {
				end = start + *params.Limit
			}
		}
		content = strings.Join(lines[start:end], "\n")
	}
	return map[string]any{"content": content}, nil
}

type fsWriteTextFileParams struct {
	SessionID string `json:"sessionId"`
	Path      string `json:"path"`
	Content   string `json:"content"`
}

func (c *controller) handleWriteTextFileRequest(source *acpclient.Client, ctx context.Context, request acpclient.Request) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var params fsWriteTextFileParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return nil, fmt.Errorf("decode fs/write_text_file: %w", err)
	}
	if strings.TrimSpace(params.SessionID) == "" || strings.TrimSpace(params.Path) == "" {
		return nil, errors.New("fs/write_text_file requires sessionId and path")
	}
	if !filepath.IsAbs(params.Path) {
		return nil, errors.New("fs/write_text_file path must be absolute")
	}
	if len(params.Content) > maxClientFileBytes {
		return nil, fmt.Errorf("content exceeds %d bytes", maxClientFileBytes)
	}
	_, workspace, additionalDirs, err := c.authorizeClientSession(source, params.SessionID)
	if err != nil {
		return nil, fmt.Errorf("fs/write_text_file: %w", err)
	}
	file, _, err := openAuthorizedFile(sessionAuthorizedRoots(workspace, additionalDirs), params.Path, true)
	if err != nil {
		return nil, err
	}
	if err := file.Truncate(0); err != nil {
		_ = file.Close()
		return nil, err
	}
	if _, err := io.WriteString(file, params.Content); err != nil {
		_ = file.Close()
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	return map[string]any{}, nil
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
	agentID, workspace, additionalDirs, err := c.authorizeClientSession(source, params.SessionID)
	if err != nil {
		return nil, fmt.Errorf("terminal/create: %w", err)
	}
	roots := sessionAuthorizedRoots(workspace, additionalDirs)
	cwd := params.Cwd
	if strings.TrimSpace(cwd) == "" {
		cwd = workspace
	}
	if !filepath.IsAbs(cwd) {
		return nil, errors.New("terminal/create cwd must be absolute")
	}
	resolvedCwd, err := resolveAuthorizedDir(roots, cwd)
	if err != nil {
		return nil, fmt.Errorf("terminal/create cwd: %w", err)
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
	terminal := &desktopTerminal{agentID: agentID, sessionID: strings.TrimSpace(params.SessionID), cmd: cmd, done: make(chan struct{}), limit: limit}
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
	agentID, _, _, err := c.authorizeClientSession(source, params.SessionID)
	if err != nil {
		return nil, err
	}
	c.servicesMu.Lock()
	terminal := c.terminals[params.TerminalID]
	c.servicesMu.Unlock()
	if terminal == nil || terminal.sessionID != strings.TrimSpace(params.SessionID) || (terminal.agentID != "" && terminal.agentID != agentID) {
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
