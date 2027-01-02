package shell

import (
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/BorrowedMirror/divvy/internal/app"
	"github.com/BorrowedMirror/divvy/internal/platform"
)

// fakeWebview records what the shell asks of a Wails window. Its native window appears after
// nativeAfter polls, or never when nativeAfter is negative; onRead, when set, runs at each poll.
type fakeWebview struct {
	calls       []string
	visible     bool
	focused     bool
	screen      *application.Screen
	screenErr   error
	bounds      application.Rect
	logical     application.Rect
	size        [2]int
	nativeAfter int
	native      int
	polls       int
	onRead      func()
}

func (f *fakeWebview) record(format string, args ...any) {
	f.calls = append(f.calls, fmt.Sprintf(format, args...))
}

func (f *fakeWebview) Show() application.Window { f.record("show"); return nil }
func (f *fakeWebview) Hide() application.Window { f.record("hide"); return nil }
func (f *fakeWebview) Focus()                   { f.record("focus") }
func (f *fakeWebview) IsVisible() bool          { return f.visible }
func (f *fakeWebview) IsFocused() bool          { return f.focused }
func (f *fakeWebview) ExecJS(js string)         { f.record("js %s", js) }
func (f *fakeWebview) Center()                  { f.record("center") }

func (f *fakeWebview) SetZoom(zoom float64) application.Window {
	f.record("zoom %v", zoom)
	return nil
}

func (f *fakeWebview) SetAlwaysOnTop(on bool) application.Window {
	f.record("on top %v", on)
	return nil
}

func (f *fakeWebview) SetFrameless(on bool) application.Window {
	f.record("frameless %v", on)
	return nil
}

func (f *fakeWebview) GetScreen() (*application.Screen, error) { return f.screen, f.screenErr }
func (f *fakeWebview) PhysicalBounds() application.Rect        { return f.bounds }
func (f *fakeWebview) SetPhysicalBounds(r application.Rect)    { f.bounds = r }
func (f *fakeWebview) SetBounds(r application.Rect)            { f.logical = r }

func (f *fakeWebview) SetSize(w, h int) application.Window {
	f.size = [2]int{w, h}
	return nil
}

func (f *fakeWebview) NativeWindow() unsafe.Pointer {
	if f.onRead != nil {
		f.onRead()
	}
	f.polls++
	if f.nativeAfter < 0 || f.polls <= f.nativeAfter {
		return nil
	}
	return unsafe.Pointer(&f.native)
}

// recorder collects calls; err fails every call.
type recorder struct {
	mu    sync.Mutex
	calls []string
	err   error
}

func (r *recorder) record(format string, args ...any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, fmt.Sprintf(format, args...))
	return r.err
}

func (r *recorder) recorded() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

// bareStyler implements only platform.OverlayWindow.
type bareStyler struct{ recorder }

func (s *bareStyler) Prepare() error { return s.record("prepare") }
func (s *bareStyler) ShowAt(r platform.Rect) error {
	return s.record("show at %d,%d %dx%d", r.X, r.Y, r.Width, r.Height)
}
func (s *bareStyler) Hide() error                   { return s.record("hide") }
func (s *bareStyler) SetClickThrough(on bool) error { return s.record("click through %v", on) }
func (s *bareStyler) RaiseAbove(owner uint64) error { return s.record("raise above %d", owner) }
func (s *bareStyler) Activate() error               { return s.record("activate") }

// fullStyler adds every optional extra a backend may offer.
type fullStyler struct{ bareStyler }

func (s *fullStyler) RefuseFocus() error                { return s.record("refuse focus") }
func (s *fullStyler) DetachFromGame() error             { return s.record("detach") }
func (s *fullStyler) MarkToolWindow(title string) error { return s.record("tool window %q", title) }
func (s *fullStyler) SetUtility(on bool) error          { return s.record("utility %v", on) }
func (s *fullStyler) SetFullscreen(on bool) error       { return s.record("fullscreen %v", on) }
func (s *fullStyler) MoveDirect(x, y int32) error       { return s.record("move direct %d,%d", x, y) }
func (s *fullStyler) Resize(w, h int32) error           { return s.record("resize %dx%d", w, h) }
func (s *fullStyler) CanCoverOutput() bool              { return true }
func (s *fullStyler) MoveToOutput(x, y int32) error     { return s.record("move to output %d,%d", x, y) }

