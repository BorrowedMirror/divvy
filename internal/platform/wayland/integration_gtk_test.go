//go:build linux && cgo && gtk3 && waylandtest

package wayland

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

// waitFor iterates the GTK main loop until cond holds.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		gtkTestIterate()
		time.Sleep(10 * time.Millisecond)
	}
	gtkTestIterate()
}

// inTree reports whether sway lists a window titled title as a toplevel (layer surfaces are not
// in the tree).
func inTree(t *testing.T, title string) bool {
	t.Helper()
	gtkTestIterate()
	return strings.Contains(swaymsg(t, "get_tree"), `"name": "`+title+`"`)
}

// layerShellScenario turns GTK windows into layer surfaces, both before realisation (a Wails
// window created hidden) and after (one already shown: hide + unrealise first).
func layerShellScenario(t *testing.T, parts platform.Parts) {
	t.Helper()
	require.True(t, gtkTestInit(), "gtk_init on the headless sway display")

	// Control: a plain toplevel shows up in sway's tree.
	plain := gtkTestWindow("divvy-plain")
	gtkTestShow(plain)
	waitFor(t, "plain toplevel in tree", func() bool { return inTree(t, "divvy-plain") })

	// The virtual keyboard's chords reach the focused client with their modifiers.
	if vk, ok := parts.InputSimulator.(*virtualKeyboard); ok && vk.ready() {
		gtkTestWatchKeys(plain)
		require.NoError(t, parts.InputSimulator.SendChord(platform.NewChord("KeyC", platform.Ctrl)))
		waitFor(t, "Ctrl+C delivered", func() bool { n, ctrl, _, _ := gtkTestLastKey(); return n == "c" && ctrl })
		require.NoError(t, parts.InputSimulator.SendChord(platform.NewChord("F5", platform.Ctrl, platform.Shift)))
		// (Ctrl+Alt+F5 would be XF86Switch_VT_5 in the default keymap.)
		waitFor(t, "Ctrl+Shift+F5 delivered", func() bool {
			n, ctrl, shift, alt := gtkTestLastKey()
			return n == "F5" && ctrl && shift && !alt
		})
		require.NoError(t, parts.InputSimulator.SendChord(platform.NewChord("KeyV")))
		waitFor(t, "bare v delivered", func() bool { n, ctrl, _, _ := gtkTestLastKey(); return n == "v" && !ctrl })
	}

	// Unrealised window, like Wails' Hidden overlay: Prepare, then show.
	ov := gtkTestWindow("divvy-layer")
	require.False(t, gtkTestRealized(ov))
	w, err := parts.Overlay(ov)
	require.NoError(t, err)
	lo := w.(*layerOverlay)
	require.NoError(t, w.Prepare())
	assert.True(t, lo.isLayer())
	require.NoError(t, w.Prepare(), "idempotent")
	require.NoError(t, w.SetClickThrough(true))
	require.NoError(t, w.ShowAt(platform.Rect{X: 1000, Y: 100, Width: 300, Height: 200}))
	waitFor(t, "layer surface mapped", lo.isMapped)
	assert.False(t, inTree(t, "divvy-layer"), "a layer surface is not a toplevel")
	require.NoError(t, w.SetClickThrough(false))

	// Covering the output: the surface takes the output's size; back against the edge, the
	// size it is given.
	coverer, ok := w.(platform.OutputCoverer)
	require.True(t, ok)
	assert.True(t, coverer.CanCoverOutput())
	require.NoError(t, coverer.MoveToOutput(0, 0))
	require.NoError(t, coverer.CoverOutput(true, platform.KeyboardExclusive))
	waitFor(t, "layer surface covers the output", func() bool { width, height := gtkTestSize(ov); return width > 300 && height > 200 })
	require.NoError(t, coverer.CoverOutput(false, platform.KeyboardNone))
	require.NoError(t, w.(platform.Resizer).Resize(300, 200))
	require.NoError(t, w.(platform.Resizer).Resize(0, 200), "an empty size is ignored")
	waitFor(t, "layer surface back to its size", func() bool { width, height := gtkTestSize(ov); return width == 300 && height == 200 })

	// Hidden while covering, then shown at card size (a pinned panel after an unpinned one): the
	// compositor would end the connection if the surface came back 0x0 without opposite anchors.
	require.NoError(t, coverer.CoverOutput(true, platform.KeyboardExclusive))
	require.NoError(t, w.Hide())
	waitFor(t, "covering surface unmapped", func() bool { return !lo.isMapped() })
	require.NoError(t, coverer.CoverOutput(false, platform.KeyboardNone))
	require.NoError(t, w.(platform.Resizer).Resize(300, 200))
	gtkTestShow(ov)
	waitFor(t, "card surface mapped again", lo.isMapped)
	waitFor(t, "card surface at its size", func() bool { width, height := gtkTestSize(ov); return width == 300 && height == 200 })

	// Hidden at card size, then shown covering (an unpinned panel after a pinned one).
	require.NoError(t, w.Hide())
	waitFor(t, "card surface unmapped", func() bool { return !lo.isMapped() })
	require.NoError(t, coverer.CoverOutput(true, platform.KeyboardExclusive))
	gtkTestShow(ov)
	waitFor(t, "covering surface mapped", lo.isMapped)
	waitFor(t, "shown surface covers the output", func() bool { width, height := gtkTestSize(ov); return width > 300 && height > 200 })
	require.NoError(t, coverer.CoverOutput(true, platform.KeyboardOnDemand))
	assert.Equal(t, platform.KeyboardExclusive, lo.keyboardMode())
	require.NoError(t, w.Hide())
	waitFor(t, "exclusive surface unmapped", func() bool { return !lo.isMapped() })
	require.NoError(t, coverer.CoverOutput(true, platform.KeyboardOnDemand))
	assert.Equal(t, platform.KeyboardOnDemand, lo.keyboardMode())
	gtkTestShow(ov)
	waitFor(t, "on-demand surface mapped", lo.isMapped)
	require.NoError(t, coverer.CoverOutput(true, platform.KeyboardExclusive))
	waitFor(t, "focused once exclusive", func() bool { return gtkTestFocused(ov) })
	// Pinned: the covering surface takes input only where the card is.
	require.NoError(t, coverer.CoverOutput(true, platform.KeyboardNone))
	require.NoError(t, coverer.SetInputRegion(platform.Rect{X: 100, Y: 50, Width: 300, Height: 200}))
	require.NoError(t, coverer.SetInputRegion(platform.Rect{}))
	require.NoError(t, coverer.CoverOutput(false, platform.KeyboardNone))

	anchorer, ok := w.(platform.LayerAnchorer)
	require.True(t, ok)
	require.NoError(t, anchorer.AnchorLayer(false, 10, 20))
	require.NoError(t, w.RaiseAbove(0))
	require.NoError(t, w.Activate())
	require.NoError(t, w.Hide())
	waitFor(t, "layer surface unmapped", func() bool { return !lo.isMapped() })

	// Realised and shown first (as if Wails had shown it): Prepare hides and unrealises it.
	late := gtkTestWindow("divvy-late")
	gtkTestShow(late)
	waitFor(t, "late toplevel in tree", func() bool { return inTree(t, "divvy-late") })
	w2, err := parts.Overlay(late)
	require.NoError(t, err)
	require.NoError(t, w2.Prepare())
	assert.False(t, gtkTestRealized(late), "unrealised to attach layer-shell")
	lo2 := w2.(*layerOverlay)
	assert.True(t, lo2.isLayer())
	gtkTestShow(late) // Wails' show: realize + show_all
	waitFor(t, "late layer surface mapped", lo2.isMapped)
	waitFor(t, "late window gone from tree", func() bool { return !inTree(t, "divvy-late") })
	assert.True(t, gtkTestHasGdkWindow(late))

	// A window that is not a layer surface cannot be anchored.
	w3, err := parts.Overlay(plain)
	require.NoError(t, err)
	assert.Error(t, w3.(platform.LayerAnchorer).AnchorLayer(true, 0, 0))
}

