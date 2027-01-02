package app

import (
	"context"
	"errors"
	"math"
	"runtime"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/config"
	"github.com/BorrowedMirror/divvy/internal/ipc"
	"github.com/BorrowedMirror/divvy/internal/platform"
	"github.com/BorrowedMirror/divvy/internal/platform/platformtest"
)

func useMacPoints(t *testing.T) {
	t.Helper()
	old := macPoints
	macPoints = true
	t.Cleanup(func() { macPoints = old })
}

func bounds(w *fakeWindow) [4]int32 {
	x, y, wd, h := w.Bounds()
	return [4]int32{x, y, wd, h}
}

func requireLinux(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("Linux/X11 only")
	}
}

func TestWaylandGameOutputNeedsAGameWindow(t *testing.T) {
	testCases := []struct {
		name    string
		backend platform.BackendKind
		window  platform.WindowInfo
	}{
		{"X11", platform.BackendX11, game()},
		{"NoGame", platform.BackendWayland, platform.WindowInfo{}},
		{"NoOutputSize", platform.BackendWayland, platformtest.GameWindow(platform.Rect{X: 5})},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			st := newTestState(t)
			st.backend = tc.backend
			synctest.Test(t, func(t *testing.T) {
				a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: tc.window})
				a.ShowSettings("settings")
				_, moved := d.movedToOutput(&d.settings)
				assert.False(t, moved)
			})
		})
	}
	a, d, _ := newTestApp(t, platformtest.Options{})
	a.st.backend = platform.BackendWayland
	a.st.platform = nil
	a.toGameOutput(&d.overlay)
	_, moved := d.movedToOutput(&d.overlay)
	assert.False(t, moved)
}

func TestMacOSPointsPlaceWindowsInLogicalUnits(t *testing.T) {
	useMacPoints(t)
	rect := platform.Rect{X: 100, Y: 50, Width: 1200, Height: 900}
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: platformtest.GameWindow(rect)})
		a.ShowSettings("settings")
		assert.Equal(t, [4]int32{100, 50, 1200, 900}, bounds(&d.settings))

		a.gameFound(rect)
		assert.Equal(t, [4]int32{550, 618, 300, 64}, bounds(&d.notice), "x 100+(1200-300)/2, y 50+600-32")
		a.hideSettings()
		d.notice.Hide()
	})
}

func TestWaylandCardKeyboardOnlyForAPinnedCoveringPanel(t *testing.T) {
	a, d, _ := newTestApp(t, platformtest.Options{Window: game()})
	a.st.backend = platform.BackendWayland
	a.st.overlayVisible.Store(true)
	a.st.setLayout(ipc.OverlayLayout{Cover: true})
	a.cardKeyboard(true)
	assert.False(t, d.coveringOutput(&d.overlay), "unpinned: the panel already has the keyboard")
	a.st.pinned.Store(true)
	a.cardKeyboard(true)
	assert.Equal(t, platform.KeyboardExclusive, d.keyboardMode())
	a.cardKeyboard(false)
	assert.Equal(t, platform.KeyboardNone, d.keyboardMode())
}

func TestWaylandPanelIsAnchoredToTheNearerEdge(t *testing.T) {
	testCases := []struct {
		name          string
		cursorX       float64
		expectedRight int32
		expectedSide  int32
	}{
		{"Left", 100, 0, 124},
		{"Right", 1700, 1, 244},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			st := newTestState(t)
			st.backend = platform.BackendWayland
			synctest.Test(t, func(t *testing.T) {
				a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game()})
				d.setCursor(tc.cursorX, 400)
				a.showOverlay()
				anchor := d.lastAnchor()
				assert.Equal(t, tc.expectedRight, anchor[2])
				assert.Equal(t, tc.expectedSide, anchor[1])
				assert.Empty(t, a.st.recentErrors())
			})
		})
	}
}