func (s *fullStyler) SetRoundedShape(w, h, r int32) error {
	return s.record("round %dx%d r%d", w, h, r)
}

func (s *fullStyler) CoverOutput(on bool, keyboard platform.KeyboardMode) error {
	return s.record("cover %v keyboard %d", on, keyboard)
}

func (s *fullStyler) SetInputRegion(r platform.Rect) error {
	return s.record("input region %d,%d %dx%d", r.X, r.Y, r.Width, r.Height)
}

func (s *fullStyler) AnchorLayer(right bool, top, side int32) error {
	return s.record("anchor right=%v %d %d", right, top, side)
}

var (
	_ platform.Rounder       = (*fullStyler)(nil)
	_ platform.Fullscreener  = (*fullStyler)(nil)
	_ platform.DirectMover   = (*fullStyler)(nil)
	_ platform.Resizer       = (*fullStyler)(nil)
	_ platform.FocusRefuser  = (*fullStyler)(nil)
	_ platform.GameDetacher  = (*fullStyler)(nil)
	_ platform.ToolWindow    = (*fullStyler)(nil)
	_ platform.UtilityWindow = (*fullStyler)(nil)
	_ platform.OutputCoverer = (*fullStyler)(nil)
	_ platform.LayerAnchorer = (*fullStyler)(nil)
)

// otherWindow is an app.Window that is not a Wails window.
type otherWindow struct {
	app.Window
	*recorder
}

func (o otherWindow) Show()                  { _ = o.record("show") }
func (o otherWindow) Focus()                 { _ = o.record("focus") }
func (o otherWindow) SetPosition(x, y int32) { _ = o.record("position %d,%d", x, y) }

func newTestDesktop(t *testing.T, parts platform.Parts) *Desktop {
	t.Helper()
	return NewDesktop(newTestShell(t), parts)
}

// styled is a fake Wails window whose native styling s has already been created.
func styled(d *Desktop, s platform.OverlayWindow) (window, *fakeWebview) {
	fw := &fakeWebview{}
	d.stylers[fw] = s
	return window{w: fw}, fw
}

func TestWindowDelegatesToWails(t *testing.T) {
	fw := &fakeWebview{visible: true}
	w := window{w: fw}

	w.Show()
	w.Hide()
	w.Focus()
	w.ExecJS("x()")
	w.SetZoom(1.25)
	w.Center()
	w.SetAlwaysOnTop(true)
	w.SetFrameless(false)
	w.SetSkipTaskbar(true)

	assert.Equal(t, []string{"show", "hide", "focus", "js x()", "zoom 1.25", "center", "on top true", "frameless false"}, fw.calls)
	assert.True(t, w.IsVisible())
	assert.False(t, w.IsFocused())
}

func TestWindowScaleFactor(t *testing.T) {
	for _, tc := range []struct {
		name string
		fw   fakeWebview
		want float64
	}{
		{name: "no screen", want: 1},
		{name: "screen error", fw: fakeWebview{screenErr: errors.New("gone"), screen: &application.Screen{ScaleFactor: 2}}, want: 1},
		{name: "unset scale", fw: fakeWebview{screen: &application.Screen{}}, want: 1},
		{name: "scaled", fw: fakeWebview{screen: &application.Screen{ScaleFactor: 1.5}}, want: 1.5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.InDelta(t, tc.want, window{w: &tc.fw}.ScaleFactor(), 1e-9)
		})
	}
}

func TestWindowPhysicalGeometry(t *testing.T) {
	fw := &fakeWebview{bounds: application.Rect{X: 10, Y: 20, Width: 300, Height: 400}}
	w := window{w: fw}

	x, y, width, height := w.Bounds()
	assert.Equal(t, [4]int32{10, 20, 300, 400}, [4]int32{x, y, width, height})

	w.SetPosition(-5, 7)
	assert.Equal(t, application.Rect{X: -5, Y: 7, Width: 300, Height: 400}, fw.bounds, "moving keeps the size")

	w.SetSize(500, 600)
	assert.Equal(t, application.Rect{X: -5, Y: 7, Width: 500, Height: 600}, fw.bounds, "resizing keeps the position")
}

