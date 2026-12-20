package acp

import (
	"errors"
	"sync"
)

// waiterBroker manages concurrent request-ID-keyed response waiters across
// permission, question, and reverse JSON-RPC flows.
type waiterBroker[W any] struct {
	mu          sync.Mutex
	waiters     map[uint64]W
	closed      bool
	closedError string
	nextID      func() uint64
	onClose     func(waiter W, err error)
}

func newWaiterBroker[W any](closedError string, nextID func() uint64, onClose func(W, error)) *waiterBroker[W] {
	return &waiterBroker[W]{
		waiters:     make(map[uint64]W),
		closedError: closedError,
		nextID:      nextID,
		onClose:     onClose,
	}
}

func (b *waiterBroker[W]) register(makeWaiter func() W) (uint64, W, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var zero W
	if b.closed {
		return 0, zero, errors.New(b.closedError)
	}
	id := b.nextID()
	waiter := makeWaiter()
	b.waiters[id] = waiter
	return id, waiter, nil
}

func (b *waiterBroker[W]) unregister(id uint64) {
	b.mu.Lock()
	delete(b.waiters, id)
	b.mu.Unlock()
}

func (b *waiterBroker[W]) hasWaiter(id uint64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, ok := b.waiters[id]
	return ok
}

func (b *waiterBroker[W]) take(id uint64) (W, bool) {
	b.mu.Lock()
	waiter, ok := b.waiters[id]
	if ok {
		delete(b.waiters, id)
	}
	b.mu.Unlock()
	return waiter, ok
}

func (b *waiterBroker[W]) close(message string) {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	waiters := b.waiters
	b.waiters = make(map[uint64]W)
	b.mu.Unlock()
	if b.onClose == nil {
		return
	}
	err := errors.New(message)
	for _, waiter := range waiters {
		b.onClose(waiter, err)
	}
}
