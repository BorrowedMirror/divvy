#ifndef DIVVY_LAYER_SCROLL_H
#define DIVVY_LAYER_SCROLL_H

#include <stdbool.h>
#include <stdint.h>

// Wheel steps from one wl_pointer.frame of vertical scrolling: high-resolution value120 where
// the compositor sends it, else discrete steps, else one step per frame with any motion.
struct dl_scroll {
	int32_t value, discrete, value120;
	bool has_discrete, has_value120;
	// What value120 scrolled short of a whole step, kept for the next frame.
	int32_t rest;
};

void dl_scroll_value(struct dl_scroll *s, int32_t value);
void dl_scroll_discrete(struct dl_scroll *s, int32_t discrete);
void dl_scroll_value120(struct dl_scroll *s, int32_t value120);
// dl_scroll_frame ends the frame and returns its whole steps, down positive.
int32_t dl_scroll_frame(struct dl_scroll *s);
void dl_scroll_reset(struct dl_scroll *s);

#endif
