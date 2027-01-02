// gtk-layer-shell (GTK3) helpers for layershell_cgo.go. GTK main thread only.
#ifndef DIVVY_LAYERSHELL_H
#define DIVVY_LAYERSHELL_H

#include <gtk/gtk.h>
#include <gtk-layer-shell.h>

enum {
	DIVVY_LS_OK = 0,
	DIVVY_LS_UNSUPPORTED = 1, // compositor lacks wlr-layer-shell (or GDK is not on Wayland)
	DIVVY_LS_UNREALISED = 2,  // OK, but the window was realised and had to be unrealised first
	DIVVY_LS_NOT_LAYER = 3,   // not a layer surface
};

// divvy_ls_prepare applies the overlay's window hints and, when layer is set, makes it a
// layer-shell surface on the OVERLAY layer anchored top-right. gtk-layer-shell must be set up
// before the window is realised; a realised window is hidden and unrealised first.
static int divvy_ls_prepare(GtkWindow *w, int layer) {
	gtk_window_set_keep_above(w, TRUE);
	gtk_window_set_skip_taskbar_hint(w, TRUE);
	gtk_window_set_skip_pager_hint(w, TRUE);
	gtk_window_stick(w);
	if (!layer) return DIVVY_LS_OK;
	if (!gtk_layer_is_supported()) return DIVVY_LS_UNSUPPORTED;
	if (gtk_layer_is_layer_window(w)) return DIVVY_LS_OK;
	int rc = DIVVY_LS_OK;
	if (gtk_widget_get_realized(GTK_WIDGET(w))) {
		gtk_widget_hide(GTK_WIDGET(w));
		gtk_widget_unrealize(GTK_WIDGET(w));
		rc = DIVVY_LS_UNREALISED;
	}
	gtk_layer_init_for_window(w);
	gtk_layer_set_layer(w, GTK_LAYER_SHELL_LAYER_OVERLAY);
	gtk_layer_set_namespace(w, "divvy-overlay");
	// Keyboard only when the user clicks into the overlay (filter editing); never steal it.
	gtk_layer_set_keyboard_mode(w, GTK_LAYER_SHELL_KEYBOARD_MODE_ON_DEMAND);
	gtk_layer_set_exclusive_zone(w, -1);
	gtk_layer_set_anchor(w, GTK_LAYER_SHELL_EDGE_TOP, TRUE);
	gtk_layer_set_anchor(w, GTK_LAYER_SHELL_EDGE_RIGHT, TRUE);
	gtk_layer_set_margin(w, GTK_LAYER_SHELL_EDGE_TOP, 48);
	gtk_layer_set_margin(w, GTK_LAYER_SHELL_EDGE_RIGHT, 24);
	// gtk-layer-shell sizes the surface from the window's size request, not its default size,
	// and a web view requests next to nothing: the surface would be configured but never
	// painted. Pin the request to the size Wails gave the window.
	int width = 0, height = 0;
	gtk_window_get_size(w, &width, &height);
	if (width > 0 && height > 0) gtk_widget_set_size_request(GTK_WIDGET(w), width, height);
	return rc;
}

static int divvy_ls_is_layer(GtkWindow *w) { return gtk_layer_is_layer_window(w); }

// divvy_ls_anchor places the layer surface against the right (or left) output edge.
static int divvy_ls_anchor(GtkWindow *w, int right, int top, int side) {
	if (!gtk_layer_is_layer_window(w)) return DIVVY_LS_NOT_LAYER;
	gtk_layer_set_anchor(w, GTK_LAYER_SHELL_EDGE_TOP, TRUE);
	gtk_layer_set_anchor(w, GTK_LAYER_SHELL_EDGE_RIGHT, right);
	gtk_layer_set_anchor(w, GTK_LAYER_SHELL_EDGE_LEFT, !right);
	gtk_layer_set_margin(w, GTK_LAYER_SHELL_EDGE_TOP, top);
	gtk_layer_set_margin(w, right ? GTK_LAYER_SHELL_EDGE_RIGHT : GTK_LAYER_SHELL_EDGE_LEFT, side);
	return DIVVY_LS_OK;
}

