package app

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

func TestHotkeysToggleTheirWindow(t *testing.T) {
	a := platform.Action
	testCases := []struct {
		name         string
		action       platform.HotkeyAction
		overlayOpen  bool
		settingsOpen bool
		expected     hotkeyEffect
	}{
		{
			"ItemSummaryOpensOverlay",
			a(platform.ItemSummary),
			false,
			false,
			hotkeyEffect{kind: effectItemSummary},
		},
		{
			"PinnedItemSummaryOpensPinnedOverlay",
			a(platform.ItemSummaryPinned),
			false,
			false,
			hotkeyEffect{kind: effectItemSummary, pinned: true},
		},
		{
			"ItemSummaryHidesOpenOverlay",
			a(platform.ItemSummaryPinned),
			true,
			false,
			hotkeyEffect{kind: effectHideOverlay},
		},
		{
			"PriceCheckOpensOverlay",
			a(platform.PriceCheck),
			false,
			false,
			hotkeyEffect{kind: effectPriceCheck, pinned: false},
		},
		{
			"PinnedPriceCheckOpensPinnedOverlay",
			a(platform.PriceCheckPinned),
			false,
			true,
			hotkeyEffect{kind: effectPriceCheck, pinned: true},
		},
		{
			"PriceCheckHidesOpenOverlay",
			a(platform.PriceCheck),
			true,
			false,
			hotkeyEffect{kind: effectHideOverlay},
		},
		{
			"PinnedPriceCheckHidesOpenOverlay",
			a(platform.PriceCheckPinned),
			true,
			false,
			hotkeyEffect{kind: effectHideOverlay},
		},
		{
			"CompareBuildOpensOverlay",
			a(platform.CompareBuild),
			false,
			false,
			hotkeyEffect{kind: effectCompareBuild},
		},
		{
			"PinnedCompareBuildOpensPinnedOverlay",
			a(platform.CompareBuildPinned),
			false,
			false,
			hotkeyEffect{kind: effectCompareBuild, pinned: true},
		},
		{
			"CompareBuildHidesOpenOverlay",
			a(platform.CompareBuild),
			true,
			false,
			hotkeyEffect{kind: effectHideOverlay},
		},
		{
			"OpenSettingsShowsSettings",
			a(platform.OpenSettings),
			true,
			false,
			hotkeyEffect{kind: effectShowSettings},
		},
		{
			"OpenSettingsHidesOpenSettings",
			a(platform.OpenSettings),
			false,
			true,
			hotkeyEffect{kind: effectHideSettings},
		},
		{
			"OpenTradeOpensTrade",
			a(platform.OpenTrade),
			true,
			true,
			hotkeyEffect{kind: effectOpenTrade},
		},
		{
			"ChatActionRunsChat",
			platform.ChatAction(2),
			true,
			true,
			hotkeyEffect{kind: effectRunChat, index: 2},
		},
		{
			"StashSearchActionRunsStash",
			platform.StashSearchAction(0),
			false,
			false,
			hotkeyEffect{kind: effectRunStash, index: 0},
		},
		{
			"UnknownActionDoesNothing",
			a("bogus"),
			false,
			false,
			hotkeyEffect{},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expected, hotkeyEffectFor(tc.action, tc.overlayOpen, tc.settingsOpen))
		})
	}
}
