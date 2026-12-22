//go:build desktop_wails

package wailsdesktop

import (
	"sync"
	"time"

	"github.com/phongsathornpt/protonman/apps/desktop/internal/wails/views/model"
)

const (
	nativeFeedCoalesceDelay  = 8 * time.Millisecond
	nativeFeedImmediateBytes = 64 << 10
)

// nativeTermFeeder coalesces bursty PTY output chunks onto an 8 ms cadence so
// CGo crossings and AppKit DispatchQueue.main.async blocks stay bounded under
// high-throughput output (e.g. builds, large file dumps).
type nativeTermFeeder struct {
	mu      sync.Mutex
	flushFn func(termID string, data []byte)
	termID  string
	buf     []byte
	timer   *time.Timer
	stopped bool
}

func newNativeTermFeeder(flushFn func(termID string, data []byte)) *nativeTermFeeder {
	return &nativeTermFeeder{flushFn: flushFn}
}

func (f *nativeTermFeeder) Enqueue(termID string, data []byte) {
	if f == nil || termID == "" || len(data) == 0 {
		return
	}
	var flushID string
	var flushData []byte
	f.mu.Lock()
	if f.stopped {
		f.mu.Unlock()
		return
	}
	if f.termID != "" && f.termID != termID && len(f.buf) > 0 {
		flushID = f.termID
		flushData = f.buf
		f.buf = nil
	}
	f.termID = termID
	f.buf = append(f.buf, data...)
	if len(f.buf) >= nativeFeedImmediateBytes {
		if f.timer != nil {
			f.timer.Stop()
			f.timer = nil
		}
		if flushID != "" && f.flushFn != nil {
			oldID, oldData := flushID, flushData
			flushID, flushData = f.termID, f.buf
			f.buf = nil
			f.mu.Unlock()
			f.flushFn(oldID, oldData)
			f.flushFn(flushID, flushData)
			return
		}
		flushID = f.termID
		flushData = f.buf
		f.buf = nil
		f.mu.Unlock()
		if f.flushFn != nil {
			f.flushFn(flushID, flushData)
		}
		return
	}
	if f.timer == nil {
		f.timer = time.AfterFunc(nativeFeedCoalesceDelay, f.Flush)
	}
	f.mu.Unlock()
	if flushID != "" && f.flushFn != nil {
		f.flushFn(flushID, flushData)
	}
}

func (f *nativeTermFeeder) Flush() {
	if f == nil {
		return
	}
	f.mu.Lock()
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
	if f.stopped || len(f.buf) == 0 || f.flushFn == nil {
		f.mu.Unlock()
		return
	}
	id := f.termID
	data := f.buf
	f.buf = nil
	fn := f.flushFn
	f.mu.Unlock()
	fn(id, data)
}

func (f *nativeTermFeeder) Stop() {
	if f == nil {
		return
	}
	f.mu.Lock()
	f.stopped = true
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
	f.buf = nil
	f.termID = ""
	f.mu.Unlock()
}

type nativeTermTheme struct {
	BG        uint32
	FG        uint32
	Cursor    uint32
	Selection uint32
	ANSI      [16]uint32
}

type nativeTermHost interface {
	Supported() bool
	SetVisible(visible bool)
	SetFrame(x, y, width, height float64)
	SelectSession(termID string)
	CloseSession(termID string)
	FeedBytes(termID string, data []byte)
	Clear(termID string)
	SetTheme(theme string)
	Focus(termID string)
	HasSession(termID string) bool
	Destroy()
}

type nativeTermCallbacks struct {
	OnInput    func(termID string, data []byte)
	OnResize   func(termID string, cols, rows int)
	OnShortcut func(shortcutID int)
}

func themePalette(theme string) nativeTermTheme {
	if theme == "latte" {
		return nativeTermTheme{
			BG:        0xEFF1F5,
			FG:        0x4C4F69,
			Cursor:    0xDC8A78,
			Selection: 0xCCD0DA,
			ANSI: [16]uint32{
				0x5C5F77, 0xD20F39, 0x40A02B, 0xDF8E1D,
				0x1E66F5, 0x8839EF, 0x179299, 0xACB0BE,
				0x6C6F85, 0xD20F39, 0x40A02B, 0xDF8E1D,
				0x1E66F5, 0x8839EF, 0x179299, 0xBCC0CC,
			},
		}
	}
	// Catppuccin Mocha (default dark)
	return nativeTermTheme{
		BG:        0x11111B,
		FG:        0xCDD6F4,
		Cursor:    0xF5E0DC,
		Selection: 0x45475A,
		ANSI: [16]uint32{
			0x45475A, 0xF38BA8, 0xA6E3A1, 0xF9E2AF,
			0x89B4FA, 0xCBA6F7, 0x94E2D5, 0xBAC2DE,
			0x585B70, 0xF38BA8, 0xA6E3A1, 0xF9E2AF,
			0x89B4FA, 0xCBA6F7, 0x94E2D5, 0xA6ADC8,
		},
	}
}

func shouldShowNativeTerm(vm model.ViewModel) bool {
	return vm.RightBarOpen &&
		vm.RightBarTab == "terminal" &&
		model.ActiveTerminal(vm) != nil &&
		vm.Modal == "" &&
		!vm.TermMenuOpen &&
		!vm.SwitcherOpen &&
		!vm.FilterOpen &&
		vm.SessionMenuID == ""
}

func syncNativeTermState(ui *uiState, vm model.ViewModel) {
	if ui == nil {
		return
	}
	ui.mu.Lock()
	host := ui.nativeTerm
	if host == nil || !host.Supported() {
		ui.nativeTermTheme = vm.Theme
		active := model.ActiveTerminal(vm)
		if active != nil {
			ui.nativeTermActiveID = active.ID
		} else {
			ui.nativeTermActiveID = ""
		}
		ui.mu.Unlock()
		return
	}
	rawHistory := ui.termRawHistory
	lastTheme := ui.nativeTermTheme
	lastActive := ui.nativeTermActiveID
	prevIDs := ui.nativeTermIDs
	var closed []string
	if len(prevIDs) > 0 {
		live := make(map[string]struct{}, len(vm.Terminals))
		for _, t := range vm.Terminals {
			live[t.ID] = struct{}{}
		}
		for id := range prevIDs {
			if _, ok := live[id]; !ok {
				closed = append(closed, id)
				delete(prevIDs, id)
			}
		}
	}
	active := model.ActiveTerminal(vm)
	activeID := ""
	if active != nil {
		activeID = active.ID
		if ui.nativeTermIDs == nil {
			ui.nativeTermIDs = make(map[string]struct{})
		}
		// Register activeID before unlocking so live PTY feeding and future
		// cleanup stay synchronized with the SwiftTerm view table.
		ui.nativeTermIDs[activeID] = struct{}{}
	}
	ui.nativeTermTheme = vm.Theme
	ui.nativeTermActiveID = activeID
	ui.mu.Unlock()

	for _, id := range closed {
		host.CloseSession(id)
	}
	if vm.Theme != "" && vm.Theme != lastTheme {
		host.SetTheme(vm.Theme)
	}
	if activeID != "" {
		isNew := !host.HasSession(activeID)
		if isNew {
			if rawHistory != nil {
				if hist := rawHistory(activeID); len(hist) > 0 {
					host.FeedBytes(activeID, hist)
				}
			}
		}
		if isNew || activeID != lastActive {
			host.SelectSession(activeID)
		}
	}
	host.SetVisible(shouldShowNativeTerm(vm))
}
