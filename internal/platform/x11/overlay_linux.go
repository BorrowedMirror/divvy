package x11

// Native overlay styling over an X11 window id: EWMH always-on-top / skip-taskbar / sticky,
// no input focus (WM_HINTS), click-through via an empty XFixes input shape, rounded corners via
// SHAPE, and stacking above the game.

import (
	"errors"
	"log/slog"
	"math"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/jezek/xgb/shape"
	"github.com/jezek/xgb/xfixes"
	"github.com/jezek/xgb/xproto"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

// _NET_WM_STATE_REMOVE and _NET_WM_STATE_ADD from the EWMH spec.
const (
	netWMStateRemove = 0
	netWMStateAdd    = 1
)

// The EWMH source indication for pagers, which WMs obey without applying
// focus-stealing prevention.
const sourcePager = 2

type overlay struct {
	conn   *xConn
	window xproto.Window
	// native is the GtkWindow* the overlay styles, nil when built from a bare window id.
	native unsafe.Pointer

	extOnce sync.Once
	extErr  error

	// wayfire skips WM_TRANSIENT_FOR: Wayfire does not stack a transient above its parent, and
	// ignores a transient's own moves, which keeps a pinned panel from being dragged.
	wayfire bool
	// oneFullscreen: sway and Hyprland allow one fullscreen window per workspace, so a covering
	// window made fullscreen would take it from the game; niri moves a fullscreen window into its
	// scrolling layout as a new column, shifting the other windows.
	oneFullscreen bool

	fullscreenGen atomic.Uint64
}

var (
	_ platform.OverlayWindow = (*overlay)(nil)
	_ platform.Rounder       = (*overlay)(nil)
	_ platform.DirectMover   = (*overlay)(nil)
	_ platform.FocusRefuser  = (*overlay)(nil)
	_ platform.GameDetacher  = (*overlay)(nil)
	_ platform.ToolWindow    = (*overlay)(nil)
)

func newOverlay(display string, xid uint32) (*overlay, error) {
	if xid == 0 {
		return nil, platform.Backend("x11: no window id")
	}
	// A connection of its own works: window ids are server-global.
	conn, err := connect(display, nil)
	if err != nil {
		return nil, err
	}
	probe := platform.EnvProbeFromEnv()
	return &overlay{
		conn: conn, window: xproto.Window(xid),
		wayfire:       probe.HasDesktop("wayfire"),
		oneFullscreen: probe.HasDesktop("sway") || probe.HasDesktop("hyprland") || probe.HasDesktop("niri"),
	}, nil
}

func overlayFromNative(display string, native unsafe.Pointer) (platform.OverlayWindow, error) {
	xid, err := xidFromGtk(native)
	if err != nil {
		return nil, err
	}
	o, err := newOverlay(display, xid)
	if err != nil {
		return nil, err
	}
	o.native = native
	return o, nil
}

// RefuseFocus implements [platform.FocusRefuser]: GTK stops asking for focus on show, and
// the window drops WM_TAKE_FOCUS, which GTK registers on every window. With the input hint off
// and no WM_TAKE_FOCUS the window is in the ICCCM "no input" model, which window managers
// (XWayland's included) never focus; with WM_TAKE_FOCUS they treat it as wanting focus.
func (o *overlay) RefuseFocus() error {
	if o.native == nil {
		return platform.Unsupported("refuse focus: no GTK window")
	}
	gtkRefuseFocus(o.native)
	return errors.Join(o.setInputHint(false), o.dropTakeFocus())
}

// MarkToolWindow implements [platform.ToolWindow] through GTK, which owns the title and the
// taskbar and pager hints.
func (o *overlay) MarkToolWindow(title string) error {
	if o.native == nil {
		return platform.Unsupported("tool window: no GTK window")
	}
	gtkToolWindow(o.native, title)
	return nil
}

// SetUtility implements [platform.UtilityWindow]. GTK main thread only.
func (o *overlay) SetUtility(on bool) error {
	if o.native == nil {
		return platform.Unsupported("utility window: no GTK window")
	}
	gtkSetUtility(o.native, on)
	return nil
}

func (o *overlay) dropTakeFocus() error {
	a := &o.conn.atoms
	protocols := o.conn.property32(o.window, a.wmProtocols, xproto.AtomAtom, 16)
	kept := slices.DeleteFunc(slices.Clone(protocols), func(p uint32) bool { return p == uint32(a.wmTakeFocus) })
	if len(kept) == len(protocols) {
		return nil
	}
	return o.conn.changeProperty32(o.window, a.wmProtocols, xproto.AtomAtom, kept)
}

func (o *overlay) wmStateAtoms() [4]xproto.Atom {
	a := &o.conn.atoms
	return [4]xproto.Atom{a.netWMStateAbove, a.netWMStateSkipTaskbar, a.netWMStateSkipPager, a.netWMStateSticky}
}

func (o *overlay) setInputHint(input bool) error {
	const inputHint = 1
	hints := make([]uint32, 9)
	copy(hints, o.conn.property32(o.window, xproto.AtomWmHints, xproto.AtomWmHints, 9))
	hints[0] |= inputHint
	hints[1] = 0
	if input {
		hints[1] = 1
	}
	return o.conn.changeProperty32(o.window, xproto.AtomWmHints, xproto.AtomWmHints, hints)
}

// Prepare implements [platform.OverlayWindow].
func (o *overlay) Prepare() error {
	states := o.wmStateAtoms()
	vals := []uint32{uint32(states[0]), uint32(states[1]), uint32(states[2]), uint32(states[3])}
	// Before mapping, the WM reads _NET_WM_STATE from the property...
	if err := o.conn.changeProperty32(o.window, o.conn.atoms.netWMState, xproto.AtomAtom, vals); err != nil {
		return err
	}
	// ...after mapping it only honours client messages to the root.
	for i := 0; i+1 < len(vals); i += 2 {
		if err := o.conn.sendRootMessage(o.window, o.conn.atoms.netWMState, [5]uint32{netWMStateAdd, vals[i], vals[i+1], 1, 0}); err != nil {
			return err
		}
	}
	// Never take keyboard focus away from the game.
	return o.setInputHint(false)
}

// mapWait is how long SetFullscreen waits for a window that is being shown to be mapped.
const mapWait, mapPoll = time.Second, 10 * time.Millisecond

// SetFullscreen implements [platform.Fullscreener]. A window manager only honours a state
// message for a mapped window, so for one that is not mapped yet (being shown) the message
// waits until it is; a later call supersedes a waiting one.
func (o *overlay) SetFullscreen(on bool) error {
	if o.oneFullscreen {
		return nil
	}
	a := &o.conn.atoms
	fullscreen := uint32(a.netWMStateFullscreen)
	states := slices.DeleteFunc(o.conn.property32(o.window, a.netWMState, xproto.AtomAtom, 32), func(s uint32) bool { return s == fullscreen })
	action := uint32(netWMStateRemove)
	if on {
		states = append(states, fullscreen)
		action = netWMStateAdd
	}
	if err := o.conn.changeProperty32(o.window, a.netWMState, xproto.AtomAtom, states); err != nil {
		return err
	}
	send := func() error {
		return o.conn.sendRootMessage(o.window, a.netWMState, [5]uint32{action, fullscreen, 0, 1, 0})
	}
	gen := o.fullscreenGen.Add(1)
	if o.mapped() {
		return send()
	}
	go func() {
		for deadline := time.Now().Add(mapWait); time.Now().Before(deadline); time.Sleep(mapPoll) {
			if o.fullscreenGen.Load() != gen {
				return
			}
			if o.mapped() {
				if err := send(); err != nil {
					slog.Debug("fullscreen window", "err", err)
				}
				return
			}
		}
	}()
	return nil
}

func (o *overlay) mapped() bool {
	attrs, err := xproto.GetWindowAttributes(o.conn.c, o.window).Reply()
	return err == nil && attrs != nil && attrs.MapState == xproto.MapStateViewable
}

// ShowAt implements [platform.OverlayWindow].
func (o *overlay) ShowAt(rect platform.Rect) error {
	mask := uint16(xproto.ConfigWindowX | xproto.ConfigWindowY | xproto.ConfigWindowWidth | xproto.ConfigWindowHeight)
	xproto.ConfigureWindow(o.conn.c, o.window, mask, []uint32{uint32(rect.X), uint32(rect.Y), rect.Width, rect.Height})
	if err := xproto.MapWindowChecked(o.conn.c, o.window).Check(); err != nil {
		return xErr(err)
	}
	return nil
}

// Hide implements [platform.OverlayWindow].
func (o *overlay) Hide() error {
	if err := xproto.UnmapWindowChecked(o.conn.c, o.window).Check(); err != nil {
		return xErr(err)
	}
	return nil
}

// RaiseAbove implements [platform.OverlayWindow]: the overlay becomes a transient of owner
// and is restacked above it; with no owner (no game window) the transient link is removed, so
// it never points at a game window that has gone away. It also asks compositors not to shadow the window, on every raise
// since the WM may have reset the property.
func (o *overlay) RaiseAbove(owner uint64) error {
	if err := o.disableCompositorShadow(); err != nil {
		slog.Debug("disable compositor shadow", "error", err)
	}
	var sibling uint32
	if owner != 0 && owner <= math.MaxUint32 && uint32(owner) != uint32(o.window) {
		sibling = uint32(owner)
		// Transients are kept above their parent, including a focused fullscreen parent.
		if !o.wayfire {
			if err := o.conn.changeProperty32(o.window, xproto.AtomWmTransientFor, xproto.AtomWindow, []uint32{sibling}); err != nil {
				return err
			}
		}
	} else if owner == 0 {
		if err := o.DetachFromGame(); err != nil {
			return err
		}
	}
	// EWMH restack request (source 2 = pager, so WMs honour it), sibling = owner, Above.
	if err := o.conn.sendRootMessage(o.window, o.conn.atoms.netRestackWindow, [5]uint32{sourcePager, sibling, xproto.StackModeAbove, 0, 0}); err != nil {
		return err
	}
	// Fallback for WMs without _NET_RESTACK_WINDOW.
	if err := xproto.ConfigureWindowChecked(o.conn.c, o.window, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove}).Check(); err != nil {
		return xErr(err)
	}
	return nil
}

