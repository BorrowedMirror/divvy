#include "keys.h"

#include <stdio.h>
#include <string.h>

enum { KEY_LEFTCTRL = 29, KEY_LEFTSHIFT = 42, KEY_LEFTALT = 56, KEY_RIGHTALT = 100, KEY_D = 32, KEY_F5 = 63 };

static char got[512];
static int failures;

static void record(void *ctx, const char *verb, const char *id)
{
	(void)ctx;
	size_t len = strlen(got);
	snprintf(got + len, sizeof(got) - len, "%s%s %s", len ? "," : "", verb, id);
}

static void expect(const char *name, const char *want)
{
	if (strcmp(got, want) != 0) {
		fprintf(stderr, "FAIL %s: got \"%s\", want \"%s\"\n", name, got, want);
		failures++;
	}
	got[0] = 0;
}

static struct dl_keys bound(const char *line)
{
	struct dl_keys k;
	dl_keys_init(&k, record, NULL);
	if (!dl_keys_bind(&k, line)) {
		fprintf(stderr, "FAIL bind %s\n", line);
		failures++;
	}
	return k;
}

int main(void)
{
	struct dl_keys k = bound("bind price-check:1:32 price-check-pinned:5:32 chat-1:0:63");

	dl_keys_key(&k, KEY_LEFTCTRL, true);
	dl_keys_key(&k, KEY_D, true);
	dl_keys_key(&k, KEY_D, false);
	dl_keys_key(&k, KEY_LEFTCTRL, false);
	expect("CtrlD", "press price-check,release price-check");

	dl_keys_key(&k, KEY_LEFTCTRL, true);
	dl_keys_key(&k, KEY_LEFTALT, true);
	dl_keys_key(&k, KEY_D, true);
	dl_keys_key(&k, KEY_D, false);
	dl_keys_key(&k, KEY_LEFTALT, false);
	dl_keys_key(&k, KEY_LEFTCTRL, false);
	expect("CtrlAltDIsOnlyThePinnedChord", "press price-check-pinned,release price-check-pinned");

	dl_keys_key(&k, KEY_LEFTCTRL, true);
	dl_keys_key(&k, KEY_LEFTSHIFT, true);
	dl_keys_key(&k, KEY_D, true);
	dl_keys_key(&k, KEY_D, false);
	dl_keys_key(&k, KEY_LEFTSHIFT, false);
	dl_keys_key(&k, KEY_LEFTCTRL, false);
	expect("ExtraModifierMatchesNothing", "");

	dl_keys_key(&k, KEY_LEFTCTRL, true);
	bool started = dl_keys_key(&k, KEY_D, true);
	bool repeated = dl_keys_key(&k, KEY_D, true);
	dl_keys_key(&k, KEY_D, false);
	dl_keys_key(&k, KEY_LEFTCTRL, false);
	bool unbound = dl_keys_key(&k, KEY_D, true);
	dl_keys_key(&k, KEY_D, false);
	expect("OnlyTheChordPressStarts", "press price-check,release price-check");
	if (!started || repeated || unbound) {
		fprintf(stderr, "FAIL OnlyTheChordPressStarts: started %d repeated %d unbound %d\n", started, repeated, unbound);
		failures++;
	}

	dl_keys_key(&k, KEY_RIGHTALT, true);
	dl_keys_key(&k, KEY_F5, true);
	dl_keys_key(&k, KEY_F5, false);
	dl_keys_key(&k, KEY_RIGHTALT, false);
	expect("AltGrIsNotAlt", "press chat-1,release chat-1");

	dl_keys_key(&k, KEY_LEFTCTRL, true);
	dl_keys_key(&k, KEY_D, true);
	dl_keys_key(&k, KEY_LEFTCTRL, false);
	dl_keys_key(&k, KEY_D, false);
	expect("ModifierReleasedFirstStillReleases", "press price-check,release price-check");

	dl_keys_key(&k, KEY_LEFTCTRL, true);
	dl_keys_key(&k, KEY_D, true);
	dl_keys_leave(&k);
	dl_keys_key(&k, KEY_D, false);
	expect("LeaveReleasesHeld", "press price-check,release price-check");

	uint32_t held[] = {KEY_LEFTCTRL, KEY_D};
	dl_keys_enter(&k, held, 2);
	dl_keys_key(&k, KEY_D, false);
	dl_keys_key(&k, KEY_D, true);
	dl_keys_key(&k, KEY_D, false);
	expect("ModifierHeldOnEnterCounts", "press price-check,release price-check");
	dl_keys_key(&k, KEY_LEFTCTRL, false);

	dl_keys_key(&k, KEY_LEFTCTRL, true);
	dl_keys_key(&k, KEY_D, true);
	if (dl_keys_bind(&k, "bind chat-1:0:63"))
		dl_keys_key(&k, KEY_D, false);
	expect("RebindReleasesHeld", "press price-check,release price-check");
	dl_keys_key(&k, KEY_LEFTCTRL, false);

	dl_keys_key(&k, KEY_LEFTCTRL, true);
	dl_keys_key(&k, KEY_D, true);
	expect("RebindDropsOldChords", "");
	dl_keys_key(&k, KEY_D, false);
	dl_keys_key(&k, KEY_LEFTCTRL, false);

	const char *bad[] = {"bind x", "bind x:1", "bind :1:32", "bind x:16:32", "bind x:1:0", "bind x:1:9999",
				"bind x:a:32", "binds x:1:32", "nope"};
	for (size_t i = 0; i < sizeof(bad) / sizeof(bad[0]); i++) {
		if (dl_keys_bind(&k, bad[i]) || k.n != 0) {
			fprintf(stderr, "FAIL malformed \"%s\" accepted\n", bad[i]);
			failures++;
		}
	}
	if (!dl_keys_bind(&k, "bind") || k.n != 0) {
		fprintf(stderr, "FAIL empty bind\n");
		failures++;
	}

	if (failures)
		return 1;
	puts("ok");
	return 0;
}