func TestWindowLogicalGeometryRoundsSizes(t *testing.T) {
	fw := &fakeWebview{}
	w := window{w: fw}

	w.SetLogicalBounds(10.7, 20.2, 299.5, 400.4)
	assert.Equal(t, application.Rect{X: 10, Y: 20, Width: 300, Height: 400}, fw.logical)

	w.SetLogicalSize(419.6, 560.4)
	assert.Equal(t, [2]int{420, 560}, fw.size)
}

func TestWindowLogicalSizeAlsoResizesNatively(t *testing.T) {
	r := &fullStyler{}
	fw := &fakeWebview{}
	w := window{w: fw, resizer: r}

	w.SetLogicalSize(419.6, 560.4)
	assert.Equal(t, [2]int{420, 560}, fw.size)
	assert.Equal(t, []string{"resize 420x560"}, r.recorded())

	r.err = errors.New("no layer surface")
	w.SetLogicalSize(100, 50)
	assert.Equal(t, [2]int{100, 50}, fw.size, "a native resize failure does not undo the toolkit resize")
}

func TestDesktopWindows(t *testing.T) {
	d := newTestDesktop(t, platform.Parts{})
	s := d.shell

	assert.Equal(t, window{w: s.Overlay}, d.Overlay(), "no resizer before the overlay is styled")
	assert.Equal(t, window{w: s.Settings}, d.Settings())
	assert.Equal(t, window{w: s.Notice}, d.Notice())

	d.stylers[s.Overlay] = &bareStyler{}
	assert.Equal(t, window{w: s.Overlay}, d.Overlay(), "a backend without a resizer")

	r := &fullStyler{}
	d.stylers[s.Overlay] = r
	assert.Equal(t, window{w: s.Overlay, resizer: r}, d.Overlay())
}

func TestPrepareNotice(t *testing.T) {
	for _, tc := range []struct {
		name    string
		parts   platform.Parts
		styler  func() (platform.OverlayWindow, *recorder)
		want    []string
		wantErr string
	}{
		{
			name: "no window tracking",
			styler: func() (platform.OverlayWindow, *recorder) {
				s := &fullStyler{}
				return s, &s.recorder
			},
		},
		{
			name:  "window tracking",
			parts: platform.Parts{Capabilities: platform.Capabilities{WindowTracking: true}},
			styler: func() (platform.OverlayWindow, *recorder) {
				s := &bareStyler{}
				return s, &s.recorder
			},
			want: []string{"prepare", "click through true"},
		},
		{
			name:  "wayland refuses focus",
			parts: platform.Parts{Kind: platform.BackendWayland},
			styler: func() (platform.OverlayWindow, *recorder) {
				s := &fullStyler{}
				return s, &s.recorder
			},
			want: []string{"prepare", "click through true", "refuse focus"},
		},
		{
			name:  "errors are joined",
			parts: platform.Parts{Kind: platform.BackendWayland},
			styler: func() (platform.OverlayWindow, *recorder) {
				s := &fullStyler{}
				s.err = errors.New("nope")
				return s, &s.recorder
			},
			want:    []string{"prepare", "click through true", "refuse focus"},
			wantErr: "nope\nnope\nnope",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newTestDesktop(t, tc.parts)
			s, rec := tc.styler()
			d.stylers[d.shell.Notice] = s

			err := d.PrepareNotice()
			if tc.wantErr != "" {
				require.EqualError(t, err, tc.wantErr)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.want, rec.recorded())
		})
	}
}

func TestPrepareNoticeWithoutStyling(t *testing.T) {
	d := newTestDesktop(t, platform.Parts{Capabilities: platform.Capabilities{WindowTracking: true}})
	require.ErrorIs(t, d.PrepareNotice(), platform.ErrUnsupported)
}

