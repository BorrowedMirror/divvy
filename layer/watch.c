#define _GNU_SOURCE
#include "watch.h"

#include <dlfcn.h>
#include <errno.h>
#include <pthread.h>
#include <stddef.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/uio.h>
#include <sys/un.h>
#include <time.h>
#include <unistd.h>

#include <wayland-client.h>

#include "keys.h"
#include "scroll.h"

#define DL_MAX_SEATS 8
#define DL_MAX_OUTPUTS 8
#define DL_MAX_HOOKS 16
#define DL_RECONNECT_MS 2000
#define DL_SCAN_MS 1000
#define DL_MAX_RECENT 64
// The newest wl_keyboard and wl_pointer whose events the hook listeners cover.
#define DL_MAX_INPUT_VERSION 10

enum { KEY_ESC = 1, KEY_LEFTCTRL = 29, KEY_RIGHTCTRL = 97 };

struct seat {
	uint32_t name;
	struct wl_seat *seat;
	struct wl_keyboard *keyboard;
};

struct output {
	uint32_t name;
	struct wl_output *output;
	int32_t width, height;
	bool rotated;
};

struct window {
	uint32_t width, height;
	bool covers;
};

struct recent_event {
	uint32_t serial;
	bool taken;
};

static struct watch {
	struct wl_display *display;
	struct wl_event_queue *queue;
	struct wl_display *wrapper;
	struct wl_registry *registry;
	struct seat seats[DL_MAX_SEATS];
	struct output outputs[DL_MAX_OUTPUTS];
	int ipc;
	int64_t next_connect;
	char in[8192];
	size_t in_len;
	struct dl_keys keys;
	// libwayland's private table of the display's objects (struct wl_map's client_entries).
	const void *objects;
	int64_t next_scan;
	// The game's own keyboards carry the keys once hooked, and Divvy's chords are taken from them.
	bool hooked;
	uint8_t swallowed[DL_MAX_CODE / 8];
	// A compositor sends each keyboard event to every wl_keyboard of the game with one serial, and
	// GE-Proton's Steam overlay has one of its own on its own queue, whose copy can come late.
	struct recent_event recent[DL_MAX_RECENT];
	size_t n_recent;
	struct dl_scroll_last last_scroll;
	struct window window, sent;
	bool sent_window;
	// Where the pointer is on the game's surface (surface px), while it is on it.
	bool pointer_in;
	wl_fixed_t pointer_x, pointer_y;
	bool running;
} g = {.ipc = -1};

// A hooked object keeps calling the hook listeners after the watch stops (the layer stays
// loaded), so the game's listeners outlive the watch.
static struct hook {
	void *proxy;
	const void *game;
	uint32_t version;
	// A pointer's wheel, kept apart from any other pointer's.
	struct dl_scroll scroll;
} hooks[DL_MAX_HOOKS];

static pthread_mutex_t g_lock = PTHREAD_MUTEX_INITIALIZER;

static int64_t now_ms(void)
{
	struct timespec ts;
	clock_gettime(CLOCK_MONOTONIC, &ts);
	return (int64_t)ts.tv_sec * 1000 + ts.tv_nsec / 1000000;
}

static void ipc_close(struct watch *w)
{
	if (w->ipc < 0)
		return;
	close(w->ipc);
	w->ipc = -1;
	w->in_len = 0;
	dl_keys_clear(&w->keys);
}

static void ipc_send(struct watch *w, const char *s)
{
	size_t len = strlen(s);
	while (w->ipc >= 0 && len) {
		// Runs on the game's present: never block it, nor raise SIGPIPE in the game.
		ssize_t n = send(w->ipc, s, len, MSG_NOSIGNAL | MSG_DONTWAIT);
		if (n < 0) {
			if (errno == EINTR)
				continue;
			ipc_close(w);
			return;
		}
		s += n;
		len -= (size_t)n;
	}
}

static void emit(void *ctx, const char *verb, const char *id)
{
	struct watch *w = ctx;
	char line[DL_MAX_ID + 32];
	// Divvy places the panel by the pointer, so it goes just before the press.
	if (strcmp(verb, "press") == 0) {
		if (w->pointer_in)
			snprintf(line, sizeof(line), "pointer %d %d\n",
				wl_fixed_to_int(w->pointer_x), wl_fixed_to_int(w->pointer_y));
		else
			snprintf(line, sizeof(line), "pointer -\n");
		ipc_send(w, line);
	}
	snprintf(line, sizeof(line), "%s %s\n", verb, id);
	ipc_send(w, line);
}

