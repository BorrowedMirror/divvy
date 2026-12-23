package platform

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The JSON below is the frontend contract.
func TestJSONShapes(t *testing.T) {
	testCases := []struct {
		name     string
		have     any
		expected string
	}{
		{
			"PriceCheckAction",
			Action(PriceCheck),
			`"price_check"`,
		},
		{
			"PinnedPriceCheckAction",
			Action(PriceCheckPinned),
			`"price_check_pinned"`,
		},
		{
			"CompareBuildAction",
			Action(CompareBuild),
			`"compare_build"`,
		},
		{
			"ChatAction",
			ChatAction(2),
			`{"chat":2}`,
		},
		{
			"StashSearchAction",
			StashSearchAction(0),
			`{"stash_search":0}`,
		},
		{
			"HotkeyEvent",
			HotkeyEvent{Action: Action(OpenTrade)},
			`{"action":"open_trade"}`,
		},
		{
			"WindowFound",
			WindowEvent{Type: WindowFound, Info: WindowInfo{Title: "Path of Exile 2", Rect: Rect{1, 2, 3, 4}, Focused: true, NativeID: 9}},
			`{"type":"found","title":"Path of Exile 2","rect":{"x":1,"y":2,"width":3,"height":4},"focused":true,"native_id":9,"fullscreen":false}`,
		},
		{
			"WindowMoved",
			WindowEvent{Type: WindowMoved, Rect: Rect{-5, 0, 10, 10}},
			`{"type":"moved","rect":{"x":-5,"y":0,"width":10,"height":10},"fullscreen":false}`,
		},
		{
			"WindowMovedFullscreen",
			WindowEvent{Type: WindowMoved, Rect: Rect{0, 0, 3440, 1440}, Fullscreen: true},
			`{"type":"moved","rect":{"x":0,"y":0,"width":3440,"height":1440},"fullscreen":true}`,
		},
		{
			"WindowFocusChanged",
			WindowEvent{Type: WindowFocusChanged, Focused: false},
			`{"type":"focus_changed","focused":false}`,
		},
		{
			"WindowLost",
			WindowEvent{Type: WindowLost},
			`{"type":"lost"}`,
		},
		{
			"KeyDown",
			InputEvent{Type: KeyDown, Key: "Escape"},
			`{"type":"key_down","key":"Escape"}`,
		},
		{
			"Wheel",
			InputEvent{Type: Wheel, Delta: -1},
			`{"type":"wheel","delta":-1}`,
		},
		{
			"EmptyCapabilities",
			Capabilities{},
			`{"window_tracking":false,"overlay_always_on_top":false,"overlay_click_through":false,"global_hotkeys":false,"passive_hook":false,"keystroke_injection":false,"clipboard":false,"missing_permissions":[],"notes":[]}`,
		},
		{
			"BackendKind",
			BackendX11,
			`"x11"`,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			b, err := json.Marshal(tc.have)
			require.NoError(t, err)
			assert.JSONEq(t, tc.expected, string(b))
		})
	}
}

func TestJSONRoundTrips(t *testing.T) {
	for _, a := range []HotkeyAction{Action(PriceCheck), Action(OpenSettings), ChatAction(7), StashSearchAction(3)} {
		b, err := json.Marshal(a)
		require.NoError(t, err)
		var back HotkeyAction
		require.NoError(t, json.Unmarshal(b, &back))
		assert.Equal(t, a, back)
	}
	var bad HotkeyAction
	require.Error(t, json.Unmarshal([]byte(`"nope"`), &bad))
	require.Error(t, json.Unmarshal([]byte(`{"chat":1,"stash_search":2}`), &bad))
	require.Error(t, json.Unmarshal([]byte(`"chat"`), &bad))

	for _, e := range []WindowEvent{
		{Type: WindowFound, Info: WindowInfo{Title: "x", Rect: Rect{1, 2, 3, 4}, NativeID: 5}},
		{Type: WindowMoved, Rect: Rect{1, 1, 1, 1}},
		{Type: WindowFocusChanged, Focused: true},
		{Type: WindowLost},
	} {
		b, err := json.Marshal(e)
		require.NoError(t, err)
		var back WindowEvent
		require.NoError(t, json.Unmarshal(b, &back))
		assert.Equal(t, e, back)
	}

	var k BackendKind
	require.NoError(t, json.Unmarshal([]byte(`"wayland"`), &k))
	assert.Equal(t, BackendWayland, k)
	assert.Error(t, json.Unmarshal([]byte(`"Wayland"`), &k))
}

func TestJSONShapesOfRemainingInputEvents(t *testing.T) {
	b, err := json.Marshal(InputEvent{Type: KeyUp, Key: "KeyC"})
	require.NoError(t, err)
	assert.JSONEq(t, `{"type":"key_up","key":"KeyC"}`, string(b))

	b, err = json.Marshal(InputEvent{Type: MouseMove, X: -3, Y: 40})
	require.NoError(t, err)
	assert.JSONEq(t, `{"type":"mouse_move","x":-3,"y":40}`, string(b))
}

func TestJSONRejectsUnknownAndMalformedValues(t *testing.T) {
	_, err := json.Marshal(InputEvent{Type: "tap"})
	require.ErrorContains(t, err, `unknown input event type "tap"`)

	_, err = json.Marshal(WindowEvent{Type: "resized"})
	require.ErrorContains(t, err, `unknown window event type "resized"`)

	var w WindowEvent
	require.ErrorContains(t, json.Unmarshal([]byte(`{"type":"resized"}`), &w), `unknown window event type "resized"`)
	require.Error(t, json.Unmarshal([]byte(`{"type":7}`), &w))

	var a HotkeyAction
	require.ErrorContains(t, json.Unmarshal([]byte(`{"open_trade":1}`), &a), "unknown hotkey action")
	require.Error(t, json.Unmarshal([]byte(`[1]`), &a))
	assert.Equal(t, HotkeyAction{}, a)

	var k BackendKind
	require.Error(t, json.Unmarshal([]byte(`1`), &k))
	assert.Equal(t, BackendKind(""), k)
}
