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
	noteNoHook   = "Wayland-native: no passive input hook"
	noteGNOME    = "GNOME has no layer-shell: the overlay cannot stay above the game; use X11/XWayland"
	noteNoPortal = "No GlobalShortcuts portal: bind `divvy --trigger` (or `pkill -USR2 divvy`; `-USR1` to pin) in " +
		"your compositor"
	noteWayfireIPC = "Wayfire: enable its `ipc` plugin (add `ipc` to `plugins` in wayfire.ini) and restart Divvy, so " +
		"Divvy can bind its hotkeys; meanwhile bind `divvy --trigger` in wayfire.ini"
	noteHyprland = "Hyprland: Divvy cannot reach its IPC, so bind each hotkey to its shortcut in hyprland.lua, e.g. " +
		"`hl.bind(\"CTRL + D\", hl.dsp.global(\"app.divvy:price-check\"))` (`hyprctl globalshortcuts` lists them)"
)

func capabilities(probe platform.EnvProbe) platform.Capabilities {
	// Keystroke injection comes from injectionPlan; GlobalHotkeys and Clipboard are the shell's.
	gnome := probe.IsGNOME()
	caps := platform.Capabilities{
		WindowTracking:      false,
		OverlayAlwaysOnTop:  !gnome,
		OverlayClickThrough: true,
		PassiveHook:         false,
		Notes:               []string{noteNoHook},
	}
	if gnome {
		caps.Notes = append(caps.Notes, noteGNOME)
	}
	return caps
}

func hotkeySupport(portal, compositorBinds bool, probe platform.EnvProbe) (bool, []string) {
	switch {
	case compositorBinds && !probe.HasDesktop("hyprland"):
		// sway and Wayfire: no portal, Divvy binds the keys over their IPC.
		return true, nil
	case probe.HasDesktop("wayfire"):
		return false, []string{noteWayfireIPC}
	case !portal:
		return false, []string{noteNoPortal}
	case probe.HasDesktop("hyprland"):
		// Its portal ignores the suggested keys: Divvy binds them over Hyprland's IPC, else each
		// shortcut is bound in the Hyprland config.
		if compositorBinds {
			return true, nil
		}
		return true, []string{noteHyprland}
	case probe.HasDesktop("kde"), probe.IsGNOME():
		// They bind the suggested keys once the user confirms them.
		return true, nil
	}
	// sway, Wayfire, COSMIC, niri and labwc list a portal (often Hyprland's, for every wlroots
	// desktop) that cannot deliver shortcuts there.
	return false, []string{noteNoPortal}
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
