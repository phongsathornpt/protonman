package bufutil

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestBoundedBufferKeepHead(t *testing.T) {
	var hits atomic.Int32
	b := NewBoundedBuffer(5, KeepHead, func() { hits.Add(1) })
	if n, err := b.Write([]byte("abc")); err != nil || n != 3 {
		t.Fatalf("Write(abc) = %d, %v", n, err)
	}
	if n, err := b.Write([]byte("defg")); err != nil || n != 4 {
		t.Fatalf("Write(defg) = %d, %v", n, err)
	}
	if n, err := b.Write([]byte("hi")); err != nil || n != 2 {
		t.Fatalf("Write(hi) = %d, %v", n, err)
	}
	if got := b.String(); got != "abcde" {
		t.Fatalf("String() = %q, want abcde", got)
	}
	if !b.Truncated() {
		t.Fatal("expected Truncated() = true")
	}
	if hits.Load() != 1 {
		t.Fatalf("onLimit called %d times, want 1", hits.Load())
	}
	if b.BytesSeen() != 9 {
		t.Fatalf("BytesSeen() = %d, want 9", b.BytesSeen())
	}
}

func TestBoundedBufferKeepTail(t *testing.T) {
	var hits atomic.Int32
	b := NewBoundedBuffer(5, KeepTail, func() { hits.Add(1) })
	_, _ = b.Write([]byte("abc"))
	_, _ = b.Write([]byte("defg"))
	if got := b.String(); got != "cdefg" {
		t.Fatalf("String() = %q, want cdefg", got)
	}
	if !b.Truncated() || hits.Load() != 1 {
		t.Fatalf("truncated=%v hits=%d, want true, 1", b.Truncated(), hits.Load())
	}
}

func TestBoundedBufferUnboundedWhenNonPositive(t *testing.T) {
	b := NewBoundedBuffer(0, KeepHead, nil)
	_, _ = b.Write([]byte("hello world"))
	if b.Truncated() || b.String() != "hello world" {
		t.Fatalf("unbounded buffer got truncated=%v str=%q", b.Truncated(), b.String())
	}
}

func TestBoundedBufferConcurrentWrites(t *testing.T) {
	b := NewBoundedBuffer(32, KeepTail, nil)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				_, _ = b.Write([]byte("0123456789"))
			}
		}()
	}
	wg.Wait()
	if b.BytesSeen() != 4000 {
		t.Fatalf("BytesSeen() = %d, want 4000", b.BytesSeen())
	}
	if len(b.String()) != 32 {
		t.Fatalf("len = %d, want 32", len(b.String()))
	}
}