static int ipc_dial(void)
{
	int fd = socket(AF_UNIX, SOCK_STREAM | SOCK_CLOEXEC | SOCK_NONBLOCK, 0);
	if (fd < 0)
		return -1;
	struct sockaddr_un addr = {.sun_family = AF_UNIX};
	// Abstract, so it is reachable from inside the Steam Runtime container. DIVVY_LAYER_SOCKET
	// keeps tests off the running Divvy's socket.
	const char *name = getenv("DIVVY_LAYER_SOCKET");
	int n = name && *name ? snprintf(addr.sun_path + 1, sizeof(addr.sun_path) - 1, "%s", name)
				: snprintf(addr.sun_path + 1, sizeof(addr.sun_path) - 1, "divvy-layer-%u", (unsigned)getuid());
	if (n < 0 || (size_t)n >= sizeof(addr.sun_path) - 1) {
		close(fd);
		return -1;
	}
	socklen_t len = (socklen_t)(offsetof(struct sockaddr_un, sun_path) + 1 + (size_t)n);
	struct ucred cred;
	socklen_t cred_len = sizeof(cred);
	// Any user can listen on an abstract name; only Divvy running as this user may see the keys.
	if (connect(fd, (struct sockaddr *)&addr, len) != 0 ||
		getsockopt(fd, SOL_SOCKET, SO_PEERCRED, &cred, &cred_len) != 0 || cred.uid != getuid()) {
		close(fd);
		return -1;
	}
	return fd;
}

static void ipc_connect(struct watch *w)
{
	int fd = ipc_dial();
	if (fd < 0)
		return;
	w->ipc = fd;
	char hello[64];
	snprintf(hello, sizeof(hello), "hello %d wayland\n", (int)getpid());
	ipc_send(w, hello);
	if (w->hooked)
		ipc_send(w, "hooked 1\n");
	w->sent_window = false;
}

static void ipc_read(struct watch *w)
{
	for (;;) {
		ssize_t n = recv(w->ipc, w->in + w->in_len, sizeof(w->in) - 1 - w->in_len, MSG_DONTWAIT);
		if (n < 0 && errno == EINTR)
			continue;
		if (n < 0 && errno == EAGAIN)
			return;
		if (n <= 0) {
			ipc_close(w);
			return;
		}
		w->in_len += (size_t)n;
		char *line = w->in, *end = w->in + w->in_len, *nl;
		while ((nl = memchr(line, '\n', (size_t)(end - line)))) {
			*nl = 0;
			if (strncmp(line, "bind", 4) == 0)
				dl_keys_bind(&w->keys, line);
			else if (strcmp(line, "ping") == 0)
				ipc_send(w, "pong\n");
			if (w->ipc < 0)
				return;
			line = nl + 1;
		}
		size_t rest = (size_t)(end - line);
		if (rest == sizeof(w->in) - 1) {
			ipc_close(w);
			return;
		}
		memmove(w->in, line, rest);
		w->in_len = rest;
	}
}

// Divvy's passive hook needs only these keys: Esc closes the price panel, Ctrl makes the wheel
// switch stash tabs.
static bool passive_key(uint32_t code) { return code == KEY_ESC || code == KEY_LEFTCTRL || code == KEY_RIGHTCTRL; }

static void report_key(struct watch *w, uint32_t code, bool pressed)
{
	char line[32];
	snprintf(line, sizeof(line), "input key %u %d\n", code, pressed);
	ipc_send(w, line);
}

// follow_key tracks a key of the focused game and reports whether its press started a chord.
static bool follow_key(struct watch *w, uint32_t code, bool pressed)
{
	if (passive_key(code) && dl_keys_down(&w->keys, code) != pressed)
		report_key(w, code, pressed);
	return dl_keys_key(&w->keys, code, pressed);
}

static void follow_enter(struct watch *w, struct wl_array *keys)
{
	dl_keys_enter(&w->keys, keys->data, keys->size / sizeof(uint32_t));
	for (uint32_t *k = keys->data; (char *)k < (char *)keys->data + keys->size; k++)
		if (passive_key(*k) && dl_keys_down(&w->keys, *k))
			report_key(w, *k, true);
	emit(w, "focus", "1");
}

static void follow_leave(struct watch *w)
{
	static const uint32_t passive[] = {KEY_ESC, KEY_LEFTCTRL, KEY_RIGHTCTRL};
	for (size_t i = 0; i < sizeof(passive) / sizeof(passive[0]); i++)
		if (dl_keys_down(&w->keys, passive[i]))
			report_key(w, passive[i], false);
	dl_keys_leave(&w->keys);
	emit(w, "focus", "0");
}

static void keyboard_keymap(void *data, struct wl_keyboard *kb, uint32_t format, int32_t fd, uint32_t size)
{
	(void)data, (void)kb, (void)format, (void)size;
	close(fd);
}

static void keyboard_enter(void *data, struct wl_keyboard *kb, uint32_t serial, struct wl_surface *surface,
				struct wl_array *keys)
{
	(void)kb, (void)serial, (void)surface;
	struct watch *w = data;
	if (!w->hooked)
		follow_enter(w, keys);
}

