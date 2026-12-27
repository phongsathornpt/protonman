// Package codexapp provides a shared stdio JSON-RPC client and protocol helpers
// for OpenAI's native `codex app-server --listen stdio://` daemon, usable by
// both apps/desktop and apps/cli without cross-app imports.
package codexapp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxMessageBytes        = 8 << 20
	stderrTailLimit        = 8 << 10
	incomingRequestWorkers = 2
	incomingRequestQueue   = 16
)

var (
	// ErrClosed indicates the underlying app-server process or stream closed.
	ErrClosed = errors.New("codex app-server client is closed")
	// ErrMethodNotHandled indicates a reverse request method is unsupported.
	ErrMethodNotHandled = errors.New("codex app-server reverse request not handled")
)

// RPCError represents a JSON-RPC error returned by codex app-server.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("codex RPC error %d: %s", e.Code, e.Message)
}

// Event is a server-initiated JSON-RPC notification (no id).
type Event struct {
	Method string
	Params json.RawMessage
}

// Request is a server-initiated JSON-RPC request requiring a response.
type Request struct {
	ID     json.RawMessage
	Method string
	Params json.RawMessage
}

// RequestHandler handles server-initiated requests such as tool approvals.
type RequestHandler func(context.Context, Request) (any, error)

// CommandSpec describes the codex app-server child command.
type CommandSpec struct {
	Path string
	Args []string
	Env  []string
	Dir  string
}

type envelope struct {
	JSONRPC string          `json:"jsonrpc,omitempty"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

type rpcResponse struct {
	result json.RawMessage
	err    error
}

type incomingReq struct {
	ctx context.Context
	req Request
}

// Client manages one full-duplex `codex app-server --listen stdio://` process.
type Client struct {
	ctx        context.Context
	cancel     context.CancelFunc
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	writeMu    sync.Mutex
	mu         sync.Mutex
	pending    map[uint64]chan rpcResponse
	nextID     atomic.Uint64
	onEvent    func(Event)
	handler    RequestHandler
	requests   chan incomingReq
	closed     chan struct{}
	stderrDone chan struct{}
	waitDone   chan struct{}
	closeOnce  sync.Once
	stderrMu   sync.Mutex
	stderr     []byte
	waitErr    error
}

// StartCommand spawns codex app-server and starts bounded reader/worker loops.
func StartCommand(ctx context.Context, spec CommandSpec, onEvent func(Event)) (*Client, error) {
	if strings.TrimSpace(spec.Path) == "" {
		return nil, errors.New("codex executable path is required")
	}
	args := spec.Args
	if len(args) == 0 {
		args = []string{"app-server", "--listen", "stdio://"}
	}
	procCtx, cancel := context.WithCancel(ctx)
	stdinR, stdinW, err := os.Pipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("open codex stdin: %w", err)
	}
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		cancel()
		_ = stdinR.Close()
		_ = stdinW.Close()
		return nil, fmt.Errorf("open codex stdout: %w", err)
	}
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		cancel()
		_ = stdinR.Close()
		_ = stdinW.Close()
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		return nil, fmt.Errorf("open codex stderr: %w", err)
	}
	cmd := exec.CommandContext(procCtx, spec.Path, args...)
	cmd.Dir = spec.Dir
	if len(spec.Env) > 0 {
		cmd.Env = append(os.Environ(), spec.Env...)
	}
	cmd.Stdin = stdinR
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW
	if err := cmd.Start(); err != nil {
		cancel()
		_ = stdinR.Close()
		_ = stdinW.Close()
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		_ = stderrR.Close()
		_ = stderrW.Close()
		return nil, fmt.Errorf("start codex app-server %s: %w", spec.Path, err)
	}
	_ = stdinR.Close()
	_ = stdoutW.Close()
	_ = stderrW.Close()

	c := &Client{
		ctx:        procCtx,
		cancel:     cancel,
		cmd:        cmd,
		stdin:      stdinW,
		onEvent:    onEvent,
		pending:    make(map[uint64]chan rpcResponse),
		requests:   make(chan incomingReq, incomingRequestQueue),
		closed:     make(chan struct{}),
		stderrDone: make(chan struct{}),
		waitDone:   make(chan struct{}),
	}
	for range incomingRequestWorkers {
		go c.requestLoop()
	}
	go func() {
		defer stdoutR.Close()
		c.readLoop(stdoutR)
	}()
	go func() {
		defer close(c.stderrDone)
		defer stderrR.Close()
		c.drainStderr(stderrR)
	}()
	go func() {
		err := cmd.Wait()
		c.waitErr = err
		close(c.waitDone)
		select {
		case <-c.stderrDone:
		case <-time.After(200 * time.Millisecond):
		}
		c.shutdown(err)
	}()
	return c, nil
}

