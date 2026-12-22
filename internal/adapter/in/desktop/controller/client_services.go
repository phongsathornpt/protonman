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
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/phongsathornpt/protonman/internal/adapter/out/acpclient"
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
	sessionID  string
	cmd        *exec.Cmd
	done       chan struct{}
	mu         sync.Mutex
	output     []byte
	truncated  bool
	limit      int
	exitCode   *uint32
	signalName string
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
		if terminal != nil && terminal.cmd != nil && terminal.cmd.Process != nil {
			_ = terminal.cmd.Process.Kill()
		}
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
		if terminal.cmd != nil && terminal.cmd.Process != nil {
			_ = terminal.cmd.Process.Kill()
		}
	}
}

type fsReadTextFileParams struct {
	SessionID string `json:"sessionId"`
	Path      string `json:"path"`
	Line      *int   `json:"line"`
	Limit     *int   `json:"limit"`
}

func (c *controller) handleReadTextFileRequest(ctx context.Context, request acpclient.Request) (any, error) {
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
	file, err := os.Open(params.Path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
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

func (c *controller) handleWriteTextFileRequest(ctx context.Context, request acpclient.Request) (any, error) {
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
	if err := os.WriteFile(params.Path, []byte(params.Content), 0o644); err != nil {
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

func (c *controller) handleTerminalCreateRequest(ctx context.Context, request acpclient.Request) (any, error) {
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
	if params.Cwd != "" && !filepath.IsAbs(params.Cwd) {
		return nil, errors.New("terminal/create cwd must be absolute")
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
	if params.Cwd != "" {
		cmd.Dir = params.Cwd
	}
	cmd.Env = os.Environ()
	for _, env := range params.Env {
		if strings.TrimSpace(env.Name) != "" {
			cmd.Env = append(cmd.Env, env.Name+"="+env.Value)
		}
	}
	terminal := &desktopTerminal{sessionID: strings.TrimSpace(params.SessionID), cmd: cmd, done: make(chan struct{}), limit: limit}
	cmd.Stdout = desktopTerminalWriter{terminal: terminal}
	cmd.Stderr = desktopTerminalWriter{terminal: terminal}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c.servicesMu.Lock()
	c.initTerminalsLocked()
	if len(c.terminals) >= maxClientTerminals {
		c.servicesMu.Unlock()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
		return nil, fmt.Errorf("too many active or unreleased terminals (limit %d); release unused terminals first", maxClientTerminals)
	}
	id := fmt.Sprintf("terminal-%d", c.terminalSeq.Add(1))
	c.terminals[id] = terminal
	c.servicesMu.Unlock()
	waitFn := func() {
		err := cmd.Wait()
		terminal.mu.Lock()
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
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		waitFn()
		return nil, errors.New("desktop controller is closed")
	}
	return map[string]any{"terminalId": id}, nil
}

type terminalRefParams struct {
	SessionID  string `json:"sessionId"`
	TerminalID string `json:"terminalId"`
}

func (c *controller) lookupTerminal(params terminalRefParams) (*desktopTerminal, error) {
	if strings.TrimSpace(params.SessionID) == "" || strings.TrimSpace(params.TerminalID) == "" {
		return nil, errors.New("terminal request requires sessionId and terminalId")
	}
	c.servicesMu.Lock()
	terminal := c.terminals[params.TerminalID]
	c.servicesMu.Unlock()
	if terminal == nil || terminal.sessionID != strings.TrimSpace(params.SessionID) {
		return nil, fmt.Errorf("unknown terminal %q for session %q", params.TerminalID, params.SessionID)
	}
	return terminal, nil
}

func (c *controller) handleTerminalOutputRequest(ctx context.Context, request acpclient.Request) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var params terminalRefParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return nil, fmt.Errorf("decode terminal/output: %w", err)
	}
	terminal, err := c.lookupTerminal(params)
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

func (c *controller) handleTerminalWaitForExitRequest(ctx context.Context, request acpclient.Request) (any, error) {
	var params terminalRefParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return nil, fmt.Errorf("decode terminal/wait_for_exit: %w", err)
	}
	terminal, err := c.lookupTerminal(params)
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

func (c *controller) handleTerminalKillRequest(ctx context.Context, request acpclient.Request) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var params terminalRefParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return nil, fmt.Errorf("decode terminal/kill: %w", err)
	}
	terminal, err := c.lookupTerminal(params)
	if err != nil {
		return nil, err
	}
	if terminal.cmd != nil && terminal.cmd.Process != nil {
		_ = terminal.cmd.Process.Kill()
	}
	return map[string]any{}, nil
}

func (c *controller) handleTerminalReleaseRequest(ctx context.Context, request acpclient.Request) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var params terminalRefParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return nil, fmt.Errorf("decode terminal/release: %w", err)
	}
	terminal, err := c.lookupTerminal(params)
	if err != nil {
		return nil, err
	}
	c.servicesMu.Lock()
	delete(c.terminals, params.TerminalID)
	c.servicesMu.Unlock()
	if terminal.cmd != nil && terminal.cmd.Process != nil {
		_ = terminal.cmd.Process.Kill()
	}
	// Give the wait goroutine a brief chance to publish exit state; release
	// does not require waiting for it.
	select {
	case <-terminal.done:
	case <-time.After(100 * time.Millisecond):
	}
	return map[string]any{}, nil
}