func TestShowOverlayRecordsWindowFailures(t *testing.T) {
	st := newTestState(t)
	st.backend = platform.BackendWayland
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game()})
		d.change(func(d *fakeDesktop) {
			d.anchorErr = errors.New("no layer shell")
			d.raiseErr = errors.New("no activation token")
		})
		a.showOverlay()
		assert.True(t, d.overlay.IsVisible(), "shown anyway")
		errs := a.st.recentErrors()
		require.Len(t, errs, 2)
		assert.Contains(t, errs[0], "layer-shell anchor")
		assert.Contains(t, errs[1], "overlay raise")
	})
}

func TestShowOverlayWithoutACursorKeepsTheLastCardPosition(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{})
		a.st.setCardPosition(point{300, 200})
		d.change(func(d *fakeDesktop) { d.noCursor = true })
		a.showOverlay()
		x, y, _, _ := d.overlay.Bounds()
		assert.Equal(t, [2]int32{300, 200}, [2]int32{x, y})
	})
}

func TestShowOverlayAtTheLastDroppedPosition(t *testing.T) {
	st := newTestState(t)
	withSettings(st, func(s *config.Settings) { s.Overlay.Side = config.SideLast })
	st.setDroppedPosition(point{1800, -50})
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{})
		a.showOverlay()
		x, y, _, _ := d.overlay.Bounds()
		assert.Equal(t, [2]int32{1500, 0}, [2]int32{x, y}, "clamped onto the monitor")
	})
}

func TestCardPositionIsReassertedEvenWhenAMoveFails(t *testing.T) {
	requireLinux(t)
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{})
		d.change(func(d *fakeDesktop) { d.moveErr = errors.New("BadWindow") })
		a.showOverlay()
		wait(time.Second)
		assert.Equal(t, 2, d.directMoveCount())
		assert.Empty(t, a.st.recentErrors(), "only logged")
	})
}

func TestFocusGuardKeepsTryingWhenARaiseFails(t *testing.T) {
	requireLinux(t)
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.showOverlay()
		d.change(func(d *fakeDesktop) { d.raiseErr = errors.New("BadMatch") })
		h.WindowTracker.SetFocused(true)
		wait(focusGuard)
		assert.Equal(t, 1+maxRefocus, d.raises())
		assert.Empty(t, a.st.recentErrors(), "only logged")
	})
}

func TestPinnedHoverWaitsForTheCursorToRestOnThePanel(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.st.pinned.Store(true)
		a.showOverlay()
		d.overlay.Hide()
		d.overlay.Show()
		raised := d.raises()
		x, y, _, _ := d.overlay.Bounds()

		d.change(func(d *fakeDesktop) { d.noCursor = true })
		wait(time.Second)
		assert.Equal(t, raised, d.raises(), "no cursor position")

		d.change(func(d *fakeDesktop) { d.noCursor = false })
		d.setCursor(float64(x+10), float64(y+10))
		wait(hoverPoll)
		d.setCursor(float64(x-100), float64(y-100))
		wait(hoverFocusDelay + hoverPoll)
		assert.Equal(t, raised, d.raises(), "left before the delay")

		d.change(func(d *fakeDesktop) { d.raiseErr = errors.New("BadMatch") })
		d.setCursor(float64(x+10), float64(y+10))
		wait(hoverPoll + hoverFocusDelay + hoverPoll)
		assert.Equal(t, raised+1, d.raises())
		errs := a.st.recentErrors()
		require.Len(t, errs, 1)
		assert.Contains(t, errs[0], "focus pinned panel")
	})
}

func TestSetOverlayPinnedLaysOutAnOpenPanel(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.setOverlayPinned(true)
		assert.True(t, a.st.pinned.Load())
		require.Len(t, d.named(ipc.EventOverlayState), 1)
		assert.Empty(t, d.named(ipc.EventOverlayLayout), "closed: nothing to lay out")

		a.setOverlayPinned(false)
		a.showOverlay()
		require.True(t, a.st.layout().Cover)
		d.change(func(d *fakeDesktop) { d.raiseErr = errors.New("BadMatch") })
		a.setOverlayPinned(true)
		assert.False(t, a.st.layout().Cover, "pinned: just the card")
		errs := a.st.recentErrors()
		require.Len(t, errs, 1)
		assert.Contains(t, errs[0], "overlay focus")
		states := d.named(ipc.EventOverlayState)
		assert.Equal(t, ipc.OverlayState{Visible: true, Pinned: true}, states[len(states)-1])
	})
}

