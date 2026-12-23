//go:build linux

package main

import (
	"errors"
	"os"
)

// The X11 WM_CLASS and the Wayland app id.
const appName = "fake-game"

func run(g *game, w, h uint32) error {
	if os.Getenv("WAYLAND_DISPLAY") != "" {
		return runWayland(g, w, h)
	}
	if g.vulkan {
		return errors.New("--vulkan needs native Wayland (WAYLAND_DISPLAY)")
	}
	if os.Getenv("DISPLAY") == "" {
		return errors.New("no display: neither WAYLAND_DISPLAY nor DISPLAY is set")
	}
	return runX11(g, w, h)
}
