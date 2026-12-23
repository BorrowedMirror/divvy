package app

import (
	"cmp"
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/BorrowedMirror/divvy/internal/config"
	"github.com/BorrowedMirror/divvy/internal/ipc"
	"github.com/BorrowedMirror/divvy/internal/platform"
)

func hotkeyBindings(s *config.Settings) []platform.Binding {
	all := []platform.Binding{
		{Action: platform.Action(platform.ItemSummary), Chord: s.Hotkeys.ItemSummary},
		{Action: platform.Action(platform.ItemSummaryPinned), Chord: s.Hotkeys.PinnedChord(s.Hotkeys.ItemSummaryPinned, s.Hotkeys.ItemSummary)},
		{Action: platform.Action(platform.OpenSettings), Chord: s.Hotkeys.OpenSettings},
		{Action: platform.Action(platform.OpenTrade), Chord: s.Hotkeys.OpenTrade},
	}
	for i, c := range s.Chat.Commands {
		if strings.TrimSpace(c.Text) != "" {
			all = append(all, platform.Binding{Action: platform.ChatAction(uint8(i)), Chord: c.Chord})
		}
	}
	for i, c := range s.Stash.Searches {
		if strings.TrimSpace(c.Text) != "" {
			all = append(all, platform.Binding{Action: platform.StashSearchAction(uint8(i)), Chord: c.Chord})
		}
	}
	// The newer hotkeys last: registering stops at the first chord another program holds, and their
	// defaults must not cost the others.
	all = append(all,
		platform.Binding{Action: platform.Action(platform.PriceCheck), Chord: s.Hotkeys.PriceCheck},
		platform.Binding{Action: platform.Action(platform.PriceCheckPinned), Chord: s.Hotkeys.PinnedChord(s.Hotkeys.PriceCheckPinned, s.Hotkeys.PriceCheck)})
	if s.Pob.Enabled {
		all = append(all,
			platform.Binding{Action: platform.Action(platform.CompareBuild), Chord: s.Hotkeys.CompareBuild},
			platform.Binding{Action: platform.Action(platform.CompareBuildPinned), Chord: s.Hotkeys.PinnedChord(s.Hotkeys.CompareBuildPinned, s.Hotkeys.CompareBuild)})
	}
	return slices.DeleteFunc(all, func(b platform.Binding) bool { return b.Chord.IsUnbound() })
}

// hotkeysEqual also compares AdvancedCopy, which changes the chord the copy sends.
func hotkeysEqual(a, b *config.Settings) bool {
	return a.Hotkeys.AdvancedCopy == b.Hotkeys.AdvancedCopy &&
		slices.EqualFunc(hotkeyBindings(a), hotkeyBindings(b), func(x, y platform.Binding) bool {
			return x.Action == y.Action && x.Chord.Equal(y.Chord)
		})
}

// RegisterSettingsHotkeys registers every hotkey from the current settings (startup).
func (f *Flow) RegisterSettingsHotkeys() error {
	f.st.applyMu.Lock()
	defer f.st.applyMu.Unlock()
	settings := f.st.Settings()
	return f.registerHotkeys(&settings)
}

func (f *Flow) registerHotkeys(s *config.Settings) error {
	// The caller holds State.applyMu.
	p := f.st.platform
	if p == nil || !p.Capabilities.GlobalHotkeys {
		return nil
	}
	if err := p.Hotkeys.UnregisterAll(); err != nil {
		return ipc.From(err)
	}
	bindings := hotkeyBindings(s)
	if !f.st.pobDetected.Load() {
		bindings = slices.DeleteFunc(bindings, func(b platform.Binding) bool {
			return b.Action.Kind == platform.CompareBuild || b.Action.Kind == platform.CompareBuildPinned
		})
	}
	// One call, so the hotkeys are bound together.
	err := p.Hotkeys.RegisterAll(bindings)
	// Registering still checked the chords; release them again while the game is not focused.
	if f.st.followFocus.Load() && !f.hotkeysWanted() {
		err = cmp.Or(err, p.Hotkeys.UnregisterAll())
	}
	if err != nil {
		return ipc.From(err)
	}
	return nil
}

func (f *Flow) hotkeysWanted() bool {
	if f.st.platform.WindowTracker.IsGameFocused() {
		return true
	}
	// Divvy's own windows too, so Ctrl+Alt+D and the settings hotkey still close what they opened.
	return f.d.Overlay().IsFocused() || f.d.Settings().IsFocused()
}

// focusRecheck is how long after releasing the hotkeys, with a Divvy window open, they are
// checked again.
const focusRecheck = 250 * time.Millisecond

func (f *Flow) recheckHotkeys() {
	// Never schedules another check, so this and SyncHotkeysToFocus cannot loop.
	st := f.st
	if st.platform == nil || !st.followFocus.Load() || !f.hotkeysWanted() {
		return
	}
	st.applyMu.Lock()
	defer st.applyMu.Unlock()
	if !f.hotkeysWanted() {
		return
	}
	slog.Debug("focus recheck", "grab_hotkeys", true)
	settings := st.Settings()
	if err := f.registerHotkeys(&settings); err != nil {
		st.RecordError("hotkeys", err)
	}
}