func TestStylerCreatesStylingOnce(t *testing.T) {
	var natives []unsafe.Pointer
	s := &fullStyler{}
	d := newTestDesktop(t, platform.Parts{Overlay: func(native unsafe.Pointer) (platform.OverlayWindow, error) {
		natives = append(natives, native)
		return s, nil
	}})
	fw := &fakeWebview{nativeAfter: 3}

	got, err := d.stylerOf(fw)
	require.NoError(t, err)
	assert.Same(t, s, got)
	assert.Equal(t, []unsafe.Pointer{unsafe.Pointer(&fw.native)}, natives)
	assert.Equal(t, 4, fw.polls, "waits for Wails to create the native window")
	assert.Empty(t, s.recorded(), "an ordinary window is not marked as a tool window")

	got, err = d.stylerOf(fw)
	require.NoError(t, err)
	assert.Same(t, s, got)
	assert.Len(t, natives, 1, "cached")
}

func TestStylerMarksToolWindows(t *testing.T) {
	s := &fullStyler{}
	d := newTestDesktop(t, platform.Parts{Overlay: func(unsafe.Pointer) (platform.OverlayWindow, error) { return s, nil }})
	fw := &fakeWebview{}
	d.shell.toolTitles[fw] = "Divvy tool"

	_, err := d.stylerOf(fw)
	require.NoError(t, err)
	assert.Equal(t, []string{`tool window "Divvy tool"`}, s.recorded())

	s.err = errors.New("no GTK window")
	other := &fakeWebview{}
	d.shell.toolTitles[other] = "Other"
	got, err := d.stylerOf(other)
	require.NoError(t, err, "a tool-window failure is only logged")
	assert.Same(t, s, got)

	bare := &bareStyler{}
	d.parts.Overlay = func(unsafe.Pointer) (platform.OverlayWindow, error) { return bare, nil }
	third := &fakeWebview{}
	d.shell.toolTitles[third] = "Third"
	got, err = d.stylerOf(third)
	require.NoError(t, err, "a backend that cannot mark tool windows")
	assert.Same(t, bare, got)
}

func TestStylerErrors(t *testing.T) {
	t.Run("no styling backend", func(t *testing.T) {
		d := newTestDesktop(t, platform.Parts{})
		_, err := d.stylerOf(&fakeWebview{})
		require.ErrorIs(t, err, platform.ErrUnsupported)
	})
	t.Run("no native window", func(t *testing.T) {
		called := false
		d := newTestDesktop(t, platform.Parts{Overlay: func(unsafe.Pointer) (platform.OverlayWindow, error) {
			called = true
			return &bareStyler{}, nil
		}})
		fw := &fakeWebview{nativeAfter: -1}
		_, err := d.stylerOf(fw)
		require.ErrorIs(t, err, platform.ErrBackend)
		require.ErrorContains(t, err, "native window not created")
		assert.Equal(t, 100, fw.polls)
		assert.False(t, called)
	})
	t.Run("backend fails", func(t *testing.T) {
		calls := 0
		d := newTestDesktop(t, platform.Parts{Overlay: func(unsafe.Pointer) (platform.OverlayWindow, error) {
			calls++
			return nil, errors.New("not a GtkWindow")
		}})
		fw := &fakeWebview{}
		_, err := d.stylerOf(fw)
		require.EqualError(t, err, "not a GtkWindow")
		_, err = d.stylerOf(fw)
		require.Error(t, err)
		assert.Equal(t, 2, calls, "a failure is not cached")
	})
}

func TestStylerKeepsTheFirstOfConcurrentCreations(t *testing.T) {
	first := &bareStyler{}
	var d *Desktop
	fw := &fakeWebview{}
	d = newTestDesktop(t, platform.Parts{Overlay: func(unsafe.Pointer) (platform.OverlayWindow, error) {
		// Another caller finishes while this one is on the UI thread.
		d.mu.Lock()
		d.stylers[fw] = first
		d.mu.Unlock()
		return &bareStyler{}, nil
	}})

	got, err := d.stylerOf(fw)
	require.NoError(t, err)
	assert.Same(t, first, got)
	assert.Same(t, first, d.stylers[fw])
}

func TestStylerForAWailsWindow(t *testing.T) {
	d := newTestDesktop(t, platform.Parts{})
	s := &bareStyler{}
	d.stylers[d.shell.Settings] = s

	got, err := d.Styler(d.shell.Settings)
	require.NoError(t, err)
	assert.Same(t, s, got)
}

