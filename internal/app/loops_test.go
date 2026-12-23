package app

import (
	"errors"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/config"
	"github.com/BorrowedMirror/divvy/internal/platform"
	"github.com/BorrowedMirror/divvy/internal/platform/platformtest"
)

func TestInputLoopNeedsThePassiveHook(t *testing.T) {
	a, _, h := newTestApp(t, platformtest.Options{Caps: platform.Capabilities{Clipboard: true}})
	a.RunInputLoop(t.Context())
	assert.False(t, h.InputListener.IsStarted())
	a.st.platform = nil
	a.RunInputLoop(t.Context())
	assert.Empty(t, a.st.recentErrors())
}

func TestInputLoopRecordsAHookThatWillNotStart(t *testing.T) {
	a, _, h := newTestApp(t, platformtest.Options{})
	_, err := h.InputListener.Start(t.Context())
	require.NoError(t, err)
	a.RunInputLoop(t.Context())
	errs := a.st.recentErrors()
	require.Len(t, errs, 1)
	assert.Contains(t, errs[0], "passive input hook unavailable")
}

func TestCtrlWheelOverTheGameSwitchesStashTabs(t *testing.T) {
	st := newTestState(t)
	withSettings(st, func(s *config.Settings) { s.Stash.CtrlScrollTabs = true })
	synctest.Test(t, func(t *testing.T) {
		a, _, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.RunInputLoop(t.Context())
		emit := func(ev platform.InputEvent) {
			require.True(t, h.InputListener.Emit(ev))
			synctest.Wait()
		}
		wheel := func(delta int32) { emit(platform.InputEvent{Type: platform.Wheel, Delta: delta}) }

		wheel(1)
		assert.Empty(t, h.InputSimulator.Sent(), "without Ctrl the wheel scrolls")
		emit(platform.InputEvent{Type: platform.KeyDown, Key: "ControlLeft"})
		wheel(1)
		wheel(-1)
		wheel(0)
		assert.Equal(t, []platform.Chord{
			platform.NewChord("ArrowLeft", platform.Ctrl), platform.NewChord("ArrowRight", platform.Ctrl),
		}, h.InputSimulator.Sent())

		h.WindowTracker.SetFocused(false)
		wheel(1)
		assert.Len(t, h.InputSimulator.Sent(), 2, "not over the game")
		h.WindowTracker.SetFocused(true)

		h.InputSimulator.SetFailing(true)
		wheel(1)
		errs := a.st.recentErrors()
		require.Len(t, errs, 1)
		assert.Contains(t, errs[0], "stash tab scroll")
		h.InputSimulator.SetFailing(false)

		emit(platform.InputEvent{Type: platform.KeyUp, Key: "ControlLeft"})
		wheel(1)
		assert.Len(t, h.InputSimulator.Sent(), 2, "Ctrl was released")
	})
}

func TestCtrlWheelOnWaylandSendsAPlainArrow(t *testing.T) {
	st := newTestState(t)
	st.backend = platform.BackendWayland
	withSettings(st, func(s *config.Settings) { s.Stash.CtrlScrollTabs = true })
	synctest.Test(t, func(t *testing.T) {
		a, _, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.RunInputLoop(t.Context())
		emit := func(ev platform.InputEvent) {
			require.True(t, h.InputListener.Emit(ev))
			synctest.Wait()
		}
		emit(platform.InputEvent{Type: platform.KeyDown, Key: "ControlLeft"})
		emit(platform.InputEvent{Type: platform.Wheel, Delta: 1})
		emit(platform.InputEvent{Type: platform.Wheel, Delta: -1})
		assert.Equal(t, []platform.Chord{platform.NewChord("ArrowLeft"), platform.NewChord("ArrowRight")},
			h.InputSimulator.Sent())
	})
}

func TestCtrlWheelNeedsTheSetting(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, _, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.RunInputLoop(t.Context())
		h.InputListener.Emit(platform.InputEvent{Type: platform.KeyDown, Key: "Control"})
		h.InputListener.Emit(platform.InputEvent{Type: platform.Wheel, Delta: 1})
		synctest.Wait()
		assert.Empty(t, h.InputSimulator.Sent())
	})
}

