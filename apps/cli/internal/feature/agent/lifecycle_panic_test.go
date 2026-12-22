package agent

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/cli/internal/adapter/out/model"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/toolcall"
	"github.com/phongsathornpt/protonman/apps/cli/internal/engine/turn"
)

type panicAfterStartRunner struct{}

func (panicAfterStartRunner) Run(context.Context, []model.Message, turn.Sink) (turn.Result, error) {
	panic("boom after start")
}

func TestRunEntryPanicAfterStartDoesNotDoubleCloseStarted(t *testing.T) {
	coord := NewCoordinator(nil, emptyRegistry{}, nil, nil,
		WithRunnerFactory(func(Profile, *toolcall.Service) (turn.Runner, error) {
			return panicAfterStartRunner{}, nil
		}),
	)
	defer coord.Close()

	handle, err := coord.Spawn(context.Background(), Request{
		SessionID: "sess-panic",
		ParentID:  "turn-panic",
		Profile:   ProfileAgility,
		Task:      "panic after started closes",
	})
	if err != nil {
		t.Fatalf("Spawn() error = %v", err)
	}

	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				_, _ = coord.Get(handle.ID)
				_ = coord.List()
			}
		}
	}()

	waitResult, err := coord.Wait(context.Background(), handle.ID, 2*time.Second)
	close(stop)
	wg.Wait()
	if err != nil {
		t.Fatalf("Wait() error = %v", err)
	}
	if waitResult.State != StateFailed {
		t.Fatalf("Wait().State = %s, want %s", waitResult.State, StateFailed)
	}
	if waitResult.Result == nil || waitResult.Result.Err == nil || !strings.Contains(waitResult.Result.Err.Error(), "panicked") {
		t.Fatalf("Wait().Result = %#v, want panic error", waitResult.Result)
	}
}
