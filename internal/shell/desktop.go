package shell

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/BorrowedMirror/divvy/internal/app"
	"github.com/BorrowedMirror/divvy/internal/platform"
)

// webview is the part of *application.WebviewWindow the shell drives; tests substitute a fake.
type webview interface {
	Show() application.Window
	Hide() application.Window
	Focus()
	IsVisible() bool
	IsFocused() bool
	ExecJS(js string)
	SetZoom(zoom float64) application.Window
	Center()
	SetAlwaysOnTop(on bool) application.Window
	SetFrameless(frameless bool) application.Window
	GetScreen() (*application.Screen, error)
	PhysicalBounds() application.Rect
	SetPhysicalBounds(r application.Rect)
	SetBounds(r application.Rect)
	SetSize(width, height int) application.Window
	NativeWindow() unsafe.Pointer
}

// invokeSync runs f on the UI thread; tests run it inline (there is no running Wails loop).
var invokeSync = application.InvokeSync

// window adapts a Wails window to app.Window. Positions and sizes in app.Window are physical
// pixels unless the method says logical; Wails' SetSize and SetBounds take DIPs (logical px,
// points on macOS).
type window struct {
	w webview
	// resizer, when set, also sizes the window natively (Wayland layer surfaces).
	resizer platform.Resizer
}

func (x window) Show()                { x.w.Show() }
func (x window) Hide()                { x.w.Hide() }
func (x window) Focus()               { x.w.Focus() }
func (x window) IsVisible() bool      { return x.w.IsVisible() }
func (x window) IsFocused() bool      { return x.w.IsFocused() }
func (x window) ExecJS(js string)     { x.w.ExecJS(js) }
func (x window) SetZoom(zoom float64) { x.w.SetZoom(zoom) }
func (x window) Center()              { x.w.Center() }

func (x window) SetAlwaysOnTop(on bool)      { x.w.SetAlwaysOnTop(on) }
func (x window) SetFrameless(frameless bool) { x.w.SetFrameless(frameless) }

// SetSkipTaskbar is a no-op: Wails sets taskbar visibility when a window is created (the
// overlay is created hidden from the taskbar, the settings window is not).
func (x window) SetSkipTaskbar(bool) {}

func (x window) ScaleFactor() float64 {
	s, err := x.w.GetScreen()
	if err != nil || s == nil || s.ScaleFactor <= 0 {
		return 1
	}
	return float64(s.ScaleFactor)
}

func (x window) Bounds() (int32, int32, int32, int32) {
	r := x.w.PhysicalBounds()
	return int32(r.X), int32(r.Y), int32(r.Width), int32(r.Height)
}

func (x window) SetPosition(px, py int32) {
	r := x.w.PhysicalBounds()
	r.X, r.Y = int(px), int(py)
	x.w.SetPhysicalBounds(r)
}

func (x window) SetSize(w, h int32) {
	r := x.w.PhysicalBounds()
	r.Width, r.Height = int(w), int(h)
	x.w.SetPhysicalBounds(r)
}

func (x window) SetLogicalBounds(px, py, w, h float64) {
	x.w.SetBounds(application.Rect{X: int(px), Y: int(py), Width: int(w + 0.5), Height: int(h + 0.5)})
}

func (x window) SetLogicalSize(w, h float64) {
	x.w.SetSize(int(w+0.5), int(h+0.5))
	if x.resizer != nil {
		if err := x.resizer.Resize(int32(w+0.5), int32(h+0.5)); err != nil {
			slog.Debug("resize layer surface", "err", err)
		}
	}
}

// Desktop implements app.Desktop over the Wails application, with native window styling from
// the OS backend's Parts.
type Desktop struct {
	shell *Shell
	parts platform.Parts
	// Relabel updates the tray menu's language.
	Relabel func(language string)

	mu      sync.Mutex
	stylers map[webview]platform.OverlayWindow
}

// NewDesktop wires the shell's windows to the backend's styling.
func NewDesktop(s *Shell, parts platform.Parts) *Desktop {
	return &Desktop{shell: s, parts: parts, stylers: map[webview]platform.OverlayWindow{}}
}

var _ app.Desktop = (*Desktop)(nil)

