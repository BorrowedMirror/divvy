//go:build linux && cgo

package x11

import (
	"unsafe"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

func xidFromGtk(native unsafe.Pointer) (uint32, error) {
	// native is a Wails window's NativeWindow(). This calls GTK, so it must run on the GTK main
	// thread (inside application.InvokeSync).
	if native == nil {
		return 0, platform.Unsupported("overlay: no native window")
	}
	xid := gtkXID(native)
	if xid == 0 {
		return 0, platform.Unsupported("overlay: the GTK window is not an X11 window (GDK_BACKEND must be x11)")
	}
	return xid, nil
}
