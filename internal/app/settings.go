package app

import (
	"fmt"
	"math"
	"strings"

	"github.com/BorrowedMirror/divvy/internal/autostart"
	"github.com/BorrowedMirror/divvy/internal/config"
	"github.com/BorrowedMirror/divvy/internal/ipc"
	"github.com/BorrowedMirror/divvy/internal/platform"
)

// Logical px, for the settings window when it is not bound to the game; settingsRadius matches
// web/src/index.css.
const settingsWidth, settingsHeight, settingsRadius = 900.0, 680.0, 12.0

// ShowSettings shows the settings window on route (`settings`, `diagnostics`, `onboarding`).
// The window is always borderless: the page draws its own title bar and close button.
//
// With a tracked game window the settings become an overlay that covers the game exactly
// (transparent backdrop, card centred, kept above the game); Wayland-native, where the game
// window's position is unknown, they cover the whole output instead. Otherwise the window is
// the card itself, with rounded corners and a title bar to drag it by.
func (f *Flow) ShowSettings(route string) {
	f.dismissNotice()
	st := f.st
	w := f.d.Settings()
	g, overlay := f.gameWindow()
	if st.backend == platform.BackendWayland {
		f.toGameOutput(w)
	}
	covering := st.backend == platform.BackendWayland && f.d.CoverOutput(w, true, true)
	overlay = overlay || covering
	wasOverlay := st.settingsOverlay.Swap(overlay)
	w.SetFrameless(true)
	if overlay {
		w.SetSkipTaskbar(true)
		f.d.SetUtility(w, true)
		f.d.RoundWindow(w, 0, 0, 0)
		if !covering {
			f.coverGame(w, g.Rect, g.Fullscreen)
		}
	} else {
		if wasOverlay {
			f.d.SetUtility(w, false)
			f.d.SetFullscreen(w, false)
			w.SetAlwaysOnTop(false)
			w.SetSkipTaskbar(false)
			w.SetLogicalSize(settingsWidth, settingsHeight)
			w.Center()
		}
		f.roundSettings(w)
	}
	overlayFlag := "0"
	if overlay {
		overlayFlag = "1"
	}
	w.ExecJS(fmt.Sprintf("document.documentElement.dataset.overlay = '%s'; %s; window.location.hash = '#/%s'",
		overlayFlag, settingsDimmedJS(overlay && st.panelDimmed.Load()), route))
	w.Show()
	if !overlay {
		w.Focus()
		return
	}
	if covering {
		// A layer surface above every window, which takes the keyboard while it covers.
		return
	}
	if err := f.d.BringToFront(w, new(g.NativeID), true); err != nil {
		st.RecordError("settings raise", err)
	}
}

// SettingsResized recuts the rounded corners of the settings window after it was resized (the
// window manager can resize the borderless window); over the game the window is not rounded.
func (f *Flow) SettingsResized() {
	if w := f.d.Settings(); !f.st.settingsOverlay.Load() && w.IsVisible() {
		f.roundSettings(w)
	}
}

func (f *Flow) roundSettings(w Window) {
	_, _, width, height := w.Bounds()
	f.d.RoundWindow(w, width, height, physical(settingsRadius, w.ScaleFactor()))
}

func (f *Flow) hideSettings() { f.d.Settings().Hide() }

func (f *Flow) showSettingsTab(tab string) error {
	// Lowercase ASCII letters only, so the tab cannot change the route.
	if tab == "" || len(tab) > 20 || strings.IndexFunc(tab, func(r rune) bool { return r < 'a' || r > 'z' }) >= 0 {
		return ipc.NewError(ipc.KindInternal, "unknown settings tab")
	}
	f.ShowSettings("settings?tab=" + tab)
	return nil
}

func (f *Flow) applySettings(next config.Settings) (config.Settings, error) {
	// Writes the settings file and re-registers the hotkeys: call it off the UI thread.
	st := f.st
	if err := config.Validate(&next); err != nil {
		return config.Settings{}, ipc.From(err)
	}
	st.applyMu.Lock()
	defer st.applyMu.Unlock()
	previous := st.Settings()
	hotkeysChanged := !hotkeysEqual(&previous, &next)
	rollback := func(what string, err error) error {
		if hotkeysChanged {
			if re := f.registerHotkeys(&previous); re != nil {
				st.RecordError("hotkey rollback failed", re)
			}
		}
		st.RecordError(what, err)
		return err
	}
	if hotkeysChanged {
		if err := f.registerHotkeys(&next); err != nil {
			return config.Settings{}, rollback("register hotkeys", err)
		}
	}
	sources, err := st.priceSources().updated(&next)
	if err != nil {
		return config.Settings{}, rollback("price sources", ipc.Errorf(ipc.KindConfig, "%w", err))
	}
	if previous.UI.Autostart != next.UI.Autostart {
		if err := autostart.Set(next.UI.Autostart); err != nil {
			return config.Settings{}, rollback("start at login", ipc.Errorf(ipc.KindPlatform, "start at login: %w", err))
		}
	}
	if st.paths != nil {
		if err := config.Save(*st.paths, &next); err != nil {
			return config.Settings{}, rollback("save settings", ipc.From(err))
		}
	}
	st.setPriceSources(sources)
	st.setSettings(next.Clone())
	if previous.UI.Language != next.UI.Language {
		f.d.RelabelTray(next.UI.Language)
	}
	if math.Abs(previous.Overlay.Scale-next.Overlay.Scale) > 1e-12 {
		f.ApplyPanelScale(next.Overlay.Scale)
	}
	f.emit(ipc.EventSettingsChanged, ipc.SettingsChanged{Settings: next.Clone()})
	return next, nil
}
