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

	dl_scroll_value(&s, 15 * 256);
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

	dl_scroll_value(&s, 10 * 256);
	dl_scroll_discrete(&s, 2);
	expect("DiscreteWithoutValue120", dl_scroll_frame(&s), 2);

	dl_scroll_value(&s, -3 * 256);
	expect("SmoothScrollIsOneStepAFrame", dl_scroll_frame(&s), -1);
	expect("AnEmptyFrameIsNoStep", dl_scroll_frame(&s), 0);

	if (failures)
		return 1;
	puts("ok");
	return 0;
}