func TestWaylandDragNeedsACoveringPanelAndAStart(t *testing.T) {
	a, d, _ := newTestApp(t, platformtest.Options{})
	a.st.backend = platform.BackendWayland
	require.NoError(t, a.dragCard(ipc.DragStart, 10, 10))
	assert.False(t, a.st.dragging(), "not covering")

	a.st.setLayout(ipc.OverlayLayout{Cover: true})
	require.NoError(t, a.dragCard(ipc.DragMove, 10, 10))
	assert.Empty(t, d.named(ipc.EventOverlayLayout), "never started")
}

func TestDragCardMovesThePinnedWindowAndRemembersTheDrop(t *testing.T) {
	a, d, _ := newTestApp(t, platformtest.Options{})
	a.st.setCardPosition(point{100, 100})
	d.setCursor(500, 400)
	require.NoError(t, a.dragCard(ipc.DragMove, 0, 0), "never started")
	require.NoError(t, a.dragCard(ipc.DragStart, 0, 0))
	assert.True(t, a.st.cardMoved.Load())
	d.setCursor(550, 380)
	require.NoError(t, a.dragCard(ipc.DragMove, 0, 0))
	x, y, _, _ := d.overlay.Bounds()
	assert.Equal(t, [2]int32{150, 80}, [2]int32{x, y})
	d.setCursor(600, 420)
	require.NoError(t, a.dragCard(ipc.DragEnd, 0, 0))
	assert.False(t, a.st.dragging())
	dropped, ok := a.st.droppedPosition()
	require.True(t, ok)
	assert.Equal(t, point{200, 120}, dropped)

	d.change(func(d *fakeDesktop) { d.noCursor = true })
	err := a.dragCard(ipc.DragStart, 0, 0)
	assert.Equal(t, ipc.KindInternal, ipc.From(err).Kind)
}

func TestDragCardOverTheGameKeepsItOnTheGame(t *testing.T) {
	a, d, _ := newTestApp(t, platformtest.Options{Window: game()})
	a.st.setLayout(ipc.OverlayLayout{Cover: true})
	a.st.setCardPosition(point{100, 100})
	d.setCursor(500, 400)
	require.NoError(t, a.dragCard(ipc.DragStart, 0, 0))
	d.setCursor(5000, 5000)
	require.NoError(t, a.dragCard(ipc.DragMove, 0, 0))
	card, _ := a.st.cardPosition()
	assert.Equal(t, point{1920 - 420, 1080 - 120}, card, "the whole width and 120 px of it stay on the game")
	l := a.st.layout()
	assert.True(t, l.Cover)
	assert.InDelta(t, 1500, l.X, 1e-9)
	assert.InDelta(t, 960, l.Y, 1e-9)
	d.setCursor(-5000, -5000)
	require.NoError(t, a.dragCard(ipc.DragMove, 0, 0))
	card, _ = a.st.cardPosition()
	assert.Equal(t, point{0, 0}, card)
	x, y, _, _ := d.overlay.Bounds()
	assert.Equal(t, [2]int32{0, 0}, [2]int32{x, y}, "the covering window does not move")
}