func TestCursorPosition(t *testing.T) {
	d := newTestDesktop(t, platform.Parts{})
	_, _, ok := d.CursorPosition()
	assert.False(t, ok)

	d.parts.Cursor = func() (float64, float64, bool) { return 12.5, 30, true }
	x, y, ok := d.CursorPosition()
	assert.True(t, ok)
	assert.InDelta(t, 12.5, x, 1e-9)
	assert.InDelta(t, 30, y, 1e-9)
}

func TestMonitorAt(t *testing.T) {
	d := newTestDesktop(t, platform.Parts{})
	primary := application.Rect{Width: 1920, Height: 1080}
	second := application.Rect{X: 1920, Width: 2560, Height: 1440}
	require.NoError(t, d.shell.App.Screen.LayoutScreens([]*application.Screen{
		{ID: "1", IsPrimary: true, ScaleFactor: 1, Bounds: primary, PhysicalBounds: primary, WorkArea: primary, PhysicalWorkArea: primary, Size: application.Size{Width: 1920, Height: 1080}},
		{ID: "2", ScaleFactor: 1, Bounds: second, PhysicalBounds: second, WorkArea: second, PhysicalWorkArea: second, Size: application.Size{Width: 2560, Height: 1440}},
	}))

	area, ok := d.MonitorAt(2000, 700)
	require.True(t, ok)
	assert.Equal(t, app.Area{X: 1920, Y: 0, Width: 2560, Height: 1440}, area)

	area, ok = d.MonitorAt(-400, 10)
	require.True(t, ok, "a point off every monitor takes the nearest")
	assert.Equal(t, app.Area{Width: 1920, Height: 1080}, area)
}

func TestEmitReachesListeners(t *testing.T) {
	d := newTestDesktop(t, platform.Parts{})
	got := make(chan any, 1)
	off := d.shell.App.Event.On("divvy:test", func(e *application.CustomEvent) { got <- e.Data })
	t.Cleanup(off)

	d.Emit("divvy:test", 42)
	select {
	case v := <-got:
		assert.Equal(t, 42, v)
	case <-time.After(5 * time.Second):
		t.Fatal("event not delivered")
	}
}

func TestOpenURLReportsALauncherFailure(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	d := newTestDesktop(t, platform.Parts{})
	require.ErrorIs(t, d.OpenURL("https://example.com"), exec.ErrNotFound)
}

func TestShowInactive(t *testing.T) {
	t.Run("windows shows without activating, then shows the web view", func(t *testing.T) {
		d := newTestDesktop(t, platform.Parts{Kind: platform.BackendWindows})
		s := &bareStyler{}
		w, fw := styled(d, s)
		fw.bounds = application.Rect{X: 5, Y: 6, Width: 70, Height: 80}

		d.ShowInactive(w)
		assert.Equal(t, []string{"show at 5,6 70x80"}, s.recorded())
		assert.Equal(t, []string{"show"}, fw.calls)
	})
	t.Run("windows falls back when ShowAt fails", func(t *testing.T) {
		d := newTestDesktop(t, platform.Parts{Kind: platform.BackendWindows})
		s := &bareStyler{}
		s.err = errors.New("no hwnd")
		w, fw := styled(d, s)

		d.ShowInactive(w)
		assert.Equal(t, []string{"show"}, fw.calls)
	})
	t.Run("windows falls back without styling", func(t *testing.T) {
		d := newTestDesktop(t, platform.Parts{Kind: platform.BackendWindows})
		fw := &fakeWebview{}

		d.ShowInactive(window{w: fw})
		assert.Equal(t, []string{"show"}, fw.calls)
	})
	t.Run("elsewhere a plain show", func(t *testing.T) {
		d := newTestDesktop(t, platform.Parts{Kind: platform.BackendX11})
		s := &bareStyler{}
		w, fw := styled(d, s)

		d.ShowInactive(w)
		assert.Equal(t, []string{"show"}, fw.calls)
		assert.Empty(t, s.recorded())
	})
}

func TestDetachFromGame(t *testing.T) {
	d := newTestDesktop(t, platform.Parts{})
	assert.NotPanics(t, func() { d.DetachFromGame(otherWindow{recorder: &recorder{}}) })
	assert.NotPanics(t, func() { d.DetachFromGame(window{w: &fakeWebview{}}) }, "never styled")

	s := &fullStyler{}
	w, _ := styled(d, s)
	d.DetachFromGame(w)
	assert.Equal(t, []string{"detach"}, s.recorded())

	s.err = errors.New("gone")
	d.DetachFromGame(w)
	assert.Len(t, s.recorded(), 2, "a failure is only logged")

	bare := &bareStyler{}
	w, _ = styled(d, bare)
	d.DetachFromGame(w)
	assert.Empty(t, bare.recorded())
}

