package app

import (
	"math"
	"os"
	"runtime"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/config"
	"github.com/BorrowedMirror/divvy/internal/core"
	"github.com/BorrowedMirror/divvy/internal/core/coretest"
	"github.com/BorrowedMirror/divvy/internal/data"
	"github.com/BorrowedMirror/divvy/internal/ipc"
	"github.com/BorrowedMirror/divvy/internal/platform"
	"github.com/BorrowedMirror/divvy/internal/platform/platformtest"
)

func TestMain(m *testing.M) {
	// Decode the bundled data outside any synctest bubble: the decoder's goroutines must not
	// belong to one test's bubble.
	if _, err := data.Bundled(); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

// --- fakes ---

type fakeWindow struct {
	mu                   sync.Mutex
	visible, focused     bool
	x, y, w, h           int32
	zoom                 float64
	js                   []string
	frameless, alwaysTop bool
}

var _ Window = (*fakeWindow)(nil)

func (w *fakeWindow) Show()                { w.mu.Lock(); w.visible = true; w.mu.Unlock() }
func (w *fakeWindow) Hide()                { w.mu.Lock(); w.visible, w.focused = false, false; w.mu.Unlock() }
func (w *fakeWindow) Focus()               { w.mu.Lock(); w.focused = true; w.mu.Unlock() }
func (w *fakeWindow) IsVisible() bool      { w.mu.Lock(); defer w.mu.Unlock(); return w.visible }
func (w *fakeWindow) IsFocused() bool      { w.mu.Lock(); defer w.mu.Unlock(); return w.focused }
func (w *fakeWindow) ScaleFactor() float64 { return 1 }
func (w *fakeWindow) Bounds() (x, y, wd, h int32) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.x, w.y, w.w, w.h
}
func (w *fakeWindow) SetPosition(x, y int32) { w.mu.Lock(); w.x, w.y = x, y; w.mu.Unlock() }
func (w *fakeWindow) SetSize(wd, h int32)    { w.mu.Lock(); w.w, w.h = wd, h; w.mu.Unlock() }
func (w *fakeWindow) SetLogicalBounds(x, y, wd, h float64) {
	w.SetPosition(int32(x), int32(y))
	w.SetSize(int32(wd), int32(h))
}
func (w *fakeWindow) SetLogicalSize(wd, h float64) { w.SetSize(int32(wd), int32(h)) }
func (w *fakeWindow) SetZoom(z float64)            { w.mu.Lock(); w.zoom = z; w.mu.Unlock() }
func (w *fakeWindow) ExecJS(js string)             { w.mu.Lock(); w.js = append(w.js, js); w.mu.Unlock() }
func (w *fakeWindow) SetAlwaysOnTop(on bool)       { w.mu.Lock(); w.alwaysTop = on; w.mu.Unlock() }
func (w *fakeWindow) SetFrameless(frameless bool) {
	w.mu.Lock()
	w.frameless = frameless
	w.mu.Unlock()
}
func (w *fakeWindow) SetSkipTaskbar(bool) {}
func (w *fakeWindow) Center()             {}

func (w *fakeWindow) isFrameless() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.frameless }
func (w *fakeWindow) zoomFactor() float64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.zoom
}

func (w *fakeWindow) scripts() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string{}, w.js...)
}

type emitted struct {
	name    string
	payload any
}

type fakeDesktop struct {
	overlay, settings, notice fakeWindow
	onRefocusGame             func()

	mu            sync.Mutex
	cursor        [2]float64
	events        []emitted
	opened        []string
	tray          string
	raised        int                 // BringToFront calls that focus
	rounded       map[Window][3]int32 // last RoundWindow per window: width, height, radius
	anchored      int
	anchor        [3]int32
	detached      map[Window]bool // windows DetachFromGame was called for
	fullscreen    map[Window]bool
	coversOutput  map[Window]bool
	coverKeyboard platform.KeyboardMode
	region        platform.Rect
	outputAt      map[Window][2]int32
	utility       map[Window]bool
	directMoves   int

	// Failures and gaps a test can switch on.
	openErr, raiseErr, anchorErr, moveErr error
	noCursor, noMonitor                   bool
}

var _ Desktop = (*fakeDesktop)(nil)

func (d *fakeDesktop) Overlay() Window  { return &d.overlay }
func (d *fakeDesktop) Settings() Window { return &d.settings }
func (d *fakeDesktop) Notice() Window   { return &d.notice }
func (d *fakeDesktop) CursorPosition() (x, y float64, ok bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cursor[0], d.cursor[1], !d.noCursor
}

func (d *fakeDesktop) MonitorAt(float64, float64) (Area, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.noMonitor {
		return Area{}, false
	}
	return Area{X: 0, Y: 0, Width: 1920, Height: 1080}, true
}

func (d *fakeDesktop) Emit(name string, payload any) {
	d.mu.Lock()
	d.events = append(d.events, emitted{name, payload})
	d.mu.Unlock()
}

func (d *fakeDesktop) OpenURL(u string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.openErr != nil {
		return d.openErr
	}
	d.opened = append(d.opened, u)
	return nil
}