static void keyboard_leave(void *data, struct wl_keyboard *kb, uint32_t serial, struct wl_surface *surface)
{
	(void)kb, (void)serial, (void)surface;
	struct watch *w = data;
	if (!w->hooked)
		follow_leave(w);
}

static void keyboard_key(void *data, struct wl_keyboard *kb, uint32_t serial, uint32_t time, uint32_t key,
				uint32_t state)
{
	(void)kb, (void)serial, (void)time;
	struct watch *w = data;
	if (!w->hooked)
		follow_key(w, key, state == WL_KEYBOARD_KEY_STATE_PRESSED);
}

static void keyboard_modifiers(void *data, struct wl_keyboard *kb, uint32_t serial, uint32_t depressed,
				uint32_t latched, uint32_t locked, uint32_t group)
{
	(void)data, (void)kb, (void)serial, (void)depressed, (void)latched, (void)locked, (void)group;
}

static void keyboard_repeat_info(void *data, struct wl_keyboard *kb, int32_t rate, int32_t delay)
{
	(void)data, (void)kb, (void)rate, (void)delay;
}

static const struct wl_keyboard_listener keyboard_listener = {
	.keymap = keyboard_keymap,
	.enter = keyboard_enter,
	.leave = keyboard_leave,
	.key = keyboard_key,
	.modifiers = keyboard_modifiers,
	.repeat_info = keyboard_repeat_info,
};

// Reads memory that may have been freed by another thread since: a fault is an error, not a crash.
static bool peek(const void *addr, void *out, size_t len)
{
	struct iovec local = {out, len}, remote = {(void *)addr, len};
	return process_vm_readv(getpid(), &local, 1, &remote, 1, 0) == (ssize_t)len;
}

struct raw_array {
	size_t size, alloc;
	uintptr_t *data;
};

// libwayland keeps no public way to list a display's objects. Its object map starts with the
// client entries, where id 0 is empty and id 1 is the display itself.
static const void *find_objects(struct wl_display *display)
{
	for (size_t off = 0; off < 512; off += sizeof(void *)) {
		struct raw_array a;
		uintptr_t first[2];
		if (!peek((const char *)display + off, &a, sizeof(a)))
			return NULL;
		if (!a.data || a.size < sizeof(first) || a.size > a.alloc || a.size % sizeof(uintptr_t) ||
			a.alloc > (1u << 24) || !peek(a.data, first, sizeof(first)))
			continue;
		if (first[0] == 0 && first[1] == (uintptr_t)display)
			return (const char *)display + off;
	}
	return NULL;
}

// seen marks the hooks whose proxy the current scan found alive.
static bool seen[DL_MAX_HOOKS];

// The hook listeners look slots up on the game's thread while a scan frees them on another.
static struct hook *hook_of(const void *proxy)
{
	for (size_t i = 0; i < DL_MAX_HOOKS; i++)
		if (__atomic_load_n(&hooks[i].proxy, __ATOMIC_ACQUIRE) == proxy)
			return &hooks[i];
	return NULL;
}

static bool own_keyboard(const struct watch *w, const void *kb)
{
	for (size_t i = 0; i < DL_MAX_SEATS; i++)
		if (w->seats[i].keyboard && (const void *)w->seats[i].keyboard == kb)
			return true;
	return false;
}

static const struct wl_keyboard_listener keyboard_hook;
static const struct wl_pointer_listener pointer_hook;

// A wl_proxy starts with its wl_object: the interface, then the listener.
static const void **listener_slot(void *proxy) { return (const void **)proxy + 1; }

// An app may carry its own copy of the core protocol's interfaces, so they are told apart by
// name.
static bool is_named(const struct wl_interface *interface, const struct wl_interface *want)
{
	if (interface == want)
		return true;
	const char *name;
	char got[32];
	size_t len = strlen(want->name) + 1;
	return interface && len <= sizeof(got) && peek(&interface->name, &name, sizeof(name)) && name &&
		peek(name, got, len) && memcmp(got, want->name, len) == 0;
}

typedef void (*object_fn)(struct watch *w, void *proxy, const void *listener, const void *ours);

// each_input calls fn on every live wl_keyboard and wl_pointer of the game's connection, with
// its listener and the hook listener for its interface.
static void each_input(struct watch *w, object_fn fn)
{
	struct raw_array a;
	if (!w->objects || !peek(w->objects, &a, sizeof(a)) || a.size > (1u << 20))
		return;
	uintptr_t *entries = malloc(a.size);
	if (!entries)
		return;
	size_t n = peek(a.data, entries, a.size) ? a.size / sizeof(uintptr_t) : 0;
	for (size_t id = 2; id < n; id++) {
		uintptr_t e = entries[id];
		// Bit 0 marks a free entry, bit 1 a destroyed proxy (a zombie).
		if (!e || e & 3)
			continue;
		void *proxy = (void *)(e & ~(uintptr_t)3);
		const void *object[2];
		if (!peek(proxy, object, sizeof(object)) || !object[1])
			continue;
		if (is_named(object[0], &wl_keyboard_interface) && !own_keyboard(w, proxy))
			fn(w, proxy, object[1], &keyboard_hook);
		else if (is_named(object[0], &wl_pointer_interface))
			fn(w, proxy, object[1], &pointer_hook);
	}
	free(entries);
}

