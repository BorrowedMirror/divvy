//go:build darwin && mactest

package mac

// These tests open windows, take the focus and inject input on the current desktop, so they only
// run with `-tags mactest` (`task coverage:native`).

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

const hangGuard = 20 * time.Second

//nolint:gochecknoinits // only init runs on the main OS thread, which AppKit needs
func init() { runtime.LockOSThread() }

// The overlay runs its AppKit calls on the main run loop, so the main thread runs one while the
// tests run beside it.
func TestMain(m *testing.M) {
	if err := loadSys(); err != nil {
		panic(err)
	}
	if err := loadAppKit(); err != nil {
		panic(err)
	}
	class("NSApplication").Send(sel("sharedApplication"))
	go func() { os.Exit(m.Run()) }()
	for {
		if cfRunLoopRunInMode(kCFRunLoopDefaultMode, 1, false) == cfRunLoopRunFinished {
			time.Sleep(time.Millisecond)
		}
	}
}

func needAccessibility(t *testing.T) {
	t.Helper()
	if accessibility() {
		return
	}
	if os.Getenv("CI") != "" {
		t.Fatal("the runner no longer grants Accessibility")
	}
	t.Skip("needs the Accessibility permission")
}

func startGame(t *testing.T) (cmd *exec.Cmd, lines <-chan string) {
	t.Helper()
	root, err := filepath.Abs("../../..")
	require.NoError(t, err)
	cmd = exec.CommandContext(t.Context(), filepath.Join(root, "target", "e2e", "fake-game"),
		"--item", filepath.Join(root, "e2e", "fixtures", "rare-ring.txt"), "--exit-after", "120", "--size", "640x480")
	out, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	ch := make(chan string, 64)
	go func() {
		defer close(ch)
		for sc := bufio.NewScanner(out); sc.Scan(); {
			ch <- sc.Text()
		}
	}()
	waitFor(t, ch, "READY", func(l string) bool { return l == "READY" })
	return cmd, ch
}

func waitFor[T any](t *testing.T, ch <-chan T, what string, ok func(T) bool) T {
	t.Helper()
	deadline := time.After(hangGuard)
	for {
		select {
		case v, open := <-ch:
			require.True(t, open, "channel closed waiting for %s", what)
			if ok(v) {
				return v
			}
		case <-deadline:
			require.FailNow(t, "timed out waiting for "+what)
		}
	}
}

func waitClosed[T any](t *testing.T, ch <-chan T) {
	t.Helper()
	deadline := time.After(hangGuard)
	for {
		select {
		case _, open := <-ch:
			if !open {
				return
			}
		case <-deadline:
			require.FailNow(t, "the channel never closed")
		}
	}
}

func newParts(t *testing.T) platform.Parts {
	t.Helper()
	parts, err := New(Options{HookMouse: true})
	require.NoError(t, err)
	assert.Equal(t, platform.BackendMacOS, parts.Kind)
	return parts
}

func TestTrackerFollowsTheGame(t *testing.T) {
	tr := newParts(t).WindowTracker
	_, ok := tr.GameWindow()
	require.False(t, ok, "a window titled like the game is already open")

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events, err := tr.Subscribe(ctx)
	require.NoError(t, err)
	_, err = tr.Subscribe(ctx)
	require.ErrorIs(t, err, platform.ErrAlreadyStarted)

	game, _ := startGame(t)
	waitFor(t, events, "the game focused", func(ev platform.WindowEvent) bool {
		return ev.Type == platform.WindowFound && ev.Info.Focused || ev.Type == platform.WindowFocusChanged && ev.Focused
	})
	assert.True(t, tr.IsGameFocused())
	info, ok := tr.GameWindow()
	require.True(t, ok)
	assert.Equal(t, platform.GameWindowTitle, info.Title)
	assert.EqualValues(t, 640, info.Rect.Width)

	require.NoError(t, game.Process.Kill())
	waitFor(t, events, "the game lost", func(ev platform.WindowEvent) bool { return ev.Type == platform.WindowLost })
	cancel()
	waitClosed(t, events)
}