func TestResizeOverlayFitsTheCardOnTheMonitor(t *testing.T) {
	testCases := []struct {
		name           string
		width, height  float64
		start          point
		noMonitor      bool
		expectedBounds [4]int32
	}{
		{"Fits", 420, 300, point{100, 100}, false, [4]int32{100, 100, 420, 300}},
		{"PulledOntoTheMonitor", 600, 500, point{1800, 900}, false, [4]int32{1320, 580, 600, 500}},
		{"UnmeasuredWidth", math.NaN(), 300, point{0, 0}, false, [4]int32{0, 0, 420, 300}},
		{"NarrowerThanTheMinimum", 100, 300, point{0, 0}, false, [4]int32{0, 0, 360, 300}},
		{"NarrowerThanTheSettingWhileResized", 380, 300, point{0, 0}, false, [4]int32{0, 0, 380, 300}},
		{"WiderThanTheMonitor", 5000, 300, point{0, 0}, false, [4]int32{0, 0, 1920, 300}},
		{"TallerThanTheMonitor", 420, 5000, point{0, 0}, false, [4]int32{0, 0, 420, 1064}},
		{"NoMonitor", 600, 500, point{1800, 900}, true, [4]int32{1800, 900, 600, 500}},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			a, d, _ := newTestApp(t, platformtest.Options{})
			d.overlay.SetPosition(tc.start.X, tc.start.Y)
			d.change(func(d *fakeDesktop) { d.noMonitor = tc.noMonitor })
			a.resizeOverlay(tc.width, tc.height)
			assert.Equal(t, tc.expectedBounds, bounds(&d.overlay))
			assert.Equal(t, [3]int32{tc.expectedBounds[2], tc.expectedBounds[3], 12}, d.roundedAs(&d.overlay))
			_, height := a.st.cardPosition()
			assert.InDelta(t, float64(tc.expectedBounds[3]), height, 1e-9)
		})
	}
}

func TestResizeOverlayFollowsThePanelWidthSetting(t *testing.T) {
	a, d, _ := newTestApp(t, platformtest.Options{})
	withSettings(a.st, func(s *config.Settings) { s.Overlay.Width, s.Overlay.Scale = 600, 1.5 })
	a.resizeOverlay(math.NaN(), 300)
	assert.Equal(t, [4]int32{0, 0, 900, 450}, bounds(&d.overlay), "an unmeasured card is the setting's width, zoomed")
	assert.InDelta(t, 600, a.st.cardWidthCSS(), 1e-9)

	a.resizeOverlay(1300, 300)
	assert.Equal(t, [4]int32{0, 0, 1920, 450}, bounds(&d.overlay), "two columns, capped to the monitor")
	assert.InDelta(t, 1280, a.st.cardWidthCSS(), 1e-9)
}

func TestResizeOverlayWhileResizingKeepsTheWindowInPlace(t *testing.T) {
	testCases := []struct {
		name           string
		start          point
		expectedBounds [4]int32
	}{
		{"GrowsIntoTheRoomLeft", point{1500, 800}, [4]int32{1500, 800, 420, 280}},
		{"NeverBelowTheMinimum", point{1800, 1000}, [4]int32{1800, 1000, 360, 120}},
		{"FitsWithRoomToSpare", point{100, 100}, [4]int32{100, 100, 600, 500}},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			a, d, _ := newTestApp(t, platformtest.Options{})
			d.overlay.SetPosition(tc.start.X, tc.start.Y)
			a.resizeCard(true)
			a.resizeOverlay(600, 500)
			assert.Equal(t, tc.expectedBounds, bounds(&d.overlay))
			assert.InDelta(t, float64(tc.expectedBounds[2]), a.st.cardWidthCSS(), 1e-9)
		})
	}
}

func TestResizeOverlayAfterResizingKeepsTheCardOnScreenAgain(t *testing.T) {
	a, d, _ := newTestApp(t, platformtest.Options{})
	d.overlay.SetPosition(1500, 800)
	a.resizeCard(true)
	a.resizeOverlay(600, 500)
	a.resizeCard(false)
	a.resizeOverlay(600, 500)
	assert.Equal(t, [4]int32{1320, 580, 600, 500}, bounds(&d.overlay))
}

