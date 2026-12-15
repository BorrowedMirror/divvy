//go:build linux

package wayland

import (
	"bufio"
	"context"
	"net"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

func TestLayerBindLine(t *testing.T) {
	line := layerBindLine([]keyBinding{
		{id: "price-check", chord: platform.NewChord("KeyD", platform.Ctrl)},
		{id: "price-check-pinned", chord: platform.NewChord("KeyD", platform.Ctrl, platform.Alt)},
		{id: "chat-1", chord: platform.NewChord("F5")},
		{id: "stash-search-1", chord: platform.NewChord("Space", platform.Shift, platform.Meta)},
		{id: "open-trade", chord: platform.NewChord("Backquote", platform.Ctrl)},
	})
	assert.Equal(t, "bind price-check:1:32 price-check-pinned:5:32 chat-1:0:63 stash-search-1:10:57", line,
		"a key without an evdev code is left out")
	assert.Equal(t, "bind", layerBindLine(nil))
}

type fakeLayer struct {
	conn  net.Conn
	lines *bufio.Scanner
}

func dialLayer(t *testing.T, addr string) *fakeLayer {
	t.Helper()
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "unix", addr)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return &fakeLayer{conn: conn, lines: bufio.NewScanner(conn)}
}

func (l *fakeLayer) next(t *testing.T) string {
	t.Helper()
	require.True(t, l.lines.Scan(), "a line from Divvy: %v", l.lines.Err())
	return l.lines.Text()
}

func (l *fakeLayer) say(t *testing.T, line string) {
	t.Helper()
	_, err := l.conn.Write([]byte(line + "\n"))
	require.NoError(t, err)
}

func serveLayer(t *testing.T, k *layerKeys) (pressed, released chan string, stop func()) {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", k.addr)
	require.NoError(t, err)
	pressed, released = make(chan string, 8), make(chan string, 8)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		k.accept(ctx, ln, func(id string) { pressed <- id }, func(id string) { released <- id })
		close(done)
	}()
	return pressed, released, func() {
		cancel()
		recv(t, done, "accept to return")
	}
}

func testLayerAddr(t *testing.T) string {
	t.Helper()
	return "@divvy-layer-test-" + strconv.Itoa(os.Getpid()) + "-" + t.Name()
}

func TestLayerKeysBindsEachLayerAndReportsItsKeys(t *testing.T) {
	k := newLayerKeys(testLayerAddr(t))
	games := make(chan [2]int, 2)
	k.onGame = func(pid int, wayland bool) {
		mode := 0
		if wayland {
			mode = 1
		}
		games <- [2]int{pid, mode}
	}
	require.NoError(t, k.bind([]keyBinding{{id: "price-check", chord: platform.NewChord("KeyD", platform.Ctrl)}}))
	pressed, released, stop := serveLayer(t, k)

	game := dialLayer(t, k.addr)
	assert.Equal(t, "bind price-check:1:32", game.next(t), "a layer gets the bindings when it connects")
	game.say(t, "hello 42 wayland")
	assert.Equal(t, [2]int{42, 1}, recv(t, games, "the game's mode"))
	game.say(t, "press price-check")
	assert.Equal(t, "price-check", next(t, pressed))
	game.say(t, "release price-check")
	assert.Equal(t, "price-check", next(t, released))

	other := dialLayer(t, k.addr)
	assert.Equal(t, "bind price-check:1:32", other.next(t))
	require.NoError(t, k.bind(nil))
	assert.Equal(t, "bind", game.next(t), "a rebind reaches every layer")
	assert.Equal(t, "bind", other.next(t))

	stop()
	assert.False(t, game.lines.Scan(), "stopping closes the layers' connections")
	assert.Empty(t, pressed)
}

func TestLayerKeysReleasesWhatAClosedLayerHeld(t *testing.T) {
	k := newLayerKeys(testLayerAddr(t))
	pressed, released, stop := serveLayer(t, k)
	defer stop()

	game := dialLayer(t, k.addr)
	assert.Equal(t, "bind", game.next(t))
	game.say(t, "press price-check")
	assert.Equal(t, "price-check", next(t, pressed))
	require.NoError(t, game.conn.Close())
	assert.Equal(t, "price-check", next(t, released))
}