func (d *fakeDesktop) BringToFront(w Window, _ *uint64, focus bool) error {
	d.mu.Lock()
	err := d.raiseErr
	d.mu.Unlock()
	if focus {
		w.Focus()
		d.mu.Lock()
		d.raised++
		d.mu.Unlock()
	}
	return err
}
func (d *fakeDesktop) ShowInactive(w Window) { w.Show() }
func (d *fakeDesktop) DetachFromGame(w Window) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.detached == nil {
		d.detached = map[Window]bool{}
	}
	d.detached[w] = true
}

func (d *fakeDesktop) RefocusGame(*uint64) {
	d.mu.Lock()
	f := d.onRefocusGame
	d.mu.Unlock()
	if f != nil {
		f()
	}
}

func (d *fakeDesktop) SetFullscreen(w Window, on bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.fullscreen == nil {
		d.fullscreen = map[Window]bool{}
	}
	d.fullscreen[w] = on
}

func (d *fakeDesktop) isFullscreen(w Window) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.fullscreen[w]
}

func (d *fakeDesktop) RoundWindow(w Window, width, height, radius int32) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.rounded == nil {
		d.rounded = map[Window][3]int32{}
	}
	d.rounded[w] = [3]int32{width, height, radius}
}

func (d *fakeDesktop) MoveDirect(Window, int32, int32) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.directMoves++
	return d.moveErr
}

// change sets failure knobs while the flow's goroutines may be reading them.
func (d *fakeDesktop) change(f func(d *fakeDesktop)) { d.mu.Lock(); f(d); d.mu.Unlock() }

func (d *fakeDesktop) directMoveCount() int { d.mu.Lock(); defer d.mu.Unlock(); return d.directMoves }

func (d *fakeDesktop) CoverOutput(w Window, on bool, keyboard platform.KeyboardMode) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.coversOutput == nil {
		d.coversOutput = map[Window]bool{}
	}
	d.coversOutput[w] = on
	d.coverKeyboard = keyboard
	return on
}

func (d *fakeDesktop) SetUtility(w Window, on bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.utility == nil {
		d.utility = map[Window]bool{}
	}
	d.utility[w] = on
}

func (d *fakeDesktop) isUtility(w Window) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.utility[w]
}

func (d *fakeDesktop) MoveToOutput(w Window, x, y int32) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.outputAt == nil {
		d.outputAt = map[Window][2]int32{}
	}
	d.outputAt[w] = [2]int32{x, y}
}

func (d *fakeDesktop) movedToOutput(w Window) ([2]int32, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p, ok := d.outputAt[w]
	return p, ok
}

func (d *fakeDesktop) SetInputRegion(_ Window, rect platform.Rect) {
	d.mu.Lock()
	d.region = rect
	d.mu.Unlock()
}

func (d *fakeDesktop) inputRegion() platform.Rect {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.region
}

func (d *fakeDesktop) keyboardMode() platform.KeyboardMode {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.coverKeyboard
}

func (d *fakeDesktop) coveringOutput(w Window) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.coversOutput[w]
}

func (d *fakeDesktop) AnchorLayer(_ Window, right bool, top, side int32) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.anchored++
	d.anchor = [3]int32{top, side, map[bool]int32{false: 0, true: 1}[right]}
	return d.anchorErr
}

// lastAnchor is the last AnchorLayer call's top and side margins, and 1 for the right edge.
func (d *fakeDesktop) lastAnchor() [3]int32 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.anchor
}
func (d *fakeDesktop) RelabelTray(language string) { d.mu.Lock(); d.tray = language; d.mu.Unlock() }

func (d *fakeDesktop) setCursor(x, y float64) {
	d.mu.Lock()
	d.cursor = [2]float64{x, y}
	d.mu.Unlock()
}

func (d *fakeDesktop) roundedAs(w Window) [3]int32 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.rounded[w]
}

func (d *fakeDesktop) raises() int { d.mu.Lock(); defer d.mu.Unlock(); return d.raised }

func (d *fakeDesktop) named(name string) []any {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []any
	for _, e := range d.events {
		if e.name == name {
			out = append(out, e.payload)
		}
	}
	return out
}

func (d *fakeDesktop) openedURLs() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string{}, d.opened...)
}

func game() platform.WindowInfo {
	return platformtest.GameWindow(platform.Rect{X: 0, Y: 0, Width: 1920, Height: 1080})
}

// newTestApp builds an app on fake platform parts and a fake desktop. Its background work
// stops when the test ends.
func newTestApp(t *testing.T, opts platformtest.Options) (*App, *fakeDesktop, platformtest.Handles) {
	t.Helper()
	return newTestAppOn(t, newTestState(t), opts)
}

// newTestAppOn builds the app on st. In a synctest bubble, build st outside it: its price
// sources' caches run goroutines for the life of the process.
func newTestAppOn(t *testing.T, st *State, opts platformtest.Options) (*App, *fakeDesktop, platformtest.Handles) {
	t.Helper()
	p, handles := platformtest.New(opts)
	st.platform = &p
	d := &fakeDesktop{cursor: [2]float64{500, 400}}
	return NewApp(NewFlow(t.Context(), st, d), nil), d, handles
}

func corpusText(t *testing.T, id string) string {
	t.Helper()
	text, err := coretest.CorpusText(id)
	require.NoError(t, err)
	return text
}

// --- tests ---

