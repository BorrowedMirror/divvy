#include "scroll.h"

#include <string.h>

void dl_scroll_value(struct dl_scroll *s, int32_t value, uint32_t time)
{
	s->value += value;
	s->time = time;
}

void dl_scroll_discrete(struct dl_scroll *s, int32_t discrete)
{
	s->discrete += discrete;
	s->has_discrete = true;
}

void dl_scroll_value120(struct dl_scroll *s, int32_t value120)
{
	s->value120 += value120;
	s->has_value120 = true;
}

int32_t dl_scroll_frame(struct dl_scroll *s)
{
	int32_t steps = 0;
	if (s->has_value120) {
		s->rest += s->value120;
		steps = s->rest / 120;
		s->rest -= steps * 120;
	} else if (s->has_discrete) {
		steps = s->discrete;
	} else if (s->value) {
		steps = s->value > 0 ? 1 : -1;
	}
	int32_t rest = s->rest;
	memset(s, 0, sizeof(*s));
	s->rest = rest;
	return steps;
}

void dl_scroll_reset(struct dl_scroll *s) { memset(s, 0, sizeof(*s)); }

bool dl_scroll_once(struct dl_scroll_last *last, const void *pointer, uint32_t time)
{
	if (last->valid && last->time == time && last->pointer != pointer)
		return false;
	last->pointer = pointer;
	last->time = time;
	last->valid = true;
	return true;
}