func TestHookReportsKeysAndTheMouse(t *testing.T) {
	needAccessibility(t)
	cg, err := purego.Dlopen(pathCoreGraphics, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	require.NoError(t, err)
	var mouseEvent func(source uintptr, typ uint32, at cgPoint, button uint32) uintptr
	var scrollEvent func(source uintptr, units, wheels uint32, w1, w2, w3 int32) uintptr
	purego.RegisterLibFunc(&mouseEvent, cg, "CGEventCreateMouseEvent")
	purego.RegisterLibFunc(&scrollEvent, cg, "CGEventCreateScrollWheelEvent2")
	post := func(event uintptr) {
		if assert.NotZero(t, event) {
			cgEventPost(cgHIDEventTap, event)
			cfRelease(event)
		}
	}

	parts := newParts(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events, err := parts.InputListener.Start(ctx)
	require.NoError(t, err)
	_, err = parts.InputListener.Start(ctx)
	require.ErrorIs(t, err, platform.ErrAlreadyStarted)

	// Start does not say when the tap is in, so the input repeats until it shows up.
	expect := func(what string, inject func(), ok func(platform.InputEvent) bool) {
		t.Helper()
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		deadline := time.After(hangGuard)
		for {
			select {
			case ev, open := <-events:
				require.True(t, open, "the hook stopped")
				if ok(ev) {
					return
				}
			case <-tick.C:
				inject()
			case <-deadline:
				require.FailNow(t, "timed out waiting for "+what)
			}
		}
	}
	// Not through InputSimulator: the hook skips Divvy's own events.
	f13, ok := macKeycode("F13")
	require.True(t, ok)
	for _, typ := range []platform.InputEventType{platform.KeyDown, platform.KeyUp} {
		key := func() { post(cgEventCreateKeyboardEvent(0, f13, typ == platform.KeyDown)) }
		expect("F13", key, func(ev platform.InputEvent) bool { return ev.Type == typ && ev.Key == "F13" })
	}
	x := 200.0
	expect("a mouse move", func() {
		x = 500 - x
		post(mouseEvent(0, cgEventMouseMoved, cgPoint{X: x, Y: 200}, 0))
	}, func(ev platform.InputEvent) bool { return ev.Type == platform.MouseMove })
	const lineUnits = 1
	expect("a wheel step", func() { post(scrollEvent(0, lineUnits, 1, 1, 0, 0)) },
		func(ev platform.InputEvent) bool { return ev.Type == platform.Wheel && ev.Delta > 0 })

	cancel()
	waitClosed(t, events)
	again, cancelAgain := context.WithCancel(t.Context())
	events, err = parts.InputListener.Start(again)
	require.NoError(t, err, "a finished hook frees its slot")
	cancelAgain()
	waitClosed(t, events)
}

func TestSendChordReachesTheGame(t *testing.T) {
	needAccessibility(t)
	parts := newParts(t)
	_, lines := startGame(t)
	require.Eventually(t, parts.WindowTracker.IsGameFocused, hangGuard, 10*time.Millisecond)
	require.NoError(t, parts.InputSimulator.SendChord(platform.CopyChord(true)))
	waitFor(t, lines, "the copy", func(l string) bool { return l == "COPIED 1" })

	require.ErrorIs(t, parts.InputSimulator.SendChord(platform.NewChord("NoSuchKey")), platform.ErrInvalidChord)
}

func TestCursorIsOnTheScreen(t *testing.T) {
	_, _, ok := newParts(t).Cursor()
	assert.True(t, ok)
}

func TestPermissions(t *testing.T) {
	needAccessibility(t)
	assert.NotContains(t, TCCProbe{}.Missing(), string(platform.PermissionAccessibility))
	assert.NotPanics(t, func() {
		request(platform.PermissionAccessibility) // granted, so it shows no prompt
		TCCProbe{}.OpenSettings("no-such-permission")
	})
}

func testWindow(t *testing.T, className string) objc.ID {
	t.Helper()
	var win objc.ID
	runOnMain(func() {
		const buffered = 2
		frame := cgRect{}
		frame.Size.Width, frame.Size.Height = 100, 100
		win = class(className).Send(sel("alloc")).Send(sel("initWithContentRect:styleMask:backing:defer:"),
			frame, uint(0), uint(buffered), false)
		win.Send(sel("setReleasedWhenClosed:"), false)
	})
	require.NotZero(t, win)
	t.Cleanup(func() { runOnMain(func() { win.Send(sel("close")) }) })
	return win
}

func onMain[T any](f func() T) T {
	var v T
	runOnMain(func() { v = f() })
	return v
}

func TestOverlayWindow(t *testing.T) {
	win := testWindow(t, "NSPanel")
	// An Objective-C object, not Go memory.
	o, err := newOverlay(*(*unsafe.Pointer)(unsafe.Pointer(&win)))
	require.NoError(t, err)
	is := func(selector string) bool {
		return onMain(func() bool { return objc.Send[bool](win, sel(selector)) })
	}
	level := func() int { return onMain(func() int { return objc.Send[int](win, sel("level")) }) }

	for range 2 {
		require.NoError(t, o.Prepare())
	}
	assert.Equal(t, overlayLevel, level())
	assert.NotZero(t, onMain(func() uint { return objc.Send[uint](win, sel("styleMask")) })&nsWindowStyleMaskNonactivatingPanel)
	assert.True(t, is("becomesKeyOnlyIfNeeded"))

	require.NoError(t, o.ShowAt(platform.Rect{X: 50, Y: 60, Width: 320, Height: 240}))
	assert.True(t, is("isVisible"))
	frame := onMain(func() cgRect { return objc.Send[cgRect](win, sel("frame")) })
	screen := onMain(func() cgRect {
		return objc.Send[cgRect](class("NSScreen").Send(sel("screens")).Send(sel("objectAtIndex:"), uint(0)), sel("frame"))
	})
	assert.Equal(t, cgPoint{X: 50, Y: screen.Size.Height - 60 - 240}, frame.Origin, "Cocoa counts from the bottom")

	for _, through := range []bool{true, false} {
		require.NoError(t, o.SetClickThrough(through))
		assert.Equal(t, through, is("ignoresMouseEvents"))
	}
	onMain(func() objc.ID { return win.Send(sel("setLevel:"), 3) })
	require.NoError(t, o.RaiseAbove(0))
	assert.Equal(t, overlayLevel, level(), "raising restores the level Wails resets")
	require.NoError(t, o.Activate())
	require.NoError(t, o.Hide())
	assert.False(t, is("isVisible"))
}

func TestOverlayNeedsAPanel(t *testing.T) {
	_, err := newOverlay(nil)
	require.ErrorIs(t, err, platform.ErrBackend)
	require.ErrorContains(t, (&overlay{win: testWindow(t, "NSWindow")}).Prepare(), "not an NSPanel")
}
