//go:build (desktop || desktop_gio) && windows

package shell

import (
	"errors"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	cfHDrop                 = 15
	maxClipboardFileEntries = 256
)

var (
	clipboardUser32  = windows.NewLazySystemDLL("user32.dll")
	clipboardShell32 = windows.NewLazySystemDLL("shell32.dll")

	procClipboardIsFormatAvailable = clipboardUser32.NewProc("IsClipboardFormatAvailable")
	procClipboardOpen              = clipboardUser32.NewProc("OpenClipboard")
	procClipboardClose             = clipboardUser32.NewProc("CloseClipboard")
	procClipboardGetData           = clipboardUser32.NewProc("GetClipboardData")
	procClipboardDragQueryFileW    = clipboardShell32.NewProc("DragQueryFileW")
)

// readClipboardFilePaths reads CF_HDROP file paths from the Windows clipboard.
func readClipboardFilePaths() ([]string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	available, _, _ := procClipboardIsFormatAvailable.Call(cfHDrop)
	if available == 0 {
		return nil, nil
	}
	opened := false
	for range 20 {
		ok, _, _ := procClipboardOpen.Call(0)
		if ok != 0 {
			opened = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !opened {
		return nil, errors.New("clipboard unavailable")
	}
	defer procClipboardClose.Call()

	handle, _, _ := procClipboardGetData.Call(cfHDrop)
	if handle == 0 {
		return nil, nil
	}
	count, _, _ := procClipboardDragQueryFileW.Call(handle, uintptr(0xffffffff), 0, 0)
	n := int(count)
	if n <= 0 {
		return nil, nil
	}
	if n > maxClipboardFileEntries {
		n = maxClipboardFileEntries
	}
	paths := make([]string, 0, n)
	for i := range n {
		length, _, _ := procClipboardDragQueryFileW.Call(handle, uintptr(i), 0, 0)
		if length == 0 {
			continue
		}
		buf := make([]uint16, int(length)+1)
		copied, _, _ := procClipboardDragQueryFileW.Call(
			handle, uintptr(i), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)),
		)
		if copied == 0 {
			continue
		}
		paths = append(paths, windows.UTF16ToString(buf[:copied]))
	}
	return paths, nil
}
