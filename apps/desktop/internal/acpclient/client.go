// Package acpclient provides a small full-duplex JSON-RPC client for a Protonman
// ACP subprocess. It intentionally owns only transport/lifecycle concerns; ACP
// domain DTOs stay with the protocol layer.
package acpclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/phongsathornpt/protonman/packages/shared/goroutine"
)

var ErrClosed = errors.New("ACP client is closed")

var ErrMethodNotHandled = errors.New("ACP reverse request method is not handled")

type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	if e == nil {
		return ""
	}
	message := fmt.Sprintf("ACP error %d: %s", e.Code, e.Message)
	if detail := e.detail(); detail != "" {
		message += ": " + detail
	}
	return message
}

// detail returns a bounded human-readable diagnostic without dumping arbitrary
// error.data into logs or UI. ACP leaves data implementation-defined; Cline
// uses a details field for errors that otherwise collapse to "Internal error".
func (e *RPCError) detail() string {
	if e == nil || len(e.Data) == 0 {
		return ""
	}
	var data struct {
		Details string `json:"details"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(e.Data, &data); err != nil {
		return ""
	}
	detail := data.Details
	if strings.TrimSpace(detail) == "" {
		detail = data.Message
	}
	detail = strings.Join(strings.Fields(detail), " ")
	if detail == "" {
		return ""
	}
	if detail == strings.TrimSpace(e.Message) {
		return ""
	}
	const maxDetailRunes = 512
	runes := []rune(detail)
	if len(runes) > maxDetailRunes {
		return string(runes[:maxDetailRunes-1]) + "…"
	}
	return detail
}

type Event struct {
	ID     json.RawMessage
	Method string
	Params json.RawMessage
}

// Request is a server-to-client JSON-RPC request that requires a response.
type Request struct {
	ID     json.RawMessage
	Method string
	Params json.RawMessage
}

// RequestHandler handles server-to-client ACP requests such as permission prompts.
type RequestHandler func(context.Context, Request) (any, error)

// CommandSpec describes an ACP agent process. Args are passed directly to the
// executable; no shell is involved. A nil Env inherits the parent process
// environment, while non-empty entries are appended as overrides.
type CommandSpec struct {
	Path string
	Args []string
	Env  []string
}

type Client struct {
	ctx    context.Context
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	cancel context.CancelFunc

	writeMu  sync.Mutex
	mu       sync.Mutex
	pending  map[uint64]chan response
	handler  RequestHandler
	requests chan incomingRequest
	// incomingMu guards cancellation of in-flight server-to-client requests by
	// `$/cancel_request` notifications received from the agent.
	incomingMu      sync.Mutex
	incomingCancels map[string]*incomingCancelToken
	nextID          atomic.Uint64
	onEvent         func(Event)
	closed          chan struct{}
	once            sync.Once
	stderrMu        sync.Mutex
	stderr          []byte
	// stderrDone is non-nil only for clients started by StartCommand. shutdown
	// uses it to avoid reporting a partial stderr tail while the drain is still
	// reading the last bytes of a dead process.
	stderrDone chan struct{}
	// waitDone is non-nil only for clients started by StartCommand. readLoop
	// checks it when encountering EOF to report the actual process exit or
	// termination signal rather than a bare EOF.
	waitDone chan struct{}
	waitErr  error
}

const (
	methodCancelRequest          = "$/cancel_request"
	codeRequestCancelled         = -32800
	incomingRequestWorkers       = 4
	incomingRequestQueueCapacity = 16
	maxIncomingRequestParams     = 256 << 10
	maxIncomingRequestID         = 4 << 10
	maxIncomingRequestMethod     = 512
)

var errIncomingRequestQueueFull = errors.New("ACP reverse request queue is full")

type incomingRequest struct {
	request   Request
	errorCode int
	errorText string
	ctx       context.Context
	cancel    *incomingCancelToken
}

type incomingCancelToken struct {
	cancel context.CancelFunc
}

func (t *incomingCancelToken) Cancel() {
	if t != nil && t.cancel != nil {
		t.cancel()
	}
}

// stderrTailLimit bounds the retained child stderr. Startup and crash diagnostics
// are short; keeping the tail preserves the error while bounding memory for a
// chatty external agent.
const stderrTailLimit = 8 * 1024

// drainStderr consumes the child's stderr and retains a bounded tail. Discarding it
// entirely would make every pre-handshake failure indistinguishable from a timeout.
func (c *Client) drainStderr(r io.Reader) {
	buf := make([]byte, 4096)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			c.appendStderr(buf[:n])
		}
		if err != nil {
			return
		}
	}
}

func (c *Client) appendStderr(chunk []byte) {
	c.stderrMu.Lock()
	defer c.stderrMu.Unlock()
	c.stderr = append(c.stderr, chunk...)
	if len(c.stderr) > stderrTailLimit {
		c.stderr = append([]byte(nil), c.stderr[len(c.stderr)-stderrTailLimit:]...)
	}
}

func (c *Client) stderrTail() string {
	c.stderrMu.Lock()
	defer c.stderrMu.Unlock()
	return strings.TrimSpace(string(c.stderr))
}

// withStderr annotates a transport failure with the child's last diagnostics so a
// broken ACP agent reports its real cause instead of a bare context deadline.
func (c *Client) withStderr(cause error) error {
	tail := c.stderrTail()
	if tail == "" {
		return cause
	}
	return fmt.Errorf("%w: %s", cause, tail)
}

// waitForStderrDrain gives the stderr reader a chance to record the final
// diagnostics after the subprocess has closed its output pipes. Both stdout EOF
// and cmd.Wait can observe process exit, so either shutdown path may win.
func (c *Client) waitForStderrDrain() {
	if c.stderrDone == nil {
		return
	}
	select {
	case <-c.stderrDone:
	case <-time.After(500 * time.Millisecond):
	}
}

type response struct {
	result json.RawMessage
	err    error
}

type envelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// StartCommand starts an ACP agent using the supplied executable and argument
// vector. This is the generic entry point used by Desktop integrations whose
// launcher does not accept Protonman's --acp flag.
func StartCommand(ctx context.Context, spec CommandSpec, onEvent func(Event)) (*Client, error) {
	if spec.Path == "" {
		return nil, errors.New("ACP executable is required")
	}
	procCtx, cancel := context.WithCancel(ctx)

	// Own the pipes explicitly instead of using exec.Cmd.StdoutPipe/StderrPipe.
	// exec.Cmd.Wait closes StdoutPipe/StderrPipe as soon as the child is reaped,
	// which races with the reader goroutines and can replace the real exit
	// status and stderr diagnostics with "file already closed".
	stdinReader, stdinWriter, err := os.Pipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("open ACP stdin: %w", err)
	}
	stdoutReader, stdoutWriter, err := os.Pipe()
	if err != nil {
		cancel()
		_ = stdinReader.Close()
		_ = stdinWriter.Close()
		return nil, fmt.Errorf("open ACP stdout: %w", err)
	}
	stderrReader, stderrWriter, err := os.Pipe()
	if err != nil {
		cancel()
		_ = stdinReader.Close()
		_ = stdinWriter.Close()
		_ = stdoutReader.Close()
		_ = stdoutWriter.Close()
		return nil, fmt.Errorf("open ACP stderr: %w", err)
	}
	closeAll := func() {
		_ = stdinReader.Close()
		_ = stdinWriter.Close()
		_ = stdoutReader.Close()
		_ = stdoutWriter.Close()
		_ = stderrReader.Close()
		_ = stderrWriter.Close()
	}

	cmd := exec.CommandContext(procCtx, spec.Path, spec.Args...)
	if len(spec.Env) > 0 {
		cmd.Env = append(os.Environ(), spec.Env...)
	}
	cmd.Stdin = stdinReader
	cmd.Stdout = stdoutWriter
	cmd.Stderr = stderrWriter
	if err := cmd.Start(); err != nil {
		cancel()
		closeAll()
		return nil, fmt.Errorf("start ACP agent %s: %w", spec.Path, err)
	}
	// The child inherited its ends of the pipes; drop the parent's copies so
	// reads observe EOF when the child exits and Wait can never close the pipe
	// while the parent-side readers are still draining it.
	_ = stdinReader.Close()
	_ = stdoutWriter.Close()
	_ = stderrWriter.Close()

	client := &Client{
		ctx: procCtx, cmd: cmd, stdin: stdinWriter, cancel: cancel, onEvent: onEvent,
		pending: make(map[uint64]chan response), requests: make(chan incomingRequest, incomingRequestQueueCapacity),
		closed:     make(chan struct{}),
		stderrDone: make(chan struct{}),
		waitDone:   make(chan struct{}),
	}
	for range incomingRequestWorkers {
		goroutine.Go("acpclient.requestLoop", nil, client.requestLoop)
	}
	goroutine.Go("acpclient.readLoop", func(any) {
		client.shutdown(errors.New("ACP reader panicked"))
	}, func() {
		defer stdoutReader.Close()
		client.readLoop(stdoutReader)
	})
	goroutine.Go("acpclient.drainStderr", nil, func() {
		defer close(client.stderrDone)
		defer stderrReader.Close()
		client.drainStderr(stderrReader)
	})
	goroutine.Go("acpclient.wait", func(any) {
		client.shutdown(errors.New("ACP wait loop panicked"))
	}, func() {
		err := cmd.Wait()
		client.waitErr = err
		close(client.waitDone)
		// Wait() reaps the child, but the stderr reader may still be consuming
		// the final buffered chunk. Wait briefly so the reported tail is complete.
		client.waitForStderrDrain()
		client.shutdown(err)
	})
	return client, nil
}

// StartStream attaches an ACP JSON-RPC client to an already-established
// bidirectional stream, such as an SSH exec channel. It owns the stream and
// closes it exactly once during shutdown.
func StartStream(ctx context.Context, stream io.ReadWriteCloser, onEvent func(Event)) (*Client, error) {
	if stream == nil {
		return nil, errors.New("ACP stream is required")
	}
	streamCtx, cancel := context.WithCancel(ctx)
	client := &Client{
		ctx:      streamCtx,
		stdin:    stream,
		cancel:   cancel,
		onEvent:  onEvent,
		pending:  make(map[uint64]chan response),
		requests: make(chan incomingRequest, incomingRequestQueueCapacity),
		closed:   make(chan struct{}),
	}
	for range incomingRequestWorkers {
		goroutine.Go("acpclient.requestLoop", nil, client.requestLoop)
	}
	goroutine.Go("acpclient.readLoop", func(any) {
		client.shutdown(errors.New("ACP reader panicked"))
	}, func() {
		client.readLoop(stream)
	})
	goroutine.Go("acpclient.streamClose", nil, func() {
		<-streamCtx.Done()
		_ = stream.Close()
	})
	return client, nil
}

// SetRequestHandler installs the handler for server-to-client JSON-RPC requests.
// It may be replaced while the client is running.
func (c *Client) SetRequestHandler(handler RequestHandler) {
	c.mu.Lock()
	c.handler = handler
	c.mu.Unlock()
}

func (c *Client) Call(ctx context.Context, method string, params any, result any) error {
	if method == "" {
		return errors.New("ACP method is required")
	}
	id := c.nextID.Add(1)
	paramsJSON, err := json.Marshal(params)
	if err != nil {
		return fmt.Errorf("encode %s params: %w", method, err)
	}
	request := envelope{JSONRPC: "2.0", ID: json.RawMessage(fmt.Sprintf("%d", id)), Method: method, Params: paramsJSON}
	ch := make(chan response, 1)

	c.mu.Lock()
	select {
	case <-c.closed:
		c.mu.Unlock()
		return ErrClosed
	default:
	}
	if c.pending == nil {
		c.mu.Unlock()
		return ErrClosed
	}
	c.pending[id] = ch
	c.mu.Unlock()

	if err := c.write(request); err != nil {
		c.removePending(id)
		return err
	}

	select {
	case <-ctx.Done():
		c.removePending(id)
		_ = c.write(envelope{
			JSONRPC: "2.0",
			Method:  "$/cancel_request",
			Params:  json.RawMessage(fmt.Sprintf(`{"requestId":%d}`, id)),
		})
		return ctx.Err()
	case <-c.closed:
		return ErrClosed
	case res := <-ch:
		if res.err != nil {
			return res.err
		}
		if result == nil || len(res.result) == 0 || string(res.result) == "null" {
			return nil
		}
		if err := json.Unmarshal(res.result, result); err != nil {
			return fmt.Errorf("decode %s result: %w", method, err)
		}
		return nil
	}
}

// Notify sends a JSON-RPC notification (no id and no response expected).
func (c *Client) Notify(ctx context.Context, method string, params any) error {
	if method == "" {
		return errors.New("ACP method is required")
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	paramsJSON, err := json.Marshal(params)
	if err != nil {
		return fmt.Errorf("encode %s params: %w", method, err)
	}
	return c.write(envelope{JSONRPC: "2.0", Method: method, Params: paramsJSON})
}

func (c *Client) Close() error {
	c.shutdown(ErrClosed)
	if c.cmd != nil && c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
	return nil
}

func (c *Client) write(v any) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	select {
	case <-c.closed:
		return ErrClosed
	default:
	}
	payload, err := json.Marshal(v)
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	if _, err := c.stdin.Write(payload); err != nil {
		return fmt.Errorf("write ACP request: %w", err)
	}
	return nil
}

func (c *Client) readLoop(r io.Reader) {
	reader := bufio.NewReaderSize(r, 64*1024)
	for {
		line, oversized, err := readBoundedLine(reader, maxACPMessageBytes)
		if len(line) > 0 && !oversized {
			var msg envelope
			if jerr := json.Unmarshal(line, &msg); jerr != nil {
				continue
			}
			if serr := checkEnvelopeSizes(&msg); serr != nil {
				continue
			}
			if msg.Method != "" {
				if len(msg.ID) > 0 && !(len(msg.ID) == len("null") && string(msg.ID) == "null") {
					request := incomingRequest{}
					if len(msg.ID) > maxIncomingRequestID {
						request.request.ID = json.RawMessage("null")
						request.errorCode = -32600
						request.errorText = "ACP request ID exceeds the supported size"
					} else {
						request.request.ID = append(json.RawMessage(nil), msg.ID...)
						if len(msg.Method) > maxIncomingRequestMethod {
							request.errorCode = -32600
							request.errorText = "ACP request method exceeds the supported size"
						} else {
							request.request.Method = strings.Clone(msg.Method)
						}
					}
					if request.errorCode == 0 && len(msg.Params) > maxIncomingRequestParams {
						request.errorCode = -32600
						request.errorText = "ACP request parameters exceed the supported size"
					} else if request.errorCode == 0 {
						request.request.Params = append(json.RawMessage(nil), msg.Params...)
						requestCtx, cancel := context.WithCancel(c.ctx)
						request.ctx = requestCtx
						request.cancel = c.registerIncomingCancel(canonicalRequestID(msg.ID), cancel)
					}
					select {
					case c.requests <- request:
					default:
						if request.cancel != nil {
							request.cancel.Cancel()
							c.unregisterIncomingCancel(request.cancel)
						}
						c.shutdown(errIncomingRequestQueueFull)
						return
					}
					continue
				}
				if msg.Method == methodCancelRequest {
					c.cancelIncomingRequest(msg.Params)
					continue
				}
				if c.onEvent != nil {
					c.onEvent(Event{Method: msg.Method, Params: append(json.RawMessage(nil), msg.Params...)})
				}
				continue
			}
			var id uint64
			if len(msg.ID) == 0 || json.Unmarshal(msg.ID, &id) != nil {
				continue
			}
			c.mu.Lock()
			ch := c.pending[id]
			delete(c.pending, id)
			c.mu.Unlock()
			if ch == nil {
				continue
			}
			if msg.Error != nil {
				ch <- response{err: msg.Error}
			} else {
				ch <- response{result: msg.Result}
			}
		}
		if err != nil {
			c.waitForStderrDrain()
			cause := err
			if streamEnded(err) {
				if c.waitDone != nil {
					select {
					case <-c.waitDone:
						if c.waitErr != nil {
							cause = c.waitErr
						}
					case <-time.After(200 * time.Millisecond):
					}
				}
			} else {
				cause = fmt.Errorf("read ACP stream: %w", err)
			}
			c.shutdown(cause)
			return
		}
	}
}

func streamEnded(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrClosedPipe) || errors.Is(err, os.ErrClosed)
}

const maxACPMessageBytes = 64 * 1024 * 1024

// readBoundedLine reads one newline-delimited ACP message without retaining
// more than max bytes. Once a message exceeds the limit, the rest of that line
// is discarded so the caller can safely resume at the next message boundary.
func readBoundedLine(reader *bufio.Reader, max int) (line []byte, oversized bool, err error) {
	for {
		fragment, readErr := reader.ReadSlice('\n')
		if !oversized {
			if len(fragment) > max-len(line) {
				line = nil
				oversized = true
			} else {
				line = append(line, fragment...)
			}
		}
		if readErr == nil || !errors.Is(readErr, bufio.ErrBufferFull) {
			return line, oversized, readErr
		}
	}
}

func checkEnvelopeSizes(msg *envelope) error {
	if len(msg.Params)+len(msg.Result) > maxACPMessageBytes {
		return errors.New("ACP message exceeds the supported size")
	}
	return nil
}

func (c *Client) requestLoop() {
	for {
		if c.ctx.Err() != nil {
			return
		}
		select {
		case <-c.closed:
			return
		case incoming := <-c.requests:
			if c.ctx.Err() != nil {
				if incoming.cancel != nil {
					incoming.cancel.Cancel()
					c.unregisterIncomingCancel(incoming.cancel)
				}
				return
			}
			if incoming.errorCode != 0 {
				_ = c.write(envelope{
					JSONRPC: "2.0",
					ID:      incoming.request.ID,
					Error:   &RPCError{Code: incoming.errorCode, Message: incoming.errorText},
				})
				continue
			}
			requestCtx := incoming.ctx
			if requestCtx == nil {
				requestCtx = c.ctx
			}
			c.handleRequestWithContext(requestCtx, incoming.request)
			if incoming.cancel != nil {
				incoming.cancel.Cancel()
				c.unregisterIncomingCancel(incoming.cancel)
			}
		}
	}
}

func (c *Client) handleRequest(request Request) {
	c.handleRequestWithContext(c.ctx, request)
}

func (c *Client) handleRequestWithContext(requestCtx context.Context, request Request) {
	c.mu.Lock()
	handler := c.handler
	c.mu.Unlock()

	if handler == nil {
		_ = c.write(envelope{
			JSONRPC: "2.0",
			ID:      request.ID,
			Error:   &RPCError{Code: -32601, Message: ErrMethodNotHandled.Error() + ": " + request.Method},
		})
		return
	}
	if requestCtx == nil {
		requestCtx = c.ctx
	}

	result, err := handler(requestCtx, request)
	if err != nil {
		code := -32000
		message := err.Error()
		if errors.Is(err, context.Canceled) || requestCtx.Err() != nil && c.ctx.Err() == nil {
			code = codeRequestCancelled
			message = "Request cancelled"
		}
		_ = c.write(envelope{
			JSONRPC: "2.0",
			ID:      request.ID,
			Error:   &RPCError{Code: code, Message: message},
		})
		return
	}

	resultJSON, err := json.Marshal(result)
	if err != nil {
		_ = c.write(envelope{
			JSONRPC: "2.0",
			ID:      request.ID,
			Error:   &RPCError{Code: -32603, Message: "encode reverse request result: " + err.Error()},
		})
		return
	}
	_ = c.write(envelope{JSONRPC: "2.0", ID: request.ID, Result: resultJSON})
}

func canonicalRequestID(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return "s:" + text
	}
	var number json.Number
	if json.Unmarshal(raw, &number) == nil {
		return "n:" + number.String()
	}
	return "r:" + string(raw)
}

func (c *Client) registerIncomingCancel(key string, cancel context.CancelFunc) *incomingCancelToken {
	if key == "" || cancel == nil {
		return nil
	}
	token := &incomingCancelToken{cancel: cancel}
	c.incomingMu.Lock()
	if c.incomingCancels == nil {
		c.incomingCancels = make(map[string]*incomingCancelToken)
	}
	c.incomingCancels[key] = token
	c.incomingMu.Unlock()
	return token
}

func (c *Client) unregisterIncomingCancel(token *incomingCancelToken) {
	if token == nil {
		return
	}
	c.incomingMu.Lock()
	for key, existing := range c.incomingCancels {
		if existing == token {
			delete(c.incomingCancels, key)
			break
		}
	}
	c.incomingMu.Unlock()
}

func (c *Client) cancelIncomingRequest(params json.RawMessage) {
	var payload struct {
		RequestID json.RawMessage `json:"requestId"`
	}
	if json.Unmarshal(params, &payload) != nil {
		return
	}
	key := canonicalRequestID(payload.RequestID)
	if key == "" {
		return
	}
	c.incomingMu.Lock()
	token := c.incomingCancels[key]
	c.incomingMu.Unlock()
	if token != nil {
		token.Cancel()
	}
}

func (c *Client) removePending(id uint64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

func (c *Client) shutdown(cause error) {
	c.once.Do(func() {
		if c.cancel != nil {
			c.cancel()
		}
		if c.stdin != nil {
			_ = c.stdin.Close()
		}
		if cause == nil {
			cause = ErrClosed
		}
		if !errors.Is(cause, ErrClosed) {
			cause = c.withStderr(cause)
		}
		c.mu.Lock()
		pending := c.pending
		c.pending = make(map[uint64]chan response)
		c.mu.Unlock()
		// Resolve every in-flight call with the real cause *before* closing
		// `closed`. Callers select on both, so closing first would let a
		// generic ErrClosed win the race and mask the child's diagnostics.
		for _, ch := range pending {
			ch <- response{err: cause}
		}
		c.incomingMu.Lock()
		incomingCancels := c.incomingCancels
		c.incomingCancels = nil
		c.incomingMu.Unlock()
		for _, token := range incomingCancels {
			token.Cancel()
		}
		if c.closed != nil {
			close(c.closed)
		}
	})
}
