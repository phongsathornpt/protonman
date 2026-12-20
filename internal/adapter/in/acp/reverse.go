package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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
	server *Server
	inner  *waiterBroker[chan reverseResult]
}

func newReverseBroker(server *Server) *reverseBroker {
	return &reverseBroker{
		server: server,
		inner: newWaiterBroker[chan reverseResult](
			"ACP reverse request broker is closed",
			server.nextServerRequestID,
			func(ch chan reverseResult, err error) { ch <- reverseResult{err: err} },
		),
	}
}

func (b *reverseBroker) register() (uint64, chan reverseResult, error) {
	return b.inner.register(func() chan reverseResult { return make(chan reverseResult, 1) })
}

func (b *reverseBroker) unregister(id uint64) { b.inner.unregister(id) }

func (b *reverseBroker) hasWaiter(id uint64) bool { return b.inner.hasWaiter(id) }

func (b *reverseBroker) resolve(id uint64, result reverseResult) {
	if waiter, ok := b.inner.take(id); ok {
		waiter <- result
	}
}

func (b *reverseBroker) close() {
	b.inner.close("ACP connection closed before the client response arrived")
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