func TestNothingCopiedStaysQuiet(t *testing.T) {
	for _, e := range []error{platform.Timeout(500 * time.Millisecond), platform.ErrNoItemText} {
		assert.True(t, isSilentFailure(copyError(e)), e)
		assert.Equal(t, ipc.KindNoItem, ipc.From(copyError(e)).Kind)
	}
	backend := copyError(platform.Backend("xdo failed"))
	assert.Equal(t, ipc.KindPlatform, ipc.From(backend).Kind)
	assert.False(t, isSilentFailure(backend))
	assert.False(t, isSilentFailure(ipc.NewError(ipc.KindParse, "unknown item class")))
	assert.True(t, isSilentFailure(errBusy))
	assert.Equal(t, ipc.KindBusy, ipc.From(errBusy).Kind)
}

func TestPriceCheckCopiesParsesAndShowsTheOverlay(t *testing.T) {
	item := corpusText(t, "gloves/rare-stocky-mitts")
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{Window: game(), ItemText: item, AdvancedText: item})
		s := NewService(a)
		resp, err := s.PriceCheck(t.Context(), ipc.PriceCheckRequest{Pinned: true})
		require.NoError(t, err)
		assert.Equal(t, "Stocky Mitts", resp.Item.BaseType)
		assert.True(t, d.overlay.IsVisible())
		assert.True(t, a.st.pinned.Load())
		copied := d.named(ipc.EventItemCopied)
		require.Len(t, copied, 1)
		assert.True(t, copied[0].(ipc.ItemCopied).Pinned)
		snap := s.GetOverlaySnapshot()
		require.NotNil(t, snap)
		assert.Equal(t, resp.Item.BaseType, snap.Item.BaseType)
		assert.NotEmpty(t, h.InputSimulator.Sent(), "the copy chord was sent")
	})
}

func TestPriceCheckOutsideTheGameIsSilent(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{Window: game(), ItemText: "anything"})
		h.WindowTracker.SetFocused(false)
		_, _, err := a.runPriceCheck(t.Context(), false)
		require.ErrorIs(t, err, errNotFocused)
		assert.True(t, isSilentFailure(err))
		assert.False(t, d.overlay.IsVisible())
	})
}

func TestTriggerShowsParseFailures(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game(), ItemText: "Item Class: Nonsense\nRarity: Rare\n--------\nWhat"})
		a.Trigger(false)
		synctest.Wait()
		require.Len(t, d.named(ipc.EventPriceFailed), 1)
		assert.True(t, d.overlay.IsVisible())
	})
}

// The game gets focus back only once the panel counts as hidden: the X11 focus guard re-shows
// a panel that is still shown while the game is focused.
func TestHidingThePanelMarksItHiddenBeforeRefocusingTheGame(t *testing.T) {
	item := corpusText(t, "gloves/rare-stocky-mitts")
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game(), ItemText: item, AdvancedText: item})
		a.Trigger(false)
		synctest.Wait()
		d.overlay.Focus()
		visibleAtRefocus := true
		d.onRefocusGame = func() { visibleAtRefocus = st.overlayVisible.Load() }
		a.hideOverlay()
		assert.False(t, visibleAtRefocus)
	})
}

func TestTriggerDropsPressesWithinTheDebounce(t *testing.T) {
	item := corpusText(t, "gloves/rare-stocky-mitts")
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game(), ItemText: item, AdvancedText: item})
		a.Trigger(false)
		synctest.Wait()
		a.hideOverlay()
		a.Trigger(false) // within 150 ms of the first: dropped, silently
		synctest.Wait()
		assert.Len(t, d.named(ipc.EventItemCopied), 1)
		assert.Empty(t, d.named(ipc.EventPriceFailed))
		time.Sleep(flowGateDebounce)
		a.Trigger(false)
		synctest.Wait()
		assert.Len(t, d.named(ipc.EventItemCopied), 2)
	})
}

func TestQueryWithoutAnItemFails(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, _, _ := newTestAppOn(t, st, platformtest.Options{})
		_, err := NewService(a).QueryPrice(t.Context(), core.FilterSet{})
		assert.Equal(t, ipc.KindNoItem, ipc.From(err).Kind)
	})
}

func TestApplySettingsRollsBackHotkeysOnConflict(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		before := a.st.Settings()
		require.NoError(t, a.RegisterSettingsHotkeys())

		next := before.Clone()
		next.Hotkeys.PriceCheck = platform.NewChord("KeyK", platform.Ctrl)
		h.Hotkeys.Block(next.Hotkeys.PriceCheck)
		_, err := a.applySettings(next)
		require.Error(t, err)
		assert.Equal(t, before.Hotkeys.PriceCheck, h.Hotkeys.Registered()[platform.Action(platform.PriceCheck)], "rolled back")
		assert.Empty(t, d.named(ipc.EventSettingsChanged))
		assert.Equal(t, before.Hotkeys.PriceCheck, a.st.Settings().Hotkeys.PriceCheck)
		assert.Len(t, a.st.recentErrors(), 1)
	})
}