// SyncHotkeysToFocus grabs the hotkeys while the game or a Divvy window has focus and releases
// them otherwise, so the same keys still work in other apps. The shell also calls it when an
// Divvy window gains or loses focus. Only once the game's focus is tracked; until then the
// hotkeys stay grabbed everywhere.
func (f *Flow) SyncHotkeysToFocus() {
	st := f.st
	p := st.platform
	if p != nil && st.backend == platform.BackendWayland {
		f.syncCompositorKeys()
		return
	}
	if p == nil || !st.followFocus.Load() || !p.Capabilities.GlobalHotkeys {
		return
	}
	st.applyMu.Lock()
	defer st.applyMu.Unlock()
	focused := f.hotkeysWanted()
	slog.Debug("focus changed", "grab_hotkeys", focused)
	if !focused && (st.overlayVisible.Load() || f.d.Settings().IsVisible()) {
		// The game lost focus to a Divvy window that the window manager may not have activated
		// yet (its own focus event can come later, or not at all); look again shortly.
		f.goSafe("hotkey recheck", func() {
			if f.sleep(focusRecheck) {
				f.recheckHotkeys()
			}
		})
	}
	var err error
	if focused {
		settings := st.Settings()
		err = f.registerHotkeys(&settings)
	} else {
		err = p.Hotkeys.UnregisterAll()
	}
	if err != nil {
		st.RecordError("hotkeys", err)
	}
}

// RunHotkeyLoop forwards fired hotkeys to the flows until the event stream closes or ctx is
// done.
func (f *Flow) RunHotkeyLoop(ctx context.Context) {
	p := f.st.platform
	if p == nil {
		return
	}
	events, err := p.Hotkeys.Events()
	if err != nil {
		f.st.RecordError("hotkey events unavailable", err)
		return
	}
	f.goSafe("hotkey loop", func() {
		for {
			select {
			case <-ctx.Done():
				return
			case ev, ok := <-events:
				if !ok {
					return
				}
				// Wayland-native the compositor holds the keys all the time; act on them only
				// while the game or a Divvy window has focus, as elsewhere.
				if f.st.backend == platform.BackendWayland && !f.hotkeysWanted() {
					continue
				}
				f.onHotkey(ev.Action)
			}
		}
	})
}

// syncCompositorKeys holds the hotkeys' keys in the compositor only while the game or a Divvy
// window has focus (Wayland-native), so other applications get them otherwise and the game never
// does.
func (f *Flow) syncCompositorKeys() {
	s, ok := f.st.platform.Hotkeys.(platform.HotkeySuspender)
	if !ok {
		return
	}
	// An open Divvy window keeps them: it may not have taken focus yet, and its hotkey closes it.
	wanted := f.hotkeysWanted() || f.st.overlayVisible.Load() || f.d.Settings().IsVisible()
	s.SuspendHotkeys(!wanted)
}

// PressHotkey does what pressing action's hotkey does (`divvy --trigger`, `divvy --settings`).
func (f *Flow) PressHotkey(action platform.HotkeyAction) { f.onHotkey(action) }

func (f *Flow) onHotkey(action platform.HotkeyAction) {
	st := f.st
	effect := hotkeyEffectFor(action, st.overlayVisible.Load(), f.d.Settings().IsVisible())
	slog.Debug("hotkey", "action", action, "effect", effect.kind)
	switch effect.kind {
	case effectNone:
	case effectItemSummary:
		f.Trigger(effect.pinned)
	case effectPriceCheck:
		f.trigger(effect.pinned, pricesOnly)
	case effectCompareBuild:
		f.trigger(effect.pinned, buildOnly)
	case effectHideOverlay:
		f.hideOverlay()
	case effectShowSettings:
		f.ShowSettings("settings")
	case effectHideSettings:
		f.hideSettings()
	case effectRunChat:
		settings := st.Settings()
		if int(effect.index) < len(settings.Chat.Commands) {
			c := settings.Chat.Commands[effect.index]
			f.runMacro(func() ([]macroStep, error) { return f.chatMacro(c.Text, c.Send) })
		}
	case effectRunStash:
		settings := st.Settings()
		if int(effect.index) < len(settings.Stash.Searches) {
			text := settings.Stash.Searches[effect.index].Text
			f.runMacro(func() ([]macroStep, error) { return stashSteps(text), nil })
		}
	case effectOpenTrade:
		u, ok := st.lastTradeURL()
		if !ok {
			st.RecordError("open on trade site: no price check with a trade search yet", nil)
			return
		}
		if err := f.openTrade(u); err != nil {
			st.RecordError("open on trade site", err)
		}
	}
}