// DetachFromGame implements [platform.GameDetacher]: it removes WM_TRANSIENT_FOR.
func (o *overlay) DetachFromGame() error {
	return o.conn.deleteProperty(o.window, xproto.AtomWmTransientFor)
}

// Activate implements [platform.OverlayWindow].
func (o *overlay) Activate() error {
	if err := o.setInputHint(true); err != nil {
		return err
	}
	// Source 2 (pager) bypasses focus-stealing prevention; timestamp 0 = current time.
	return o.conn.sendRootMessage(o.window, o.conn.atoms.netActiveWindow, [5]uint32{sourcePager, 0, 0, 0, 0})
}

func (o *overlay) initExtensions() error {
	o.extOnce.Do(func() {
		if err := o.conn.useExtension("XFIXES"); err != nil {
			o.extErr = err
			return
		}
		if err := o.conn.useExtension("SHAPE"); err != nil {
			o.extErr = err
			return
		}
		if _, err := xfixes.QueryVersion(o.conn.c, 5, 0).Reply(); err != nil {
			o.extErr = xErr(err)
		}
	})
	return o.extErr
}

// SetClickThrough implements [platform.OverlayWindow]: an empty input shape lets every click
// through; clearing it restores the default (the whole window).
func (o *overlay) SetClickThrough(enabled bool) error {
	if err := o.initExtensions(); err != nil {
		return err
	}
	c := o.conn.c
	if !enabled {
		if err := xfixes.SetWindowShapeRegionChecked(c, o.window, shape.SkInput, 0, 0, 0).Check(); err != nil {
			return xErr(err)
		}
		return nil
	}
	region, err := xfixes.NewRegionId(c)
	if err != nil {
		return xErr(err)
	}
	if err := xfixes.CreateRegionChecked(c, region, nil).Check(); err != nil {
		return xErr(err)
	}
	err = xfixes.SetWindowShapeRegionChecked(c, o.window, shape.SkInput, 0, 0, region).Check()
	err = errors.Join(err, xfixes.DestroyRegionChecked(c, region).Check())
	if err != nil {
		return xErr(err)
	}
	return nil
}

