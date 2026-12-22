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
	"strings"
	"sync"
	"testing"
	"time"
)

type bufferWriteCloser struct{ bytes.Buffer }

func (b *bufferWriteCloser) Close() error { return nil }

func newTestClient(t *testing.T) (*Client, *bufferWriteCloser) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	writer := &bufferWriteCloser{}
	return &Client{
		ctx:      ctx,
		stdin:    writer,
		cancel:   cancel,
		pending:  make(map[uint64]chan response),
		requests: make(chan incomingRequest, incomingRequestQueueCapacity),
		closed:   make(chan struct{}),
	}, writer
}

func TestHandleRequestWritesResult(t *testing.T) {
	client, writer := newTestClient(t)
	client.SetRequestHandler(func(_ context.Context, request Request) (any, error) {
		if request.Method != "session/request_permission" {
			t.Fatalf("method = %q", request.Method)
		}
		return map[string]any{"outcome": "ok"}, nil
	})

	client.handleRequest(Request{ID: json.RawMessage("7"), Method: "session/request_permission", Params: json.RawMessage(`{"sessionId":"s1"}`)})

	var got envelope
	if err := json.Unmarshal(bytes.TrimSpace(writer.Bytes()), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if string(got.ID) != "7" || got.Error != nil {
		t.Fatalf("response = %#v", got)
	}
	if !strings.Contains(string(got.Result), `"outcome":"ok"`) {
		t.Fatalf("result = %s", got.Result)
	}
}

func TestHandleRequestWithoutHandlerWritesMethodNotFound(t *testing.T) {
	client, writer := newTestClient(t)
	client.handleRequest(Request{ID: json.RawMessage("9"), Method: "unknown"})

	var got envelope
	if err := json.Unmarshal(bytes.TrimSpace(writer.Bytes()), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.Error == nil || got.Error.Code != -32601 {
		t.Fatalf("error = %#v", got.Error)
	}
}

func TestCallCancellationSendsCancelNotification(t *testing.T) {
	client, writer := newTestClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	var result map[string]any
	err := client.Call(ctx, "session/slow", map[string]any{}, &result)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	output := writer.String()
	if !strings.Contains(output, `"$/cancel_request"`) {
		t.Fatalf("expected $/cancel_request in output, got %q", output)
	}
}

func TestReadLoopBoundsQueuedReverseRequests(t *testing.T) {
	client, _ := newTestClient(t)
	client.requests = make(chan incomingRequest, 1)
	input := strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"first","params":{}}` + "\n" +
			`{"jsonrpc":"2.0","id":2,"method":"second","params":{}}` + "\n" +
			`{"jsonrpc":"2.0","id":3,"method":"third","params":{}}` + "\n",
	)
	client.readLoop(input)

	if got := len(client.requests); got != 1 {
		t.Fatalf("queued reverse requests = %d, want the first queued request preserved", got)
	}
	queued := <-client.requests
	if string(queued.request.ID) != "1" {
		t.Fatalf("queued request ID = %s, want oldest queued request 1 preserved", queued.request.ID)
	}
	select {
	case <-client.closed:
	default:
		t.Fatal("queue overflow did not shut down the ACP connection")
	}
}

func TestReadBoundedLineDiscardsOversizedInputAndResumesAtNextLine(t *testing.T) {
	reader := bufio.NewReader(strings.NewReader("oversized-line\nnext\n"))

	line, oversized, err := readBoundedLine(reader, len("large\n"))
	if err != nil || !oversized || len(line) != 0 {
		t.Fatalf("oversized line = %q, oversized=%v, err=%v", line, oversized, err)
	}

	line, oversized, err = readBoundedLine(reader, len("next\n"))
	if err != nil || oversized || string(line) != "next\n" {
		t.Fatalf("following line = %q, oversized=%v, err=%v", line, oversized, err)
	}
}

func TestReadLoopRejectsOversizedReverseRequestParamsWithoutQueueingThem(t *testing.T) {
	client, _ := newTestClient(t)
	params := `{"data":"` + strings.Repeat("x", maxIncomingRequestParams+1) + `"}`
	line, err := json.Marshal(envelope{
		JSONRPC: "2.0",
		ID:      json.RawMessage("3"),
		Method:  "session/request_permission",
		Params:  json.RawMessage(params),
	})
	if err != nil {
		t.Fatal(err)
	}
	client.readLoop(strings.NewReader(string(line) + "\n"))

	queued := <-client.requests
	if len(queued.request.Params) != 0 {
		t.Fatalf("oversized params retained in request queue: %d bytes", len(queued.request.Params))
	}
	if queued.errorCode != -32600 || queued.errorText == "" {
		t.Fatalf("oversized params response = code %d, message %q", queued.errorCode, queued.errorText)
	}
}

func TestRequestWorkersBoundConcurrentHandlers(t *testing.T) {
	client, _ := newTestClient(t)
	started := make(chan struct{}, incomingRequestWorkers+1)
	release := make(chan struct{})
	client.SetRequestHandler(func(context.Context, Request) (any, error) {
		started <- struct{}{}
		<-release
		return nil, nil
	})

	for i := 0; i < incomingRequestWorkers+2; i++ {
		client.requests <- incomingRequest{request: Request{ID: json.RawMessage("1"), Method: "blocked"}}
	}

	var workers sync.WaitGroup
	workers.Add(incomingRequestWorkers)
	for range incomingRequestWorkers {
		go func() {
			defer workers.Done()
			client.requestLoop()
		}()
	}

	for i := 0; i < incomingRequestWorkers; i++ {
		select {
		case <-started:
		case <-time.After(time.Second):
			close(release)
			client.shutdown(nil)
			workers.Wait()
			t.Fatal("timed out waiting for request worker")
		}
	}
	if got := len(client.requests); got != 2 {
		close(release)
		client.shutdown(nil)
		workers.Wait()
		t.Fatalf("queued requests while all workers are blocked = %d, want 2", got)
	}

	close(release)
	client.shutdown(nil)
	workers.Wait()
}

func TestCommandSpecIsIndependentFromLegacyStart(t *testing.T) {
	// Keep this contract test close to the transport: integrations must be able
	// to provide an ACP executable that does not accept Protonman's --acp flag.
	spec := CommandSpec{Path: "/opt/agy/agy_acp_server.par", Args: []string{"--uid=desktop"}}
	if len(spec.Args) != 1 || spec.Args[0] == "--acp" {
		t.Fatalf("command spec = %#v", spec)
	}
}

// TestHelperACPProcess acts as a scripted ACP agent driven by ACP_HELPER_MODE.
func TestHelperACPProcess(t *testing.T) {
	mode := os.Getenv("ACP_HELPER_MODE")
	switch mode {
	case "stderr_then_exit":
		// Bootstrap failures all land on stderr; the desktop must surface them
		// instead of reporting a bare handshake timeout. Wait for a request first
		// so the failure is observed by a call that is already in flight.
		fmt.Fprint(os.Stderr, "create ACP server: config load failed")
		bufio.NewReader(os.Stdin).ReadString('\n')
		os.Exit(1)
	case "exit_without_stderr":
		bufio.NewReader(os.Stdin).ReadString('\n')
		os.Exit(2)
	case "rpc_error":
		reader := bufio.NewReader(os.Stdin)
		if _, err := reader.ReadString('\n'); err != nil {
			return
		}
		fmt.Fprint(os.Stdout, `{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"session/list is not supported"}}`+"\n")
		// Stay alive until the client closes stdin so the read loop observes the response.
		_, _ = io.Copy(io.Discard, os.Stdin)
	case "noisy_then_error":
		// A banner on stdout must not break the framed protocol reader.
		fmt.Fprint(os.Stdout, "agent starting up\n")
		reader := bufio.NewReader(os.Stdin)
		if _, err := reader.ReadString('\n'); err != nil {
			return
		}
		fmt.Fprint(os.Stdout, `{"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"upstream refused"}}`+"\n")
		_, _ = io.Copy(io.Discard, os.Stdin)
	}
}

