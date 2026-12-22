//go:build linux && cgo

// Command wl-keyboard keeps a zwp_virtual_keyboard_v1 with a full xkb keymap alive on a
// headless wlroots compositor, so its seat has a keyboard (and a real keymap) like any desktop
// session. Used by e2e/scripts/run-wayland.sh.
//
// Headless sway has no input devices: its seat sends clients a `no_keymap` keymap and Xwayland's
// core keyboard has no modifier map, so XTest chords (xdotool) never reach X clients. The keymap
// comes from the XKB_DEFAULT_* environment, else "us" (the app's own virtual keyboard code,
// internal/platform/wayland/vkbd.h).
//
//	wl-keyboard        prints READY once the keymap is uploaded, then blocks until killed
//	wl-keyboard -input also makes a zwlr_virtual_pointer_v1, prints READY, then runs one
//	                   command per stdin line and answers each with OK (or ERR <why>) once the
//	                   compositor has it:
//	                     key <evdev code> <1 down | 0 up>
//	                     move <x> <y> <width> <height>   the pointer to x, y of that space
//	                     wheel <notches>                 negative: up
//
// The e2e tests run their own -input instance to hold a key while they turn the wheel.
package main

/*
#cgo pkg-config: wayland-client xkbcommon
#cgo CFLAGS: -I${SRCDIR}/../../../internal/platform/wayland
#include "vkbd.h"
#include "vptr.h"
*/
import "C"

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
)

func main() {
	// C memory: the registry listener keeps a pointer to it, which Go memory must not hand out.
	// It is never freed: it lives until the process exits.
	vk := (*C.divvy_vk)(C.calloc(1, C.sizeof_divvy_vk))
	if rc := C.divvy_vk_open(vk, nil); rc != C.DIVVY_VK_OK {
		fmt.Fprintf(os.Stderr, "wl-keyboard: cannot create a virtual keyboard on $WAYLAND_DISPLAY (code %d)\n", int(rc))
		os.Exit(1)
	}
	if len(os.Args) > 1 && os.Args[1] == "-input" {
		runInput(vk)
		return
	}
	fmt.Println("READY")
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	lost := make(chan struct{})
	go func() {
		// Keep reading the connection so the compositor never sees a stalled client.
		for C.wl_display_dispatch(vk.display) >= 0 {
		}
		close(lost)
	}()
	select {
	case <-ctx.Done():
	case <-lost:
		fmt.Fprintln(os.Stderr, "wl-keyboard: lost the Wayland connection")
		os.Exit(1)
	}
	stop()
}

func runInput(vk *C.divvy_vk) {
	ptr := C.wlk_vp_open(vk.display, vk.seat)
	if ptr == nil {
		fmt.Fprintln(os.Stderr, "wl-keyboard: cannot create a virtual pointer on $WAYLAND_DISPLAY")
		os.Exit(1)
	}
	fmt.Println("READY")
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		if err := runCommand(vk, ptr, strings.Fields(sc.Text())); err != nil {
			fmt.Println("ERR", err)
			continue
		}
		fmt.Println("OK")
	}
}

func runCommand(vk *C.divvy_vk, ptr *C.struct_wl_proxy, f []string) error {
	n := make([]int64, len(f))
	for i := 1; i < len(f); i++ {
		v, err := strconv.ParseInt(f[i], 10, 32)
		if err != nil {
			return fmt.Errorf("%q: %w", f[i], err)
		}
		n[i] = v
	}
	switch {
	case len(f) == 3 && f[0] == "key" && n[1] >= 0 && (n[2] == 0 || n[2] == 1):
		if C.divvy_vk_key(vk, C.uint32_t(n[1]), C.int(n[2])) != 0 {
			return errors.New("sending the key failed")
		}
	case len(f) == 5 && f[0] == "move" && n[1] >= 0 && n[2] >= 0 && n[3] > 0 && n[4] > 0:
		C.wlk_vp_move(ptr, C.uint32_t(n[1]), C.uint32_t(n[2]), C.uint32_t(n[3]), C.uint32_t(n[4]))
	case len(f) == 2 && f[0] == "wheel":
		C.wlk_vp_wheel(ptr, C.int32_t(n[1]))
	default:
		return fmt.Errorf("unknown command %q", strings.Join(f, " "))
	}
	if C.divvy_vk_sync(vk) != 0 {
		return errors.New("lost the Wayland connection")
	}
	return nil
}