// SetRoundedShape implements [platform.Rounder]: the bounding shape becomes a rounded
// rectangle, so compositors draw their shadow around the rounded card instead of the window's
// square corners. A zero width or radius removes the shape.
func (o *overlay) SetRoundedShape(width, height, radius int32) error {
	if err := o.initExtensions(); err != nil {
		return err
	}
	c := o.conn.c
	if width <= 0 || radius <= 0 {
		if err := shape.MaskChecked(c, shape.SoSet, shape.SkBounding, o.window, 0, 0, 0).Check(); err != nil {
			return xErr(err)
		}
		return nil
	}
	rects := roundedRectSpans(uint32(width), uint32(max(height, 0)), uint32(radius))
	if err := shape.RectanglesChecked(c, shape.SoSet, shape.SkBounding, xproto.ClipOrderingUnsorted, o.window, 0, 0, rects).Check(); err != nil {
		return xErr(err)
	}
	return nil
}

// MoveDirect implements [platform.DirectMover]: a plain configure request, which WMs such as
// openbox honour even over docks' reserved strips (unlike the placement they apply on map).
func (o *overlay) MoveDirect(x, y int32) error {
	if err := xproto.ConfigureWindowChecked(o.conn.c, o.window, xproto.ConfigWindowX|xproto.ConfigWindowY, []uint32{uint32(x), uint32(y)}).Check(); err != nil {
		return xErr(err)
	}
	return nil
}

