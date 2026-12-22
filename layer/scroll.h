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
	// The frame's time, from its axis event.
	uint32_t time;
};

// The last frame with steps that was reported, and the pointer it came through.
struct dl_scroll_last {
	const void *pointer;
	uint32_t time;
	bool valid;
};

void dl_scroll_value(struct dl_scroll *s, int32_t value, uint32_t time);
void dl_scroll_discrete(struct dl_scroll *s, int32_t discrete);
void dl_scroll_value120(struct dl_scroll *s, int32_t value120);
// dl_scroll_frame ends the frame and returns its whole steps, down positive.
int32_t dl_scroll_frame(struct dl_scroll *s);
void dl_scroll_reset(struct dl_scroll *s);
// A compositor sends every frame to each of a client's pointers with the same time, and layers
// such as GE-Proton's Steam overlay have a pointer of their own in the game: dl_scroll_once
// reports whether the frame at time through pointer is the first to bring that notch.
bool dl_scroll_once(struct dl_scroll_last *last, const void *pointer, uint32_t time);

#endif