static void hook(struct watch *w, void *proxy, const void *listener, const void *ours)
{
	struct hook *h = hook_of(proxy);
	if (listener != ours) {
		bool taken = !h;
		if (taken)
			h = hook_of(NULL);
		if (!h || wl_proxy_get_version(proxy) > DL_MAX_INPUT_VERSION)
			return;
		h->game = listener;
		h->version = wl_proxy_get_version(proxy);
		dl_scroll_reset(&h->scroll);
		__atomic_store_n(&h->proxy, proxy, __ATOMIC_RELEASE);
		// The game may have destroyed the proxy since the map was read: swap only the listener
		// read then, which a freed proxy no longer holds.
		const void *expected = listener;
		if (!__atomic_compare_exchange_n(listener_slot(proxy), &expected, ours, false,
			__ATOMIC_ACQ_REL, __ATOMIC_ACQUIRE)) {
			if (taken)
				__atomic_store_n(&h->proxy, NULL, __ATOMIC_RELEASE);
			return;
		}
	} else if (!h) {
		return;
	}
	seen[h - hooks] = true;
	if (ours == &keyboard_hook)
		w->hooked = true;
}

static void unhook(struct watch *w, void *proxy, const void *listener, const void *ours)
{
	(void)w;
	struct hook *h = hook_of(proxy);
	if (listener == ours && h) {
		const void *expected = ours;
		__atomic_compare_exchange_n(listener_slot(proxy), &expected, h->game, false,
			__ATOMIC_ACQ_REL, __ATOMIC_ACQUIRE);
	}
}

static void hook_inputs(struct watch *w)
{
	if (!w->objects) {
		w->objects = find_objects(w->display);
		if (!w->objects)
			return;
		// The game's input objects call into this library from now on: never unload it.
		Dl_info info;
		if (!dladdr(&keyboard_hook, &info) || !dlopen(info.dli_fname, RTLD_NOW | RTLD_NOLOAD | RTLD_NODELETE)) {
			w->objects = NULL;
			return;
		}
	}
	bool was = w->hooked;
	w->hooked = false;
	memset(seen, 0, sizeof(seen));
	each_input(w, hook);
	// A proxy gone from the map gets no more events: its slot is free for another.
	for (size_t i = 0; i < DL_MAX_HOOKS; i++)
		if (!seen[i])
			__atomic_store_n(&hooks[i].proxy, NULL, __ATOMIC_RELEASE);
	if (w->hooked != was)
		emit(w, "hooked", w->hooked ? "1" : "0");
}

static bool is_swallowed(const struct watch *w, uint32_t code)
{
	return code < DL_MAX_CODE && (w->swallowed[code / 8] >> (code % 8)) & 1;
}

static void set_swallowed(struct watch *w, uint32_t code, bool on)
{
	if (code >= DL_MAX_CODE)
		return;
	if (on)
		w->swallowed[code / 8] |= 1u << (code % 8);
	else
		w->swallowed[code / 8] &= ~(1u << (code % 8));
}

static const struct recent_event *find_recent(const struct watch *w, uint32_t serial)
{
	for (size_t i = 0; i < DL_MAX_RECENT && i < w->n_recent; i++)
		if (w->recent[i].serial == serial)
			return &w->recent[i];
	return NULL;
}

static void add_recent(struct watch *w, uint32_t serial, bool taken)
{
	w->recent[w->n_recent++ % DL_MAX_RECENT] = (struct recent_event){serial, taken};
}

// take_key follows a key of the game's keyboard and reports whether to keep it from the game: a
// press that starts one of Divvy's chords, and what follows it until its release.
static bool take_key(struct watch *w, uint32_t key, uint32_t state)
{
	if (!w->running)
		return false;
	bool taken = is_swallowed(w, key);
	switch (state) {
	case WL_KEYBOARD_KEY_STATE_PRESSED:
		if (follow_key(w, key, true))
			taken = true;
		set_swallowed(w, key, taken);
		return taken;
	case WL_KEYBOARD_KEY_STATE_RELEASED:
		follow_key(w, key, false);
		set_swallowed(w, key, false);
		return taken;
	}
	// Repeats (wl_keyboard 10) of a key the game never saw pressed.
	return taken;
}

#define GAME(type, proxy) ((const struct type *)hook_of(proxy)->game)