func TestApplySettingsSavesAndBroadcasts(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		paths := config.Under(t.TempDir())
		a.st.paths = &paths
		next := a.st.Settings()
		next.UI.Language = "de"
		next.Overlay.Scale = 1.25
		next.Chat.Commands = append(next.Chat.Commands, config.ChatCommand{Text: "/hideout", Send: true, Chord: platform.NewChord("F9", platform.Ctrl, platform.Shift)})
		saved, err := NewService(a).SaveSettings(t.Context(), next)
		require.NoError(t, err)
		assert.Equal(t, "de", saved.UI.Language)
		assert.Equal(t, "de", d.tray)
		assert.InDelta(t, 1.25, d.overlay.zoomFactor(), 1e-9)
		require.Len(t, d.named(ipc.EventSettingsChanged), 1)
		loaded, err := config.Load(paths)
		require.NoError(t, err)
		assert.Equal(t, "de", loaded.UI.Language)
		// A new chat command's chord is registered right away.
		idx := uint8(len(next.Chat.Commands) - 1)
		assert.Equal(t, "F9", h.Hotkeys.Registered()[platform.ChatAction(idx)].Key)
	})
}

func TestHotkeysFollowGameFocus(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, _, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.st.followFocus.Store(true)
		h.WindowTracker.SetFocused(false)
		require.NoError(t, a.RegisterSettingsHotkeys())
		assert.Empty(t, h.Hotkeys.Registered(), "released while the game is not focused")
		h.WindowTracker.SetFocused(true)
		a.SyncHotkeysToFocus()
		assert.NotEmpty(t, h.Hotkeys.Registered())
	})
}

func TestHotkeysStayWhileADivvyWindowIsFocused(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.st.followFocus.Store(true)
		h.WindowTracker.SetFocused(false)
		d.overlay.Show()
		d.overlay.Focus() // the panel took focus from the game
		a.SyncHotkeysToFocus()
		assert.NotEmpty(t, h.Hotkeys.Registered(), "Ctrl+Alt+D must still close the focused panel")
		d.overlay.Hide()
		a.SyncHotkeysToFocus()
		assert.Empty(t, h.Hotkeys.Registered(), "released once neither the game nor Divvy has focus")
	})
}

func TestHotkeysAreRecheckedWhenADivvyWindowTakesFocusLate(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.st.followFocus.Store(true)
		h.WindowTracker.SetFocused(false)
		a.st.overlayVisible.Store(true) // open, but the WM has not focused it yet
		a.SyncHotkeysToFocus()
		assert.Empty(t, h.Hotkeys.Registered())
		d.overlay.Focus()
		time.Sleep(focusRecheck)
		synctest.Wait()
		assert.NotEmpty(t, h.Hotkeys.Registered(), "grabbed again by the recheck")
	})
}

func TestOpenTradeRefusesOtherSites(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{})
		s := NewService(a)
		require.Error(t, s.OpenTrade("https://example.com/trade2"))
		require.NoError(t, s.OpenTrade("https://www.pathofexile.com/trade2/search/poe2/Standard/abc"))
		assert.Equal(t, []string{"https://www.pathofexile.com/trade2/search/poe2/Standard/abc"}, d.openedURLs())
	})
}

func TestRebindHotkeyRejectsMissingCommands(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, _, _ := newTestAppOn(t, st, platformtest.Options{})
		err := NewService(a).RebindHotkey(t.Context(), platform.ChatAction(40), platform.NewChord("F1"))
		assert.Equal(t, ipc.KindConfig, ipc.From(err).Kind)
	})
}

func TestSettingsCoverTheGameWhenTracked(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game()})
		s := NewService(a)
		require.NoError(t, s.OpenSettingsTab("hotkeys"))
		assert.True(t, d.settings.IsVisible())
		assert.True(t, d.settings.isFrameless())
		js := d.settings.scripts()
		require.Len(t, js, 1)
		assert.Contains(t, js[0], "dataset.overlay = '1'")
		assert.Contains(t, js[0], "#/settings?tab=hotkeys")
		require.Error(t, s.OpenSettingsTab("../x"))
	})
}

// A window covering a fullscreen game is fullscreen too: the window manager keeps an ordinary
// window out of the space panels reserve (an exclusive waybar), which the game covers.
func TestSettingsLeaveTheDimToThePanel(t *testing.T) {
	item := corpusText(t, "gloves/rare-stocky-mitts")
	for _, backend := range []platform.BackendKind{platform.BackendX11, platform.BackendWayland} {
		t.Run(string(backend), func(t *testing.T) {
			st := newTestState(t)
			st.backend = backend
			synctest.Test(t, func(t *testing.T) {
				a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game(), ItemText: item, AdvancedText: item})
				lastJS := func() string { js := d.settings.scripts(); return js[len(js)-1] }
				_, _, err := a.handleItemText(item, false)
				require.NoError(t, err)

				a.ShowSettings("settings")
				assert.Contains(t, lastJS(), "dataset.dimmed = '1'")

				a.hideOverlay()
				assert.Contains(t, lastJS(), "dataset.dimmed = '0'", "the panel closed under the settings")
				a.hideSettings()

				a.ShowSettings("settings")
				assert.Contains(t, lastJS(), "dataset.dimmed = '0'", "no panel")
			})
		})
	}
}

func TestSettingsOverTheGameFollowItsFullscreenState(t *testing.T) {
	fullscreen := game()
	fullscreen.Fullscreen = true
	testCases := []struct {
		name     string
		game     platform.WindowInfo
		expected bool
	}{
		{"WindowedGame", game(), false},
		{"FullscreenGame", fullscreen, true},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			st := newTestState(t)
			synctest.Test(t, func(t *testing.T) {
				a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: tc.game})
				a.ShowSettings("settings")
				assert.Equal(t, tc.expected, d.isFullscreen(&d.settings))

				// The game switches mode while the settings are open: they follow.
				a.onWindowEvent(platform.WindowEvent{Type: platform.WindowMoved, Rect: tc.game.Rect, Fullscreen: !tc.expected})
				assert.Equal(t, !tc.expected, d.isFullscreen(&d.settings))
			})
		})
	}
}

