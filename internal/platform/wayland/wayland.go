//go:build linux

package wayland

import (
	"log/slog"
	"unsafe"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

// Options configures [New].
type Options struct {
	// Probe is the environment the backend runs in ([platform.EnvProbeFromEnv]).
	Probe platform.EnvProbe
	// MainThread runs the overlay's GTK calls; pass Wails' application.InvokeSync. Without it
	// the overlay methods must be called on the GTK main thread.
	MainThread func(func())
	// LayerHotkeys installs Divvy's Vulkan layer and takes the hotkeys and the passive hook from
	// it; false leaves the hotkeys to the shell.
	LayerHotkeys bool
	// OnGame, with LayerHotkeys, hears how each game the layer loads into draws (see
	// [WatchLayer]).
	OnGame func(pid int, wayland bool)

	// display is the virtual keyboard's Wayland display ("" = $WAYLAND_DISPLAY) and noYdotool
	// turns the ydotool fallback off; both for tests.
	display   string
	noYdotool bool
}

// New builds the Wayland-native backend. It fails without WAYLAND_DISPLAY in opts.Probe.
//
// The hotkeys come from Divvy's Vulkan layer (see Options.LayerHotkeys), and work only while a
// game that loaded it runs ([Shortcuts.LiveCapabilities]); see [platform.SignalTriggers] for the
// signal fallback. The GlobalHotkeys and Clipboard capabilities are the caller's. WindowTracker only
// follows the game window's focus, where the compositor lists its windows
// (wlr-foreign-toplevel-management); Capabilities.WindowTracking stays false. Cursor and
// ActivateWindow stay nil: a Wayland client can neither read the global cursor nor focus
// another client's window.
func New(opts Options) (platform.Parts, error) {
	probe := opts.Probe
	if probe.WaylandDisplay == "" {
		return platform.Parts{}, platform.Unsupported("wayland backend needs WAYLAND_DISPLAY")
	}
	run := opts.MainThread
	if run == nil {
		run = func(f func()) { f() }
	}
	gnome := probe.IsGNOME()

	caps := capabilities(probe)
	vk := &virtualKeyboard{display: opts.display}
	eager := vk.ensureReady()
	var yd *ydotool
	if !opts.noYdotool {
		yd = detectYdotool()
	}
	plan := injectionPlan(eager, yd != nil, virtualKeyboardPlausible(probe))
	caps.KeystrokeInjection = plan.available
	if plan.note != "" {
		caps.Notes = append(caps.Notes, plan.note)
	}
	var sim platform.InputSimulator = platform.Unavailable("keystroke_injection")
	if plan.available {
		if yd != nil {
			vk.fallback = yd
		}
		sim = vk
	}

	var tracker platform.WindowTracker = platform.Unavailable("window_tracking")
	if conn, err := openToplevels(opts.display, platform.GameWindowTitle); err == nil {
		tracker = newGameTracker(conn)
		caps.Notes = append(caps.Notes, noteTracking)
	} else {
		slog.Debug("game window tracking unavailable", "err", err)
		caps.Notes = append(caps.Notes, noteNoTracking)
	}

	var hotkeys platform.HotkeyHost
	var input platform.InputListener = platform.Unavailable("passive_hook")
	if opts.LayerHotkeys {
		keys := newLayerKeys(layerAddr())
		keys.onGame = opts.OnGame
		input = keys
		caps.PassiveHook = true
		caps.Notes = append(caps.Notes, noteLayer)
		ensureLayer()
		shortcuts := newShortcuts(keys)
		vk.beforeKeys = shortcuts.WaitReleased
		hotkeys = shortcuts
	}

	parts := platform.Parts{
		HotkeyHost:     hotkeys,
		Kind:           platform.BackendWayland,
		Capabilities:   caps,
		WindowTracker:  tracker,
		InputListener:  input,
		InputSimulator: sim,
		Overlay: func(native unsafe.Pointer) (platform.OverlayWindow, error) {
			return newOverlay(native, run, gnome)
		},
	}
	if clip := detectWLClipboard(); clip != nil {
		parts.Clipboard = clip
	} else {
		parts.Capabilities.Notes = append(parts.Capabilities.Notes, "install wl-clipboard (wl-paste, wl-copy): without it the item the game copies is only seen while a Divvy window has focus")
	}
	return parts, nil
}
