//go:build linux && x11test

package x11

import (
	"context"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

func requirePrivateServer(t *testing.T) {
	t.Helper()
	if os.Getenv("DIVVY_X11TEST_DISPLAY") != "" {
		t.Skip("needs a private Xvfb")
	}
}

// Named rather than a closure so that waitBlockedSending can find this goroutine's stack.
func trackUntilDone(ctx context.Context, conn *xConn, events <-chan xgb.Event, out chan<- platform.WindowEvent, done chan<- struct{}) {
	trackEvents(ctx, conn, events, out)
	close(done)
}

func waitBlockedSending(t *testing.T) {
	t.Helper()
	// Only the stack shows the send is blocked; once it is, a cancel can only end that send.
	require.Eventually(t, func() bool {
		buf := make([]byte, 1<<20)
		buf = buf[:runtime.Stack(buf, true)]
		for g := range strings.SplitSeq(string(buf), "\n\n") {
			// A send without its ctx case compiles to a plain channel send, which must still
			// get as far as the cancel to fail there.
			parked := strings.Contains(g, "[select") || strings.Contains(g, "[chan send")
			if parked && strings.Contains(g, "x11.trackEvents.func1(") && strings.Contains(g, "x11.trackUntilDone(") {
				return true
			}
		}
		return false
	}, 10*time.Second, time.Millisecond, "trackEvents never blocked sending")
}

func setProperty8(t *testing.T, x *xConn, win xproto.Window, prop, typ xproto.Atom, value string) {
	t.Helper()
	require.NoError(t, xproto.ChangePropertyChecked(x.c, xproto.PropModeReplace, win, prop, typ, 8, uint32(len(value)), []byte(value)).Check())
}

func mapWindow(t *testing.T, x *xConn, win xproto.Window) {
	t.Helper()
	require.NoError(t, xproto.MapWindowChecked(x.c, win).Check())
}

func focus(t *testing.T, x *xConn, win xproto.Window) {
	t.Helper()
	require.NoError(t, xproto.SetInputFocusChecked(x.c, xproto.InputFocusParent, win, xproto.TimeCurrentTime).Check())
}

func blankKeysym(t *testing.T, x *xConn, sym uint32) {
	t.Helper()
	km, err := keyboardMapping(x)
	require.NoError(t, err)
	for i := 0; i*km.per < len(km.syms); i++ {
		row := km.syms[i*km.per : (i+1)*km.per]
		hit := false
		for j, s := range row {
			if s == sym {
				row[j], hit = 0, true
			}
		}
		if !hit {
			continue
		}
		syms := make([]xproto.Keysym, len(row))
		for j, s := range row {
			syms[j] = xproto.Keysym(s)
		}
		require.NoError(t, xproto.ChangeKeyboardMappingChecked(x.c, 1, xproto.Keycode(int(km.min)+i), byte(km.per), syms).Check())
	}
	km, err = keyboardMapping(x)
	require.NoError(t, err)
	_, ok := km.keycode(sym)
	require.False(t, ok, "keysym %#x still mapped", sym)
}

func nextEvent[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case ev, ok := <-ch:
		require.True(t, ok, "channel closed waiting for %s", what)
		return ev
	case <-time.After(10 * time.Second):
		require.FailNow(t, "timed out waiting for "+what)
	}
	var zero T
	return zero
}

func requireClosed[T any](t *testing.T, ch <-chan T, what string) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
		case <-deadline:
			require.FailNow(t, what+" never closed")
		}
	}
}

