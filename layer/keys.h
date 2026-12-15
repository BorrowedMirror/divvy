#ifndef DIVVY_LAYER_KEYS_H
#define DIVVY_LAYER_KEYS_H

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

enum {
	DL_MOD_CTRL = 1,
	DL_MOD_SHIFT = 2,
	DL_MOD_ALT = 4,
	DL_MOD_META = 8,
};

#define DL_MAX_BINDINGS 64
#define DL_MAX_ID 48
#define DL_MAX_CODE 768

struct dl_binding {
	char id[DL_MAX_ID];
	unsigned mods;
	uint32_t code;
	bool held;
};

typedef void (*dl_emit_fn)(void *ctx, const char *verb, const char *id);

// Chord matching on evdev keycodes, the physical keys Divvy's chords name (W3C codes).
struct dl_keys {
	uint8_t down[DL_MAX_CODE / 8];
	struct dl_binding bindings[DL_MAX_BINDINGS];
	size_t n;
	dl_emit_fn emit;
	void *ctx;
};

void dl_keys_init(struct dl_keys *k, dl_emit_fn emit, void *ctx);
void dl_keys_enter(struct dl_keys *k, const uint32_t *codes, size_t n);
void dl_keys_leave(struct dl_keys *k);
bool dl_keys_down(const struct dl_keys *k, uint32_t code);
unsigned dl_keys_mods(const struct dl_keys *k);
// dl_keys_key reports whether the press started one of the chords.
bool dl_keys_key(struct dl_keys *k, uint32_t code, bool pressed);
// line is "bind" then " id:mods:code" for each binding; it replaces every binding, releasing
// the held ones. Returns false, keeping no bindings, when the line is malformed.
bool dl_keys_bind(struct dl_keys *k, const char *line);
void dl_keys_clear(struct dl_keys *k);

#endif
