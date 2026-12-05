//go:build linux && x11test && cgo && gtk3

package x11

import (
	"errors"
	"runtime"
	"slices"
	"sync"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/jezek/xgb/xproto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/BorrowedMirror/divvy/internal/platform"
)

// The GTK calls a test needs to make a GtkWindow*, loaded at run time because a _test.go file
// cannot use cgo.
var gtk struct {
	once sync.Once
	err  error

	setAllowedBackends func(string)
	parseArgs          func(unsafe.Pointer, unsafe.Pointer) int32
	displayOpen        func(string) unsafe.Pointer
	displayClose       func(unsafe.Pointer)
	displayFlush       func(unsafe.Pointer)
	displayManagerGet  func() unsafe.Pointer
	setDefaultDisplay  func(unsafe.Pointer, unsafe.Pointer)
	windowNew          func(int32) unsafe.Pointer
	widgetDestroy      func(unsafe.Pointer)
}

func loadGTK(t *testing.T) {
	t.Helper()
	gtk.once.Do(func() {
		lib, err := purego.Dlopen("libgtk-3.so.0", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			gtk.err = err
			return
		}
		purego.RegisterLibFunc(&gtk.setAllowedBackends, lib, "gdk_set_allowed_backends")
		purego.RegisterLibFunc(&gtk.parseArgs, lib, "gtk_parse_args")
		purego.RegisterLibFunc(&gtk.displayOpen, lib, "gdk_display_open")
		purego.RegisterLibFunc(&gtk.displayClose, lib, "gdk_display_close")
		purego.RegisterLibFunc(&gtk.displayFlush, lib, "gdk_display_flush")
		purego.RegisterLibFunc(&gtk.displayManagerGet, lib, "gdk_display_manager_get")
		purego.RegisterLibFunc(&gtk.setDefaultDisplay, lib, "gdk_display_manager_set_default_display")
		purego.RegisterLibFunc(&gtk.windowNew, lib, "gtk_window_new")
		purego.RegisterLibFunc(&gtk.widgetDestroy, lib, "gtk_widget_destroy")
		gtk.setAllowedBackends("x11")
		// Initialises GTK without opening $DISPLAY; each test opens its own display.
		if gtk.parseArgs(nil, nil) == 0 {
			gtk.err = errors.New("gtk_parse_args failed")
		}
	})
	if gtk.err != nil {
		t.Skipf("GTK 3 unavailable: %v", gtk.err)
	}
}

// TestX11GTKOverlay styles a real GtkWindow*, as the app does with its Wails windows.
func TestX11GTKOverlay(t *testing.T) {
	requirePrivateServer(t)
	display, _ := privateXserver(t, false)
	// GTK is single threaded: every GTK call of this test runs on this OS thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	loadGTK(t)
	disp := gtk.displayOpen(display)
	require.NotNil(t, disp, "gdk_display_open %s", display)
	gtk.setDefaultDisplay(gtk.displayManagerGet(), disp)
	native := gtk.windowNew(0)
	// Before the server goes away (cleanups run last-in first-out).
	t.Cleanup(func() {
		gtk.widgetDestroy(native)
		gtk.displayClose(disp)
	})

	x, err := connect(display, nil)
	require.NoError(t, err)
	t.Cleanup(x.close)

	_, err = overlayFromNative(noDisplay, native)
	require.ErrorIs(t, err, platform.ErrBackend, "no X server")
	ow, err := overlayFromNative(display, native)
	require.NoError(t, err)
	ov := ow.(*overlay)
	t.Cleanup(ov.close)
	gtk.displayFlush(disp)
	_, err = xproto.GetGeometry(x.c, xproto.Drawable(ov.window)).Reply()
	require.NoError(t, err, "the GtkWindow was realised as X window %d", ov.window)

	takeFocus := func() bool {
		return slices.Contains(x.property32(ov.window, x.atoms.wmProtocols, xproto.AtomAtom, 16), uint32(x.atoms.wmTakeFocus))
	}
	require.True(t, takeFocus(), "GTK registers WM_TAKE_FOCUS")
	require.NoError(t, ov.RefuseFocus())
	gtk.displayFlush(disp)
	assert.False(t, takeFocus())
	assert.NotEmpty(t, x.property32(ov.window, x.atoms.wmProtocols, xproto.AtomAtom, 16), "the other protocols stay")
	hints := x.property32(ov.window, xproto.AtomWmHints, xproto.AtomWmHints, 9)
	require.GreaterOrEqual(t, len(hints), 2)
	assert.Equal(t, uint32(0), hints[1], "WM_HINTS input")
	require.NoError(t, ov.RefuseFocus(), "nothing left to drop")
	assert.False(t, takeFocus())

	windowType := func() string {
		typ := internAtom(t, x.c, "_NET_WM_WINDOW_TYPE")
		v := x.property32(ov.window, typ, xproto.AtomAtom, 1)
		require.Len(t, v, 1)
		r, err := xproto.GetAtomName(x.c, xproto.Atom(v[0])).Reply()
		require.NoError(t, err)
		return r.Name
	}
	require.NoError(t, ov.MarkToolWindow("Divvy Tool"))
	gtk.displayFlush(disp)
	title, _ := x.title(ov.window)
	assert.Equal(t, "Divvy Tool", title)
	assert.Equal(t, "_NET_WM_WINDOW_TYPE_UTILITY", windowType())
	require.NoError(t, ov.SetUtility(false))
	gtk.displayFlush(disp)
	assert.Equal(t, "_NET_WM_WINDOW_TYPE_NORMAL", windowType())
	require.NoError(t, ov.SetUtility(true))
	gtk.displayFlush(disp)
	assert.Equal(t, "_NET_WM_WINDOW_TYPE_UTILITY", windowType())
}