func TestBringToFront(t *testing.T) {
	game := uint64(0x4200007)
	t.Run("raises above the game and focuses", func(t *testing.T) {
		d := newTestDesktop(t, platform.Parts{})
		s := &bareStyler{}
		w, fw := styled(d, s)

		require.NoError(t, d.BringToFront(w, &game, true))
		assert.Equal(t, []string{fmt.Sprintf("raise above %d", game), "activate"}, s.recorded())
		assert.Equal(t, []string{"focus"}, fw.calls)
	})
	t.Run("without a game or focus", func(t *testing.T) {
		d := newTestDesktop(t, platform.Parts{})
		s := &bareStyler{}
		w, fw := styled(d, s)

		require.NoError(t, d.BringToFront(w, nil, false))
		assert.Equal(t, []string{"raise above 0"}, s.recorded())
		assert.Empty(t, fw.calls)
	})
	t.Run("raise fails", func(t *testing.T) {
		d := newTestDesktop(t, platform.Parts{})
		s := &bareStyler{}
		s.err = errors.New("BadWindow")
		w, fw := styled(d, s)

		require.EqualError(t, d.BringToFront(w, &game, true), "BadWindow")
		assert.Empty(t, fw.calls)
	})
	t.Run("unsupported styling still focuses", func(t *testing.T) {
		d := newTestDesktop(t, platform.Parts{})
		fw := &fakeWebview{}

		require.NoError(t, d.BringToFront(window{w: fw}, &game, true))
		assert.Equal(t, []string{"focus"}, fw.calls)

		fw.calls = nil
		require.NoError(t, d.BringToFront(window{w: fw}, &game, false))
		assert.Empty(t, fw.calls)
	})
	t.Run("not a Wails window", func(t *testing.T) {
		d := newTestDesktop(t, platform.Parts{})
		o := otherWindow{recorder: &recorder{}}

		require.ErrorContains(t, d.BringToFront(o, &game, true), "not a Wails window")
		assert.Equal(t, []string{"focus"}, o.recorded())
	})
}

func TestRefocusGame(t *testing.T) {
	var activated []uint64
	var fail error
	d := newTestDesktop(t, platform.Parts{})
	game := uint64(7)

	assert.NotPanics(t, func() { d.RefocusGame(&game) }, "the backend cannot activate windows")

	d.parts.ActivateWindow = func(id uint64) error {
		activated = append(activated, id)
		return fail
	}
	d.RefocusGame(nil)
	assert.Empty(t, activated)

	d.RefocusGame(&game)
	fail = errors.New("refused")
	d.RefocusGame(&game)
	assert.Equal(t, []uint64{7, 7}, activated)
}

// TestOptionalStyling covers the Desktop methods that only call an optional styling extra.
func TestOptionalStyling(t *testing.T) {
	type op struct {
		name string
		call func(d *Desktop, w app.Window)
		want string
	}
	ops := []op{
		{"round", func(d *Desktop, w app.Window) { d.RoundWindow(w, 420, 560, 12) }, "round 420x560 r12"},
		{"input region", func(d *Desktop, w app.Window) {
			d.SetInputRegion(w, platform.Rect{X: 1, Y: 2, Width: 3, Height: 4})
		}, "input region 1,2 3x4"},
		{"move to output", func(d *Desktop, w app.Window) { d.MoveToOutput(w, -1920, 0) }, "move to output -1920,0"},
		{"utility", func(d *Desktop, w app.Window) { d.SetUtility(w, true) }, "utility true"},
		{"fullscreen", func(d *Desktop, w app.Window) { d.SetFullscreen(w, false) }, "fullscreen false"},
	}
	for _, o := range ops {
		t.Run(o.name, func(t *testing.T) {
			d := newTestDesktop(t, platform.Parts{})

			s := &fullStyler{}
			w, _ := styled(d, s)
			o.call(d, w)
			assert.Equal(t, []string{o.want}, s.recorded())

			s.err = errors.New("failed")
			assert.NotPanics(t, func() { o.call(d, w) }, "a failure is only logged")
			assert.Len(t, s.recorded(), 2)

			bare := &bareStyler{}
			w, _ = styled(d, bare)
			o.call(d, w)
			assert.Empty(t, bare.recorded(), "a backend without the extra")

			assert.NotPanics(t, func() { o.call(d, window{w: &fakeWebview{}}) }, "no styling")
		})
	}
}