// divvy_ls_cover_now applies the covering state divvy_ls_cover last asked for, unless it is
// already applied. Uncovering waits until the window is mapped: gtk-layer-shell works the
// surface's size out when anchors change only while the surface exists, so a change made while
// hidden would leave a stale size (0x0 without opposite anchors, which the compositor kills the
// connection for). Covering needs no size, as the surface is anchored to opposite edges.
static void divvy_ls_cover_now(GtkWindow *w) {
	GObject *o = G_OBJECT(w);
	int on = GPOINTER_TO_INT(g_object_get_data(o, "divvy-cover"));
	if (on) {
		GtkLayerShellKeyboardMode mode = GPOINTER_TO_INT(g_object_get_data(o, "divvy-cover-keyboard"));
		// Relaxing a mapped surface makes the compositor focus the window below, usually the
		// game, which closes the panel.
		int relaxes = mode == GTK_LAYER_SHELL_KEYBOARD_MODE_ON_DEMAND && gtk_widget_get_mapped(GTK_WIDGET(w)) &&
			gtk_layer_get_keyboard_mode(w) == GTK_LAYER_SHELL_KEYBOARD_MODE_EXCLUSIVE;
		if (!relaxes) gtk_layer_set_keyboard_mode(w, mode);
	}
	if (on == GPOINTER_TO_INT(g_object_get_data(o, "divvy-cover-applied"))) return;
	g_object_set_data(o, "divvy-cover-applied", GINT_TO_POINTER(on));
	GtkWidget *widget = GTK_WIDGET(w);
	int width = -1, height = -1;
	gtk_widget_get_size_request(widget, &width, &height);
	if (!on) {
		// The size the card had before covering, unless it was given one since.
		if (width <= 0 || height <= 0) {
			width = GPOINTER_TO_INT(g_object_get_data(o, "divvy-card-width"));
			height = GPOINTER_TO_INT(g_object_get_data(o, "divvy-card-height"));
			if (width > 0 && height > 0) gtk_widget_set_size_request(widget, width, height);
		}
		gtk_layer_set_keyboard_mode(w, GTK_LAYER_SHELL_KEYBOARD_MODE_ON_DEMAND);
		gtk_layer_set_anchor(w, GTK_LAYER_SHELL_EDGE_BOTTOM, FALSE);
		gtk_layer_set_margin(w, GTK_LAYER_SHELL_EDGE_LEFT, 0);
		gtk_layer_set_margin(w, GTK_LAYER_SHELL_EDGE_RIGHT, 0);
		divvy_ls_anchor(w, GPOINTER_TO_INT(g_object_get_data(o, "divvy-edge-right")),
			GPOINTER_TO_INT(g_object_get_data(o, "divvy-edge-top")),
			GPOINTER_TO_INT(g_object_get_data(o, "divvy-edge-side")));
		return;
	}
	if (width > 0 && height > 0) {
		g_object_set_data(o, "divvy-card-width", GINT_TO_POINTER(width));
		g_object_set_data(o, "divvy-card-height", GINT_TO_POINTER(height));
	}
	for (int e = 0; e < GTK_LAYER_SHELL_EDGE_ENTRY_NUMBER; e++) {
		gtk_layer_set_anchor(w, e, TRUE);
		gtk_layer_set_margin(w, e, 0);
	}
	// Anchored to opposite edges, the surface takes the output's size; a size request would
	// only hold it smaller.
	gtk_widget_set_size_request(widget, -1, -1);
}

// divvy_ls_apply_region sets the input region divvy_ls_input_region last asked for (a no-op
// until realised).
static void divvy_ls_apply_region(GtkWindow *w) {
	GdkWindow *g = gtk_widget_get_window(GTK_WIDGET(w));
	if (!g) return;
	GObject *o = G_OBJECT(w);
	cairo_rectangle_int_t r = {
		GPOINTER_TO_INT(g_object_get_data(o, "divvy-region-x")),
		GPOINTER_TO_INT(g_object_get_data(o, "divvy-region-y")),
		GPOINTER_TO_INT(g_object_get_data(o, "divvy-region-width")),
		GPOINTER_TO_INT(g_object_get_data(o, "divvy-region-height")),
	};
	if (r.width <= 0 || r.height <= 0) {
		gdk_window_input_shape_combine_region(g, NULL, 0, 0);
		return;
	}
	cairo_region_t *region = cairo_region_create_rectangle(&r);
	gdk_window_input_shape_combine_region(g, region, 0, 0);
	cairo_region_destroy(region);
}

// divvy_ls_input_region limits pointer input to a rectangle of the surface (logical px), or
// lets the whole surface take it (an empty rectangle): what lies outside reaches the windows
// below.
static void divvy_ls_input_region(GtkWindow *w, int x, int y, int width, int height) {
	GObject *o = G_OBJECT(w);
	g_object_set_data(o, "divvy-region-x", GINT_TO_POINTER(x));
	g_object_set_data(o, "divvy-region-y", GINT_TO_POINTER(y));
	g_object_set_data(o, "divvy-region-width", GINT_TO_POINTER(width));
	g_object_set_data(o, "divvy-region-height", GINT_TO_POINTER(height));
	divvy_ls_apply_region(w);
}

