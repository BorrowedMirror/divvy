package main

import (
	"context"
	"fmt"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/BorrowedMirror/divvy/internal/app"
	"github.com/BorrowedMirror/divvy/internal/platform"
	"github.com/BorrowedMirror/divvy/internal/platform/wayland"
	"github.com/BorrowedMirror/divvy/internal/platform/x11"
	"github.com/BorrowedMirror/divvy/internal/product"
)

func preInit(kind platform.BackendKind) error {
	// This runs before Wails initialises GTK and creates any web view.
	// WebKitGTK would otherwise take over SIGUSR1 for its garbage collector, crashing the app on
	// the first `pkill -USR1 divvy`.
	platform.MoveJSCSignal()
	// X11 for X11/XWayland (window positions are global there), Wayland for Wayland-native.
	if err := platform.SetGDKBackend(kind); err != nil {
		return fmt.Errorf("GDK backend: %w", err)
	}
	return nil
}

func newParts(kind platform.BackendKind, wheel bool) (platform.Parts, error) {
	if kind == platform.BackendWayland {
		return wayland.New(wayland.Options{
			Probe:      platform.EnvProbeFromEnv(),
			MainThread: func(f func()) { application.InvokeSync(f) },
			AppID:      product.ID,
			AppName:    product.Name,
		})
	}
	// The X11 hook records the wheel only when Ctrl + wheel stash tab switching is on.
	return x11.New(x11.Options{HookMouse: wheel, Probe: platform.EnvProbeFromEnv()})
}

// globalHotkeys is whether Wails' global shortcuts work: on Wayland-native only through the
// GlobalShortcuts portal, whose absence also adds the signal-trigger note.
func globalHotkeys(ctx context.Context, kind platform.BackendKind) (bool, []string) {
	if kind == platform.BackendWayland {
		return wayland.GlobalHotkeys(ctx, platform.EnvProbeFromEnv())
	}
	return true, nil
}

func permissionProbe(platform.BackendKind) app.PermissionProbe { return nil }
