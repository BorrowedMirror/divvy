// zwlr_virtual_pointer_v1 client for wl-keyboard -input (main.go).
//
// The protocol tables below are what `wayland-scanner private-code` generates for
// wlr-virtual-pointer-unstable-v1.xml (version 1), made static so this header can live in a cgo
// preamble:
//
//   Copyright © 2019 Josef Gajdusek
//
//   Permission is hereby granted, free of charge, to any person obtaining a copy of this
//   software and associated documentation files (the "Software"), to deal in the Software
//   without restriction, including without limitation the rights to use, copy, modify, merge,
//   publish, distribute, sublicense, and/or sell copies of the Software, and to permit persons
//   to whom the Software is furnished to do so, subject to the following conditions: The above
//   copyright notice and this permission notice (including the next paragraph) shall be
//   included in all copies or substantial portions of the Software. THE SOFTWARE IS PROVIDED
//   "AS IS", WITHOUT WARRANTY OF ANY KIND.
#ifndef WLK_VPTR_H
#define WLK_VPTR_H

#include <stdint.h>
#include <string.h>
#include <time.h>
#include <wayland-client.h>

static const struct wl_interface wlk_vp_interface;

static const struct wl_interface *wlk_vp_types[] = {
	NULL, NULL, NULL, NULL, NULL, &wl_seat_interface, &wlk_vp_interface,
};

static const struct wl_message wlk_vp_requests[] = {
	{"motion", "uff", wlk_vp_types + 0},
	{"motion_absolute", "uuuuu", wlk_vp_types + 0},
	{"button", "uuu", wlk_vp_types + 0},
	{"axis", "uuf", wlk_vp_types + 0},
	{"frame", "", wlk_vp_types + 0},
	{"axis_source", "u", wlk_vp_types + 0},
	{"axis_stop", "uu", wlk_vp_types + 0},
	{"axis_discrete", "uufi", wlk_vp_types + 0},
	{"destroy", "", wlk_vp_types + 0},
};

static const struct wl_interface wlk_vp_interface = {
	"zwlr_virtual_pointer_v1", 1, 9, wlk_vp_requests, 0, NULL,
};

static const struct wl_message wlk_vp_manager_requests[] = {
	{"create_virtual_pointer", "?on", wlk_vp_types + 5},
	{"destroy", "", wlk_vp_types + 0},
};

static const struct wl_interface wlk_vp_manager_interface = {
	"zwlr_virtual_pointer_manager_v1", 1, 2, wlk_vp_manager_requests, 0, NULL,
};

enum { WLK_VP_MOTION_ABSOLUTE = 1, WLK_VP_FRAME = 4, WLK_VP_AXIS_SOURCE = 5, WLK_VP_AXIS_DISCRETE = 7 };

static void wlk_vp_global(void *data, struct wl_registry *r, uint32_t name, const char *iface, uint32_t version) {
	struct wl_proxy **manager = data;
	(void)version;
	if (!*manager && strcmp(iface, wlk_vp_manager_interface.name) == 0)
		*manager = wl_registry_bind(r, name, &wlk_vp_manager_interface, 1);
}
static void wlk_vp_global_remove(void *data, struct wl_registry *r, uint32_t name) { (void)data, (void)r, (void)name; }
static const struct wl_registry_listener wlk_vp_registry_listener = {wlk_vp_global, wlk_vp_global_remove};

// wlk_vp_open makes a virtual pointer on seat, or returns NULL when the compositor has none.
static struct wl_proxy *wlk_vp_open(struct wl_display *display, struct wl_seat *seat) {
	static struct wl_proxy *manager;
	struct wl_registry *registry = wl_display_get_registry(display);
	wl_registry_add_listener(registry, &wlk_vp_registry_listener, &manager);
	if (wl_display_roundtrip(display) < 0 || !manager) return NULL;
	struct wl_proxy *p = wl_proxy_marshal_flags(manager, 0, &wlk_vp_interface, 1, 0, seat, NULL);
	return wl_display_roundtrip(display) < 0 ? NULL : p;
}

static uint32_t wlk_vp_now_ms(void) {
	struct timespec ts;
	clock_gettime(CLOCK_MONOTONIC, &ts);
	return (uint32_t)(ts.tv_sec * 1000 + ts.tv_nsec / 1000000);
}

// wlk_vp_move puts the pointer at x, y of a width x height space mapped onto the outputs.
static void wlk_vp_move(struct wl_proxy *p, uint32_t x, uint32_t y, uint32_t width, uint32_t height) {
	wl_proxy_marshal_flags(p, WLK_VP_MOTION_ABSOLUTE, NULL, 1, 0, wlk_vp_now_ms(), x, y, width, height);
	wl_proxy_marshal_flags(p, WLK_VP_FRAME, NULL, 1, 0);
}

// wlk_vp_wheel turns the vertical wheel by steps notches (negative: up, away from the user).
static void wlk_vp_wheel(struct wl_proxy *p, int32_t steps) {
	wl_proxy_marshal_flags(p, WLK_VP_AXIS_SOURCE, NULL, 1, 0, (uint32_t)WL_POINTER_AXIS_SOURCE_WHEEL);
	wl_proxy_marshal_flags(p, WLK_VP_AXIS_DISCRETE, NULL, 1, 0, wlk_vp_now_ms(),
		(uint32_t)WL_POINTER_AXIS_VERTICAL_SCROLL, wl_fixed_from_int(15 * steps), steps);
	wl_proxy_marshal_flags(p, WLK_VP_FRAME, NULL, 1, 0);
}

#endif