func TestLayerKeysRunReturnsWhenTheAddressIsTaken(t *testing.T) {
	addr := testLayerAddr(t)
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", addr)
	require.NoError(t, err)
	defer ln.Close()
	newLayerKeys(addr).run(t.Context(), func(string) {}, func(string) {})
}

func next(t *testing.T, ch <-chan string) string {
	t.Helper()
	return recv(t, ch, "a shortcut")
}

// recv returns the next value from ch. The deadline only bounds a test that would otherwise
// hang until go test's timeout; a passing test never waits for it.
func recv[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(10 * time.Second):
		t.Fatalf("waited 10s for %s", what)
		var zero T
		return zero
	}
}

func TestShortcutsHaveTheLayersCapabilitiesOnlyWhileALayerIsConnected(t *testing.T) {
	caps := platform.Capabilities{GlobalHotkeys: true, PassiveHook: true, Notes: []string{noteTracking, noteLayer}}
	assert.Equal(t, caps, newShortcuts(nil).LiveCapabilities(caps))

	k := newLayerKeys(testLayerAddr(t))
	s := newShortcuts(k)
	live := func() platform.Capabilities {
		c := caps
		c.Notes = slices.Clone(caps.Notes)
		return s.LiveCapabilities(c)
	}
	assert.Equal(t, platform.Capabilities{Notes: []string{noteTracking, noteLayer}}, live())
	pressed, released, stop := serveLayer(t, k)
	defer stop()

	// A game drawing through X11 only says so: its layer takes no keys.
	x11 := dialLayer(t, k.addr)
	assert.Equal(t, "bind", x11.next(t))
	x11.say(t, "hello 41 x11")
	x11.say(t, "press price-check") // handled once the hello is
	assert.Equal(t, "price-check", next(t, pressed))
	assert.Equal(t, platform.Capabilities{Notes: []string{noteTracking, noteLayer}}, live())

	game := dialLayer(t, k.addr)
	assert.Equal(t, "bind", game.next(t))
	game.say(t, "hello 42 wayland")
	game.say(t, "window 2560 1440 1")
	game.say(t, "press price-check")
	assert.Equal(t, "price-check", next(t, pressed))
	assert.Equal(t, platform.Capabilities{GlobalHotkeys: true, PassiveHook: true, WindowTracking: true, Notes: []string{}}, live())

	require.NoError(t, game.conn.Close())
	assert.Equal(t, "price-check", next(t, released))
	assert.Equal(t, platform.Capabilities{Notes: []string{noteTracking, noteLayer}}, live())
}

func TestLayerKeysIsThePassiveHookForEscAndCtrlWheel(t *testing.T) {
	k := newLayerKeys(testLayerAddr(t))
	events, err := k.Start(t.Context())
	require.NoError(t, err)
	_, err = k.Start(t.Context())
	require.ErrorIs(t, err, platform.ErrAlreadyStarted)
	_, _, stop := serveLayer(t, k)
	defer stop()

	game := dialLayer(t, k.addr)
	assert.Equal(t, "bind", game.next(t))
	game.say(t, "input key 29 1")
	game.say(t, "input key 30 1")
	game.say(t, "input wheel -2")
	game.say(t, "input key 1 1")
	game.say(t, "input key 1 0")
	want := []platform.InputEvent{
		{Type: platform.KeyDown, Key: "ControlLeft"},
		{Type: platform.Wheel, Delta: -2},
		{Type: platform.KeyDown, Key: "Escape"},
		{Type: platform.KeyUp, Key: "Escape"},
	}
	for _, ev := range want {
		assert.Equal(t, ev, <-events)
	}
	require.NoError(t, game.conn.Close())
	assert.Equal(t, platform.InputEvent{Type: platform.KeyUp, Key: "ControlLeft"}, <-events, "the game left with Ctrl down")
}

