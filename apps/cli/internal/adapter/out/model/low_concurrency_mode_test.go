package model

import (
	"context"
	"errors"
	"io"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/base/runtimepolicy"
	domain "github.com/phongsathornpt/protonman/packages/proton-sdk/domain"
	port "github.com/phongsathornpt/protonman/packages/proton-sdk/port"
)

type lowConcurrencyBlockingModel struct {
	mu      sync.Mutex
	active  int
	maxSeen int
	started chan *lowConcurrencyBlockingStream
}

func (*lowConcurrencyBlockingModel) Provider() string { return DefaultOpenCodeName }
func (*lowConcurrencyBlockingModel) ModelID() string  { return "test-free" }
func (*lowConcurrencyBlockingModel) Capabilities() domain.ModelCapabilities {
	return domain.ModelCapabilities{Streaming: true}
}
func (m *lowConcurrencyBlockingModel) Stream(context.Context, domain.Request) (port.Stream, error) {
	stream := &lowConcurrencyBlockingStream{owner: m, done: make(chan struct{})}
	m.mu.Lock()
	m.active++
	if m.active > m.maxSeen {
		m.maxSeen = m.active
	}
	m.mu.Unlock()
	m.started <- stream
	return stream, nil
}

type lowConcurrencyBlockingStream struct {
	owner *lowConcurrencyBlockingModel
	done  chan struct{}
	once  sync.Once
}

func (s *lowConcurrencyBlockingStream) Next(ctx context.Context) (domain.Event, error) {
	select {
	case <-s.done:
		return domain.Event{Kind: domain.EventFinish, FinishReason: domain.FinishStop}, nil
	case <-ctx.Done():
		return domain.Event{}, ctx.Err()
	}
}
func (s *lowConcurrencyBlockingStream) Close() error {
	s.once.Do(func() {
		s.owner.mu.Lock()
		s.owner.active--
		s.owner.mu.Unlock()
		close(s.done)
	})
	return nil
}

func testLowConcurrencyPolicy() runtimepolicy.LowConcurrencyPolicy {
	return runtimepolicy.LowConcurrencyPolicy{
		InitialInterval: time.Millisecond,
		MinInterval:     time.Millisecond,
		MaxInterval:     50 * time.Millisecond,
		QueueCapacity:   1,
		MinConcurrency:  1,
		MaxConcurrency:  2,
		HealthySamples:  100,
		PromoteQueue:    1,
		RecoveryPercent: 95,
		BackoffPercent:  200,
	}
}

