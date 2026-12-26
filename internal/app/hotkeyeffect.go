package app

import "github.com/BorrowedMirror/divvy/internal/platform"

// hotkeyEffectKind says which [hotkeyEffect] fields are set.
type hotkeyEffectKind int

// The zero value is not an effect.
const (
	effectNone hotkeyEffectKind = iota
	effectItemSummary
	effectPriceCheck
	effectCompareBuild
	effectHideOverlay
	effectShowSettings
	effectHideSettings
	effectOpenTrade
	effectRunChat
	effectRunStash
)

// hotkeyEffect is what a global hotkey press does.
type hotkeyEffect struct {
	kind   hotkeyEffectKind
	pinned bool  // effectItemSummary, effectPriceCheck, effectCompareBuild
	index  uint8 // effectRunChat, effectRunStash
}

func hotkeyEffectFor(action platform.HotkeyAction, overlayOpen, settingsOpen bool) hotkeyEffect {
	// Every hotkey toggles: pressing it while its window is open closes it (like Esc), otherwise
	// it opens it.
	switch action.Kind {
	case platform.ItemSummary, platform.ItemSummaryPinned:
		if overlayOpen {
			return hotkeyEffect{kind: effectHideOverlay}
		}
		return hotkeyEffect{kind: effectItemSummary, pinned: action.Kind == platform.ItemSummaryPinned}
	case platform.PriceCheck, platform.PriceCheckPinned:
		if overlayOpen {
			return hotkeyEffect{kind: effectHideOverlay}
		}
		return hotkeyEffect{kind: effectPriceCheck, pinned: action.Kind == platform.PriceCheckPinned}
	case platform.CompareBuild, platform.CompareBuildPinned:
		if overlayOpen {
			return hotkeyEffect{kind: effectHideOverlay}
		}
		return hotkeyEffect{kind: effectCompareBuild, pinned: action.Kind == platform.CompareBuildPinned}
	case platform.OpenSettings:
		if settingsOpen {
			return hotkeyEffect{kind: effectHideSettings}
		}
		return hotkeyEffect{kind: effectShowSettings}
	case platform.OpenTrade:
		return hotkeyEffect{kind: effectOpenTrade}
	case platform.Chat:
		return hotkeyEffect{kind: effectRunChat, index: action.Index}
	case platform.StashSearch:
		return hotkeyEffect{kind: effectRunStash, index: action.Index}
	}
	return hotkeyEffect{} // an unknown action kind has no effect
}
