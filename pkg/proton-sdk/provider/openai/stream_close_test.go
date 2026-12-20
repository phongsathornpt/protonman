package openai

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	domain "github.com/phongsathornpt/protonman/pkg/proton-sdk/domain"
	sdktestutil "github.com/phongsathornpt/protonman/pkg/proton-sdk/internal/testutil"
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