func TestLowConcurrencyModeStartsAtOneConcurrentGeneration(t *testing.T) {
	base := &lowConcurrencyBlockingModel{started: make(chan *lowConcurrencyBlockingStream, 2)}
	policy := testLowConcurrencyPolicy()
	policy.QueueCapacity = 2
	controller := newLowConcurrencyController("test", policy)
	model := &lowConcurrencyModel{base: base, controller: controller}
	streams := make(chan port.Stream, 2)

	for range 2 {
		go func() {
			stream, err := model.Stream(context.Background(), domain.Request{})
			if err != nil {
				t.Errorf("Stream: %v", err)
				return
			}
			streams <- stream
		}()
	}

	first := <-streams
	select {
	case <-streams:
		t.Fatal("second generation started before first released its slot")
	case <-time.After(15 * time.Millisecond):
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second := <-streams
	_ = second.Close()

	base.mu.Lock()
	maxSeen := base.maxSeen
	base.mu.Unlock()
	if maxSeen != 1 {
		t.Fatalf("max concurrent generations = %d, want 1", maxSeen)
	}
}

func TestLowConcurrencyModeBoundsWaitingQueue(t *testing.T) {
	base := &lowConcurrencyBlockingModel{started: make(chan *lowConcurrencyBlockingStream, 2)}
	controller := newLowConcurrencyController("test", testLowConcurrencyPolicy())
	model := &lowConcurrencyModel{base: base, controller: controller}
	first, err := model.Stream(context.Background(), domain.Request{})
	if err != nil {
		t.Fatal(err)
	}

	secondDone := make(chan error, 1)
	go func() {
		stream, streamErr := model.Stream(context.Background(), domain.Request{})
		if streamErr == nil {
			_ = stream.Close()
		}
		secondDone <- streamErr
	}()
	deadline := time.Now().Add(100 * time.Millisecond)
	for len(controller.admission) != 1 {
		if time.Now().After(deadline) {
			t.Fatal("second request did not enter the bounded queue")
		}
		time.Sleep(time.Millisecond)
	}

	_, err = model.Stream(context.Background(), domain.Request{})
	var providerErr *domain.ProviderError
	if !errors.As(err, &providerErr) || providerErr.Code != "low_concurrency_queue_full" || providerErr.Retryable {
		t.Fatalf("queue-full error = %#v", err)
	}
	_ = first.Close()
	if err := <-secondDone; err != nil {
		t.Fatalf("queued request failed: %v", err)
	}
}

type lowConcurrencySequenceModel struct {
	mu     sync.Mutex
	starts []time.Time
	errors []error
}

func (*lowConcurrencySequenceModel) Provider() string { return DefaultOpenCodeName }
func (*lowConcurrencySequenceModel) ModelID() string  { return "test-free" }
func (*lowConcurrencySequenceModel) Capabilities() domain.ModelCapabilities {
	return domain.ModelCapabilities{Streaming: true}
}
func (m *lowConcurrencySequenceModel) Stream(context.Context, domain.Request) (port.Stream, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.starts = append(m.starts, time.Now())
	if len(m.errors) > 0 {
		err := m.errors[0]
		m.errors = m.errors[1:]
		if err != nil {
			return nil, err
		}
	}
	return &emptyRetryTestStream{err: io.EOF}, nil
}

func TestLowConcurrencyModeBacksOffAfterRateLimit(t *testing.T) {
	policy := testLowConcurrencyPolicy()
	policy.InitialInterval = 5 * time.Millisecond
	policy.MinInterval = 5 * time.Millisecond
	policy.MaxInterval = 40 * time.Millisecond
	policy.BackoffPercent = 200
	base := &lowConcurrencySequenceModel{errors: []error{
		domain.NewProviderError(DefaultOpenCodeName, 429, "rate_limit", "slow down"), nil,
	}}
	model := &lowConcurrencyModel{base: base, controller: newLowConcurrencyController("test", policy)}

	if _, err := model.Stream(context.Background(), domain.Request{}); err == nil {
		t.Fatal("first request should be rate limited")
	}
	stream, err := model.Stream(context.Background(), domain.Request{})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = stream.Next(context.Background())
	_ = stream.Close()

	base.mu.Lock()
	starts := append([]time.Time(nil), base.starts...)
	base.mu.Unlock()
	if len(starts) != 2 {
		t.Fatalf("starts = %d, want 2", len(starts))
	}
	if gap := starts[1].Sub(starts[0]); gap < 9*time.Millisecond {
		t.Fatalf("post-rate-limit gap = %v, want about 10ms or more", gap)
	}
}

func TestLowConcurrencyControllerRetiresWhenLastOwnerReleases(t *testing.T) {
	route := "test|lifecycle|" + t.Name()
	first := lowConcurrencyControllerFor("test", route, testLowConcurrencyPolicy())
	second := lowConcurrencyControllerFor("test", route, testLowConcurrencyPolicy())
	if first != second {
		t.Fatal("same route did not share one controller")
	}

	releaseLowConcurrencyController(first)
	lowConcurrencyControllers.Lock()
	stillMapped := lowConcurrencyControllers.byRoute[route] == first
	lowConcurrencyControllers.Unlock()
	if !stillMapped {
		t.Fatal("controller retired while another wrapper still owned it")
	}

	releaseLowConcurrencyController(second)
	lowConcurrencyControllers.Lock()
	_, mapped := lowConcurrencyControllers.byRoute[route]
	lowConcurrencyControllers.Unlock()
	if mapped {
		t.Fatal("released controller remained in the route map")
	}
	select {
	case <-first.stopped:
	case <-time.After(time.Second):
		t.Fatal("released controller goroutine did not exit")
	}
}

func TestLowConcurrencyControllerRetiresAfterActiveStreamCompletes(t *testing.T) {
	base := &lowConcurrencyBlockingModel{started: make(chan *lowConcurrencyBlockingStream, 1)}
	controller := lowConcurrencyControllerFor("test", "test|active|"+t.Name(), testLowConcurrencyPolicy())
	model := &lowConcurrencyModel{base: base, controller: controller}
	stream, err := model.Stream(context.Background(), domain.Request{})
	if err != nil {
		t.Fatal(err)
	}
	releaseLowConcurrencyController(controller)
	select {
	case <-controller.stopped:
		t.Fatal("controller exited while a stream was still active")
	case <-time.After(15 * time.Millisecond):
	}
	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-controller.stopped:
	case <-time.After(time.Second):
		t.Fatal("controller goroutine did not exit after active stream finished")
	}
}

