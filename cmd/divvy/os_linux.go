package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/godbus/dbus/v5"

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
	platform.KeepWebKitCompositing()
	// X11 for X11/XWayland (window positions are global there), Wayland for Wayland-native.
	if err := platform.SetGDKBackend(kind); err != nil {
		return fmt.Errorf("GDK backend: %w", err)
	}
	return nil
}

func newParts(kind platform.BackendKind, wheel bool) (platform.Parts, error) {
	if kind == platform.BackendWayland {
		return wayland.New(wayland.Options{
			Probe:        platform.EnvProbeFromEnv(),
			MainThread:   func(f func()) { application.InvokeSync(f) },
			LayerHotkeys: true,
			OnGame:       reportGame,
		})
	}
	// The X11 hook records the wheel only when Ctrl + wheel stash tab switching is on.
	return x11.New(x11.Options{HookMouse: wheel, Probe: platform.EnvProbeFromEnv()})
}

// globalHotkeys: Wails' global shortcuts work on X11; Wayland-native, the backend's own hotkeys
// from Divvy's Vulkan layer work while the game runs, which its live capabilities show.
func globalHotkeys(context.Context, platform.BackendKind) (bool, []string) { return true, nil }

func permissionProbe(platform.BackendKind) app.PermissionProbe { return nil }

var gameReports = make(chan gameReport, 8)

func reportGame(pid int, onWayland bool) {
	select {
	case gameReports <- gameReport{pid, onWayland}:
	default:
	}
}

// watchGame follows how the game draws, as Divvy's Vulkan layer reports it (see
// [gameFollower]). In X11 mode it installs the layer and listens for it where Divvy could run
// Wayland-native; Wayland-native, the backend does.
func watchGame(ctx context.Context, g gameFollower) {
	if g.paths == nil || !platform.Auto(g.probe, g.override()) {
		return
	}
	if g.kind == platform.BackendX11 && g.probe.Supports(platform.BackendWayland) {
		go wayland.WatchLayer(ctx, reportGame)
	}
	go g.follow(ctx, gameReports)
}

// relaunchEnv marks the process image a restart started (see [awaitRelaunch]).
const relaunchEnv = "DIVVY_RELAUNCHED"

// relaunchSelf replaces the process with a fresh start of Divvy, which then picks the mode the
// game runs in.
func relaunchSelf() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	env := append(os.Environ(), relaunchEnv+"=1")
	return syscall.Exec(exe, os.Args, env) //nolint:gosec // Divvy's own executable, with its own arguments
}

// awaitRelaunch, in a restarted Divvy, waits until the D-Bus name that makes Divvy
// single-instance is free. Wails never releases it: the bus frees it once it notices the old
// image's connection closed, which can be after this Divvy asks for it, and it would then take
// itself for a second launch and exit.
func awaitRelaunch() {
	if os.Getenv(relaunchEnv) == "" {
		return
	}
	_ = os.Unsetenv(relaunchEnv)
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return
	}
	defer conn.Close()
	if err := awaitNameFree(conn, product.ID+".SingleInstance", 5*time.Second); err != nil {
		slog.Warn("wait for the single-instance name", "err", err)
	}
}

func awaitNameFree(conn *dbus.Conn, name string, limit time.Duration) error {
	changes := make(chan *dbus.Signal, 8)
	conn.Signal(changes)
	defer conn.RemoveSignal(changes)
	if err := conn.AddMatchSignal(dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, name)); err != nil {
		return err
	}
	timeout := time.After(limit)
	for {
		var owned bool
		if err := conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, name).Store(&owned); err != nil {
			return err
		}
		if !owned {
			return nil
		}
		select {
		case <-changes:
		case <-timeout:
			return errors.New("still owned")
		}
	}
}