static gboolean divvy_ls_on_map(GtkWidget *widget, GdkEvent *event, gpointer data) {
	(void)event, (void)data;
	divvy_ls_cover_now(GTK_WINDOW(widget));
	divvy_ls_apply_region(GTK_WINDOW(widget));
	return FALSE;
}

// divvy_ls_cover stretches the layer surface over its whole output with the given keyboard mode
// (on), or puts it back against the right (or left) output edge with the keyboard on demand. A
// hidden window covers at once, so it is mapped at the output's size: mapped at the card's size
// and then stretched, the web view went on presenting the card-sized frame it had drawn. It goes
// back against the edge when it is next shown.
static int divvy_ls_cover(GtkWindow *w, int on, GtkLayerShellKeyboardMode keyboard, int right, int top, int side) {
	if (!gtk_layer_is_layer_window(w)) return DIVVY_LS_NOT_LAYER;
	GObject *o = G_OBJECT(w);
	g_object_set_data(o, "divvy-cover", GINT_TO_POINTER(on != 0));
	g_object_set_data(o, "divvy-cover-keyboard", GINT_TO_POINTER(keyboard));
	g_object_set_data(o, "divvy-edge-right", GINT_TO_POINTER(right));
	g_object_set_data(o, "divvy-edge-top", GINT_TO_POINTER(top));
	g_object_set_data(o, "divvy-edge-side", GINT_TO_POINTER(side));
	if (!g_object_get_data(o, "divvy-cover-hooked")) {
		g_signal_connect(w, "map-event", G_CALLBACK(divvy_ls_on_map), NULL);
		g_object_set_data(o, "divvy-cover-hooked", GINT_TO_POINTER(1));
	}
	if (on || gtk_widget_get_mapped(GTK_WIDGET(w))) divvy_ls_cover_now(w);
	return DIVVY_LS_OK;
}

// divvy_ls_monitor_area is the geometry (GDK logical px) of the monitor at (x, y); a layer
// surface is moved to that monitor.
static GdkRectangle divvy_ls_monitor_area(GtkWindow *w, int x, int y) {
	GdkRectangle area = {0, 0, 0, 0};
	GdkMonitor *m = gdk_display_get_monitor_at_point(gtk_widget_get_display(GTK_WIDGET(w)), x, y);
	if (!m) return area;
	gdk_monitor_get_geometry(m, &area);
	if (gtk_layer_is_layer_window(w) && gtk_layer_get_monitor(w) != m) gtk_layer_set_monitor(w, m);
	return area;
}

// divvy_ls_click_through empties (or resets) the input region; a no-op until realised.
static void divvy_ls_click_through(GtkWindow *w, int on) {
	GdkWindow *g = gtk_widget_get_window(GTK_WIDGET(w));
	if (!g) return;
	if (on) {
		cairo_region_t *empty = cairo_region_create();
		gdk_window_input_shape_combine_region(g, empty, 0, 0);
		cairo_region_destroy(empty);
	} else {
		gdk_window_input_shape_combine_region(g, NULL, 0, 0);
	}
}

static void divvy_ls_show(GtkWindow *w, int x, int y, int width, int height) {
	int layer = gtk_layer_is_layer_window(w);
	if (width > 0 && height > 0) {
		// A layer surface's size is its size request (see divvy_ls_prepare).
		if (layer) gtk_widget_set_size_request(GTK_WIDGET(w), width, height);
		gtk_window_resize(w, width, height);
	}
	if (!layer) gtk_window_move(w, x, y);
	gtk_widget_show_all(GTK_WIDGET(w));
}

// divvy_ls_resize sizes a layer surface (gtk_window_resize alone does not).
static void divvy_ls_resize(GtkWindow *w, int width, int height) {
	if (gtk_layer_is_layer_window(w)) gtk_widget_set_size_request(GTK_WIDGET(w), width, height);
	gtk_window_resize(w, width, height);
}

static void divvy_ls_hide(GtkWindow *w) { gtk_widget_hide(GTK_WIDGET(w)); }

static int divvy_ls_mapped(GtkWindow *w) { return gtk_widget_get_mapped(GTK_WIDGET(w)); }

#endif