func TestLowConcurrencyWrapperCleanupRetiresUnreferencedController(t *testing.T) {
	route := "test|wrapper-cleanup|" + t.Name()
	controller := func() *lowConcurrencyController {
		model := withLowConcurrencyMode(&lowConcurrencySequenceModel{}, "test", route, testLowConcurrencyPolicy())
		return model.(*lowConcurrencyModel).controller
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		runtime.GC()
		lowConcurrencyControllers.Lock()
		_, mapped := lowConcurrencyControllers.byRoute[route]
		lowConcurrencyControllers.Unlock()
		if !mapped {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("garbage-collected wrapper did not retire its controller route")
		}
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case <-controller.stopped:
	case <-time.After(time.Second):
		t.Fatal("cleanup did not stop the controller goroutine")
	}
}

func TestPruneLowConcurrencyRequestsRemovesCanceledEntriesAnywhere(t *testing.T) {
	admission := make(chan struct{}, 3)
	for range 3 {
		admission <- struct{}{}
	}
	liveA, cancelA := context.WithCancel(context.Background())
	defer cancelA()
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	liveB, cancelB := context.WithCancel(context.Background())
	defer cancelB()
	pending := []*lowConcurrencyRequest{
		{ctx: liveA, grant: make(chan struct{})},
		{ctx: canceled, grant: make(chan struct{})},
		{ctx: liveB, grant: make(chan struct{})},
	}
	got := pruneLowConcurrencyRequests(pending, admission)
	if len(got) != 2 || got[0].ctx != liveA || got[1].ctx != liveB {
		t.Fatalf("pruned requests = %#v, want both live entries in order", got)
	}
	if len(admission) != 2 {
		t.Fatalf("admission tokens = %d, want 2 after canceled entry release", len(admission))
	}
}

func TestLowConcurrencyModeHonorsRetryAfterBeyondPacingMax(t *testing.T) {
	policy := testLowConcurrencyPolicy()
	policy.InitialInterval = 5 * time.Millisecond
	policy.MinInterval = 5 * time.Millisecond
	policy.MaxInterval = 10 * time.Millisecond
	providerErr := domain.NewProviderError(DefaultOpenCodeName, 429, "rate_limit", "slow down")
	providerErr.RateLimit = &domain.RateLimitInfo{RetryAfter: 35 * time.Millisecond}
	base := &lowConcurrencySequenceModel{errors: []error{providerErr, nil}}
	model := &lowConcurrencyModel{base: base, controller: newLowConcurrencyController("test", policy)}

	if _, err := model.Stream(context.Background(), domain.Request{}); err == nil {
		t.Fatal("first request should be rate limited")
	}
	stream, err := model.Stream(context.Background(), domain.Request{})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = stream.Next(context.Background())
	_ = stream.Close()

	base.mu.Lock()
	starts := append([]time.Time(nil), base.starts...)
	base.mu.Unlock()
	if len(starts) != 2 {
		t.Fatalf("starts = %d, want 2", len(starts))
	}
	if gap := starts[1].Sub(starts[0]); gap < 30*time.Millisecond {
		t.Fatalf("post-rate-limit gap = %v, want shared Retry-After cooldown", gap)
	}
}
