package wayland

import (
	"fmt"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

// Capability notes, shown on the diagnostics page.
const (
	noteTracking   = "Wayland-native: Divvy knows which monitor the game is on, not where on it, and covers that monitor"
	noteNoTracking = "No foreign-toplevel protocol: Divvy covers the focused monitor, shows no ready notice, and " +
		"does not close the price panel when the game takes focus back"
	noteGNOME = "GNOME has no layer-shell: the overlay cannot stay above the game; use X11/XWayland"
	noteLayer = "Hotkeys, Esc and Ctrl+wheel reach Divvy through its Vulkan layer while Path of Exile 2 runs as a " +
		"native Wayland window (`PROTON_ENABLE_WAYLAND=1 %command%` in Steam's launch options); otherwise bind " +
		"`divvy --trigger` in your compositor"
)

func capabilities(probe platform.EnvProbe) platform.Capabilities {
	// Keystroke injection comes from injectionPlan; GlobalHotkeys and Clipboard are the shell's.
	gnome := probe.IsGNOME()
	caps := platform.Capabilities{
		WindowTracking:      false,
		OverlayAlwaysOnTop:  !gnome,
		OverlayClickThrough: true,
		PassiveHook:         false,
	}
	if gnome {
		caps.Notes = append(caps.Notes, noteGNOME)
	}
	return caps
}

func virtualKeyboardPlausible(probe platform.EnvProbe) bool {
	// wlroots-based compositors implement zwp_virtual_keyboard_v1; mutter and KWin do not.
	return !probe.IsGNOME() && !probe.HasDesktop("kde")
}

type injection struct {
	// available means "available on demand": the virtual keyboard is retried on each send
	// until it works.
	available bool
	note      string
}

func injectionPlan(eagerErr error, ydotool, plausible bool) injection {
	// eagerErr is why the virtual keyboard failed at startup (nil = it works now).
	switch {
	case eagerErr == nil:
		return injection{available: true}
	case ydotool:
		return injection{available: true, note: fmt.Sprintf(
			"Virtual keyboard unavailable at startup (%v); retried on each copy, ydotool (needs ydotoold) "+
				"used meanwhile", eagerErr)}
	case plausible:
		return injection{available: true, note: fmt.Sprintf(
			"Virtual keyboard (virtual-keyboard protocol) not ready at startup (%v); retried on each copy", eagerErr)}
	default:
		return injection{available: false, note: fmt.Sprintf("No virtual-keyboard protocol and no ydotool: %v", eagerErr)}
	}
}
