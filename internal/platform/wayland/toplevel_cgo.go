//go:build linux && cgo

package wayland

/*
#cgo pkg-config: wayland-client
#include "toplevel.h"
*/
import "C"

import (
	"time"
	"unsafe"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

// Follows wlr-foreign-toplevel-management toplevels. Its state lives in C memory: the listeners
// keep pointers to it, which Go memory must not hand out.
type toplevels struct {
	c *C.divvy_ftl
}

func openToplevels(display, title string) (*toplevels, error) {
	// display "" is $WAYLAND_DISPLAY; the connection follows whether a window titled title is
	// focused.
	var name *C.char
	if display != "" {
		name = C.CString(display)
		defer C.free(unsafe.Pointer(name))
	}
	ctitle := C.CString(title)
	defer C.free(unsafe.Pointer(ctitle))
	t := (*C.divvy_ftl)(C.calloc(1, C.sizeof_divvy_ftl))
	if rc := C.divvy_ftl_open(t, name, ctitle); rc != C.DIVVY_FTL_OK {
		C.free(unsafe.Pointer(t))
		return nil, platform.Backend("foreign toplevels: %s", toplevelError(int(rc)))
	}
	return &toplevels{c: t}, nil
}

func toplevelError(rc int) string {
	switch rc {
	case C.DIVVY_FTL_CONNECT:
		return "cannot connect to the Wayland display"
	case C.DIVVY_FTL_NO_MANAGER:
		return "compositor does not implement zwlr_foreign_toplevel_manager_v1"
	default:
		return "Wayland protocol error"
	}
}

// step waits up to timeout for the compositor's events and handles them.
func (t *toplevels) step(timeout time.Duration) error {
	if C.divvy_ftl_step(t.c, C.int(timeout.Milliseconds())) != 0 {
		return platform.Backend("foreign toplevels: connection lost")
	}
	return nil
}

func (t *toplevels) game() *platform.WindowInfo {
	c := t.c
	// A new window is listed before it enters an output; until then it has nowhere to be shown.
	if c.game_present == 0 || c.game_width <= 0 || c.game_height <= 0 {
		return nil
	}
	return &platform.WindowInfo{
		Title: platform.GameWindowTitle,
		// The output the window is on (logical px): the window itself when it is fullscreen.
		Rect:       platform.Rect{X: int32(c.game_x), Y: int32(c.game_y), Width: uint32(c.game_width), Height: uint32(c.game_height)},
		Focused:    c.game_focused != 0,
		NativeID:   uint64(c.game_id),
		Fullscreen: c.game_fullscreen != 0,
	}
}

func (t *toplevels) close() {
	C.divvy_ftl_close(t.c)
	C.free(unsafe.Pointer(t.c))
	t.c = nil
}