// TestX11WithoutWindowManager covers what a bare X server leaves to the client: the game found by
// walking the window tree (no _NET_CLIENT_LIST), focus from the input focus (no
// _NET_ACTIVE_WINDOW), ICCCM WM_NAME titles, and the X server going away.
func TestX11WithoutWindowManager(t *testing.T) {
	requirePrivateServer(t)
	display, server := privateXserver(t, false)
	x, err := connect(display, nil)
	require.NoError(t, err)
	t.Cleanup(x.close)
	require.NoError(t, x.useExtension("XTEST"))

	decoy := createWindow(t, x, x.root, 0, 0, 10, 10)
	setProperty8(t, x, decoy, xproto.AtomWmName, xproto.AtomString, platform.GameWindowTitle)
	frame := createWindow(t, x, x.root, 100, 50, 660, 500)
	game := createWindow(t, x, frame, 10, 20, 640, 480)
	setProperty8(t, x, game, xproto.AtomWmName, xproto.AtomString, platform.GameWindowTitle)
	inner := createWindow(t, x, game, 0, 0, 100, 100)
	mapWindow(t, x, inner)
	mapWindow(t, x, game)
	mapWindow(t, x, frame)

	tr := newTracker(x, display)

	t.Run("FindsTheGameInAReparentingFrame", func(t *testing.T) {
		info, ok := tr.GameWindow()
		require.True(t, ok)
		assert.Equal(t, platform.WindowInfo{
			Title:    platform.GameWindowTitle,
			Rect:     platform.Rect{X: 110, Y: 70, Width: 640, Height: 480},
			NativeID: uint64(game),
		}, info, "the unmapped decoy is skipped")
	})

	t.Run("FocusFromTheInputFocus", func(t *testing.T) {
		focus(t, x, inner)
		assert.True(t, tr.IsGameFocused(), "a focused child of the game counts")
		focus(t, x, frame)
		assert.False(t, tr.IsGameFocused(), "the frame above the game does not")
		for _, none := range []xproto.Window{xproto.InputFocusNone, xproto.InputFocusPointerRoot} {
			focus(t, x, none)
			assert.False(t, tr.IsGameFocused())
		}
		_, ok := x.active()
		assert.False(t, ok)

		// Only eight levels of descendants are climbed.
		deep := inner
		for range 8 {
			deep = createWindow(t, x, deep, 0, 0, 10, 10)
			mapWindow(t, x, deep)
		}
		focus(t, x, deep)
		assert.False(t, tr.IsGameFocused())
		focus(t, x, xproto.InputFocusNone)
	})

	t.Run("Titles", func(t *testing.T) {
		win := createWindow(t, x, x.root, 0, 0, 10, 10)
		_, ok := x.title(win)
		assert.False(t, ok, "untitled")
		_, ok = x.info(win)
		assert.False(t, ok, "no info without a title")
		setProperty8(t, x, win, xproto.AtomWmName, xproto.AtomString, "icccm")
		title, _ := x.title(win)
		assert.Equal(t, "icccm", title)
		setProperty8(t, x, win, x.atoms.netWMName, x.atoms.utf8String, "bad\xffname")
		title, _ = x.title(win)
		assert.Equal(t, "bad�name", title, "_NET_WM_NAME wins and is made valid UTF-8")

		require.NoError(t, xproto.DestroyWindowChecked(x.c, win).Check())
		_, ok = x.rect(win)
		assert.False(t, ok)
		_, ok = x.info(win)
		assert.False(t, ok)
		_, ok = x.walk(win, 2)
		assert.False(t, ok, "a window gone mid-scan")
	})

	t.Run("SubscriptionFollowsTheTitleAndGeometry", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		sub := newTracker(x, display)
		events, err := sub.Subscribe(ctx)
		require.NoError(t, err)
		ev := nextEvent(t, events, "Found")
		require.Equal(t, platform.WindowFound, ev.Type)
		assert.Equal(t, uint64(game), ev.Info.NativeID)

		require.NoError(t, xproto.ConfigureWindowChecked(x.c, frame, xproto.ConfigWindowX, []uint32{200}).Check())
		ev = nextEvent(t, events, "Moved")
		assert.Equal(t, platform.WindowEvent{Type: platform.WindowMoved, Rect: platform.Rect{X: 210, Y: 70, Width: 640, Height: 480}}, ev)

		setProperty8(t, x, game, xproto.AtomWmName, xproto.AtomString, "renamed")
		assert.Equal(t, platform.WindowLost, nextEvent(t, events, "Lost").Type)
		setProperty8(t, x, game, xproto.AtomWmName, xproto.AtomString, platform.GameWindowTitle)
		assert.Equal(t, platform.WindowFound, nextEvent(t, events, "Found again").Type)

		cancel()
		requireClosed(t, events, "tracker channel")
	})

	t.Run("NoKeycodeForTheChord", func(t *testing.T) {
		sim := newSimulator(display)
		require.NoError(t, sim.ensureReady())
		blankKeysym(t, x, xkF1+11)
		err := sim.SendChord(platform.NewChord("F12"))
		require.ErrorIs(t, err, platform.ErrBackend)
		require.ErrorContains(t, err, "no keycode for F12")
		blankKeysym(t, x, xkControlL)
		err = sim.SendChord(platform.NewChord("KeyC", platform.Ctrl))
		require.ErrorIs(t, err, platform.ErrBackend)
		require.ErrorContains(t, err, "no keycode for modifier")
		assert.True(t, sim.ready(), "an X error keeps a live connection")
	})

	t.Run("DestroyedOverlayWindow", func(t *testing.T) {
		win := createWindow(t, x, x.root, 0, 0, 10, 10)
		ov, err := newOverlay(display, uint32(win))
		require.NoError(t, err)
		t.Cleanup(ov.close)
		require.NoError(t, xproto.DestroyWindowChecked(x.c, win).Check())
		for name, call := range map[string]func() error{
			"Prepare":         ov.Prepare,
			"ShowAt":          func() error { return ov.ShowAt(platform.Rect{Width: 1, Height: 1}) },
			"Hide":            ov.Hide,
			"RaiseAboveGame":  func() error { return ov.RaiseAbove(uint64(game)) },
			"RaiseAboveNone":  func() error { return ov.RaiseAbove(0) },
			"RaiseAboveSelf":  func() error { return ov.RaiseAbove(uint64(win)) },
			"Activate":        ov.Activate,
			"MoveDirect":      func() error { return ov.MoveDirect(1, 1) },
			"SetFullscreen":   func() error { return ov.SetFullscreen(true) },
			"ClickThroughOn":  func() error { return ov.SetClickThrough(true) },
			"ClickThroughOff": func() error { return ov.SetClickThrough(false) },
			"Rounded":         func() error { return ov.SetRoundedShape(10, 10, 2) },
			"Square":          func() error { return ov.SetRoundedShape(0, 0, 0) },
		} {
			require.ErrorIs(t, call(), platform.ErrBackend, name)
		}
	})

	t.Run("ClosedConnection", func(t *testing.T) {
		ov, err := newOverlay(display, uint32(game))
		require.NoError(t, err)
		ov.close()
		for range 2 {
			require.ErrorIs(t, ov.SetClickThrough(true), platform.ErrBackend)
			require.ErrorIs(t, ov.SetRoundedShape(10, 10, 2), platform.ErrBackend, "the failed extension setup is kept")
		}
		require.ErrorIs(t, ov.Activate(), platform.ErrBackend)
		require.ErrorIs(t, ov.RaiseAbove(uint64(game)), platform.ErrBackend, "WM_TRANSIENT_FOR")
		ov.wayfire = true
		require.ErrorIs(t, ov.RaiseAbove(uint64(game)), platform.ErrBackend, "the restack message")
		assert.False(t, ov.mapped())
	})

	t.Run("TrackerStopsWithNobodyReceiving", func(t *testing.T) {
		for _, cancelFirst := range []bool{true, false} {
			events := make(chan xgb.Event, 256)
			conn, err := connect(display, events)
			require.NoError(t, err)
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			if cancelFirst {
				cancel()
			}
			out := make(chan platform.WindowEvent)
			done := make(chan struct{})
			go trackUntilDone(ctx, conn, events, out, done)
			if !cancelFirst {
				waitBlockedSending(t)
				cancel()
			}
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				require.FailNow(t, "trackEvents did not stop", "cancel first: %v", cancelFirst)
			}
			_, ok := <-out
			assert.False(t, ok, "out is closed")
			assert.False(t, conn.alive(), "the connection is closed")
		}
	})

	t.Run("ServerGoesAway", func(t *testing.T) {
		events, err := newTracker(x, display).Subscribe(t.Context())
		require.NoError(t, err)
		require.Equal(t, platform.WindowFound, nextEvent(t, events, "Found").Type)
		input, err := newListener(display, true).Start(t.Context())
		require.NoError(t, err)
		sim := newSimulator(display)
		require.NoError(t, sim.ensureReady())
		_, _, ok := cursor(display)
		require.True(t, ok)

		// Abruptly, so no client sees an orderly shutdown.
		require.NoError(t, server.Kill())
		assert.Equal(t, platform.WindowLost, nextEvent(t, events, "Lost").Type)
		requireClosed(t, events, "tracker channel")
		requireClosed(t, input, "hook channel")
		assert.False(t, hookStarted.Load(), "the hook slot is free again")
		assert.False(t, x.alive())

		require.Error(t, sim.SendChord(platform.NewChord("KeyC", platform.Ctrl)))
		assert.False(t, sim.ready(), "a broken connection is dropped")
		_, _, ok = cursor(display)
		assert.False(t, ok)
		shared.Lock()
		assert.Nil(t, shared.conn, "a broken shared connection is dropped")
		shared.Unlock()
		require.Error(t, activateWindow(display, uint64(game)))
	})
}