static void hook_keymap(void *data, struct wl_keyboard *kb, uint32_t format, int32_t fd, uint32_t size)
{
	struct hook *h = hook_of(kb);
	if (h && GAME(wl_keyboard_listener, kb)->keymap)
		GAME(wl_keyboard_listener, kb)->keymap(data, kb, format, fd, size);
	else
		close(fd);
}

static void hook_enter(void *data, struct wl_keyboard *kb, uint32_t serial, struct wl_surface *surface,
			struct wl_array *keys)
{
	pthread_mutex_lock(&g_lock);
	if (g.running && !find_recent(&g, serial)) {
		add_recent(&g, serial, false);
		memset(g.swallowed, 0, sizeof(g.swallowed));
		follow_enter(&g, keys);
	}
	pthread_mutex_unlock(&g_lock);
	if (hook_of(kb) && GAME(wl_keyboard_listener, kb)->enter)
		GAME(wl_keyboard_listener, kb)->enter(data, kb, serial, surface, keys);
}

static void hook_leave(void *data, struct wl_keyboard *kb, uint32_t serial, struct wl_surface *surface)
{
	pthread_mutex_lock(&g_lock);
	if (g.running && !find_recent(&g, serial)) {
		add_recent(&g, serial, false);
		memset(g.swallowed, 0, sizeof(g.swallowed));
		follow_leave(&g);
	}
	pthread_mutex_unlock(&g_lock);
	if (hook_of(kb) && GAME(wl_keyboard_listener, kb)->leave)
		GAME(wl_keyboard_listener, kb)->leave(data, kb, serial, surface);
}

static void hook_key(void *data, struct wl_keyboard *kb, uint32_t serial, uint32_t time, uint32_t key,
			uint32_t state)
{
	pthread_mutex_lock(&g_lock);
	const struct recent_event *copy = find_recent(&g, serial);
	bool taken = copy ? copy->taken : take_key(&g, key, state);
	if (!copy)
		add_recent(&g, serial, taken);
	pthread_mutex_unlock(&g_lock);
	if (!taken && hook_of(kb) && GAME(wl_keyboard_listener, kb)->key)
		GAME(wl_keyboard_listener, kb)->key(data, kb, serial, time, key, state);
}

static void hook_modifiers(void *data, struct wl_keyboard *kb, uint32_t serial, uint32_t depressed,
			uint32_t latched, uint32_t locked, uint32_t group)
{
	if (hook_of(kb) && GAME(wl_keyboard_listener, kb)->modifiers)
		GAME(wl_keyboard_listener, kb)->modifiers(data, kb, serial, depressed, latched, locked, group);
}

static void hook_repeat_info(void *data, struct wl_keyboard *kb, int32_t rate, int32_t delay)
{
	if (hook_of(kb) && GAME(wl_keyboard_listener, kb)->repeat_info)
		GAME(wl_keyboard_listener, kb)->repeat_info(data, kb, rate, delay);
}

static const struct wl_keyboard_listener keyboard_hook = {
	.keymap = hook_keymap,
	.enter = hook_enter,
	.leave = hook_leave,
	.key = hook_key,
	.modifiers = hook_modifiers,
	.repeat_info = hook_repeat_info,
};

// end_scroll reports a frame's wheel steps while Ctrl is down (up positive, as on X11), once
// for a notch that reaches more than one of the game's pointers.
static void end_scroll(struct watch *w, struct hook *h)
{
	uint32_t time = h->scroll.time;
	int32_t steps = dl_scroll_frame(&h->scroll);
	if (!steps || !dl_scroll_once(&w->last_scroll, h, time) || !(dl_keys_mods(&w->keys) & DL_MOD_CTRL))
		return;
	char line[32];
	snprintf(line, sizeof(line), "input wheel %d\n", -steps);
	ipc_send(w, line);
}

static void hook_pointer_enter(void *data, struct wl_pointer *p, uint32_t serial, struct wl_surface *surface,
				wl_fixed_t x, wl_fixed_t y)
{
	pthread_mutex_lock(&g_lock);
	g.pointer_in = true;
	g.pointer_x = x, g.pointer_y = y;
	pthread_mutex_unlock(&g_lock);
	if (hook_of(p) && GAME(wl_pointer_listener, p)->enter)
		GAME(wl_pointer_listener, p)->enter(data, p, serial, surface, x, y);
}

static void hook_pointer_leave(void *data, struct wl_pointer *p, uint32_t serial, struct wl_surface *surface)
{
	struct hook *h = hook_of(p);
	pthread_mutex_lock(&g_lock);
	if (h)
		dl_scroll_reset(&h->scroll);
	g.pointer_in = false;
	pthread_mutex_unlock(&g_lock);
	if (h && GAME(wl_pointer_listener, p)->leave)
		GAME(wl_pointer_listener, p)->leave(data, p, serial, surface);
}