func TestEscFromTheHookLeavesAPinnedPanel(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.RunInputLoop(t.Context())
		d.overlay.Show()
		a.st.overlayVisible.Store(true)
		a.st.pinned.Store(true)
		h.InputListener.Emit(platform.InputEvent{Type: platform.KeyDown, Key: "Esc"})
		synctest.Wait()
		assert.True(t, d.overlay.IsVisible())
	})
}

func TestGameFollowerNeedsWindowTracking(t *testing.T) {
	a, _, _ := newTestApp(t, platformtest.Options{Caps: platform.Capabilities{Clipboard: true}})
	a.RunGameFollower(t.Context())
	assert.False(t, a.st.followFocus.Load())
	a.st.platform = nil
	a.RunGameFollower(t.Context())
	assert.False(t, a.st.followFocus.Load())
}

func TestGameFollowerRecordsATrackerThatWillNotSubscribe(t *testing.T) {
	a, _, h := newTestApp(t, platformtest.Options{Window: game()})
	_, err := h.WindowTracker.Subscribe(t.Context())
	require.NoError(t, err)
	a.RunGameFollower(t.Context())
	assert.False(t, a.st.followFocus.Load())
	errs := a.st.recentErrors()
	require.Len(t, errs, 1)
	assert.Contains(t, errs[0], "game window tracking unavailable")

	a.st.backend = platform.BackendWayland
	a.RunGameFollower(t.Context())
	assert.Len(t, a.st.recentErrors(), 1, "Wayland-native the window list is optional")
}

func TestGameFollowerShowsTheNoticeForANewGameWindow(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{})
		a.RunGameFollower(t.Context())
		synctest.Wait()
		assert.True(t, a.st.followFocus.Load())
		h.WindowTracker.SetWindow(game())
		synctest.Wait()
		assert.True(t, d.notice.IsVisible())
	})
}

func TestWaylandGameMovingToAnotherOutputMovesTheNotice(t *testing.T) {
	st := newTestState(t)
	st.backend = platform.BackendWayland
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.RunGameFollower(t.Context())
		require.True(t, h.WindowTracker.Emit(found(platform.Rect{Width: 1920, Height: 1080})))
		synctest.Wait()
		require.True(t, h.WindowTracker.Emit(moved(platform.Rect{X: 1920, Width: 2560, Height: 1440})))
		synctest.Wait()
		assert.Equal(t, [3]int32{928, 1130, 1}, d.lastAnchor(), "top 1440*2/3-32, side (2560-300)/2")
	})
}

func TestPinnedPanelStaysAboveAGameClickedBackInto(t *testing.T) {
	focused := platform.WindowEvent{Type: platform.WindowFocusChanged, Focused: true}
	testCases := []struct {
		name         string
		closePinned  bool
		raiseErr     error
		expectedOpen bool
		expectedErrs int
	}{
		{"KeptOnTop", false, nil, true, 0},
		{"RaiseFails", false, errors.New("restack failed"), true, 1},
		{"Closed", true, nil, false, 0},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			a, d, _ := newTestApp(t, platformtest.Options{Window: game()})
			withSettings(a.st, func(s *config.Settings) { s.Overlay.ClosePinnedOnGameFocus = tc.closePinned })
			d.overlay.Show()
			a.st.overlayVisible.Store(true)
			a.st.pinned.Store(true)
			d.change(func(d *fakeDesktop) { d.raiseErr = tc.raiseErr })
			a.onWindowEvent(focused)
			assert.Equal(t, tc.expectedOpen, d.overlay.IsVisible())
			assert.Len(t, a.st.recentErrors(), tc.expectedErrs)
			assert.Zero(t, d.raises(), "never takes the keyboard back")
		})
	}
}

func TestSettingsOverlayFollowsTheGameWindow(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.ShowSettings("settings")
		require.True(t, a.st.settingsOverlay.Load())
		a.onWindowEvent(found(platform.Rect{X: 10, Y: 20, Width: 800, Height: 600}))
		x, y, w, h := d.settings.Bounds()
		assert.Equal(t, [4]int32{10, 20, 800, 600}, [4]int32{x, y, w, h})
		a.onWindowEvent(platform.WindowEvent{Type: platform.WindowLost})
		assert.False(t, d.settings.IsVisible())
	})
}
