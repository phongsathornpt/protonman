//go:build desktop_wails && (!darwin || !cgo)

package wailsdesktop

import "unsafe"

func newNativeTermHost(_ unsafe.Pointer, _ nativeTermCallbacks) nativeTermHost {
	return nil
}