// gameFocusScenario opens a toplevel titled like the game, then another that takes focus from
// it, then makes the game fullscreen: sway lists its windows (wlr-foreign-toplevel-management),
// so the tracker reports the game on its output, then each change, though never where on the
// output the window is.
func gameFocusScenario(t *testing.T, parts platform.Parts) {
	t.Helper()
	assert.False(t, containsText(parts.Capabilities.Notes, "No foreign-toplevel"), "%+v", parts.Capabilities)
	_, found := parts.WindowTracker.GameWindow()
	assert.False(t, found, "no game window yet")
	events, err := parts.WindowTracker.Subscribe(t.Context())
	require.NoError(t, err)

	// Steam's Properties dialog for the game carries the game's title.
	steam := gtkTestWindow(platform.GameWindowTitle)
	gtkTestShowAs(steam, "steam")
	waitFor(t, "Steam's dialog in tree", func() bool {
		gtkTestIterate()
		return strings.Contains(swaymsg(t, "get_tree"), `"app_id": "steam"`)
	})
	listed, err := openToplevels("", platform.GameWindowTitle)
	require.NoError(t, err)
	assert.Nil(t, listed.game(), "Steam's dialog is not the game")
	listed.close()
	gtkTestDestroy(steam)

	game := gtkTestWindow(platform.GameWindowTitle)
	gtkTestShow(game)
	// Found on its output, focused as it opened.
	ev := nextEvent(t, events, func(ev platform.WindowEvent) bool { return ev.Type == platform.WindowFound })
	rect := ev.Info.Rect
	assert.Positive(t, rect.Width, "the game's output")
	assert.Positive(t, rect.Height, "the game's output")
	assert.True(t, ev.Info.Focused)
	g, ok := parts.WindowTracker.GameWindow()
	require.True(t, ok)
	assert.Equal(t, rect, g.Rect)

	// Divvy started (again) with the game already open finds it on its output at once: the
	// compositor only names outputs the client has bound before it lists the windows.
	again, err := openToplevels("", platform.GameWindowTitle)
	require.NoError(t, err)
	already := again.game()
	again.close()
	require.NotNil(t, already, "the game window already open")
	assert.Equal(t, rect, already.Rect)
	assert.True(t, parts.WindowTracker.IsGameFocused())

	other := gtkTestWindow("divvy-other")
	gtkTestShow(other)
	nextEvent(t, events, func(ev platform.WindowEvent) bool { return ev.Type == platform.WindowFocusChanged && !ev.Focused })
	assert.False(t, parts.WindowTracker.IsGameFocused())

	// Under Proton the game opens reaching onto the next output, then leaves only that one.
	swayRun(t, "create_output")
	swayRun(t, gameCriteria+" floating enable, move absolute position "+strconv.Itoa(int(rect.X)+int(rect.Width)-50)+" 100")
	nextEvent(t, events, func(ev platform.WindowEvent) bool { return ev.Type == platform.WindowMoved && ev.Rect != rect })
	swayRun(t, gameCriteria+" move absolute position "+strconv.Itoa(int(rect.X)+100)+" 100")
	nextEvent(t, events, func(ev platform.WindowEvent) bool {
		require.NotEqual(t, platform.WindowLost, ev.Type, "still on the first output")
		return ev.Type == platform.WindowMoved && ev.Rect == rect
	})

	// Last: sway gives no other window focus over a fullscreen one.
	gtkTestFullscreen(game)
	ev = nextEvent(t, events, func(ev platform.WindowEvent) bool { return ev.Type == platform.WindowMoved })
	assert.True(t, ev.Fullscreen)
	assert.Equal(t, rect, ev.Rect, "still the same output")
}

const gameCriteria = `[title="^` + platform.GameWindowTitle + `$"]`

func swayRun(t *testing.T, command string) {
	t.Helper()
	out, err := exec.Command("swaymsg", command).CombinedOutput()
	require.NoError(t, err, "%s: %s", command, out)
}

// nextEvent iterates the GTK main loop until the tracker sends an event that matches.
func nextEvent(t *testing.T, events <-chan platform.WindowEvent, match func(platform.WindowEvent) bool) platform.WindowEvent {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case ev, ok := <-events:
			require.True(t, ok, "tracker stopped")
			if match(ev) {
				return ev
			}
		default:
			gtkTestIterate()
			time.Sleep(10 * time.Millisecond)
		}
	}
	t.Fatal("no matching window event within 5s")
	return platform.WindowEvent{}
}
