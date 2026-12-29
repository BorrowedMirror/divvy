// zwlr_foreign_toplevel_manager_v1 client over a private Wayland connection, for toplevel_cgo.go:
// it follows whether the game's window (by title) is the focused (activated) toplevel.
//
// The protocol tables below are what `wayland-scanner private-code` / `client-header` generate
// for wlr-foreign-toplevel-management-unstable-v1.xml, made static so this header can live in a
// cgo preamble:
//
//   Copyright © 2018 Ilia Bozhinov
//
//   Permission to use, copy, modify, distribute, and sell this software and its documentation
//   for any purpose is hereby granted without fee, provided that the above copyright notice
//   appear in all copies and that both that copyright notice and this permission notice appear
//   in supporting documentation, and that the name of the copyright holders not be used in
//   advertising or publicity pertaining to distribution of the software without specific,
//   written prior permission. The copyright holders make no representations about the
//   suitability of this software for any purpose. It is provided "as is" without express or
//   implied warranty.
#ifndef DIVVY_TOPLEVEL_H
#define DIVVY_TOPLEVEL_H

#include <errno.h>
#include <poll.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <wayland-client.h>

static const struct wl_interface divvy_ftl_handle_interface;

static const struct wl_interface *divvy_ftl_types[] = {
	NULL,
	&divvy_ftl_handle_interface,                          // manager.toplevel
	&wl_seat_interface,                                   // handle.activate
	&wl_surface_interface, NULL, NULL, NULL, NULL,        // handle.set_rectangle
	&wl_output_interface,                                 // handle.set_fullscreen
	&wl_output_interface,                                 // handle.output_enter
	&wl_output_interface,                                 // handle.output_leave
	&divvy_ftl_handle_interface,                          // handle.parent
};

static const struct wl_message divvy_ftl_manager_requests[] = {
	{"stop", "", divvy_ftl_types + 0},
};

static const struct wl_message divvy_ftl_manager_events[] = {
	{"toplevel", "n", divvy_ftl_types + 1},
	{"finished", "", divvy_ftl_types + 0},
};

static const struct wl_interface divvy_ftl_manager_interface = {
	"zwlr_foreign_toplevel_manager_v1", 3, 1, divvy_ftl_manager_requests, 2, divvy_ftl_manager_events,
};

static const struct wl_message divvy_ftl_handle_requests[] = {
	{"set_maximized", "", divvy_ftl_types + 0},
	{"unset_maximized", "", divvy_ftl_types + 0},
	{"set_minimized", "", divvy_ftl_types + 0},
	{"unset_minimized", "", divvy_ftl_types + 0},
	{"activate", "o", divvy_ftl_types + 2},
	{"close", "", divvy_ftl_types + 0},
	{"set_rectangle", "oiiii", divvy_ftl_types + 3},
	{"destroy", "", divvy_ftl_types + 0},
	{"set_fullscreen", "2?o", divvy_ftl_types + 8},
	{"unset_fullscreen", "2", divvy_ftl_types + 0},
};

static const struct wl_message divvy_ftl_handle_events[] = {
	{"title", "s", divvy_ftl_types + 0},
	{"app_id", "s", divvy_ftl_types + 0},
	{"output_enter", "o", divvy_ftl_types + 9},
	{"output_leave", "o", divvy_ftl_types + 10},
	{"state", "a", divvy_ftl_types + 0},
	{"done", "", divvy_ftl_types + 0},
	{"closed", "", divvy_ftl_types + 0},
	{"parent", "3?o", divvy_ftl_types + 11},
};

static const struct wl_interface divvy_ftl_handle_interface = {
	"zwlr_foreign_toplevel_handle_v1", 3, 10, divvy_ftl_handle_requests, 8, divvy_ftl_handle_events,
};

// zxdg_output_manager_v1 and zxdg_output_v1 (xdg-output-unstable-v1, version 2): an output's
// position and size in the compositor's layout. wl_output's own position is 0,0 on some
// compositors (Wayfire).
static const struct wl_interface divvy_xdg_output_interface;

static const struct wl_interface *divvy_xdg_types[] = {
	NULL, NULL,
	&divvy_xdg_output_interface, &wl_output_interface, // manager.get_xdg_output
};

static const struct wl_message divvy_xdg_manager_requests[] = {
	{"destroy", "", divvy_xdg_types + 0},
	{"get_xdg_output", "no", divvy_xdg_types + 2},
};

static const struct wl_interface divvy_xdg_manager_interface = {
	"zxdg_output_manager_v1", 2, 2, divvy_xdg_manager_requests, 0, NULL,
};