func TestX11WithoutExtensions(t *testing.T) {
	requirePrivateServer(t)
	// SHAPE cannot be disabled, and Xvfb aborts when a client disconnects with XFIXES disabled.
	display, _ := privateXserver(t, false, "-extension", "RECORD", "-extension", "XTEST")

	parts, err := New(Options{Display: display})
	require.NoError(t, err)
	t.Cleanup(parts.WindowTracker.(*tracker).close)
	c := parts.Capabilities
	assert.True(t, c.WindowTracking)
	assert.True(t, c.OverlayClickThrough)
	assert.False(t, c.PassiveHook)
	assert.False(t, c.KeystrokeInjection)
	assert.Contains(t, c.Notes, "X server lacks the RECORD extension: passive input hook disabled")
	assert.Contains(t, c.Notes, "X server lacks XTEST: cannot send Ctrl+C to the game")
	_, err = parts.InputListener.Start(t.Context())
	require.ErrorIs(t, err, platform.ErrUnsupported)
	require.ErrorIs(t, parts.InputSimulator.SendChord(platform.CopyChord(false)), platform.ErrUnsupported)

	_, err = newListener(display, false).Start(t.Context())
	require.ErrorIs(t, err, platform.ErrBackend)
	require.ErrorContains(t, err, "lacks the RECORD extension")
	assert.False(t, hookStarted.Load())
	require.ErrorContains(t, newSimulator(display).ensureReady(), "lacks the XTEST extension")
}

