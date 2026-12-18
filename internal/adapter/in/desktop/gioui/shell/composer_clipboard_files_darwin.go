//go:build (desktop || desktop_gio) && darwin

package shell

import (
	"runtime"
	"unsafe"

	"github.com/ebitengine/purego/objc"
)

var (
	classNSPasteboard      = objc.GetClass("NSPasteboard")
	classNSAutoreleasePool = objc.GetClass("NSAutoreleasePool")
	classNSString          = objc.GetClass("NSString")

	selClipboardAlloc                = objc.RegisterName("alloc")
	selClipboardInit                 = objc.RegisterName("init")
	selClipboardDrain                = objc.RegisterName("drain")
	selClipboardGeneralPasteboard    = objc.RegisterName("generalPasteboard")
	selClipboardPasteboardItems      = objc.RegisterName("pasteboardItems")
	selClipboardCount                = objc.RegisterName("count")
	selClipboardObjectAtIndex        = objc.RegisterName("objectAtIndex:")
	selClipboardStringForType        = objc.RegisterName("stringForType:")
	selClipboardUTF8String           = objc.RegisterName("UTF8String")
	selClipboardStringWithUTF8String = objc.RegisterName("stringWithUTF8String:")
)

// readClipboardFilePaths reads file URLs from the macOS general pasteboard.
// Finder copies place one public.file-url per NSPasteboardItem.
func readClipboardFilePaths() ([]string, error) {
	drain := darwinClipboardPool()
	defer drain()

	pasteboard := objc.ID(classNSPasteboard).Send(selClipboardGeneralPasteboard)
	if pasteboard == 0 {
		return nil, nil
	}
	items := pasteboard.Send(selClipboardPasteboardItems)
	if items == 0 {
		return nil, nil
	}
	count := int(objc.ID(items).Send(selClipboardCount))
	if count <= 0 {
		return nil, nil
	}
	fileURLType := darwinClipboardNSString("public.file-url")
	var paths []string
	for i := range count {
		item := objc.ID(items).Send(selClipboardObjectAtIndex, uintptr(i))
		if item == 0 {
			continue
		}
		raw := darwinClipboardNSStringFromID(item.Send(selClipboardStringForType, fileURLType))
		if path, ok := localPathFromFileURI(raw); ok {
			paths = append(paths, path)
		}
	}
	return paths, nil
}

func darwinClipboardPool() func() {
	runtime.LockOSThread()
	pool := objc.ID(classNSAutoreleasePool).Send(selClipboardAlloc).Send(selClipboardInit)
	return func() {
		pool.Send(selClipboardDrain)
		runtime.UnlockOSThread()
	}
}

func darwinClipboardNSString(value string) objc.ID {
	bytes := append([]byte(value), 0)
	str := objc.ID(classNSString).Send(selClipboardStringWithUTF8String, unsafe.SliceData(bytes))
	runtime.KeepAlive(bytes)
	return str
}

func darwinClipboardNSStringFromID(id objc.ID) string {
	if id == 0 {
		return ""
	}
	ptr := uintptr(id.Send(selClipboardUTF8String))
	if ptr == 0 {
		return ""
	}
	var buf []byte
	for {
		b := *(*byte)(unsafe.Pointer(ptr))
		if b == 0 {
			break
		}
		buf = append(buf, b)
		ptr++
	}
	return string(buf)
}
