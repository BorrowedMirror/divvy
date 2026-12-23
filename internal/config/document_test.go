package config

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

func TestProvidersHaveNoBytes(t *testing.T) {
	_, err := mapProvider{}.ReadBytes()
	require.Error(t, err)
	_, err = settingsProvider{DefaultSettings()}.ReadBytes()
	require.Error(t, err)
}

func TestNormalisedFillsEveryNilCollection(t *testing.T) {
	var s Settings
	s.Chat.Commands = []ChatCommand{{Text: "/hideout"}}
	s.Stash.Searches = []StashSearch{{Text: "x"}}
	s.Hotkeys.ItemSummaryPinned = &platform.Chord{}
	n := normalised(s)
	for _, c := range []platform.Chord{
		n.Hotkeys.ItemSummary, *n.Hotkeys.ItemSummaryPinned, n.Hotkeys.PriceCheck, n.Hotkeys.CompareBuild,
		n.Hotkeys.OpenSettings, n.Hotkeys.OpenTrade,
		n.Chat.Commands[0].Chord, n.Stash.Searches[0].Chord,
	} {
		assert.NotNil(t, c.Modifiers)
		assert.Empty(t, c.Modifiers)
	}
	assert.NotNil(t, n.Overlay.ListingColumns)
	assert.NotNil(t, n.Summary.Sections)
	assert.Nil(t, n.Hotkeys.PriceCheckPinned)
	assert.NotNil(t, n.Waystone.Flags)
	assert.Nil(t, s.Chat.Commands[0].Chord.Modifiers, "the input is not modified")

	n = normalised(Settings{})
	assert.NotNil(t, n.Chat.Commands)
	assert.NotNil(t, n.Stash.Searches)
}

func TestZeroSettingsMarshalWithEveryKey(t *testing.T) {
	text := toTOML(t, Settings{})
	for _, want := range []string{"listing_columns = []", "commands = []", "searches = []", "[waystone.flags]", "modifiers = []"} {
		assert.Contains(t, text, want)
	}
}

func TestFixChordsRejectsAMismatchedDocument(t *testing.T) {
	noChord := func(int) platform.Chord { return platform.Chord{} }

	err := fixChords(map[string]any{"chat": map[string]any{"commands": []any{}}}, "chat", "commands", 1, noChord)
	require.EqualError(t, err, "settingsProvider: chat.commands has 0 entries, want 1")

	err = fixChords(map[string]any{}, "stash", "searches", 1, noChord)
	require.EqualError(t, err, "settingsProvider: stash.searches has 0 entries, want 1")

	err = fixChords(map[string]any{"chat": map[string]any{"commands": []any{"x"}}}, "chat", "commands", 1, noChord)
	require.EqualError(t, err, "settingsProvider: chat.commands[0] is not a table")

	entry := map[string]any{"text": "x"}
	require.NoError(t, fixChords(map[string]any{"chat": map[string]any{"commands": []any{entry}}}, "chat", "commands", 1,
		func(int) platform.Chord { return chord("F5", platform.Ctrl) }))
	assert.Equal(t, map[string]any{"modifiers": []any{"ctrl"}, "key": "F5"}, entry["chord"])
}

func TestDescribe(t *testing.T) {
	testCases := []struct {
		name     string
		have     any
		expected string
	}{
		{"Null", nil, "null"},
		{"String", "x", `string "x"`},
		{"Bool", true, "boolean true"},
		{"Integer", int64(-3), "integer -3"},
		{"Float", 1.5, "float 1.5"},
		{"Sequence", []any{1}, "sequence"},
		{"Map", map[string]any{}, "map"},
		{"Other", time.Time{}, "time.Time"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expected, describe(tc.have))
		})
	}
}

func TestDecodeRejectsWrongTypes(t *testing.T) {
	testCases := []struct {
		name     string
		have     string
		expected string
	}{
		{"BoolForUint32", "[overlay]\nauto_hide_ms = true", "invalid type: boolean true, expected uint32"},
		{"TableForUint32", "[overlay.auto_hide_ms]\na = 1", "invalid type: map, expected uint32"},
		{"StringForFloat", "[trade]\nwiden_pct = \"x\"", `invalid type: string "x", expected a number`},
		{"IntegerForEnum", "[trade]\nsellers = 1", "invalid type: integer 1, expected a string"},
		{"MissingChordKey", "[hotkeys.price_check]\nmodifiers = []", "missing field `key`"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := fromTOML(tc.have)
			require.ErrorContains(t, err, tc.expected)
		})
	}
}

func TestStrictHookAcceptsUnsignedIntegers(t *testing.T) {
	s, err := decodeDocument(map[string]any{"overlay": map[string]any{"auto_hide_ms": uint64(250)}})
	require.NoError(t, err)
	assert.EqualValues(t, 250, s.Overlay.AutoHideMS)

	_, err = decodeDocument(map[string]any{"overlay": map[string]any{"auto_hide_ms": uint64(1) << 33}})
	require.ErrorContains(t, err, "out of range for uint32")
}

// encoding/json validates a document before calling UnmarshalJSON, so malformed JSON is
// fed to the decoder directly.
func TestDecodeJSONDocumentRejectsMalformedJSON(t *testing.T) {
	for _, bad := range []string{
		``,
		`{`,
		`{"overlay":{`,
		`{"chat":{"commands":[`,
		`{"overlay":{"opacity":}}`,
		`{"overlay"`,
		`{} {}`,
		`{}]`,
	} {
		_, err := decodeJSONDocument([]byte(bad))
		require.Error(t, err, bad)
	}

	doc, err := decodeJSONDocument([]byte(`{"league":{"league":null},"chat":{"commands":[{"send":true}]}}`))
	require.NoError(t, err)
	assert.Equal(t, map[string]any{
		"league": map[string]any{"league": nil},
		"chat":   map[string]any{"commands": []any{map[string]any{"send": true}}},
	}, doc)
}

func TestSettingsJSONNumbers(t *testing.T) {
	var s Settings
	require.NoError(t, json.Unmarshal([]byte(`{"overlay":{"auto_hide_ms":250},"trade":{"widen_pct":1e1}}`), &s))
	assert.EqualValues(t, 250, s.Overlay.AutoHideMS)
	assert.InDelta(t, 10.0, s.Trade.WidenPct, 0)

	require.Error(t, json.Unmarshal([]byte(`{"overlay":{"auto_hide_ms":1e3}}`), &s), "an exponent is a float")
	require.Error(t, json.Unmarshal([]byte(`{"overlay":{"auto_hide_ms":99999999999999999999}}`), &s), "beyond int64 is a float")
}