static void hook_motion(void *data, struct wl_pointer *p, uint32_t time, wl_fixed_t x, wl_fixed_t y)
{
	// Motion comes only while the pointer is on the game: the hook may come after its enter.
	pthread_mutex_lock(&g_lock);
	g.pointer_in = true;
	g.pointer_x = x, g.pointer_y = y;
	pthread_mutex_unlock(&g_lock);
	if (hook_of(p) && GAME(wl_pointer_listener, p)->motion)
		GAME(wl_pointer_listener, p)->motion(data, p, time, x, y);
}

static void hook_button(void *data, struct wl_pointer *p, uint32_t serial, uint32_t time, uint32_t button,
			uint32_t state)
{
	if (hook_of(p) && GAME(wl_pointer_listener, p)->button)
		GAME(wl_pointer_listener, p)->button(data, p, serial, time, button, state);
}

static void hook_axis(void *data, struct wl_pointer *p, uint32_t time, uint32_t axis, wl_fixed_t value)
{
	struct hook *h = hook_of(p);
	pthread_mutex_lock(&g_lock);
	if (h && g.running && axis == WL_POINTER_AXIS_VERTICAL_SCROLL) {
		dl_scroll_value(&h->scroll, value, time);
		// Before wl_pointer 5 there are no frames: each axis event stands alone.
		if (h->version < WL_POINTER_FRAME_SINCE_VERSION)
			end_scroll(&g, h);
	}
	pthread_mutex_unlock(&g_lock);
	if (h && GAME(wl_pointer_listener, p)->axis)
		GAME(wl_pointer_listener, p)->axis(data, p, time, axis, value);
}

static void hook_frame(void *data, struct wl_pointer *p)
{
	struct hook *h = hook_of(p);
	pthread_mutex_lock(&g_lock);
	if (h && g.running)
		end_scroll(&g, h);
	pthread_mutex_unlock(&g_lock);
	if (h && GAME(wl_pointer_listener, p)->frame)
		GAME(wl_pointer_listener, p)->frame(data, p);
}

static void hook_axis_source(void *data, struct wl_pointer *p, uint32_t source)
{
	if (hook_of(p) && GAME(wl_pointer_listener, p)->axis_source)
		GAME(wl_pointer_listener, p)->axis_source(data, p, source);
}

static void hook_axis_stop(void *data, struct wl_pointer *p, uint32_t time, uint32_t axis)
{
	if (hook_of(p) && GAME(wl_pointer_listener, p)->axis_stop)
		GAME(wl_pointer_listener, p)->axis_stop(data, p, time, axis);
}

static void hook_axis_discrete(void *data, struct wl_pointer *p, uint32_t axis, int32_t discrete)
{
	struct hook *h = hook_of(p);
	pthread_mutex_lock(&g_lock);
	if (h && axis == WL_POINTER_AXIS_VERTICAL_SCROLL)
		dl_scroll_discrete(&h->scroll, discrete);
	pthread_mutex_unlock(&g_lock);
	if (h && GAME(wl_pointer_listener, p)->axis_discrete)
		GAME(wl_pointer_listener, p)->axis_discrete(data, p, axis, discrete);
}

static void hook_axis_value120(void *data, struct wl_pointer *p, uint32_t axis, int32_t value120)
{
	struct hook *h = hook_of(p);
	pthread_mutex_lock(&g_lock);
	if (h && axis == WL_POINTER_AXIS_VERTICAL_SCROLL)
		dl_scroll_value120(&h->scroll, value120);
	pthread_mutex_unlock(&g_lock);
	if (h && GAME(wl_pointer_listener, p)->axis_value120)
		GAME(wl_pointer_listener, p)->axis_value120(data, p, axis, value120);
}

static void hook_axis_relative_direction(void *data, struct wl_pointer *p, uint32_t axis, uint32_t direction)
{
	if (hook_of(p) && GAME(wl_pointer_listener, p)->axis_relative_direction)
		GAME(wl_pointer_listener, p)->axis_relative_direction(data, p, axis, direction);
}

static const struct wl_pointer_listener pointer_hook = {
	.enter = hook_pointer_enter,
	.leave = hook_pointer_leave,
	.motion = hook_motion,
	.button = hook_button,
	.axis = hook_axis,
	.frame = hook_frame,
	.axis_source = hook_axis_source,
	.axis_stop = hook_axis_stop,
	.axis_discrete = hook_axis_discrete,
	.axis_value120 = hook_axis_value120,
	.axis_relative_direction = hook_axis_relative_direction,
};

static void release_keyboard(struct seat *s)
{
	if (!s->keyboard)
		return;
	if (wl_keyboard_get_version(s->keyboard) >= WL_KEYBOARD_RELEASE_SINCE_VERSION)
		wl_keyboard_release(s->keyboard);
	else
		wl_keyboard_destroy(s->keyboard);
	s->keyboard = NULL;
	// Hooked, the game's own keyboards carry the keys, not this one.
	if (!g.hooked)
		follow_leave(&g);
}

