# Divvy's Vulkan layer

An implicit Vulkan layer that gives Divvy Path of Exile 2's input while the game runs as a native Wayland window, where
no other program can read it. It also tells Divvy whether the game draws through Wayland or X11, so Divvy can run in
the matching mode.

## What it does

- **Loads only into Path of Exile 2**: Steam app id `2694490` (`SteamGameId`), or a command line naming
  `Path of Exile 2`. In any other program it declines to load, and the Vulkan loader leaves it out.
- **Passes every Vulkan call through unchanged.** Beyond instance and device creation, which every layer handles to
  build its dispatch chain, it intercepts only the Wayland, Xlib and XCB surface calls and `vkDestroySurfaceKHR`,
  `vkCreateSwapchainKHR` (for the game's size) and `vkQueuePresentKHR` (to do its own work once per frame).
- **Wayland:** on the game's `wl_display`, it binds its own seat and output objects on a private event queue. It then
  swaps in its own listener on the game's `wl_keyboard` and `wl_pointer`, which hands every event on to the game's
  listener but holds back a key press that starts one of Divvy's hotkeys (and that key's release).
- **X11:** it only tells Divvy the game is there.

It never sends input to the game and never changes what the game draws.

## Talking to Divvy

The layer talks to Divvy over the abstract Unix socket `@divvy-layer-<uid>` (only a peer with the same uid), and
retries every 2 s while Divvy isn't listening. The protocol is one line of text per message:

| From  | Line                                             | Meaning                                             |
| ----- | ------------------------------------------------ | --------------------------------------------------- |
| layer | `hello <pid> wayland\|x11`                       | the game started, drawing through this              |
| layer | `hooked 1\|0`                                    | the game's keyboard is (no longer) hooked           |
| layer | `press <id>`, `release <id>`                     | one of Divvy's hotkeys                              |
| layer | `pointer <x> <y>`, `pointer -`                   | where the pointer is, sent just before each `press` |
| layer | `input key <evdev code> 0\|1`                    | Esc and Ctrl                                        |
| layer | `input wheel <steps>`                            | the wheel, while Ctrl is down                       |
| layer | `window <w> <h> <covers>`                        | the game's size, and whether it fills its monitor   |
| layer | `focus 1\|0`                                     | the game gained or lost the keyboard                |
| layer | `pong`                                           | the reply to `ping`                                 |
| Divvy | `bind <id>:<mods>:<evdev code> ...`              | the hotkeys to take (none clears them)              |
| Divvy | `ping`                                           | checks the layer is responsive                      |

## Install and opt out

Divvy installs `libdivvy_layer.so` and `divvy_layer.json` into `$XDG_DATA_HOME/vulkan/implicit_layer.d/` (by default
`~/.local/share/...`) each time it starts. A game that's already running keeps the copy it loaded. To keep the layer
out of a game, launch it with `DIVVY_LAYER_DISABLE=1`.

## Building and testing

```sh
task layer        # bash layer/build.sh: target/layer, and the stripped copy in layer/dist that Divvy embeds
task layer:test   # also runs keys_test, scroll_test and watch_test under ASan and UBSan
```

The build downloads a pinned copy of the Vulkan headers, so it needs no Vulkan SDK, but it does need
`wayland-client`. The end-to-end tests in `internal/platform/wayland/integration_layer_test.go` (`waylandtest` tag)
run `vkcube` with the layer under headless sway: as a Wayland window and through XWayland. They skip without
`vkcube` or a GPU that can present. `TestStashTabScroll` in `e2e/` (`e2e/scripts/run-wayland.sh`) runs the app with
the layer built in and the fake game drawing through Vulkan (`--vulkan`, `-tags vulkan`), then holds Ctrl and turns
the wheel over it with `wl-keyboard -input`.
