package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

func TestNewDocumentRejectsInvalidTOML(t *testing.T) {
	_, err := NewDocument([]byte("league = "))
	var parse *ParseError
	require.ErrorAs(t, err, &parse)
}

func TestMigrateNamesTheTypeOfAMalformedLeague(t *testing.T) {
	testCases := []struct {
		name     string
		have     string
		expected string
	}{
		{"Integer", "league = 3", "expected a string, found integer"},
		{"Float", "league = 1.5", "expected a string, found float"},
		{"Boolean", "league = true", "expected a string, found boolean"},
		{"Array", "league = [\"Standard\"]", "expected a string, found array"},
		{"Datetime", "league = 2026-01-02T03:04:05Z", "expected a string, found datetime"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := migrated(tc.have)
			inv := requireInvalid(t, err, "league")
			assert.Equal(t, tc.expected, inv.Reason)
		})
	}

	_, err := migrated("version = \"1\"")
	assert.Equal(t, "expected an integer, found string", requireInvalid(t, err, "version").Reason)
	_, err = migrated("[version]\na = 1")
	assert.Equal(t, "expected an integer, found table", requireInvalid(t, err, "version").Reason)
}

func TestMigrateV0RejectsANonTableHotkeysSection(t *testing.T) {
	_, err := migrated("hotkey = \"Ctrl+D\"\nhotkeys = 1")
	requireInvalid(t, err, "hotkeys")
}

func TestMigrateV2HotkeysToTheItemSummary(t *testing.T) {
	ctrlD, pinnedD := chord("KeyD", platform.Ctrl), chord("KeyD", platform.Ctrl, platform.Alt)
	ctrlP, none := chord("KeyP", platform.Ctrl), platform.UnboundChord()
	testCases := []struct {
		name          string
		have          string
		summary       platform.Chord
		summaryPinned *platform.Chord
		price         platform.Chord
		pricePinned   *platform.Chord
	}{
		{"NoHotkeys", "", ctrlD, nil, ctrlP, nil},
		{
			"OldDefaults",
			"price_check = {modifiers = [\"ctrl\"], key = \"KeyD\"}\nprice_check_pinned = {modifiers = [\"alt\", \"ctrl\"], key = \"KeyD\"}\n",
			ctrlD, nil, ctrlP, nil,
		},
		{
			"NewPriceKeyTaken",
			"open_settings = {modifiers = [\"ctrl\"], key = \"KeyP\"}\n",
			ctrlD, nil, none, nil,
		},
		{
			"NewPinnedPriceKeyTaken",
			"[[chat.commands]]\ntext = \"/hideout\"\nsend = true\nchord = {modifiers = [\"ctrl\", \"alt\"], key = \"KeyP\"}\n",
			ctrlD, nil, ctrlP, &none,
		},
		{
			"OwnPriceKeysKept",
			"price_check = {modifiers = [], key = \"F2\"}\nprice_check_pinned = {modifiers = [], key = \"F3\"}\n",
			ctrlD, nil, chord("F2"), new(chord("F3")),
		},
		{
			"PinnedPriceFollowsItsOwnKey",
			"price_check = {modifiers = [], key = \"F2\"}\n",
			ctrlD, nil, chord("F2"), nil,
		},
		{
			"PriceKeysCleared",
			"price_check = {modifiers = [], key = \"\"}\nprice_check_pinned = {modifiers = [], key = \"\"}\n",
			none, &none, none, &none,
		},
		{
			"PriceKeyCleared",
			"price_check = {modifiers = [], key = \"\"}\n",
			none, &pinnedD, none, nil,
		},
		{
			"PinnedPriceKeyCleared",
			"price_check_pinned = {modifiers = [], key = \"\"}\n",
			ctrlD, &none, ctrlP, &none,
		},
		{
			"SummaryKeyTaken",
			"price_check = {modifiers = [], key = \"F2\"}\nopen_trade = {modifiers = [\"ctrl\"], key = \"KeyD\"}\n",
			none, &pinnedD, chord("F2"), nil,
		},
		{
			"BothSummaryKeysTaken",
			"price_check = {modifiers = [\"ctrl\", \"alt\"], key = \"KeyD\"}\nprice_check_pinned = {modifiers = [\"ctrl\"], key = \"KeyD\"}\n",
			none, &none, pinnedD, &ctrlD,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := migrated("version = 2\n[hotkeys]\n" + tc.have)
			require.NoError(t, err)
			s, err := decodeDocument(doc)
			require.NoError(t, err)
			require.NoError(t, Validate(&s))
			assert.Equal(t, tc.summary, s.Hotkeys.ItemSummary)
			assert.Equal(t, tc.summaryPinned, s.Hotkeys.ItemSummaryPinned)
			assert.Equal(t, tc.price, s.Hotkeys.PriceCheck)
			assert.Equal(t, tc.pricePinned, s.Hotkeys.PriceCheckPinned)
		})
	}

	_, err := migrated("version = 2\nhotkeys = 1")
	requireInvalid(t, err, "hotkeys")
}
