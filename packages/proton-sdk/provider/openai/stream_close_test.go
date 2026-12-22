package openai

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	domain "github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	"github.com/phongsathornpt/protonman/packages/proton-sdk/internal/providerutil"
	sdktestutil "github.com/phongsathornpt/protonman/packages/proton-sdk/internal/testutil"
)

// TestStreamCloseIsIdempotent verifies repeated Close calls close the
// underlying body once and return the same result.
func TestStreamCloseIsIdempotent(t *testing.T) {
	calls := atomic.Int32{}
	body := &sdktestutil.CountCloseReadCloser{Reader: strings.NewReader(""), OnClose: func() { calls.Add(1) }}
	stream := newStream(body, domain.ProviderMetadata{}, false, "openai")
	if err := stream.Close(); err != nil {
		t.Fatalf("first Close() error = %v", err)
	}
	if err := stream.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("underlying Close calls = %d, want 1", got)
	}
}

// TestStreamCloseReturnsFirstError verifies the first close error wins over
// later calls.
func TestStreamCloseReturnsFirstError(t *testing.T) {
	want := errors.New("close failed")
	body := &sdktestutil.CountCloseReadCloser{Reader: strings.NewReader(""), Err: want}
	stream := newStream(body, domain.ProviderMetadata{}, false, "openai")
	if err := stream.Close(); !errors.Is(err, want) {
		t.Fatalf("first Close() = %v, want %v", err, want)
	}
	if err := stream.Close(); !errors.Is(err, want) {
		t.Fatalf("second Close() = %v, want %v", err, want)
	}
}

func TestStreamNextUnblocksOnContextCancel(t *testing.T) {
	pr, pw := io.Pipe()
	defer pw.Close()
	s := newStream(pr, domain.ProviderMetadata{}, false, "openai")
	defer s.Close()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(25 * time.Millisecond)
		cancel()
	}()

	done := make(chan error, 1)
	go func() {
		_, err := s.Next(ctx)
		done <- err
	}()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Next() error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Next() did not unblock on context cancellation")
	}
}

func TestStreamNextRejectsOversizedLine(t *testing.T) {
	oversized := strings.NewReader(strings.Repeat("a", providerutil.MaxSSELineBytes+1024))
	s := newStream(io.NopCloser(oversized), domain.ProviderMetadata{}, false, "openai")
	defer s.Close()

	if _, err := s.Next(context.Background()); !errors.Is(err, providerutil.ErrSSELineTooLong) {
		t.Fatalf("Next() error = %v, want ErrSSELineTooLong", err)
	}
}