// Wayland-native, the settings cover the whole output with the backdrop, as they cover the
// game elsewhere.
func TestWaylandSettingsCoverTheOutput(t *testing.T) {
	st := newTestState(t)
	st.backend = platform.BackendWayland
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.ShowSettings("settings")
		assert.True(t, d.coveringOutput(&d.settings))
		assert.True(t, a.st.settingsOverlay.Load())
		assert.True(t, d.settings.IsVisible())
	})
}

func TestWaylandPanelsTakeTheKeyboardExclusivelyOnlyWhenNotFocused(t *testing.T) {
	openSettings := func(a *Flow, d *fakeDesktop) *fakeWindow { a.ShowSettings("settings"); return &d.settings }
	openPanel := func(a *Flow, d *fakeDesktop) *fakeWindow { a.showOverlay(); return &d.overlay }
	unpin := func(a *Flow, d *fakeDesktop) *fakeWindow {
		a.setPinned(true)
		a.showOverlay()
		a.setOverlayPinned(false)
		return &d.overlay
	}
	testCases := []struct {
		name     string
		open     func(a *Flow, d *fakeDesktop) *fakeWindow
		focused  bool
		then     func(a *Flow)
		expected platform.KeyboardMode
	}{
		{"SettingsFocused", openSettings, true, nil, platform.KeyboardOnDemand},
		{"SettingsNotFocused", openSettings, false, nil, platform.KeyboardExclusive},
		{"SettingsClosed", openSettings, false, (*Flow).hideSettings, platform.KeyboardOnDemand},
		{"PanelFocused", openPanel, true, nil, platform.KeyboardOnDemand},
		{"PanelNotFocused", openPanel, false, nil, platform.KeyboardExclusive},
		{"PanelClosed", openPanel, false, (*Flow).hideOverlay, platform.KeyboardOnDemand},
		{"PanelPinned", openPanel, false, func(a *Flow) { a.setOverlayPinned(true) }, platform.KeyboardNone},
		{"PanelUnpinnedNotFocused", unpin, false, nil, platform.KeyboardExclusive},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			st := newTestState(t)
			st.backend = platform.BackendWayland
			synctest.Test(t, func(t *testing.T) {
				a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game()})
				w := tc.open(a.Flow, d)
				if tc.then != nil {
					tc.then(a.Flow)
				}
				w.mu.Lock()
				w.focused = tc.focused
				w.mu.Unlock()
				assert.NotEqual(t, platform.KeyboardExclusive, d.keyboardMode())
				time.Sleep(keyboardFallback)
				synctest.Wait()
				assert.Equal(t, tc.expected, d.keyboardMode())
			})
		})
	}
}

// `divvy --settings` presses the open settings hotkey: it opens the settings, then closes them.
func TestSettingsHotkeyPressToggles(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{})
		a.PressHotkey(platform.Action(platform.OpenSettings))
		assert.True(t, d.settings.IsVisible())
		a.PressHotkey(platform.Action(platform.OpenSettings))
		assert.False(t, d.settings.IsVisible())
	})
}

// Covering the game, the settings are a utility window, which tiling window managers (sway,
// Hyprland) float rather than tile; away from it, a normal window again.
func TestSettingsOverTheGameAreAUtilityWindow(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.ShowSettings("settings")
		assert.True(t, d.isUtility(&d.settings))
		d.settings.Hide()
		h.WindowTracker.CloseWindow()
		a.ShowSettings("settings")
		assert.False(t, d.isUtility(&d.settings))
	})
}

func TestSettingsAwayFromTheGameAreNotFullscreen(t *testing.T) {
	fullscreen := game()
	fullscreen.Fullscreen = true
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{Window: fullscreen})
		a.ShowSettings("settings")
		require.True(t, d.isFullscreen(&d.settings))
		h.WindowTracker.CloseWindow()
		a.ShowSettings("settings")
		assert.False(t, d.isFullscreen(&d.settings))
	})
}

func TestSettingsAwayFromTheGameAreABorderlessRoundedWindow(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{})
		d.settings.SetSize(900, 680)
		a.ShowSettings("settings")
		assert.True(t, d.settings.IsVisible())
		assert.True(t, d.settings.isFrameless(), "borderless: the page draws its own title bar")
		assert.Contains(t, d.settings.scripts()[0], "dataset.overlay = '0'")
		assert.Equal(t, [3]int32{900, 680, 12}, d.roundedAs(&d.settings))

		// The window manager resized it: the rounded corners follow.
		d.settings.SetSize(1400, 900)
		a.SettingsResized()
		assert.Equal(t, [3]int32{1400, 900, 12}, d.roundedAs(&d.settings))
	})
}

func TestHotkeyLoopHidesAnOpenOverlay(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.RunHotkeyLoop(t.Context())
		d.overlay.Show()
		a.st.overlayVisible.Store(true)
		h.Hotkeys.Fire(platform.Action(platform.PriceCheck))
		synctest.Wait()
		assert.False(t, d.overlay.IsVisible())
	})
}