static const struct wl_message divvy_xdg_output_requests[] = {
	{"destroy", "", divvy_xdg_types + 0},
};

static const struct wl_message divvy_xdg_output_events[] = {
	{"logical_position", "ii", divvy_xdg_types + 0},
	{"logical_size", "ii", divvy_xdg_types + 0},
	{"done", "", divvy_xdg_types + 0},
	{"name", "2s", divvy_xdg_types + 0},
	{"description", "2s", divvy_xdg_types + 0},
};

static const struct wl_interface divvy_xdg_output_interface = {
	"zxdg_output_v1", 2, 1, divvy_xdg_output_requests, 5, divvy_xdg_output_events,
};

enum {
	DIVVY_FTL_OK = 0,
	DIVVY_FTL_CONNECT = 1,
	DIVVY_FTL_NO_MANAGER = 2,
	DIVVY_FTL_PROTOCOL = 3,
};

// zwlr_foreign_toplevel_handle_v1.state values.
enum { DIVVY_FTL_STATE_ACTIVATED = 2, DIVVY_FTL_STATE_FULLSCREEN = 3 };

// An output's position and size in the compositor's layout (logical px).
typedef struct divvy_ftl_output {
	struct divvy_ftl *ftl;
	struct wl_proxy *proxy;
	uint32_t name;
	int32_t x, y, mode_width, mode_height, scale;
	// From xdg-output, when the compositor has it: preferred over the above.
	struct wl_proxy *xdg;
	int has_logical;
	int32_t lx, ly, lwidth, lheight;
	struct divvy_ftl_output *next;
} divvy_ftl_output;

#define DIVVY_FTL_MAX_WINDOW_OUTPUTS 16

typedef struct divvy_ftl_window {
	struct wl_proxy *handle;
	struct divvy_ftl *ftl;
	uint32_t id;
	char *title;
	// Steam's own windows, such as the game's Properties dialog, carry the game's title too.
	int steam;
	int activated, pending_activated, fullscreen, pending_fullscreen;
	// The outputs the window is on, the last entered last. A window can reach onto a second
	// output and leave it again without entering the first anew.
	struct wl_proxy *outputs[DIVVY_FTL_MAX_WINDOW_OUTPUTS];
	int n_outputs;
	struct divvy_ftl_window *next;
} divvy_ftl_window;

typedef struct divvy_ftl {
	struct wl_display *display;
	struct wl_registry *registry;
	struct wl_proxy *manager;
	char *game_title;
	divvy_ftl_window *windows;
	divvy_ftl_output *outputs;
	struct wl_proxy *xdg_manager;
	// The manager's registry name and version: it is bound once the outputs are, as the
	// compositor tells a client which outputs a window is on only among those it has bound.
	uint32_t manager_name, manager_version;
	uint32_t next_id;
	// The game window (titled game_title, the focused one when there are several) as of the
	// last change: whether there is one, its id, focus and fullscreen state, and the rectangle
	// of the output it is on (logical px; zero size before it enters one).
	int game_present, game_focused, game_fullscreen;
	uint32_t game_id;
	int32_t game_x, game_y, game_width, game_height;
} divvy_ftl;

static void divvy_ftl_update(divvy_ftl *ftl) {
	divvy_ftl_window *game = NULL;
	for (divvy_ftl_window *w = ftl->windows; w; w = w->next) {
		if (!w->title || strcmp(w->title, ftl->game_title) != 0 || w->steam) continue;
		if (!game || (w->activated && !game->activated)) game = w;
	}
	ftl->game_present = game != NULL;
	ftl->game_focused = game && game->activated;
	ftl->game_fullscreen = game && game->fullscreen;
	ftl->game_id = game ? game->id : 0;
	ftl->game_x = ftl->game_y = ftl->game_width = ftl->game_height = 0;
	if (!game || !game->n_outputs) return;
	struct wl_proxy *output = game->outputs[game->n_outputs - 1];
	for (divvy_ftl_output *o = ftl->outputs; o; o = o->next) {
		if (o->proxy != output) continue;
		if (o->has_logical) {
			ftl->game_x = o->lx;
			ftl->game_y = o->ly;
			ftl->game_width = o->lwidth;
			ftl->game_height = o->lheight;
			break;
		}
		int32_t scale = o->scale > 0 ? o->scale : 1;
		ftl->game_x = o->x;
		ftl->game_y = o->y;
		ftl->game_width = o->mode_width / scale;
		ftl->game_height = o->mode_height / scale;
		break;
	}
}

