package terminalservice

import (
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testTerminalPolicy() TerminalPolicy {
	return TerminalPolicy{
		MaxInstances: 8, DefaultCols: 80, DefaultRows: 24,
		MinCols: 20, MinRows: 4, MaxCols: 400, MaxRows: 160,
		ScrollbackLines: 200, ReadBufferBytes: 32 * 1024,
	}
}

type fakeTerminalProcess struct {
	outR *io.PipeReader
	outW *io.PipeWriter

	mu      sync.Mutex
	written []byte
	resizes [][2]int
	killed  bool
	closed  bool
	wait    chan int
	once    sync.Once
}

func newFakeTerminalProcess() *fakeTerminalProcess {
	r, w := io.Pipe()
	return &fakeTerminalProcess{outR: r, outW: w, wait: make(chan int, 1)}
}

func (p *fakeTerminalProcess) Read(buf []byte) (int, error) { return p.outR.Read(buf) }

func (p *fakeTerminalProcess) Write(data []byte) (int, error) {
	p.mu.Lock()
	p.written = append(p.written, data...)
	p.mu.Unlock()
	return len(data), nil
}

func (p *fakeTerminalProcess) Resize(cols, rows int) error {
	p.mu.Lock()
	p.resizes = append(p.resizes, [2]int{cols, rows})
	p.mu.Unlock()
	return nil
}

func (p *fakeTerminalProcess) exit(code int) {
	p.once.Do(func() { p.wait <- code })
}

func (p *fakeTerminalProcess) Kill() error {
	p.mu.Lock()
	p.killed = true
	p.mu.Unlock()
	p.exit(0)
	return nil
}

func (p *fakeTerminalProcess) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	p.mu.Unlock()
	p.exit(0)
	_ = p.outR.Close()
	_ = p.outW.Close()
	return nil
}

func (p *fakeTerminalProcess) Wait() (int, error) { return <-p.wait, nil }

func (p *fakeTerminalProcess) Command() string { return "test-shell" }

type fakeTerminalFactory struct {
	mu        sync.Mutex
	processes []*fakeTerminalProcess
	err       error
	options   []TerminalStartOptions
}

func (f *fakeTerminalFactory) StartTerminal(options TerminalStartOptions) (TerminalProcess, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.options = append(f.options, options)
	if f.err != nil {
		return nil, f.err
	}
	proc := newFakeTerminalProcess()
	f.processes = append(f.processes, proc)
	return proc, nil
}

func (f *fakeTerminalFactory) last() *fakeTerminalProcess {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.processes) == 0 {
		return nil
	}
	return f.processes[len(f.processes)-1]
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition was not met before timeout")
}