func TestX11SteamsDialogTitledLikeTheGameIsNotTheGame(t *testing.T) {
	requirePrivateServer(t)
	display, _ := privateXserver(t, false)
	x, err := connect(display, nil)
	require.NoError(t, err)
	t.Cleanup(x.close)

	steam := createWindow(t, x, x.root, 0, 0, 400, 300)
	setProperty8(t, x, steam, x.atoms.netWMName, x.atoms.utf8String, platform.GameWindowTitle)
	setProperty8(t, x, steam, xproto.AtomWmClass, xproto.AtomString, "steamwebhelper\x00steam\x00")
	mapWindow(t, x, steam)
	_, ok := x.findGame()
	assert.False(t, ok)
	setProperty8(t, x, steam, xproto.AtomWmClass, xproto.AtomString, "steam\x00")
	_, ok = x.findGame()
	assert.True(t, ok, "WM_CLASS without its class half names no class")
	assert.Empty(t, x.windowClass(xproto.Window(0x7fffffff)), "a window that is gone has no class")
	setProperty8(t, x, steam, xproto.AtomWmClass, xproto.AtomString, "steamwebhelper\x00steam\x00")

	game := createWindow(t, x, x.root, 0, 0, 640, 480)
	setProperty8(t, x, game, x.atoms.netWMName, x.atoms.utf8String, platform.GameWindowTitle)
	setProperty8(t, x, game, xproto.AtomWmClass, xproto.AtomString, "steam_app_2694490\x00steam_app_2694490\x00")
	mapWindow(t, x, game)
	found, ok := x.findGame()
	assert.True(t, ok)
	assert.Equal(t, game, found)
}