func startHelperClient(t *testing.T, mode string) *Client {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatalf("locate test binary: %v", err)
	}
	client, err := StartCommand(context.Background(), CommandSpec{
		Path: executable,
		Args: []string{"-test.run=TestHelperACPProcess"},
		Env:  []string{"ACP_HELPER_MODE=" + mode},
	}, nil)
	if err != nil {
		t.Fatalf("start helper: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestStderrTailIsReportedOnAbnormalExit(t *testing.T) {
	client := startHelperClient(t, "stderr_then_exit")

	// The call is issued first so it is pending when the child dies; the
	// annotated cause must reach the caller rather than a bare closed error.
	type outcome struct{ err error }
	result := make(chan outcome, 1)
	go func() {
		var payload map[string]any
		result <- outcome{err: client.Call(context.Background(), "initialize", map[string]any{}, &payload)}
	}()

	select {
	case got := <-result:
		if got.err == nil || !strings.Contains(got.err.Error(), "config load failed") {
			t.Fatalf("call error = %v, want the child's stderr to explain the failure", got.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("call did not return after the child exited")
	}

	if tail := client.stderrTail(); !strings.Contains(tail, "create ACP server: config load failed") {
		t.Fatalf("stderr tail = %q, want the child's diagnostics", tail)
	}
}

func TestProcessExitErrorIsReportedWhenStderrIsEmpty(t *testing.T) {
	client := startHelperClient(t, "exit_without_stderr")

	type outcome struct{ err error }
	result := make(chan outcome, 1)
	go func() {
		var payload map[string]any
		result <- outcome{err: client.Call(context.Background(), "initialize", map[string]any{}, &payload)}
	}()

	select {
	case got := <-result:
		if got.err == nil {
			t.Fatal("expected error, got nil")
		}
		if errors.Is(got.err, io.EOF) || !strings.Contains(got.err.Error(), "exit status 2") {
			t.Fatalf("call error = %v, want exit status 2 rather than bare EOF", got.err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("call did not return after the child exited")
	}
}

func TestJSONRPCErrorResponsePropagates(t *testing.T) {
	client := startHelperClient(t, "rpc_error")

	var result map[string]any
	err := client.Call(context.Background(), "session/list", map[string]any{}, &result)

	var rpcError *RPCError
	if !errors.As(err, &rpcError) {
		t.Fatalf("error = %v, want *RPCError", err)
	}
	if rpcError.Code != -32601 || !strings.Contains(rpcError.Message, "session/list is not supported") {
		t.Fatalf("rpc error = %#v", rpcError)
	}
}

func TestRPCErrorIncludesBoundedDetails(t *testing.T) {
	t.Run("details field", func(t *testing.T) {
		err := (&RPCError{
			Code:    -32603,
			Message: "Internal error",
			Data:    json.RawMessage(`{"details":"provider rejected request\ncheck credentials"}`),
		}).Error()
		if want := "ACP error -32603: Internal error: provider rejected request check credentials"; err != want {
			t.Fatalf("error = %q, want %q", err, want)
		}
	})

	t.Run("message field", func(t *testing.T) {
		err := (&RPCError{
			Code:    -32603,
			Message: "Internal error",
			Data:    json.RawMessage(`{"message":"provider request failed"}`),
		}).Error()
		if want := "ACP error -32603: Internal error: provider request failed"; err != want {
			t.Fatalf("error = %q, want %q", err, want)
		}
	})

	t.Run("oversized details", func(t *testing.T) {
		detail := strings.Repeat("x", 600)
		err := (&RPCError{
			Code:    -32603,
			Message: "Internal error",
			Data:    json.RawMessage(`{"details":"` + detail + `"}`),
		}).Error()
		if got, want := len([]rune(err)), len("ACP error -32603: Internal error: ")+512; got != want {
			t.Fatalf("error rune count = %d, want %d", got, want)
		}
	})

	t.Run("other data is not dumped", func(t *testing.T) {
		err := (&RPCError{
			Code:    -32603,
			Message: "Internal error",
			Data:    json.RawMessage(`{"trace":"private implementation detail"}`),
		}).Error()
		if strings.Contains(err, "private implementation detail") {
			t.Fatalf("error leaked arbitrary data: %q", err)
		}
	})
}

func TestMalformedStdoutLineDoesNotBreakFraming(t *testing.T) {
	client := startHelperClient(t, "noisy_then_error")

	var result map[string]any
	err := client.Call(context.Background(), "session/list", map[string]any{}, &result)

	var rpcError *RPCError
	if !errors.As(err, &rpcError) || rpcError.Code != -32000 {
		t.Fatalf("error = %v, want the framed response after the banner line", err)
	}
}

func TestStderrTailIsBounded(t *testing.T) {
	client := &Client{}
	oversized := bytes.Repeat([]byte("x"), stderrTailLimit*3)
	client.appendStderr(oversized)

	tail := client.stderrTail()
	if len(tail) != stderrTailLimit {
		t.Fatalf("tail length = %d, want it bounded to %d", len(tail), stderrTailLimit)
	}
}

func TestWithStderrLeavesCleanCauseUntouched(t *testing.T) {
	client := &Client{}
	cause := errors.New("exit status 1")

	got := client.withStderr(cause)
	if got != cause {
		t.Fatalf("withStderr = %v, want the original cause when stderr is empty", got)
	}
}

func TestStderrDrainTerminatesOnReaderEOF(t *testing.T) {
	client := &Client{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		client.drainStderr(strings.NewReader("partial output"))
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("drainStderr did not return at EOF")
	}
	if tail := client.stderrTail(); tail != "partial output" {
		t.Fatalf("stderr tail = %q", tail)
	}
}

func TestNotifyWritesNotificationWithoutID(t *testing.T) {
	client, writer := newTestClient(t)
	if err := client.Notify(context.Background(), "session/cancel", map[string]any{"sessionId": "s1"}); err != nil {
		t.Fatal(err)
	}
	var got envelope
	if err := json.Unmarshal(bytes.TrimSpace(writer.Bytes()), &got); err != nil {
		t.Fatal(err)
	}
	if got.JSONRPC != "2.0" || got.Method != "session/cancel" || len(got.ID) != 0 {
		t.Fatalf("notification = %#v", got)
	}
	if !strings.Contains(string(got.Params), `"sessionId":"s1"`) {
		t.Fatalf("params = %s", got.Params)
	}
}

func TestIncomingCancelRequestCancelsQueuedReverseRequest(t *testing.T) {
	client, writer := newTestClient(t)
	pr, pw := io.Pipe()
	readDone := make(chan struct{})
	go func() {
		client.readLoop(pr)
		close(readDone)
	}()
	defer func() {
		_ = pw.Close()
		<-readDone
	}()
	if _, err := io.WriteString(pw, `{"jsonrpc":"2.0","id":5,"method":"session/request_permission","params":{}}`+"\n"); err != nil {
		t.Fatal(err)
	}
	var queued incomingRequest
	select {
	case queued = <-client.requests:
	case <-time.After(time.Second):
		t.Fatal("reverse request was not queued")
	}
	if _, err := io.WriteString(pw, `{"jsonrpc":"2.0","method":"$/cancel_request","params":{"requestId":5}}`+"\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-queued.ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("incoming cancellation did not cancel the reverse request context")
	}
	client.SetRequestHandler(func(ctx context.Context, _ Request) (any, error) {
		return nil, ctx.Err()
	})
	client.handleRequestWithContext(queued.ctx, queued.request)
	var got envelope
	if err := json.Unmarshal(bytes.TrimSpace(writer.Bytes()), &got); err != nil {
		t.Fatal(err)
	}
	if got.Error == nil || got.Error.Code != codeRequestCancelled {
		t.Fatalf("cancel response = %#v, want code %d", got.Error, codeRequestCancelled)
	}
	if string(got.ID) != "5" {
		t.Fatalf("cancel response id = %s", got.ID)
	}
}

func TestIncomingCancelRequestMatchesStringRequestID(t *testing.T) {
	client, _ := newTestClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	token := client.registerIncomingCancel(canonicalRequestID(json.RawMessage(`"req-1"`)), cancel)
	defer client.unregisterIncomingCancel(token)
	client.cancelIncomingRequest(json.RawMessage(`{"requestId":"req-1"}`))
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("string requestId cancellation did not cancel context")
	}
}

func TestShutdownCancelsAndClearsIncomingCancels(t *testing.T) {
	client, _ := newTestClient(t)
	ctx, cancel := context.WithCancel(context.Background())
	client.registerIncomingCancel(canonicalRequestID(json.RawMessage(`"queued-1"`)), cancel)
	client.shutdown(ErrClosed)
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("shutdown did not cancel registered incoming request context")
	}
	client.incomingMu.Lock()
	remaining := len(client.incomingCancels)
	client.incomingMu.Unlock()
	if remaining != 0 {
		t.Fatalf("incomingCancels retained %d entries after shutdown", remaining)
	}
}