static void divvy_ftl_output_geometry(void *data, struct wl_proxy *p, int32_t x, int32_t y, int32_t pw, int32_t ph,
	int32_t subpixel, const char *make, const char *model, int32_t transform) {
	divvy_ftl_output *o = data;
	(void)p, (void)pw, (void)ph, (void)subpixel, (void)make, (void)model, (void)transform;
	o->x = x;
	o->y = y;
}

static void divvy_ftl_output_mode(void *data, struct wl_proxy *p, uint32_t flags, int32_t width, int32_t height, int32_t refresh) {
	divvy_ftl_output *o = data;
	(void)p, (void)refresh;
	if (flags & WL_OUTPUT_MODE_CURRENT) {
		o->mode_width = width;
		o->mode_height = height;
	}
}

static void divvy_ftl_output_scale(void *data, struct wl_proxy *p, int32_t factor) {
	divvy_ftl_output *o = data;
	(void)p;
	o->scale = factor;
}

static void divvy_ftl_output_done(void *data, struct wl_proxy *p);

// In wl_output's event order, for version 2: geometry, mode, done, scale.
static void (*const divvy_ftl_output_listener[])(void) = {
	(void (*)(void))divvy_ftl_output_geometry, (void (*)(void))divvy_ftl_output_mode,
	(void (*)(void))divvy_ftl_output_done,     (void (*)(void))divvy_ftl_output_scale,
};

static void divvy_ftl_window_free(divvy_ftl_window *w) {
	if (w->handle) wl_proxy_marshal_flags(w->handle, 7, NULL, 1, WL_MARSHAL_FLAG_DESTROY);
	free(w->title);
	free(w);
}

static void divvy_ftl_title(void *data, struct wl_proxy *h, const char *title) {
	divvy_ftl_window *w = data;
	(void)h;
	free(w->title);
	w->title = strdup(title);
}

static void divvy_ftl_app_id(void *data, struct wl_proxy *h, const char *id) {
	divvy_ftl_window *w = data;
	(void)h;
	w->steam = strcmp(id, "steam") == 0;
}

static void divvy_ftl_remove_window_output(divvy_ftl_window *w, struct wl_proxy *o) {
	int n = 0;
	for (int i = 0; i < w->n_outputs; i++) {
		if (w->outputs[i] != o) w->outputs[n++] = w->outputs[i];
	}
	w->n_outputs = n;
}

static void divvy_ftl_output_enter(void *data, struct wl_proxy *h, struct wl_proxy *o) {
	divvy_ftl_window *w = data;
	(void)h;
	divvy_ftl_remove_window_output(w, o);
	if (w->n_outputs < DIVVY_FTL_MAX_WINDOW_OUTPUTS) w->outputs[w->n_outputs++] = o;
	divvy_ftl_update(w->ftl);
}

static void divvy_ftl_output_leave(void *data, struct wl_proxy *h, struct wl_proxy *o) {
	divvy_ftl_window *w = data;
	(void)h;
	divvy_ftl_remove_window_output(w, o);
	divvy_ftl_update(w->ftl);
}

static void divvy_ftl_state(void *data, struct wl_proxy *h, struct wl_array *states) {
	divvy_ftl_window *w = data;
	(void)h;
	w->pending_activated = w->pending_fullscreen = 0;
	uint32_t *s;
	wl_array_for_each(s, states) {
		if (*s == DIVVY_FTL_STATE_ACTIVATED) w->pending_activated = 1;
		if (*s == DIVVY_FTL_STATE_FULLSCREEN) w->pending_fullscreen = 1;
	}
}

static void divvy_ftl_done(void *data, struct wl_proxy *h) {
	divvy_ftl_window *w = data;
	(void)h;
	w->activated = w->pending_activated;
	w->fullscreen = w->pending_fullscreen;
	divvy_ftl_update(w->ftl);
}

static void divvy_ftl_closed(void *data, struct wl_proxy *h) {
	divvy_ftl_window *w = data;
	(void)h;
	divvy_ftl *ftl = w->ftl;
	for (divvy_ftl_window **p = &ftl->windows; *p; p = &(*p)->next) {
		if (*p == w) {
			*p = w->next;
			break;
		}
	}
	divvy_ftl_window_free(w);
	divvy_ftl_update(ftl);
}

static void divvy_ftl_parent(void *data, struct wl_proxy *h, struct wl_proxy *parent) { (void)data, (void)h, (void)parent; }