func (o *overlay) disableCompositorShadow() error {
	// For X11 compositors (picom, compton): the overlay's transparent padding would otherwise
	// show the drop shadow as a grey band around the card. Harmless without a compositor.
	return o.conn.changeProperty32(o.window, o.conn.atoms.comptonShadow, xproto.AtomCardinal, []uint32{0})
}

// shared is a lazily opened connection for the package-level helpers, reopened after a failure.
var shared struct {
	sync.Mutex
	display string
	conn    *xConn
}

func withShared(display string, f func(*xConn) error) error {
	shared.Lock()
	defer shared.Unlock()
	if shared.conn == nil || shared.display != display {
		if shared.conn != nil {
			shared.conn.close()
		}
		conn, err := connect(display, nil)
		if err != nil {
			shared.conn = nil
			return err
		}
		shared.conn, shared.display = conn, display
	}
	err := f(shared.conn)
	if err != nil && !shared.conn.alive() {
		// A broken connection is replaced on the next call.
		shared.conn.close()
		shared.conn = nil
	}
	return err
}

func activateWindow(display string, window uint64) error {
	if window == 0 || window > math.MaxUint32 {
		return platform.Backend("x11 window id out of range")
	}
	// A pager-source _NET_ACTIVE_WINDOW request does not touch the other client's hints.
	return withShared(display, func(x *xConn) error {
		return x.sendRootMessage(xproto.Window(window), x.atoms.netActiveWindow, [5]uint32{sourcePager, 0, 0, 0, 0})
	})
}

func cursor(display string) (x, y float64, ok bool) {
	err := withShared(display, func(c *xConn) error {
		// Root (physical) pixels. QueryPointer is answered even while another client (a Wine
		// game) holds a pointer grab.
		r, err := xproto.QueryPointer(c.c, c.root).Reply()
		if err != nil {
			return xErr(err)
		}
		if r == nil {
			return nil
		}
		x, y, ok = float64(r.RootX), float64(r.RootY), true
		return nil
	})
	return x, y, err == nil && ok
}
