//go:build linux

package wayland

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

func TestRequiresWaylandDisplay(t *testing.T) {
	_, err := New(Options{Probe: platform.EnvProbe{OS: "linux"}})
	require.ErrorIs(t, err, platform.ErrUnsupported)
}

func TestOverlayOverNilHandleIsUnsupported(t *testing.T) {
	parts, err := New(testOptions(platform.EnvProbe{OS: "linux", WaylandDisplay: "divvy-no-such-display"}))
	require.NoError(t, err)
	_, err = parts.Overlay(unsafe.Pointer(nil))
	require.ErrorIs(t, err, platform.ErrUnsupported)
}

// testOptions points the virtual keyboard at a display that does not exist and turns ydotool
// off.
func testOptions(probe platform.EnvProbe) Options {
	return Options{Probe: probe, display: "divvy-no-such-display", noYdotool: true}
}

func TestUnreachableCompositorReportsItself(t *testing.T) {
	parts, err := New(testOptions(platform.EnvProbe{OS: "linux", WaylandDisplay: "x", Desktop: "sway"}))
	require.NoError(t, err)
	assert.Equal(t, platform.BackendWayland, parts.Kind)
	caps := parts.Capabilities
	assert.False(t, caps.WindowTracking || caps.PassiveHook || caps.GlobalHotkeys || caps.Clipboard)
	// sway is plausible: available on demand, retried on each copy.
	assert.True(t, caps.KeystrokeInjection)
	// Not necessarily the last note: a wl-clipboard note follows when it is not installed.
	assert.True(t, slices.ContainsFunc(caps.Notes, func(n string) bool { return strings.Contains(n, "retried on each copy") }),
		"notes: %q", caps.Notes)
	assert.Nil(t, parts.Cursor)
	assert.Nil(t, parts.ActivateWindow)

	_, found := parts.WindowTracker.GameWindow()
	assert.False(t, found)
	assert.True(t, parts.WindowTracker.IsGameFocused())
	_, err = parts.WindowTracker.Subscribe(t.Context())
	require.ErrorIs(t, err, platform.ErrUnsupported)
	_, err = parts.InputListener.Start(t.Context())
	require.ErrorIs(t, err, platform.ErrUnsupported)

	// GNOME: implausible and no ydotool, so unsupported.
	parts, err = New(testOptions(platform.EnvProbe{OS: "linux", WaylandDisplay: "x", Desktop: "GNOME"}))
	require.NoError(t, err)
	assert.False(t, parts.Capabilities.KeystrokeInjection)
	err = parts.InputSimulator.SendChord(platform.NewChord("KeyC", platform.Ctrl))
	require.ErrorIs(t, err, platform.ErrUnsupported)
}

type countingSim struct{ n int }

func (c *countingSim) SendChord(platform.Chord) error { c.n++; return nil }

func TestLazyVirtualKeyboardRetriesAndUsesFallback(t *testing.T) {
	vk := &virtualKeyboard{display: "divvy-no-such-display"}
	chord := platform.NewChord("KeyC", platform.Ctrl)
	require.Error(t, vk.ensureReady())
	err := vk.SendChord(chord)
	require.ErrorIs(t, err, platform.ErrBackend, "retried, still failing")
	assert.False(t, vk.ready())
	err = vk.SendChord(platform.NewChord("NoSuchKey"))
	require.ErrorIs(t, err, platform.ErrInvalidChord)

	fallback := &countingSim{}
	vk = &virtualKeyboard{display: "divvy-no-such-display", fallback: fallback}
	require.NoError(t, vk.SendChord(chord))
	require.NoError(t, vk.SendChord(chord))
	assert.Equal(t, 2, fallback.n)
}

func TestVirtualKeyboardWaitsForTheHotkeyReleaseBeforeTyping(t *testing.T) {
	var order []string
	fallback := &recordingSim{record: func() { order = append(order, "typed") }}
	vk := &virtualKeyboard{display: "divvy-no-such-display", fallback: fallback, beforeKeys: func() { order = append(order, "released") }}
	require.NoError(t, vk.SendChord(platform.NewChord("KeyC", platform.Ctrl)))
	assert.Equal(t, []string{"released", "typed"}, order)

	order = nil
	require.ErrorIs(t, vk.SendChord(platform.NewChord("NoSuchKey")), platform.ErrInvalidChord)
	assert.Empty(t, order, "an invalid chord neither waits nor types")
}

type recordingSim struct{ record func() }

func (r *recordingSim) SendChord(platform.Chord) error { r.record(); return nil }

// fakeCommands puts executables named names, which record their arguments to name.args, on
// PATH.
func fakeCommands(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, n := range names {
		script := "#!/bin/sh\necho \"$@\" > " + filepath.Join(dir, n+".args") + "\n"
		require.NoError(t, os.WriteFile(filepath.Join(dir, n), []byte(script), 0o755))
	}
	t.Setenv("PATH", dir)
	return dir
}

func TestNewWiresShortcutsYdotoolAndWLClipboard(t *testing.T) {
	bin := fakeCommands(t, "ydotool", "wl-paste", "wl-copy")
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)

	opts := Options{Probe: platform.EnvProbe{OS: "linux", WaylandDisplay: "x", Desktop: "sway"}, LayerHotkeys: true, display: "divvy-no-such-display"}
	parts, err := New(opts)
	require.NoError(t, err)

	shortcuts, ok := parts.HotkeyHost.(*Shortcuts)
	require.True(t, ok, "%T", parts.HotkeyHost)
	keys, ok := shortcuts.keys.(*layerKeys)
	require.True(t, ok, "%T", shortcuts.keys)
	assert.Same(t, keys, parts.InputListener, "the layer is the passive hook too")
	assert.True(t, parts.Capabilities.PassiveHook)
	assert.Contains(t, parts.Capabilities.Notes, noteLayer)

	clip, ok := parts.Clipboard.(*wlClipboard)
	require.True(t, ok, "%T", parts.Clipboard)
	assert.Equal(t, filepath.Join(bin, "wl-paste"), clip.paste)
	assert.False(t, slices.ContainsFunc(parts.Capabilities.Notes, func(n string) bool { return strings.Contains(n, "wl-clipboard") }))

	// Without a virtual keyboard, ydotool types the chord, once the hotkey is released.
	assert.True(t, parts.Capabilities.KeystrokeInjection)
	require.NoError(t, parts.InputSimulator.SendChord(platform.NewChord("KeyC", platform.Ctrl)))
	args, err := os.ReadFile(filepath.Join(bin, "ydotool.args"))
	require.NoError(t, err)
	assert.Equal(t, "key 29:1 46:1 46:0 29:0\n", string(args))

	// A layer that cannot be installed does not fail New.
	file := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	t.Setenv("XDG_DATA_HOME", file)
	parts, err = New(opts)
	require.NoError(t, err)
	assert.IsType(t, &Shortcuts{}, parts.HotkeyHost)
}

func TestNewNotesAMissingWLClipboard(t *testing.T) {
	fakeCommands(t, "ydotool")
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	parts, err := New(Options{Probe: platform.EnvProbe{OS: "linux", WaylandDisplay: "x", Desktop: "sway"}, LayerHotkeys: true, display: "divvy-no-such-display"})
	require.NoError(t, err)
	assert.Nil(t, parts.Clipboard)
	assert.True(t, slices.ContainsFunc(parts.Capabilities.Notes, func(n string) bool { return strings.Contains(n, "wl-clipboard") }))
}