// In divvy_ftl_handle_events order.
static void (*const divvy_ftl_handle_listener[])(void) = {
	(void (*)(void))divvy_ftl_title,        (void (*)(void))divvy_ftl_app_id, (void (*)(void))divvy_ftl_output_enter,
	(void (*)(void))divvy_ftl_output_leave, (void (*)(void))divvy_ftl_state,  (void (*)(void))divvy_ftl_done,
	(void (*)(void))divvy_ftl_closed, (void (*)(void))divvy_ftl_parent,
};

static void divvy_ftl_toplevel(void *data, struct wl_proxy *m, struct wl_proxy *handle) {
	divvy_ftl *ftl = data;
	(void)m;
	divvy_ftl_window *w = calloc(1, sizeof *w);
	if (!w) {
		wl_proxy_marshal_flags(handle, 7, NULL, 1, WL_MARSHAL_FLAG_DESTROY);
		return;
	}
	w->handle = handle;
	w->ftl = ftl;
	w->id = ++ftl->next_id;
	w->next = ftl->windows;
	ftl->windows = w;
	wl_proxy_add_listener(handle, (void (**)(void))divvy_ftl_handle_listener, w);
}

static void divvy_ftl_finished(void *data, struct wl_proxy *m) { (void)data, (void)m; }

// In divvy_ftl_manager_events order.
static void (*const divvy_ftl_manager_listener[])(void) = {
	(void (*)(void))divvy_ftl_toplevel,
	(void (*)(void))divvy_ftl_finished,
};

static void divvy_ftl_output_done(void *data, struct wl_proxy *p) {
	divvy_ftl_output *o = data;
	(void)p;
	divvy_ftl_update(o->ftl);
}

static void divvy_xdg_position(void *data, struct wl_proxy *p, int32_t x, int32_t y) {
	divvy_ftl_output *o = data;
	(void)p;
	o->lx = x;
	o->ly = y;
}

static void divvy_xdg_size(void *data, struct wl_proxy *p, int32_t width, int32_t height) {
	divvy_ftl_output *o = data;
	(void)p;
	o->lwidth = width;
	o->lheight = height;
}

static void divvy_xdg_done(void *data, struct wl_proxy *p) {
	divvy_ftl_output *o = data;
	(void)p;
	o->has_logical = o->lwidth > 0 && o->lheight > 0;
	divvy_ftl_update(o->ftl);
}

static void divvy_xdg_string(void *data, struct wl_proxy *p, const char *s) { (void)data, (void)p, (void)s; }

// In divvy_xdg_output_events order.
static void (*const divvy_xdg_output_listener[])(void) = {
	(void (*)(void))divvy_xdg_position, (void (*)(void))divvy_xdg_size, (void (*)(void))divvy_xdg_done,
	(void (*)(void))divvy_xdg_string,   (void (*)(void))divvy_xdg_string,
};

static void divvy_ftl_watch_xdg(divvy_ftl *ftl, divvy_ftl_output *o) {
	if (!ftl->xdg_manager || o->xdg) return;
	o->xdg = wl_proxy_marshal_flags(ftl->xdg_manager, 1, &divvy_xdg_output_interface,
		wl_proxy_get_version(ftl->xdg_manager), 0, NULL, o->proxy);
	if (o->xdg) wl_proxy_add_listener(o->xdg, (void (**)(void))divvy_xdg_output_listener, o);
}

static void divvy_ftl_global(void *data, struct wl_registry *r, uint32_t name, const char *iface, uint32_t version) {
	divvy_ftl *ftl = data;
	if (!ftl->manager_name && strcmp(iface, divvy_ftl_manager_interface.name) == 0) {
		ftl->manager_name = name;
		ftl->manager_version = version < 3 ? version : 3;
	} else if (!ftl->xdg_manager && strcmp(iface, divvy_xdg_manager_interface.name) == 0 && version >= 2) {
		ftl->xdg_manager = wl_registry_bind(r, name, &divvy_xdg_manager_interface, 2);
		for (divvy_ftl_output *o = ftl->outputs; o; o = o->next) divvy_ftl_watch_xdg(ftl, o);
	} else if (strcmp(iface, wl_output_interface.name) == 0 && version >= 2) {
		divvy_ftl_output *o = calloc(1, sizeof *o);
		if (!o) return;
		o->ftl = ftl;
		o->name = name;
		o->scale = 1;
		o->proxy = wl_registry_bind(r, name, &wl_output_interface, 2);
		o->next = ftl->outputs;
		ftl->outputs = o;
		wl_proxy_add_listener(o->proxy, (void (**)(void))divvy_ftl_output_listener, o);
		divvy_ftl_watch_xdg(ftl, o);
	}
}

