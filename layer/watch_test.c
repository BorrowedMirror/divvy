#include "watch.c"

enum { KEY_A = 30, KEY_F5 = 63 };

static int failures;
static int peer;
// What the game's own listeners were handed, by keyboard.
static char seen_by_game[2][128];
static int keyboards[2];

static struct wl_keyboard *keyboard(int i) { return (struct wl_keyboard *)&keyboards[i]; }

static void game_key(void *data, struct wl_keyboard *kb, uint32_t serial, uint32_t time, uint32_t key, uint32_t state)
{
	(void)data, (void)serial, (void)time;
	char *got = seen_by_game[kb == keyboard(1)];
	size_t len = strlen(got);
	snprintf(got + len, sizeof(seen_by_game[0]) - len, "%u:%u ", key, state);
}

static const struct wl_keyboard_listener game_listener = {.key = game_key};

static void key(int kb, uint32_t serial, uint32_t code, uint32_t state)
{
	hook_key(NULL, keyboard(kb), serial, serial, code, state);
}

static void enter(int kb, uint32_t serial)
{
	struct wl_array none = {0};
	hook_enter(NULL, keyboard(kb), serial, NULL, &none);
}

static void expect(const char *name, const char *layer, const char *game)
{
	char raw[2048], got[2048] = "";
	ssize_t n = recv(peer, raw, sizeof(raw) - 1, MSG_DONTWAIT);
	raw[n > 0 ? n : 0] = 0;
	for (char *line = strtok(raw, "\n"); line; line = strtok(NULL, "\n"))
		if (strncmp(line, "press", 5) == 0 || strncmp(line, "release", 7) == 0) {
			strcat(got, line);
			strcat(got, ",");
		}
	if (strcmp(got, layer) != 0) {
		fprintf(stderr, "FAIL %s: reported \"%s\", want \"%s\"\n", name, got, layer);
		failures++;
	}
	for (int i = 0; i < 2; i++) {
		if (strcmp(seen_by_game[i], game) != 0) {
			fprintf(stderr, "FAIL %s: keyboard %d handed on \"%s\", want \"%s\"\n", name, i, seen_by_game[i], game);
			failures++;
		}
		seen_by_game[i][0] = 0;
	}
}

// The game's connection can carry a second wl_keyboard on an event queue of its own, as GE-Proton's
// Steam overlay has: a compositor sends each event to both with one serial, and either can lag.
int main(void)
{
	int fds[2];
	if (socketpair(AF_UNIX, SOCK_STREAM, 0, fds) != 0)
		return 1;
	g.ipc = fds[0];
	peer = fds[1];
	g.running = g.hooked = true;
	dl_keys_init(&g.keys, emit, &g);
	dl_keys_bind(&g.keys, "bind chat-1:0:63");
	for (int i = 0; i < 2; i++) {
		hooks[i].proxy = keyboard(i);
		hooks[i].game = &game_listener;
	}

	key(0, 1, KEY_F5, 1);
	key(1, 1, KEY_F5, 1);
	key(0, 2, KEY_F5, 0);
	key(1, 2, KEY_F5, 0);
	expect("InStep", "press chat-1,release chat-1,", "");

	key(0, 3, KEY_F5, 1);
	key(0, 4, KEY_F5, 0);
	key(1, 3, KEY_F5, 1);
	key(1, 4, KEY_F5, 0);
	expect("SecondKeyboardAfterTheRelease", "press chat-1,release chat-1,", "");

	enter(0, 5);
	key(0, 6, KEY_F5, 1);
	enter(1, 5);
	key(0, 7, KEY_F5, 0);
	key(1, 6, KEY_F5, 1);
	key(1, 7, KEY_F5, 0);
	expect("SecondKeyboardEntersDuringThePress", "press chat-1,release chat-1,", "");

	for (uint32_t serial = 8; serial < 12; serial += 2) {
		key(0, serial, KEY_F5, 1);
		key(0, serial + 1, KEY_F5, 0);
	}
	for (uint32_t serial = 8; serial < 12; serial += 2) {
		key(1, serial, KEY_F5, 1);
		key(1, serial + 1, KEY_F5, 0);
	}
	expect("TwoTapsAreTwoPresses", "press chat-1,release chat-1,press chat-1,release chat-1,", "");

	key(0, 12, KEY_A, 1);
	key(0, 13, KEY_A, 0);
	key(1, 12, KEY_A, 1);
	key(1, 13, KEY_A, 0);
	expect("OtherKeysReachBoth", "", "30:1 30:0 ");

	if (failures)
		return 1;
	puts("ok");
	return 0;
}
