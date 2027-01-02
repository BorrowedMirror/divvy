//go:build linux && cgo && gtk3 && waylandtest

package wayland

// GTK helpers for the layer-shell integration test (cgo is not allowed in _test.go files).

/*
#cgo pkg-config: gtk+-3.0
#include <stdlib.h>
#include <gtk/gtk.h>

static int divvy_test_gtk_init(void) { return gtk_init_check(NULL, NULL); }

static GtkWindow *divvy_test_window(const char *title) {
	GtkWidget *w = gtk_window_new(GTK_WINDOW_TOPLEVEL);
	gtk_window_set_title(GTK_WINDOW(w), title);
	gtk_window_set_default_size(GTK_WINDOW(w), 200, 100);
	gtk_container_add(GTK_CONTAINER(w), gtk_label_new(title));
	return GTK_WINDOW(w);
}

static void divvy_test_iterate(void) {
	while (gtk_events_pending()) gtk_main_iteration_do(FALSE);
}

static void divvy_test_show(GtkWindow *w) {
	gtk_widget_realize(GTK_WIDGET(w));
	gtk_widget_show_all(GTK_WIDGET(w));
}

// GTK names a window's Wayland app_id after the program when it creates the toplevel.
static void divvy_test_show_as(GtkWindow *w, const char *app_id) {
	char *prgname = g_strdup(g_get_prgname());
	g_set_prgname(app_id);
	divvy_test_show(w);
	g_set_prgname(prgname);
	g_free(prgname);
}

static void divvy_test_destroy(GtkWindow *w) { gtk_widget_destroy(GTK_WIDGET(w)); }

static guint divvy_test_last_keyval;
static guint divvy_test_last_state;

static gboolean divvy_test_on_key(GtkWidget *w, GdkEventKey *e, gpointer data) {
	(void)w, (void)data;
	divvy_test_last_keyval = e->keyval;
	divvy_test_last_state = e->state & (GDK_CONTROL_MASK | GDK_SHIFT_MASK | GDK_MOD1_MASK);
	return FALSE;
}

static void divvy_test_watch_keys(GtkWindow *w) {
	g_signal_connect(w, "key-press-event", G_CALLBACK(divvy_test_on_key), NULL);
}

static guint divvy_test_keyval(void) { return divvy_test_last_keyval; }
static guint divvy_test_state(void) { return divvy_test_last_state; }

static void divvy_test_size(GtkWindow *w, int *width, int *height) { gtk_window_get_size(w, width, height); }

static void divvy_test_fullscreen(GtkWindow *w) { gtk_window_fullscreen(w); }

static int divvy_test_focused(GtkWindow *w) { return gtk_window_has_toplevel_focus(w); }

static int divvy_test_realized(GtkWindow *w) { return gtk_widget_get_realized(GTK_WIDGET(w)); }
static int divvy_test_has_gdk_window(GtkWindow *w) { return gtk_widget_get_window(GTK_WIDGET(w)) != NULL; }
*/
import "C"

import (
	"unsafe"
)

func gtkTestInit() bool { return C.divvy_test_gtk_init() != 0 }

func gtkTestWindow(title string) unsafe.Pointer {
	t := C.CString(title)
	defer C.free(unsafe.Pointer(t))
	return unsafe.Pointer(C.divvy_test_window(t))
}

func gtkTestIterate() { C.divvy_test_iterate() }

// gtkTestShowAs shows a window with the Wayland app_id appID.
func gtkTestShowAs(w unsafe.Pointer, appID string) {
	a := C.CString(appID)
	defer C.free(unsafe.Pointer(a))
	C.divvy_test_show_as((*C.GtkWindow)(w), a)
}

func gtkTestDestroy(w unsafe.Pointer) { C.divvy_test_destroy((*C.GtkWindow)(w)) }

// gtkTestShow realises and shows a window the way Wails' show does.
func gtkTestShow(w unsafe.Pointer) { C.divvy_test_show((*C.GtkWindow)(w)) }

func gtkTestSize(w unsafe.Pointer) (width, height int) {
	// Logical px.
	var cw, ch C.int
	C.divvy_test_size((*C.GtkWindow)(w), &cw, &ch)
	return int(cw), int(ch)
}

func gtkTestFullscreen(w unsafe.Pointer) { C.divvy_test_fullscreen((*C.GtkWindow)(w)) }

func gtkTestFocused(w unsafe.Pointer) bool { return C.divvy_test_focused((*C.GtkWindow)(w)) != 0 }

func gtkTestRealized(w unsafe.Pointer) bool { return C.divvy_test_realized((*C.GtkWindow)(w)) != 0 }

func gtkTestHasGdkWindow(w unsafe.Pointer) bool {
	return C.divvy_test_has_gdk_window((*C.GtkWindow)(w)) != 0
}

func gtkTestWatchKeys(w unsafe.Pointer) { C.divvy_test_watch_keys((*C.GtkWindow)(w)) }

func gtkTestLastKey() (name string, ctrl, shift, alt bool) {
	kv := C.divvy_test_keyval()
	if kv == 0 {
		return "", false, false, false
	}
	st := C.divvy_test_state()
	return C.GoString(C.gdk_keyval_name(kv)),
		st&C.GDK_CONTROL_MASK != 0, st&C.GDK_SHIFT_MASK != 0, st&C.GDK_MOD1_MASK != 0
}