static void divvy_ftl_global_remove(void *data, struct wl_registry *r, uint32_t name) {
	divvy_ftl *ftl = data;
	(void)r;
	for (divvy_ftl_output **p = &ftl->outputs; *p; p = &(*p)->next) {
		divvy_ftl_output *o = *p;
		if (o->name != name) continue;
		*p = o->next;
		for (divvy_ftl_window *w = ftl->windows; w; w = w->next) {
			divvy_ftl_remove_window_output(w, o->proxy);
		}
		if (o->xdg) wl_proxy_marshal_flags(o->xdg, 0, NULL, 1, WL_MARSHAL_FLAG_DESTROY);
		wl_proxy_destroy(o->proxy);
		free(o);
		divvy_ftl_update(ftl);
		return;
	}
}

static const struct wl_registry_listener divvy_ftl_registry_listener = {divvy_ftl_global, divvy_ftl_global_remove};

static void divvy_ftl_close(divvy_ftl *ftl) {
	while (ftl->windows) {
		divvy_ftl_window *w = ftl->windows;
		ftl->windows = w->next;
		divvy_ftl_window_free(w);
	}
	while (ftl->outputs) {
		divvy_ftl_output *o = ftl->outputs;
		ftl->outputs = o->next;
		if (o->xdg) wl_proxy_marshal_flags(o->xdg, 0, NULL, 1, WL_MARSHAL_FLAG_DESTROY);
		wl_proxy_destroy(o->proxy);
		free(o);
	}
	if (ftl->xdg_manager) wl_proxy_marshal_flags(ftl->xdg_manager, 0, NULL, 1, WL_MARSHAL_FLAG_DESTROY);
	if (ftl->manager) wl_proxy_destroy(ftl->manager);
	if (ftl->registry) wl_registry_destroy(ftl->registry);
	if (ftl->display) wl_display_disconnect(ftl->display);
	free(ftl->game_title);
	memset(ftl, 0, sizeof *ftl);
}

// divvy_ftl_open connects to display (NULL: $WAYLAND_DISPLAY) and starts following the
// toplevels; the initial state is read before it returns. On failure everything is released
// and an DIVVY_FTL_* code returned.
static int divvy_ftl_open(divvy_ftl *ftl, const char *display, const char *game_title) {
	memset(ftl, 0, sizeof *ftl);
	ftl->game_title = strdup(game_title);
	ftl->display = wl_display_connect(display);
	if (!ftl->display) { divvy_ftl_close(ftl); return DIVVY_FTL_CONNECT; }
	ftl->registry = wl_display_get_registry(ftl->display);
	wl_registry_add_listener(ftl->registry, &divvy_ftl_registry_listener, ftl);
	// The globals, binding the outputs; then the outputs' geometry, before the toplevels.
	if (wl_display_roundtrip(ftl->display) < 0 || wl_display_roundtrip(ftl->display) < 0) goto protocol;
	if (!ftl->manager_name) { divvy_ftl_close(ftl); return DIVVY_FTL_NO_MANAGER; }
	ftl->manager = wl_registry_bind(ftl->registry, ftl->manager_name, &divvy_ftl_manager_interface, ftl->manager_version);
	wl_proxy_add_listener(ftl->manager, (void (**)(void))divvy_ftl_manager_listener, ftl);
	// The toplevels, then their state.
	if (wl_display_roundtrip(ftl->display) < 0 || wl_display_roundtrip(ftl->display) < 0) goto protocol;
	return DIVVY_FTL_OK;

protocol:
	divvy_ftl_close(ftl);
	return DIVVY_FTL_PROTOCOL;
}

// divvy_ftl_step waits up to timeout_ms for events and handles them. 0 on success (events or
// not), -1 when the connection is lost.
static int divvy_ftl_step(divvy_ftl *ftl, int timeout_ms) {
	struct wl_display *d = ftl->display;
	while (wl_display_prepare_read(d) != 0) {
		if (wl_display_dispatch_pending(d) < 0) return -1;
	}
	if (wl_display_flush(d) < 0 && errno != EAGAIN) {
		wl_display_cancel_read(d);
		return -1;
	}
	struct pollfd p = {wl_display_get_fd(d), POLLIN, 0};
	int n = poll(&p, 1, timeout_ms);
	if (n <= 0) {
		wl_display_cancel_read(d);
		return n < 0 && errno != EINTR ? -1 : 0;
	}
	if (wl_display_read_events(d) < 0) return -1;
	return wl_display_dispatch_pending(d) < 0 ? -1 : 0;
}

#endif
