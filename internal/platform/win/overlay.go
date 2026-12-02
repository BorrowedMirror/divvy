package win

import (
	"unsafe"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

const (
	wsExTopmost     uint32 = 0x0000_0008
	wsExTransparent uint32 = 0x0000_0020
	wsExToolWindow  uint32 = 0x0000_0080
	wsExLayered     uint32 = 0x0008_0000
	wsExNoActivate  uint32 = 0x0800_0000
)

func preparedExStyle(current uint32) uint32 {
	// Never activates, no taskbar button, topmost.
	return current | wsExNoActivate | wsExToolWindow | wsExTopmost
}

func clickThroughExStyle(current uint32, enabled, weAddedLayered bool) (uint32, bool) {
	// weAddedLayered tracks whether WS_EX_LAYERED was added by us, so we only remove what we
	// added; the returned flag is its new value.
	if enabled {
		added := weAddedLayered || current&wsExLayered == 0
		return current | wsExLayered | wsExTransparent, added
	}
	style := current &^ wsExTransparent
	if weAddedLayered {
		style &^= wsExLayered
	}
	return style, false
}

func hwndFrom(native unsafe.Pointer) (uintptr, error) {
	if native == nil {
		return 0, platform.Unsupported("overlay: expected a Win32 window handle")
	}
	// On Windows, Wails' NativeWindow() pointer is the HWND value itself (not a pointer to one).
	return uintptr(native), nil
}