// Wayland-native the compositor holds the hotkeys all the time: Divvy acts on them only while
// the game (or a Divvy window) has focus. `divvy --settings` from elsewhere still works.
func TestWaylandHotkeysOnlyActWhileTheGameIsFocused(t *testing.T) {
	st := newTestState(t)
	st.backend = platform.BackendWayland
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.RunHotkeyLoop(t.Context())
		h.WindowTracker.SetFocused(false)
		h.Hotkeys.Fire(platform.Action(platform.OpenSettings))
		synctest.Wait()
		assert.False(t, d.settings.IsVisible(), "pressed in another app")

		h.WindowTracker.SetFocused(true)
		h.Hotkeys.Fire(platform.Action(platform.OpenSettings))
		synctest.Wait()
		assert.True(t, d.settings.IsVisible())

		d.settings.Hide()
		h.WindowTracker.SetFocused(false)
		a.PressHotkey(platform.Action(platform.OpenSettings))
		assert.True(t, d.settings.IsVisible(), "divvy --settings")
	})
}

// Wayland-native the compositor's bindings hold the hotkeys' keys only while the game (or an
// open Divvy window) has focus, so the game never gets them and other applications do.
func TestWaylandHotkeyKeysFollowTheGamesFocus(t *testing.T) {
	st := newTestState(t)
	st.backend = platform.BackendWayland
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.RunGameFollower(t.Context())
		h.WindowTracker.SetFocused(false)
		require.True(t, h.WindowTracker.Emit(platform.WindowEvent{Type: platform.WindowFocusChanged, Focused: false}))
		synctest.Wait()
		assert.True(t, h.Hotkeys.Suspended(), "another application has focus")

		h.WindowTracker.SetFocused(true)
		require.True(t, h.WindowTracker.Emit(platform.WindowEvent{Type: platform.WindowFocusChanged, Focused: true}))
		synctest.Wait()
		assert.False(t, h.Hotkeys.Suspended())

		// An open Divvy window keeps them, so its hotkey can close it.
		h.WindowTracker.SetFocused(false)
		d.settings.Show()
		require.True(t, h.WindowTracker.Emit(platform.WindowEvent{Type: platform.WindowFocusChanged, Focused: false}))
		synctest.Wait()
		assert.False(t, h.Hotkeys.Suspended())
	})
}

func TestEscFromTheHookClosesAnUnpinnedPanel(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{Window: game()})
		a.RunInputLoop(t.Context())
		d.overlay.Show()
		a.st.overlayVisible.Store(true)
		h.InputListener.Emit(platform.InputEvent{Type: platform.KeyDown, Key: "Escape"})
		synctest.Wait()
		assert.False(t, d.overlay.IsVisible())
	})
}

func TestNothingCopiedIsNotRecordedAsAnError(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, _, _ := newTestAppOn(t, st, platformtest.Options{Window: game()}) // the game copies nothing: the copy times out
		_, _, err := a.runPriceCheck(t.Context(), false)
		require.Error(t, err)
		assert.True(t, isSilentFailure(err))
		assert.Empty(t, a.st.recentErrors(), "no item under the cursor is not a diagnostics error")
	})
}

func TestFocusGuardTakesFocusBackFromTheGameAFewTimes(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the focus guard runs only on Linux/X11 (startFocusGuard)")
	}
	item := corpusText(t, "gloves/rare-stocky-mitts")
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{Window: game(), ItemText: item, AdvancedText: item})
		_, _, err := a.handleItemText(item, false)
		require.NoError(t, err)
		assert.Equal(t, 1, d.raises(), "shown and focused")
		h.WindowTracker.SetFocused(true) // Wine keeps re-activating the game
		time.Sleep(focusGuard)
		synctest.Wait()
		assert.Equal(t, 1+maxRefocus, d.raises(), "re-focused at most maxRefocus times")
	})
}

// Unpinned, the panel covers the game, so it is fullscreen over a fullscreen game; pinned, it
// is just the card.
func TestPricePanelOverAFullscreenGameIsFullscreenUnlessPinned(t *testing.T) {
	item := corpusText(t, "gloves/rare-stocky-mitts")
	fullscreen := game()
	fullscreen.Fullscreen = true
	testCases := []struct {
		name     string
		pinned   bool
		expected bool
	}{
		{"Unpinned", false, true},
		{"Pinned", true, false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			st := newTestState(t)
			synctest.Test(t, func(t *testing.T) {
				a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: fullscreen, ItemText: item, AdvancedText: item})
				_, _, err := a.handleItemText(item, tc.pinned)
				require.NoError(t, err)
				assert.Equal(t, tc.expected, d.isFullscreen(&d.overlay))
			})
		})
	}
}

