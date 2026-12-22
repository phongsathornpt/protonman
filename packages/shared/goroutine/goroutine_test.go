package goroutine

import (
	"sync"
	"testing"
)

func TestRecoverInvokesOnPanic(t *testing.T) {
	var got any
	func() {
		defer Recover("unit-test", func(v any) {
			got = v
		})
		panic("boom")
	}()
	if got != "boom" {
		t.Fatalf("onPanic got %v, want %q", got, "boom")
	}
}

func TestRecoverNoPanicDoesNotInvokeCallback(t *testing.T) {
	called := false
	func() {
		defer Recover("unit-test", func(any) {
			called = true
		})
	}()
	if called {
		t.Fatal("onPanic must not run when there is no panic")
	}
}

func TestGoRecoversPanicAndCompletes(t *testing.T) {
	var (
		wg  sync.WaitGroup
		got any
	)
	wg.Add(1)
	Go("worker-panic", func(v any) {
		got = v
		wg.Done()
	}, func() {
		panic("worker-boom")
	})
	wg.Wait()
	if got != "worker-boom" {
		t.Fatalf("onPanic got %v, want %q", got, "worker-boom")
	}
}

func TestGoNormalExecution(t *testing.T) {
	var (
		wg  sync.WaitGroup
		ran bool
	)
	wg.Add(1)
	Go("worker-ok", nil, func() {
		ran = true
		wg.Done()
	})
	wg.Wait()
	if !ran {
		t.Fatal("worker did not execute")
	}
}