func TestLayerKeysKnowsTheGameCursorOnlyWhileTheGameCoversItsOutput(t *testing.T) {
	k := newLayerKeys(testLayerAddr(t))
	pressed, _, stop := serveLayer(t, k)
	defer stop()
	_, _, ok := k.gameCursor()
	assert.False(t, ok, "no layer")

	game := dialLayer(t, k.addr)
	assert.Equal(t, "bind", game.next(t))
	testCases := []struct {
		name     string
		lines    []string
		expected *[2]float64
	}{
		{"Windowed", []string{"window 1280 720 0", "pointer 10 20"}, nil},
		{"Covering", []string{"window 1920 1080 1", "pointer 10 20"}, &[2]float64{10, 20}},
		{"PointerOffTheGame", []string{"pointer -"}, nil},
		{"Malformed", []string{"pointer 10"}, nil},
	}
	for _, tc := range testCases {
		for _, line := range tc.lines {
			game.say(t, line)
		}
		game.say(t, "press price-check")
		assert.Equal(t, "price-check", recv(t, pressed, "the press"), tc.name)
		x, y, ok := k.gameCursor()
		if tc.expected == nil {
			assert.False(t, ok, tc.name)
			continue
		}
		require.True(t, ok, tc.name)
		assert.Equal(t, *tc.expected, [2]float64{x, y}, tc.name)
	}
	require.NoError(t, game.conn.Close())
	stop()
	_, _, ok = k.gameCursor()
	assert.False(t, ok, "the game left")
}

func TestLayerHello(t *testing.T) {
	testCases := []struct {
		have            string
		expectedPID     int
		expectedWayland bool
		expectedOK      bool
	}{
		{"42 wayland", 42, true, true},
		{"7 x11", 7, false, true},
		{"7 xlib", 0, false, false},
		{"x x11", 0, false, false},
		{"42", 0, false, false},
	}
	for _, tc := range testCases {
		pid, wayland, ok := layerHello(tc.have)
		assert.Equal(t, [3]any{tc.expectedPID, tc.expectedWayland, tc.expectedOK}, [3]any{pid, wayland, ok}, tc.have)
	}
}

// In X11 mode Divvy installs the layer and listens only for how the game draws.
func TestWatchLayerReportsHowTheGameDraws(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	addr := testLayerAddr(t)
	games := make(chan [2]int, 1)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		watchLayer(ctx, addr, func(pid int, wayland bool) {
			mode := 0
			if wayland {
				mode = 1
			}
			games <- [2]int{pid, mode}
		})
	}()

	// The watch installs the layer before it listens: dial as the layer does, until it answers.
	var conn net.Conn
	for give := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var err error
		if conn, err = (&net.Dialer{}).DialContext(t.Context(), "unix", addr); err == nil {
			break
		}
		require.True(t, time.Now().Before(give), "the watch listens: %v", err)
	}
	defer conn.Close()
	game := &fakeLayer{conn: conn, lines: bufio.NewScanner(conn)}
	assert.Equal(t, "bind", game.next(t), "no hotkeys to take")
	game.say(t, "hello junk")
	game.say(t, "hooked 1")
	game.say(t, "press price-check")
	game.say(t, "release price-check")
	game.say(t, "hello 7 x11")
	assert.Equal(t, [2]int{7, 0}, recv(t, games, "the game's mode"), "only the well-formed hello counts")
	cancel()
	recv(t, done, "the watch to stop")
}

func TestLayerInputRefusesMalformedLines(t *testing.T) {
	for _, line := range []string{"key 1 2", "key 99 1", "wheel 0", "wheel x", "button 1", ""} {
		_, ok := layerInput(line)
		assert.False(t, ok, line)
	}
}

func TestShortcutsHaveTheGameCursorFromTheLayer(t *testing.T) {
	k := newLayerKeys(testLayerAddr(t))
	c := &layerConn{covers: true, pointer: [2]float64{12, 34}, pointerIn: true}
	k.pressed = c
	x, y, ok := newShortcuts(k).GameCursor()
	assert.True(t, ok)
	assert.Equal(t, [2]float64{12, 34}, [2]float64{x, y})
}

func TestLayerKeysDropInputNobodyListensFor(t *testing.T) {
	k := newLayerKeys(testLayerAddr(t))
	k.deliver(platform.InputEvent{Type: platform.KeyDown, Key: "Escape"})
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	assert.False(t, sameUser(server), "only a Unix socket says who is on the other end")
}

// A layer Divvy cannot write to is closed, and so dropped.
func TestLayerKeysCloseALayerTheyCannotWriteTo(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	c := &layerConn{conn: server}
	require.NoError(t, server.Close())
	c.write("bind")
	_, err := client.Read(make([]byte, 1))
	assert.Error(t, err)
}

func TestWatchLayerStopsWithItsContext(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	WatchLayer(ctx, func(int, bool) { t.Error("no game can report") })
}