// Wayland-native, where the game window's position is unknown, the panel covers the whole
// output: unpinned with the dimmed backdrop, taking the keyboard on demand and all input (a
// backdrop click closes it); pinned clear, without the keyboard and with input only on the card.
func TestWaylandPanelCoversTheOutput(t *testing.T) {
	item := corpusText(t, "gloves/rare-stocky-mitts")
	testCases := []struct {
		name             string
		pinned           bool
		expectedClear    bool
		expectedKeyboard platform.KeyboardMode
		expected         platform.Rect
	}{
		{"Unpinned", false, false, platform.KeyboardOnDemand, platform.Rect{}},
		{"Pinned", true, true, platform.KeyboardNone, platform.Rect{X: 200, Y: 96, Width: 840, Height: 600}},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			st := newTestState(t)
			st.backend = platform.BackendWayland
			settings := st.Settings()
			settings.Overlay.Scale = 2
			st.setSettings(settings)
			synctest.Test(t, func(t *testing.T) {
				a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game(), ItemText: item, AdvancedText: item})
				_, _, err := a.handleItemText(item, tc.pinned)
				require.NoError(t, err)
				assert.True(t, d.coveringOutput(&d.overlay))
				assert.Equal(t, tc.expectedKeyboard, d.keyboardMode())
				l := a.st.layout()
				assert.True(t, l.Cover)
				assert.Equal(t, tc.expectedClear, l.Clear)

				// The web view reports where it drew the card (CSS px; the panel scale is 2).
				a.cardRegion(100, 48, 420, 300)
				assert.Equal(t, tc.expected, d.inputRegion())
			})
		})
	}
}

// Wayland-native, the game window's output stands in for the window: the ready notice shows
// centred on it at two thirds of its height, the panel and settings open on it, and the game
// closing hides an open panel.
func TestWaylandGameOutputPlacesTheNoticeAndPanels(t *testing.T) {
	item := corpusText(t, "gloves/rare-stocky-mitts")
	output := platform.Rect{X: 1000, Y: 0, Width: 2000, Height: 1200}
	st := newTestState(t)
	st.backend = platform.BackendWayland
	synctest.Test(t, func(t *testing.T) {
		a, d, h := newTestAppOn(t, st, platformtest.Options{Window: platformtest.GameWindow(output), ItemText: item, AdvancedText: item})
		a.RunGameFollower(t.Context())
		require.True(t, h.WindowTracker.Emit(platform.WindowEvent{Type: platform.WindowFound, Info: platformtest.GameWindow(output)}))
		synctest.Wait()
		assert.True(t, d.notice.IsVisible())
		at, ok := d.movedToOutput(&d.notice)
		require.True(t, ok)
		assert.Equal(t, [2]int32{2000, 600}, at)
		assert.Equal(t, [3]int32{768, 850, 1}, d.lastAnchor(), "top 1200*2/3-32, side (2000-300)/2, right edge")

		_, _, err := a.handleItemText(item, true)
		require.NoError(t, err)
		at, ok = d.movedToOutput(&d.overlay)
		require.True(t, ok)
		assert.Equal(t, [2]int32{2000, 600}, at)
		a.ShowSettings("settings")
		at, ok = d.movedToOutput(&d.settings)
		require.True(t, ok)
		assert.Equal(t, [2]int32{2000, 600}, at)
		d.settings.Hide()

		require.True(t, h.WindowTracker.Emit(platform.WindowEvent{Type: platform.WindowLost}))
		synctest.Wait()
		assert.False(t, d.overlay.IsVisible(), "the game went away")
		assert.False(t, d.notice.IsVisible())
	})
}

// A pinned Wayland-native panel takes the keyboard only while one of its fields is edited, so
// hovering it never takes the game's keys.
func TestWaylandPinnedCardTakesTheKeyboardOnlyToEdit(t *testing.T) {
	item := corpusText(t, "gloves/rare-stocky-mitts")
	st := newTestState(t)
	st.backend = platform.BackendWayland
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game(), ItemText: item, AdvancedText: item})
		_, _, err := a.handleItemText(item, true)
		require.NoError(t, err)
		assert.Equal(t, platform.KeyboardNone, d.keyboardMode())
		a.cardKeyboard(true)
		assert.Equal(t, platform.KeyboardExclusive, d.keyboardMode(), "editing a field")
		a.cardKeyboard(false)
		assert.Equal(t, platform.KeyboardNone, d.keyboardMode(), "the pointer left the card")
	})
}

// Wayland-native the window does not move, so dragging the card moves it inside the window
// from where it was grabbed, and with the last-position setting it reopens there.
func TestWaylandCardDragsInsideTheWindow(t *testing.T) {
	item := corpusText(t, "gloves/rare-stocky-mitts")
	st := newTestState(t)
	st.backend = platform.BackendWayland
	withSettings(st, func(s *config.Settings) { s.Overlay.Side = config.SideLast })
	synctest.Test(t, func(t *testing.T) {
		a, _, _ := newTestAppOn(t, st, platformtest.Options{Window: game(), ItemText: item, AdvancedText: item})
		_, _, err := a.handleItemText(item, true)
		require.NoError(t, err)
		a.cardRegion(1000, 48, 420, 300)
		require.NoError(t, a.dragCard(ipc.DragStart, 1100, 60))
		require.NoError(t, a.dragCard(ipc.DragMove, 900, 80))
		l := a.st.layout()
		assert.InDelta(t, 800, l.X, 1e-9)
		assert.InDelta(t, 68, l.Y, 1e-9)
		require.NoError(t, a.dragCard(ipc.DragEnd, 850, 90))
		_, dragging := a.st.dragStart()
		assert.False(t, dragging)

		a.hideOverlay()
		_, _, err = a.handleItemText(item, false)
		require.NoError(t, err)
		l = a.st.layout()
		assert.InDelta(t, 750, l.X, 1e-9)
		assert.InDelta(t, 78, l.Y, 1e-9)
	})
}