// Overlay is the price panel window.
func (d *Desktop) Overlay() app.Window {
	w := window{w: d.shell.Overlay}
	d.mu.Lock()
	if r, ok := d.stylers[d.shell.Overlay].(platform.Resizer); ok {
		w.resizer = r
	}
	d.mu.Unlock()
	return w
}

// Settings is the settings window.
func (d *Desktop) Settings() app.Window { return window{w: d.shell.Settings} }

// Notice is the ready notice window.
func (d *Desktop) Notice() app.Window { return window{w: d.shell.Notice} }

// PrepareNotice styles the ready notice once: no taskbar entry, always on top, clicks pass
// through to the game, and it never takes keyboard focus (Wayland-native: a layer surface).
// Without window tracking there is no notice to style.
func (d *Desktop) PrepareNotice() error {
	if !d.parts.Capabilities.WindowTracking && d.parts.Kind != platform.BackendWayland {
		return nil
	}
	s, err := d.Styler(d.shell.Notice)
	if err != nil {
		return err
	}
	err = errors.Join(s.Prepare(), s.SetClickThrough(true))
	if r, ok := s.(platform.FocusRefuser); ok {
		var refuseErr error
		invokeSync(func() { refuseErr = r.RefuseFocus() })
		err = errors.Join(err, refuseErr)
	}
	return err
}

// Styler is the backend's native styling for w, created on first use.
func (d *Desktop) Styler(w *application.WebviewWindow) (platform.OverlayWindow, error) {
	return d.stylerOf(w)
}

func (d *Desktop) stylerOf(w webview) (platform.OverlayWindow, error) {
	d.mu.Lock()
	cached, ok := d.stylers[w]
	d.mu.Unlock()
	if ok {
		return cached, nil
	}
	if d.parts.Overlay == nil {
		return nil, platform.Unsupported("overlay styling")
	}
	native, err := nativeWindow(w)
	if err != nil {
		return nil, err
	}
	// Linux backends read the GtkWindow, which GTK only allows on its main thread. The lock is
	// not held across the hop: the main thread may be asking for a styler too.
	var s platform.OverlayWindow
	invokeSync(func() {
		if s, err = d.parts.Overlay(native); err != nil {
			return
		}
		// A frameless helper window gets its title and stays out of taskbars and window
		// lists (otherwise it shows there unnamed whenever it is visible).
		if title, ok := d.shell.toolTitles[w]; ok {
			if t, ok := s.(platform.ToolWindow); ok {
				if err := t.MarkToolWindow(title); err != nil {
					slog.Debug("tool window", "title", title, "err", err)
				}
			}
		}
	})
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if prev, ok := d.stylers[w]; ok {
		return prev, nil // created concurrently; keep the first
	}
	d.stylers[w] = s
	return s, nil
}

// nativePoll is how often nativeWindow looks for the native window, 100 times.
var nativePoll = 20 * time.Millisecond

func nativeWindow(w webview) (unsafe.Pointer, error) {
	// Wails creates the native window from a goroutine after Run starts. No event marks its
	// creation (WindowRuntimeReady is the web view's runtime, later, and may already have
	// fired), so poll for up to 2 s. Wails sets the window on the GTK thread without a lock, so
	// each read hops there; the wait between reads does not, to keep the UI thread free.
	for range 100 {
		var native unsafe.Pointer
		invokeSync(func() { native = w.NativeWindow() })
		if native != nil {
			return native, nil
		}
		time.Sleep(nativePoll)
	}
	return nil, platform.Backend("native window not created after 2s")
}

func (d *Desktop) styler(w app.Window) (platform.OverlayWindow, error) {
	x, ok := w.(window)
	if !ok {
		return nil, fmt.Errorf("not a Wails window: %T", w)
	}
	return d.stylerOf(x.w)
}

// CursorPosition comes from the OS backend: Wails has no global cursor query.
func (d *Desktop) CursorPosition() (float64, float64, bool) {
	if d.parts.Cursor == nil {
		return 0, 0, false
	}
	return d.parts.Cursor()
}

// MonitorAt is the monitor nearest a physical point, as a physical rectangle.
func (d *Desktop) MonitorAt(x, y float64) (app.Area, bool) {
	s := d.shell.App.Screen.ScreenNearestPhysicalPoint(application.Point{X: int(x), Y: int(y)})
	if s == nil {
		s = d.shell.App.Screen.GetPrimary()
	}
	if s == nil {
		return app.Area{}, false
	}
	r := s.PhysicalBounds
	return app.Area{X: int32(r.X), Y: int32(r.Y), Width: int32(r.Width), Height: int32(r.Height)}, true
}

