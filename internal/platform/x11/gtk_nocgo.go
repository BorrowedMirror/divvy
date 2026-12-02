//go:build linux && !cgo

package x11

import (
	"unsafe"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

func xidFromGtk(unsafe.Pointer) (uint32, error) {
	return 0, platform.Unsupported("overlay: built without cgo")
}

// Without cgo the window keeps the focus hints Prepare sets.
func gtkRefuseFocus(unsafe.Pointer) {}

func gtkToolWindow(unsafe.Pointer, string) {}

func gtkSetUtility(unsafe.Pointer, bool) {}