// SetRequestHandler installs the handler for server-initiated JSON-RPC requests.
func (c *Client) SetRequestHandler(handler RequestHandler) {
	c.mu.Lock()
	c.handler = handler
	c.mu.Unlock()
}

// Done closes when the underlying process exits or Close is called.
func (c *Client) Done() <-chan struct{} {
	return c.closed
}

// Close terminates the child process and releases pipes.
func (c *Client) Close() error {
	c.shutdown(ErrClosed)
	if c.cmd != nil && c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
	return nil
}

// Call invokes a JSON-RPC method and decodes its result into result (if non-nil).
func (c *Client) Call(ctx context.Context, method string, params any, result any) error {
	if strings.TrimSpace(method) == "" {
		return errors.New("codex method is required")
	}
	id := c.nextID.Add(1)
	rawParams, err := json.Marshal(params)
	if err != nil {
		return fmt.Errorf("encode %s params: %w", method, err)
	}
	ch := make(chan rpcResponse, 1)
	c.mu.Lock()
	select {
	case <-c.closed:
		c.mu.Unlock()
		return c.closedErr()
	default:
	}
	c.pending[id] = ch
	c.mu.Unlock()

	if err := c.writeJSON(envelope{
		JSONRPC: "2.0",
		ID:      json.RawMessage(fmt.Sprintf("%d", id)),
		Method:  method,
		Params:  rawParams,
	}); err != nil {
		c.removePending(id)
		return err
	}
	select {
	case <-ctx.Done():
		c.removePending(id)
		return ctx.Err()
	case <-c.closed:
		return c.closedErr()
	case resp := <-ch:
		if resp.err != nil {
			return resp.err
		}
		if result == nil || len(resp.result) == 0 || string(resp.result) == "null" {
			return nil
		}
		if err := json.Unmarshal(resp.result, result); err != nil {
			return fmt.Errorf("decode %s result: %w", method, err)
		}
		return nil
	}
}

// Notify sends a JSON-RPC notification (no id, no response expected).
func (c *Client) Notify(ctx context.Context, method string, params any) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	rawParams, err := json.Marshal(params)
	if err != nil {
		return fmt.Errorf("encode %s params: %w", method, err)
	}
	return c.writeJSON(envelope{
		JSONRPC: "2.0",
		Method:  method,
		Params:  rawParams,
	})
}

func (c *Client) writeJSON(v any) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	select {
	case <-c.closed:
		return c.closedErr()
	default:
	}
	line, err := json.Marshal(v)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	_, err = c.stdin.Write(line)
	return err
}

func (c *Client) readLoop(r io.Reader) {
	sc := bufio.NewReaderSize(r, 64*1024)
	for {
		line, err := readBoundedLine(sc, maxMessageBytes)
		if len(line) > 0 {
			var msg envelope
			if json.Unmarshal(line, &msg) == nil {
				if msg.Method != "" {
					if len(msg.ID) > 0 && string(msg.ID) != "null" {
						select {
						case c.requests <- incomingReq{
							ctx: c.ctx,
							req: Request{
								ID:     append(json.RawMessage(nil), msg.ID...),
								Method: strings.Clone(msg.Method),
								Params: append(json.RawMessage(nil), msg.Params...),
							},
						}:
						default:
							_ = c.writeJSON(map[string]any{
								"id":    msg.ID,
								"error": map[string]any{"code": -32000, "message": "request queue full"},
							})
						}
					} else {
						c.mu.Lock()
						fn := c.onEvent
						c.mu.Unlock()
						if fn != nil {
							fn(Event{Method: msg.Method, Params: append(json.RawMessage(nil), msg.Params...)})
						}
					}
				} else if len(msg.ID) > 0 {
					var id uint64
					if json.Unmarshal(msg.ID, &id) == nil {
						c.mu.Lock()
						ch := c.pending[id]
						delete(c.pending, id)
						c.mu.Unlock()
						if ch != nil {
							if msg.Error != nil {
								ch <- rpcResponse{err: msg.Error}
							} else {
								ch <- rpcResponse{result: msg.Result}
							}
						}
					}
				}
			}
		}
		if err != nil {
			c.shutdown(err)
			return
		}
	}
}