// Emit sends an event to both web views. Payloads are internal/ipc types, which write the
// wire format (see internal/ipc/wire.go).
func (d *Desktop) Emit(event string, payload any) { d.shell.App.Event.Emit(event, payload) }

// OpenURL opens url in the default browser.
func (d *Desktop) OpenURL(url string) error {
	appDir := os.Getenv("APPDIR")
	if runtime.GOOS != "linux" || appDir == "" {
		return d.shell.App.Browser.OpenURL(url)
	}
	// Wails would pass on the AppImage's environment, whose LD_LIBRARY_PATH makes the system
	// programs xdg-open runs load the bundled libraries and crash.
	cmd := exec.CommandContext(context.Background(), "xdg-open", url) //nolint:gosec // url is a trade or lookup page internal/app has checked or built
	cmd.Env = withoutAppDir(os.Environ(), appDir)
	// A file, not a pipe: the browser inherits it and can outlive Divvy, and writing to a closed
	// pipe would kill it.
	stderr, tmpErr := os.CreateTemp("", "divvy-xdg-open-*")
	if tmpErr == nil {
		_ = os.Remove(stderr.Name())
		cmd.Stderr = stderr
	}
	if err := cmd.Start(); err != nil {
		_ = stderr.Close()
		return err
	}
	go func() {
		defer stderr.Close()
		if err := cmd.Wait(); err != nil {
			text, _ := io.ReadAll(io.NewSectionReader(stderr, 0, 4096))
			if msg := strings.TrimSpace(string(text)); msg != "" {
				err = fmt.Errorf("%w: %s", err, msg)
			}
			slog.Warn("open link", "err", err)
		}
	}()
	return nil
}

// withoutAppDir drops the entries inside appDir from env's path lists, and the variables that
// leaves empty.
func withoutAppDir(env []string, appDir string) []string {
	var out []string
	for _, kv := range env {
		name, value, _ := strings.Cut(kv, "=")
		kept := slices.DeleteFunc(strings.Split(value, ":"), func(e string) bool { return strings.HasPrefix(e, appDir+"/") })
		if len(kept) > 0 {
			out = append(out, name+"="+strings.Join(kept, ":"))
		}
	}
	return out
}

// ShowInactive shows w without taking keyboard focus. On Windows Wails' Show activates a hidden
// window even with WS_EX_NOACTIVATE, so the backend's no-activate ShowAt shows it first, at w's
// current bounds; Show then only makes the web view visible, as WebView2 draws nothing in a
// window created hidden until then. Elsewhere Show leaves focus alone (X11 refuses it
// natively, macOS uses a non-activating panel).
func (d *Desktop) ShowInactive(w app.Window) {
	if d.parts.Kind == platform.BackendWindows {
		if s, err := d.styler(w); err == nil {
			x, y, width, height := w.Bounds()
			_ = s.ShowAt(platform.Rect{X: x, Y: y, Width: uint32(width), Height: uint32(height)})
		}
	}
	w.Show()
}

// DetachFromGame drops w's link to the game window where the backend has one (X11). A window
// that was never styled has no link.
func (d *Desktop) DetachFromGame(w app.Window) {
	x, ok := w.(window)
	if !ok {
		return
	}
	d.mu.Lock()
	s, styled := d.stylers[x.w]
	d.mu.Unlock()
	if g, ok := s.(platform.GameDetacher); styled && ok {
		if err := g.DetachFromGame(); err != nil {
			slog.Debug("detach from game", "err", err)
		}
	}
}

// BringToFront stacks w above the game and, with focus, gives it keyboard focus.
func (d *Desktop) BringToFront(w app.Window, gameID *uint64, focus bool) error {
	s, err := d.styler(w)
	if err != nil {
		if focus {
			w.Focus()
		}
		if errors.Is(err, platform.ErrUnsupported) {
			return nil
		}
		return err
	}
	var owner uint64
	if gameID != nil {
		owner = *gameID
	}
	if err := s.RaiseAbove(owner); err != nil {
		return err
	}
	if !focus {
		return nil
	}
	w.Focus()
	return s.Activate()
}

