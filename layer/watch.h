#ifndef DIVVY_LAYER_WATCH_H
#define DIVVY_LAYER_WATCH_H

#include <stdbool.h>
#include <stdint.h>

struct wl_display;

// dl_watch_start follows the keyboard of the game's own Wayland connection on a queue of its
// own, and dl_watch_pump, called on each present, reports Divvy's chords to Divvy. One watch
// runs at a time.
bool dl_watch_start(struct wl_display *display);
void dl_watch_pump(void);
// dl_watch_extent is the size of the game's swapchain on the watched surface.
void dl_watch_extent(uint32_t width, uint32_t height);
// dl_watch_x11 marks the game as drawing through X11: dl_watch_pump then only tells Divvy so.
void dl_watch_x11(void);
// dl_watch_stop must run while the display is still connected.
void dl_watch_stop(void);

#endif
