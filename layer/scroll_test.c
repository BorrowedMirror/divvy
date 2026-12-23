#include "scroll.h"

#include <stdio.h>

static int failures;

static void expect(const char *name, int32_t got, int32_t want)
{
	if (got != want) {
		fprintf(stderr, "FAIL %s: got %d, want %d\n", name, got, want);
		failures++;
	}
}

int main(void)
{
	struct dl_scroll s = {0};

	dl_scroll_value(&s, 15 * 256, 7);
	dl_scroll_discrete(&s, 1);
	dl_scroll_value120(&s, 120);
	expect("Value120WinsOverTheRest", dl_scroll_frame(&s), 1);

	dl_scroll_value120(&s, 60);
	expect("HalfAStepIsNoStep", dl_scroll_frame(&s), 0);
	dl_scroll_value120(&s, 60);
	expect("TwoHalvesMakeAStep", dl_scroll_frame(&s), 1);
	dl_scroll_value120(&s, -240);
	expect("UpIsNegative", dl_scroll_frame(&s), -2);

	dl_scroll_value120(&s, 90);
	dl_scroll_reset(&s);
	dl_scroll_value120(&s, 60);
	expect("ResetDropsTheRest", dl_scroll_frame(&s), 0);
	dl_scroll_reset(&s);

	dl_scroll_value(&s, 10 * 256, 8);
	dl_scroll_discrete(&s, 2);
	expect("DiscreteWithoutValue120", dl_scroll_frame(&s), 2);

	dl_scroll_value(&s, -3 * 256, 9);
	expect("SmoothScrollIsOneStepAFrame", dl_scroll_frame(&s), -1);
	expect("AnEmptyFrameIsNoStep", dl_scroll_frame(&s), 0);

	// One notch reaches the game's pointer and an overlay's, with the same time.
	struct dl_scroll game = {0}, overlay = {0};
	struct dl_scroll_last last = {0};
	int a, b;
	dl_scroll_value(&game, 15 * 256, 100);
	expect("TimeIsKept", game.time, 100);
	expect("TheFirstPointerReports", dl_scroll_once(&last, &a, game.time), 1);
	expect("ItsNextNotchToo", dl_scroll_once(&last, &a, 101), 1);
	expect("ANotchAtTheSameTimeFromOneSource", dl_scroll_once(&last, &a, 101), 1);
	dl_scroll_value(&overlay, 15 * 256, 101);
	expect("AnotherPointerWithTheSameNotchDoesNot", dl_scroll_once(&last, &b, overlay.time), 0);
	expect("AnotherPointerLater", dl_scroll_once(&last, &b, 102), 1);

	if (failures)
		return 1;
	puts("ok");
	return 0;
}
