//go:build desktop_wails

package controller

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/preferences"
	"github.com/phongsathornpt/protonman/apps/desktop/internal/terminalservice"
)

// prefRepo is a goroutine-safe in-memory preferences repo for async saves.
type prefRepo struct {
	mu    sync.Mutex
	state preferences.DesktopPreferencesState
}

func (r *prefRepo) Load(context.Context) (preferences.DesktopPreferencesState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state, nil
}

func (r *prefRepo) Save(_ context.Context, state preferences.DesktopPreferencesState) error {
	r.mu.Lock()
	r.state = state
	r.mu.Unlock()
	return nil
}

func (r *prefRepo) snapshot() preferences.DesktopPreferencesState {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.state
}

type fakeProc struct {
	r      *io.PipeReader
	w      *io.PipeWriter
	mu     sync.Mutex
	wait   chan int
	once   sync.Once
	closed bool
}

func newFakeProc() *fakeProc {
	r, w := io.Pipe()
	return &fakeProc{r: r, w: w, wait: make(chan int, 1)}
}
func (p *fakeProc) Read(b []byte) (int, error)  { return p.r.Read(b) }
func (p *fakeProc) Write(b []byte) (int, error) { return len(b), nil }
func (p *fakeProc) Resize(int, int) error       { return nil }
func (p *fakeProc) exit()                       { p.once.Do(func() { p.wait <- 0 }) }
func (p *fakeProc) Kill() error                 { p.exit(); return nil }
func (p *fakeProc) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	p.mu.Unlock()
	p.exit()
	_ = p.w.Close()
	return p.r.Close()
}
func (p *fakeProc) Wait() (int, error) { return <-p.wait, nil }
func (p *fakeProc) Command() string    { return "fake-shell" }

type fakeFactory struct{ mu sync.Mutex }

func (f *fakeFactory) StartTerminal(terminalservice.TerminalStartOptions) (terminalservice.TerminalProcess, error) {
	return newFakeProc(), nil
}

func waitForCondition(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func TestControllerRightBarStateSnapshotAndPersistence(t *testing.T) {
	ctrl := newControllerForRightBarTest(t)
	repo := &prefRepo{}
	ctrl.preferences = preferences.NewDesktopPreferences(repo)
	session, _ := SessionByID(ctrl.state, "session-1", "protonman")
	storageKey := SessionStorageKey(ctrl.state, session.Ref())
	state := preferences.DesktopRightBarState{Open: true, WidthDp: 420, ViewMode: "tools", ToolsFilter: "failed", InspectorTab: 2, ExpandedToolIDs: []string{"tool-1"}}
	ctrl.SetRightBarState(session.AgentID, session.ID, state)

	snap := ctrl.Snapshot()
	got, ok := snap.RightBarStates[storageKey]
	if !ok || !got.Open || got.WidthDp != 420 || got.ViewMode != "tools" || got.InspectorTab != 2 {
		t.Fatalf("snapshot right bar state = %+v ok=%v", got, ok)
	}
	waitForCondition(t, func() bool {
		saved := repo.snapshot()
		entry, ok := saved.RightBar[storageKey]
		return ok && entry.Open && entry.WidthDp == 420
	})
}

func TestControllerStartResizeAndCloseTerminal(t *testing.T) {
	ctrl := newControllerForRightBarTest(t)
	svc := terminalservice.NewTerminals(&fakeFactory{}, testControllerTerminalPolicy())
	svc.SetOnChange(ctrl.handleTerminalChange)
	ctrl.userTerminals = svc
	t.Cleanup(func() { svc.CloseAll() })

	ctrl.StartTerminal()
	snap := ctrl.Snapshot()
	if snap.TerminalError != "" || len(snap.Terminals) != 1 || !snap.Terminals[0].Running {
		t.Fatalf("after StartTerminal: error=%q terminals=%+v", snap.TerminalError, snap.Terminals)
	}
	id := snap.Terminals[0].ID
	ctrl.ResizeTerminal(id, 100, 30)
	waitForCondition(t, func() bool {
		list := ctrl.Snapshot().Terminals
		return len(list) == 1 && list[0].Cols == 100 && list[0].Rows == 30
	})
	ctrl.CloseTerminal(id)
	waitForCondition(t, func() bool { return len(ctrl.Snapshot().Terminals) == 0 })
}

func TestControllerStartTerminalRequiresWorkspace(t *testing.T) {
	ctrl := newControllerForRightBarTest(t)
	svc := terminalservice.NewTerminals(&fakeFactory{}, testControllerTerminalPolicy())
	ctrl.userTerminals = svc
	ctrl.mu.Lock()
	ctrl.state.Sessions[0].Workspace = ""
	ctrl.mu.Unlock()
	ctrl.StartTerminal()
	snap := ctrl.Snapshot()
	if len(snap.Terminals) != 0 || snap.TerminalError == "" {
		t.Fatalf("missing workspace did not surface error: terminals=%+v error=%q", snap.Terminals, snap.TerminalError)
	}
}

func TestControllerStartTerminalWithoutService(t *testing.T) {
	ctrl := newControllerForRightBarTest(t)
	ctrl.userTerminals = nil
	ctrl.StartTerminal()
	if ctrl.Snapshot().TerminalError == "" {
		t.Fatal("StartTerminal without service should surface an error")
	}
}

func newControllerForRightBarTest(t *testing.T) *controller {
	t.Helper()
	ctrl := newTestController()
	ctrl.state.Sessions[0].Workspace = t.TempDir()
	return ctrl
}

func testControllerTerminalPolicy() terminalservice.TerminalPolicy {
	return terminalservice.TerminalPolicy{MaxInstances: 8, DefaultCols: 80, DefaultRows: 24, MinCols: 20, MinRows: 4, MaxCols: 400, MaxRows: 160, ScrollbackLines: 200, ReadBufferBytes: 32 * 1024}
}
