//go:build linux && !(cgo && gtk3)

package wayland

import (
	"unsafe"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

func newOverlay(unsafe.Pointer, func(func()), bool) (platform.OverlayWindow, error) {
	return nil, platform.Unsupported("wayland overlay needs gtk-layer-shell (build with cgo and -tags gtk3)")
}