static void seat_capabilities(void *data, struct wl_seat *wl_seat, uint32_t caps)
{
	struct seat *s = data;
	bool keyboard = caps & WL_SEAT_CAPABILITY_KEYBOARD;
	if (keyboard && !s->keyboard) {
		s->keyboard = wl_seat_get_keyboard(wl_seat);
		wl_keyboard_add_listener(s->keyboard, &keyboard_listener, &g);
	} else if (!keyboard) {
		release_keyboard(s);
	}
}

static void seat_name(void *data, struct wl_seat *wl_seat, const char *name)
{
	(void)data, (void)wl_seat, (void)name;
}

static const struct wl_seat_listener seat_listener = {
	.capabilities = seat_capabilities,
	.name = seat_name,
};

static void remove_seat(struct seat *s)
{
	release_keyboard(s);
	wl_seat_destroy(s->seat);
	*s = (struct seat){0};
}

static void output_geometry(void *data, struct wl_output *output, int32_t x, int32_t y, int32_t mm_width,
				int32_t mm_height, int32_t subpixel, const char *make, const char *model, int32_t transform)
{
	(void)output, (void)x, (void)y, (void)mm_width, (void)mm_height, (void)subpixel, (void)make, (void)model;
	struct output *o = data;
	o->rotated = transform % 2 == 1;
}

static void output_mode(void *data, struct wl_output *output, uint32_t flags, int32_t width, int32_t height,
			int32_t refresh)
{
	(void)output, (void)refresh;
	struct output *o = data;
	if (flags & WL_OUTPUT_MODE_CURRENT) {
		o->width = width;
		o->height = height;
	}
}

static void output_done(void *data, struct wl_output *output) { (void)data, (void)output; }

static void output_scale(void *data, struct wl_output *output, int32_t factor)
{
	(void)data, (void)output, (void)factor;
}

static const struct wl_output_listener output_listener = {
	.geometry = output_geometry,
	.mode = output_mode,
	.done = output_done,
	.scale = output_scale,
};

static void registry_global(void *data, struct wl_registry *registry, uint32_t name, const char *interface,
				uint32_t version)
{
	struct watch *w = data;
	if (strcmp(interface, wl_seat_interface.name) == 0) {
		for (size_t i = 0; i < DL_MAX_SEATS; i++) {
			struct seat *s = &w->seats[i];
			if (s->seat)
				continue;
			s->name = name;
			s->seat = wl_registry_bind(registry, name, &wl_seat_interface, version < 4 ? version : 4);
			wl_seat_add_listener(s->seat, &seat_listener, s);
			return;
		}
	} else if (strcmp(interface, wl_output_interface.name) == 0) {
		for (size_t i = 0; i < DL_MAX_OUTPUTS; i++) {
			struct output *o = &w->outputs[i];
			if (o->output)
				continue;
			o->name = name;
			o->output = wl_registry_bind(registry, name, &wl_output_interface, version < 2 ? version : 2);
			wl_output_add_listener(o->output, &output_listener, o);
			return;
		}
	}
}

static void remove_output(struct output *o)
{
	if (wl_output_get_version(o->output) >= WL_OUTPUT_RELEASE_SINCE_VERSION)
		wl_output_release(o->output);
	else
		wl_output_destroy(o->output);
	*o = (struct output){0};
}

static void registry_global_remove(void *data, struct wl_registry *registry, uint32_t name)
{
	(void)registry;
	struct watch *w = data;
	for (size_t i = 0; i < DL_MAX_SEATS; i++)
		if (w->seats[i].seat && w->seats[i].name == name)
			remove_seat(&w->seats[i]);
	for (size_t i = 0; i < DL_MAX_OUTPUTS; i++)
		if (w->outputs[i].output && w->outputs[i].name == name)
			remove_output(&w->outputs[i]);
}

static const struct wl_registry_listener registry_listener = {
	.global = registry_global,
	.global_remove = registry_global_remove,
};

// The game covers a monitor when its swapchain is that monitor's size: fullscreen, or a
// borderless window as large.
static bool covers_an_output(const struct watch *w)
{
	for (size_t i = 0; i < DL_MAX_OUTPUTS; i++) {
		const struct output *o = &w->outputs[i];
		if (!o->output || o->width <= 0 || o->height <= 0)
			continue;
		uint32_t ow = (uint32_t)(o->rotated ? o->height : o->width);
		uint32_t oh = (uint32_t)(o->rotated ? o->width : o->height);
		if (w->window.width == ow && w->window.height == oh)
			return true;
	}
	return false;
}

