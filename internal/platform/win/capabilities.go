package win

import "github.com/BorrowedMirror/divvy/internal/platform"

func capabilities() platform.Capabilities {
	// Everything is available without extra permissions. GlobalHotkeys and Clipboard are left for
	// the shell, which provides both from Wails.
	return platform.Capabilities{
		WindowTracking:      true,
		OverlayAlwaysOnTop:  true,
		OverlayClickThrough: true,
		PassiveHook:         true,
		KeystrokeInjection:  true,
		// The two real-world failure modes.
		Notes: []string{
			"If Path of Exile 2 runs as administrator, Divvy must too: Windows (UIPI) blocks " +
				"injected Ctrl+C into elevated windows.",
			"Use windowed or borderless fullscreen; exclusive fullscreen hides the overlay.",
		},
	}
}