// Wayland-native, the card goes by the side setting, beside the game's pointer when Divvy's
// Vulkan layer reports it; a card dragged while shown stays where it was dropped until it
// closes.
func TestWaylandCardFollowsTheSideSetting(t *testing.T) {
	item := corpusText(t, "gloves/rare-stocky-mitts")
	topRight := [2]float64{math.MaxInt32, waylandCardTop}
	testCases := []struct {
		name     string
		side     config.OverlaySide
		cursor   *[2]float64
		expected [2]float64
	}{
		{"CursorUnknown", config.SideCursor, nil, topRight},
		{"RightCursorUnknown", config.SideRight, nil, topRight},
		{"LeftCursorUnknown", config.SideLeft, nil, [2]float64{0, waylandCardTop}},
		{"BesideTheCursor", config.SideCursor, &[2]float64{400, 500}, [2]float64{424, 220}},
		{"FlippedLeftOfTheCursorNearTheRightEdge", config.SideCursor, &[2]float64{1800, 500}, [2]float64{1356, 220}},
		{"LeftEdge", config.SideLeft, &[2]float64{1800, 500}, [2]float64{8, 220}},
		{"RightEdge", config.SideRight, &[2]float64{400, 500}, [2]float64{1492, 220}},
		{"ClampedToTheBottom", config.SideCursor, &[2]float64{400, 1070}, [2]float64{424, 520}},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			st := newTestState(t)
			st.backend = platform.BackendWayland
			withSettings(st, func(s *config.Settings) { s.Overlay.Side = tc.side })
			synctest.Test(t, func(t *testing.T) {
				a, _, fakes := newTestAppOn(t, st, platformtest.Options{Window: game(), ItemText: item, AdvancedText: item})
				fakes.Hotkeys.SetGameCursor(tc.cursor)
				_, _, err := a.handleItemText(item, true)
				require.NoError(t, err)
				l := a.st.layout()
				assert.InDelta(t, tc.expected[0], l.X, 1e-9)
				assert.InDelta(t, tc.expected[1], l.Y, 1e-9)

				require.NoError(t, a.dragCard(ipc.DragStart, 0, 0))
				require.NoError(t, a.dragCard(ipc.DragEnd, 10, 10))
				spotX, spotY, _ := a.st.cardSpot()
				a.setOverlayPinned(true)
				l = a.st.layout()
				assert.InDelta(t, spotX, l.X, 1e-9, "stays where it was dropped")
				assert.InDelta(t, spotY, l.Y, 1e-9)
			})
		})
	}
}

// Wayland-native, the panel closes when the game takes focus back: always when it covers the
// output, and when pinned only if the user asked for that.
func TestWaylandPanelClosesWhenTheGameTakesFocusBack(t *testing.T) {
	item := corpusText(t, "gloves/rare-stocky-mitts")
	testCases := []struct {
		name         string
		pinned       bool
		closePinned  bool
		expectedOpen bool
	}{
		{"Unpinned", false, false, false},
		{"Pinned", true, false, true},
		{"PinnedClosedOnGameFocus", true, true, false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			st := newTestState(t)
			st.backend = platform.BackendWayland
			settings := st.Settings()
			settings.Overlay.ClosePinnedOnGameFocus = tc.closePinned
			st.setSettings(settings)
			synctest.Test(t, func(t *testing.T) {
				a, d, h := newTestAppOn(t, st, platformtest.Options{Window: game(), ItemText: item, AdvancedText: item})
				a.RunGameFollower(t.Context())
				_, _, err := a.handleItemText(item, tc.pinned)
				require.NoError(t, err)
				require.True(t, d.overlay.IsVisible())

				require.True(t, h.WindowTracker.Emit(platform.WindowEvent{Type: platform.WindowFocusChanged, Focused: true}))
				synctest.Wait()
				assert.Equal(t, tc.expectedOpen, d.overlay.IsVisible())
			})
		})
	}
}

func TestPinnedPanelIsFocusedWhenTheCursorRestsOnIt(t *testing.T) {
	item := corpusText(t, "gloves/rare-stocky-mitts")
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{Window: game(), ItemText: item, AdvancedText: item})
		_, _, err := a.handleItemText(item, true)
		require.NoError(t, err)
		d.overlay.Hide()
		d.overlay.Show() // the game took focus; the panel stays up
		a.st.overlayVisible.Store(true)
		raised := d.raises()
		x, y, _, _ := d.overlay.Bounds()
		d.setCursor(float64(x+10), float64(y+10))
		time.Sleep(hoverPoll + hoverFocusDelay + hoverPoll)
		synctest.Wait()
		assert.Equal(t, raised+1, d.raises(), "focused once")
		assert.True(t, d.overlay.IsFocused())
	})
}

// Wayland-native with the Vulkan layer, the game does not see keys while a Divvy window has the
// keyboard, so the window passes its own hotkey on.
func TestWindowHotkeyClosesItsWindow(t *testing.T) {
	st := newTestState(t)
	synctest.Test(t, func(t *testing.T) {
		a, d, _ := newTestAppOn(t, st, platformtest.Options{})
		s := NewService(a)
		a.ShowSettings("settings")
		require.NoError(t, s.PressWindowHotkey(platform.Action(platform.OpenSettings)))
		assert.False(t, d.settings.IsVisible())
		require.Error(t, s.PressWindowHotkey(platform.ChatAction(0)))
	})
}
