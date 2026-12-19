//go:build windows && wintest

package win

// These tests open windows, take the foreground and inject input on the current desktop, so they
// only run with `-tags wintest` (`task coverage:native`).

import (
	"bufio"
	"context"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

const (
	hangGuard = 20 * time.Second

	swMinimize = 6
	swRestore  = 9
	wsPopup    = 0x80000000

	mouseeventfMove  = 0x0001
	mouseeventfWheel = 0x0800
)

var (
	procCreateWindowExW = moduser32.NewProc("CreateWindowExW")
	procDestroyWindow   = moduser32.NewProc("DestroyWindow")
	procIsWindowVisible = moduser32.NewProc("IsWindowVisible")
	procMouseEvent      = moduser32.NewProc("mouse_event")
)

func startGame(t *testing.T) (cmd *exec.Cmd, lines <-chan string) {
	t.Helper()
	root, err := filepath.Abs("../../..")
	require.NoError(t, err)
	cmd = exec.CommandContext(t.Context(), filepath.Join(root, "target", "e2e", "fake-game.exe"),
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
	return parts
}

func focused(ev platform.WindowEvent) bool {
	return ev.Type == platform.WindowFound && ev.Info.Focused || ev.Type == platform.WindowFocusChanged && ev.Focused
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
	waitFor(t, events, "the game focused", focused)
	assert.True(t, tr.IsGameFocused())
	info, ok := tr.GameWindow()
	require.True(t, ok)
	assert.Equal(t, platform.GameWindowTitle, info.Title)
	hwnd := windows.HWND(info.NativeID)

	require.NoError(t, setWindowPos(hwnd, 0, info.Rect.X+40, info.Rect.Y+30, 0, 0, swpNoSize|swpNoActivate))
	moved := waitFor(t, events, "the move", func(ev platform.WindowEvent) bool { return ev.Type == platform.WindowMoved })
	assert.NotEqual(t, info.Rect, moved.Rect)

	showWindow(hwnd, swMinimize)
	waitFor(t, events, "the focus lost", func(ev platform.WindowEvent) bool {
		return ev.Type == platform.WindowFocusChanged && !ev.Focused
	})
	assert.False(t, tr.IsGameFocused())
	showWindow(hwnd, swRestore)
	waitFor(t, events, "the focus back", focused)

	require.NoError(t, game.Process.Kill())
	waitFor(t, events, "the game lost", func(ev platform.WindowEvent) bool { return ev.Type == platform.WindowLost })

	cancel()
	waitClosed(t, events)
	again, cancelAgain := context.WithCancel(t.Context())
	events, err = tr.Subscribe(again)
	require.NoError(t, err, "a finished subscription frees its slot")
	cancelAgain()
	waitClosed(t, events)
}

func TestHookReportsKeysAndTheMouse(t *testing.T) {
	parts := newParts(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	events, err := parts.InputListener.Start(ctx)
	require.NoError(t, err)
	_, err = parts.InputListener.Start(ctx)
	require.ErrorIs(t, err, platform.ErrAlreadyStarted)

	// Start does not say when the hook is in, so the input repeats until it shows up.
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
	key := func() { assert.NoError(t, parts.InputSimulator.SendChord(platform.NewChord("F13"))) }
	for _, typ := range []platform.InputEventType{platform.KeyDown, platform.KeyUp} {
		expect("F13", key, func(ev platform.InputEvent) bool { return ev.Type == typ && ev.Key == "F13" })
	}
	step := 1
	expect("a mouse move", func() {
		step = -step
		procMouseEvent.Call(mouseeventfMove, uintptr(step), uintptr(step), 0, 0)
	}, func(ev platform.InputEvent) bool { return ev.Type == platform.MouseMove })
	expect("a wheel step", func() { procMouseEvent.Call(mouseeventfWheel, 0, 0, wheelDelta, 0) },
		func(ev platform.InputEvent) bool { return ev.Type == platform.Wheel && ev.Delta == 1 })

	cancel()
	waitClosed(t, events)
	again, cancelAgain := context.WithCancel(t.Context())
	events, err = parts.InputListener.Start(again)
	require.NoError(t, err, "a finished hook frees its slot")
	cancelAgain()
	waitClosed(t, events)
}

func TestSendChordReachesTheGameWithoutHeldModifiers(t *testing.T) {
	parts := newParts(t)
	_, lines := startGame(t)
	require.Eventually(t, parts.WindowTracker.IsGameFocused, hangGuard, 10*time.Millisecond)

	require.NoError(t, sendKey(vkShift, true, false))
	t.Cleanup(func() { _ = sendKey(vkShift, false, true) })
	require.Eventually(t, func() bool { return getAsyncKeyState(int32(vkShift)) < 0 }, hangGuard, time.Millisecond)
	require.NoError(t, parts.InputSimulator.SendChord(platform.CopyChord(true)))
	waitFor(t, lines, "the copy", func(l string) bool { return l == "COPIED 1" })
	assert.GreaterOrEqual(t, getAsyncKeyState(int32(vkShift)), int16(0), "Shift is not part of the chord")

	require.ErrorIs(t, parts.InputSimulator.SendChord(platform.NewChord("NoSuchKey")), platform.ErrInvalidChord)
}

func TestCursorIsOnTheScreen(t *testing.T) {
	_, _, ok := newParts(t).Cursor()
	assert.True(t, ok)
}

func testWindow(t *testing.T) (hwnd windows.HWND, destroy func()) {
	t.Helper()
	// Topmost from the start, as Wails creates the overlay: on the CI runner a later SetWindowPos
	// with HWND_TOPMOST succeeds without making a plain window topmost.
	class, err := windows.UTF16PtrFromString("STATIC")
	require.NoError(t, err)
	type created struct {
		hwnd uintptr
		tid  uint32
		err  error
	}
	ready := make(chan created)
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		h, _, err := procCreateWindowExW.Call(uintptr(wsExTopmost), uintptr(unsafe.Pointer(class)), 0, wsPopup, 0, 0, 100, 100, 0, 0, 0, 0)
		ready <- created{h, windows.GetCurrentThreadId(), err}
		if h == 0 {
			return
		}
		// SetWindowPos from the test's thread waits for this one to handle its messages.
		runMessageLoop(new(msg), nil)
		procDestroyWindow.Call(h)
	}()
	c := <-ready
	require.NotZero(t, c.hwnd, "CreateWindowExW: %v", c.err)
	destroy = func() {
		quitMessageLoop(c.tid)
		<-done
	}
	t.Cleanup(destroy)
	return windows.HWND(c.hwnd), destroy
}

func TestOverlayWindow(t *testing.T) {
	hwnd, destroy := testWindow(t)
	o := &overlay{hwnd: hwnd}
	visible := func() bool {
		r, _, _ := procIsWindowVisible.Call(uintptr(hwnd))
		return r != 0
	}

	require.NoError(t, o.Prepare())
	prepared := wsExNoActivate | wsExToolWindow | wsExTopmost
	assert.Equal(t, prepared, exStyle(hwnd)&prepared)

	foreground := windows.GetForegroundWindow()
	want := platform.Rect{X: 50, Y: 60, Width: 320, Height: 240}
	require.NoError(t, o.ShowAt(want))
	assert.True(t, visible())
	assert.NotZero(t, exStyle(hwnd)&wsExTopmost)
	var r windows.Rect
	require.NoError(t, getWindowRect(hwnd, &r))
	assert.Equal(t, want, rectFromLTRB(r.Left, r.Top, r.Right, r.Bottom))
	require.NoError(t, o.RaiseAbove(0))
	require.NoError(t, o.Activate())
	assert.Equal(t, foreground, windows.GetForegroundWindow(), "showing the overlay leaves the focus alone")

	through := wsExLayered | wsExTransparent
	for range 2 {
		require.NoError(t, o.SetClickThrough(true))
		assert.Equal(t, through, exStyle(hwnd)&through)
	}
	require.NoError(t, o.SetClickThrough(false))
	assert.Zero(t, exStyle(hwnd)&through)
	assert.Equal(t, prepared, exStyle(hwnd)&prepared, "click-through leaves the rest alone")

	require.NoError(t, o.Hide())
	assert.False(t, visible())

	destroy()
	for name, call := range map[string]func() error{
		"Prepare":         o.Prepare,
		"ShowAt":          func() error { return o.ShowAt(want) },
		"Hide":            o.Hide,
		"SetClickThrough": func() error { return o.SetClickThrough(true) },
	} {
		require.ErrorIs(t, call(), platform.ErrBackend, "%s on a destroyed window", name)
	}
	_, ok := windowInfo(hwnd)
	assert.False(t, ok)
}
