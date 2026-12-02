//go:build linux

package wayland

import (
	"context"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

const portalTimeout = 3 * time.Second

func probePortal(ctx context.Context) error {
	conn, err := dbus.ConnectSessionBus(dbus.WithContext(ctx))
	if err != nil {
		return platform.Backend("GlobalShortcuts portal: %w", err)
	}
	defer conn.Close()
	var version dbus.Variant
	err = conn.Object("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop").
		CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0,
			"org.freedesktop.portal.GlobalShortcuts", "version").Store(&version)
	if err != nil {
		return platform.Backend("GlobalShortcuts portal: %w", err)
	}
	return nil
}

// GlobalHotkeys is the GlobalHotkeys capability on Wayland-native, plus the matching notes:
// whether the desktop's GlobalShortcuts portal can deliver hotkeys ([Shortcuts] talks to it). A
// portal is often listed where it cannot (Hyprland's, for every wlroots desktop), so the desktop
// decides too; Hyprland works but needs each shortcut bound in its config. It waits at most a few
// seconds for the session bus.
func GlobalHotkeys(ctx context.Context, probe platform.EnvProbe) (ok bool, notes []string) {
	ctx, cancel := context.WithTimeout(ctx, portalTimeout)
	defer cancel()
	return hotkeySupport(probePortal(ctx) == nil, detectCompositorKeys(probe, "") != nil, probe)
}