func TestResizeOverlayOverTheGameLeavesAResizedCardInPlace(t *testing.T) {
	a, d, _ := newTestApp(t, platformtest.Options{Window: game()})
	d.overlay.SetSize(1920, 1080)
	a.st.setLayout(ipc.OverlayLayout{Cover: true})
	a.st.setCardPosition(point{100, 700})
	a.resizeCard(true)
	a.resizeOverlay(420, 600)
	card, _ := a.st.cardPosition()
	assert.Equal(t, point{100, 700}, card)
	assert.Empty(t, d.named(ipc.EventOverlayLayout))
}

func TestHideOverlayEndsAResize(t *testing.T) {
	a, _, _ := newTestApp(t, platformtest.Options{})
	a.resizeCard(true)
	a.hideOverlay()
	assert.False(t, a.st.resizingCard.Load())
}

func TestNewStateStartsAtThePanelWidthSetting(t *testing.T) {
	settings := config.DefaultSettings()
	settings.Overlay.Width = 540
	st, err := NewState(StateOptions{Settings: settings})
	require.NoError(t, err)
	assert.InDelta(t, 540, st.cardWidthCSS(), 1e-9)
}

func TestResizeOverlayOverTheGamePullsAnUnmovedCardUp(t *testing.T) {
	a, d, _ := newTestApp(t, platformtest.Options{Window: game()})
	d.overlay.SetSize(1920, 1080)
	a.st.setLayout(ipc.OverlayLayout{Cover: true})
	a.st.setCardPosition(point{100, 700})
	a.resizeOverlay(420, 300)
	card, _ := a.st.cardPosition()
	assert.Equal(t, point{100, 700}, card, "fits")
	assert.Empty(t, d.named(ipc.EventOverlayLayout))

	a.resizeOverlay(420, 600)
	card, _ = a.st.cardPosition()
	assert.Equal(t, point{100, 480}, card)
	layouts := d.named(ipc.EventOverlayLayout)
	require.Len(t, layouts, 1)
	assert.InDelta(t, 480, layouts[0].(ipc.OverlayLayout).Y, 1e-9)
	assert.Equal(t, [4]int32{0, 0, 1920, 1080}, bounds(&d.overlay), "the covering window keeps its size")

	a.st.setCardPosition(point{100, 700})
	a.st.cardMoved.Store(true)
	a.resizeOverlay(420, 600)
	card, _ = a.st.cardPosition()
	assert.Equal(t, point{100, 700}, card, "a card the user moved stays")
}

func TestWhenIdleWaitsForThePanelAndTheSettingsToClose(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game()})
		ran := make(chan struct{})
		ranYet := func() bool {
			select {
			case <-ran:
				return true
			default:
				return false
			}
		}
		a.st.overlayVisible.Store(true)
		d.settings.Show()
		a.WhenIdle(func() { close(ran) })
		time.Sleep(time.Second)
		synctest.Wait()
		assert.False(t, ranYet(), "ran while the panel was shown")
		a.st.overlayVisible.Store(false)
		time.Sleep(overlayIdlePoll)
		synctest.Wait()
		assert.False(t, ranYet(), "ran while the settings were shown")
		d.settings.Hide()
		time.Sleep(overlayIdlePoll)
		synctest.Wait()
		assert.True(t, ranYet(), "did not run once both closed")
	})
}

func TestGameCursorNeedsAHotkeyHostThatKnowsIt(t *testing.T) {
	f := &Flow{st: &State{}}
	_, _, ok := f.gameCursor()
	assert.False(t, ok, "no platform")
	f.st.platform = &platform.Platform{}
	_, _, ok = f.gameCursor()
	assert.False(t, ok, "no game cursor")
}

func TestWhenIdleGivesUpWhenTheFlowStops(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		p, _ := platformtest.New(platformtest.Options{Window: game()})
		st.platform = &p
		f := NewFlow(ctx, st, &fakeDesktop{})
		st.overlayVisible.Store(true)
		ran := false
		f.WhenIdle(func() { ran = true })
		cancel()
		time.Sleep(overlayIdlePoll)
		synctest.Wait()
		assert.False(t, ran)
	})
}
