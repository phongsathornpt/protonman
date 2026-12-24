//go:build desktop_wails && darwin && cgo

package wailsdesktop

/*
#cgo CFLAGS: -I${SRCDIR}/../../native/macos/ProtonTermBridge/include
#cgo LDFLAGS: -L${SRCDIR}/../../native/macos/ProtonTermBridge/.build/lib -L/Library/Developer/CommandLineTools/usr/lib/swift/macosx -lProtonTermBridge -framework AppKit -framework Foundation -framework CoreText -framework CoreGraphics -framework QuartzCore -framework Metal -framework MetalKit -Wl,-rpath,/usr/lib/swift -lc++
#include <stdlib.h>
#include "proton_term_bridge.h"

extern void ptGoOnInput(uintptr_t ctx_id, char *term_id, uint8_t *data, size_t len);
extern void ptGoOnResize(uintptr_t ctx_id, char *term_id, int32_t cols, int32_t rows);
extern void ptGoOnShortcut(uintptr_t ctx_id, int32_t shortcut_id);
*/
import "C"

import (
	"sync"
	"sync/atomic"
	"unsafe"
)

var (
	ntRegMu sync.Mutex
	ntRegID uintptr
	ntReg   = map[uintptr]nativeTermCallbacks{}
)

func registerNativeTermCallbacks(cb nativeTermCallbacks) uintptr {
	ntRegMu.Lock()
	defer ntRegMu.Unlock()
	ntRegID++
	id := ntRegID
	ntReg[id] = cb
	return id
}

func unregisterNativeTermCallbacks(id uintptr) {
	ntRegMu.Lock()
	delete(ntReg, id)
	ntRegMu.Unlock()
}

func lookupNativeTermCallbacks(id uintptr) (nativeTermCallbacks, bool) {
	ntRegMu.Lock()
	cb, ok := ntReg[id]
	ntRegMu.Unlock()
	return cb, ok
}

//export ptGoOnInput
func ptGoOnInput(ctxID C.uintptr_t, termID *C.char, data *C.uint8_t, length C.size_t) {
	cb, ok := lookupNativeTermCallbacks(uintptr(ctxID))
	if !ok || cb.OnInput == nil || termID == nil || data == nil || length == 0 {
		return
	}
	id := C.GoString(termID)
	buf := C.GoBytes(unsafe.Pointer(data), C.int(length))
	cb.OnInput(id, buf)
}

//export ptGoOnResize
func ptGoOnResize(ctxID C.uintptr_t, termID *C.char, cols C.int32_t, rows C.int32_t) {
	cb, ok := lookupNativeTermCallbacks(uintptr(ctxID))
	if !ok || cb.OnResize == nil || termID == nil {
		return
	}
	cb.OnResize(C.GoString(termID), int(cols), int(rows))
}

//export ptGoOnShortcut
func ptGoOnShortcut(ctxID C.uintptr_t, shortcutID C.int32_t) {
	cb, ok := lookupNativeTermCallbacks(uintptr(ctxID))
	if !ok || cb.OnShortcut == nil {
		return
	}
	cb.OnShortcut(int(shortcutID))
}

type darwinNativeTermHost struct {
	mu        sync.RWMutex
	handle    unsafe.Pointer
	ctxID     uintptr
	destroyed atomic.Bool
}

func newNativeTermHost(nsWindow unsafe.Pointer, cb nativeTermCallbacks) nativeTermHost {
	if nsWindow == nil {
		return nil
	}
	ctxID := registerNativeTermCallbacks(cb)
	handle := C.pt_create(
		nsWindow,
		C.uintptr_t(ctxID),
		(C.pt_input_cb)(unsafe.Pointer(C.ptGoOnInput)),
		(C.pt_resize_cb)(unsafe.Pointer(C.ptGoOnResize)),
		(C.pt_shortcut_cb)(unsafe.Pointer(C.ptGoOnShortcut)),
	)
	if handle == nil {
		unregisterNativeTermCallbacks(ctxID)
		return nil
	}
	return &darwinNativeTermHost{handle: handle, ctxID: ctxID}
}

func (d *darwinNativeTermHost) Supported() bool { return d != nil && !d.destroyed.Load() }

func (d *darwinNativeTermHost) SetVisible(visible bool) {
	if d == nil {
		return
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.handle == nil || d.destroyed.Load() {
		return
	}
	C.pt_set_visible(d.handle, C.bool(visible))
}

func (d *darwinNativeTermHost) SetFrame(x, y, width, height float64) {
	if d == nil {
		return
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.handle == nil || d.destroyed.Load() {
		return
	}
	C.pt_set_frame(d.handle, C.double(x), C.double(y), C.double(width), C.double(height))
}

func (d *darwinNativeTermHost) SelectSession(termID string) {
	if d == nil {
		return
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.handle == nil || d.destroyed.Load() {
		return
	}
	cID := C.CString(termID)
	defer C.free(unsafe.Pointer(cID))
	C.pt_select_session(d.handle, cID)
}

func (d *darwinNativeTermHost) CloseSession(termID string) {
	if d == nil {
		return
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.handle == nil || d.destroyed.Load() {
		return
	}
	cID := C.CString(termID)
	defer C.free(unsafe.Pointer(cID))
	C.pt_close_session(d.handle, cID)
}

func (d *darwinNativeTermHost) FeedBytes(termID string, data []byte) {
	if d == nil || len(data) == 0 {
		return
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.handle == nil || d.destroyed.Load() {
		return
	}
	cID := C.CString(termID)
	defer C.free(unsafe.Pointer(cID))
	C.pt_feed_bytes(d.handle, cID, (*C.uint8_t)(unsafe.Pointer(&data[0])), C.size_t(len(data)))
}

func (d *darwinNativeTermHost) Clear(termID string) {
	if d == nil {
		return
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.handle == nil || d.destroyed.Load() {
		return
	}
	cID := C.CString(termID)
	defer C.free(unsafe.Pointer(cID))
	C.pt_clear(d.handle, cID)
}

func (d *darwinNativeTermHost) SetTheme(theme string) {
	if d == nil {
		return
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.handle == nil || d.destroyed.Load() {
		return
	}
	p := themePalette(theme)
	colors := make([]C.uint32_t, 20)
	colors[0] = C.uint32_t(p.BG)
	colors[1] = C.uint32_t(p.FG)
	colors[2] = C.uint32_t(p.Cursor)
	colors[3] = C.uint32_t(p.Selection)
	for i := range 16 {
		colors[4+i] = C.uint32_t(p.ANSI[i])
	}
	C.pt_set_theme(d.handle, &colors[0], C.size_t(len(colors)))
}

func (d *darwinNativeTermHost) Focus(termID string) {
	if d == nil {
		return
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.handle == nil || d.destroyed.Load() {
		return
	}
	cID := C.CString(termID)
	defer C.free(unsafe.Pointer(cID))
	C.pt_focus(d.handle, cID)
}

func (d *darwinNativeTermHost) HasSession(termID string) bool {
	if d == nil {
		return false
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	if d.handle == nil || d.destroyed.Load() {
		return false
	}
	cID := C.CString(termID)
	defer C.free(unsafe.Pointer(cID))
	return bool(C.pt_has_session(d.handle, cID))
}

func (d *darwinNativeTermHost) Destroy() {
	if d == nil || !d.destroyed.CompareAndSwap(false, true) {
		return
	}
	unregisterNativeTermCallbacks(d.ctxID)
	d.mu.Lock()
	handle := d.handle
	d.handle = nil
	d.mu.Unlock()
	if handle != nil {
		C.pt_destroy(handle)
	}
}
