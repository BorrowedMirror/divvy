//go:build linux

package wayland

import (
	"context"
	"os"
	"path/filepath"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

// compositorKeys binds Divvy's hotkeys in the compositor over its IPC, so the keys are set only
// in Divvy: the GlobalShortcuts portal either does not bind keys itself (Hyprland) or is missing
// (sway, Wayfire).
type compositorKeys interface {
	// bind makes the compositor's bindings for Divvy exactly these; empty removes them all.
	bind(shortcuts []keyBinding) error
	// run keeps the bindings in place until ctx is done (a compositor drops bindings made at
	// runtime when it reloads its config), then removes them. A compositor that delivers the
	// presses itself, without the portal, reports each press and release of a shortcut id.
	run(ctx context.Context, press, release func(id string))
	// viaPortal reports whether presses arrive through the portal session instead.
	viaPortal() bool
}

type keyBinding struct {
	id    string
	chord platform.Chord
}

// detectCompositorKeys finds the IPC of the compositor Divvy runs under, nil when it has none
// Divvy can bind keys through.
func detectCompositorKeys(probe platform.EnvProbe, appID string) compositorKeys {
	switch {
	case probe.HasDesktop("hyprland"):
		sig, dir := os.Getenv("HYPRLAND_INSTANCE_SIGNATURE"), os.Getenv("XDG_RUNTIME_DIR")
		if sig != "" && dir != "" {
			return newHyprlandKeys(filepath.Join(dir, "hypr", sig), appID)
		}
	case probe.HasDesktop("sway"):
		if socket := os.Getenv("SWAYSOCK"); socket != "" {
			return newSwayKeys(socket, appID)
		}
	case probe.HasDesktop("wayfire"):
		// Set only when Wayfire's ipc plugin is enabled.
		if socket := os.Getenv("WAYFIRE_SOCKET"); socket != "" {
			return newWayfireKeys(socket)
		}
	}
	return nil
}
