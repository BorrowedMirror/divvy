#include "keys.h"

#include <stdlib.h>
#include <string.h>

static bool is_down(const struct dl_keys *k, uint32_t code)
{
	return code < DL_MAX_CODE && (k->down[code / 8] >> (code % 8)) & 1;
}

static void set_down(struct dl_keys *k, uint32_t code, bool down)
{
	if (code >= DL_MAX_CODE)
		return;
	if (down)
		k->down[code / 8] |= 1u << (code % 8);
	else
		k->down[code / 8] &= ~(1u << (code % 8));
}

static unsigned modifier_of(uint32_t code)
{
	// Right Alt is left out: on most layouts it is AltGr, not Alt.
	switch (code) {
	case 29: case 97: return DL_MOD_CTRL;
	case 42: case 54: return DL_MOD_SHIFT;
	case 56: return DL_MOD_ALT;
	case 125: case 126: return DL_MOD_META;
	}
	return 0;
}

static unsigned held_mods(const struct dl_keys *k)
{
	static const uint32_t codes[] = {29, 97, 42, 54, 56, 125, 126};
	unsigned mods = 0;
	for (size_t i = 0; i < sizeof(codes) / sizeof(codes[0]); i++)
		if (is_down(k, codes[i]))
			mods |= modifier_of(codes[i]);
	return mods;
}

static void release_held(struct dl_keys *k)
{
	for (size_t i = 0; i < k->n; i++) {
		if (k->bindings[i].held) {
			k->bindings[i].held = false;
			k->emit(k->ctx, "release", k->bindings[i].id);
		}
	}
}

bool dl_keys_down(const struct dl_keys *k, uint32_t code) { return is_down(k, code); }

unsigned dl_keys_mods(const struct dl_keys *k) { return held_mods(k); }

void dl_keys_init(struct dl_keys *k, dl_emit_fn emit, void *ctx)
{
	memset(k, 0, sizeof(*k));
	k->emit = emit;
	k->ctx = ctx;
}

void dl_keys_enter(struct dl_keys *k, const uint32_t *codes, size_t n)
{
	memset(k->down, 0, sizeof(k->down));
	// Only the modifiers count: a key already down when focus arrives was pressed elsewhere.
	for (size_t i = 0; i < n; i++)
		if (modifier_of(codes[i]))
			set_down(k, codes[i], true);
}

void dl_keys_leave(struct dl_keys *k)
{
	memset(k->down, 0, sizeof(k->down));
	release_held(k);
}

bool dl_keys_key(struct dl_keys *k, uint32_t code, bool pressed)
{
	set_down(k, code, pressed);
	if (modifier_of(code))
		return false;
	bool started = false;
	unsigned mods = held_mods(k);
	for (size_t i = 0; i < k->n; i++) {
		struct dl_binding *b = &k->bindings[i];
		if (b->code != code)
			continue;
		if (pressed && !b->held && b->mods == mods) {
			b->held = true;
			started = true;
			k->emit(k->ctx, "press", b->id);
		} else if (!pressed && b->held) {
			b->held = false;
			k->emit(k->ctx, "release", b->id);
		}
	}
	return started;
}

void dl_keys_clear(struct dl_keys *k)
{
	release_held(k);
	k->n = 0;
}

static bool parse_binding(const char *s, size_t len, struct dl_binding *b)
{
	const char *c1 = memchr(s, ':', len);
	if (!c1 || c1 == s || (size_t)(c1 - s) >= DL_MAX_ID)
		return false;
	const char *rest = c1 + 1;
	size_t rest_len = len - (size_t)(rest - s);
	const char *c2 = memchr(rest, ':', rest_len);
	if (!c2)
		return false;
	char num[16];
	size_t mods_len = (size_t)(c2 - rest), code_len = rest_len - mods_len - 1;
	if (mods_len == 0 || mods_len >= sizeof(num) || code_len == 0 || code_len >= sizeof(num))
		return false;
	char *end;
	memcpy(num, rest, mods_len);
	num[mods_len] = 0;
	unsigned long mods = strtoul(num, &end, 10);
	if (*end || mods > 15)
		return false;
	memcpy(num, c2 + 1, code_len);
	num[code_len] = 0;
	unsigned long code = strtoul(num, &end, 10);
	if (*end || code == 0 || code >= DL_MAX_CODE)
		return false;
	memset(b, 0, sizeof(*b));
	memcpy(b->id, s, (size_t)(c1 - s));
	b->mods = (unsigned)mods;
	b->code = (uint32_t)code;
	return true;
}

bool dl_keys_bind(struct dl_keys *k, const char *line)
{
	dl_keys_clear(k);
	if (strncmp(line, "bind", 4) != 0 || (line[4] != 0 && line[4] != ' '))
		return false;
	struct dl_binding parsed[DL_MAX_BINDINGS];
	size_t n = 0;
	const char *p = line + 4;
	while (*p) {
		while (*p == ' ')
			p++;
		if (!*p)
			break;
		const char *end = strchr(p, ' ');
		size_t len = end ? (size_t)(end - p) : strlen(p);
		if (n == DL_MAX_BINDINGS || !parse_binding(p, len, &parsed[n]))
			return false;
		n++;
		p += len;
	}
	memcpy(k->bindings, parsed, n * sizeof(parsed[0]));
	k->n = n;
	return true;
}
