package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
)

type reverseRPCError struct {
	Code    int
	Message string
}

func (e *reverseRPCError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("ACP client error %d: %s", e.Code, e.Message)
}

type reverseResult struct {
	raw json.RawMessage
	err error
}

// reverseBroker manages Agent-initiated JSON-RPC requests and the client
// responses routed back by Serve.
type reverseBroker struct {
	server  *Server
	mu      sync.Mutex
	waiters map[uint64]chan reverseResult
	closed  bool
}

func newReverseBroker(server *Server) *reverseBroker {
	return &reverseBroker{server: server, waiters: make(map[uint64]chan reverseResult)}
}

func (b *reverseBroker) register() (uint64, chan reverseResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return 0, nil, errors.New("ACP reverse request broker is closed")
	}
	id := b.server.nextServerRequestID()
	waiter := make(chan reverseResult, 1)
	b.waiters[id] = waiter
	return id, waiter, nil
}

func (b *reverseBroker) unregister(id uint64) {
	b.mu.Lock()
	delete(b.waiters, id)
	b.mu.Unlock()
}

func (b *reverseBroker) hasWaiter(id uint64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, ok := b.waiters[id]
	return ok
}

func (b *reverseBroker) resolve(id uint64, result reverseResult) {
	b.mu.Lock()
	waiter, ok := b.waiters[id]
	if ok {
		delete(b.waiters, id)
	}
	b.mu.Unlock()
	if ok {
		waiter <- result
	}
}

func (b *reverseBroker) close() {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	waiters := b.waiters
	b.waiters = make(map[uint64]chan reverseResult)
	b.mu.Unlock()
	for _, waiter := range waiters {
		waiter <- reverseResult{err: errors.New("ACP connection closed before the client response arrived")}
	}
}

func (b *reverseBroker) Call(ctx context.Context, method string, params any, result any) error {
	if b == nil || b.server == nil {
		return errors.New("no ACP reverse channel is attached")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	encoded, err := jsonMarshal(params)
	if err != nil {
		return fmt.Errorf("encode %s params: %w", method, err)
	}
	id, waiter, err := b.register()
	if err != nil {
		return err
	}
	defer b.unregister(id)

	b.server.mu.Lock()
	output := b.server.output
	b.server.mu.Unlock()
	if output == nil {
		return errors.New("ACP connection output is unavailable")
	}
	if err := WriteJSON(output, &b.server.writeMu, RPCRequest{
		JSONRPC: "2.0",
		ID:      json.RawMessage(fmt.Sprintf("%d", id)),
		Method:  method,
		Params:  encoded,
	}); err != nil {
		return fmt.Errorf("deliver %s request: %w", method, err)
	}
	select {
	case <-ctx.Done():
		b.server.cancelOutboundRequest(id)
		return ctx.Err()
	case res := <-waiter:
		if res.err != nil {
			return res.err
		}
		if result == nil || len(res.raw) == 0 || string(strings.TrimSpace(string(res.raw))) == "null" {
			return nil
		}
		if err := json.Unmarshal(res.raw, result); err != nil {
			return fmt.Errorf("decode %s result: %w", method, err)
		}
		return nil
	}
}