func (c *Client) requestLoop() {
	for {
		select {
		case <-c.closed:
			return
		case item := <-c.requests:
			c.mu.Lock()
			handler := c.handler
			c.mu.Unlock()
			if handler == nil {
				_ = c.writeJSON(map[string]any{
					"id":    item.req.ID,
					"error": map[string]any{"code": -32601, "message": "no handler for " + item.req.Method},
				})
				continue
			}
			res, err := handler(item.ctx, item.req)
			if err != nil {
				code := -32000
				if errors.Is(err, ErrMethodNotHandled) {
					code = -32601
				}
				_ = c.writeJSON(map[string]any{
					"id":    item.req.ID,
					"error": map[string]any{"code": code, "message": err.Error()},
				})
				continue
			}
			_ = c.writeJSON(map[string]any{
				"id":     item.req.ID,
				"result": res,
			})
		}
	}
}

func (c *Client) drainStderr(r io.Reader) {
	buf := make([]byte, 4096)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			c.stderrMu.Lock()
			c.stderr = append(c.stderr, buf[:n]...)
			if len(c.stderr) > stderrTailLimit {
				c.stderr = append([]byte(nil), c.stderr[len(c.stderr)-stderrTailLimit:]...)
			}
			c.stderrMu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

func (c *Client) closedErr() error {
	c.stderrMu.Lock()
	tail := strings.TrimSpace(string(c.stderr))
	c.stderrMu.Unlock()
	if tail != "" {
		return fmt.Errorf("%w: %s", ErrClosed, CompactTitle(tail))
	}
	return ErrClosed
}

func (c *Client) removePending(id uint64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

func (c *Client) shutdown(cause error) {
	c.closeOnce.Do(func() {
		c.cancel()
		_ = c.stdin.Close()
		close(c.closed)
		c.mu.Lock()
		for id, ch := range c.pending {
			ch <- rpcResponse{err: cause}
			delete(c.pending, id)
		}
		c.mu.Unlock()
	})
}

func readBoundedLine(r *bufio.Reader, limit int) ([]byte, error) {
	var out []byte
	discarding := false
	for {
		frag, isPrefix, err := r.ReadLine()
		if !discarding && len(frag) > 0 {
			if len(out)+len(frag) > limit {
				discarding = true
				out = nil
			} else {
				out = append(out, frag...)
			}
		}
		if err != nil {
			return out, err
		}
		if !isPrefix {
			return out, nil
		}
	}
}

// ResolveExecutable locates the native `codex` binary across PATH and common
// macOS/Linux user install directories without invoking a shell.
func ResolveExecutable(command string) (string, bool) {
	command = strings.TrimSpace(command)
	if command == "" || strings.ContainsRune(command, 0) {
		return "", false
	}
	if filepath.IsAbs(command) || strings.ContainsRune(command, os.PathSeparator) {
		found, err := exec.LookPath(command)
		if err == nil || errors.Is(err, exec.ErrDot) {
			return found, true
		}
		return "", false
	}
	base := filepath.Base(command)
	if base != command || base == "." || base == ".." || strings.ContainsAny(command, `/\`) {
		return "", false
	}
	if found, err := exec.LookPath(base); err == nil {
		return found, true
	}
	home, _ := os.UserHomeDir()
	dirs := []string{"/opt/homebrew/bin", "/usr/local/bin"}
	if strings.TrimSpace(home) != "" {
		dirs = append([]string{
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".npm-global", "bin"),
			filepath.Join(home, ".volta", "bin"),
			filepath.Join(home, ".local", "share", "pnpm"),
		}, dirs...)
		nvmDir := filepath.Join(home, ".nvm", "versions", "node")
		if entries, err := os.ReadDir(nvmDir); err == nil {
			names := make([]string, 0, len(entries))
			for _, e := range entries {
				if e.IsDir() {
					names = append(names, e.Name())
				}
			}
			sort.Sort(sort.Reverse(sort.StringSlice(names)))
			for _, name := range names {
				dirs = append(dirs, filepath.Join(nvmDir, name, "bin"))
			}
		}
	}
	for _, dir := range dirs {
		full := filepath.Join(dir, base)
		info, err := os.Stat(full)
		if err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return full, true
		}
	}
	return "", false
}