func TestCoverOutput(t *testing.T) {
	d := newTestDesktop(t, platform.Parts{})
	s := &fullStyler{}
	w, _ := styled(d, s)

	assert.True(t, d.CoverOutput(w, true, platform.KeyboardExclusive))
	assert.False(t, d.CoverOutput(w, false, platform.KeyboardNone))
	assert.Equal(t, []string{"cover true keyboard 2", "cover false keyboard 0"}, s.recorded())

	s.err = errors.New("no layer shell")
	assert.False(t, d.CoverOutput(w, true, platform.KeyboardNone))

	w, _ = styled(d, &bareStyler{})
	assert.False(t, d.CoverOutput(w, true, platform.KeyboardNone))
	assert.False(t, d.CoverOutput(window{w: &fakeWebview{}}, true, platform.KeyboardNone))
}

func TestMoveDirect(t *testing.T) {
	d := newTestDesktop(t, platform.Parts{})

	s := &fullStyler{}
	w, fw := styled(d, s)
	require.NoError(t, d.MoveDirect(w, 100, -20))
	assert.Equal(t, []string{"move direct 100,-20"}, s.recorded())
	assert.Equal(t, application.Rect{}, fw.bounds)

	s.err = errors.New("BadMatch")
	require.EqualError(t, d.MoveDirect(w, 1, 2), "BadMatch")

	w, fw = styled(d, &bareStyler{})
	fw.bounds = application.Rect{Width: 10, Height: 10}
	require.NoError(t, d.MoveDirect(w, 100, -20))
	assert.Equal(t, application.Rect{X: 100, Y: -20, Width: 10, Height: 10}, fw.bounds)

	o := otherWindow{recorder: &recorder{}}
	require.NoError(t, d.MoveDirect(o, 3, 4))
	assert.Equal(t, []string{"position 3,4"}, o.recorded())
}

func TestAnchorLayer(t *testing.T) {
	d := newTestDesktop(t, platform.Parts{})

	s := &fullStyler{}
	w, _ := styled(d, s)
	require.NoError(t, d.AnchorLayer(w, true, 40, 16))
	assert.Equal(t, []string{"anchor right=true 40 16"}, s.recorded())

	s.err = errors.New("no layer shell")
	require.EqualError(t, d.AnchorLayer(w, false, 0, 0), "no layer shell")

	w, _ = styled(d, &bareStyler{})
	require.NoError(t, d.AnchorLayer(w, true, 1, 1), "not a layer surface")

	require.ErrorIs(t, d.AnchorLayer(window{w: &fakeWebview{}}, true, 1, 1), platform.ErrUnsupported)
}

func TestRelabelTray(t *testing.T) {
	d := newTestDesktop(t, platform.Parts{})
	assert.NotPanics(t, func() { d.RelabelTray("de") })

	var got []string
	d.Relabel = func(language string) { got = append(got, language) }
	d.RelabelTray("fr")
	assert.Equal(t, []string{"fr"}, got)
}

// Wails sets the native window on the GTK thread without a lock, so reading it elsewhere races.
func TestNativeWindowIsReadOnTheUIThread(t *testing.T) {
	onUI := false
	old := invokeSync
	invokeSync = func(f func()) {
		onUI = true
		defer func() { onUI = false }()
		f()
	}
	t.Cleanup(func() { invokeSync = old })
	fw := &fakeWebview{nativeAfter: 2}
	offUI := 0
	fw.onRead = func() {
		if !onUI {
			offUI++
		}
	}

	native, err := nativeWindow(fw)
	require.NoError(t, err)
	assert.Equal(t, unsafe.Pointer(&fw.native), native)
	assert.Equal(t, 3, fw.polls)
	assert.Zero(t, offUI, "reads of the native window off the UI thread")
}