static void report_window(struct watch *w)
{
	if (w->ipc < 0 || !w->window.width)
		return;
	w->window.covers = covers_an_output(w);
	if (w->sent_window && memcmp(&w->window, &w->sent, sizeof(w->window)) == 0)
		return;
	char line[64];
	snprintf(line, sizeof(line), "window %u %u %d\n", w->window.width, w->window.height, w->window.covers);
	ipc_send(w, line);
	w->sent = w->window;
	w->sent_window = true;
}

static void teardown(struct watch *w)
{
	each_input(w, unhook);
	ipc_close(w);
	for (size_t i = 0; i < DL_MAX_SEATS; i++)
		if (w->seats[i].seat)
			remove_seat(&w->seats[i]);
	for (size_t i = 0; i < DL_MAX_OUTPUTS; i++)
		if (w->outputs[i].output)
			remove_output(&w->outputs[i]);
	if (w->registry)
		wl_registry_destroy(w->registry);
	if (w->wrapper)
		wl_proxy_wrapper_destroy(w->wrapper);
	if (w->queue)
		wl_event_queue_destroy(w->queue);
	*w = (struct watch){.ipc = -1};
}

bool dl_watch_start(struct wl_display *display)
{
	pthread_mutex_lock(&g_lock);
	if (g.running) {
		pthread_mutex_unlock(&g_lock);
		return false;
	}
	g.display = display;
	dl_keys_init(&g.keys, emit, &g);
	g.queue = wl_display_create_queue(display);
	g.wrapper = wl_proxy_create_wrapper(display);
	if (!g.queue || !g.wrapper) {
		teardown(&g);
		pthread_mutex_unlock(&g_lock);
		return false;
	}
	wl_proxy_set_queue((struct wl_proxy *)g.wrapper, g.queue);
	g.registry = wl_display_get_registry(g.wrapper);
	wl_registry_add_listener(g.registry, &registry_listener, &g);
	wl_display_flush(display);
	g.running = true;
	pthread_mutex_unlock(&g_lock);
	return true;
}

// A game drawing through X11 only tells Divvy so, which then runs in X11 mode for it.
static struct {
	bool on;
	int fd;
	int64_t next_connect;
} x11 = {.fd = -1};

void dl_watch_x11(void)
{
	pthread_mutex_lock(&g_lock);
	x11.on = true;
	pthread_mutex_unlock(&g_lock);
}

static void pump_x11(void)
{
	if (x11.fd >= 0) {
		char buf[512];
		ssize_t n;
		while ((n = recv(x11.fd, buf, sizeof(buf), MSG_DONTWAIT)) > 0)
			;
		if (n == 0 || (errno != EAGAIN && errno != EWOULDBLOCK && errno != EINTR)) {
			close(x11.fd);
			x11.fd = -1;
		}
	}
	if (x11.fd >= 0 || now_ms() < x11.next_connect)
		return;
	x11.next_connect = now_ms() + DL_RECONNECT_MS;
	x11.fd = ipc_dial();
	if (x11.fd < 0)
		return;
	char hello[64];
	int len = snprintf(hello, sizeof(hello), "hello %d x11\n", (int)getpid());
	if (send(x11.fd, hello, (size_t)len, MSG_NOSIGNAL | MSG_DONTWAIT) != len) {
		close(x11.fd);
		x11.fd = -1;
	}
}

void dl_watch_pump(void)
{
	// Another thread presenting now pumps for this one.
	if (pthread_mutex_trylock(&g_lock) != 0)
		return;
	if (!g.running && x11.on)
		pump_x11();
	if (g.running) {
		if (g.ipc < 0 && now_ms() >= g.next_connect) {
			ipc_connect(&g);
			g.next_connect = now_ms() + DL_RECONNECT_MS;
		}
		// Bindings first: keys pressed after Divvy sent them must match them.
		if (g.ipc >= 0)
			ipc_read(&g);
		if (now_ms() >= g.next_scan) {
			hook_inputs(&g);
			g.next_scan = now_ms() + DL_SCAN_MS;
		}
		// The game's own reads put our events on our queue; reading the socket here could
		// block the game's reader (libwayland makes every prepared reader wait for the others).
		wl_display_dispatch_queue_pending(g.display, g.queue);
		wl_display_flush(g.display);
		report_window(&g);
	}
	pthread_mutex_unlock(&g_lock);
}

void dl_watch_extent(uint32_t width, uint32_t height)
{
	pthread_mutex_lock(&g_lock);
	if (g.running) {
		g.window.width = width;
		g.window.height = height;
	}
	pthread_mutex_unlock(&g_lock);
}

void dl_watch_stop(void)
{
	pthread_mutex_lock(&g_lock);
	if (g.running)
		teardown(&g);
	pthread_mutex_unlock(&g_lock);
}

// The loader unloads the layer with its instance unless the game's input objects pinned it.
__attribute__((destructor)) static void dl_watch_unload(void)
{
	if (x11.fd >= 0)
		close(x11.fd);
}