// RefocusGame hands keyboard focus back to the game.
func (d *Desktop) RefocusGame(gameID *uint64) {
	if gameID == nil || d.parts.ActivateWindow == nil {
		return
	}
	if err := d.parts.ActivateWindow(*gameID); err != nil {
		slog.Debug("refocus game", "err", err)
	}
}

// RoundWindow rounds w's corners where the backend can.
func (d *Desktop) RoundWindow(w app.Window, width, height, radius int32) {
	s, err := d.styler(w)
	if err != nil {
		return
	}
	if r, ok := s.(platform.Rounder); ok {
		if err := r.SetRoundedShape(width, height, radius); err != nil {
			slog.Debug("round window", "err", err)
		}
	}
}

// CoverOutput stretches w over its whole output, or puts it back against its edge, where the
// backend can (Wayland-native layer surfaces); it reports whether w now covers its output.
func (d *Desktop) CoverOutput(w app.Window, on bool, keyboard platform.KeyboardMode) bool {
	s, err := d.styler(w)
	if err != nil {
		return false
	}
	c, ok := s.(platform.OutputCoverer)
	if !ok {
		return false
	}
	if err := c.CoverOutput(on, keyboard); err != nil {
		slog.Debug("cover output", "err", err)
		return false
	}
	return on
}

// SetInputRegion limits w's pointer input to rect (logical px), or gives it the whole window
// (a zero rect), where the backend can (Wayland-native layer surfaces).
func (d *Desktop) SetInputRegion(w app.Window, rect platform.Rect) {
	s, err := d.styler(w)
	if err != nil {
		return
	}
	if c, ok := s.(platform.OutputCoverer); ok {
		if err := c.SetInputRegion(rect); err != nil {
			slog.Debug("input region", "err", err)
		}
	}
}

// MoveToOutput puts w on the output at (x, y) (logical px), where the backend can
// (Wayland-native layer surfaces).
func (d *Desktop) MoveToOutput(w app.Window, x, y int32) {
	s, err := d.styler(w)
	if err != nil {
		return
	}
	if c, ok := s.(platform.OutputCoverer); ok {
		if err := c.MoveToOutput(x, y); err != nil {
			slog.Debug("move to output", "err", err)
		}
	}
}

// SetUtility makes w a utility window, or a normal one, where the backend can (X11).
func (d *Desktop) SetUtility(w app.Window, on bool) {
	s, err := d.styler(w)
	if err != nil {
		return
	}
	if u, ok := s.(platform.UtilityWindow); ok {
		var err error
		invokeSync(func() { err = u.SetUtility(on) })
		if err != nil {
			slog.Debug("utility window", "err", err)
		}
	}
}

// SetFullscreen puts w into the window manager's fullscreen state, or takes it out, where the
// backend can.
func (d *Desktop) SetFullscreen(w app.Window, on bool) {
	s, err := d.styler(w)
	if err != nil {
		return
	}
	if f, ok := s.(platform.Fullscreener); ok {
		if err := f.SetFullscreen(on); err != nil {
			slog.Debug("fullscreen window", "err", err)
		}
	}
}

// MoveDirect moves w through the window system where the backend can, else normally.
func (d *Desktop) MoveDirect(w app.Window, x, y int32) error {
	if s, err := d.styler(w); err == nil {
		if m, ok := s.(platform.DirectMover); ok {
			return m.MoveDirect(x, y)
		}
	}
	w.SetPosition(x, y)
	return nil
}

// AnchorLayer anchors a layer-shell window (Wayland-native). Layer-shell calls GTK, which
// must happen on the UI thread.
func (d *Desktop) AnchorLayer(w app.Window, right bool, top, side int32) error {
	s, err := d.styler(w)
	if err != nil {
		return err
	}
	a, ok := s.(platform.LayerAnchorer)
	if !ok {
		return nil
	}
	var anchorErr error
	invokeSync(func() { anchorErr = a.AnchorLayer(right, top, side) })
	return anchorErr
}

// RelabelTray updates the tray menu's language.
func (d *Desktop) RelabelTray(language string) {
	if d.Relabel != nil {
		d.Relabel(language)
	}
}