func TestTerminalsLifecycleOutputInputResizeAndIsolation(t *testing.T) {
	factory := &fakeTerminalFactory{}
	service := NewTerminals(factory, testTerminalPolicy())
	changes := make(chan struct{}, 64)
	service.SetOnChange(func() {
		select {
		case changes <- struct{}{}:
		default:
		}
	})
	snap, err := service.Start("session-a", "/workspace", "", 80, 24)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if snap.ID == "" || !snap.Running || snap.Command != "test-shell" {
		t.Fatalf("snapshot = %+v", snap)
	}
	proc := factory.last()
	if _, err := proc.outW.Write([]byte("prompt$ ")); err != nil {
		t.Fatalf("write output: %v", err)
	}
	waitFor(t, func() bool {
		list := service.Snapshot("session-a")
		return len(list) == 1 && len(list[0].Screen.Viewport) > 0 && list[0].Screen.Viewport[0][0].Text == "p"
	})
	if err := service.Write(snap.ID, []byte("ls\r")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	proc.mu.Lock()
	written := string(proc.written)
	proc.mu.Unlock()
	if written != "ls\r" {
		t.Fatalf("written input = %q", written)
	}
	if err := service.Resize(snap.ID, 100, 30); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	waitFor(t, func() bool {
		list := service.Snapshot("session-a")
		return len(list) == 1 && list[0].Cols == 100 && list[0].Rows == 30
	})
	if len(service.Snapshot("session-b")) != 0 {
		t.Fatal("terminal leaked into another session")
	}
	if _, err := service.Start("session-b", "/workspace-b", "", 0, 0); err != nil {
		t.Fatalf("Start second: %v", err)
	}
	service.CloseSession("session-a")
	if len(service.Snapshot("session-a")) != 0 || len(service.Snapshot("session-b")) != 1 {
		t.Fatalf("CloseSession isolation failed: a=%d b=%d", len(service.Snapshot("session-a")), len(service.Snapshot("session-b")))
	}
	service.CloseAll()
	if len(service.Snapshot("session-b")) != 0 {
		t.Fatal("CloseAll did not remove terminals")
	}
	if _, err := service.Start("session-b", "/workspace-b", "", 0, 0); !errors.Is(err, ErrTerminalClosed) {
		t.Fatalf("Start after CloseAll = %v, want ErrTerminalClosed", err)
	}
}

func TestTerminalsKillRetainsExitStatusAndLimit(t *testing.T) {
	factory := &fakeTerminalFactory{}
	service := NewTerminals(factory, testTerminalPolicy())
	first, err := service.Start("s", "/workspace", "", 0, 0)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := service.Kill(first.ID); err != nil {
		t.Fatalf("Kill: %v", err)
	}
	waitFor(t, func() bool {
		list := service.Snapshot("s")
		return len(list) == 1 && !list[0].Running && list[0].HasExitCode
	})
	if factory.last() == nil || !factory.last().killed {
		t.Fatal("Kill did not delegate to the process")
	}
	if err := service.Close(first.ID); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if len(service.Snapshot("s")) != 0 {
		t.Fatal("Close did not remove terminal")
	}

	// Start errors surface to the caller without leaking an entry.
	factory.err = errors.New("boom")
	if _, err := service.Start("s", "/workspace", "", 0, 0); err == nil {
		t.Fatal("Start should propagate factory error")
	}
	if len(service.Snapshot("s")) != 0 {
		t.Fatal("failed Start left a terminal entry")
	}
}

func TestTerminalsReleasesProcessResourcesOnExit(t *testing.T) {
	factory := &fakeTerminalFactory{}
	service := NewTerminals(factory, testTerminalPolicy())
	snap, err := service.Start("s", "/workspace", "", 0, 0)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	proc := factory.last()
	proc.exit(7)
	waitFor(t, func() bool {
		list := service.Snapshot("s")
		return len(list) == 1 && !list[0].Running && list[0].HasExitCode && list[0].ExitCode == 7
	})
	// Simulate PTY EOF after the shell exits; the read loop must close the
	// process resources even though the retained terminal stays listed.
	_ = proc.outW.Close()
	waitFor(t, func() bool {
		proc.mu.Lock()
		defer proc.mu.Unlock()
		return proc.closed
	})
	// Killing an already exited terminal must not signal a potentially reused
	// process id.
	if err := service.Kill(snap.ID); err != nil {
		t.Fatalf("Kill after exit: %v", err)
	}
	proc.mu.Lock()
	killed := proc.killed
	proc.mu.Unlock()
	if killed {
		t.Fatal("Kill signaled a terminal whose process had already exited")
	}
	service.Close(snap.ID)
}

func TestTerminalsCloseAllReleasesCallback(t *testing.T) {
	factory := &fakeTerminalFactory{}
	service := NewTerminals(factory, testTerminalPolicy())
	service.SetOnChange(func() {})
	service.CloseAll()
	service.mu.Lock()
	callback := service.onChange
	service.mu.Unlock()
	if callback != nil {
		t.Fatal("CloseAll retained the change callback")
	}
}

func TestTerminalsClearScrollback(t *testing.T) {
	factory := &fakeTerminalFactory{}
	service := NewTerminals(factory, testTerminalPolicy())
	snap, err := service.Start("s", "/workspace", "", 20, 4)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	proc := factory.last()
	if _, err := proc.outW.Write([]byte("a\r\nb\r\nc\r\nd\r\ne\r\nf")); err != nil {
		t.Fatalf("write: %v", err)
	}
	waitFor(t, func() bool {
		list := service.Snapshot("s")
		return len(list) == 1 && len(list[0].Screen.Scrollback) > 0
	})
	if err := service.ClearScrollback(snap.ID); err != nil {
		t.Fatalf("ClearScrollback: %v", err)
	}
	list := service.Snapshot("s")
	if len(list) == 0 || len(list[0].Screen.Scrollback) != 0 {
		t.Fatalf("scrollback after clear = %+v", list)
	}
}

func TestTerminalsRawOutputHandlerAndHistory(t *testing.T) {
	factory := &fakeTerminalFactory{}
	service := NewTerminals(factory, testTerminalPolicy())
	var mu sync.Mutex
	var got string
	service.SetRawOutputHandler(func(id string, data []byte) {
		mu.Lock()
		got += id + ":" + string(data)
		mu.Unlock()
	})
	snap, err := service.Start("s", "/workspace", "", 20, 4)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	proc := factory.last()
	if _, err := proc.outW.Write([]byte("hello-raw")); err != nil {
		t.Fatalf("write: %v", err)
	}
	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return strings.Contains(got, snap.ID+":hello-raw")
	})
	if hist := string(service.RawHistory(snap.ID)); !strings.Contains(hist, "hello-raw") {
		t.Fatalf("RawHistory = %q, want hello-raw", hist)
	}
	if err := service.ClearScrollback(snap.ID); err != nil {
		t.Fatalf("ClearScrollback: %v", err)
	}
	if hist := service.RawHistory(snap.ID); len(hist) != 0 {
		t.Fatalf("RawHistory after ClearScrollback = %q, want empty", hist)
	}
	service.CloseAll()
	if service.rawHandler != nil {
		t.Fatal("CloseAll retained rawHandler")
	}
}

func TestTerminalsSuppressOutputNotifySkipsVTAndNotify(t *testing.T) {
	factory := &fakeTerminalFactory{}
	service := NewTerminals(factory, testTerminalPolicy())
	var notifyCount atomic.Int32
	service.SetOnChange(func() { notifyCount.Add(1) })
	var mu sync.Mutex
	var rawGot string
	service.SetRawOutputHandler(func(id string, data []byte) {
		mu.Lock()
		rawGot += string(data)
		mu.Unlock()
	})
	service.SetSuppressOutputNotify(true)

	snap, err := service.Start("s", "/workspace", "", 20, 4)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	before := notifyCount.Load()
	proc := factory.last()
	if _, err := proc.outW.Write([]byte("burst-native-output")); err != nil {
		t.Fatalf("write: %v", err)
	}
	waitFor(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return strings.Contains(rawGot, "burst-native-output")
	})
	time.Sleep(20 * time.Millisecond)
	if got := notifyCount.Load(); got != before {
		t.Fatalf("output notify fired while suppressed: got %d want %d", got, before)
	}
	if hist := string(service.RawHistory(snap.ID)); !strings.Contains(hist, "burst-native-output") {
		t.Fatalf("RawHistory missing output: %q", hist)
	}
	// Lifecycle exit must still notify UI.
	_ = proc.outW.Close()
	_ = proc.Kill()
	waitFor(t, func() bool { return notifyCount.Load() > before })
	service.CloseAll()
}
